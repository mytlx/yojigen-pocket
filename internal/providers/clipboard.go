package providers

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io/fs"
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
	// Favorite 是收藏：排在最前面，不会被自动清理，也不占历史的条数。早先叫置顶，存盘时沿用 pinned 这个名字。
	Favorite bool `json:"pinned,omitempty"`
	// Note 是收藏时写的备注，可以搜。
	Note string `json:"note,omitempty"`
	// MaskOverride 是单条手动打码覆盖：空按规则自动判断，"on" 强制打码，"off" 强制显示明文。
	MaskOverride string `json:"mask,omitempty"`
	target       *match.Target
	noteTarget *match.Target
	chars      int
	lines      int
	lowerText  string
	lowerNote  string
	lowerApp   string
}

// ClipSource 读取系统剪贴板。
type ClipSource interface {
	ReadText() string
	ReadImage() []byte
	ReadFiles() ([]string, error)
	HasImage() bool
}

// Clipboard 记录剪贴板历史，可搜索、可收藏。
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
	// loadErr 是历史文件读不出来的原因。这时不往回写，免得把还能恢复的历史覆盖成空的。
	loadErr error
}

// Suppress 在接下来的一段时间里不记录剪贴板变化。
func (c *Clipboard) Suppress(d time.Duration) {
	c.suppressUntil.Store(time.Now().Add(d).UnixMilli())
}

const (
	maxClipText  = 1 << 20
	maxClipImage = 32 << 20
)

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
// 文件读不出来（没有权限之类）时记下原因，之后不往回写；内容坏了时先把原文件改名留作备份，再从空历史开始。
// 以前两种情况都当成没有历史，退出时把空列表写回去，原来的历史和收藏就被覆盖了。
// 返回的错误只用来记日志：历史有问题也不影响启动。
func (c *Clipboard) Load() error {
	_ = os.MkdirAll(filepath.Join(c.Dir, "clipboard"), 0o700)
	raw, err := os.ReadFile(c.file())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		c.mu.Lock()
		c.loadErr = fmt.Errorf("剪贴板历史读不出来，这次运行不保存历史：%w", err)
		c.mu.Unlock()
		return c.loadErr
	}
	var entries []*ClipEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		if rerr := store.BackupBroken(c.file()); rerr != nil {
			c.mu.Lock()
			c.loadErr = fmt.Errorf("剪贴板历史文件损坏（%v），备份也没成功，这次运行不保存历史：%w", err, rerr)
			c.mu.Unlock()
			return c.loadErr
		}
		return fmt.Errorf("剪贴板历史文件损坏，已改名备份（clipboard.json.broken-…），从空历史开始：%w", err)
	}
	for _, e := range entries {
		e.prepare()
		if e.Kind == "image" && e.W == 0 {
			e.W, e.H = imageSize(e.Image) // 早先记下的图片没有尺寸
		}
	}
	c.mu.Lock()
	c.entries = entries
	changed := c.pruneLocked()
	kept := slices.Clone(c.entries)
	c.mu.Unlock()
	if changed {
		c.mu.Lock()
		c.scheduleSave()
		c.mu.Unlock()
	}
	c.removeOrphanImages(kept)
	return nil
}

// removeOrphanImages 删掉图片目录里历史已经不引用的图片（和缩略图）。
// 以前「不记录这些应用」里复制的图片会先存盘再被过滤掉，历史里没有它，清空历史也删不到。
// 只在历史文件读得好好的时候调用；按文件名比对，数据目录换过位置也不会误删。
func (c *Clipboard) removeOrphanImages(entries []*ClipEntry) {
	keep := map[string]bool{}
	for _, e := range entries {
		if e.Image != "" {
			keep[filepath.Base(e.Image)] = true
			keep[filepath.Base(ClipThumbPath(e.Image))] = true
		}
	}
	dir := filepath.Join(c.Dir, "clipboard")
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, f := range files {
		if f.IsDir() || !strings.EqualFold(filepath.Ext(f.Name()), ".png") || keep[f.Name()] {
			continue
		}
		_ = os.Remove(filepath.Join(dir, f.Name()))
	}
}

func (e *ClipEntry) prepare() {
	e.target = match.Prepare(truncate(e.label(), 200))
	e.noteTarget = nil
	if strings.TrimSpace(e.Note) != "" {
		e.noteTarget = match.Prepare(e.Note)
	}
	if e.Kind == "text" {
		e.chars = utf8.RuneCountInString(e.Text)
		e.lines = strings.Count(strings.TrimRight(e.Text, "\n"), "\n") + 1
		e.lowerText = strings.ToLower(e.Text)
	} else {
		e.chars, e.lines, e.lowerText = 0, 0, ""
	}
	e.lowerNote = strings.ToLower(e.Note)
	e.lowerApp = strings.ToLower(e.App)
}

// matchScore 看一条历史和搜索词对不对得上：内容、备注、来源应用都算。对不上返回 false。
func (e *ClipEntry) matchScore(q match.Query, lower string, i int) (float64, []int, bool) {
	if r := e.target.Match(q); r.OK && r.Score > 0 {
		return r.Score, r.Positions, true
	}
	if e.noteTarget != nil {
		if r := e.noteTarget.Match(q); r.OK && r.Score > 0 {
			return r.Score * 0.9, nil, true
		}
	}
	tail := float64(i) * 0.0001
	switch {
	case e.Kind == "text" && strings.Contains(e.lowerText, lower):
		return 0.5 - tail, nil, true
	case e.lowerNote != "" && strings.Contains(e.lowerNote, lower):
		return 0.45 - tail, nil, true
	case e.lowerApp != "" && strings.Contains(e.lowerApp, lower):
		return 0.3 - tail, nil, true
	}
	return 0, nil, false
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
		lastPrune := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			if time.Since(lastPrune) > time.Hour {
				lastPrune = time.Now()
				c.Prune() // 一直没有新复制时，过期的历史也要按时清掉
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
	if cfg.Clipboard.Paused {
		return
	}
	// 先看是从哪个应用复制的，再读内容：被忽略的应用复制的东西一点都不读，图片也不会存到磁盘上。
	front := platform.FrontApp()
	for _, ignore := range cfg.Clipboard.IgnoreApps {
		if ignore != "" && strings.EqualFold(front.Name, ignore) {
			return
		}
	}
	entry := c.read(cfg)
	if entry == nil {
		return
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
		// 先基于原始全文算去重哈希，再按字节截断，避免不同超长文本因前缀相同被错误去重。
		id := hashText("text:" + text)
		origSize := int64(len(text))
		text = truncateBytes(text, maxClipText)
		return &ClipEntry{ID: id, Kind: "text", Text: text, Size: origSize, Time: now}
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
	if len(data) > maxClipImage {
		return errors.New("剪贴板图片超过 32 MB 上限")
	}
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
		origSize := int64(len(e.Text))
		id := hashText("text:" + e.Text)
		e.Text = truncateBytes(e.Text, maxClipText)
		e.Kind, e.ID, e.Size = "text", id, origSize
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
		e.Favorite, e.Note, e.MaskOverride = old.Favorite, old.Note, old.MaskOverride
		if old.App != "" {
			e.App, e.AppPath = old.App, old.AppPath
		}
		c.entries = slices.Delete(c.entries, i, i+1)
		e.prepare()
	}
	c.entries = slices.Insert(c.entries, 0, e)
	c.prune(cfg)
	c.scheduleSave()
}

// Prune 按现在的设置淘汰过期和超出条数的历史。改短保留天数后、以及长时间没有新复制时也要清，不能等下一次复制。
func (c *Clipboard) Prune() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pruneLocked() {
		c.scheduleSave()
	}
}

// pruneLocked 按当前配置淘汰，返回有没有删掉东西。调用方持有锁。
func (c *Clipboard) pruneLocked() bool {
	if c.Config == nil {
		return false
	}
	before := len(c.entries)
	c.prune(c.Config())
	return len(c.entries) != before
}

// prune 按数量和时间淘汰。收藏的不淘汰，也不算在条数里。
func (c *Clipboard) prune(cfg *store.Config) {
	deadline := time.Now().AddDate(0, 0, -cfg.Clipboard.MaxDays)
	kept := c.entries[:0:0]
	count := 0
	for _, e := range c.entries {
		if e.Favorite {
			kept = append(kept, e)
			continue
		}
		if count >= cfg.Clipboard.MaxItems || e.Time.Before(deadline) {
			removeImage(e.Image)
			if c.last != nil && c.last.ID == e.ID {
				c.last = nil
			}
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

// Flush 立即写盘。历史文件当初没读出来时不写，保留原文件。
func (c *Clipboard) Flush() error {
	c.mu.RLock()
	if c.loadErr != nil {
		err := c.loadErr
		c.mu.RUnlock()
		return err
	}
	entries := c.entries
	if entries == nil {
		entries = []*ClipEntry{}
	}
	raw, err := json.Marshal(entries)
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

// Clear 清空历史（收藏的保留）。
func (c *Clipboard) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := c.entries[:0:0]
	for _, e := range c.entries {
		if e.Favorite {
			kept = append(kept, e)
		} else {
			removeImage(e.Image)
		}
	}
	c.entries = kept
	c.last = nil // 清空以后，唤出时也不再带入刚才复制的内容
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
			sc, pos, ok := e.matchScore(req.Query, lower, i)
			if !ok {
				continue
			}
			score, highlights = sc, pos
		}
		it := c.item(e)
		it.Score, it.Highlights = score, highlights
		if e.Favorite {
			it.Score += 0.3
			pinned = append(pinned, it)
		} else {
			rest = append(rest, it)
		}
	}
	return append(pinned, rest...)
}

func (c *Clipboard) maskState(e *ClipEntry, cfg *store.Config) (masked bool, reason string) {
	if e.Kind != "text" {
		return false, ""
	}
	switch e.MaskOverride {
	case "on":
		return true, "手动打码"
	case "off":
		return false, ""
	}
	if cfg != nil && cfg.Clipboard.MaskSensitive {
		if _, label, ok := DetectSensitive(e.Text, cfg.Clipboard.MaskRules); ok {
			return true, label
		}
	}
	return false, ""
}

// ToggleMask 切换单条记录的打码状态，返回切换后是否处于打码状态。
func (c *Clipboard) ToggleMask(id string) bool {
	var cfg *store.Config
	if c.Config != nil {
		cfg = c.Config()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.entries {
		if e.ID == id {
			currentlyMasked, _ := c.maskState(e, cfg)
			if currentlyMasked {
				e.MaskOverride = "off"
				c.scheduleSave()
				return false
			}
			e.MaskOverride = "on"
			c.scheduleSave()
			return true
		}
	}
	return false
}

func (c *Clipboard) item(e *ClipEntry) core.Item {
	id := e.ID
	var cfg *store.Config
	if c.Config != nil {
		cfg = c.Config()
	}
	masked, maskReason := c.maskState(e, cfg)
	sub := humanTime(e.Time)
	if e.App != "" {
		sub += " · " + e.App
	}
	if e.Note != "" {
		sub = e.Note + " · " + sub
	}
	title := truncate(e.label(), 200)
	if masked {
		title = MaskText(e.label())
		sub = "已打码 · " + maskReason + " · " + sub
	}
	it := core.Item{
		ID:       "clipboard:" + id,
		Title:    title,
		Subtitle: sub,
		Source:   "clipboard",
		Ephem:    true,
		Pinned:   e.Favorite,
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
		previewText := truncate(e.Text, 20000)
		if masked {
			it.Icon = "svg:eye-off"
			previewText = MaskText(e.Text) + "\n\n（回车仍会粘贴原始内容，⌘/Ctrl+K 可取消打码）"
		}
		it.Preview = &core.Preview{Type: "text", Text: previewText, Info: HumanSize(e.Size)}
	}
	it.Actions = []core.Action{paste, cp}
	if !masked && e.Kind == "text" {
		if ts, ok := TimestampHint(e.Text); ok {
			it.Subtitle = "时间 " + ts + " · " + it.Subtitle
			it.Actions = append(it.Actions, core.Action{Type: core.ActionCopy, Title: "复制本地时间（" + ts + "）", Text: ts})
		}
		if clean, removed, ok := CleanTrackingURL(e.Text); ok {
			it.Actions = append(it.Actions, core.Action{Type: core.ActionCopy, Title: fmt.Sprintf("清洗追踪参数并复制（去 %d 项）", removed), Text: clean})
		}
		if col, ok := ColorHint(e.Text); ok {
			it.Subtitle = "颜色 " + col + " · " + it.Subtitle
		}
	}
	if e.Kind == "text" && !masked && scriptsLooksOpenable(strings.TrimSpace(e.Text)) {
		it.Actions = append(it.Actions, core.Action{Type: core.ActionOpen, Title: "打开", Target: strings.TrimSpace(e.Text)})
	}
	if e.Kind == "text" {
		maskTitle := "设为打码"
		if masked {
			maskTitle = "取消打码"
		}
		it.Actions = append(it.Actions, core.Action{Type: core.ActionFunc, Title: maskTitle, KeepOpen: true, Fn: func(_ context.Context, r *core.Run) error {
			if c.ToggleMask(id) {
				r.Toast("已设为打码显示")
			} else {
				r.Toast("已取消打码")
			}
			r.Refresh()
			return nil
		}})
	}
	favTitle := "收藏"
	if e.Favorite {
		favTitle = "取消收藏"
	}
	it.Actions = append(it.Actions,
		core.Action{Type: core.ActionFunc, Title: favTitle, Shortcut: "mod+s", KeepOpen: true, Fn: func(_ context.Context, r *core.Run) error {
			c.ToggleFavorite(id)
			r.Refresh()
			return nil
		}},
		core.Action{Type: core.ActionFunc, Title: "删除这条", Shortcut: "mod+backspace", KeepOpen: true, Fn: func(_ context.Context, r *core.Run) error {
			c.remove(id)
			r.Refresh()
			return nil
		}},
		core.Action{Type: core.ActionFunc, Title: "清空历史", KeepOpen: true, Confirm: "确定清空剪贴板历史？收藏的内容会保留。", Fn: func(_ context.Context, r *core.Run) error {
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

// ToggleFavorite 收藏或取消收藏一条。取消收藏时从现在重新算保留的天数，排到历史最前面，
// 免得一取消就因为太久以前复制的被清理掉。返回切换后是不是收藏着。
func (c *Clipboard) ToggleFavorite(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.entries, func(e *ClipEntry) bool { return e.ID == id })
	if i < 0 {
		return false
	}
	e := c.entries[i]
	e.Favorite = !e.Favorite
	if !e.Favorite {
		e.Time = time.Now()
		c.entries = slices.Insert(slices.Delete(c.entries, i, i+1), 0, e)
		c.prune(c.Config())
	}
	c.scheduleSave()
	return e.Favorite
}

// SetNote 给一条写备注。写了备注的同时收藏它，免得过些天被清理掉；备注清空不影响收藏。
func (c *Clipboard) SetNote(id, note string) {
	note = strings.TrimSpace(note)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.entries {
		if e.ID == id {
			e.Note = truncate(note, 200)
			if e.Note != "" {
				e.Favorite = true
			}
			e.prepare()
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
	if c.last != nil && c.last.ID == id {
		c.last = nil // 删掉的这条，唤出时也不再带入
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
	// Favorite 是收藏着，Note 是备注。
	Favorite bool   `json:"favorite,omitempty"`
	Note     string `json:"note,omitempty"`
	// 隐私打码与非侵入式增强信息。
	Masked       bool   `json:"masked,omitempty"`
	MaskReason   string `json:"maskReason,omitempty"`
	MaskedText   string `json:"maskedText,omitempty"`
	MaskOverride string `json:"maskOverride,omitempty"`
	Timestamp    string `json:"timestamp,omitempty"`
	CleanURL     string `json:"cleanUrl,omitempty"`
	CleanRemoved int    `json:"cleanRemoved,omitempty"`
}

// Entries 列出历史：收藏的在前，其余按时间；query 不为空时按匹配程度（也能按备注、来源应用找）。
// kind 为空表示全部，favorite 只看收藏的。
func (c *Clipboard) Entries(query, kind string, limit int) []ClipView {
	return c.EntriesBetween(query, kind, time.Time{}, time.Time{}, limit)
}

// EntriesBetween 和 Entries 一样，只列出复制时间在 [since, until) 之间的；零值表示不限。
// 先仅对轻量指针做过滤、打分、排序与截断，再为最终返回页构造 ClipView，大幅降低大历史搜索开销。
func (c *Clipboard) EntriesBetween(query, kind string, since, until time.Time, limit int) []ClipView {
	q := match.NewQuery(strings.TrimSpace(query))
	lower := strings.ToLower(strings.TrimSpace(query))
	c.mu.RLock()
	defer c.mu.RUnlock()
	type scored struct {
		e     *ClipEntry
		score float64
	}
	var list []scored
	for i, e := range c.entries {
		if kind == "favorite" && !e.Favorite || kind != "" && kind != "favorite" && e.Kind != kind {
			continue
		}
		if !since.IsZero() && e.Time.Before(since) || !until.IsZero() && !e.Time.Before(until) {
			continue
		}
		score := 1 - float64(i)*0.0001
		if lower != "" {
			sc, _, ok := e.matchScore(q, lower, i)
			if !ok {
				continue
			}
			score = sc
		}
		if e.Favorite {
			score += 2
		}
		list = append(list, scored{e, score})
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
	var cfg *store.Config
	if c.Config != nil {
		cfg = c.Config()
	}
	out := make([]ClipView, len(list))
	for i, x := range list {
		e := x.e
		v := ClipView{
			ID: e.ID, Kind: e.Kind, Label: truncate(e.label(), 200), Image: e.Image, W: e.W, H: e.H, Files: e.Files, Size: HumanSize(e.Size),
			App: e.App, AppPath: e.AppPath, Time: e.Time.UnixMilli(), When: humanTime(e.Time), Favorite: e.Favorite, Note: e.Note,
			MaskOverride: e.MaskOverride,
		}
		if e.Kind == "text" {
			// 列表视图只传前 2400 字（卡片展示与链接解析均足够），预览/继续处理按需取全文，大幅降低 1000 条列表 IPC 序列化开销。
			v.Text = truncate(e.Text, 2400)
			if e.chars > 0 || e.Text == "" {
				v.Chars, v.Lines = e.chars, e.lines
			} else {
				v.Chars, v.Lines = utf8.RuneCountInString(e.Text), strings.Count(strings.TrimRight(e.Text, "\n"), "\n")+1
			}
			if masked, reason := c.maskState(e, cfg); masked {
				v.Masked, v.MaskReason = true, reason
				v.MaskedText = MaskText(e.Text)
				v.Label = MaskText(e.label())
			} else {
				if ts, ok := TimestampHint(e.Text); ok {
					v.Timestamp = ts
				}
				if clean, removed, ok := CleanTrackingURL(e.Text); ok {
					v.CleanURL, v.CleanRemoved = clean, removed
				}
			}
		}
		out[i] = v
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

// Remove 删除一条。
func (c *Clipboard) Remove(id string) { c.remove(id) }

// truncateBytes 把 s 截到不超过 n 个字节，并且不把一个字截成两半（中文、表情都是多字节的）。
func truncateBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
