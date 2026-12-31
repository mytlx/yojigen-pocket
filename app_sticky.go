package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/match"
	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/sticky"
)

const (
	stickyCollapsedH = 36
	stickyMargin     = 12
)

// clampStickyBounds 将便利贴矩形限制在工作区内（拔掉外接显示器也不会飞出屏幕外）。
func clampStickyBounds(b, wa mygo.Rectangle, collapsed bool) mygo.Rectangle {
	maxW := sticky.MaxWidth
	if wa.Width > 0 && wa.Width < maxW {
		maxW = wa.Width
	}
	minW := min(sticky.MinWidth, maxW)
	w := b.Width
	if w <= 0 {
		w = sticky.DefaultWidth
	}
	w = max(minW, min(w, maxW))

	h := stickyCollapsedH
	if !collapsed {
		maxH := sticky.MaxHeight
		if wa.Height > 0 && wa.Height < maxH {
			maxH = wa.Height
		}
		minH := min(sticky.MinHeight, maxH)
		h = b.Height
		if h <= 0 {
			h = sticky.DefaultHeight
		}
		h = max(minH, min(h, maxH))
	}

	x, y := b.X, b.Y
	if wa.Width > 0 {
		if x+w > wa.X+wa.Width {
			x = wa.X + wa.Width - w
		}
		if x < wa.X {
			x = wa.X
		}
	}
	if wa.Height > 0 {
		if y+h > wa.Y+wa.Height {
			y = wa.Y + wa.Height - h
		}
		if y < wa.Y {
			y = wa.Y
		}
	}
	return mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
}

// calcStickyResize 计算便利贴拖边缘/拖角缩放后的矩形；收起状态下仅允许左右调宽。
func calcStickyResize(origin, wa mygo.Rectangle, edge string, dx, dy int, collapsed bool) mygo.Rectangle {
	r := origin
	maxW := sticky.MaxWidth
	if wa.Width > 0 {
		maxW = min(maxW, max(sticky.MinWidth, wa.Width))
	}
	minW := min(sticky.MinWidth, maxW)
	if strings.Contains(edge, "w") {
		right := origin.X + origin.Width
		newW := max(minW, min(origin.Width-dx, maxW))
		r.X = right - newW
		r.Width = newW
	} else if strings.Contains(edge, "e") {
		r.Width = max(minW, min(origin.Width+dx, maxW))
	}
	if collapsed {
		r.Height = stickyCollapsedH
		return r
	}
	maxH := sticky.MaxHeight
	if wa.Height > 0 {
		maxH = min(maxH, max(sticky.MinHeight, wa.Height))
	}
	minH := min(sticky.MinHeight, maxH)
	if strings.Contains(edge, "n") {
		bottom := origin.Y + origin.Height
		newH := max(minH, min(origin.Height-dy, maxH))
		r.Y = bottom - newH
		r.Height = newH
	} else if strings.Contains(edge, "s") {
		r.Height = max(minH, min(origin.Height+dy, maxH))
	}
	return r
}

func displayWorkAreaAt(p mygo.Point) mygo.Rectangle {
	d := mygo.Screen.DisplayNearestPoint(p)
	wa := d.WorkArea
	if wa.Width <= 0 || wa.Height <= 0 {
		wa = d.Bounds
	}
	return wa
}

type stickyWin struct {
	id           string
	win          *mygo.Window
	clickThrough bool
	dragOrigin   mygo.Point
	resizeOrigin mygo.Rectangle
	resizeWA     mygo.Rectangle
	resizeEdge   string
	resizing     bool
}

type stickyManager struct {
	a       *App
	store   *sticky.Store
	mu      sync.Mutex
	byID    map[string]*stickyWin
	byWinID map[int]*stickyWin
	hidden  atomic.Bool
}

func newStickyManager(a *App) *stickyManager {
	return &stickyManager{
		a:       a,
		store:   sticky.Open(filepath.Join(a.paths.Data, "stickies.json")),
		byID:    map[string]*stickyWin{},
		byWinID: map[int]*stickyWin{},
	}
}

func (m *stickyManager) restoreOpen() {
	for _, n := range m.store.List() {
		if n.Open {
			_ = m.mount(n, false)
		}
	}
}

func (m *stickyManager) broadcastChanged() {
	StickyChanged.Broadcast(struct{}{})
	m.a.windowsChanged()
}

func (m *stickyManager) create(text, color string) (sticky.Note, error) {
	cursor := mygo.Screen.CursorScreenPoint()
	wa := displayWorkAreaAt(cursor)
	lines := max(1, len(strings.Split(text, "\n")))
	w := sticky.DefaultWidth
	h := sticky.DefaultHeight
	if text != "" {
		h = min(max(sticky.DefaultHeight, lines*22+76), 460)
	}
	offset := (m.openCount() % 6) * 26
	x := wa.X + (wa.Width-w)/2 + offset
	y := wa.Y + (wa.Height-h)/2 + offset
	b := clampStickyBounds(mygo.Rectangle{X: x, Y: y, Width: w, Height: h}, wa, false)
	n := m.store.Create(text, color, b.X, b.Y, b.Width, b.Height)
	if err := m.mount(n, true); err != nil {
		return sticky.Note{}, err
	}
	m.broadcastChanged()
	return n, nil
}

func (m *stickyManager) openExisting(id string) error {
	m.mu.Lock()
	sw := m.byID[id]
	m.mu.Unlock()
	if sw != nil && sw.win != nil && !sw.win.IsDestroyed() {
		sw.win.Page().SetMemoryTarget(mygo.MemoryNormal)
		sw.win.Page().Resume()
		sw.win.Show()
		sw.win.Focus()
		mygo.App.Focus()
		return nil
	}
	n, ok := m.store.SetOpen(id, true)
	if !ok {
		return errors.New("找不到这条便利贴")
	}
	if err := m.mount(n, true); err != nil {
		return err
	}
	m.broadcastChanged()
	return nil
}

func (m *stickyManager) mount(n sticky.Note, focus bool) error {
	wa := displayWorkAreaAt(mygo.Point{X: n.X + n.Width/2, Y: n.Y + n.Height/2})
	b := clampStickyBounds(mygo.Rectangle{X: n.X, Y: n.Y, Width: n.Width, Height: n.Height}, wa, n.Collapsed)
	glass := platform.GlassSupported()
	radius := 0
	if glass {
		radius = 10
	}
	opts := mygo.WindowOptions{
		Title:         "便利贴",
		URL:           "/sticky.html?id=" + n.ID,
		X:             b.X,
		Y:             b.Y,
		Width:         b.Width,
		Height:        b.Height,
		MinWidth:      sticky.MinWidth,
		MinHeight:     stickyCollapsedH,
		Hidden:        true,
		Frameless:     true,
		Transparent:   glass,
		CornerRadius:  radius,
		AlwaysOnTop:   n.AlwaysOnTop,
		SkipTaskbar:   true,
		DisableShadow: false,
		DisableResize: true,
	}
	if !glass {
		opts.BackgroundColor = "light-dark(#f4f5f7, #1d1f24)"
	}
	win := newWindow(opts)
	sw := &stickyWin{id: n.ID, win: win}
	m.mu.Lock()
	m.byID[n.ID] = sw
	m.byWinID[win.ID()] = sw
	m.mu.Unlock()
	m.hidden.Store(false)

	win.SetBounds(b)
	win.SetOpacity(n.Opacity)
	win.SetVisibleOnAllWorkspaces(n.AllSpaces)
	win.OnReadyToShow(func() {
		win.SetBounds(b)
		if focus {
			win.Show()
			win.Focus()
			mygo.App.Focus()
		} else {
			win.ShowInactive()
		}
		m.a.windowsChanged()
	})
	win.OnClosed(func() {
		m.mu.Lock()
		delete(m.byID, n.ID)
		delete(m.byWinID, win.ID())
		m.mu.Unlock()
		m.broadcastChanged()
	})
	return nil
}

func (m *stickyManager) byWindow(win *mygo.Window) *stickyWin {
	if win == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.byWinID[win.ID()]
}

func (m *stickyManager) openCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.byID)
}

func (m *stickyManager) hasClickThrough() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, sw := range m.byID {
		if sw.clickThrough {
			return true
		}
	}
	return false
}

func (m *stickyManager) closeWin(id string) {
	m.mu.Lock()
	sw := m.byID[id]
	m.mu.Unlock()
	if sw != nil && sw.win != nil && !sw.win.IsDestroyed() {
		sw.win.Close()
	}
}

func (m *stickyManager) archive(id string) {
	m.store.Archive(id)
	m.closeWin(id)
	m.broadcastChanged()
}

func (m *stickyManager) deletePermanent(id string) {
	m.store.Delete(id)
	m.closeWin(id)
	m.broadcastChanged()
}

func (m *stickyManager) toggleAllVisible() {
	m.mu.Lock()
	list := make([]*stickyWin, 0, len(m.byID))
	for _, sw := range m.byID {
		list = append(list, sw)
	}
	m.mu.Unlock()
	if len(list) == 0 {
		return
	}
	hide := !m.hidden.Load()
	m.hidden.Store(hide)
	for _, sw := range list {
		if sw.win == nil || sw.win.IsDestroyed() {
			continue
		}
		if hide {
			sw.win.Hide()
			sw.win.Page().SetMemoryTarget(mygo.MemoryLow)
			sw.win.Page().Suspend(nil)
		} else {
			sw.win.Page().SetMemoryTarget(mygo.MemoryNormal)
			sw.win.Page().Resume()
			sw.win.ShowInactive()
		}
	}
	if hide {
		debug.FreeOSMemory()
	}
}

func (m *stickyManager) resetClickThrough() {
	m.mu.Lock()
	list := make([]*stickyWin, 0, len(m.byID))
	for _, sw := range m.byID {
		if sw.clickThrough {
			sw.clickThrough = false
			list = append(list, sw)
		}
	}
	m.mu.Unlock()
	for _, sw := range list {
		n, ok := m.store.Update(sw.id, func(n *sticky.Note) {
			n.ClickThrough = false
		})
		if sw.win != nil && !sw.win.IsDestroyed() {
			sw.win.SetIgnoreMouseEvents(false)
			if ok {
				sw.win.SetOpacity(n.Opacity)
				_ = StickyUpdated.Emit(sw.win, n)
			}
		}
	}
	m.broadcastChanged()
}

func (m *stickyManager) search(req *core.Request) []core.Item {
	notes := m.store.List()
	text := strings.TrimSpace(req.Text)
	var out []core.Item
	for i, n := range notes {
		title := sticky.TitleOf(n.Text)
		if text == "" {
			if i >= 12 {
				break
			}
			out = append(out, m.searchItem(n, title, 0.95-float64(i)*0.002))
			continue
		}
		t := match.Prepare(n.Text)
		if r := t.Match(req.Query); r.OK && r.Score > 0 {
			out = append(out, m.searchItem(n, title, r.Score))
		}
	}
	return out
}

func (m *stickyManager) searchItem(n sticky.Note, title string, score float64) core.Item {
	state := "已归档"
	if n.Open {
		state = "贴在桌面"
	}
	id := n.ID
	return core.Item{
		ID:          "sticky:" + n.ID,
		Title:       title,
		Subtitle:    state,
		Icon:        "svg:sticky",
		Source:      "sticky",
		SourceLabel: "便利贴",
		Score:       score,
		Preview:     &core.Preview{Type: "text", Text: n.Text},
		Actions: []core.Action{
			{Type: core.ActionFunc, Title: "打开便利贴", Fn: func(context.Context, *core.Run) error {
				return m.openExisting(id)
			}},
		},
	}
}

// --- Sticky RPC 服务 ---

// Sticky 是桌面便利贴窗体与管理页调用的后端服务。
type Sticky struct{ a *App }

// Info 返回当前便利贴窗口对应的数据。
func (s *Sticky) Info(ctx context.Context) (sticky.Note, error) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil {
		return sticky.Note{}, errors.New("找不到便利贴")
	}
	n, ok := s.a.stickies.store.Get(sw.id)
	if !ok {
		return sticky.Note{}, errors.New("便利贴已不存在")
	}
	n.ClickThrough = sw.clickThrough
	return n, nil
}

// List 返回全部便利贴（桌面打开的与已归档的）。
func (s *Sticky) List() []sticky.Note {
	list := s.a.stickies.store.List()
	s.a.stickies.mu.Lock()
	for i := range list {
		if sw := s.a.stickies.byID[list[i].ID]; sw != nil {
			list[i].ClickThrough = sw.clickThrough
		}
	}
	s.a.stickies.mu.Unlock()
	return list
}

// Create 新建一张桌面便利贴。
func (s *Sticky) Create(text, color string) (sticky.Note, error) {
	return s.a.stickies.create(text, color)
}

// CreateFromClipboard 使用系统剪贴板文字新建便利贴（若剪贴板为空则建空白便利贴）。
func (s *Sticky) CreateFromClipboard() (sticky.Note, error) {
	return s.a.stickies.create(strings.TrimSpace(mygo.Clipboard.ReadText()), "")
}

// CreateFromClip 将指定剪贴板历史文字条目贴成便利贴。
func (s *Sticky) CreateFromClip(clipID string) (sticky.Note, error) {
	e, ok := s.a.clipboard.Entry(clipID)
	if !ok || e.Kind != "text" || strings.TrimSpace(e.Text) == "" {
		return sticky.Note{}, errors.New("这条记录不是可贴的文字")
	}
	return s.a.stickies.create(e.Text, "")
}

// Open 将指定便利贴重新贴回桌面或置前聚焦。
func (s *Sticky) Open(id string) error { return s.a.stickies.openExisting(id) }

// UpdateText 更新便利贴正文并原子保存。
func (s *Sticky) UpdateText(ctx context.Context, text string) error {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil {
		return errors.New("找不到便利贴")
	}
	if _, ok := s.a.stickies.store.Update(sw.id, func(n *sticky.Note) { n.Text = text }); !ok {
		return errors.New("便利贴已不存在")
	}
	StickyChanged.Broadcast(struct{}{})
	return nil
}

// UpdateColor 更新便利贴底色（预设或自定义 #RRGGBB）。
func (s *Sticky) UpdateColor(ctx context.Context, color string) (sticky.Note, error) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil {
		return sticky.Note{}, errors.New("找不到便利贴")
	}
	n, ok := s.a.stickies.store.Update(sw.id, func(n *sticky.Note) { n.Color = color })
	if !ok {
		return sticky.Note{}, errors.New("便利贴已不存在")
	}
	n.ClickThrough = sw.clickThrough
	StickyChanged.Broadcast(struct{}{})
	return n, nil
}

// SetCollapsed 切换卷帘收起 / 展开状态并调整窗口高度。
func (s *Sticky) SetCollapsed(ctx context.Context, collapsed bool) (sticky.Note, error) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil {
		return sticky.Note{}, errors.New("找不到便利贴")
	}
	n, ok := s.a.stickies.store.Update(sw.id, func(n *sticky.Note) { n.Collapsed = collapsed })
	if !ok {
		return sticky.Note{}, errors.New("便利贴已不存在")
	}
	if sw.win != nil && !sw.win.IsDestroyed() {
		cur := sw.win.Bounds()
		wa := displayWorkAreaAt(mygo.Point{X: cur.X + cur.Width/2, Y: cur.Y + 18})
		target := mygo.Rectangle{X: cur.X, Y: cur.Y, Width: cur.Width, Height: n.Height}
		if collapsed {
			target.Height = stickyCollapsedH
		}
		b := clampStickyBounds(target, wa, collapsed)
		sw.win.SetBounds(b)
	}
	n.ClickThrough = sw.clickThrough
	StickyChanged.Broadcast(struct{}{})
	return n, nil
}

// SetLocked 切换锁定只读模式（防误触/防选中，仍可拖动）。
func (s *Sticky) SetLocked(ctx context.Context, locked bool) (sticky.Note, error) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil {
		return sticky.Note{}, errors.New("找不到便利贴")
	}
	n, ok := s.a.stickies.store.Update(sw.id, func(n *sticky.Note) { n.Locked = locked })
	if !ok {
		return sticky.Note{}, errors.New("便利贴已不存在")
	}
	n.ClickThrough = sw.clickThrough
	StickyChanged.Broadcast(struct{}{})
	return n, nil
}

// SetClickThrough 开启或关闭鼠标穿透（开启后稍微降低不透明度作为视觉提示，托盘可一键解除）。
func (s *Sticky) SetClickThrough(ctx context.Context, on bool) (sticky.Note, error) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil {
		return sticky.Note{}, errors.New("找不到便利贴")
	}
	s.a.stickies.mu.Lock()
	sw.clickThrough = on
	s.a.stickies.mu.Unlock()
	n, ok := s.a.stickies.store.Get(sw.id)
	if !ok {
		return sticky.Note{}, errors.New("便利贴已不存在")
	}
	n.ClickThrough = on
	if sw.win != nil && !sw.win.IsDestroyed() {
		sw.win.SetIgnoreMouseEvents(on)
		if on {
			sw.win.SetOpacity(min(n.Opacity, 0.78))
		} else {
			sw.win.SetOpacity(n.Opacity)
		}
	}
	s.a.stickies.broadcastChanged()
	if on {
		s.a.host.Notify("便利贴已开启鼠标穿透", "可在系统托盘「桌面便利贴」或命令中取消穿透")
	}
	return n, nil
}

// SetAlwaysOnTop 切换始终置顶。
func (s *Sticky) SetAlwaysOnTop(ctx context.Context, on bool) (sticky.Note, error) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil {
		return sticky.Note{}, errors.New("找不到便利贴")
	}
	n, ok := s.a.stickies.store.Update(sw.id, func(n *sticky.Note) { n.AlwaysOnTop = on })
	if !ok {
		return sticky.Note{}, errors.New("便利贴已不存在")
	}
	if sw.win != nil && !sw.win.IsDestroyed() {
		sw.win.SetAlwaysOnTop(on)
	}
	n.ClickThrough = sw.clickThrough
	return n, nil
}

// SetAllSpaces 切换跨桌面显示。
func (s *Sticky) SetAllSpaces(ctx context.Context, on bool) (sticky.Note, error) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil {
		return sticky.Note{}, errors.New("找不到便利贴")
	}
	n, ok := s.a.stickies.store.Update(sw.id, func(n *sticky.Note) { n.AllSpaces = on })
	if !ok {
		return sticky.Note{}, errors.New("便利贴已不存在")
	}
	if sw.win != nil && !sw.win.IsDestroyed() {
		sw.win.SetVisibleOnAllWorkspaces(on)
	}
	n.ClickThrough = sw.clickThrough
	return n, nil
}

// SetOpacity 设置便利贴透明度（0.35 ~ 1.0）。
func (s *Sticky) SetOpacity(ctx context.Context, opacity float64) (sticky.Note, error) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil {
		return sticky.Note{}, errors.New("找不到便利贴")
	}
	n, ok := s.a.stickies.store.Update(sw.id, func(n *sticky.Note) { n.Opacity = opacity })
	if !ok {
		return sticky.Note{}, errors.New("便利贴已不存在")
	}
	if sw.win != nil && !sw.win.IsDestroyed() {
		if sw.clickThrough {
			sw.win.SetOpacity(min(n.Opacity, 0.78))
		} else {
			sw.win.SetOpacity(n.Opacity)
		}
	}
	n.ClickThrough = sw.clickThrough
	return n, nil
}

// SetFontSize 设置便利贴字号（12 ~ 22）。
func (s *Sticky) SetFontSize(ctx context.Context, size int) (sticky.Note, error) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil {
		return sticky.Note{}, errors.New("找不到便利贴")
	}
	n, ok := s.a.stickies.store.Update(sw.id, func(n *sticky.Note) { n.FontSize = size })
	if !ok {
		return sticky.Note{}, errors.New("便利贴已不存在")
	}
	n.ClickThrough = sw.clickThrough
	return n, nil
}

// DragStart 开始拖动便利贴窗口。
func (s *Sticky) DragStart(ctx context.Context) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil || sw.win == nil || sw.win.IsDestroyed() {
		return
	}
	x, y := sw.win.Position()
	sw.dragOrigin = mygo.Point{X: x, Y: y}
}

// DragMove 移动便利贴窗口。
func (s *Sticky) DragMove(ctx context.Context, dx, dy int) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil || sw.win == nil || sw.win.IsDestroyed() {
		return
	}
	sw.win.SetPosition(sw.dragOrigin.X+dx, sw.dragOrigin.Y+dy)
}

// DragEnd 结束拖动并持久化窗口坐标。
func (s *Sticky) DragEnd(ctx context.Context) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil || sw.win == nil || sw.win.IsDestroyed() {
		return
	}
	x, y := sw.win.Position()
	s.a.stickies.store.Update(sw.id, func(n *sticky.Note) {
		n.X, n.Y = x, y
	})
}

// ResizeStart 开始拖动便利贴边缘缩放。
func (s *Sticky) ResizeStart(ctx context.Context) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil || sw.win == nil || sw.win.IsDestroyed() {
		return
	}
	origin := sw.win.Bounds()
	sw.resizeOrigin = origin
	sw.resizeWA = displayWorkAreaAt(mygo.Point{X: origin.X + origin.Width/2, Y: origin.Y + origin.Height/2})
	sw.resizing = true
}

// ResizeMove 按边缘缩放便利贴窗口。
func (s *Sticky) ResizeMove(ctx context.Context, edge string, dx, dy int) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil || !sw.resizing || sw.win == nil || sw.win.IsDestroyed() {
		return
	}
	n, ok := s.a.stickies.store.Get(sw.id)
	collapsed := ok && n.Collapsed
	sw.resizeEdge = edge
	sw.win.SetBounds(calcStickyResize(sw.resizeOrigin, sw.resizeWA, edge, dx, dy, collapsed))
}

// ResizeEnd 结束缩放并持久化尺寸。
func (s *Sticky) ResizeEnd(ctx context.Context, save bool) {
	sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx))
	if sw == nil || !sw.resizing {
		return
	}
	sw.resizing = false
	if sw.win == nil || sw.win.IsDestroyed() {
		return
	}
	if !save {
		sw.win.SetBounds(sw.resizeOrigin)
		return
	}
	b := sw.win.Bounds()
	s.a.stickies.store.Update(sw.id, func(n *sticky.Note) {
		n.X, n.Y, n.Width = b.X, b.Y, b.Width
		if !n.Collapsed {
			n.Height = b.Height
		}
	})
}

// Archive 关闭当前便利贴（空便签直接删除，有内容归档保留）。
func (s *Sticky) Archive(ctx context.Context) {
	if sw := s.a.stickies.byWindow(mygo.CallerWindow(ctx)); sw != nil {
		s.a.stickies.archive(sw.id)
	}
}

// ArchiveByID 从管理页归档指定便利贴。
func (s *Sticky) ArchiveByID(id string) { s.a.stickies.archive(id) }

// Delete 永久删除指定便利贴。
func (s *Sticky) Delete(id string) { s.a.stickies.deletePermanent(id) }

// ToggleAllVisible 隐藏或显示全部桌面便利贴。
func (s *Sticky) ToggleAllVisible() { s.a.stickies.toggleAllVisible() }

// ResetClickThrough 取消全部便利贴鼠标穿透。
func (s *Sticky) ResetClickThrough() { s.a.stickies.resetClickThrough() }

// HasClickThrough 报告是否存在开启鼠标穿透的便利贴。
func (s *Sticky) HasClickThrough() bool { return s.a.stickies.hasClickThrough() }

// OpenManager 在主窗口打开桌面便利贴管理页。
func (s *Sticky) OpenManager() {
	_ = s.a.openItem("features:sticky", false)
}

var _ = fmt.Sprintf
