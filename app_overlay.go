package main

import (
	"math"
	"os"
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
func calcOverlayBounds(mode string, wa mygo.Rectangle, anchor mygo.Point, cfg store.ClipboardConfig) mygo.Rectangle {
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

func (a *App) ensureClipboardOverlay(mode string) *mygo.Window {
	kind := overlayKindForMode(mode)
	var old *mygo.Window
	a.overlayMu.Lock()
	if a.overlayWin != nil && !a.overlayWin.IsDestroyed() {
		if a.overlayKind == kind {
			win := a.overlayWin
			a.overlayMu.Unlock()
			return win
		}
		// 贴边（直角）与光标（圆角）之间切换时重建浮窗，确保原生 CornerRadius 匹配。
		old = a.overlayWin
		a.overlayWin = nil
		a.overlayKind = ""
	}
	a.overlayMu.Unlock()
	if old != nil {
		old.Close()
	}

	cfg := a.config.Get()
	glass := platform.GlassSupported()
	anchor, wa := overlayAnchorPoint()
	b := calcOverlayBounds(mode, wa, anchor, cfg.Clipboard)
	radius := 0
	if kind == "caret" {
		radius = panelRadius
	}
	opts := mygo.WindowOptions{
		Title:         "剪贴板历史",
		URL:           "/feature.html?f=clipboard&m=overlay&om=" + mode + "&t=%E5%89%AA%E8%B4%B4%E6%9D%BF%E5%8E%86%E5%8F%B2&i=svg%3Aclipboard",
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
	win.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting.Load() && a.isOverlayWindow(win) {
			e.PreventDefault()
			a.hideClipboardOverlay(true)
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
			cur := a.overlayWin
			a.overlayMu.Unlock()
			if cur != nil && !cur.IsDestroyed() && cur.IsVisible() && !cur.IsFocused() {
				a.hideClipboardOverlay(false)
			}
		})
	})

	a.overlayMu.Lock()
	a.overlayWin = win
	a.overlayKind = kind
	a.overlayMu.Unlock()
	return win
}

func (a *App) toggleClipboardOverlay() {
	a.overlayMu.Lock()
	win := a.overlayWin
	a.overlayMu.Unlock()
	if win != nil && !win.IsDestroyed() && win.IsVisible() && win.IsFocused() {
		a.hideClipboardOverlay(true)
		return
	}
	a.showClipboardOverlay()
}

func (a *App) showClipboardOverlay() {
	mode := a.config.Get().Clipboard.WindowMode
	if mode == "" || mode == "panel" {
		mode = "drawer-right"
	}
	target := a.captureOverlayTarget()
	a.overlayMu.Lock()
	a.overlayTarget = target
	a.overlayMu.Unlock()

	// 浮窗打开期间暂停主窗口的失焦隐藏，绝不把翻译等主窗口顶没。
	a.blurPaused.Store(true)

	clipCfg := a.config.Get().Clipboard
	win := a.ensureClipboardOverlay(mode)
	anchor, wa := overlayAnchorPoint()
	b := calcOverlayBounds(mode, wa, anchor, clipCfg)
	win.SetBounds(b)
	win.SetAlwaysOnTop(true)
	ev := OverlayShowEvent{
		Mode:   mode,
		Pinned: a.overlayPinned.Load(),
		Seq:    overlaySeq.Add(1),
	}
	_ = OverlayShown.Emit(win, ev)
	win.Show()
	win.Focus()
	mygo.App.Focus()
}

func (a *App) hideClipboardOverlay(restoreFocus bool) {
	a.overlayMu.Lock()
	win := a.overlayWin
	target := a.overlayTarget
	a.overlayMu.Unlock()
	if win != nil && !win.IsDestroyed() && win.IsVisible() {
		win.Hide()
	}
	a.blurPaused.Store(false)
	if restoreFocus {
		a.restoreOverlayTarget(target)
	}
}

func (a *App) isOverlayWindow(w *mygo.Window) bool {
	if w == nil {
		return false
	}
	a.overlayMu.Lock()
	win := a.overlayWin
	a.overlayMu.Unlock()
	return win != nil && !win.IsDestroyed() && w.ID() == win.ID()
}

func (a *App) setClipboardOverlayPinned(pinned bool) {
	a.overlayPinned.Store(pinned)
}

func (a *App) overlayResizeStart(win *mygo.Window) {
	if !a.isOverlayWindow(win) {
		return
	}
	origin := win.Bounds()
	center := mygo.Point{X: origin.X + origin.Width/2, Y: origin.Y + origin.Height/2}
	d := mygo.Screen.DisplayNearestPoint(center)
	wa := d.WorkArea
	if wa.Width <= 0 || wa.Height <= 0 {
		wa = d.Bounds
	}
	mode := a.config.Get().Clipboard.WindowMode
	if mode == "" || mode == "panel" {
		mode = "drawer-right"
	}
	a.overlayMu.Lock()
	a.overlayResizeOrigin = origin
	a.overlayResizeWA = wa
	a.overlayResizeMode = mode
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
	a.overlayMu.Unlock()
	if !save {
		win.SetBounds(origin)
		return
	}
	b := win.Bounds()
	_ = a.config.Update(func(c *store.Config) {
		if mode == "caret" {
			c.Clipboard.CaretWidth = b.Width
			c.Clipboard.CaretHeight = b.Height
		} else {
			c.Clipboard.DrawerWidth = b.Width
		}
	})
}
