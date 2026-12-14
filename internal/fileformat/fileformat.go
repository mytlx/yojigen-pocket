// Package fileformat 看文件的内容判断它是什么格式，不看扩展名。
//
// 先拿文件的开头、结尾和特征库（signatures.txt）比对，得到可能的格式；有些特征是好几种格式共用的
// （docx、apk、epub 都是 ZIP），再打开看里面有什么（refine.go）；都对不上时看是不是文字（text.go）。
package fileformat

import (
	"cmp"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Candidate 是一种可能的格式。
type Candidate struct {
	Name  string   `json:"name"`
	Kind  string   `json:"kind"` // 图片、音频……
	Exts  []string `json:"exts"` // 常用的扩展名，第一个最常用
	MIME  string   `json:"mime"`
	Score int      `json:"score"` // 可能性，0 到 100
	Why   string   `json:"why"`   // 凭什么这么判断
}

// Detail 是从文件里读出来的一条信息，例如图片的尺寸。
type Detail struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// 扩展名和内容的关系。
const (
	VerdictOK      = "ok"      // 对得上
	VerdictWrong   = "wrong"   // 扩展名是别的格式的
	VerdictMissing = "missing" // 没有扩展名，或者看不出是什么格式的扩展名（.dat、.tmp）
	VerdictUnknown = "unknown" // 认不出内容
	VerdictEmpty   = "empty"   // 空文件，或者全是 00、FF
)

// Report 是一个文件的分析结果。
type Report struct {
	Path       string      `json:"path"`
	Name       string      `json:"name"`
	Dir        string      `json:"dir"`
	Ext        string      `json:"ext"` // 小写，不带点
	Size       int64       `json:"size"`
	Modified   time.Time   `json:"modified"`
	Verdict    string      `json:"verdict"`
	Summary    string      `json:"summary"` // 一句话结论
	Suggest    string      `json:"suggest"` // 建议的扩展名；不需要改时为空
	Candidates []Candidate `json:"candidates"`
	Details    []Detail    `json:"details"`
	Head       string      `json:"head"`  // 开头的字节，十六进制
	Marks      [][]int     `json:"marks"` // 开头里对上特征的部分：从第几个字节到第几个
}

const (
	headSize = 64 << 10
	tailSize = 1 << 10
	showSize = 256
)

// source 是正在分析的文件。
type source struct {
	r    io.ReaderAt
	size int64
	ext  string
	head []byte
	tail []byte // 文件比 tailSize 小时就是整个文件
}

// read 读一段，读不到那么多就返回读到的。
func (s *source) read(off int64, n int) []byte {
	if off < 0 || off >= s.size || n <= 0 {
		return nil
	}
	if off+int64(n) <= int64(len(s.head)) {
		return s.head[off : off+int64(n)]
	}
	buf := make([]byte, min(int64(n), s.size-off))
	got, _ := s.r.ReadAt(buf, off)
	return buf[:got]
}

// Analyze 分析一个文件。
func Analyze(path string) (rep *Report, err error) {
	// 文件可能是任何内容，读它的库万一崩溃，也只是这个文件分析不了。
	defer func() {
		if r := recover(); r != nil {
			rep, err = nil, fmt.Errorf("%s 分析不了：%v", filepath.Base(path), r)
		}
	}()
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, errors.New(filepath.Base(path) + " 是文件夹")
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New(filepath.Base(path) + " 不是普通文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rep, err = analyze(f, info.Size(), filepath.Base(path))
	if err != nil {
		return nil, err
	}
	rep.Path, rep.Dir, rep.Modified = path, filepath.Dir(path), info.ModTime()
	return rep, nil
}

func analyze(r io.ReaderAt, size int64, name string) (*Report, error) {
	s := &source{r: r, size: size, ext: strings.ToLower(Ext(name))}
	rep := &Report{Name: name, Ext: s.ext, Size: size, Candidates: []Candidate{}, Details: []Detail{}, Marks: [][]int{}}
	if size == 0 {
		rep.Verdict, rep.Summary = VerdictEmpty, "空文件，里面什么也没有"
		return rep, nil
	}
	s.head = make([]byte, min(size, headSize))
	if n, err := r.ReadAt(s.head, 0); n < len(s.head) && err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	s.tail = make([]byte, min(size, tailSize))
	_, _ = r.ReadAt(s.tail, size-int64(len(s.tail)))
	rep.Head = hex.EncodeToString(s.head[:min(len(s.head), showSize)])

	for _, v := range []byte{0, 0xFF} {
		if filledWith(s.head, v) && filledWith(s.tail, v) {
			rep.Verdict, rep.Summary = VerdictEmpty, fmt.Sprintf("内容全是 %02X：可能没下载完，或者存的时候出错了", v)
			return rep, nil
		}
	}

	hits := s.match()
	list := make([]Candidate, 0, len(hits))
	for _, h := range hits {
		list = append(list, h.Candidate)
	}
	list, rep.Details = s.refine(list)
	if text, details := s.text(); len(text) > 0 {
		// 文件是文字时，一两个字节的特征多半是碰巧。
		list = slices.DeleteFunc(list, func(c Candidate) bool { return c.Score < 75 })
		list = append(list, text...)
		rep.Details = append(rep.Details, details...)
	}
	for i := range list {
		if slices.Contains(list[i].Exts, s.ext) {
			list[i].Score += (100 - list[i].Score) / 2
		}
	}
	slices.SortStableFunc(list, func(a, b Candidate) int { return cmp.Compare(b.Score, a.Score) })
	if len(list) > 8 {
		list = list[:8]
	}
	rep.Candidates = list
	if rep.Details == nil {
		rep.Details = []Detail{}
	}
	if len(list) > 0 {
		for _, h := range hits {
			if sharesExt(h.Candidate, list[0]) || h.strength >= 4 {
				rep.Marks = append(rep.Marks, h.marks...)
			}
		}
		if d := s.appended(list[0]); d != nil {
			rep.Details = append(rep.Details, *d)
		}
	}
	s.judge(rep)
	return rep, nil
}

func sharesExt(a, b Candidate) bool {
	return slices.ContainsFunc(a.Exts, func(e string) bool { return slices.Contains(b.Exts, e) })
}

func filledWith(b []byte, v byte) bool {
	for _, c := range b {
		if c != v {
			return false
		}
	}
	return true
}

// reExt 像扩展名的样子。「报告 v1.2」的 2、「合同.最终版」的最终版都不是扩展名。
var reExt = regexp.MustCompile(`^[A-Za-z0-9_-]*[A-Za-z][A-Za-z0-9_-]*$`)

// Ext 返回文件名里的扩展名，不带点，大小写照旧；不像扩展名的不算。
func Ext(name string) string {
	ext := strings.TrimPrefix(filepath.Ext(name), ".")
	if len(ext) > 20 || !reExt.MatchString(ext) {
		return ""
	}
	return ext
}

// spaced 在中文后面接上格式的名字：名字以英文开头时空一格。
func spaced(name string) string {
	if name != "" && name[0] < 0x80 {
		return " " + name
	}
	return name
}

// vagueExts 看不出是什么格式的扩展名。
var vagueExts = []string{"", "dat", "bin", "tmp", "temp", "bak", "old", "new", "file", "data", "download", "crdownload", "part", "unknown"}

// sharedExts 是常被别的软件拿去用的格式，它们会换上自己的扩展名。
var sharedExts = []string{"json", "jsonl", "xml", "plist", "ini", "yaml", "html", "csv", "tsv", "sh", "py", "js", "pl", "rb", "db", "dylib", "elf", "a"}

// judge 比较扩展名和内容，给出结论。
func (s *source) judge(rep *Report) {
	known := lookupExt(s.ext)
	if len(rep.Candidates) == 0 || rep.Candidates[0].Score < 30 {
		rep.Verdict = VerdictUnknown
		rep.Summary = "认不出来，特征库里没有对得上的"
		if len(known) > 0 {
			rep.Summary = fmt.Sprintf("扩展名是 .%s（%s），但内容里没有这种格式的特征：可能损坏了，或者加密过", s.ext, known[0])
		}
		e := entropy(s.head)
		note := "字节分布不均匀，像是没有压缩过的数据"
		switch {
		case e > 7.9 && len(s.head) >= 4096:
			note = "字节很随机，多半是加密或者压缩过的数据"
		case e > 7:
			note = "字节比较随机，可能压缩过"
		}
		rep.Details = append(rep.Details, Detail{"随机程度", fmt.Sprintf("%.2f / 8，%s", e, note)})
		return
	}
	top := rep.Candidates[0]
	if i := slices.IndexFunc(rep.Candidates, func(c Candidate) bool { return slices.Contains(c.Exts, s.ext) }); i >= 0 && rep.Candidates[i].Score >= 35 {
		rep.Verdict = VerdictOK
		rep.Summary = "扩展名和内容对得上：" + top.Name
		return
	}
	best := ""
	if len(top.Exts) > 0 {
		best = top.Exts[0]
	}
	plain := best == "txt"
	switch {
	case s.ext == "" && (best == "dylib" || best == "elf"):
		rep.Verdict = VerdictOK
		rep.Summary = "内容是" + spaced(top.Name) + "，这种文件本来就可以没有扩展名"
	case slices.Contains(vagueExts, s.ext):
		rep.Verdict, rep.Suggest = VerdictMissing, best
		rep.Summary = "没有扩展名，内容是" + spaced(top.Name)
		if s.ext != "" {
			rep.Summary = fmt.Sprintf(".%s 看不出是什么格式，内容是%s", s.ext, spaced(top.Name))
		}
	case len(known) == 0 && (plain || top.Score < 75 || slices.Contains(sharedExts, best)):
		// 没见过的扩展名，内容是文字、JSON 这类谁都能用的格式：很多软件的文件都这样，不用改。
		rep.Verdict = VerdictOK
		rep.Summary = fmt.Sprintf("内容是%s，不少软件用自己的扩展名保存这种格式，一般不用改", spaced(top.Name))
	case len(known) == 0:
		rep.Verdict, rep.Suggest = VerdictMissing, best
		rep.Summary = fmt.Sprintf("特征库里没有 .%s 这种扩展名，内容是%s", s.ext, spaced(top.Name))
	default:
		rep.Verdict, rep.Suggest = VerdictWrong, best
		rep.Summary = fmt.Sprintf("扩展名是 .%s，内容其实是%s", s.ext, spaced(top.Name))
	}
}

// entropy 是字节的随机程度，0 到 8；加密、压缩过的数据接近 8。
func entropy(b []byte) float64 {
	var count [256]int
	for _, v := range b {
		count[v]++
	}
	e := 0.0
	for _, n := range count {
		if n > 0 {
			p := float64(n) / float64(len(b))
			e -= p * math.Log2(p)
		}
	}
	return e
}

// --- 特征库 ---

//go:embed signatures.txt
var signatureText string

type signature struct {
	Candidate
	rules [][]term // 满足一组就行；一组里的要同时满足
}

type term struct {
	off    int
	within int // 大于 0：前这么多个字节里的某个地方
	want   []byte
	mask   []byte
}

type hit struct {
	Candidate
	strength float64
	marks    [][]int
}

var signatures = sync.OnceValue(func() []signature {
	list, err := parseSignatures(signatureText)
	if err != nil {
		panic(err) // 特征库是编译进来的，测试保证它没有写错
	}
	return list
})

// Count 是特征库里的格式数，不算要打开看才能分清的和文字类的。
func Count() int { return len(signatures()) }

func parseSignatures(text string) ([]signature, error) {
	var out []signature
	kind := ""
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			kind = strings.Trim(line, "[]")
			continue
		}
		parts := strings.Split(line, " ; ")
		if len(parts) < 3 || len(parts) > 4 {
			return nil, fmt.Errorf("特征库第 %d 行应该有三到四项：%s", i+1, line)
		}
		s := signature{Candidate: Candidate{Exts: strings.Fields(parts[0]), Name: strings.TrimSpace(parts[1]), Kind: kind}}
		if len(parts) == 4 {
			s.MIME = strings.TrimSpace(parts[3])
		}
		for alt := range strings.SplitSeq(parts[2], " | ") {
			var rule []term
			for t := range strings.SplitSeq(alt, " & ") {
				one, err := parseTerm(strings.TrimSpace(t))
				if err != nil {
					return nil, fmt.Errorf("特征库第 %d 行：%w", i+1, err)
				}
				rule = append(rule, one)
			}
			s.rules = append(s.rules, rule)
		}
		out = append(out, s)
	}
	return out, nil
}

func parseTerm(s string) (term, error) {
	var t term
	if s != "" && (s[0] == '@' || s[0] == '~') {
		num, rest, _ := strings.Cut(s[1:], " ")
		n, err := strconv.Atoi(num)
		if err != nil {
			return t, fmt.Errorf("位置写错了：%s", s)
		}
		if s[0] == '@' {
			t.off = n
		} else {
			t.within = n
		}
		s = strings.TrimSpace(rest)
	}
	for s != "" {
		if s[0] == '"' {
			end := strings.IndexByte(s[1:], '"')
			if end < 0 {
				return t, fmt.Errorf("少了引号：%s", s)
			}
			for _, b := range []byte(s[1 : 1+end]) {
				t.want, t.mask = append(t.want, b), append(t.mask, 0xFF)
			}
			s = strings.TrimSpace(s[end+2:])
			continue
		}
		digits, rest, _ := strings.Cut(s, " ")
		if len(digits)%2 != 0 {
			return t, fmt.Errorf("十六进制要成对：%s", digits)
		}
		for i := 0; i < len(digits); i += 2 {
			var want, mask byte
			for _, c := range digits[i : i+2] {
				want, mask = want<<4, mask<<4
				if c == '?' {
					continue
				}
				v, err := strconv.ParseUint(string(c), 16, 8)
				if err != nil {
					return t, fmt.Errorf("不是十六进制：%s", digits)
				}
				want, mask = want|byte(v), mask|0xF
			}
			t.want, t.mask = append(t.want, want), append(t.mask, mask)
		}
		s = strings.TrimSpace(rest)
	}
	if len(t.want) == 0 {
		return t, errors.New("特征是空的")
	}
	return t, nil
}

func (t *term) equal(b []byte) bool {
	if len(b) < len(t.want) {
		return false
	}
	for i, w := range t.want {
		if b[i]&t.mask[i] != w {
			return false
		}
	}
	return true
}

// find 返回特征在文件里的位置。
func (t *term) find(s *source) (int64, bool) {
	switch {
	case t.within > 0:
		for i := 0; i+len(t.want) <= min(t.within+len(t.want), len(s.head)); i++ {
			if t.equal(s.head[i:]) {
				return int64(i), true
			}
		}
		return 0, false
	case t.off < 0:
		i := len(s.tail) + t.off
		return s.size + int64(t.off), i >= 0 && t.equal(s.tail[i:])
	default:
		return int64(t.off), t.off < len(s.head) && t.equal(s.head[t.off:])
	}
}

// weight 是特征有多独特：0 和连着的 FF 到处都是，只算半个；任意的不算。
func (t *term) weight() float64 {
	n := 0.0
	for i, w := range t.want {
		switch {
		case t.mask[i] == 0:
		case t.mask[i] != 0xFF, w == 0, w == 0xFF && i > 0 && t.want[i-1] == 0xFF:
			n += 0.5
		default:
			n++
		}
	}
	return n
}

// String 用来告诉用户对上了什么。
func (t *term) String() string {
	what := ""
	if printable(t.want) {
		what = "“" + string(t.want) + "”"
	} else {
		var b []string
		for i := range min(len(t.want), 8) {
			if t.mask[i] == 0xFF {
				b = append(b, fmt.Sprintf("%02X", t.want[i]))
			} else {
				b = append(b, "??")
			}
		}
		what = strings.Join(b, " ")
		if len(t.want) > 8 {
			what += "…"
		}
	}
	switch {
	case t.within > 0:
		return "前面有 " + what
	case t.off < 0:
		return "末尾有 " + what
	case t.off > 0:
		return fmt.Sprintf("第 %d 个字节起是 %s", t.off+1, what)
	}
	return "开头是 " + what
}

func printable(b []byte) bool {
	for _, c := range b {
		if c < 0x20 || c > 0x7E {
			return false
		}
	}
	return len(b) > 1
}

// scoreOf 把特征的独特程度换算成可能性。
func scoreOf(weight float64) int {
	switch {
	case weight >= 8:
		return 97
	case weight >= 6:
		return 95
	case weight >= 4:
		return 90
	case weight >= 3:
		return 80
	case weight >= 2:
		return 55
	}
	return 30
}

// match 找出特征对得上的格式。
func (s *source) match() []hit {
	var out []hit
	for _, sig := range signatures() {
		var best *hit
		for _, rule := range sig.rules {
			h := hit{Candidate: sig.Candidate}
			var why []string
			ok := true
			for _, t := range rule {
				at, found := t.find(s)
				if !found {
					ok = false
					break
				}
				h.strength += t.weight()
				why = append(why, t.String())
				if at < showSize {
					h.marks = append(h.marks, []int{int(at), min(int(at)+len(t.want), showSize)})
				}
			}
			if ok && (best == nil || h.strength > best.strength) {
				h.Score, h.Why = scoreOf(h.strength), strings.Join(why, "，")
				best = &h
			}
		}
		if best != nil {
			out = append(out, *best)
		}
	}
	// 更长的特征包含了更短的（deb 也是 ar 归档）：都留着，长的排前面。
	slices.SortStableFunc(out, func(a, b hit) int { return cmp.Compare(b.strength, a.strength) })
	for i := range out {
		if i > 0 && out[i].Score >= out[0].Score && out[i].strength < out[0].strength {
			out[i].Score = out[0].Score - 2
		}
	}
	return out
}

// lookupExt 返回用这个扩展名的格式的名字。
func lookupExt(ext string) []string {
	if ext == "" {
		return nil
	}
	var out []string
	for _, s := range signatures() {
		if slices.Contains(s.Exts, ext) {
			out = append(out, s.Name)
		}
	}
	for _, c := range inner {
		if slices.Contains(c.Exts, ext) {
			out = append(out, c.Name)
		}
	}
	if name := textExts[ext]; name != "" {
		out = append(out, name)
	}
	return out
}
