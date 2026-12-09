//go:build windows

package platform

import (
	"syscall"
	"time"
	"unsafe"
)

var (
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
	procGetClassNameW    = user32.NewProc("GetClassNameW")
)

const (
	vkShift  = 0x10
	vkMenu   = 0x12
	vkLWin   = 0x5B
	vkRWin   = 0x5C
	vkC      = 0x43
	vkInsert = 0x2D
	scInsert = 0x52
)

// SelectedText 通过 UI Automation 读取前台应用里选中的文字：只读，不发按键，也不动剪贴板。
// ok 为 false 表示焦点控件不支持读取（不少自绘界面的应用），调用者可以再用模拟复制。
// ok 为 true 而文字为空，表示确实没有选中任何内容。
func SelectedText() (string, bool) {
	if frontIsSelf() {
		return "", false
	}
	sel := focusedSelection()
	if !sel.ok {
		return "", false
	}
	return sel.text, true
}

func keyDown(vk uintptr) bool {
	r, _, _ := procGetAsyncKeyState.Call(vk)
	return r&0x8000 != 0
}

func windowClass(hwnd uintptr) string {
	buf := make([]uint16, 256)
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

// SendCopy 向前台窗口模拟一次复制。
//
// 终端里不按任何键：没选中文字时 Ctrl+C 会中断正在运行的程序（返回 ErrCopySkipped）。
// 自带终端面板的编辑器按 Ctrl+Insert：在编辑区一样是复制，落到终端里也不会中断程序。其他应用按 Ctrl+C。
// 热键的修饰键（Alt、Win……）此时可能还按着，直接发会变成 Alt+Ctrl+C，所以先等它们松开。
func SendCopy() error {
	hwnd, _, _ := procGetForegroundWindow.Call()
	key := chooseCopyKey(windowClass(hwnd), FrontApp().Name, recentFocusClass())
	if key == copyNone {
		return ErrCopySkipped
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if !keyDown(vkMenu) && !keyDown(vkShift) && !keyDown(vkControl) && !keyDown(vkLWin) && !keyDown(vkRWin) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	letter := keybdInput{wVk: vkC}
	if key == copyCtrlInsert {
		letter = keybdInput{wVk: vkInsert, wScan: scInsert, dwFlags: keyEventExtend}
	}
	up := letter
	up.dwFlags |= keyEventUp
	sendInputs([]input{
		{inputType: inputKeyboard, ki: keybdInput{wVk: vkControl}},
		{inputType: inputKeyboard, ki: letter},
		{inputType: inputKeyboard, ki: up},
		{inputType: inputKeyboard, ki: keybdInput{wVk: vkControl, dwFlags: keyEventUp}},
	})
	return nil
}

// WaitClipboardChange 等剪贴板的变更序号变化，返回是否变了。
func WaitClipboardChange(before uint64, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if seq, ok := ClipboardSeq(); ok && seq != before {
			return true
		}
		time.Sleep(8 * time.Millisecond)
	}
	return false
}
