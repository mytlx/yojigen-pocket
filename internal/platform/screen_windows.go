//go:build windows

package platform

import (
	"errors"
	"image"
	"syscall"
	"unsafe"
)

var (
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	dwmapi = syscall.NewLazyDLL("dwmapi.dll")

	procGetDC                 = user32.NewProc("GetDC")
	procReleaseDC             = user32.NewProc("ReleaseDC")
	procGetMonitorInfoW       = user32.NewProc("GetMonitorInfoW")
	procEnumWindows           = user32.NewProc("EnumWindows")
	procIsWindowVisible       = user32.NewProc("IsWindowVisible")
	procIsIconic              = user32.NewProc("IsIconic")
	procGetWindowRect         = user32.NewProc("GetWindowRect")
	procGetWindowLongW        = user32.NewProc("GetWindowLongW")
	procSetWindowPos          = user32.NewProc("SetWindowPos")
	procCreateCompatibleDC    = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC              = gdi32.NewProc("DeleteDC")
	procCreateDIBSection      = gdi32.NewProc("CreateDIBSection")
	procSelectObject          = gdi32.NewProc("SelectObject")
	procDeleteObject          = gdi32.NewProc("DeleteObject")
	procBitBlt                = gdi32.NewProc("BitBlt")
	procGdiFlush              = gdi32.NewProc("GdiFlush")
	procDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	srcCopy = 0x00CC0020

	gwlExStyle      = -20
	wsExTransparent = 0x00000020

	dwmTransitionsDisabled = 3
	dwmExtendedFrameBounds = 9
	dwmCloaked             = 14
	dwmCornerPreference    = 33
	dwmBorderColor         = 34
	dwmCornerSquare        = 1
	dwmColorNone           = 0xFFFFFFFE

	hwndTopmost      = ^uintptr(0) // -1
	swpNoActivate    = 0x0010
	swpNoOwnerZOrder = 0x0200
)

type winRect struct{ Left, Top, Right, Bottom int32 }

func (r winRect) image() image.Rectangle {
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
}

type winMonitorInfo struct {
	size          uint32
	monitor, work winRect
	flags         uint32
}

type bitmapInfoHeader struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	compression   uint32
	imageSize     uint32
	xppm, yppm    int32
	used, vital   uint32
	colors        [4]byte // BITMAPINFO 后面跟着的调色板，32 位图用不到
}

// monitorRect 返回显示器在整个桌面里的位置，单位是像素。display 是显示器的句柄。
func monitorRect(display int64) (image.Rectangle, bool) {
	info := winMonitorInfo{size: uint32(unsafe.Sizeof(winMonitorInfo{}))}
	ok, _, _ := procGetMonitorInfoW.Call(uintptr(display), uintptr(unsafe.Pointer(&info)))
	r := info.monitor.image()
	return r, ok != 0 && !r.Empty()
}

// GrabDisplay 截下一个显示器现在的画面。
func GrabDisplay(display int64) (*Frame, error) {
	r, ok := monitorRect(display)
	if !ok {
		return nil, errors.New("找不到这个显示器")
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("读不到屏幕画面")
	}
	defer procReleaseDC.Call(0, screen)
	mem, _, _ := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return nil, errors.New("读不到屏幕画面")
	}
	defer procDeleteDC.Call(mem)

	w, h := r.Dx(), r.Dy()
	info := bitmapInfoHeader{size: 40, width: int32(w), height: -int32(h), planes: 1, bits: 32}
	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(screen, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return nil, errors.New("内存不够，截不了屏")
	}
	defer procDeleteObject.Call(bmp)
	old, _, _ := procSelectObject.Call(mem, bmp)
	defer procSelectObject.Call(mem, old)
	if ok, _, err := procBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), screen, uintptr(r.Min.X), uintptr(r.Min.Y), srcCopy); ok == 0 {
		return nil, errors.Join(errors.New("截屏失败"), err)
	}
	procGdiFlush.Call()
	f := &Frame{Width: w, Height: h, Pix: make([]byte, w*h*4)}
	copy(f.Pix, unsafe.Slice((*byte)(bits), len(f.Pix)))
	return f.opaque(), nil
}

// enumWindows 只能创建一次回调（系统对回调的数量有限制），结果通过 lParam 指向的切片带出来。
var enumWindowsCallback = syscall.NewCallback(func(hwnd uintptr, out *[]uintptr) uintptr {
	*out = append(*out, hwnd)
	return 1
})

// DisplayWindows 返回一个显示器上看得见的窗口，从前到后；位置以显示器左上角为原点，单位是像素。
func DisplayWindows(display int64, _ int) []image.Rectangle {
	area, ok := monitorRect(display)
	if !ok {
		return nil
	}
	var handles []uintptr
	procEnumWindows.Call(enumWindowsCallback, uintptr(unsafe.Pointer(&handles)))
	var out []image.Rectangle
	for _, hwnd := range handles {
		if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
			continue
		}
		if v, _, _ := procIsIconic.Call(hwnd); v != 0 {
			continue
		}
		exIndex := int32(gwlExStyle)
		if ex, _, _ := procGetWindowLongW.Call(hwnd, uintptr(exIndex)); ex&wsExTransparent != 0 {
			continue // 鼠标能穿过去的浮层，比如显卡工具的角标
		}
		// 别的虚拟桌面上的窗口、挂起的商店应用：系统说它可见，其实没有显示。
		var cloaked uint32
		procDwmGetWindowAttribute.Call(hwnd, dwmCloaked, uintptr(unsafe.Pointer(&cloaked)), 4)
		if cloaked != 0 {
			continue
		}
		// GetWindowRect 把看不见的边框也算进去了，每边多出来七八个像素。
		var r winRect
		if hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmExtendedFrameBounds, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); int32(hr) < 0 {
			procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		}
		if b := r.image().Intersect(area); b.Dx() >= 8 && b.Dy() >= 8 {
			out = append(out, b.Sub(area.Min))
		}
	}
	return out
}

// CoverDisplay 让窗口正好盖住整个显示器，连任务栏一起。
//
// 按像素来放：缩放是 125%、150% 时，窗口接口用的逻辑像素除不尽，会差一个像素。
// 圆角、边框和出现时的动画也去掉，窗口出来时看起来就是屏幕本身。
func CoverDisplay(hwnd uintptr, display int64) {
	r, ok := monitorRect(display)
	if !ok {
		return
	}
	for attr, value := range map[uintptr]uint32{
		dwmTransitionsDisabled: 1,
		dwmCornerPreference:    dwmCornerSquare,
		dwmBorderColor:         dwmColorNone,
	} {
		procDwmSetWindowAttribute.Call(hwnd, attr, uintptr(unsafe.Pointer(&value)), 4)
	}
	procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()), swpNoActivate|swpNoOwnerZOrder)
}
