//go:build darwin

package platform

import (
	"errors"
	"image"
	"math"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type cgRect struct{ X, Y, W, H float64 }

var (
	grabOnce sync.Once
	grabErr  error

	cgDisplayCreateImage                            func(display uint32) uintptr
	cgDisplayBounds                                 func(display uint32) cgRect
	cgImageGetWidth                                 func(img uintptr) uint
	cgImageGetHeight                                func(img uintptr) uint
	cgColorSpaceCreateWithName                      func(name uintptr) uintptr
	cgBitmapContextCreate                           func(data unsafe.Pointer, w, h, bits, stride uint, space uintptr, info uint32) uintptr
	cgContextDrawImage                              func(ctx uintptr, r cgRect, img uintptr)
	cgWindowListCopyWindowInfo                      func(option, relativeTo uint32) uintptr
	cgRectMakeWithDictionary                        func(dict uintptr, out *cgRect) bool
	cfArrayGetCount                                 func(arr uintptr) int
	cfArrayGetValueAtIndex                          func(arr uintptr, i int) uintptr
	cfDictionaryGetValue                            func(dict, key uintptr) uintptr
	cfNumberGetValue                                func(num uintptr, kind int, out unsafe.Pointer) bool
	screenRelease                                   func(ref uintptr)
	screenSRGB                                      uintptr
	windowBoundsKey, windowLayerKey, windowAlphaKey uintptr
)

const (
	cgWindowOnScreen      = 1
	cgWindowNoDesktop     = 16
	cgNoneSkipFirstLittle = 6 | 2<<12 // 蓝、绿、红、空
	cfNumberFloat64       = 13

	screenSaverLevel = 1000 // 盖过菜单栏和程序坞
	windowTitled     = uint(1)
)

func loadScreen() error {
	grabOnce.Do(func() {
		defer func() {
			if recover() != nil {
				grabErr = errors.New("这个版本的系统不支持内置截图")
			}
		}()
		cg, err := purego.Dlopen(coreGraphicsPath, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			grabErr = err
			return
		}
		cf, err := purego.Dlopen(coreFoundationLib, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			grabErr = err
			return
		}
		purego.RegisterLibFunc(&cgDisplayCreateImage, cg, "CGDisplayCreateImage")
		purego.RegisterLibFunc(&cgDisplayBounds, cg, "CGDisplayBounds")
		purego.RegisterLibFunc(&cgImageGetWidth, cg, "CGImageGetWidth")
		purego.RegisterLibFunc(&cgImageGetHeight, cg, "CGImageGetHeight")
		purego.RegisterLibFunc(&cgColorSpaceCreateWithName, cg, "CGColorSpaceCreateWithName")
		purego.RegisterLibFunc(&cgBitmapContextCreate, cg, "CGBitmapContextCreate")
		purego.RegisterLibFunc(&cgContextDrawImage, cg, "CGContextDrawImage")
		purego.RegisterLibFunc(&cgWindowListCopyWindowInfo, cg, "CGWindowListCopyWindowInfo")
		purego.RegisterLibFunc(&cgRectMakeWithDictionary, cg, "CGRectMakeWithDictionaryRepresentation")
		purego.RegisterLibFunc(&cfArrayGetCount, cf, "CFArrayGetCount")
		purego.RegisterLibFunc(&cfArrayGetValueAtIndex, cf, "CFArrayGetValueAtIndex")
		purego.RegisterLibFunc(&cfDictionaryGetValue, cf, "CFDictionaryGetValue")
		purego.RegisterLibFunc(&cfNumberGetValue, cf, "CFNumberGetValue")
		purego.RegisterLibFunc(&screenRelease, cf, "CFRelease")
		for name, into := range map[string]*uintptr{
			"kCGColorSpaceSRGB": &screenSRGB,
			"kCGWindowBounds":   &windowBoundsKey,
			"kCGWindowLayer":    &windowLayerKey,
			"kCGWindowAlpha":    &windowAlphaKey,
		} {
			p, err := purego.Dlsym(cg, name)
			if err != nil {
				grabErr = err
				return
			}
			*into = **(**uintptr)(unsafe.Pointer(&p))
		}
	})
	return grabErr
}

// GrabDisplay 截下一个显示器现在的画面。没有「屏幕录制」权限时只有桌面背景。
func GrabDisplay(display int64) (*Frame, error) {
	if err := loadScreen(); err != nil {
		return nil, err
	}
	img := cgDisplayCreateImage(uint32(display))
	if img == 0 {
		return nil, errors.New("读不到屏幕画面")
	}
	defer screenRelease(img)
	w, h := cgImageGetWidth(img), cgImageGetHeight(img)
	if w == 0 || h == 0 {
		return nil, errors.New("读不到屏幕画面")
	}
	f := &Frame{Width: int(w), Height: int(h), Pix: make([]byte, w*h*4)}
	// 画进 sRGB 的画布：显示器自己的颜色直接给页面，看起来会发灰。
	space := cgColorSpaceCreateWithName(screenSRGB)
	defer screenRelease(space)
	ctx := cgBitmapContextCreate(unsafe.Pointer(&f.Pix[0]), w, h, 8, w*4, space, cgNoneSkipFirstLittle)
	if ctx == 0 {
		return nil, errors.New("内存不够，截不了屏")
	}
	cgContextDrawImage(ctx, cgRect{0, 0, float64(w), float64(h)}, img)
	screenRelease(ctx)
	return f.opaque(), nil
}

// DisplayWindows 返回一个显示器上看得见的窗口，从前到后；位置以显示器左上角为原点，单位是画面的像素（width 是画面有多宽）。
func DisplayWindows(display int64, width int) []image.Rectangle {
	if loadScreen() != nil {
		return nil
	}
	area := cgDisplayBounds(uint32(display))
	if area.W <= 0 {
		return nil
	}
	list := cgWindowListCopyWindowInfo(cgWindowOnScreen|cgWindowNoDesktop, 0)
	if list == 0 {
		return nil
	}
	defer screenRelease(list)
	number := func(dict, key uintptr, fallback float64) float64 {
		if v := cfDictionaryGetValue(dict, key); v != 0 {
			cfNumberGetValue(v, cfNumberFloat64, unsafe.Pointer(&fallback))
		}
		return fallback
	}
	scale := float64(width) / area.W
	bounds := image.Rect(0, 0, px(area.W*scale), px(area.H*scale))
	var out []image.Rectangle
	for i := range cfArrayGetCount(list) {
		dict := cfArrayGetValueAtIndex(list, i)
		if number(dict, windowLayerKey, 0) != 0 || number(dict, windowAlphaKey, 1) == 0 {
			continue // 菜单栏、程序坞和各种浮层
		}
		var r cgRect
		if d := cfDictionaryGetValue(dict, windowBoundsKey); d == 0 || !cgRectMakeWithDictionary(d, &r) {
			continue
		}
		x, y := (r.X-area.X)*scale, (r.Y-area.Y)*scale
		b := image.Rect(px(x), px(y), px(x+r.W*scale), px(y+r.H*scale)).Intersect(bounds)
		if b.Dx() >= 8 && b.Dy() >= 8 {
			out = append(out, b)
		}
	}
	return out
}

func px(v float64) int { return int(math.Round(v)) }

// CoverDisplay 把窗口提到菜单栏和程序坞上面，盖住整个显示器。要在主线程、窗口显示之前调用。
func CoverDisplay(window uintptr, _ int64) {
	win := objc.ID(window)
	// 框架的无边框窗口其实是把标题栏藏起来的普通窗口：系统不让它盖住菜单栏和程序坞，四角也是圆的。
	// 去掉标题栏这个样式就没有这些限制。换样式会丢掉键盘焦点所在的视图，要还回去。
	if mask := objc.Send[uint](win, objc.RegisterName("styleMask")); mask&windowTitled != 0 {
		focus := win.Send(objc.RegisterName("firstResponder"))
		win.Send(objc.RegisterName("setStyleMask:"), mask&^windowTitled)
		win.Send(objc.RegisterName("makeFirstResponder:"), focus)
	}
	win.Send(objc.RegisterName("setLevel:"), screenSaverLevel)
	win.Send(objc.RegisterName("setAnimationBehavior:"), 2) // NSWindowAnimationBehaviorNone
}
