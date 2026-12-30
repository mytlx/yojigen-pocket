//go:build windows

package platform

import "unsafe"

var (
	procGetGUIThreadInfo = user32.NewProc("GetGUIThreadInfo")
	procClientToScreen   = user32.NewProc("ClientToScreen")
)

type caretPoint struct {
	x, y int32
}

type caretRect struct {
	left, top, right, bottom int32
}

type guiThreadInfo struct {
	cbSize        uint32
	flags         uint32
	hwndActive    uintptr
	hwndFocus     uintptr
	hwndCapture   uintptr
	hwndMenuOwner uintptr
	hwndMoveSize  uintptr
	hwndCaret     uintptr
	rcCaret       caretRect
}

// CaretScreenPoint 返回当前前台输入光标的屏幕物理像素坐标。
// Chrome/VS Code 等自绘应用可能不回报标准 Win32 Caret，此时返回 ok=false，由调用方回退到鼠标位置。
func CaretScreenPoint() (x, y int, ok bool) {
	var info guiThreadInfo
	info.cbSize = uint32(unsafe.Sizeof(info))
	r, _, _ := procGetGUIThreadInfo.Call(0, uintptr(unsafe.Pointer(&info)))
	if r == 0 || info.hwndCaret == 0 {
		return 0, 0, false
	}
	if info.rcCaret.left == 0 && info.rcCaret.top == 0 && info.rcCaret.right == 0 && info.rcCaret.bottom == 0 {
		return 0, 0, false
	}
	pt := caretPoint{x: info.rcCaret.left, y: info.rcCaret.bottom}
	okScr, _, _ := procClientToScreen.Call(info.hwndCaret, uintptr(unsafe.Pointer(&pt)))
	if okScr == 0 {
		return 0, 0, false
	}
	return int(pt.x), int(pt.y), true
}
