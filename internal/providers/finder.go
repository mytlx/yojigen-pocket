package providers

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/store"
)

// FindRequest 是一次高级搜索。
type FindRequest struct {
	Query string `json:"query"`
	Kind  string `json:"kind"`  // FileKinds 里的 ID
	Scope string `json:"scope"` // home | all（Everything 总是搜全盘）
	// Dir 不为空时只搜这个文件夹里面（包括下级），盖过 Scope（兼容单目录调用）。
	Dir string `json:"dir,omitempty"`
	// Dirs 指定多个只搜索的文件夹（并集），盖过 Scope。
	Dirs []string `json:"dirs,omitempty"`
	// ExcludeDirs 排除不搜索的文件夹（支持绝对路径或文件夹名如 node_modules）。
	ExcludeDirs []string `json:"excludeDirs,omitempty"`
	Limit       int      `json:"limit"`
}

func (req FindRequest) includeDirs() []string {
	var out []string
	appendUnique := func(p string) {
		for _, existing := range out {
			if samePath(existing, p) {
				return
			}
		}
		out = append(out, p)
	}
	add := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "" {
			return
		}
		p = filepath.Clean(platform.ExpandHome(p))
		if p == "" || p == "." {
			return
		}
		// macOS 上 /tmp -> /private/tmp 等符号链接目录，解析真实路径可确保与 mdfind 返回路径一致。
		if real, err := filepath.EvalSymlinks(p); err == nil && real != "" {
			appendUnique(filepath.Clean(real))
		}
		appendUnique(p)
	}
	add(req.Dir)
	for _, d := range req.Dirs {
		add(d)
	}
	return out
}

func (req FindRequest) excludeRules() []string {
	var out []string
	appendUnique := func(s string) {
		if !slices.ContainsFunc(out, func(x string) bool { return strings.EqualFold(x, s) }) {
			out = append(out, s)
		}
	}
	for _, raw := range req.ExcludeDirs {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "~") {
			s = platform.ExpandHome(s)
		}
		if filepath.IsAbs(s) {
			s = filepath.Clean(s)
			if real, err := filepath.EvalSymlinks(s); err == nil && real != "" {
				appendUnique(filepath.Clean(real))
			}
		} else {
			s = strings.Trim(strings.ReplaceAll(s, `\`, "/"), "/")
		}
		if s == "" || s == "." {
			continue
		}
		appendUnique(s)
	}
	return out
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func inAnyDir(dirs []string, p string) bool {
	if len(dirs) == 0 {
		return true
	}
	for _, d := range dirs {
		if inDir(d, p) {
			return true
		}
	}
	return false
}

// isExcludedPath 判断路径 p 是否命中任意排除目录规则（支持绝对路径前缀或任意层级文件夹名）。
func isExcludedPath(p string, rules []string) bool {
	if len(rules) == 0 {
		return false
	}
	cleanP := filepath.Clean(p)
	normP := "/" + strings.ToLower(strings.Trim(strings.ReplaceAll(cleanP, `\`, "/"), "/")) + "/"
	for _, r := range rules {
		if filepath.IsAbs(r) {
			if samePath(cleanP, r) || inDir(r, cleanP) {
				return true
			}
			continue
		}
		needle := "/" + strings.ToLower(r) + "/"
		if strings.Contains(normP, needle) {
			return true
		}
	}
	return false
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
	incDirs := req.includeDirs()
	excludes := req.excludeRules()
	cfg := f.Config()
	res := FindResult{}
	if req.Query == "" && (req.Kind == "" || req.Kind == "all") && len(incDirs) == 0 {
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
	// 统一兜底执行目录包含与排除校验，确保各引擎语义一致。
	if len(incDirs) > 0 || len(excludes) > 0 {
		filtered := make([]string, 0, len(paths))
		for _, p := range paths {
			if len(incDirs) > 0 && !inAnyDir(incDirs, p) {
				continue
			}
			if isExcludedPath(p, excludes) {
				continue
			}
			filtered = append(filtered, p)
			if len(filtered) >= req.Limit {
				break
			}
		}
		paths = filtered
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
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		d := strings.ToLower(filepath.Clean(dir))
		fp := strings.ToLower(filepath.Clean(p))
		rel, err := filepath.Rel(d, fp)
		return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// findIndex 在内置索引里查：每个词都要命中文件名（路径片段要命中完整路径），支持 * 和 ? 通配符。
func (f *Files) findIndex(req FindRequest, cfg *store.Config) []string {
	f.ensureIndex(cfg)
	f.mu.Lock()
	index := f.index
	f.mu.Unlock()
	incDirs := req.includeDirs()
	excludes := req.excludeRules()
	tokens := queryTokens(req.Query)
	var kindExts map[string]bool
	for _, k := range FileKinds {
		if k.ID == req.Kind {
			kindExts = k.Exts
		}
	}
	var out []string
	for _, p := range index {
		if len(incDirs) > 0 && !inAnyDir(incDirs, p) {
			continue
		}
		if isExcludedPath(p, excludes) {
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
