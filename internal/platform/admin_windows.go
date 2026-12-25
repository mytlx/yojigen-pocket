package platform

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"time"

	"golang.org/x/sys/windows"
)

type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	hwnd       uintptr
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instApp    uintptr
	idList     uintptr
	class      *uint16
	keyClass   uintptr
	hotKey     uint32
	icon       uintptr
	process    windows.Handle
}

var procShellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// IsAdmin 报告本应用自己是不是以管理员身份运行的。
func IsAdmin() bool { return windows.GetCurrentProcessToken().IsElevated() }

// StartAsAdmin 以管理员身份打开一个程序（或 .msc 这类按文件关联打开的东西），不等它结束。
// Windows 会弹出用户账户控制的确认框，用户点了“否”返回 ErrAdminCanceled。
func StartAsAdmin(file string, args ...string) error {
	_, err := runas(file, args, DefaultWorkDir(), windows.SW_SHOWNORMAL, false)
	return err
}

// StartFileAsAdmin 以管理员身份打开一个程序、脚本或快捷方式，和资源管理器右键的“以管理员身份运行”一样。
// 快捷方式用它自己设的起始位置；其他的在文件所在的文件夹里运行。
func StartFileAsAdmin(file string) error {
	dir := ""
	if !strings.EqualFold(filepath.Ext(file), ".lnk") {
		dir = WorkDir(file)
	}
	_, err := runas(file, nil, dir, windows.SW_SHOWNORMAL, false)
	return err
}

// RunAsAdminHidden 以管理员身份运行一个不需要窗口的程序（比如提权后的自己），等它结束，返回它的退出码。
func RunAsAdminHidden(file string, args []string, dir string) (uint32, error) {
	return runas(file, args, dir, windows.SW_HIDE, true)
}

func runas(file string, args []string, dir string, show int32, wait bool) (uint32, error) {
	quoted := make([]string, 0, len(args))
	for _, a := range args {
		quoted = append(quoted, syscall.EscapeArg(a))
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	f, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return 0, err
	}
	params, err := windows.UTF16PtrFromString(strings.Join(quoted, " "))
	if err != nil {
		return 0, err
	}
	var d *uint16
	if dir != "" {
		d, _ = windows.UTF16PtrFromString(dir)
	}
	const noCloseProcess, noAsync, noUI = 0x40, 0x100, 0x400
	info := shellExecuteInfo{mask: noCloseProcess | noAsync | noUI, verb: verb, file: f, parameters: params, directory: d, show: show}
	info.size = uint32(unsafe.Sizeof(info))

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE) == nil {
		defer windows.CoUninitialize()
	}
	if ok, _, err := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return 0, ErrAdminCanceled
		}
		return 0, fmt.Errorf("没有拿到管理员权限：%w", err)
	}
	if info.process == 0 {
		return 0, nil // 交给了已经在运行的程序（比如资源管理器），没有新进程
	}
	defer windows.CloseHandle(info.process)
	if !wait {
		return 0, nil
	}
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return 0, err
	}
	return code, nil
}

// WaitProcessExit 等待指定 PID 的进程退出（用于在以管理员身份重启时等旧实例释放单实例锁）。
func WaitProcessExit(pid int, timeout time.Duration) {
	if pid <= 0 {
		return
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return // 进程已退出或无权访问
	}
	defer windows.CloseHandle(h)
	ms := uint32(timeout / time.Millisecond)
	if timeout <= 0 {
		ms = windows.INFINITE
	}
	_, _ = windows.WaitForSingleObject(h, ms)
}
