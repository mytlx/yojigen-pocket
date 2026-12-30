//go:build windows

package platform

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procPeekMessageW        = user32.NewProc("PeekMessageW")
	procPostThreadMessageW  = user32.NewProc("PostThreadMessageW")
	procGetCurrentThreadId  = kernel32.NewProc("GetCurrentThreadId")
	procRtlMoveMemory       = kernel32.NewProc("RtlMoveMemory")
)

const (
	whKeyboardLL       = 13
	wmKeyDown          = 0x0100
	wmKeyUp            = 0x0101
	wmSysKeyDown       = 0x0104
	wmSysKeyUp         = 0x0105
	wmQuit             = 0x0012
	pmNoRemove         = 0x0000
	llkhfExtended      = 0x01
	llkhfLowerILInject = 0x02
	llkhfInjected      = 0x10
	vkLShift           = 0xA0
	vkRShift           = 0xA1
	vkLControl         = 0xA2
	vkRControl         = 0xA3
	vkLMenu            = 0xA4
	vkRMenu            = 0xA5
	vkDummyMask        = 0xFF
)

type kbdLLHookStruct struct {
	vkCode      uint32
	scanCode    uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

type compiledHookBinding struct {
	id   string
	mods uint8
	vk   uint16
	fn   func()
}

type keyHookState struct {
	hotkeys   []compiledHookBinding
	recording bool
	keyTest   bool
	onRecord  func(string)
	onKeyTest func(KeyHookEvent)
}

type keyHookMsg struct {
	record  string
	keyTest *KeyHookEvent
}

var (
	keyHookMu        sync.Mutex
	keyHookEnabled   bool
	keyHookRecording bool
	keyHookTesting   bool
	keyHookBindings  []compiledHookBinding
	keyHookOnRecord  func(string)
	keyHookOnTest    func(KeyHookEvent)

	keyHookStatePtr atomic.Pointer[keyHookState]
	keyHookHandle   atomic.Uintptr
	keyHookRunning  atomic.Bool
	keyHookThreadID atomic.Uint32
	keyHookStopped  chan struct{}

	keyHookCBOnce     sync.Once
	keyHookCB         uintptr
	keyHookWorkerOnce sync.Once
	keyHookCh         chan keyHookMsg
	keyHookOwnPID     = uint32(os.Getpid())

	// 以下两个状态仅在钩子专用 OS 线程上读写。
	hookSwallowedVK [256]bool
	hookTestDown    = map[string]bool{}
)

// KeyHookSupported 报告当前平台是否支持低级键盘钩子。
func KeyHookSupported() bool { return true }

// KeyHookRunning 报告低级键盘钩子线程当前是否已挂载运行。
func KeyHookRunning() bool { return keyHookRunning.Load() }

// SetKeyHookCallbacks 设置快捷键录制与按键测试的事件回调。
func SetKeyHookCallbacks(onRecord func(string), onKeyTest func(KeyHookEvent)) {
	keyHookMu.Lock()
	defer keyHookMu.Unlock()
	keyHookOnRecord = onRecord
	keyHookOnTest = onKeyTest
	publishKeyHookStateLocked()
}

// ConfigureKeyHook 热更新低级键盘钩子开关与兜底快捷键绑定。
func ConfigureKeyHook(enabled bool, bindings []HookBinding) error {
	compiled := make([]compiledHookBinding, 0, len(bindings))
	for _, b := range bindings {
		if b.Fn == nil {
			continue
		}
		mods, vk, ok := ParseWinAccel(b.Accel)
		if !ok || isUnsafeHookCombo(mods, vk) {
			continue
		}
		compiled = append(compiled, compiledHookBinding{
			id:   b.ID,
			mods: mods,
			vk:   vk,
			fn:   b.Fn,
		})
	}
	keyHookMu.Lock()
	defer keyHookMu.Unlock()
	keyHookEnabled = enabled
	keyHookBindings = compiled
	publishKeyHookStateLocked()
	return syncKeyHookLocked()
}

// SetKeyHookRecording 设置是否处于快捷键录制模式（仅在总开关开启且本窗口在前台时生效）。
func SetKeyHookRecording(active bool) error {
	keyHookMu.Lock()
	defer keyHookMu.Unlock()
	keyHookRecording = active
	publishKeyHookStateLocked()
	return syncKeyHookLocked()
}

// SetKeyHookTest 设置是否处于按键测试模式（仅在总开关开启且本窗口在前台时生效）。
func SetKeyHookTest(active bool) error {
	keyHookMu.Lock()
	defer keyHookMu.Unlock()
	keyHookTesting = active
	publishKeyHookStateLocked()
	return syncKeyHookLocked()
}

// StopKeyHook 彻底卸载并停止低级键盘钩子线程。
func StopKeyHook() {
	keyHookMu.Lock()
	defer keyHookMu.Unlock()
	keyHookEnabled = false
	keyHookRecording = false
	keyHookTesting = false
	keyHookBindings = nil
	publishKeyHookStateLocked()
	stopKeyHookLocked()
}

func publishKeyHookStateLocked() {
	st := &keyHookState{
		hotkeys:   keyHookBindings,
		recording: keyHookRecording,
		keyTest:   keyHookTesting,
		onRecord:  keyHookOnRecord,
		onKeyTest: keyHookOnTest,
	}
	keyHookStatePtr.Store(st)
}

func syncKeyHookLocked() error {
	need := keyHookEnabled && (len(keyHookBindings) > 0 || keyHookRecording || keyHookTesting)
	if !need {
		stopKeyHookLocked()
		return nil
	}
	if keyHookRunning.Load() {
		return nil
	}
	return startKeyHookLocked()
}

func ensureKeyHookWorker() {
	keyHookWorkerOnce.Do(func() {
		keyHookCh = make(chan keyHookMsg, 64)
		go func() {
			for msg := range keyHookCh {
				st := keyHookStatePtr.Load()
				if st == nil {
					continue
				}
				if msg.record != "" && st.onRecord != nil {
					st.onRecord(msg.record)
				}
				if msg.keyTest != nil && st.onKeyTest != nil {
					st.onKeyTest(*msg.keyTest)
				}
			}
		}()
	})
}

func startKeyHookLocked() error {
	ensureKeyHookWorker()
	keyHookCBOnce.Do(func() {
		keyHookCB = syscall.NewCallback(lowLevelKeyboardProc)
	})

	ready := make(chan error, 1)
	stopped := make(chan struct{})
	keyHookStopped = stopped

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer func() {
			keyHookRunning.Store(false)
			keyHookHandle.Store(0)
			clear(hookSwallowedVK[:])
			clear(hookTestDown)
			close(stopped)
		}()

		// 先调用一次 PeekMessageW 强制为该线程创建消息队列。
		var msg winMsg
		procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, pmNoRemove)

		tid, _, _ := procGetCurrentThreadId.Call()
		hMod, _, _ := procGetModuleHandleW.Call(0)
		hook, _, err := procSetWindowsHookExW.Call(whKeyboardLL, keyHookCB, hMod, 0)
		if hook == 0 {
			ready <- fmt.Errorf("安装低级键盘钩子失败：%v", err)
			return
		}
		keyHookThreadID.Store(uint32(tid))
		keyHookHandle.Store(hook)
		keyHookRunning.Store(true)
		ready <- nil

		defer func() {
			procUnhookWindowsHookEx.Call(hook)
		}()

		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()

	err := <-ready
	if err != nil {
		<-stopped
		keyHookStopped = nil
		keyHookThreadID.Store(0)
		return err
	}
	return nil
}

func stopKeyHookLocked() {
	tid := keyHookThreadID.Load()
	stopped := keyHookStopped
	if tid == 0 && stopped == nil {
		return
	}
	if tid != 0 {
		procPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	}
	if stopped != nil {
		select {
		case <-stopped:
		case <-time.After(2 * time.Second):
		}
	}
	keyHookThreadID.Store(0)
	keyHookStopped = nil
}

func hookAsyncMods() uint8 {
	var mods uint8
	if isAsyncVKDown(vkLWin) || isAsyncVKDown(vkRWin) {
		mods |= hookModWin
	}
	if isAsyncVKDown(vkLControl) || isAsyncVKDown(vkRControl) {
		mods |= hookModCtrl
	}
	if isAsyncVKDown(vkLMenu) || isAsyncVKDown(vkRMenu) {
		mods |= hookModAlt
	}
	if isAsyncVKDown(vkLShift) || isAsyncVKDown(vkRShift) {
		mods |= hookModShift
	}
	return mods
}

func isAsyncVKDown(vk uintptr) bool {
	r, _, _ := procGetAsyncKeyState.Call(vk)
	return int16(r) < 0
}

func isOwnWindowForeground() bool {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == 0 {
		return false
	}
	var pid uint32
	procGetWindowThreadProcessID.Call(fg, uintptr(unsafe.Pointer(&pid)))
	return pid == keyHookOwnPID
}

// sendDummyKey 注入一个未分配的无害虚键，防止松开 Win 键时触发系统开始菜单。
func sendDummyKey() {
	sendInputs([]input{
		{inputType: inputKeyboard, ki: keybdInput{wVk: vkDummyMask}},
		{inputType: inputKeyboard, ki: keybdInput{wVk: vkDummyMask, dwFlags: keyEventUp}},
	})
}

func enqueueKeyHookMsg(m keyHookMsg) {
	select {
	case keyHookCh <- m:
	default:
	}
}

func lowLevelKeyboardProc(nCode, wParam, lParam uintptr) uintptr {
	h := keyHookHandle.Load()
	if int32(nCode) < 0 || lParam == 0 {
		r, _, _ := procCallNextHookEx.Call(h, nCode, wParam, lParam)
		return r
	}
	var kb kbdLLHookStruct
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&kb)), lParam, unsafe.Sizeof(kb))
	if kb.flags&(llkhfInjected|llkhfLowerILInject) != 0 {
		r, _, _ := procCallNextHookEx.Call(h, nCode, wParam, lParam)
		return r
	}

	isDown := wParam == wmKeyDown || wParam == wmSysKeyDown
	isUp := wParam == wmKeyUp || wParam == wmSysKeyUp
	if !isDown && !isUp {
		r, _, _ := procCallNextHookEx.Call(h, nCode, wParam, lParam)
		return r
	}

	vk := uint16(kb.vkCode)
	extended := kb.flags&llkhfExtended != 0

	if isUp && vk < 256 && hookSwallowedVK[vk] {
		hookSwallowedVK[vk] = false
		return 1
	}

	st := keyHookStatePtr.Load()
	if st == nil {
		r, _, _ := procCallNextHookEx.Call(h, nCode, wParam, lParam)
		return r
	}

	mods := hookAsyncMods()

	// 优先级 1：按键测试（仅在本应用窗口在前台时拦截回显）。
	if st.keyTest && st.onKeyTest != nil {
		if !isOwnWindowForeground() {
			if len(hookTestDown) > 0 {
				clear(hookTestDown)
			}
		} else if !isUnsafeHookCombo(mods, vk) {
			if code, key, _ := vkToDOM(vk, kb.scanCode, extended); code != "" {
				if isDown {
					if hookTestDown[code] {
						return 1
					}
					hookTestDown[code] = true
					ev := KeyHookEvent{Code: code, Key: key, KeyCode: int(vk), Down: true}
					enqueueKeyHookMsg(keyHookMsg{keyTest: &ev})
					return 1
				}
				if hookTestDown[code] {
					delete(hookTestDown, code)
					ev := KeyHookEvent{Code: code, Key: key, KeyCode: int(vk), Down: false}
					enqueueKeyHookMsg(keyHookMsg{keyTest: &ev})
					return 1
				}
			}
		}
	}

	// 优先级 2：快捷键录制（仅在本应用窗口在前台时拦截）。
	if st.recording && st.onRecord != nil && isOwnWindowForeground() {
		if isUnsafeHookCombo(mods, vk) {
			r, _, _ := procCallNextHookEx.Call(h, nCode, wParam, lParam)
			return r
		}
		// 单独的 Esc 留给前端取消录制；修饰键自身放行以保持 GetAsyncKeyState 准确。
		if (vk == 0x1B && mods == 0) || isHookModifierVK(vk) {
			r, _, _ := procCallNextHookEx.Call(h, nCode, wParam, lParam)
			return r
		}
		if isDown {
			if vk < 256 && hookSwallowedVK[vk] {
				return 1
			}
			_, _, accelKey := vkToDOM(vk, kb.scanCode, extended)
			if accel := formatCapturedAccel(mods, accelKey); accel != "" {
				if mods&hookModWin != 0 {
					sendDummyKey()
				}
				if vk < 256 {
					hookSwallowedVK[vk] = true
				}
				enqueueKeyHookMsg(keyHookMsg{record: accel})
				return 1
			}
		}
	}

	// 优先级 3：兜底全局快捷键（如 Win+V）。
	if isDown && len(st.hotkeys) > 0 {
		if vk < 256 && hookSwallowedVK[vk] {
			return 1
		}
		for _, hk := range st.hotkeys {
			if hk.vk == vk && hk.mods == mods {
				if mods&hookModWin != 0 {
					sendDummyKey()
				}
				if vk < 256 {
					hookSwallowedVK[vk] = true
				}
				go hk.fn()
				return 1
			}
		}
	}

	r, _, _ := procCallNextHookEx.Call(h, nCode, wParam, lParam)
	return r
}
