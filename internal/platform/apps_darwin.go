package platform

import (
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// 通过 NSWorkspace 读前台程序和正在运行的程序：不起进程，一次不到一毫秒，可以常常问。
var (
	workspaceOnce sync.Once
	workspace     objc.ID
	poolPush      func() uintptr
	poolPop       func(uintptr)
	selFrontmost  = objc.RegisterName("frontmostApplication")
	selRunning    = objc.RegisterName("runningApplications")
	selName       = objc.RegisterName("localizedName")
	selBundleURL  = objc.RegisterName("bundleURL")
	selExecURL    = objc.RegisterName("executableURL")
	selURLPath    = objc.RegisterName("path")
	selPolicy     = objc.RegisterName("activationPolicy")
	selUTF8String = objc.RegisterName("UTF8String")
	selArrCount   = objc.RegisterName("count")
	selArrAt      = objc.RegisterName("objectAtIndex:")
)

func loadWorkspace() bool {
	workspaceOnce.Do(func() {
		defer func() { _ = recover() }()
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			return
		}
		lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&poolPush, lib, "objc_autoreleasePoolPush")
		purego.RegisterLibFunc(&poolPop, lib, "objc_autoreleasePoolPop")
		if cls := objc.GetClass("NSWorkspace"); cls != 0 {
			workspace = objc.ID(cls).Send(objc.RegisterName("sharedWorkspace"))
		}
	})
	return workspace != 0
}

// withPool 在一个自动释放池里调用 fn：这些接口返回的对象是自动释放的，后台线程上没有池会一直攒着。
func withPool(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := poolPush()
	defer poolPop(pool)
	fn()
}

func nsString(id objc.ID) string {
	if id == 0 {
		return ""
	}
	p := id.Send(selUTF8String)
	if p == 0 {
		return ""
	}
	return cString(uintptr(p))
}

func runningApp(app objc.ID) App {
	out := App{Name: nsString(app.Send(selName))}
	url := app.Send(selBundleURL)
	if url == 0 {
		url = app.Send(selExecURL)
	}
	if url != 0 {
		out.Path = nsString(url.Send(selURLPath))
	}
	return out
}

// FrontAppQuick 返回前台程序，比 FrontApp 快得多，用来常常查看前台是谁。读不到时退回 FrontApp。
func FrontAppQuick() App {
	if !loadWorkspace() {
		return FrontApp()
	}
	var out App
	withPool(func() {
		if app := workspace.Send(selFrontmost); app != 0 {
			out = runningApp(app)
		}
	})
	return out
}

// RunningApps 返回正在运行、在程序坞里有图标的程序，按名字排好。
func RunningApps() []App {
	if !loadWorkspace() {
		return nil
	}
	var out []App
	withPool(func() {
		list := workspace.Send(selRunning)
		if list == 0 {
			return
		}
		n := int(list.Send(selArrCount))
		for i := range n {
			app := list.Send(selArrAt, i)
			if app == 0 || objc.Send[int](app, selPolicy) != 0 { // 0 是普通程序；1、2 是菜单栏小工具和后台进程
				continue
			}
			if a := runningApp(app); a.Name != "" {
				out = append(out, a)
			}
		}
	})
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}
