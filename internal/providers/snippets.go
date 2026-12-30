package providers

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/match"
	"yojigen-pocket/internal/platform"
)

// Snippet 是一段文本模板，对应 snippets 目录下的一个文件。
type Snippet struct {
	ID        string `json:"id"`                  // 相对路径（无扩展名，统一 "/" 分隔，如 "SQL/慢查询" 或根目录 "邮件结尾"）
	Name      string `json:"name"`                // 文件名（无扩展名）
	Group     string `json:"group,omitempty"`     // 子目录分组（根目录为空）
	Body      string `json:"body"`
	Path      string `json:"path"`
	HasFields bool   `json:"hasFields,omitempty"` // 是否包含 {input:...} 动态参数
	HasCursor bool   `json:"hasCursor,omitempty"` // 是否包含 {cursor} 光标定位

	target      *match.Target
	groupTarget *match.Target
	bodyTarget  *match.Target
}

// Snippets 是文本片段：snippets 目录下的 .md / .txt 文件，文件名是标题，内容是正文。
type Snippets struct {
	Dir string

	mu   sync.RWMutex
	list []*Snippet
}

// Info 实现 core.Provider。
func (s *Snippets) Info() core.Info {
	return core.Info{ID: "snippets", Title: "片段", Icon: "svg:snippet"}
}

// Entrance 实现 core.Entrance。
func (s *Snippets) Entrance() core.Scope {
	return core.Scope{ID: "snippets", Title: "文本片段", Icon: "svg:snippet", Placeholder: "搜索文本片段…"}
}

// sanitizeGroup 清理分组相对路径，禁止路径穿越、隐藏目录与非法字符。
func sanitizeGroup(group string) string {
	group = strings.ReplaceAll(group, "\\", "/")
	parts := strings.Split(group, "/")
	var clean []string
	for _, p := range parts {
		p = strings.TrimSpace(badName.ReplaceAllString(p, "-"))
		p = strings.TrimLeft(p, ".")
		if p == "" || p == "." || p == ".." {
			continue
		}
		clean = append(clean, p)
	}
	return strings.Join(clean, "/")
}

func snippetID(group, name string) string {
	if group == "" {
		return name
	}
	return group + "/" + name
}

func cleanEmptyParentDirs(root, dir string) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return
	}
	rootClean := filepath.Clean(rootAbs)
	for {
		dirAbs, err := filepath.Abs(dir)
		if err != nil {
			return
		}
		dirClean := filepath.Clean(dirAbs)
		if dirClean == rootClean || !strings.HasPrefix(strings.ToLower(dirClean), strings.ToLower(rootClean+string(filepath.Separator))) {
			return
		}
		entries, err := os.ReadDir(dirClean)
		if err != nil || len(entries) > 0 {
			return
		}
		if err := os.Remove(dirClean); err != nil {
			return
		}
		dir = filepath.Dir(dirClean)
	}
}

// Reload 重新读取目录（支持子目录自动分组）。
func (s *Snippets) Reload() {
	var list []*Snippet
	_ = filepath.WalkDir(s.Dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != s.Dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if (ext != ".md" && ext != ".txt") || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(s.Dir, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		dirSlash := path.Dir(relSlash)
		group := ""
		if dirSlash != "." && dirSlash != "" {
			group = dirSlash
		}
		name := strings.TrimSuffix(d.Name(), filepath.Ext(p))
		id := snippetID(group, name)
		body := string(raw)
		list = append(list, &Snippet{
			ID:          id,
			Name:        name,
			Group:       group,
			Body:        body,
			Path:        p,
			HasFields:   len(ExtractSnippetFields(body)) > 0,
			HasCursor:   strings.Contains(body, "{cursor}"),
			target:      match.Prepare(name),
			groupTarget: match.Prepare(group),
			bodyTarget:  match.Prepare(truncate(body, 2000)),
		})
		return nil
	})
	slices.SortFunc(list, func(a, b *Snippet) int {
		if c := strings.Compare(a.Group, b.Group); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	s.mu.Lock()
	s.list = list
	s.mu.Unlock()
}

// List 返回全部片段（设置页用）。
func (s *Snippets) List() []Snippet {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Snippet, len(s.list))
	for i, x := range s.list {
		out[i] = *x
	}
	return out
}

// Groups 返回去重排序后的非空子目录分组名列表。
func (s *Snippets) Groups() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]bool{}
	var out []string
	for _, x := range s.list {
		if x.Group != "" && !seen[x.Group] {
			seen[x.Group] = true
			out = append(out, x.Group)
		}
	}
	slices.Sort(out)
	return out
}

// Get 按 ID（或旧版根目录 Name）查找片段。
func (s *Snippets) Get(id string) (Snippet, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if x := s.findLocked(id); x != nil {
		return *x, true
	}
	return Snippet{}, false
}

// Fields 返回片段中的动态参数字段定义。
func (s *Snippets) Fields(id string) []core.Field {
	sn, ok := s.Get(id)
	if !ok {
		return nil
	}
	return ExtractSnippetFields(sn.Body)
}

// Filter 按分组与关键词过滤片段；标题匹配权重高于分组与正文。
func (s *Snippets) Filter(query, group string) []Snippet {
	query = strings.TrimSpace(query)
	group = strings.TrimSpace(group)
	s.mu.RLock()
	defer s.mu.RUnlock()
	type scored struct {
		s     Snippet
		score float64
	}
	var q match.Query
	if query != "" {
		q = match.NewQuery(query)
	}
	var hits []scored
	for i, x := range s.list {
		if group != "" && x.Group != group {
			continue
		}
		if query == "" {
			hits = append(hits, scored{s: *x, score: 1 - float64(i)*0.0001})
			continue
		}
		score := s.matchScore(x, q)
		if score > 0 {
			hits = append(hits, scored{s: *x, score: score})
		}
	}
	if query != "" {
		slices.SortFunc(hits, func(a, b scored) int {
			if a.score > b.score {
				return -1
			}
			if a.score < b.score {
				return 1
			}
			if c := strings.Compare(a.s.Group, b.s.Group); c != 0 {
				return c
			}
			return strings.Compare(a.s.Name, b.s.Name)
		})
	}
	out := make([]Snippet, len(hits))
	for i, h := range hits {
		out[i] = h.s
	}
	return out
}

func (s *Snippets) matchScore(x *Snippet, q match.Query) float64 {
	if r := x.target.Match(q); r.OK && r.Score > 0 {
		return r.Score
	}
	if x.Group != "" {
		if r := x.groupTarget.Match(q); r.OK && r.Score > 0 {
			return r.Score * 0.8
		}
	}
	if r := x.bodyTarget.Match(q); r.OK && r.Score > 0 {
		return r.Score * 0.55
	}
	return 0
}

var badName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

var errSnippetExists = errors.New("已经有同名的片段了")

// findLocked 按 ID 查找片段；兼容旧版按根目录文件名或唯一名称查找。调用方持有锁。
func (s *Snippets) findLocked(id string) *Snippet {
	for _, x := range s.list {
		if x.ID == id {
			return x
		}
	}
	for _, x := range s.list {
		if x.Group == "" && x.Name == id {
			return x
		}
	}
	for _, x := range s.list {
		if x.Name == id {
			return x
		}
	}
	return nil
}

// Save 兼容旧接口：保存到根目录。
func (s *Snippets) Save(oldName, name, body string) error {
	_, err := s.SaveInGroup(oldName, "", name, body)
	return err
}

// SaveInGroup 新建或更新指定分组下的片段，返回保存后的新 ID。
// 重名检查不分大小写：macOS 和 Windows 默认不区分文件名大小写，Demo.md 和 demo.md 是同一个文件。
func (s *Snippets) SaveInGroup(oldID, group, name, body string) (string, error) {
	group = sanitizeGroup(group)
	name = strings.TrimSpace(badName.ReplaceAllString(name, "-"))
	name = strings.TrimLeft(name, ".")
	if name == "" {
		return "", errors.New("片段需要一个名字")
	}
	newID := snippetID(group, name)
	s.mu.RLock()
	var oldPath, currentID string
	if oldID != "" {
		if x := s.findLocked(oldID); x != nil {
			oldPath = x.Path
			currentID = x.ID
		}
	}
	exists := false
	for _, x := range s.list {
		if x.Path != oldPath && strings.EqualFold(x.ID, newID) {
			exists = true
		}
	}
	s.mu.RUnlock()
	if exists {
		return "", errSnippetExists
	}
	defer s.Reload()

	// 分组和名字都没变：原地更新正文（保留原扩展名）。
	if oldPath != "" && currentID == newID {
		if err := os.WriteFile(oldPath, []byte(body), 0o644); err != nil {
			return "", err
		}
		return newID, nil
	}
	path := filepath.Join(s.Dir, filepath.FromSlash(newID)+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if oldPath != "" {
		if info, err := os.Stat(path); err == nil {
			oldInfo, oerr := os.Stat(oldPath)
			if oerr != nil || !os.SameFile(info, oldInfo) {
				return "", errSnippetExists
			}
			// 只改了大小写，新旧路径是同一个文件：直接改名，再写正文，不能先写后删。
			if err := os.Rename(oldPath, path); err != nil {
				return "", err
			}
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				return "", err
			}
			return newID, nil
		}
	}
	// 新建，或改成了一个新名字/分组：独占创建，不覆盖已存在文件。
	if err := createExclusive(path, body); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", errSnippetExists
		}
		return "", err
	}
	if oldPath != "" {
		if err := os.Remove(oldPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("已经按新名字保存了，但旧文件删不掉：%v", err)
		}
		cleanEmptyParentDirs(s.Dir, filepath.Dir(oldPath))
	}
	return newID, nil
}

// createExclusive 新建文件并写入；文件已存在时返回 fs.ErrExist，不覆盖。写失败时删掉写了一半的文件。
func createExclusive(path, body string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

// Delete 删除片段并清理空的分组子目录。
func (s *Snippets) Delete(id string) error {
	s.mu.RLock()
	var path string
	if x := s.findLocked(id); x != nil {
		path = x.Path
	}
	s.mu.RUnlock()
	if path == "" {
		return errors.New("找不到这个片段")
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	cleanEmptyParentDirs(s.Dir, filepath.Dir(path))
	s.Reload()
	return nil
}

// Search 实现 core.Provider（支持标题、分组、正文匹配）。
func (s *Snippets) Search(_ context.Context, req *core.Request) []core.Item {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []core.Item
	text := strings.TrimSpace(req.Text)
	for i, x := range s.list {
		if text == "" {
			it := s.item(x)
			it.Score = 1 - float64(i)*0.001
			out = append(out, it)
			continue
		}
		if r := x.target.Match(req.Query); r.OK && r.Score > 0 {
			it := s.item(x)
			it.Score, it.Highlights = r.Score, r.Positions
			out = append(out, it)
			continue
		}
		if x.Group != "" {
			if r := x.groupTarget.Match(req.Query); r.OK && r.Score > 0 {
				it := s.item(x)
				it.Score = r.Score * 0.8
				out = append(out, it)
				continue
			}
		}
		if r := x.bodyTarget.Match(req.Query); r.OK && r.Score > 0 {
			it := s.item(x)
			it.Score = r.Score * 0.55
			out = append(out, it)
		}
	}
	return out
}

// Resolve 实现 core.Resolver。
func (s *Snippets) Resolve(id string) (core.Item, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	want, ok := strings.CutPrefix(id, "snippets:")
	if !ok {
		return core.Item{}, false
	}
	if x := s.findLocked(want); x != nil {
		return s.item(x), true
	}
	return core.Item{}, false
}

func (s *Snippets) item(x *Snippet) core.Item {
	body := x.Body
	name := x.Name
	id := "snippets:" + x.ID
	line, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	subtitle := truncate(line, 80)
	if x.Group != "" {
		subtitle = "[" + x.Group + "] " + truncate(line, 70)
	}
	fields := ExtractSnippetFields(body)
	runAction := func(paste bool) func(context.Context, *core.Run) error {
		return func(_ context.Context, r *core.Run) error {
			if len(fields) > 0 && len(r.Args) == 0 {
				r.Show(&core.View{
					Type:   "form",
					Title:  name,
					Icon:   "svg:snippet",
					Fields: fields,
					Item:   id,
				})
				return nil
			}
			text, cursorBack := ExpandTemplateWith(body, r.Host.ReadClipboardText(), r.Args)
			r.Host.CopyText(text)
			if !paste {
				return nil
			}
			r.Hide()
			if err := r.Host.PasteToFront(); err != nil {
				r.Host.Notify("已复制到剪贴板", "无法自动粘贴："+err.Error())
				return nil
			}
			if cursorBack > 0 {
				go MoveCaretLeft(cursorBack)
			}
			return nil
		}
	}
	return core.Item{
		ID:       id,
		Title:    name,
		Subtitle: subtitle,
		Icon:     "svg:snippet",
		Source:   "snippets",
		Path:     x.Path,
		Preview:  &core.Preview{Type: "text", Text: truncate(body, 20000)},
		Actions: []core.Action{
			{Type: core.ActionFunc, Title: "粘贴到当前窗口", Fn: runAction(true)},
			{Type: core.ActionFunc, Title: "复制", Fn: runAction(false)},
		},
	}
}

// MoveCaretLeft 在粘贴含 {cursor} 的片段后向左移动光标。
func MoveCaretLeft(steps int) {
	if steps <= 0 || !platform.InputAllowed() {
		return
	}
	time.Sleep(80 * time.Millisecond)
	for range steps {
		if err := platform.KeyEvent("ArrowLeft", true); err != nil {
			return
		}
		_ = platform.KeyEvent("ArrowLeft", false)
		time.Sleep(4 * time.Millisecond)
	}
}

var (
	reInputField = regexp.MustCompile(`\{input:([^}=]+?)(?:=([^}]*))?\}`)
	reDateToken  = regexp.MustCompile(`\{(date|time|datetime):([^}]+)\}`)
)

var dateTokenReplacer = strings.NewReplacer(
	"YYYY", "2006",
	"YY", "06",
	"MM", "01",
	"DD", "02",
	"HH", "15",
	"mm", "04",
	"ss", "05",
	"M", "1",
	"D", "2",
)

// formatDateTokens 将常见的 YYYY-MM-DD HH:mm:ss 格式占位符转成 Go 时间布局并格式化。
func formatDateTokens(now time.Time, layout string) string {
	goLayout := dateTokenReplacer.Replace(strings.TrimSpace(layout))
	if goLayout == "" {
		return now.Format("2006-01-02")
	}
	return now.Format(goLayout)
}

// ExtractSnippetFields 提取片段里的 {input:字段名} 或 {input:字段名=默认值}，按首次出现顺序去重。
func ExtractSnippetFields(body string) []core.Field {
	matches := reInputField.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var fields []core.Field
	for _, m := range matches {
		name := strings.TrimSpace(m[1])
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		def := ""
		if len(m) > 2 {
			def = m[2]
		}
		fields = append(fields, core.Field{
			Name:     name,
			Label:    name,
			Type:     "text",
			Default:  def,
			Optional: def != "",
		})
	}
	return fields
}

// ExpandTemplate 展开片段里的变量：{date}、{date:格式}、{time}、{datetime}、{clipboard}、{uuid}。
func ExpandTemplate(body, clipboard string) string {
	text, _ := ExpandTemplateWith(body, clipboard, nil)
	return text
}

// ExpandTemplateWith 展开全部变量与 {input:...}，并计算粘贴后需向左回移的光标步数（{cursor}）。
func ExpandTemplateWith(body, clipboard string, inputs map[string]string) (expanded string, cursorBack int) {
	return expandTemplateAt(body, clipboard, inputs, time.Now())
}

func expandTemplateAt(body, clipboard string, inputs map[string]string, now time.Time) (expanded string, cursorBack int) {
	out := reInputField.ReplaceAllStringFunc(body, func(tok string) string {
		m := reInputField.FindStringSubmatch(tok)
		if len(m) < 2 {
			return tok
		}
		name := strings.TrimSpace(m[1])
		if v, ok := inputs[name]; ok && v != "" {
			return v
		}
		if len(m) > 2 && m[2] != "" {
			return m[2]
		}
		return ""
	})
	out = reDateToken.ReplaceAllStringFunc(out, func(tok string) string {
		m := reDateToken.FindStringSubmatch(tok)
		if len(m) < 3 {
			return tok
		}
		return formatDateTokens(now, m[2])
	})
	out = strings.NewReplacer(
		"{date}", now.Format("2006-01-02"),
		"{time}", now.Format("15:04"),
		"{datetime}", now.Format("2006-01-02 15:04"),
		"{clipboard}", clipboard,
		"{uuid}", NewUUID(),
	).Replace(out)

	if idx := strings.Index(out, "{cursor}"); idx >= 0 {
		before := out[:idx]
		after := strings.ReplaceAll(out[idx+len("{cursor}"):], "{cursor}", "")
		normAfter := strings.ReplaceAll(after, "\r\n", "\n")
		cursorBack = min(utf8.RuneCountInString(normAfter), 500)
		return before + after, cursorBack
	}
	return out, 0
}

// CatalogItems 实现 core.Lister。
func (s *Snippets) CatalogItems() []core.Item {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]core.Item, 0, len(s.list))
	for _, x := range s.list {
		out = append(out, s.item(x))
	}
	return out
}
