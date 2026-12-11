package providers

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/match"
	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/store"
)

// ClipEntry 是一条剪贴板历史。
type ClipEntry struct {
	ID    string   `json:"id"`
	Kind  string   `json:"kind"` // text | image | files
	Text  string   `json:"text,omitempty"`
	Image string   `json:"image,omitempty"`
	Files []string `json:"files,omitempty"`
	Size  int64    `json:"size,omitempty"`
	// W、H 是图片的尺寸（像素）。
	W int `json:"w,omitempty"`
	H int `json:"h,omitempty"`
	// App 是从哪个应用复制的，AppPath 是它的位置（显示图标用）。
	App     string    `json:"app,omitempty"`
	AppPath string    `json:"appPath,omitempty"`
	Time    time.Time `json:"time"`
	Pinned  bool      `json:"pinned,omitempty"` // 置顶：排在最前面，不会被自动清理
	target  *match.Target
}

// ClipSource 读取系统剪贴板。
type ClipSource interface {
	ReadText() string
	ReadImage() []byte
	ReadFiles() ([]string, error)
	HasImage() bool
}

// Clipboard 记录剪贴板历史，可搜索、可置顶。
type Clipboard struct {
	Config  func() *store.Config
	Source  ClipSource
	Dir     string // 存放历史和图片的目录
	Enabled func() bool
	// Changed 在历史有变化时调用（剪贴板页面据此刷新）。
	Changed func()

	mu      sync.RWMutex
	entries []*ClipEntry
	lastSig string
	timer   *time.Timer
	// last 是应用运行期间最近一次复制的内容，用于「自动带入刚复制的内容」。
	last *ClipEntry
	// suppressUntil 之前的剪贴板变化不记录：读取选中文字时会临时复制一次，再把原内容放回去。
	suppressUntil atomic.Int64
}

// Suppress 在接下来的一段时间里不记录剪贴板变化。
func (c *Clipboard) Suppress(d time.Duration) {
	c.suppressUntil.Store(time.Now().Add(d).UnixMilli())
}

const maxClipText = 1 << 20

// Info 实现 core.Provider。
func (c *Clipboard) Info() core.Info {
	return core.Info{ID: "clipboard", Title: "剪贴板", Icon: "svg:clipboard"}
}

// Entrance 实现 core.Entrance。
func (c *Clipboard) Entrance() core.Scope {
	return core.Scope{ID: "clipboard", Title: "剪贴板历史", Icon: "svg:clipboard", Placeholder: "搜索剪贴板历史…"}
}

func (c *Clipboard) file() string { return filepath.Join(c.Dir, "clipboard.json") }

// Load 读取历史。
func (c *Clipboard) Load() {
	_ = os.MkdirAll(filepath.Join(c.Dir, "clipboard"), 0o700)
	raw, err := os.ReadFile(c.file())
	if err != nil {
		return
	}
	var entries []*ClipEntry
	if json.Unmarshal(raw, &entries) != nil {
		return
	}
	for _, e := range entries {
		e.prepare()
		if e.Kind == "image" && e.W == 0 {
			e.W, e.H = imageSize(e.Image) // 早先记下的图片没有尺寸
		}
	}
	c.mu.Lock()
	c.entries = entries
	c.mu.Unlock()
}

func (e *ClipEntry) prepare() {
	e.target = match.Prepare(truncate(e.label(), 200))
}

func (e *ClipEntry) label() string {
	switch e.Kind {
	case "image":
		return "图片"
	case "files":
		names := make([]string, 0, len(e.Files))
		for _, f := range e.Files {
			names = append(names, filepath.Base(f))
		}
		return strings.Join(names, "，")
	}
	line := strings.TrimSpace(e.Text)
	if first, _, ok := strings.Cut(line, "\n"); ok {
		line = strings.TrimSpace(first)
	}
	return line
}

// Start 开始监听剪贴板。优先用系统的变更序号判断内容是否变化，几乎没有开销。
func (c *Clipboard) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		var lastSeq uint64
		if seq, ok := platform.ClipboardSeq(); ok {
			lastSeq = seq // 启动前的内容不算新复制
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			seq, ok := platform.ClipboardSeq()
			if ok {
				if seq == lastSeq {
					continue
				}
				lastSeq = seq
			}
			if time.Now().UnixMilli() < c.suppressUntil.Load() {
				continue
			}
			c.capture()
		}
	}()
}

func (c *Clipboard) capture() {
	defer func() { _ = recover() }() // 读剪贴板出错不能影响主程序
	if c.Enabled != nil && !c.Enabled() {
		return
	}
	if platform.ClipboardConcealed() {
		return
	}
	cfg := c.Config()
	entry := c.read(cfg)
	if entry == nil {
		return
	}
	front := platform.FrontApp()
	for _, ignore := range cfg.Clipboard.IgnoreApps {
		if ignore != "" && strings.EqualFold(front.Name, ignore) {
			return
		}
	}
	entry.App, entry.AppPath = front.Name, front.Path
	c.mu.Lock()
	recent := *entry
	c.last = &recent
	c.mu.Unlock()
	c.add(entry, cfg)
}

func (c *Clipboard) read(cfg *store.Config) *ClipEntry {
	now := time.Now()
	if files, err := c.Source.ReadFiles(); err == nil && len(files) > 0 {
		return &ClipEntry{ID: hashText("files:" + strings.Join(files, "\n")), Kind: "files", Files: files, Time: now}
	}
	if text := c.Source.ReadText(); strings.TrimSpace(text) != "" {
		if len(text) > maxClipText {
			text = text[:maxClipText]
		}
		return &ClipEntry{ID: hashText("text:" + text), Kind: "text", Text: text, Size: int64(len(text)), Time: now}
	}
	if cfg.Clipboard.Images && c.Source.HasImage() {
		data := c.Source.ReadImage()
		if len(data) == 0 {
			return nil
		}
		e := &ClipEntry{Time: now}
		if c.saveImage(e, data) != nil {
			return nil
		}
		return e
	}
	return nil
}

// saveImage 把图片存进历史的目录，填上类型、编号、位置、大小和尺寸。
func (c *Clipboard) saveImage(e *ClipEntry, data []byte) error {
	e.Kind, e.ID = "image", hashText("image:"+string(data))
	e.Image = filepath.Join(c.Dir, "clipboard", e.ID+".png")
	e.Size = int64(len(data))
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		e.W, e.H = cfg.Width, cfg.Height
	}
	return os.WriteFile(e.Image, data, 0o600)
}

// Put 直接记下一条，不经过系统剪贴板（测试用）。图片放在 image 里，会存成文件。
func (c *Clipboard) Put(e ClipEntry, image []byte) error {
	_ = os.MkdirAll(filepath.Join(c.Dir, "clipboard"), 0o700)
	switch {
	case len(image) > 0:
		if err := c.saveImage(&e, image); err != nil {
			return err
		}
	case len(e.Files) > 0:
		e.Kind, e.ID = "files", hashText("files:"+strings.Join(e.Files, "\n"))
	default:
		e.Kind, e.ID, e.Size = "text", hashText("text:"+e.Text), int64(len(e.Text))
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	c.add(&e, c.Config())
	return nil
}

func imageSize(path string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// ClipThumbPath 是剪贴板里一张图片的缩略图放在哪：就在原图旁边，删原图时一起删。
func ClipThumbPath(image string) string {
	return strings.TrimSuffix(image, filepath.Ext(image)) + ".thumb.png"
}

func removeImage(path string) {
	if path == "" {
		return
	}
	_ = os.Remove(path)
	_ = os.Remove(ClipThumbPath(path))
}

func hashText(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:8])
}

// add 写入一条历史。相同内容不重复记录，只提到最前面；还记着最早是从哪个应用复制的。
func (c *Clipboard) add(e *ClipEntry, cfg *store.Config) {
	e.prepare()
	c.mu.Lock()
	defer c.mu.Unlock()
	if i := slices.IndexFunc(c.entries, func(x *ClipEntry) bool { return x.ID == e.ID }); i >= 0 {
		old := c.entries[i]
		e.Pinned = old.Pinned
		if old.App != "" {
			e.App, e.AppPath = old.App, old.AppPath
		}
		c.entries = slices.Delete(c.entries, i, i+1)
	}
	c.entries = slices.Insert(c.entries, 0, e)
	c.prune(cfg)
	c.scheduleSave()
}

// prune 按数量和时间淘汰，置顶的不淘汰。
func (c *Clipboard) prune(cfg *store.Config) {
	deadline := time.Now().AddDate(0, 0, -cfg.Clipboard.MaxDays)
	kept := c.entries[:0:0]
	count := 0
	for _, e := range c.entries {
		if !e.Pinned && (count >= cfg.Clipboard.MaxItems || e.Time.Before(deadline)) {
			removeImage(e.Image)
			continue
		}
		kept = append(kept, e)
		count++
	}
	c.entries = kept
}

func (c *Clipboard) scheduleSave() {
	if c.Changed != nil {
		go c.Changed()
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	c.timer = time.AfterFunc(time.Second, func() { _ = c.Flush() })
}

// Flush 立即写盘。
func (c *Clipboard) Flush() error {
	c.mu.RLock()
	raw, err := json.Marshal(c.entries)
	c.mu.RUnlock()
	if err != nil {
		return err
	}
	return store.WriteFileAtomic(c.file(), raw)
}

// Recent 返回 within 时间内复制的内容（文字、图片或文件），用于唤出时自动带入。只带入一次。
func (c *Clipboard) Recent(within time.Duration) *ClipEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last == nil || within <= 0 || time.Since(c.last.Time) > within {
		return nil
	}
	e := c.last
	c.last = nil
	return e
}

// Clear 清空历史（置顶的保留）。
func (c *Clipboard) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := c.entries[:0:0]
	for _, e := range c.entries {
		if e.Pinned {
			kept = append(kept, e)
		} else {
			removeImage(e.Image)
		}
	}
	c.entries = kept
	c.scheduleSave()
}

// Search 实现 core.Provider。
func (c *Clipboard) Search(_ context.Context, req *core.Request) []core.Item {
	text := strings.TrimSpace(req.Text)
	lower := strings.ToLower(text)
	c.mu.RLock()
	defer c.mu.RUnlock()

	var pinned, rest []core.Item
	for i, e := range c.entries {
		score := 1 - float64(i)*0.0001 // 没有输入时按时间排序
		var highlights []int
		if text != "" {
			r := e.target.Match(req.Query)
			switch {
			case r.OK && r.Score > 0:
				score, highlights = r.Score, r.Positions
			case e.Kind == "text" && strings.Contains(strings.ToLower(e.Text), lower):
				score = 0.5 - float64(i)*0.0001
			default:
				continue
			}
		}
		it := c.item(e)
		it.Score, it.Highlights = score, highlights
		if e.Pinned {
			it.Score += 0.3
			pinned = append(pinned, it)
		} else {
			rest = append(rest, it)
		}
	}
	return append(pinned, rest...)
}

func (c *Clipboard) item(e *ClipEntry) core.Item {
	id := e.ID
	sub := humanTime(e.Time)
	if e.App != "" {
		sub += " · " + e.App
	}
	it := core.Item{
		ID:       "clipboard:" + id,
		Title:    truncate(e.label(), 200),
		Subtitle: sub,
		Source:   "clipboard",
		Ephem:    true,
		Pinned:   e.Pinned,
	}
	paste := core.Action{Type: core.ActionPaste, Title: "粘贴到当前窗口"}
	cp := core.Action{Type: core.ActionCopy, Title: "复制"}
	switch e.Kind {
	case "image":
		it.Icon = "svg:image"
		it.Subtitle = sub + " · " + HumanSize(e.Size)
		paste.Image, cp.Image = e.Image, e.Image
		it.Preview = &core.Preview{Type: "image", URL: "image:" + e.Image, Info: HumanSize(e.Size)}
	case "files":
		it.Icon = "file:" + e.Files[0]
		paste.Files, cp.Files = e.Files, e.Files
		it.Preview = &core.Preview{Type: "text", Text: strings.Join(e.Files, "\n"), Info: fmt.Sprintf("%d 个文件", len(e.Files))}
	default:
		it.Icon = "svg:text"
		paste.Text, cp.Text = e.Text, e.Text
		it.Preview = &core.Preview{Type: "text", Text: truncate(e.Text, 20000), Info: HumanSize(e.Size)}
	}
	pinTitle := "置顶"
	if e.Pinned {
		pinTitle = "取消置顶"
	}
	it.Actions = []core.Action{paste, cp}
	if e.Kind == "text" && scriptsLooksOpenable(strings.TrimSpace(e.Text)) {
		it.Actions = append(it.Actions, core.Action{Type: core.ActionOpen, Title: "打开", Target: strings.TrimSpace(e.Text)})
	}
	it.Actions = append(it.Actions,
		core.Action{Type: core.ActionFunc, Title: pinTitle, Shortcut: "mod+shift+p", KeepOpen: true, Fn: func(_ context.Context, r *core.Run) error {
			c.togglePin(id)
			r.Refresh()
			return nil
		}},
		core.Action{Type: core.ActionFunc, Title: "删除这条", Shortcut: "mod+backspace", KeepOpen: true, Fn: func(_ context.Context, r *core.Run) error {
			c.remove(id)
			r.Refresh()
			return nil
		}},
		core.Action{Type: core.ActionFunc, Title: "清空历史", KeepOpen: true, Confirm: "确定清空剪贴板历史？置顶的内容会保留。", Fn: func(_ context.Context, r *core.Run) error {
			c.Clear()
			r.Refresh()
			return nil
		}},
	)
	return it
}

func scriptsLooksOpenable(s string) bool {
	return !strings.ContainsAny(s, " \n\t") && (strings.Contains(s, "://") || IsPathInput(s))
}

func (c *Clipboard) togglePin(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.entries {
		if e.ID == id {
			e.Pinned = !e.Pinned
			break
		}
	}
	c.scheduleSave()
}

func (c *Clipboard) remove(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i := slices.IndexFunc(c.entries, func(e *ClipEntry) bool { return e.ID == id }); i >= 0 {
		removeImage(c.entries[i].Image)
		c.entries = slices.Delete(c.entries, i, i+1)
	}
	c.scheduleSave()
}

func humanTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	}
	return t.Format("2006-01-02")
}

// ClipView 是剪贴板页面里的一条。
type ClipView struct {
	ID    string   `json:"id"`
	Kind  string   `json:"kind"`
	Label string   `json:"label"`
	Text  string   `json:"text,omitempty"` // 预览用，过长时截断
	Image string   `json:"image,omitempty"`
	Thumb string   `json:"thumb,omitempty"` // 图片的缩略图（Clips.List 填）
	W     int      `json:"w,omitempty"`
	H     int      `json:"h,omitempty"`
	Files []string `json:"files,omitempty"`
	// FileIcons 是前几个文件的图标（Clips.List 填）。
	FileIcons []string `json:"fileIcons,omitempty"`
	Size      string   `json:"size,omitempty"`
	Chars     int      `json:"chars,omitempty"`
	Lines     int      `json:"lines,omitempty"`
	App       string   `json:"app,omitempty"`
	// AppIcon 是来源应用的图标（Clips.List 按 AppPath 填）。
	AppIcon string `json:"appIcon,omitempty"`
	AppPath string `json:"-"`
	Time    int64  `json:"time"`
	When    string `json:"when"`
	Pinned  bool   `json:"pinned,omitempty"`
}

// Entries 列出历史：置顶的在前，其余按时间；query 不为空时按匹配程度（也能按来源应用找）。
// kind 为空表示全部，pinned 只看置顶的。
func (c *Clipboard) Entries(query, kind string, limit int) []ClipView {
	q := match.NewQuery(strings.TrimSpace(query))
	lower := strings.ToLower(strings.TrimSpace(query))
	c.mu.RLock()
	defer c.mu.RUnlock()
	type scored struct {
		v     ClipView
		score float64
	}
	var list []scored
	for i, e := range c.entries {
		if kind == "pinned" && !e.Pinned || kind != "" && kind != "pinned" && e.Kind != kind {
			continue
		}
		score := 1 - float64(i)*0.0001
		if lower != "" {
			r := e.target.Match(q)
			switch {
			case r.OK && r.Score > 0:
				score = r.Score
			case e.Kind == "text" && strings.Contains(strings.ToLower(e.Text), lower):
				score = 0.5 - float64(i)*0.0001
			case e.App != "" && strings.Contains(strings.ToLower(e.App), lower):
				score = 0.3 - float64(i)*0.0001
			default:
				continue
			}
		}
		if e.Pinned {
			score += 2
		}
		v := ClipView{
			ID: e.ID, Kind: e.Kind, Label: truncate(e.label(), 200), Image: e.Image, W: e.W, H: e.H, Files: e.Files, Size: HumanSize(e.Size),
			App: e.App, AppPath: e.AppPath, Time: e.Time.UnixMilli(), When: humanTime(e.Time), Pinned: e.Pinned,
		}
		if e.Kind == "text" {
			v.Text, v.Chars, v.Lines = truncate(e.Text, 20000), utf8.RuneCountInString(e.Text), strings.Count(strings.TrimRight(e.Text, "\n"), "\n")+1
		}
		list = append(list, scored{v, score})
	}
	slices.SortStableFunc(list, func(a, b scored) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return 0
	})
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	out := make([]ClipView, len(list))
	for i, x := range list {
		out[i] = x.v
	}
	return out
}

// Entry 返回一条历史的完整内容。
func (c *Clipboard) Entry(id string) (ClipEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, e := range c.entries {
		if e.ID == id {
			return *e, true
		}
	}
	return ClipEntry{}, false
}

// TogglePin 置顶或取消置顶一条。
func (c *Clipboard) TogglePin(id string) { c.togglePin(id) }

// Remove 删除一条。
func (c *Clipboard) Remove(id string) { c.remove(id) }
