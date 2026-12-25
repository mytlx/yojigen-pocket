package providers

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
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
	Name string `json:"name"`
	Body string `json:"body"`
	Path string `json:"path"`

	target *match.Target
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

// Reload 重新读取目录。
func (s *Snippets) Reload() {
	var list []*Snippet
	_ = filepath.WalkDir(s.Dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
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
		name := strings.TrimSuffix(d.Name(), filepath.Ext(p))
		list = append(list, &Snippet{Name: name, Body: string(raw), Path: p, target: match.Prepare(name)})
		return nil
	})
	slices.SortFunc(list, func(a, b *Snippet) int { return strings.Compare(a.Name, b.Name) })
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

var badName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

var errSnippetExists = errors.New("已经有同名的片段了")

// findLocked 按名字找片段，同名时取第一个（和搜索结果、Resolve 一致）。调用方持有锁。
func (s *Snippets) findLocked(name string) *Snippet {
	for _, x := range s.list {
		if x.Name == name {
			return x
		}
	}
	return nil
}

// Save 新建或更新片段。oldName 非空时更新这个片段，name 和它不同就是改名。
// 重名检查不分大小写：macOS 和 Windows 默认不区分文件名大小写，Demo.md 和 demo.md 是同一个文件，
// 以前把 Demo 改成 demo 时先写 demo.md（其实写进了 Demo.md），再删 Demo.md，结果片段整个没了。
func (s *Snippets) Save(oldName, name, body string) error {
	name = strings.TrimSpace(badName.ReplaceAllString(name, "-"))
	name = strings.TrimLeft(name, ".")
	if name == "" {
		return errors.New("片段需要一个名字")
	}
	s.mu.RLock()
	var oldPath string
	if oldName != "" {
		if x := s.findLocked(oldName); x != nil {
			oldPath = x.Path
		}
	}
	exists := false
	for _, x := range s.list {
		if x.Path != oldPath && strings.EqualFold(x.Name, name) {
			exists = true
		}
	}
	s.mu.RUnlock()
	if exists {
		return errSnippetExists
	}
	defer s.Reload()

	// 名字没变：原地更新正文。
	if oldPath != "" && oldName == name {
		return os.WriteFile(oldPath, []byte(body), 0o644)
	}
	path := filepath.Join(s.Dir, name+".md")
	if oldPath != "" {
		if info, err := os.Stat(path); err == nil {
			oldInfo, oerr := os.Stat(oldPath)
			if oerr != nil || !os.SameFile(info, oldInfo) {
				return errSnippetExists
			}
			// 只改了大小写，新旧路径是同一个文件：直接改名，再写正文，不能先写后删。
			if err := os.Rename(oldPath, path); err != nil {
				return err
			}
			return os.WriteFile(path, []byte(body), 0o644)
		}
	}
	// 新建，或改成了一个新名字：独占创建，目录里已经有这个文件（哪怕只差大小写）就不覆盖。
	if err := createExclusive(path, body); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return errSnippetExists
		}
		return err
	}
	if oldPath != "" {
		if err := os.Remove(oldPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("已经按新名字保存了，但旧文件删不掉：%v", err)
		}
	}
	return nil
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

// Delete 删除片段。
func (s *Snippets) Delete(name string) error {
	s.mu.RLock()
	var path string
	if x := s.findLocked(name); x != nil {
		path = x.Path
	}
	s.mu.RUnlock()
	if path == "" {
		return errors.New("找不到这个片段")
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	s.Reload()
	return nil
}

// Search 实现 core.Provider。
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
		r := x.target.Match(req.Query)
		if r.OK && r.Score > 0 {
			it := s.item(x)
			it.Score, it.Highlights = r.Score, r.Positions
			out = append(out, it)
		}
	}
	return out
}

// Resolve 实现 core.Resolver。
func (s *Snippets) Resolve(id string) (core.Item, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, x := range s.list {
		if "snippets:"+x.Name == id {
			return s.item(x), true
		}
	}
	return core.Item{}, false
}

func (s *Snippets) item(x *Snippet) core.Item {
	body := x.Body
	name := x.Name
	line, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	fields := ExtractSnippetFields(body)
	runAction := func(paste bool) func(context.Context, *core.Run) error {
		return func(_ context.Context, r *core.Run) error {
			if len(fields) > 0 && len(r.Args) == 0 {
				r.Show(&core.View{
					Type:   "form",
					Title:  name,
					Icon:   "svg:snippet",
					Fields: fields,
					Item:   "snippets:" + name,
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
				go moveCaretLeft(cursorBack)
			}
			return nil
		}
	}
	return core.Item{
		ID:       "snippets:" + name,
		Title:    name,
		Subtitle: truncate(line, 80),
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

func moveCaretLeft(steps int) {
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
