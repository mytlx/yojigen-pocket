package main

import (
	"errors"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/store"
)

// 窗口置顶（Windows）：按快捷键把前台窗口固定在最上面，四周画一圈边框。
// 置顶和边框在 platform 里做，这里接上设置、快捷键和页面。

// pinHotkeyID 是置顶快捷键在快捷键总表和注册错误里的 ID。
const pinHotkeyID = "pin-window"

// togglePin 是按下置顶快捷键时做的事。
func (a *App) togglePin() {
	res, err := platform.TogglePin()
	switch {
	case err == nil:
		state := "置顶"
		if !res.Pinned {
			state = "取消置顶"
		}
		logInfo("pin", "%s：%s（%s）", state, res.Title, res.App)
	case errors.Is(err, platform.ErrPinNoWindow):
		// 桌面、任务栏这些：没什么可置顶的，也不用打扰
	default:
		logWarn("pin", "置顶失败：%v", err)
		a.host.Notify("窗口置顶", err.Error())
	}
}

// applyPin 把设置交给置顶的那一边；功能停用时放下已经置顶的窗口。
func (a *App) applyPin(cfg *store.Config) {
	if !platform.PinSupported() {
		return
	}
	p := cfg.Pin
	platform.SetPinOptions(platform.PinStyle{
		Border: p.Border, Color: p.Color, Thickness: p.Thickness, Opacity: p.Opacity, Rounded: p.Rounded, Sound: p.Sound,
	}, p.Exclude)
	if a.itemOff(cfg, pinHotkeyID) {
		platform.UnpinAll()
	}
}

// --- 页面调用的服务 ---

// Pin 是窗口置顶页面的服务。
type Pin struct{ a *App }

// PinState 是页面打开时需要的全部内容。
type PinState struct {
	Config  store.PinConfig         `json:"config"`
	Windows []platform.PinnedWindow `json:"windows"`         // 现在置顶的窗口
	Accent  string                  `json:"accent"`          // 系统强调色，边框颜色跟随系统时用它预览
	Admin   bool                    `json:"admin"`           // 本应用正以管理员身份运行
	Error   string                  `json:"error,omitempty"` // 快捷键注册失败的原因
}

// State 返回设置和现在置顶的窗口。
func (p *Pin) State() PinState {
	a := p.a
	a.hotkeyMu.Lock()
	msg := a.hotkeyErrors[pinHotkeyID]
	a.hotkeyMu.Unlock()
	return PinState{Config: a.config.Get().Pin, Windows: pinnedWindows(), Accent: platform.AccentColor(), Admin: platform.IsAdmin(), Error: msg}
}

// pinnedWindows 是现在置顶的窗口，带上程序图标。
func pinnedWindows() []platform.PinnedWindow {
	wins := platform.PinnedWindows()
	if wins == nil {
		wins = []platform.PinnedWindow{}
	}
	for i := range wins {
		if wins[i].Path != "" {
			wins[i].Icon = iconURL("file", wins[i].Path)
		}
	}
	return wins
}

// Save 保存设置。快捷键和别的功能撞了时不改快捷键（其余照存），返回和谁撞了。
func (p *Pin) Save(c store.PinConfig) (string, error) {
	a := p.a
	c.Normalize()
	conflict := ""
	if other := a.hotkeyTaken(a.config.Get(), pinHotkeyID, c.Hotkey); other != "" {
		conflict = "和「" + a.hotkeyOwnerName(other) + "」用了同一个快捷键"
		c.Hotkey = a.config.Get().Pin.Hotkey
	}
	if err := a.config.Update(func(cfg *store.Config) { cfg.Pin = c }); err != nil {
		return "", err
	}
	a.configApplied()
	return conflict, nil
}

// Unpin 取消一个窗口的置顶。
func (p *Pin) Unpin(id uint64) error { return platform.Unpin(id) }

// UnpinAll 取消全部置顶。
func (p *Pin) UnpinAll() { platform.UnpinAll() }

// PinChanged 在置顶的窗口有增减时发送，带着现在的列表。
var PinChanged = mygo.NewEvent[[]platform.PinnedWindow]("pin:changed")

func init() {
	platform.OnPinChange(func() { PinChanged.Broadcast(pinnedWindows()) })
}
