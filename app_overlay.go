package main

import (
	"math"
	"net/url"
	"os"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/store"
)

// OverlayShowEvent 在快捷浮窗（贴边抽屉 / 光标浮窗）每次唤出时发送。
type OverlayShowEvent struct {
	Mode   string `json:"mode"` // drawer-right | drawer-left | caret
	Pinned bool   `json:"pinned"`
	Seq    int64  `json:"seq"`
}

type overlayTarget struct {
	kind  string // "panel" | "detached" | "external"
	winID int
}

type overlaySlot struct {
	win          *mygo.Window
	kind         string // "drawer" | "caret"
	ready        bool
	pendingShow  bool
	pendingEv    OverlayShowEvent
	suspendTimer *time.Timer
	destroyTimer *time.Timer
}

func stopOverlayTimers(slot *overlaySlot) {
	if slot == nil {
		return
	}
	if slot.suspendTimer != nil {
		slot.suspendTimer.Stop()
		slot.suspendTimer = nil
	}
	if slot.destroyTimer != nil {
		slot.destroyTimer.Stop()
		slot.destroyTimer = nil
	}
}

type overlayGeom struct {
	DrawerWidth int
	CaretWidth  int
	CaretHeight int
}

var overlaySeq atomic.Int64

const (
	overlayDrawerDefaultW = 360
	overlayDrawerMinW     = 280
	overlayDrawerMaxW     = 640
	overlayCaretDefaultW  = 360
	overlayCaretDefaultH  = 460
	overlayCaretMinW      = 280
	overlayCaretMaxW      = 720
	overlayCaretMinH      = 300
	overlayCaretMaxH      = 900
	overlayCaretMargin    = 12
	overlaySuspendDelay   = 15 * time.Second
	overlayDestroyDelay   = 5 * time.Minute
)

func overlayKindForMode(mode string) string {
	if mode == "caret" {
		return "caret"
	}
	return "drawer"
}

func clampDrawerWidth(wa mygo.Rectangle, want int) int {
	maxW := overlayDrawerMaxW
	if wa.Width > 0 && wa.Width < maxW {
		maxW = wa.Width
	}
	minW := min(overlayDrawerMinW, maxW)
	return max(minW, min(want, maxW))
}

func overlayDrawerWidth(wa mygo.Rectangle, want int) int {
	if want <= 0 {
		want = overlayDrawerDefaultW
	}
	return clampDrawerWidth(wa, want)
}

func overlayCaretSize(wa mygo.Rectangle, wantW, wantH int) (int, int) {
	if wantW <= 0 {
		wantW = overlayCaretDefaultW
	}
	if wantH <= 0 {
		wantH = overlayCaretDefaultH
	}
	maxW := overlayCaretMaxW
	if wa.Width > 0 {
		maxW = min(maxW, max(1, wa.Width-overlayCaretMargin*2))
	}
	minW := min(overlayCaretMinW, maxW)
	maxH := overlayCaretMaxH
	if wa.Height > 0 {
		maxH = min(maxH, max(1, wa.Height-overlayCaretMargin*2))
	}
	minH := min(overlayCaretMinH, maxH)
	return max(minW, min(wantW, maxW)), max(minH, min(wantH, maxH))
}

// calcOverlayBounds 根据浮窗模式、屏幕工作区、锚点坐标和持久化尺寸计算浮窗位置与大小。
// 贴边模式 0px 严丝合缝贴齐工作区；光标模式保留 12px 边距并在底部不足时翻转到锚点上方。
func calcOverlayBounds(mode string, wa mygo.Rectangle, anchor mygo.Point, cfg overlayGeom) mygo.Rectangle {
	switch mode {
	case "drawer-left":
		w := overlayDrawerWidth(wa, cfg.DrawerWidth)
		return mygo.Rectangle{X: wa.X, Y: wa.Y, Width: w, Height: wa.Height}
	case "caret":
		w, h := overlayCaretSize(wa, cfg.CaretWidth, cfg.CaretHeight)
		x := anchor.X + 8
		y := anchor.Y + 12
		if y+h > wa.Y+wa.Height-overlayCaretMargin {
			y = anchor.Y - h - 12
		}
		x = max(wa.X+overlayCaretMargin, min(x, wa.X+wa.Width-w-overlayCaretMargin))
		y = max(wa.Y+overlayCaretMargin, min(y, wa.Y+wa.Height-h-overlayCaretMargin))
		return mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
	default: // drawer-right
		w := overlayDrawerWidth(wa, cfg.DrawerWidth)
		return mygo.Rectangle{X: wa.X + wa.Width - w, Y: wa.Y, Width: w, Height: wa.Height}
	}
}

// calcOverlayResize 根据模式、拖拽起始矩形、屏幕工作区和拖动偏移量计算调整后的浮窗矩形。
func calcOverlayResize(mode string, origin, wa mygo.Rectangle, edge string, dx, dy int) mygo.Rectangle {
	switch mode {
	case "drawer-right":
		if !strings.Contains(edge, "w") {
			return origin
		}
		newW := clampDrawerWidth(wa, origin.Width-dx)
		return mygo.Rectangle{X: wa.X + wa.Width - newW, Y: wa.Y, Width: newW, Height: wa.Height}
	case "drawer-left":
		if !strings.Contains(edge, "e") {
			return origin
		}
		newW := clampDrawerWidth(wa, origin.Width+dx)
		return mygo.Rectangle{X: wa.X, Y: wa.Y, Width: newW, Height: wa.Height}
	case "caret":
		r := origin
		maxW := overlayCaretMaxW
		if wa.Width > 0 {
			maxW = min(maxW, max(1, wa.Width-overlayCaretMargin*2))
		}
		minW := min(overlayCaretMinW, maxW)
		maxH := overlayCaretMaxH
		if wa.Height > 0 {
			maxH = min(maxH, max(1, wa.Height-overlayCaretMargin*2))
		}
		minH := min(overlayCaretMinH, maxH)
		if strings.Contains(edge, "w") {
			right := origin.X + origin.Width
			newW := max(minW, min(origin.Width-dx, maxW))
			r.X = max(wa.X+overlayCaretMargin, right-newW)
			r.Width = right - r.X
		} else if strings.Contains(edge, "e") {
			maxRightW := wa.X + wa.Width - overlayCaretMargin - origin.X
			limitW := min(maxW, max(minW, maxRightW))
			r.Width = max(minW, min(origin.Width+dx, limitW))
		}
		if strings.Contains(edge, "n") {
			bottom := origin.Y + origin.Height
			newH := max(minH, min(origin.Height-dy, maxH))
			r.Y = max(wa.Y+overlayCaretMargin, bottom-newH)
			r.Height = bottom - r.Y
		} else if strings.Contains(edge, "s") {
			maxBottomH := wa.Y + wa.Height - overlayCaretMargin - origin.Y
			limitH := min(maxH, max(minH, maxBottomH))
			r.Height = max(minH, min(origin.Height+dy, limitH))
		}
		return r
	default:
		return origin
	}
}

func overlayAnchorPoint() (mygo.Point, mygo.Rectangle) {
	cursor := mygo.Screen.CursorScreenPoint()
	if cx, cy, ok := platform.CaretScreenPoint(); ok {
		for _, d := range mygo.Screen.Displays() {
			scale := d.ScaleFactor
			if scale <= 0 {
				scale = 1
			}
			lx := int(math.Round(float64(cx) / scale))
			ly := int(math.Round(float64(cy) / scale))
			if lx >= d.Bounds.X && lx <= d.Bounds.X+d.Bounds.Width && ly >= d.Bounds.Y && ly <= d.Bounds.Y+d.Bounds.Height {
				wa := d.WorkArea
				if wa.Width <= 0 || wa.Height <= 0 {
					wa = d.Bounds
				}
				return mygo.Point{X: lx, Y: ly}, wa
			}
		}
	}
	d := mygo.Screen.DisplayNearestPoint(cursor)
	wa := d.WorkArea
	if wa.Width <= 0 || wa.Height <= 0 {
		wa = d.Bounds
	}
	return cursor, wa
}

func (a *App) captureOverlayTarget() overlayTarget {
	if a.panel != nil && !a.panel.IsDestroyed() && a.panel.IsVisible() && a.panel.IsFocused() {
		return overlayTarget{kind: "panel"}
	}
	a.detachedMu.Lock()
	for _, d := range a.detached {
		if d.win != nil && !d.win.IsDestroyed() && d.win.IsVisible() && d.win.IsFocused() {
			id := d.info.ID
			a.detachedMu.Unlock()
			return overlayTarget{kind: "detached", winID: id}
		}
	}
	a.detachedMu.Unlock()
	platform.CaptureFront()
	return overlayTarget{kind: "external"}
}

func (a *App) restoreOverlayTarget(target overlayTarget) {
	switch target.kind {
	case "panel":
		if a.panel != nil && !a.panel.IsDestroyed() && a.panel.IsVisible() {
			a.wakePanel()
			a.panel.Show()
			a.panel.Focus()
			mygo.App.Focus()
		}
	case "detached":
		a.focusWindow(target.winID)
	default:
		platform.RestoreFront()
	}
}

func (a *App) overlayWindowMode(feature string) string {
	cfg := a.config.Get()
	var mode string
	if feature == "snippets" {
		mode = cfg.Snippets.WindowMode
	} else {
		mode = cfg.Clipboard.WindowMode
	}
	switch mode {
	case "drawer-right", "drawer-left", "caret":
		return mode
	default:
		return "panel"
	}
}

func (a *App) overlayMeta(feature, mode string) (title, pageURL string, geom overlayGeom) {
	cfg := a.config.Get()
	icon := "svg:clipboard"
	title = "剪贴板历史"
	geom = overlayGeom{
		DrawerWidth: cfg.Clipboard.DrawerWidth,
		CaretWidth:  cfg.Clipboard.CaretWidth,
		CaretHeight: cfg.Clipboard.CaretHeight,
	}
	if feature == "snippets" {
		title = "文本片段"
		icon = "svg:snippet"
		geom = overlayGeom{
			DrawerWidth: cfg.Snippets.DrawerWidth,
			CaretWidth:  cfg.Snippets.CaretWidth,
			CaretHeight: cfg.Snippets.CaretHeight,
		}
	}
	q := url.Values{}
	q.Set("f", feature)
	q.Set("m", "overlay")
	q.Set("om", mode)
	q.Set("t", title)
	q.Set("i", icon)
	return title, "/feature.html?" + q.Encode(), geom
}

func (a *App) ensureOverlay(feature, mode string) (*overlaySlot, *mygo.Window) {
	kind := overlayKindForMode(mode)
	var old *mygo.Window
	a.overlayMu.Lock()
	if a.overlaySlots == nil {
		a.overlaySlots = map[string]*overlaySlot{}
	}
	if slot := a.overlaySlots[feature]; slot != nil && slot.win != nil && !slot.win.IsDestroyed() {
		if slot.kind == kind {
			win := slot.win
			a.overlayMu.Unlock()
			return slot, win
		}
		// 贴边（直角）与光标（圆角）之间切换时重建浮窗，确保原生 CornerRadius 匹配。
		stopOverlayTimers(slot)
		old = slot.win
		delete(a.overlaySlots, feature)
	}
	a.overlayMu.Unlock()
	if old != nil {
		old.Close()
	}

	cfg := a.config.Get()
	glass := platform.GlassSupported()
	anchor, wa := overlayAnchorPoint()
	title, pageURL, geom := a.overlayMeta(feature, mode)
	b := calcOverlayBounds(mode, wa, anchor, geom)
	radius := 0
	if kind == "caret" {
		radius = panelRadius
	}
	opts := mygo.WindowOptions{
		Title:         title,
		URL:           pageURL,
		X:             b.X,
		Y:             b.Y,
		Width:         b.Width,
		Height:        b.Height,
		MinWidth:      overlayDrawerMinW,
		MinHeight:     overlayCaretMinH,
		Frameless:     true,
		AlwaysOnTop:   true,
		SkipTaskbar:   true,
		Hidden:        true,
		DisableResize: true,
		Transparent:   glass,
		CornerRadius:  radius,
	}
	if glass && cfg.Appearance.Material != "none" {
		opts.Vibrancy = mygo.VibrancyUnderWindow
	} else {
		opts.BackgroundColor = "light-dark(#f4f5f7, #1d1f24)"
	}

	win := newWindow(opts)
	slot := &overlaySlot{win: win, kind: kind}
	win.OnReadyToShow(func() {
		a.overlayMu.Lock()
		cur := a.overlaySlots[feature]
		if cur == nil || cur.win != win {
			a.overlayMu.Unlock()
			return
		}
		cur.ready = true
		shouldShow := cur.pendingShow && a.overlayActive == feature
		ev := cur.pendingEv
		cur.pendingShow = false
		a.overlayMu.Unlock()
		if shouldShow {
			a.presentOverlay(feature, win, ev)
			return
		}
		if !win.IsDestroyed() && !win.IsVisible() {
			win.Page().SetMemoryTarget(mygo.MemoryLow)
			win.Page().Suspend(nil)
		}
	})
	win.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting.Load() {
			a.overlayMu.Lock()
			if cur := a.overlaySlots[feature]; cur != nil && cur.win == win {
				stopOverlayTimers(cur)
				delete(a.overlaySlots, feature)
			}
			a.overlayMu.Unlock()
			return
		}
		if a.isOverlayWindow(win) {
			e.PreventDefault()
			a.hideOverlay(true)
		}
	})
	win.OnBlur(func() {
		if a.overlayPinned.Load() || a.overlayPasting.Load() || a.overlayResizing.Load() || os.Getenv("POCKET_KEEP_OPEN") != "" {
			return
		}
		time.AfterFunc(120*time.Millisecond, func() {
			if a.overlayPinned.Load() || a.overlayPasting.Load() || a.overlayResizing.Load() || os.Getenv("POCKET_KEEP_OPEN") != "" {
				return
			}
			a.overlayMu.Lock()
			active := a.overlayActive
			slot := a.overlaySlots[feature]
			a.overlayMu.Unlock()
			if active == feature && slot != nil && slot.win != nil && !slot.win.IsDestroyed() && slot.win.IsVisible() && !slot.win.IsFocused() {
				a.hideOverlay(false)
			}
		})
	})

	a.overlayMu.Lock()
	if a.overlaySlots == nil {
		a.overlaySlots = map[string]*overlaySlot{}
	}
	a.overlaySlots[feature] = slot
	a.overlayMu.Unlock()
	return slot, win
}

func (a *App) prewarmClipboardOverlay() {
	if a.quitting.Load() {
		return
	}
	mode := a.overlayWindowMode("clipboard")
	if mode == "panel" {
		return
	}
	a.overlayMu.Lock()
	existing := a.overlaySlots["clipboard"]
	alive := existing != nil && existing.win != nil && !existing.win.IsDestroyed()
	a.overlayMu.Unlock()
	if alive {
		return
	}
	a.ensureOverlay("clipboard", mode)
}

func (a *App) presentOverlay(feature string, win *mygo.Window, ev OverlayShowEvent) {
	if win == nil || win.IsDestroyed() {
		return
	}
	mode := a.overlayWindowMode(feature)
	if mode == "panel" {
		mode = "drawer-right"
	}
	_, _, geom := a.overlayMeta(feature, mode)
	anchor, wa := overlayAnchorPoint()
	b := calcOverlayBounds(mode, wa, anchor, geom)
	ev.Mode = mode
	win.SetBounds(b)
	win.SetAlwaysOnTop(true)
	win.Page().SetMemoryTarget(mygo.MemoryNormal)
	win.Page().Resume()
	_ = OverlayShown.Emit(win, ev)
	win.Show()
	win.Focus()
	mygo.App.Focus()
}

func (a *App) scheduleOverlayIdle(feature string, slot *overlaySlot) {
	if slot == nil || slot.win == nil || slot.win.IsDestroyed() {
		return
	}
	win := slot.win
	win.Page().SetMemoryTarget(mygo.MemoryLow)
	a.overlayMu.Lock()
	stopOverlayTimers(slot)
	slot.suspendTimer = time.AfterFunc(overlaySuspendDelay, func() {
		a.overlayMu.Lock()
		cur := a.overlaySlots[feature]
		if cur != slot || slot.win == nil || slot.win.IsDestroyed() || a.overlayActive == feature || a.overlayPinned.Load() {
			a.overlayMu.Unlock()
			return
		}
		slot.suspendTimer = nil
		a.overlayMu.Unlock()
		if !a.quitting.Load() && !win.IsDestroyed() && !win.IsVisible() {
			win.Page().Suspend(nil)
			debug.FreeOSMemory()
		}
	})
	if feature != "clipboard" {
		slot.destroyTimer = time.AfterFunc(overlayDestroyDelay, func() {
			a.overlayMu.Lock()
			cur := a.overlaySlots[feature]
			if cur != slot || slot.win == nil || slot.win.IsDestroyed() || a.overlayActive == feature || a.overlayPinned.Load() {
				a.overlayMu.Unlock()
				return
			}
			stopOverlayTimers(slot)
			delete(a.overlaySlots, feature)
			a.overlayMu.Unlock()
			if !win.IsDestroyed() && !win.IsVisible() {
				win.Close()
				debug.FreeOSMemory()
			}
		})
	}
	a.overlayMu.Unlock()
}

func (a *App) toggleOverlay(feature string) {
	a.overlayMu.Lock()
	active := a.overlayActive
	slot := a.overlaySlots[feature]
	isOpen := slot != nil && slot.win != nil && !slot.win.IsDestroyed() && ((slot.win.IsVisible() && slot.win.IsFocused()) || slot.pendingShow)
	a.overlayMu.Unlock()
	if active == feature && isOpen {
		a.hideOverlay(true)
		return
	}
	a.showOverlay(feature)
}

func (a *App) showOverlay(feature string) {
	mode := a.overlayWindowMode(feature)
	if mode == "panel" {
		mode = "drawer-right"
	}
	type idleItem struct {
		feat string
		slot *overlaySlot
	}
	a.overlayMu.Lock()
	prevActive := a.overlayActive
	var toHide []*mygo.Window
	var toIdle []idleItem
	for k, slot := range a.overlaySlots {
		if k != feature && slot != nil && slot.win != nil && !slot.win.IsDestroyed() {
			slot.pendingShow = false
			if slot.win.IsVisible() {
				toHide = append(toHide, slot.win)
			}
			if slot.ready {
				toIdle = append(toIdle, idleItem{feat: k, slot: slot})
			}
		}
	}
	a.overlayMu.Unlock()

	// 若之前没有活跃浮窗，才记录原焦点目标；浮窗之间直接切换时保留最初目标。
	if prevActive == "" {
		target := a.captureOverlayTarget()
		a.overlayMu.Lock()
		a.overlayTarget = target
		a.overlayMu.Unlock()
	}

	// 浮窗打开期间暂停主窗口的失焦隐藏，绝不把翻译等主窗口顶没。
	a.blurPaused.Store(true)

	// 先置活跃标记再隐藏另一浮窗，避免另一浮窗失焦回调误关当前浮窗。
	a.overlayMu.Lock()
	a.overlayActive = feature
	a.overlayMu.Unlock()
	for _, w := range toHide {
		w.Hide()
	}
	for _, item := range toIdle {
		a.scheduleOverlayIdle(item.feat, item.slot)
	}

	slot, win := a.ensureOverlay(feature, mode)
	ev := OverlayShowEvent{
		Mode:   mode,
		Pinned: a.overlayPinned.Load(),
		Seq:    overlaySeq.Add(1),
	}
	a.overlayMu.Lock()
	stopOverlayTimers(slot)
	ready := slot.ready
	if !ready {
		slot.pendingShow = true
		slot.pendingEv = ev
	}
	a.overlayMu.Unlock()
	if ready {
		a.presentOverlay(feature, win, ev)
	}
}

func (a *App) hideOverlay(restoreFocus bool) {
	type idleItem struct {
		feat string
		slot *overlaySlot
	}
	a.overlayMu.Lock()
	var toHide []*mygo.Window
	var toIdle []idleItem
	for feat, slot := range a.overlaySlots {
		if slot == nil || slot.win == nil || slot.win.IsDestroyed() {
			continue
		}
		slot.pendingShow = false
		if slot.win.IsVisible() {
			toHide = append(toHide, slot.win)
		}
		if slot.ready {
			toIdle = append(toIdle, idleItem{feat: feat, slot: slot})
		}
	}
	a.overlayActive = ""
	target := a.overlayTarget
	a.overlayMu.Unlock()
	for _, w := range toHide {
		w.Hide()
	}
	for _, item := range toIdle {
		a.scheduleOverlayIdle(item.feat, item.slot)
	}
	a.blurPaused.Store(false)
	if restoreFocus {
		a.restoreOverlayTarget(target)
	}
}

func (a *App) overlayFeatureOf(w *mygo.Window) (string, bool) {
	if w == nil {
		return "", false
	}
	a.overlayMu.Lock()
	defer a.overlayMu.Unlock()
	for feat, slot := range a.overlaySlots {
		if slot != nil && slot.win != nil && !slot.win.IsDestroyed() && w.ID() == slot.win.ID() {
			return feat, true
		}
	}
	return "", false
}

func (a *App) isOverlayWindow(w *mygo.Window) bool {
	_, ok := a.overlayFeatureOf(w)
	return ok
}

func (a *App) setOverlayPinned(pinned bool) {
	a.overlayPinned.Store(pinned)
}

func (a *App) overlayResizeStart(win *mygo.Window) {
	feat, ok := a.overlayFeatureOf(win)
	if !ok {
		return
	}
	origin := win.Bounds()
	center := mygo.Point{X: origin.X + origin.Width/2, Y: origin.Y + origin.Height/2}
	d := mygo.Screen.DisplayNearestPoint(center)
	wa := d.WorkArea
	if wa.Width <= 0 || wa.Height <= 0 {
		wa = d.Bounds
	}
	mode := a.overlayWindowMode(feat)
	if mode == "panel" {
		mode = "drawer-right"
	}
	a.overlayMu.Lock()
	a.overlayResizeOrigin = origin
	a.overlayResizeWA = wa
	a.overlayResizeMode = mode
	a.overlayResizeFeat = feat
	a.overlayMu.Unlock()
	a.overlayResizing.Store(true)
}

func (a *App) overlayResizeMove(win *mygo.Window, edge string, dx, dy int) {
	if !a.isOverlayWindow(win) || !a.overlayResizing.Load() {
		return
	}
	a.overlayMu.Lock()
	origin := a.overlayResizeOrigin
	wa := a.overlayResizeWA
	mode := a.overlayResizeMode
	a.overlayMu.Unlock()
	win.SetBounds(calcOverlayResize(mode, origin, wa, edge, dx, dy))
}

func (a *App) overlayResizeEnd(win *mygo.Window, save bool) {
	if !a.isOverlayWindow(win) {
		return
	}
	a.overlayResizing.Store(false)
	a.overlayMu.Lock()
	origin := a.overlayResizeOrigin
	mode := a.overlayResizeMode
	feat := a.overlayResizeFeat
	a.overlayMu.Unlock()
	if !save {
		win.SetBounds(origin)
		return
	}
	b := win.Bounds()
	_ = a.config.Update(func(c *store.Config) {
		if feat == "snippets" {
			if mode == "caret" {
				c.Snippets.CaretWidth = b.Width
				c.Snippets.CaretHeight = b.Height
			} else {
				c.Snippets.DrawerWidth = b.Width
			}
			return
		}
		if mode == "caret" {
			c.Clipboard.CaretWidth = b.Width
			c.Clipboard.CaretHeight = b.Height
		} else {
			c.Clipboard.DrawerWidth = b.Width
		}
	})
}
