// Yojigen Pocket：一个类似 uTools 的桌面启动器。Go 后端 + mygo 的网页前端。
package main

import (
	"log"
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/hosts"
	"yojigen-pocket/internal/platform"
)

// bindExtra 由带构建标签的文件设置（端到端测试的钩子）。
var bindExtra func(a *App)

// allowSecondInstance 只在测试构建里为真：测试用自己的临时目录，可以和正在用的正式版同时运行。
var allowSecondInstance bool

func main() {
	// Windows 上写 hosts 时，以管理员身份再启动一次自己，只做这一件事就退出。
	if code, ok := hosts.Helper(os.Args[1:]); ok {
		os.Exit(code)
	}
	// 以管理员身份重启时，先等旧实例退出释放单实例锁。
	for i := 1; i+1 < len(os.Args); i++ {
		if os.Args[i] == "--wait-pid" {
			if pid, err := strconv.Atoi(os.Args[i+1]); err == nil {
				platform.WaitProcessExit(pid, 15*time.Second)
			}
			break
		}
	}
	if !allowSecondInstance && !mygo.App.RequestSingleInstanceLock() {
		return // 已经在运行的实例会显示自己
	}
	a := &App{}
	mygo.Bind(&Launcher{a: a})
	mygo.Bind(&Settings{a: a})
	mygo.Bind(&Windows{a: a})
	mygo.Bind(&Translator{a: a})
	mygo.Bind(&AI{a: a})
	mygo.Bind(&Dictionary{a: a})
	mygo.Bind(&Hosts{a: a})
	mygo.Bind(&OCR{a: a})
	mygo.Bind(&Screenshot{a: a})
	mygo.Bind(&PinShot{a: a})
	mygo.Bind(&Sticky{a: a})
	mygo.Bind(&Library{a: a})
	mygo.Bind(&DevTools{a: a})
	mygo.Bind(&FileTypes{a: a})
	mygo.Bind(&Catalog{a: a})
	mygo.Bind(&Finder{a: a})
	mygo.Bind(&Calc{a: a})
	mygo.Bind(&Clips{a: a})
	mygo.Bind(&Snippets{a: a})
	mygo.Bind(&WinTools{a: a})
	mygo.Bind(&Speech{a: a})
	mygo.Bind(&Auto{a: a})
	mygo.Bind(&Pin{a: a})
	mygo.Bind(&Extensions{a: a})
	mygo.Bind(&Updater{a: a})
	if bindExtra != nil {
		bindExtra(a)
	}

	// Windows 上不要默认的应用菜单：窗口没有标题栏，按 Alt 时它会作为弹出菜单冒出来，
	// 抢走键盘（设置里录快捷键时一按 Alt 就被打断）。macOS 上菜单在屏幕顶部，复制粘贴也靠它，保留。
	if runtime.GOOS != "darwin" {
		mygo.App.SetMenu(nil)
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {}) // 没有窗口也继续运行
	mygo.App.OnSecondInstance(func([]string, string) { a.showPanel("") })
	if runtime.GOOS == "darwin" {
		mygo.App.OnActivate(func(visible bool) {
			a.urlMu.Lock()
			ready := a.isReady
			a.urlMu.Unlock()
			if ready && !visible {
				a.showPanel("")
			}
		})
	}
	mygo.App.OnOpenURL(a.handleURL)
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if a.pluginHost != nil {
			if err := a.pluginHost.closePeersForQuit(); err != nil {
				e.PreventDefault()
				a.host.Notify("传输进行中", err.Error())
				return
			}
		}
		a.quitting.Store(true)
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		logInfo("app", "退出")
		if a.cancel != nil {
			a.cancel()
		}
		if a.media != nil {
			a.media.close()
		}
		a.flush()
		if a.dict != nil {
			a.dict.Close()
		}
		if a.reminders != nil {
			a.reminders.Stop()
		}
		if a.pluginHost != nil {
			a.pluginHost.stopAll() // 扩展的后端进程不能留在后台
		}
		platform.StopKeyHook()
		platform.UnpinAll() // 置顶了的窗口放回去，不然退出后它们一直待在最上面
	})
	mygo.App.WhenReady(a.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
