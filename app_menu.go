package main

import (
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
)

// MenuEntry 是系统右键菜单里的一项。Label 为空表示分隔线。
type MenuEntry struct {
	Label string `json:"label"`
	// Shortcut 写成 mod+shift+p 这样，显示在右侧；只是提示，菜单关着时不起作用。
	Shortcut string `json:"shortcut,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

// menuHook 在端到端测试里代替真正的菜单：系统菜单开着时会一直等人去点。
var menuHook func(entries []MenuEntry) int

// popupMenu 在窗口里 (x, y) 处弹出系统自带的菜单，返回选中的那一项，什么都没选返回 -1。
//
// 主窗口的大小跟着内容走，页面自己画的菜单放不下时只能把窗口撑大；系统菜单可以伸到窗口外面。
func (a *App) popupMenu(win *mygo.Window, entries []MenuEntry, x, y int) int {
	if menuHook != nil {
		return menuHook(entries)
	}
	if win == nil || len(entries) == 0 {
		return -1
	}
	var chosen atomic.Int64
	chosen.Store(-1)
	items := make([]*mygo.MenuItem, 0, len(entries))
	for i, e := range entries {
		if e.Label == "" {
			items = append(items, mygo.Separator())
			continue
		}
		index := int64(i)
		items = append(items, &mygo.MenuItem{
			Label:       e.Label,
			Accelerator: menuAccelerator(e.Shortcut),
			Disabled:    e.Disabled,
			Click:       func(*mygo.MenuItem, *mygo.Window) { chosen.Store(index) },
		})
	}
	panel := a.panel != nil && win.ID() == a.panel.ID()
	if panel {
		// 菜单开着时主窗口不算失去焦点；点别的程序把菜单关掉时，下面再收起它。
		a.blurPaused.Store(true)
	}
	mygo.NewMenu(items).PopupAt(win, x, y)
	mygo.RunOnMain(func() {}) // 点中的那一项可能稍后才报上来
	if panel {
		a.blurPaused.Store(false)
		if chosen.Load() < 0 && !win.IsFocused() {
			a.hidePanel()
		}
	}
	return int(chosen.Load())
}

// menuAccelerator 把 mod+shift+p 换成菜单认的 CmdOrCtrl+Shift+P。认不出的就不显示。
func menuAccelerator(shortcut string) string {
	if shortcut == "" {
		return ""
	}
	parts := strings.Split(strings.ToLower(shortcut), "+")
	out := make([]string, 0, len(parts))
	for i, p := range parts {
		last := i == len(parts)-1
		switch {
		case p == "mod" && !last:
			out = append(out, "CmdOrCtrl")
		case (p == "shift" || p == "alt" || p == "ctrl") && !last:
			out = append(out, strings.ToUpper(p[:1])+p[1:])
		case !last:
			return ""
		case len(p) == 1:
			out = append(out, strings.ToUpper(p))
		case p == "backspace" || p == "delete" || p == "enter" || p == "tab" || p == "space" || p == "escape":
			out = append(out, strings.ToUpper(p[:1])+p[1:])
		case p == "return":
			out = append(out, "Enter")
		case p == "up" || p == "down" || p == "left" || p == "right":
			out = append(out, strings.ToUpper(p[:1])+p[1:])
		default:
			return ""
		}
	}
	return strings.Join(out, "+")
}
