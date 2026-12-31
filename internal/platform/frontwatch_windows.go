//go:build windows

package platform

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	frontWatchCBOnce sync.Once
	frontWatchCB     uintptr
	frontWatchCh     atomic.Pointer[chan struct{}]
)

func initFrontWatchCB() {
	frontWatchCBOnce.Do(func() {
		frontWatchCB = syscall.NewCallback(func(hook, event, hwnd, idObj, idChild, thread, timeMs uintptr) uintptr {
			if ch := frontWatchCh.Load(); ch != nil {
				select {
				case *ch <- struct{}{}:
				default:
				}
			}
			return 0
		})
	})
}

// WatchForeground 通过 Win32 SetWinEventHook(EVENT_SYSTEM_FOREGROUND) 监听前台窗口切换，
// 替代定时轮询。挂载成功返回 true；ctx 取消时自动卸载钩子并退出专用线程。
func WatchForeground(ctx context.Context, onChange func()) bool {
	if onChange == nil || ctx.Err() != nil {
		return false
	}
	initFrontWatchCB()

	ch := make(chan struct{}, 1)
	frontWatchCh.Store(&ch)
	ready := make(chan bool, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		var m winMsg
		// 先创建线程消息队列，确保 PostThreadMessageW(WM_QUIT) 一定能送达。
		procPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, pmNoRemove)
		tid, _, _ := procGetCurrentThreadId.Call()

		hook, _, _ := procSetWinEventHook.Call(eventSystemForeground, eventSystemForeground, 0, frontWatchCB, 0, 0, 0)
		if hook == 0 {
			frontWatchCh.CompareAndSwap(&ch, nil)
			ready <- false
			return
		}
		ready <- true

		go func() {
			for {
				select {
				case <-ctx.Done():
					procPostThreadMessageW.Call(tid, wmQuit, 0, 0)
					return
				case <-ch:
					onChange()
				}
			}
		}()

		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
		}
		procUnhookWinEvent.Call(hook)
		frontWatchCh.CompareAndSwap(&ch, nil)
	}()

	return <-ready
}
