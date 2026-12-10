package dict

import (
	"archive/tar"
	"bufio"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// 字段之间、一组之间、组里各项之间的分隔符。词典正文里不会出现这几个控制字符。
const (
	sepField = "\x1f"
	sepGroup = "\x1e"
	sepItem  = "\x1d"
)

// 装好之后的文件名。
const (
	fileECDICT      = "ecdict.tbl"
	fileRoots       = "roots.json.gz"
	fileResemble    = "resemble.txt.gz"
	fileCEDICT      = "cedict.tbl"
	fileWordNet     = "wordnet.tbl"
	fileExamples    = "examples.tbl"
	fileExamplesOld = "examples.tsv.gz" // 旧版的例句文件，没有索引；打开时换成新的
)

// normKey 把词变成表里的键：小写，空白并成一个空格。
func normKey(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

// openText 打开源文件，按扩展名解开 gz、bz2。
func openText(file string) (io.ReadCloser, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(filepath.Ext(file)) {
	case ".gz", ".tgz":
		z, err := gzip.NewReader(bufio.NewReaderSize(f, 1<<20))
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("%s 不是有效的 gz 文件", filepath.Base(file))
		}
		return struct {
			io.Reader
			io.Closer
		}{z, f}, nil
	case ".bz2":
		return struct {
			io.Reader
			io.Closer
		}{bzip2.NewReader(bufio.NewReaderSize(f, 1<<20)), f}, nil
	}
	return struct {
		io.Reader
		io.Closer
	}{bufio.NewReaderSize(f, 1<<20), f}, nil
}

func eachLine(ctx context.Context, file string, fn func(string) error) error {
	r, err := openText(file)
	if err != nil {
		return err
	}
	defer r.Close()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for n := 0; sc.Scan(); n++ {
		if n%4096 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if err := fn(strings.TrimRight(sc.Text(), "\r")); err != nil {
			return err
		}
	}
	return sc.Err()
}

func writeGzip(file string, write func(io.Writer) error) error {
	tmp := file + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	defer f.Close()
	z, _ := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err := write(z); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// ecdictColumns 是用到的列，顺序就是存进表里的顺序。
var ecdictColumns = []string{"word", "phonetic", "definition", "translation", "collins", "oxford", "tag", "bnc", "frq", "exchange"}

// buildECDICT 处理 ecdict.csv，以及同一个仓库里的词根表和近义词辨析（这两份可以没有）。
func buildECDICT(ctx context.Context, src map[string]string, dir string) (int, error) {
	r, err := openText(src["ecdict.csv"])
	if err != nil {
		return 0, err
	}
	defer r.Close()
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.ReuseRecord = true
	head, err := cr.Read()
	if err != nil {
		return 0, errors.New("ecdict.csv 是空的")
	}
	at := make([]int, len(ecdictColumns))
	for i, name := range ecdictColumns {
		at[i] = -1
		for j, h := range head {
			if strings.TrimPrefix(strings.TrimSpace(h), "\xef\xbb\xbf") == name {
				at[i] = j
			}
		}
	}
	if at[0] < 0 || at[3] < 0 {
		return 0, errors.New("不是 ECDICT 的 ecdict.csv：缺少 word 或 translation 列")
	}
	records := make([]Record, 0, 800_000)
	have := make(map[string]struct{}, 800_000)
	alias := map[string]string{} // 变化形式 → 原形
	fields := make([]string, len(ecdictColumns))
	for n := 0; ; n++ {
		if n%4096 == 0 && ctx.Err() != nil {
			return 0, ctx.Err()
		}
		row, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("ecdict.csv 第 %d 行读不了：%w", n+2, err)
		}
		for i, j := range at {
			fields[i] = ""
			if j >= 0 && j < len(row) {
				fields[i] = row[j]
			}
		}
		key := normKey(fields[0])
		if key == "" || (fields[2] == "" && fields[3] == "") {
			continue
		}
		have[key] = struct{}{}
		records = append(records, Record{key, strings.Join(fields, sepField)})
		for _, part := range strings.Split(fields[9], "/") {
			if kind, form, ok := strings.Cut(part, ":"); ok && kind != "0" && kind != "1" {
				if k := normKey(form); k != key {
					alias[k] = fields[0]
				}
			}
		}
	}
	if len(records) == 0 {
		return 0, errors.New("ecdict.csv 里没有词条")
	}
	count := len(records)
	// 有些变化形式没有单独的词条，补一条指回原形的，查 perceiving 也能找到 perceive。
	for form, lemma := range alias {
		if _, ok := have[form]; !ok && form != "" {
			records = append(records, Record{form, "=" + lemma})
		}
	}
	if err := writeTable(filepath.Join(dir, fileECDICT), records); err != nil {
		return 0, err
	}
	if file := src["wordroot.txt"]; file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return 0, err
		}
		if !json.Valid(data) {
			return 0, errors.New("wordroot.txt 的内容不对")
		}
		if err := writeGzip(filepath.Join(dir, fileRoots), func(w io.Writer) error { _, err := w.Write(data); return err }); err != nil {
			return 0, err
		}
	}
	if file := src["resemble.txt"]; file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return 0, err
		}
		if err := writeGzip(filepath.Join(dir, fileResemble), func(w io.Writer) error { _, err := w.Write(data); return err }); err != nil {
			return 0, err
		}
	}
	return count, nil
}

// buildCEDICT 处理 CC-CEDICT：繁體 简体 [pin1 yin1] /释义/释义/
func buildCEDICT(ctx context.Context, src map[string]string, dir string) (int, error) {
	var records []Record
	count := 0
	err := eachLine(ctx, src["cedict_1_0_ts_utf-8_mdbg.txt.gz"], func(line string) error {
		if line == "" || line[0] == '#' {
			return nil
		}
		words, rest, ok := strings.Cut(line, " [")
		trad, simp, ok2 := strings.Cut(words, " ")
		pinyin, defs, ok3 := strings.Cut(rest, "] /")
		if !ok || !ok2 || !ok3 {
			return nil
		}
		count++
		value := strings.Join([]string{trad, simp, pinyin, strings.Trim(defs, "/")}, sepField)
		records = append(records, Record{normKey(simp), value})
		if trad != simp {
			records = append(records, Record{normKey(trad), value})
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, errors.New("不是 CC-CEDICT 的词典文件")
	}
	return count, writeTable(filepath.Join(dir, fileCEDICT), records)
}

type synset struct {
	pos      string
	words    []string
	gloss    string
	similar  []string         // 相近的义项（形容词）
	antonyms map[int][]synRef // 第几个词 → 反义词所在的义项和位置
}

type synRef struct {
	id   string
	word int
}

// buildWordNet 处理 WordNet 的 tar.gz：同义词、反义词、英文释义和例句。
func buildWordNet(ctx context.Context, src map[string]string, dir string) (int, error) {
	r, err := openText(src["wn3.1.dict.tar.gz"])
	if err != nil {
		return 0, err
	}
	defer r.Close()
	sets := map[string]*synset{} // 词性字母 + 偏移
	order := map[string][]string{}
	used := map[string]int{} // 词 + 义项 → 在标注语料里出现的次数
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("WordNet 压缩包读不了：%w", err)
		}
		kind, pos, _ := strings.Cut(path.Base(h.Name), ".")
		letter := map[string]string{"noun": "n", "verb": "v", "adj": "a", "adv": "r"}[pos]
		counts := kind == "index" && pos == "sense"
		if (letter == "" && !counts) || (kind != "data" && kind != "index") || path.Base(path.Dir(h.Name)) == "dbfiles" {
			continue
		}
		sc := bufio.NewScanner(tr)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for n := 0; sc.Scan(); n++ {
			if n%4096 == 0 && ctx.Err() != nil {
				return 0, ctx.Err()
			}
			line := sc.Text()
			if strings.HasPrefix(line, " ") { // 文件开头的许可说明
				continue
			}
			if kind == "data" {
				parseSynset(sets, letter, line)
				continue
			}
			f := strings.Fields(line)
			if counts { // go%2:38:00:: 01839438 1 284
				word, rest, ok := strings.Cut(f[0], "%")
				if ok && rest != "" && len(f) == 4 && f[3] != "0" {
					n, _ := strconv.Atoi(f[3])
					used[strings.ReplaceAll(word, "_", " ")+sepField+senseLetters[rest[0]]+f[1]] = n
				}
				continue
			}
			if len(f) < 6 {
				continue
			}
			count, _ := strconv.Atoi(f[2])
			if count <= 0 || count > len(f) {
				continue
			}
			key := strings.ReplaceAll(f[0], "_", " ")
			for _, off := range f[len(f)-count:] {
				order[key] = append(order[key], letter+off)
			}
		}
		if err := sc.Err(); err != nil {
			return 0, err
		}
	}
	if len(sets) == 0 || len(order) == 0 {
		return 0, errors.New("压缩包里没有 WordNet 的数据文件")
	}
	records := make([]Record, 0, len(order))
	for word, ids := range order {
		// 索引里先名词后动词，go 的头几个义项会变成“一局、一轮”。按实际用得多的排。
		sort.SliceStable(ids, func(i, j int) bool { return used[word+sepField+ids[i]] > used[word+sepField+ids[j]] })
		var senses []string
		for _, id := range ids {
			s := sets[id]
			if s == nil || len(senses) >= 12 {
				continue
			}
			var syn, near, ant []string
			for i, w := range s.words {
				if strings.EqualFold(w, word) {
					for _, ref := range s.antonyms[i+1] {
						if o := sets[ref.id]; o != nil && ref.word >= 1 && ref.word <= len(o.words) {
							ant = append(ant, o.words[ref.word-1])
						}
					}
				} else {
					syn = append(syn, w)
				}
			}
			for _, sid := range s.similar {
				if o := sets[sid]; o != nil {
					near = append(near, o.words...)
				}
			}
			if len(near) > 12 {
				near = near[:12]
			}
			senses = append(senses, strings.Join([]string{s.pos, s.gloss, strings.Join(syn, sepItem), strings.Join(near, sepItem), strings.Join(ant, sepItem)}, sepField))
		}
		if len(senses) > 0 {
			records = append(records, Record{normKey(word), strings.Join(senses, sepGroup)})
		}
	}
	return len(records), writeTable(filepath.Join(dir, fileWordNet), records)
}

// senseLetters 是 index.sense 里的词性编号。
var senseLetters = map[byte]string{'1': "n", '2': "v", '3': "a", '4': "r", '5': "a"}

// parseSynset 读 data.* 的一行：偏移 类别 词性 词数(十六进制) {词 编号}… 指针数 {符号 偏移 词性 源/目标}… | 释义
func parseSynset(sets map[string]*synset, letter, line string) {
	body, gloss, ok := strings.Cut(line, " | ")
	f := strings.Fields(body)
	if !ok || len(f) < 6 {
		return
	}
	n, err := strconv.ParseInt(f[3], 16, 32)
	if err != nil || len(f) < 4+int(n)*2+1 {
		return
	}
	s := &synset{pos: f[2], gloss: strings.TrimSpace(gloss)}
	if s.pos == "s" {
		s.pos = "a"
	}
	for i := 0; i < int(n); i++ {
		w := strings.ReplaceAll(f[4+i*2], "_", " ")
		if p := strings.IndexByte(w, '('); p > 0 { // 形容词后面的 (p)、(a) 是用法标记
			w = w[:p]
		}
		s.words = append(s.words, w)
	}
	at := 4 + int(n)*2
	count, _ := strconv.Atoi(f[at])
	for i := 0; i < count && at+1+i*4+3 < len(f); i++ {
		p := f[at+1+i*4:]
		id := strings.Replace(p[2], "s", "a", 1) + p[1]
		switch {
		case p[0] == "!" && len(p[3]) == 4:
			from, _ := strconv.ParseInt(p[3][:2], 16, 32)
			to, _ := strconv.ParseInt(p[3][2:], 16, 32)
			if s.antonyms == nil {
				s.antonyms = map[int][]synRef{}
			}
			s.antonyms[int(from)] = append(s.antonyms[int(from)], synRef{id, int(to)})
		case p[0] == "&":
			s.similar = append(s.similar, id)
		}
	}
	sets[letter+f[0]] = s
}

// buildExamples 把 Tatoeba 的句子和对应关系拼成中英对照，长短合适的排在前面，再建好索引。
func buildExamples(ctx context.Context, src map[string]string, dir string) (int, error) {
	link := map[string][]string{} // 英文句子 → 中文句子
	need := map[string]string{}
	err := eachLine(ctx, src["eng-cmn_links.tsv.bz2"], func(line string) error {
		if en, zh, ok := strings.Cut(line, "\t"); ok {
			link[en] = append(link[en], zh)
			need[zh] = ""
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	err = eachLine(ctx, src["cmn_sentences.tsv.bz2"], func(line string) error {
		if f := strings.SplitN(line, "\t", 3); len(f) == 3 {
			if _, ok := need[f[0]]; ok {
				need[f[0]] = strings.TrimSpace(f[2])
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	type pair struct {
		Example
		score int
	}
	var pairs []pair
	seen := map[string]bool{}
	err = eachLine(ctx, src["eng_sentences.tsv.bz2"], func(line string) error {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 || len(link[f[0]]) == 0 {
			return nil
		}
		en := strings.TrimSpace(f[2])
		if len(en) < 8 || len(en) > 180 || seen[en] {
			return nil
		}
		for _, id := range link[f[0]] {
			if zh := need[id]; zh != "" {
				seen[en] = true
				// 五十来个字母的句子最好懂：太短没有语境，太长抓不住重点。
				score := utf8.RuneCountInString(en) - 55
				if score < 0 {
					score = -score * 3 / 2
				}
				pairs = append(pairs, pair{Example{en, zh}, score})
				break
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if len(pairs) == 0 {
		return 0, errors.New("没有找到中英对照的句子，检查是不是三个文件都对")
	}
	sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].score < pairs[j].score })
	list := make([]Example, len(pairs))
	for i, p := range pairs {
		list[i] = p.Example
	}
	return len(list), writeExamples(filepath.Join(dir, fileExamples), list)
}
