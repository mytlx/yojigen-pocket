package providers

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"yojigen-pocket/internal/store"
)

// FindRequest 是一次高级搜索。
type FindRequest struct {
	Query string `json:"query"`
	Kind  string `json:"kind"`  // FileKinds 里的 ID
	Scope string `json:"scope"` // home | all（Everything 总是搜全盘）
	// Dir 不为空时只搜这个文件夹里面（包括下级），盖过 Scope。
	Dir   string `json:"dir,omitempty"`
	Limit int    `json:"limit"`
}

// FileHit 是一条搜索结果。
type FileHit struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Dir      string `json:"dir"`
	Ext      string `json:"ext"`
	IsDir    bool   `json:"isDir"`
	Size     int64  `json:"size"`
	SizeText string `json:"sizeText"`
	Modified int64  `json:"modified"`
	ModText  string `json:"modText"`
	TypeName string `json:"typeName"`
	Icon     string `json:"icon"`
	// Admin 表示能以管理员身份运行（Windows 上的程序、脚本和快捷方式）。
	Admin bool `json:"admin,omitempty"`
}

// FindResult 是搜索结果和这次用的是哪个引擎。
type FindResult struct {
	Items     []FileHit `json:"items"`
	Engine    string    `json:"engine"` // everything | spotlight | index
	Truncated bool      `json:"truncated"`
	Note      string    `json:"note,omitempty"`
	// Hint 是“为什么可能搜不全”的提示，界面上单独显示并带一个去处理的按钮。目前只有一种：disk。
	Hint string `json:"hint,omitempty"`
}

// FindEngine 报告当前会用哪个引擎搜索，以及给用户看的说明。
func (f *Files) FindEngine() (engine, note string) {
	return findEngine(f.Config())
}

// Find 执行高级搜索：能用系统的索引（Everything / Spotlight）就用，否则查内置索引。
func (f *Files) Find(ctx context.Context, req FindRequest) FindResult {
	if req.Limit <= 0 || req.Limit > 1000 {
		req.Limit = 300
	}
	req.Query = strings.TrimSpace(req.Query)
	cfg := f.Config()
	res := FindResult{}
	if req.Query == "" && (req.Kind == "" || req.Kind == "all") && req.Dir == "" {
		res.Engine, res.Note = findEngine(cfg)
		return res
	}
	paths, engine, note, ok := nativeFind(ctx, req, cfg)
	if !ok {
		engine = "index"
		paths = f.findIndex(req, cfg)
		if note == "" {
			_, note = findEngine(cfg)
		}
		if f.Indexing() {
			note = "正在建立文件索引，结果可能不全，稍等再搜一次。" + note
		}
	}
	res.Engine, res.Note = engine, note
	res.Truncated = len(paths) >= req.Limit
	seen := map[string]bool{}
	for _, p := range paths {
		if ctx.Err() != nil {
			break
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		res.Items = append(res.Items, hitOf(p, info))
	}
	return res
}

func hitOf(p string, info os.FileInfo) FileHit {
	ext := strings.ToLower(filepath.Ext(p))
	h := FileHit{
		Path: p, Name: filepath.Base(p), Dir: filepath.Dir(p), Ext: ext, IsDir: info.IsDir(),
		Modified: info.ModTime().UnixMilli(), ModText: info.ModTime().Format("2006-01-02 15:04"),
		TypeName: typeName(ext, info.IsDir()), Icon: "file:" + p,
		Admin: !info.IsDir() && CanRunAsAdmin(p),
	}
	if !info.IsDir() {
		h.Size, h.SizeText = info.Size(), HumanSize(info.Size())
	}
	return h
}

// queryTokens 按空格拆开输入，双引号里的算一个整体。
func queryTokens(q string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range q {
		switch {
		case r == '"':
			quoted = !quoted
		case unicode.IsSpace(r) && !quoted:
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// pathFragment 判断一个搜索词是不是一段路径：里面有 \ 或 /，比如 AppData\Local\JetBrains。
// 这样的词按完整路径匹配，不只看文件名。ext:pdf、path:… 这样的搜索语法不算；C:\… 算。
func pathFragment(t string) (string, bool) {
	if !strings.ContainsAny(t, `\/`) {
		return "", false
	}
	if i := strings.IndexByte(t, ':'); i > 1 && !strings.ContainsAny(t[:i], `\/`) {
		return "", false
	}
	return t, true
}

// pathMatch 报告完整路径 full 里有没有 frag 这一段：不区分大小写，\ 和 / 当成一样；
// 带 * 和 ? 时按通配符，* 可以跨过文件夹。
func pathMatch(frag, full string) bool {
	norm := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, `\`, "/")) }
	frag, full = norm(frag), norm(full)
	if !strings.ContainsAny(frag, "*?") {
		return strings.Contains(full, frag)
	}
	var re strings.Builder
	for _, r := range frag {
		switch r {
		case '*':
			re.WriteString(".*")
		case '?':
			re.WriteString(".")
		default:
			re.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	ok, err := regexp.MatchString("(?s)"+re.String(), full)
	return err == nil && ok
}

// lastSegment 返回路径片段的最后一段名字（JetBrains\IntelliJ → IntelliJ），没有时为空。
func lastSegment(frag string) string {
	parts := strings.FieldsFunc(frag, func(r rune) bool { return r == '\\' || r == '/' })
	if len(parts) == 0 {
		return ""
	}
	return parts[len(parts)-1]
}

// everythingPathTerm 把路径片段写成 Everything 的语法：path: 让它匹配完整路径，而不只是文件名。
// 有通配符时 Everything 要整个路径都对上，所以前面补 *；空格换成 ?，免得被拆成两个词。
func everythingPathTerm(frag string) string {
	frag = strings.ReplaceAll(frag, "/", `\`)
	wild := strings.ContainsAny(frag, "*?")
	if !wild && !strings.ContainsFunc(frag, unicode.IsSpace) {
		return "path:" + frag
	}
	frag = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return '?'
		}
		return r
	}, frag)
	if !strings.HasPrefix(frag, "*") {
		frag = "*" + frag
	}
	if !wild && !strings.HasSuffix(frag, "*") {
		frag += "*"
	}
	return "path:" + frag
}

// everythingTerms 把输入拆成词交给 es.exe：路径片段改写成 path:，其余原样。
func everythingTerms(q string) []string {
	tokens := queryTokens(q)
	for i, t := range tokens {
		if frag, ok := pathFragment(t); ok {
			tokens[i] = everythingPathTerm(frag)
		}
	}
	return tokens
}

// globMatch 是不区分大小写的通配符匹配；没有通配符时是“包含”。
func globMatch(pattern, name string) bool {
	pattern, name = strings.ToLower(pattern), strings.ToLower(name)
	if !strings.ContainsAny(pattern, "*?") {
		return strings.Contains(name, pattern)
	}
	ok, err := filepath.Match(pattern, name)
	return err == nil && ok
}

// inDir 报告 p 是不是在 dir 里面（不含 dir 自己）。
func inDir(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// findIndex 在内置索引里查：每个词都要命中文件名（路径片段要命中完整路径），支持 * 和 ? 通配符。
func (f *Files) findIndex(req FindRequest, cfg *store.Config) []string {
	f.ensureIndex(cfg)
	f.mu.Lock()
	index := f.index
	f.mu.Unlock()
	tokens := queryTokens(req.Query)
	var kindExts map[string]bool
	for _, k := range FileKinds {
		if k.ID == req.Kind {
			kindExts = k.Exts
		}
	}
	var out []string
	for _, p := range index {
		if req.Dir != "" && !inDir(req.Dir, p) {
			continue
		}
		base := filepath.Base(p)
		if kindExts != nil && !kindExts[strings.ToLower(filepath.Ext(base))] {
			continue
		}
		hit := true
		for _, t := range tokens {
			if frag, ok := pathFragment(t); ok {
				if !pathMatch(frag, p) {
					hit = false
					break
				}
			} else if !globMatch(t, base) {
				hit = false
				break
			}
		}
		if !hit {
			continue
		}
		if req.Kind == "folder" {
			if info, err := os.Stat(p); err != nil || !info.IsDir() {
				continue
			}
		}
		out = append(out, p)
		if len(out) >= req.Limit {
			break
		}
	}
	return out
}
