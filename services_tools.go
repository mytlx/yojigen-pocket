package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/providers"
	"yojigen-pocket/internal/store"
)

// --- 本地媒体服务 ---
//
// 视频、音频和 PDF 要能拖动进度、按范围读取，自定义协议做不到，
// 所以在本机回环地址上开一个只读的小服务，地址带随机口令防止其他网页访问。

type mediaServer struct {
	base  string
	token string
	cache string
	srv   *http.Server
}

func (m *mediaServer) close() {
	if m == nil || m.srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = m.srv.Shutdown(ctx)
}

func (a *App) startMedia() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		logError("loopback", "启动本机回环服务失败：%v", err)
		return
	}
	raw := make([]byte, 16)
	_, _ = rand.Read(raw)
	m := &mediaServer{
		base:  "http://" + ln.Addr().String(),
		token: hex.EncodeToString(raw),
		cache: a.paths.Cache,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/"+m.token+"/file", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := r.URL.Query().Get("p")
		if p == "" || !filepath.IsAbs(p) || !m.allowed(p) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, p)
	})
	m.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	a.media = m
	go func() { _ = m.srv.Serve(ln) }()
}

func (m *mediaServer) allowed(p string) bool {
	if rel, err := filepath.Rel(m.cache, p); err == nil && !strings.HasPrefix(rel, "..") {
		return true
	}
	return providers.MediaAllowed(p)
}

// url 返回界面可以加载的地址；服务没起来时为空。
func (m *mediaServer) url(p string) string {
	if m == nil || p == "" {
		return ""
	}
	return m.base + "/" + m.token + "/file?p=" + url.QueryEscape(p)
}

// --- 文件：高级搜索、预览和属性 ---

// Finder 是高级搜索和文件预览的服务。
type Finder struct {
	a  *App
	mu sync.Mutex
	// cancel 取消上一次还没结束的搜索；每个窗口各算各的。
	cancel map[int]context.CancelFunc
}

// FinderInfo 是高级搜索页打开时需要的东西。
type FinderInfo struct {
	Kinds   []FinderKind `json:"kinds"`
	Engine  string       `json:"engine"`
	Note    string       `json:"note"`
	Preview bool         `json:"preview"`
	Meta    bool         `json:"meta"`
	Scope   string       `json:"scope"`
	Scopes  bool         `json:"scopes"` // 这个系统上能不能选搜索范围
}

// FinderKind 是一个类型筛选。
type FinderKind struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Icon  string `json:"icon"`
	// Exts 是这个类型包含的扩展名（不带点），右键菜单里可以复制。
	Exts []string `json:"exts,omitempty"`
}

// OpenFullDisk 打开系统设置里的“完全磁盘访问权限”。
func (f *Finder) OpenFullDisk() { platform.OpenFullDiskAccessSettings() }

// PickFolders 弹出系统目录选择对话框，供高级搜索选择「指定搜索」或「排除」的文件夹（支持多选）。
func (f *Finder) PickFolders(ctx context.Context, title string) ([]string, error) {
	if strings.TrimSpace(title) == "" {
		title = "选择文件夹"
	}
	f.a.blurPaused.Store(true)
	defer f.a.blurPaused.Store(false)
	dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    mygo.CallerWindow(ctx),
		Title:     title,
		Directory: true,
		Multiple:  true,
	})
	if err != nil {
		return nil, err
	}
	return dirs, nil
}

// Info 返回类型筛选、当前引擎和界面偏好。
func (f *Finder) Info() FinderInfo {
	cfg := f.a.config.Get()
	out := FinderInfo{Preview: cfg.Files.FindPreview, Meta: cfg.Files.FindMeta, Scope: cfg.Files.FindScope, Scopes: isDarwin}
	out.Engine, out.Note = f.a.files.FindEngine()
	for _, k := range providers.FileKinds {
		out.Kinds = append(out.Kinds, FinderKind{ID: k.ID, Title: k.Title, Icon: f.a.engine.NormalizeIcon(k.Icon), Exts: providers.KindExts(k.ID)})
	}
	return out
}

// Search 执行一次搜索。同一个窗口发起新的搜索时，上一次会被取消。
func (f *Finder) Search(ctx context.Context, req providers.FindRequest) providers.FindResult {
	win := 0
	if w := mygo.CallerWindow(ctx); w != nil {
		win = w.ID()
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	f.mu.Lock()
	if f.cancel == nil {
		f.cancel = map[int]context.CancelFunc{}
	}
	if prev := f.cancel[win]; prev != nil {
		prev()
	}
	f.cancel[win] = cancel
	f.mu.Unlock()
	defer cancel()
	if req.Scope == "" {
		req.Scope = f.a.config.Get().Files.FindScope
	}
	res := f.a.files.Find(ctx, req)
	for i := range res.Items {
		res.Items[i].Icon = f.a.engine.NormalizeIcon(res.Items[i].Icon)
	}
	// macOS：没有“完全磁盘访问”时，系统会把其他应用数据目录里的结果去掉（聚焦自己搜得到，这里搜不到）。
	if res.Engine == "spotlight" && !platform.FullDiskAccess() {
		res.Hint = "disk"
	}
	return res
}

// Detail 返回一个文件的预览内容和属性。
func (f *Finder) Detail(path string) *providers.FileDetail { return f.a.fileDetail(path) }

func (a *App) fileDetail(path string) *providers.FileDetail {
	d := providers.Detail(path)
	d.Icon = a.engine.NormalizeIcon(d.Icon)
	switch d.Kind {
	case "image", "video", "audio", "pdf":
		d.URL = a.media.url(path)
		if d.URL == "" {
			if d.Kind == "image" {
				d.URL = a.engine.NormalizeIcon("image:" + path)
			} else {
				d.Kind = "none"
			}
		}
	}
	return d
}

// Thumbnail 向系统要一张预览图（Office 文档、播放不了的视频等），返回图片地址；系统给不出时为空。
func (f *Finder) Thumbnail(ctx context.Context, path string) string {
	dir := filepath.Join(f.a.paths.Cache, "thumbs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	out, err := platform.Thumbnail(ctx, path, dir, 900)
	if err != nil {
		return ""
	}
	store.TouchCache(out) // 记下最近用过，清理缓存时留着它
	return f.a.media.url(out)
}

// SetPanes 记住预览区和属性区的开关。where 是 find（高级搜索）或 panel（搜索框）。
func (f *Finder) SetPanes(where string, preview, meta bool) error {
	err := f.a.config.Update(func(cfg *store.Config) {
		if where == "panel" {
			cfg.Appearance.ShowPreview, cfg.Appearance.ShowMeta = preview, meta
		} else {
			cfg.Files.FindPreview, cfg.Files.FindMeta = preview, meta
		}
	})
	if err == nil {
		f.a.configApplied()
	}
	return err
}

// SetScope 记住搜索范围。
func (f *Finder) SetScope(scope string) error {
	if scope != "all" {
		scope = "home"
	}
	return f.a.config.Update(func(cfg *store.Config) { cfg.Files.FindScope = scope })
}

// Open 打开文件；Reveal 在文件夹里显示它；CopyPath / CopyFile 复制路径或文件本身。
func (f *Finder) Open(path string) error { return f.a.host.OpenTarget(path) }

// Reveal 在文件夹中显示。
func (f *Finder) Reveal(path string) { f.a.host.Reveal(path) }

// RunAsAdmin 以管理员身份运行程序、脚本或快捷方式（只在 Windows 上）。用户在确认框里点“否”不算出错。
func (f *Finder) RunAsAdmin(path string) error {
	if !providers.CanRunAsAdmin(path) {
		return errors.New("这个文件不能以管理员身份运行")
	}
	if err := platform.StartFileAsAdmin(path); err != nil && !errors.Is(err, platform.ErrAdminCanceled) {
		return err
	}
	return nil
}

// Properties 打开系统的“属性”窗口（只在 Windows 上）。
func (f *Finder) Properties(path string) error { return platform.ShowProperties(path) }

// CopyPath 复制路径。
func (f *Finder) CopyPath(path string) { f.a.host.CopyText(path) }

// CopyFile 复制文件本身。
func (f *Finder) CopyFile(path string) error { return f.a.host.CopyFiles([]string{path}) }

// CopyImage 把图片的内容放进剪贴板，可以直接贴进聊天窗口或文档。
func (f *Finder) CopyImage(path string) error { return f.a.host.CopyImageFile(path) }

// OpenWith 让用户选一个应用来打开。
func (f *Finder) OpenWith(path string) error {
	f.a.blurPaused.Store(true)
	defer f.a.blurPaused.Store(false)
	return openWith(path)
}

// Trash 把文件移到废纸篓（回收站）。移不了就报错，不会退而求其次直接删除。
func (f *Finder) Trash(path string) error {
	if !filepath.IsAbs(path) || filepath.Dir(path) == path {
		return errors.New("没有指定文件")
	}
	if err := mygo.Shell.TrashItem(path); err != nil {
		logWarn("finder", "移到废纸篓失败：%v", err)
		return errors.New("移到废纸篓失败：" + err.Error())
	}
	return nil
}

// ClipboardText 返回剪贴板里的文字（搜索框右键菜单的“粘贴”）。
func (f *Finder) ClipboardText() string { return f.a.host.ReadClipboardText() }

// --- 计算器 ---

// CalcEntry 是一条计算历史。
type CalcEntry struct {
	ID     string `json:"id"`
	Expr   string `json:"expr"`
	Result string `json:"result"`
	Time   int64  `json:"time"`
}

const maxCalcHistory = 500

type calcHistory struct {
	mu      sync.Mutex
	file    string
	entries []CalcEntry
}

func (h *calcHistory) load() {
	raw, err := os.ReadFile(h.file)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_ = json.Unmarshal(raw, &h.entries)
}

func (h *calcHistory) save() {
	raw, _ := json.Marshal(h.entries)
	_ = os.WriteFile(h.file, raw, 0o600)
}

// add 记一条；和最近一条相同的不重复记。
func (h *calcHistory) add(expr, result string) {
	expr, result = strings.TrimSpace(expr), strings.TrimSpace(result)
	if expr == "" || result == "" || expr == result {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if n := len(h.entries); n > 0 && h.entries[0].Expr == expr && h.entries[0].Result == result {
		h.entries[0].Time = time.Now().UnixMilli()
		h.save()
		return
	}
	h.entries = append([]CalcEntry{{ID: providers.NewUUID(), Expr: expr, Result: result, Time: time.Now().UnixMilli()}}, h.entries...)
	if len(h.entries) > maxCalcHistory {
		h.entries = h.entries[:maxCalcHistory]
	}
	h.save()
}

func (h *calcHistory) list() []CalcEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]CalcEntry, len(h.entries))
	copy(out, h.entries)
	return out
}

func (h *calcHistory) remove(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, e := range h.entries {
		if e.ID == id {
			h.entries = append(h.entries[:i:i], h.entries[i+1:]...)
			break
		}
	}
	h.save()
}

func (h *calcHistory) clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = nil
	h.save()
}

// Calc 是计算器页的服务。
type Calc struct{ a *App }

// Eval 逐行计算。
func (c *Calc) Eval(lines []string) []providers.CalcLine {
	if len(lines) > 2000 {
		lines = lines[:2000]
	}
	return providers.EvaluateLines(lines)
}

// History 返回计算历史，最近的在前。
func (c *Calc) History() []CalcEntry { return c.a.calcHistory.list() }

// Record 记一条历史（在页面里复制结果或按回车时）。
func (c *Calc) Record(expr, result string) []CalcEntry {
	c.a.calcHistory.add(expr, result)
	return c.a.calcHistory.list()
}

// Remove 删除一条历史。
func (c *Calc) Remove(id string) []CalcEntry {
	c.a.calcHistory.remove(id)
	return c.a.calcHistory.list()
}

// Clear 清空历史。
func (c *Calc) Clear() { c.a.calcHistory.clear() }

// --- 剪贴板历史 ---

// Clips 是剪贴板页的服务。
type Clips struct{ a *App }

// List 列出历史。kind：空 | favorite | text | image | files。
// since、until 是毫秒时间戳，只列这段时间里复制的；0 表示不限。
func (c *Clips) List(query, kind string, since, until int64) []providers.ClipView {
	var from, to time.Time
	if since > 0 {
		from = time.UnixMilli(since)
	}
	if until > 0 {
		to = time.UnixMilli(until)
	}
	list := c.a.clipboard.EntriesBetween(query, kind, from, to, 1000)
	for i := range list {
		if p := list[i].Image; p != "" {
			list[i].Image = iconURL("image", p)
			list[i].Thumb = iconURL("thumb", p)
		}
		if list[i].AppPath != "" {
			list[i].AppIcon = iconURL("file", list[i].AppPath)
		}
		for _, f := range list[i].Files[:min(len(list[i].Files), 3)] {
			list[i].FileIcons = append(list[i].FileIcons, iconURL("file", f))
		}
	}
	return list
}

func (c *Clips) put(id string) error {
	e, ok := c.a.clipboard.Entry(id)
	if !ok {
		return errors.New("这条记录已经不在了")
	}
	switch e.Kind {
	case "image":
		return c.a.host.CopyImageFile(e.Image)
	case "files":
		return c.a.host.CopyFiles(e.Files)
	}
	c.a.host.CopyText(e.Text)
	return nil
}

// Copy 把一条放回剪贴板。
func (c *Clips) Copy(id string) error { return c.put(id) }

// Paste 把一条粘贴到之前的窗口：
//   - 在主窗口里会先收起自己；
//   - 在贴边抽屉 / 光标浮窗里按 hideAfterPaste 与图钉状态决定隐藏或保持显示，并把焦点还给原窗口（含主窗口里的翻译框）粘贴；
//   - 在普通独立窗口里只是复制（它不知道该贴到哪）。
func (c *Clips) Paste(ctx context.Context, id string) (bool, error) {
	if err := c.put(id); err != nil {
		return false, err
	}
	w := mygo.CallerWindow(ctx)
	if w == nil {
		return false, nil
	}
	if c.a.isOverlayWindow(w) {
		hide := c.a.config.Get().Clipboard.HideAfterPaste && !c.a.overlayPinned.Load()
		c.a.overlayMu.Lock()
		target := c.a.overlayTarget
		c.a.overlayMu.Unlock()
		c.a.overlayPasting.Store(true)
		go func() {
			defer func() {
				time.Sleep(180 * time.Millisecond)
				c.a.overlayPasting.Store(false)
			}()
			if hide {
				c.a.hideOverlay(false)
			}
			c.a.restoreOverlayTarget(target)
			time.Sleep(55 * time.Millisecond)
			var err error
			if target.kind == "panel" || target.kind == "detached" {
				err = platform.SendPasteHere()
			} else {
				err = c.a.host.PasteToFront()
			}
			if err != nil {
				c.a.host.Notify("已复制到剪贴板", "无法自动粘贴："+err.Error())
			}
		}()
		return true, nil
	}
	if w.ID() != c.a.panel.ID() {
		return false, nil
	}
	c.a.host.HidePanel()
	if err := c.a.host.PasteToFront(); err != nil {
		c.a.host.Notify("已复制到剪贴板", "无法自动粘贴："+err.Error())
		return false, nil
	}
	return true, nil
}

// HideOverlay 关闭（隐藏复用）剪贴板快捷浮窗并把焦点还回之前的窗口。
func (c *Clips) HideOverlay() { c.a.hideOverlay(true) }

// SetOverlayPinned 切换剪贴板快捷浮窗的临时图钉状态（钉住后失焦与粘贴都不自动隐藏）。
func (c *Clips) SetOverlayPinned(pinned bool) { c.a.setOverlayPinned(pinned) }

// OverlayPinned 返回剪贴板快捷浮窗当前是否被图钉钉住。
func (c *Clips) OverlayPinned() bool { return c.a.overlayPinned.Load() }

// OverlayResizeStart 开始拖拽调整剪贴板快捷浮窗的大小。
func (c *Clips) OverlayResizeStart(ctx context.Context) {
	c.a.overlayResizeStart(mygo.CallerWindow(ctx))
}

// OverlayResizeMove 按拖动的边缘（n/s/w/e 或角）更新剪贴板快捷浮窗的位置和大小。
func (c *Clips) OverlayResizeMove(ctx context.Context, edge string, dx, dy int) {
	c.a.overlayResizeMove(mygo.CallerWindow(ctx), edge, dx, dy)
}

// OverlayResizeEnd 结束拖拽调整；save 为 true 时将尺寸持久化到配置，否则恢复拖动前尺寸。
func (c *Clips) OverlayResizeEnd(ctx context.Context, save bool) {
	c.a.overlayResizeEnd(mygo.CallerWindow(ctx), save)
}

// Text 返回一条文字记录的完整内容。
func (c *Clips) Text(id string) string {
	e, _ := c.a.clipboard.Entry(id)
	return e.Text
}

// ToggleFavorite 收藏或取消收藏，返回切换后是不是收藏着。
func (c *Clips) ToggleFavorite(id string) bool { return c.a.clipboard.ToggleFavorite(id) }

// ToggleMask 切换单条记录的打码状态，返回切换后是否打码。
func (c *Clips) ToggleMask(id string) bool { return c.a.clipboard.ToggleMask(id) }

// Paused 报告剪贴板记录是否已手动暂停。
func (c *Clips) Paused() bool { return c.a.config.Get().Clipboard.Paused }

// SetPaused 设置剪贴板记录暂停/恢复。
func (c *Clips) SetPaused(paused bool) error {
	return c.a.setClipboardPaused(paused)
}

// CopyText 复制指定文本（如清洗追踪参数后的链接、本地时间字符串）。
func (c *Clips) CopyText(text string) { c.a.host.CopyText(text) }

// SetNote 写备注（同时收藏）；空字符串清掉备注。
func (c *Clips) SetNote(id, note string) { c.a.clipboard.SetNote(id, note) }

// Remove 删除一条。
func (c *Clips) Remove(id string) { c.a.clipboard.Remove(id) }

// Clear 清空历史（收藏的保留）。
func (c *Clips) Clear() { c.a.clipboard.Clear() }

// ImageFile 返回一张图片存在哪里（交给文字识别）。
func (c *Clips) ImageFile(id string) string {
	e, _ := c.a.clipboard.Entry(id)
	return e.Image
}

// Reveal 在文件夹里显示这一条的文件（文件取第一个）。
func (c *Clips) Reveal(id string) {
	if e, ok := c.a.clipboard.Entry(id); ok && len(e.Files) > 0 {
		c.a.host.HidePanel()
		revealPath(e.Files[0])
	}
}

// SaveImage 把一张图片另存到别处。返回存到了哪里，取消时是空字符串。
func (c *Clips) SaveImage(ctx context.Context, id string) (string, error) {
	e, ok := c.a.clipboard.Entry(id)
	if !ok || e.Image == "" {
		return "", errors.New("这条记录已经不在了")
	}
	c.a.blurPaused.Store(true)
	defer c.a.blurPaused.Store(false)
	dir, _ := mygo.App.Path(mygo.PathPictures)
	dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: "保存图片", DefaultPath: filepath.Join(dir, "图片 "+e.Time.Format("2006-01-02 15.04.05")+".png"),
		Filters: []mygo.FileFilter{{Name: "PNG 图片", Extensions: []string{"png"}}},
	})
	if err != nil || dst == "" {
		return "", err
	}
	data, err := os.ReadFile(e.Image)
	if err != nil {
		return "", err
	}
	return dst, store.WriteFileAtomic(dst, data)
}

// --- 文本片段 ---

// Snippets 是文本片段页与设置页的服务。
type Snippets struct{ a *App }

// List 按关键词与分组列出文本片段。
func (s *Snippets) List(query, group string) []providers.Snippet {
	return s.a.snippets.Filter(query, group)
}

// Groups 返回去重排序后的非空子目录分组列表。
func (s *Snippets) Groups() []string { return s.a.snippets.Groups() }

// Fields 返回片段中的动态参数字段定义。
func (s *Snippets) Fields(id string) []core.Field { return s.a.snippets.Fields(id) }

// Save 新建或更新指定分组下的片段，返回保存后的新 ID。
func (s *Snippets) Save(oldID, group, name, body string) (string, error) {
	id, err := s.a.snippets.SaveInGroup(oldID, group, name, body)
	if err == nil {
		ResultsChanged.Broadcast(struct{}{})
	}
	return id, err
}

// Delete 删除文本片段并清理空分组目录。
func (s *Snippets) Delete(id string) error {
	err := s.a.snippets.Delete(id)
	if err == nil {
		ResultsChanged.Broadcast(struct{}{})
	}
	return err
}

// Copy 展开变量与动态参数并复制到剪贴板。
func (s *Snippets) Copy(id string, args map[string]string) error {
	sn, ok := s.a.snippets.Get(id)
	if !ok {
		return errors.New("找不到这个片段")
	}
	text, _ := providers.ExpandTemplateWith(sn.Body, s.a.host.ReadClipboardText(), args)
	s.a.host.CopyText(text)
	return nil
}

// Paste 展开变量与动态参数后复制并粘贴回原焦点窗口（含 {cursor} 光标回移）。
func (s *Snippets) Paste(ctx context.Context, id string, args map[string]string) (bool, error) {
	sn, ok := s.a.snippets.Get(id)
	if !ok {
		return false, errors.New("找不到这个片段")
	}
	text, cursorBack := providers.ExpandTemplateWith(sn.Body, s.a.host.ReadClipboardText(), args)
	s.a.host.CopyText(text)
	w := mygo.CallerWindow(ctx)
	if w == nil {
		return false, nil
	}
	if s.a.isOverlayWindow(w) {
		hide := s.a.config.Get().Snippets.HideAfterPaste && !s.a.overlayPinned.Load()
		s.a.overlayMu.Lock()
		target := s.a.overlayTarget
		s.a.overlayMu.Unlock()
		s.a.overlayPasting.Store(true)
		go func() {
			defer func() {
				time.Sleep(180 * time.Millisecond)
				s.a.overlayPasting.Store(false)
			}()
			if hide {
				s.a.hideOverlay(false)
			}
			s.a.restoreOverlayTarget(target)
			time.Sleep(55 * time.Millisecond)
			var err error
			if target.kind == "panel" || target.kind == "detached" {
				err = platform.SendPasteHere()
			} else {
				err = s.a.host.PasteToFront()
			}
			if err != nil {
				s.a.host.Notify("已复制到剪贴板", "无法自动粘贴："+err.Error())
				return
			}
			if cursorBack > 0 {
				providers.MoveCaretLeft(cursorBack)
			}
		}()
		return true, nil
	}
	if w.ID() != s.a.panel.ID() {
		return false, nil
	}
	s.a.host.HidePanel()
	if err := s.a.host.PasteToFront(); err != nil {
		s.a.host.Notify("已复制到剪贴板", "无法自动粘贴："+err.Error())
		return false, nil
	}
	if cursorBack > 0 {
		go providers.MoveCaretLeft(cursorBack)
	}
	return true, nil
}

// HideOverlay 关闭快捷浮窗并还原焦点。
func (s *Snippets) HideOverlay() { s.a.hideOverlay(true) }

// SetOverlayPinned 切换快捷浮窗图钉状态。
func (s *Snippets) SetOverlayPinned(pinned bool) { s.a.setOverlayPinned(pinned) }

// OverlayPinned 返回快捷浮窗是否被图钉钉住。
func (s *Snippets) OverlayPinned() bool { return s.a.overlayPinned.Load() }

// --- Windows 工具 ---

// WinTools 是 Windows 工具页的服务。
type WinTools struct{ a *App }

// WinToolsInfo 是页面打开时需要的东西。
type WinToolsInfo struct {
	Available bool `json:"available"`
}

// Info 报告这些工具在当前系统上能不能运行。
func (w *WinTools) Info() WinToolsInfo { return WinToolsInfo{Available: w.a.wintools.Available()} }

// Search 按原名、中文名或说明模糊搜索。
func (w *WinTools) Search(query string) []providers.WinTool { return w.a.wintools.Find(query) }

// Run 打开一个工具。
func (w *WinTools) Run(name string) error { return w.a.wintools.Launch(name) }

// RunAs 运行一个工具，admin 为 true 时以管理员身份（Windows 会弹出用户账户控制的确认框）。
func (w *WinTools) RunAs(name string, admin bool) error { return w.a.wintools.LaunchAs(name, admin) }
