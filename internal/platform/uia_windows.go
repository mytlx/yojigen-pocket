//go:build windows

package platform

import (
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// 用 UI Automation 读取前台应用里选中的文字：只读，不发按键，也不动剪贴板。
//
// UI Automation 是 COM 接口，这里不用 cgo，按虚表下标直接调用。下标照 UIAutomationClient.idl 的声明顺序，
// IUnknown 的三个方法占 0、1、2。所有调用都放在一个固定的系统线程里（多线程套间），
// 这样不受调用方所在线程的套间类型影响，对方应用卡住时也只卡这一个线程。

var (
	oleaut32 = syscall.NewLazyDLL("oleaut32.dll")

	procCoCreateInstance  = ole32.NewProc("CoCreateInstance")
	procSysFreeString     = oleaut32.NewProc("SysFreeString")
	procSysStringLen      = oleaut32.NewProc("SysStringLen")
	procGetCurrentProcess = kernel32.NewProc("GetCurrentProcessId")
)

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidCUIAutomation8 = comGUID{0xe22ad333, 0xb25f, 0x460c, [8]byte{0x83, 0xd0, 0x05, 0x81, 0x10, 0x73, 0x95, 0xc9}}
	clsidCUIAutomation  = comGUID{0xff48dba4, 0x60ef, 0x4201, [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	iidIUIAutomation    = comGUID{0x30cbe57d, 0xd9d0, 0x452a, [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
	iidIUIAutomation2   = comGUID{0x34723aff, 0x0c9d, 0x49d0, [8]byte{0x98, 0x96, 0x7a, 0xb5, 0x2d, 0xf8, 0xcd, 0x8a}}
	iidTextPattern      = comGUID{0x32eba289, 0x3583, 0x42c9, [8]byte{0x9c, 0x59, 0x3b, 0x6d, 0x9a, 0x1e, 0x9b, 0x6a}}
)

const (
	coinitMultithreaded = 0x0
	clsctxInprocServer  = 0x1
	uiaTextPatternID    = 10014

	// 虚表下标
	uiaGetFocusedElement      = 8  // IUIAutomation::GetFocusedElement
	uiaPutConnectionTimeout   = 61 // IUIAutomation2::put_ConnectionTimeout
	uiaPutTransactionTimeout  = 63 // IUIAutomation2::put_TransactionTimeout
	elemGetCurrentPatternAs   = 14 // IUIAutomationElement::GetCurrentPatternAs
	elemGetCurrentClassName   = 30 // IUIAutomationElement::get_CurrentClassName
	textPatternGetSelection   = 5  // IUIAutomationTextPattern::GetSelection
	rangeArrayGetLength       = 3  // IUIAutomationTextRangeArray::get_Length
	rangeArrayGetElement      = 4  // IUIAutomationTextRangeArray::GetElement
	textRangeGetText          = 12 // IUIAutomationTextRange::GetText
	iunknownRelease           = 2
	uiaTimeoutMillis          = 200     // 对方应用卡住时，单次跨进程调用最多等这么久
	uiaMaxSelectionCharacters = 1 << 20 // 一次最多读这么多字，防止全选了一本书
)

// comCall 调用 COM 对象虚表里第 idx 个方法，this 指针作为第一个参数。
func comCall(obj unsafe.Pointer, idx int, args ...uintptr) int32 {
	vtbl := *(**[64]uintptr)(obj)
	full := make([]uintptr, 0, len(args)+1)
	full = append(full, uintptr(obj))
	full = append(full, args...)
	r, _, _ := syscall.SyscallN(vtbl[idx], full...)
	return int32(r)
}

func comRelease(obj unsafe.Pointer) {
	if obj != nil {
		comCall(obj, iunknownRelease)
	}
}

// bstrToString 把 BSTR 转成字符串并释放它。
func bstrToString(b *uint16) string {
	if b == nil {
		return ""
	}
	defer procSysFreeString.Call(uintptr(unsafe.Pointer(b)))
	n, _, _ := procSysStringLen.Call(uintptr(unsafe.Pointer(b)))
	if n == 0 {
		return ""
	}
	return string(utf16.Decode(unsafe.Slice(b, int(n))))
}

// uiaSelection 是一次读取的结果。
type uiaSelection struct {
	text      string
	ok        bool   // 焦点控件支持文本模式，text 就是它的选区（可能为空）
	className string // 焦点控件的类名，用来认出网页里的终端（xterm.js）
}

type uiaRequest struct{ reply chan uiaSelection }

var (
	uiaOnce     sync.Once
	uiaRequests = make(chan uiaRequest)

	// 最近一次读到的焦点控件类名，SendCopy 判断要不要按复制键时用。
	lastFocus struct {
		sync.Mutex
		className string
		at        time.Time
	}
)

// uiaWorker 独占一个系统线程，创建一次 IUIAutomation，之后逐个处理读取请求。
func uiaWorker() {
	runtime.LockOSThread()
	if hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded); int32(hr) < 0 {
		for req := range uiaRequests {
			req.reply <- uiaSelection{}
		}
		return
	}
	var auto unsafe.Pointer
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation8)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation2)), uintptr(unsafe.Pointer(&auto)))
	if int32(hr) >= 0 && auto != nil {
		// Windows 8 以上：给跨进程调用设上限，对方应用卡住时很快放弃。
		comCall(auto, uiaPutConnectionTimeout, uiaTimeoutMillis)
		comCall(auto, uiaPutTransactionTimeout, uiaTimeoutMillis)
	} else {
		auto = nil
		hr, _, _ = procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&auto)))
		if int32(hr) < 0 {
			auto = nil
		}
	}
	for req := range uiaRequests {
		if auto == nil {
			req.reply <- uiaSelection{}
			continue
		}
		req.reply <- readFocusedSelection(auto)
	}
}

func readFocusedSelection(auto unsafe.Pointer) (sel uiaSelection) {
	defer func() {
		if recover() != nil {
			sel = uiaSelection{}
		}
	}()
	var elem unsafe.Pointer
	if comCall(auto, uiaGetFocusedElement, uintptr(unsafe.Pointer(&elem))) < 0 || elem == nil {
		return sel
	}
	defer comRelease(elem)

	var cls *uint16
	if comCall(elem, elemGetCurrentClassName, uintptr(unsafe.Pointer(&cls))) >= 0 {
		sel.className = bstrToString(cls)
	}

	var pattern unsafe.Pointer
	if comCall(elem, elemGetCurrentPatternAs, uiaTextPatternID, uintptr(unsafe.Pointer(&iidTextPattern)), uintptr(unsafe.Pointer(&pattern))) < 0 || pattern == nil {
		return sel // 焦点控件不支持文本模式
	}
	defer comRelease(pattern)

	var ranges unsafe.Pointer
	if comCall(pattern, textPatternGetSelection, uintptr(unsafe.Pointer(&ranges))) < 0 || ranges == nil {
		return sel
	}
	defer comRelease(ranges)

	var n int32
	if comCall(ranges, rangeArrayGetLength, uintptr(unsafe.Pointer(&n))) < 0 {
		return sel
	}
	parts := make([]string, 0, n)
	for i := int32(0); i < n; i++ {
		var r unsafe.Pointer
		if comCall(ranges, rangeArrayGetElement, uintptr(i), uintptr(unsafe.Pointer(&r))) < 0 || r == nil {
			continue
		}
		var text *uint16
		if comCall(r, textRangeGetText, uiaMaxSelectionCharacters, uintptr(unsafe.Pointer(&text))) >= 0 {
			if s := bstrToString(text); s != "" {
				parts = append(parts, s)
			}
		}
		comRelease(r)
	}
	sel.text = strings.Join(parts, "\n")
	sel.ok = true
	return sel
}

// focusedSelection 通过 UI Automation 读焦点控件的选区。worker 忙（上一次还卡在某个应用里）或超时都算读不到。
func focusedSelection() uiaSelection {
	uiaOnce.Do(func() { go uiaWorker() })
	req := uiaRequest{reply: make(chan uiaSelection, 1)}
	select {
	case uiaRequests <- req:
	case <-time.After(40 * time.Millisecond):
		return uiaSelection{}
	}
	select {
	case sel := <-req.reply:
		lastFocus.Lock()
		lastFocus.className, lastFocus.at = sel.className, time.Now()
		lastFocus.Unlock()
		return sel
	case <-time.After(350 * time.Millisecond):
		return uiaSelection{}
	}
}

// recentFocusClass 返回刚才读选区时看到的焦点控件类名（一秒内有效）。
func recentFocusClass() string {
	lastFocus.Lock()
	defer lastFocus.Unlock()
	if time.Since(lastFocus.at) > time.Second {
		return ""
	}
	return lastFocus.className
}

// frontIsSelf 报告前台窗口是不是本进程的。对自己的窗口发 UI Automation 请求，
// 要由自己的界面线程来回答，这里不去碰。
func frontIsSelf() bool {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return false
	}
	var pid uint32
	procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	self, _, _ := procGetCurrentProcess.Call()
	return pid != 0 && uintptr(pid) == self
}
