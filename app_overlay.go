package main

import (
	"math"
	"os"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/platform"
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

// calcOverlayBounds 根据浮窗模式、屏幕工作区和锚点坐标计算浮窗位置与大小。
func calcOverlayBounds(mode string, wa mygo.Rectangle, anchor mygo.Point) mygo.Rectangle {
	switch mode {
	case "drawer-left":
		w := min(360, max(280, wa.Width-20))
		h := max(320, wa.Height-20)
		return mygo.Rectangle{X: wa.X + 10, Y: wa.Y + 10, Width: w, Height: h}
	case "caret":
		w := min(360, max(280, wa.Width-24))
		h := min(460, max(300, wa.Height-24))
		x := anchor.X + 8
		y := anchor.Y + 12
		if y+h > wa.Y+wa.Height-12 {
			y = anchor.Y - h - 12
		}
		x = max(wa.X+12, min(x, wa.X+wa.Width-w-12))
		y = max(wa.Y+12, min(y, wa.Y+wa.Height-h-12))
		return mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
	default: // drawer-right
		w := min(360, max(280, wa.Width-20))
		h := max(320, wa.Height-20)
		return mygo.Rectangle{X: wa.X + wa.Width - w - 10, Y: wa.Y + 10, Width: w, Height: h}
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
	a.overlayMu.Lock()
	if a.overlayWin != nil && !a.overlayWin.IsDestroyed() {
		win := a.overlayWin
		a.overlayMu.Unlock()
		return win
	}
	a.overlayMu.Unlock()

	cfg := a.config.Get()
	glass := platform.GlassSupported()
	anchor, wa := overlayAnchorPoint()
	b := calcOverlayBounds(mode, wa, anchor)
	opts := mygo.WindowOptions{
		Title:         "剪贴板历史",
		URL:           "/feature.html?f=clipboard&m=overlay&om=" + mode + "&t=%E5%89%AA%E8%B4%B4%E6%9D%BF%E5%8E%86%E5%8F%B2&i=svg%3Aclipboard",
		X:             b.X,
		Y:             b.Y,
		Width:         b.Width,
		Height:        b.Height,
		MinWidth:      280,
		MinHeight:     300,
		Frameless:     true,
		AlwaysOnTop:   true,
		SkipTaskbar:   true,
		Hidden:        true,
		DisableResize: true,
		Transparent:   glass,
	}
	if glass && cfg.Appearance.Material != "none" {
		opts.Vibrancy = mygo.VibrancyUnderWindow
	} else {
		opts.BackgroundColor = "light-dark(#f4f5f7, #1d1f24)"
	}

	win := newWindow(opts)
	win.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting.Load() {
			e.PreventDefault()
			a.hideClipboardOverlay(true)
		}
	})
	win.OnBlur(func() {
		if a.overlayPinned.Load() || a.overlayPasting.Load() || os.Getenv("POCKET_KEEP_OPEN") != "" {
			return
		}
		time.AfterFunc(120*time.Millisecond, func() {
			if a.overlayPinned.Load() || a.overlayPasting.Load() || os.Getenv("POCKET_KEEP_OPEN") != "" {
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

	win := a.ensureClipboardOverlay(mode)
	anchor, wa := overlayAnchorPoint()
	b := calcOverlayBounds(mode, wa, anchor)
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
