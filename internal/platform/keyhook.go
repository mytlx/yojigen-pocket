package platform

import (
	"errors"
	"strconv"
	"strings"
)

// KeyHookEvent 描述低级键盘钩子捕获的一次按键事件（供按键测试页面实时回显）。
type KeyHookEvent struct {
	Code    string `json:"code"`
	Key     string `json:"key"`
	KeyCode int    `json:"keyCode"`
	Down    bool   `json:"down"`
}

// HookBinding 描述一个通过低级键盘钩子兜底注册的全局快捷键。
type HookBinding struct {
	ID    string
	Accel string
	Fn    func()
}

const (
	hookModWin uint8 = 1 << iota
	hookModCtrl
	hookModAlt
	hookModShift
)

// ErrUnsafeHookCombo 表示系统安全保留组合键，不允许通过低级键盘钩子拦截。
var ErrUnsafeHookCombo = errors.New("系统保留安全组合键（Win+L / Ctrl+Alt+Del）不可拦截")

// ParseWinAccel 解析 Windows 快捷键写法（含常用别名），返回修饰键位图和虚拟键码。
// 至少需要一个修饰键，或者是 F1-F24 / PrintScreen。
func ParseWinAccel(accel string) (mods uint8, vk uint16, ok bool) {
	s := strings.TrimSpace(accel)
	if s == "" {
		return 0, 0, false
	}
	parts := strings.Split(s, "+")
	if strings.HasSuffix(s, "++") || s == "+" {
		var clean []string
		for _, p := range parts {
			if t := strings.TrimSpace(p); t != "" {
				clean = append(clean, t)
			}
		}
		parts = append(clean, "+")
	}

	var keyPart string
	for _, raw := range parts {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		switch strings.ToLower(p) {
		case "win", "windows", "super", "meta", "cmd", "command":
			mods |= hookModWin
		case "ctrl", "control", "cmdorctrl", "commandorcontrol":
			mods |= hookModCtrl
		case "alt", "option", "opt":
			mods |= hookModAlt
		case "shift":
			mods |= hookModShift
		default:
			if keyPart != "" {
				return 0, 0, false
			}
			keyPart = p
		}
	}
	if keyPart == "" {
		return 0, 0, false
	}
	vk, standalone, ok := parseAccelKeyVK(keyPart)
	if !ok {
		return 0, 0, false
	}
	if mods == 0 && !standalone {
		return 0, 0, false
	}
	return mods, vk, true
}

// CanHookAccel 检查一个组合键能否交由低级键盘钩子兜底监听。
func CanHookAccel(accel string) error {
	mods, vk, ok := ParseWinAccel(accel)
	if !ok {
		return errors.New("无法识别的快捷键组合：" + accel)
	}
	if isUnsafeHookCombo(mods, vk) {
		return ErrUnsafeHookCombo
	}
	return nil
}

func isUnsafeHookCombo(mods uint8, vk uint16) bool {
	if mods == (hookModCtrl|hookModAlt) && vk == 0x2E { // Ctrl+Alt+Del
		return true
	}
	if mods == hookModWin && vk == 'L' { // Win+L
		return true
	}
	return false
}

func parseAccelKeyVK(name string) (vk uint16, standalone bool, ok bool) {
	lower := strings.ToLower(name)
	if len(lower) == 1 {
		c := lower[0]
		if c >= 'a' && c <= 'z' {
			return uint16(c - 'a' + 'A'), false, true
		}
		if c >= '0' && c <= '9' {
			return uint16(c), false, true
		}
	}
	if strings.HasPrefix(lower, "f") && len(lower) <= 3 {
		if n, err := strconv.Atoi(lower[1:]); err == nil && n >= 1 && n <= 24 {
			return uint16(0x70 + n - 1), true, true
		}
	}
	switch lower {
	case "space":
		return 0x20, false, true
	case "enter", "return":
		return 0x0D, false, true
	case "tab":
		return 0x09, false, true
	case "backspace":
		return 0x08, false, true
	case "escape", "esc":
		return 0x1B, false, true
	case "delete", "del":
		return 0x2E, false, true
	case "insert", "ins":
		return 0x2D, false, true
	case "home":
		return 0x24, false, true
	case "end":
		return 0x23, false, true
	case "pageup", "pgup":
		return 0x21, false, true
	case "pagedown", "pgdn":
		return 0x22, false, true
	case "up", "arrowup":
		return 0x26, false, true
	case "down", "arrowdown":
		return 0x28, false, true
	case "left", "arrowleft":
		return 0x25, false, true
	case "right", "arrowright":
		return 0x27, false, true
	case "printscreen", "prtsc", "prtscn", "snapshot":
		return 0x2C, true, true
	case "pause":
		return 0x13, false, true
	case "capslock":
		return 0x14, false, true
	case "scrolllock":
		return 0x91, false, true
	case "numlock":
		return 0x90, false, true
	case "`", "backquote":
		return 0xC0, false, true
	case "-", "minus":
		return 0xBD, false, true
	case "=", "equal", "+":
		return 0xBB, false, true
	case "[", "bracketleft":
		return 0xDB, false, true
	case "]", "bracketright":
		return 0xDD, false, true
	case `\`, "backslash":
		return 0xDC, false, true
	case ";", "semicolon":
		return 0xBA, false, true
	case "'", "quote":
		return 0xDE, false, true
	case ",", "comma":
		return 0xBC, false, true
	case ".", "period":
		return 0xBE, false, true
	case "/", "slash":
		return 0xBF, false, true
	case "numpad0":
		return 0x60, false, true
	case "numpad1":
		return 0x61, false, true
	case "numpad2":
		return 0x62, false, true
	case "numpad3":
		return 0x63, false, true
	case "numpad4":
		return 0x64, false, true
	case "numpad5":
		return 0x65, false, true
	case "numpad6":
		return 0x66, false, true
	case "numpad7":
		return 0x67, false, true
	case "numpad8":
		return 0x68, false, true
	case "numpad9":
		return 0x69, false, true
	case "numpadmultiply":
		return 0x6A, false, true
	case "numpadadd":
		return 0x6B, false, true
	case "numpadsubtract":
		return 0x6D, false, true
	case "numpaddecimal":
		return 0x6E, false, true
	case "numpaddivide":
		return 0x6F, false, true
	}
	return 0, false, false
}

// isHookModifierVK 判断是不是修饰键本身。
func isHookModifierVK(vk uint16) bool {
	switch vk {
	case 0x10, 0xA0, 0xA1, // Shift
		0x11, 0xA2, 0xA3, // Ctrl
		0x12, 0xA4, 0xA5, // Alt
		0x5B, 0x5C: // LWin / RWin
		return true
	}
	return false
}

// vkToDOM 将 Windows 虚拟键码和扩展键标记转换为标准 DOM code、key 和快捷键名。
func vkToDOM(vk uint16, scan uint32, extended bool) (code, key, accelKey string) {
	if vk >= 'A' && vk <= 'Z' {
		s := string(rune(vk))
		return "Key" + s, strings.ToLower(s), s
	}
	if vk >= '0' && vk <= '9' {
		s := string(rune(vk))
		return "Digit" + s, s, s
	}
	if vk >= 0x70 && vk <= 0x87 {
		f := "F" + strconv.Itoa(int(vk-0x70+1))
		return f, f, f
	}
	switch vk {
	case 0x5B:
		return "MetaLeft", "Meta", ""
	case 0x5C:
		return "MetaRight", "Meta", ""
	case 0x5D:
		return "ContextMenu", "ContextMenu", ""
	case 0xA0:
		return "ShiftLeft", "Shift", ""
	case 0xA1:
		return "ShiftRight", "Shift", ""
	case 0x10:
		if scan == 0x36 {
			return "ShiftRight", "Shift", ""
		}
		return "ShiftLeft", "Shift", ""
	case 0xA2:
		return "ControlLeft", "Control", ""
	case 0xA3:
		return "ControlRight", "Control", ""
	case 0x11:
		if extended {
			return "ControlRight", "Control", ""
		}
		return "ControlLeft", "Control", ""
	case 0xA4:
		return "AltLeft", "Alt", ""
	case 0xA5:
		return "AltRight", "Alt", ""
	case 0x12:
		if extended {
			return "AltRight", "Alt", ""
		}
		return "AltLeft", "Alt", ""
	case 0x08:
		return "Backspace", "Backspace", "Backspace"
	case 0x09:
		return "Tab", "Tab", "Tab"
	case 0x0D:
		if extended {
			return "NumpadEnter", "Enter", "Enter"
		}
		return "Enter", "Enter", "Enter"
	case 0x13:
		return "Pause", "Pause", ""
	case 0x14:
		return "CapsLock", "CapsLock", ""
	case 0x1B:
		return "Escape", "Escape", "Escape"
	case 0x20:
		return "Space", " ", "Space"
	case 0x21:
		if extended {
			return "PageUp", "PageUp", "PageUp"
		}
		return "Numpad9", "PageUp", ""
	case 0x22:
		if extended {
			return "PageDown", "PageDown", "PageDown"
		}
		return "Numpad3", "PageDown", ""
	case 0x23:
		if extended {
			return "End", "End", "End"
		}
		return "Numpad1", "End", ""
	case 0x24:
		if extended {
			return "Home", "Home", "Home"
		}
		return "Numpad7", "Home", ""
	case 0x25:
		if extended {
			return "ArrowLeft", "ArrowLeft", "Left"
		}
		return "Numpad4", "ArrowLeft", ""
	case 0x26:
		if extended {
			return "ArrowUp", "ArrowUp", "Up"
		}
		return "Numpad8", "ArrowUp", ""
	case 0x27:
		if extended {
			return "ArrowRight", "ArrowRight", "Right"
		}
		return "Numpad6", "ArrowRight", ""
	case 0x28:
		if extended {
			return "ArrowDown", "ArrowDown", "Down"
		}
		return "Numpad2", "ArrowDown", ""
	case 0x2C:
		return "PrintScreen", "PrintScreen", "PrintScreen"
	case 0x2D:
		if extended {
			return "Insert", "Insert", "Insert"
		}
		return "Numpad0", "Insert", ""
	case 0x2E:
		if extended {
			return "Delete", "Delete", "Delete"
		}
		return "NumpadDecimal", "Delete", ""
	case 0x0C:
		return "Numpad5", "Clear", ""
	case 0x60:
		return "Numpad0", "0", ""
	case 0x61:
		return "Numpad1", "1", ""
	case 0x62:
		return "Numpad2", "2", ""
	case 0x63:
		return "Numpad3", "3", ""
	case 0x64:
		return "Numpad4", "4", ""
	case 0x65:
		return "Numpad5", "5", ""
	case 0x66:
		return "Numpad6", "6", ""
	case 0x67:
		return "Numpad7", "7", ""
	case 0x68:
		return "Numpad8", "8", ""
	case 0x69:
		return "Numpad9", "9", ""
	case 0x6A:
		return "NumpadMultiply", "*", ""
	case 0x6B:
		return "NumpadAdd", "+", ""
	case 0x6D:
		return "NumpadSubtract", "-", ""
	case 0x6E:
		return "NumpadDecimal", ".", ""
	case 0x6F:
		return "NumpadDivide", "/", ""
	case 0x90:
		return "NumLock", "NumLock", ""
	case 0x91:
		return "ScrollLock", "ScrollLock", ""
	case 0xBA:
		return "Semicolon", ";", ";"
	case 0xBB:
		return "Equal", "=", "="
	case 0xBC:
		return "Comma", ",", ","
	case 0xBD:
		return "Minus", "-", "-"
	case 0xBE:
		return "Period", ".", "."
	case 0xBF:
		return "Slash", "/", "/"
	case 0xC0:
		return "Backquote", "`", "`"
	case 0xDB:
		return "BracketLeft", "[", "["
	case 0xDC:
		return "Backslash", `\`, `\`
	case 0xDD:
		return "BracketRight", "]", "]"
	case 0xDE:
		return "Quote", "'", "'"
	}
	return "", "", ""
}

// formatCapturedAccel 将修饰键位图和键名拼装为规范 accelerator。
func formatCapturedAccel(mods uint8, accelKey string) string {
	if accelKey == "" {
		return ""
	}
	standalone := accelKey == "PrintScreen" || isFunctionKeyName(accelKey)
	if mods == 0 && !standalone {
		return ""
	}
	var parts []string
	if mods&hookModWin != 0 {
		parts = append(parts, "Win")
	}
	if mods&hookModCtrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if mods&hookModAlt != 0 {
		parts = append(parts, "Alt")
	}
	if mods&hookModShift != 0 {
		parts = append(parts, "Shift")
	}
	parts = append(parts, accelKey)
	return strings.Join(parts, "+")
}

func isFunctionKeyName(name string) bool {
	if !strings.HasPrefix(name, "F") || len(name) > 3 {
		return false
	}
	n, err := strconv.Atoi(name[1:])
	return err == nil && n >= 1 && n <= 24
}
