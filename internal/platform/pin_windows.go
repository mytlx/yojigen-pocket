//go:build windows

package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// 窗口置顶的做法：
//   - 置顶本身就是 SetWindowPos(HWND_TOPMOST)，和窗口自己的“总在最前”一样，系统负责让它待在上面；
//   - 边框是另一个透明、点不着的分层窗口，盖在目标窗口外面一圈，紧贴在它上面一层；
//   - 目标窗口移动、缩放、最小化、隐藏、关掉时，系统通过 WinEvent 钩子告诉我们，边框跟着变。
// 边框窗口和钩子的消息都送到创建它们的线程，所以这些都放在一个专用的线程上，别的地方通过 pinCall 交给它做。

var (
	shcore = syscall.NewLazyDLL("shcore.dll")
	winmm  = syscall.NewLazyDLL("winmm.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procGetWindow           = user32.NewProc("GetWindow")
	procGetAncestor         = user32.NewProc("GetAncestor")
	procIsZoomed            = user32.NewProc("IsZoomed")
	procIsWindow            = user32.NewProc("IsWindow")
	procIsHungAppWindow     = user32.NewProc("IsHungAppWindow")
	procUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	procSetWinEventHook     = user32.NewProc("SetWinEventHook")
	procUnhookWinEvent      = user32.NewProc("UnhookWinEvent")
	procMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	procMessageBeep         = user32.NewProc("MessageBeep")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procGetDpiForMonitor    = shcore.NewProc("GetDpiForMonitor")
	procPlaySoundW          = winmm.NewProc("PlaySoundW")
)

const (
	wsPopup        = 0x80000000
	wsCaption      = 0x00C00000
	wsThickFrame   = 0x00040000
	wsExTopmost    = 0x00000008
	wsExLayered    = 0x00080000
	wsExNoActivate = 0x08000000
	gwlStyle       = -16
	hwndMessage    = ^uintptr(2) // -3
	hwndNoTopmost  = ^uintptr(1) // -2
	swpNoSize         = 0x0001
	swpNoMove         = 0x0002
	swpNoZOrder       = 0x0004
	swpShowWindow     = 0x0040
	swpAsyncWindowPos = 0x4000
	swHide         = 0
	gwHwndPrev     = 3
	gaRoot         = 2
	wmPinCall      = 0x8000 + 0x51 // WM_APP 之后随便取一个
	wmDwmColorize  = 0x0320        // WM_DWMCOLORIZATIONCOLORCHANGED：系统强调色变了
	ulwAlpha       = 2
	monitorNearest = 2

	eventSystemForeground     = 0x0003
	eventSystemMinimizeStart  = 0x0016
	eventSystemMinimizeEnd    = 0x0017
	eventObjectDestroy        = 0x8001
	eventObjectShow           = 0x8002
	eventObjectHide           = 0x8003
	eventObjectLocationChange = 0x800B
	eventObjectCloaked        = 0x8017
	eventObjectUncloaked      = 0x8018
)

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
	private uint32
}

type winPoint struct{ X, Y int32 }
type winSize struct{ CX, CY int32 }

// pinFrame 是一个置顶了的窗口和它的边框。只在置顶线程上读写。
type pinFrame struct {
	target     uintptr
	border     uintptr // 边框窗口；不画边框时是 0
	wasTopmost bool    // 置顶之前它自己就在最前（例如任务管理器开了“总在最前”）：取消时不去动它
	app        App
	rect       rectI   // 边框窗口现在的位置和大小
	thick      int     // 画的时候用的粗细和圆角，变了就要重画
	radius     float64 //
	drawn      bool    // 画过了，而且大小、样子都没变
	shown      bool
}

var pins struct {
	once    sync.Once
	started atomic.Bool
	err     error
	calls   chan func()
	stopped chan struct{}
	wnd     uintptr // 收命令用的消息窗口
	eventCB uintptr // WinEvent 钩子的回调
	class   *uint16
	inst    uintptr

	// 下面这些只在置顶线程上读写
	frames []*pinFrame
	hooks  []uintptr

	onChange atomic.Pointer[func()]
}

// PinSupported 报告这个系统能不能置顶别的程序的窗口。
func PinSupported() bool { return true }

// OnPinChange 设置置顶的窗口有增减时的回调（在另一个 goroutine 里调用）。
func OnPinChange(fn func()) { pins.onChange.Store(&fn) }

// 边框的样子和排除的程序。置顶线程用到时现读，所以改了之后不管线程开没开都会用上。
var pinOpts = struct {
	sync.Mutex
	style   PinStyle
	exclude []string
}{style: PinStyle{Border: true, Thickness: 2, Opacity: 100, Rounded: true, Sound: true}}

func pinStyle() PinStyle {
	pinOpts.Lock()
	defer pinOpts.Unlock()
	return pinOpts.style
}

// PinOptions 返回当前生效的边框样式和排除的程序列表副本。
func PinOptions() (PinStyle, []string) {
	pinOpts.Lock()
	defer pinOpts.Unlock()
	return pinOpts.style, slices.Clone(pinOpts.exclude)
}

// SetPinOptions 换边框的样子和排除的程序，已经置顶的窗口的边框马上跟着变。
func SetPinOptions(style PinStyle, exclude []string) {
	pinOpts.Lock()
	pinOpts.style, pinOpts.exclude = style, slices.Clone(exclude)
	pinOpts.Unlock()
	_ = pinCallIfStarted(func() { // 还没置顶过窗口时不用为这个开线程
		for _, f := range pins.frames {
			f.drawn = false
			pinSyncBorder(f)
		}
	})
}

// TogglePin 置顶前台窗口；它已经置顶了就取消。
func TogglePin() (PinResult, error) {
	var res PinResult
	var err error
	if e := pinCall(func() { res, err = pinToggle() }); e != nil {
		return PinResult{}, e
	}
	return res, err
}

// PinnedWindows 列出现在置顶的窗口，先置顶的在前。
func PinnedWindows() []PinnedWindow {
	var out []PinnedWindow
	_ = pinCallIfStarted(func() {
		for _, f := range pins.frames {
			app := windowApp(f.target) // 标题会变，每次现读
			if app.Name == "" {
				app = f.app
			}
			out = append(out, PinnedWindow{ID: uint64(f.target), Title: app.Title, App: app.Name, Path: app.Path})
		}
	})
	return out
}

// Unpin 取消一个窗口的置顶。
func Unpin(id uint64) error {
	return pinCallIfStarted(func() {
		if f := pinFind(uintptr(id)); f != nil {
			pinRemove(f, true)
			pinSound(false)
			pinChanged()
		}
	})
}

// UnpinAll 取消全部置顶（退出前调用：不能让别的窗口一直留在最上面）。
// 最多等两秒：动一个卡死了的程序的窗口时系统会一直等它，不能因此拖住退出。
func UnpinAll() {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = pinCallIfStarted(func() {
			if len(pins.frames) == 0 {
				return
			}
			for len(pins.frames) > 0 {
				pinRemove(pins.frames[len(pins.frames)-1], true)
			}
			pinChanged()
		})
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

// AccentColor 返回系统的强调色 #rrggbb，读不到时为空。
func AccentColor() string {
	r, g, b, ok := accentRGB()
	if !ok {
		return ""
	}
	const hex = "0123456789abcdef"
	return string([]byte{'#', hex[r>>4], hex[r&15], hex[g>>4], hex[g&15], hex[b>>4], hex[b&15]})
}

func accentRGB() (r, g, b uint8, ok bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\DWM`, registry.QUERY_VALUE)
	if err != nil {
		return 0, 0, 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AccentColor") // 0xAABBGGRR
	if err != nil {
		return 0, 0, 0, false
	}
	return uint8(v), uint8(v >> 8), uint8(v >> 16), true
}

// --- 置顶线程 ---

// pinStart 第一次用到时开出置顶线程。
func pinStart() error {
	pins.once.Do(func() {
		ready := make(chan error, 1)
		pins.calls = make(chan func(), 16)
		pins.stopped = make(chan struct{})
		go func() {
			// 窗口和钩子的消息只送到创建它们的那个系统线程，这个 goroutine 不能换线程。
			runtime.LockOSThread()
			defer func() {
				pins.started.Store(false)
				close(pins.stopped)
			}()
			if err := pinSetup(); err != nil {
				ready <- err
				return
			}
			pins.started.Store(true)
			ready <- nil
			var m winMsg
			for {
				r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
				if int32(r) <= 0 {
					return
				}
				procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
				procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
			}
		}()
		pins.err = <-ready
	})
	return pins.err
}

func pinSetup() error {
	pins.inst, _, _ = procGetModuleHandleW.Call(0)
	pins.class, _ = syscall.UTF16PtrFromString("YojigenPinFrame")
	pins.eventCB = syscall.NewCallback(pinWinEvent)
	wc := wndClassEx{wndProc: syscall.NewCallback(pinWndProc), instance: pins.inst, className: pins.class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return errors.New("窗口置顶启动失败：" + err.Error())
	}
	w, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(pins.class)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, pins.inst, 0)
	if w == 0 {
		return errors.New("窗口置顶启动失败：" + err.Error())
	}
	pins.wnd = w
	return nil
}

// pinCall 把 f 交给置顶线程做，等它做完。不能在置顶线程上调用（会等死）。
func pinCall(f func()) error {
	if err := pinStart(); err != nil {
		return err
	}
	if !pins.started.Load() {
		return errors.New("窗口置顶线程已退出")
	}
	done := make(chan struct{})
	fn := func() { defer close(done); f() }
	select {
	case pins.calls <- fn:
	case <-pins.stopped:
		return errors.New("窗口置顶线程已退出")
	case <-time.After(3 * time.Second):
		return errors.New("窗口置顶操作超时")
	}
	if r, _, err := procPostMessageW.Call(pins.wnd, wmPinCall, 0, 0); r == 0 {
		return fmt.Errorf("通知窗口置顶线程失败：%v", err)
	}
	select {
	case <-done:
		return nil
	case <-pins.stopped:
		return errors.New("窗口置顶线程已退出")
	case <-time.After(3 * time.Second):
		return errors.New("窗口置顶操作超时")
	}
}

// pinCallIfStarted 和 pinCall 一样，只是线程还没开（一个窗口都没置顶过）时什么都不做。
func pinCallIfStarted(f func()) error {
	if !pins.started.Load() {
		return nil
	}
	return pinCall(f)
}

func pinWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch {
	case msg == wmPinCall && hwnd == pins.wnd:
		for {
			select {
			case f := <-pins.calls:
				f()
			default:
				return 0
			}
		}
	case msg == wmDwmColorize && pinStyle().Color == "":
		for _, f := range pins.frames { // 跟着系统强调色走：换色了重画
			f.drawn = false
			pinUpdate(f)
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

func pinWinEvent(_, event, hwnd, idObject, idChild, _, _ uintptr) uintptr {
	if int32(idObject) != 0 || int32(idChild) != 0 { // 只管窗口本身，不管里面的光标、滚动条这些
		return 0
	}
	if event == eventSystemForeground {
		// 置顶的窗口被点到前面时会盖住自己的边框，把边框重新摆到它上面。
		for _, f := range pins.frames {
			pinUpdate(f)
		}
		return 0
	}
	f := pinFind(hwnd)
	if f == nil {
		return 0
	}
	if event == eventObjectDestroy {
		pinRemove(f, false)
		pinChanged()
		return 0
	}
	pinUpdate(f)
	return 0
}

func pinFind(hwnd uintptr) *pinFrame {
	for _, f := range pins.frames {
		if f.target == hwnd {
			return f
		}
	}
	return nil
}

func pinChanged() {
	if fn := pins.onChange.Load(); fn != nil && *fn != nil {
		go (*fn)()
	}
}

// pinHooks 在有置顶的窗口时挂上钩子，一个都没有时摘掉（鼠标一动系统就要发位置事件，不用时别挂着）。
func pinHooks(on bool) {
	if on == (len(pins.hooks) > 0) {
		return
	}
	if !on {
		for _, h := range pins.hooks {
			procUnhookWinEvent.Call(h)
		}
		pins.hooks = nil
		return
	}
	for _, r := range [][2]uintptr{
		{eventSystemForeground, eventSystemForeground},
		{eventSystemMinimizeStart, eventSystemMinimizeEnd},
		{eventObjectDestroy, eventObjectHide},
		{eventObjectLocationChange, eventObjectLocationChange},
		{eventObjectCloaked, eventObjectUncloaked},
	} {
		if h, _, _ := procSetWinEventHook.Call(r[0], r[1], 0, pins.eventCB, 0, 0, 0); h != 0 {
			pins.hooks = append(pins.hooks, h)
		}
	}
}

// --- 置顶和取消 ---

var errPinElevated = errors.New("这个窗口以管理员身份运行，Yojigen Pocket 也要以管理员身份运行才能置顶它")

func pinToggle() (PinResult, error) {
	fg, _, _ := procGetForegroundWindow.Call()
	hwnd, _, _ := procGetAncestor.Call(fg, gaRoot)
	if hwnd == 0 {
		hwnd = fg
	}
	if f := pinFind(hwnd); f != nil {
		app := windowApp(hwnd)
		pinRemove(f, true)
		pinSound(false)
		pinChanged()
		return PinResult{Pinned: false, Title: app.Title, App: app.Name}, nil
	}
	if !pinnable(hwnd) {
		return PinResult{}, ErrPinNoWindow
	}
	app := windowApp(hwnd)
	pinOpts.Lock()
	excluded := pinExcluded(app.Name, pinOpts.exclude)
	pinOpts.Unlock()
	if excluded {
		return PinResult{}, ErrPinExcluded
	}
	if hung, _, _ := procIsHungAppWindow.Call(hwnd); hung != 0 {
		return PinResult{}, errors.New("目标窗口当前无响应，无法置顶")
	}
	was := windowLong(hwnd, gwlExStyle)&wsExTopmost != 0
	r, _, _ := procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	if r == 0 || windowLong(hwnd, gwlExStyle)&wsExTopmost == 0 {
		// 普通权限的程序动不了以管理员身份运行的窗口（系统的界面特权隔离），SetWindowPos 会失败。
		if !IsAdmin() && WindowElevated(hwnd) {
			return PinResult{}, errPinElevated
		}
		return PinResult{}, errors.New("这个窗口不让置顶")
	}
	f := &pinFrame{target: hwnd, wasTopmost: was, app: app}
	pins.frames = append(pins.frames, f)
	pinHooks(true)
	pinSyncBorder(f)
	pinSound(true)
	pinChanged()
	return PinResult{Pinned: true, Title: app.Title, App: app.Name}, nil
}

// pinRemove 去掉边框；restore 时把窗口放回普通层（窗口已经关掉了就不用）。
func pinRemove(f *pinFrame, restore bool) {
	if restore && !f.wasTopmost {
		if ok, _, _ := procIsWindow.Call(f.target); ok != 0 {
			// 使用 SWP_ASYNCWINDOWPOS，防止卡死的目标窗口同步拖死整个置顶消息线程。
			procSetWindowPos.Call(f.target, hwndNoTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpAsyncWindowPos)
		}
	}
	if f.border != 0 {
		procDestroyWindow.Call(f.border)
		f.border = 0
	}
	pins.frames = slices.DeleteFunc(pins.frames, func(x *pinFrame) bool { return x == f })
	if len(pins.frames) == 0 {
		pinHooks(false)
	}
}

// pinnable 排除桌面、任务栏、开始菜单这些，以及看不见的窗口。
func pinnable(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
		return false
	}
	if m, _, _ := procIsIconic.Call(hwnd); m != 0 {
		return false
	}
	switch windowClass(hwnd) {
	case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "NotifyIconOverflowWindow",
		"Windows.UI.Core.CoreWindow", "XamlExplorerHostIslandWindow", "TopLevelWindowForOverflowXamlIsland",
		"YojigenPinFrame":
		return false
	}
	return true
}

var pinSounds = struct {
	once    sync.Once
	on, off *uint16
}{}

// pinSound 置顶时响一声“开”，取消时响一声“关”（用系统自带的声音，找不到就用默认提示音）。
func pinSound(on bool) {
	if !pinStyle().Sound {
		return
	}
	pinSounds.once.Do(func() {
		media := filepath.Join(os.Getenv("SystemRoot"), "Media")
		for _, s := range []struct {
			dst  **uint16
			name string
		}{{&pinSounds.on, "Speech On.wav"}, {&pinSounds.off, "Speech Off.wav"}} {
			p := filepath.Join(media, s.name)
			if _, err := os.Stat(p); err == nil {
				*s.dst, _ = syscall.UTF16PtrFromString(p)
			}
		}
	})
	file := pinSounds.off
	if on {
		file = pinSounds.on
	}
	if file == nil {
		procMessageBeep.Call(0)
		return
	}
	const sndAsync, sndNoDefault, sndFilename = 0x1, 0x2, 0x20000
	procPlaySoundW.Call(uintptr(unsafe.Pointer(file)), 0, sndAsync|sndNoDefault|sndFilename)
}

// --- 边框 ---

// pinSyncBorder 按设置建出或去掉边框窗口，再摆好位置。
func pinSyncBorder(f *pinFrame) {
	border := pinStyle().Border
	switch {
	case border && f.border == 0:
		const ex = wsExLayered | wsExTransparent | wsExToolWindow | wsExNoActivate | wsExTopmost
		f.border, _, _ = procCreateWindowExW.Call(ex, uintptr(unsafe.Pointer(pins.class)), 0, wsPopup, 0, 0, 0, 0, 0, 0, pins.inst, 0)
		f.drawn, f.shown = false, false
	case !border && f.border != 0:
		procDestroyWindow.Call(f.border)
		f.border = 0
	}
	pinUpdate(f)
}

// pinUpdate 让边框跟上目标窗口：位置、大小、显示与否，以及紧贴在它上面的层级。
func pinUpdate(f *pinFrame) {
	if f.border == 0 {
		return
	}
	win, ok := pinVisibleBounds(f.target)
	if !ok {
		if f.shown {
			procShowWindow.Call(f.border, swHide)
			f.shown = false
		}
		return
	}
	scale := monitorScale(f.target)
	zoomed, _, _ := procIsZoomed.Call(f.target)
	// Windows 11 给有标题栏或能拖边缩放的窗口加圆角；最大化的没有（frameGeometry 里处理）。
	rounded := windows11() && windowLong(f.target, gwlStyle)&(wsCaption|wsThickFrame) != 0
	style := pinStyle()
	frame, t, radius := frameGeometry(win, style, scale, zoomed != 0, rounded)
	if !f.drawn || frame.W != f.rect.W || frame.H != f.rect.H || t != f.thick || radius != f.radius {
		if !pinPaint(f.border, frame, t, radius, style) {
			return
		}
		f.drawn, f.thick, f.radius = true, t, radius
	}
	f.rect = frame
	// 紧贴在目标窗口上面：摆到“它上面那个窗口”的下面。它上面就是边框自己时层级不用动。
	insert, flags := hwndTopmost, uintptr(swpNoSize|swpNoActivate|swpShowWindow)
	if prev, _, _ := procGetWindow.Call(f.target, gwHwndPrev); prev == f.border {
		flags |= swpNoZOrder
	} else if prev != 0 {
		insert = prev
	}
	procSetWindowPos.Call(f.border, insert, uintptr(int32(frame.X)), uintptr(int32(frame.Y)), 0, 0, flags)
	f.shown = true
}

// pinVisibleBounds 返回目标窗口看得见的范围；最小化、隐藏、在别的虚拟桌面上时 ok 为假。
func pinVisibleBounds(hwnd uintptr) (rectI, bool) {
	if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
		return rectI{}, false
	}
	if m, _, _ := procIsIconic.Call(hwnd); m != 0 {
		return rectI{}, false
	}
	var cloaked uint32
	if r, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmCloaked, uintptr(unsafe.Pointer(&cloaked)), 4); r == 0 && cloaked != 0 {
		return rectI{}, false
	}
	// 扩展边框范围不含 Windows 10/11 窗口四周那圈看不见的缩放边；拿不到时退回整个窗口的矩形。
	var r winRect
	if hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmExtendedFrameBounds, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); hr != 0 {
		if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
			return rectI{}, false
		}
	}
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return rectI{}, false
	}
	return rectI{int(r.Left), int(r.Top), int(r.Right - r.Left), int(r.Bottom - r.Top)}, true
}

// monitorScale 是窗口所在屏幕的缩放比例（1 是 100%）。
func monitorScale(hwnd uintptr) float64 {
	mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorNearest)
	var dx, dy uint32
	if mon == 0 || procGetDpiForMonitor.Find() != nil {
		return 1
	}
	if hr, _, _ := procGetDpiForMonitor.Call(mon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); hr != 0 || dx == 0 {
		return 1
	}
	return float64(dx) / 96
}

// windowLong 读窗口的样式（GWL_STYLE、GWL_EXSTYLE）。
func windowLong(hwnd uintptr, index int32) uintptr {
	r, _, _ := procGetWindowLongW.Call(hwnd, uintptr(index))
	return r
}

// WindowElevated 报告窗口所属的程序是不是以管理员身份运行。普通权限读不了它的令牌时也当作是
// （桌面上别人的窗口基本只有这一种）。
func WindowElevated(hwnd uintptr) bool {
	var pid uint32
	procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(h)
	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer tok.Close()
	return tok.IsElevated()
}

var win11 = sync.OnceValue(func() bool { return windows.RtlGetVersion().BuildNumber >= 22000 })

func windows11() bool { return win11() }

// pinPaint 把边框画到分层窗口上，同时把它挪到 frame 的位置。
func pinPaint(border uintptr, frame rectI, t int, radius float64, style PinStyle) bool {
	w, h := frame.W, frame.H
	if w <= 0 || h <= 0 {
		return false
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return false
	}
	defer procReleaseDC.Call(0, screen)
	mem, _, _ := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return false
	}
	defer procDeleteDC.Call(mem)
	info := bitmapInfoHeader{size: 40, width: int32(w), height: -int32(h), planes: 1, bits: 32}
	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(mem, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return false
	}
	// 位图只在画的这一下用：画完交给系统，自己不留着（最大化的大窗口一张就是几十 MB）。
	defer procDeleteObject.Call(bmp)
	old, _, _ := procSelectObject.Call(mem, bmp)
	defer procSelectObject.Call(mem, old)

	r, g, b, ok := ParseHexColor(style.Color)
	if !ok {
		if r, g, b, ok = accentRGB(); !ok {
			r, g, b = 0x00, 0x78, 0xd4 // Windows 默认的蓝色
		}
	}
	alpha := uint8(min(max(style.Opacity, 1), 100) * 255 / 100)
	paintFrame(unsafe.Slice((*byte)(bits), w*h*4), w, h, t, radius, r, g, b, alpha)

	pt, size, src := winPoint{int32(frame.X), int32(frame.Y)}, winSize{int32(w), int32(h)}, winPoint{}
	blend := [4]byte{0, 0, 255, 1} // AC_SRC_OVER，整体不透明度 255，用位图自己的透明度
	ret, _, _ := procUpdateLayeredWindow.Call(border, screen, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&size)),
		mem, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
	return ret != 0
}
