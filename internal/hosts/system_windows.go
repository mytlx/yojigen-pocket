package hosts

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// helperFlag 是提权后的自己收到的第一个参数。
const helperFlag = "--hosts-helper"

const (
	exitChanged = 3
	exitBadCopy = 4
	exitFailed  = 5
)

func systemDir() string {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return `C:\Windows\System32`
	}
	return dir
}

func systemPath() string { return filepath.Join(systemDir(), "drivers", "etc", "hosts") }

type systemElevated struct{}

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

// asAdmin 以管理员身份再启动一次自己，只做一件事就退出。系统会弹出用户账户控制的确认框。
func asAdmin(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	quoted := make([]string, 0, len(args)+1)
	for _, a := range append([]string{helperFlag}, args...) {
		quoted = append(quoted, syscall.EscapeArg(a))
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(strings.Join(quoted, " "))
	if err != nil {
		return err
	}
	dir, _ := windows.UTF16PtrFromString(systemDir())
	const noCloseProcess, noAsync, noUI = 0x40, 0x100, 0x400
	info := shellExecuteInfo{mask: noCloseProcess | noAsync | noUI, verb: verb, file: file, parameters: params, directory: dir}
	info.size = uint32(unsafe.Sizeof(info))

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE) == nil {
		defer windows.CoUninitialize()
	}
	if ok, _, err := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return ErrCanceled
		}
		return fmt.Errorf("没有拿到管理员权限：%w", err)
	}
	defer windows.CloseHandle(info.process)
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return err
	}
	switch code {
	case 0:
		return nil
	case exitChanged:
		return ErrChanged
	}
	return fmt.Errorf("没有写成（代码 %d），可能被安全软件拦下了。请在它的设置里允许修改 hosts 文件", code)
}

// Write 不把路径交给提权后的自己：它只会写系统的 hosts 文件。
func (systemElevated) Write(_, src, sum, old string) error { return asAdmin("write", src, sum, old) }

func (systemElevated) Grant(_ string, allow bool) error {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	if allow {
		return asAdmin("grant", u.User.Sid.String())
	}
	return asAdmin("revoke", u.User.Sid.String())
}

var sidFormat = regexp.MustCompile(`^S-1(-\d+)+$`)

// Helper 是提权后的自己要做的事。不是以这种方式启动时返回 false，照常运行应用。
func Helper(args []string) (code int, handled bool) {
	if len(args) == 0 || args[0] != helperFlag {
		return 0, false
	}
	path := systemPath()
	switch {
	case len(args) == 5 && args[1] == "write":
		return helperWrite(path, args[2], args[3], args[4]), true
	case len(args) == 3 && sidFormat.MatchString(args[2]) && (args[1] == "grant" || args[1] == "revoke"):
		flag, value := "/grant", "*"+args[2]+":(R,W)"
		if args[1] == "revoke" {
			flag, value = "/remove:g", "*"+args[2]
		}
		clearReadOnly(path)
		if quiet(filepath.Join(systemDir(), "icacls.exe"), path, flag, value) != nil {
			return exitFailed, true
		}
		return 0, true
	}
	return exitFailed, true
}

func helperWrite(path, src, want, old string) int {
	next, err := os.ReadFile(src)
	if err != nil || sum(next) != want {
		return exitBadCopy
	}
	cur, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return exitFailed
	}
	if sum(cur) != old {
		return exitChanged
	}
	clearReadOnly(path)
	if writeInPlace(path, next) != nil {
		return exitFailed
	}
	flushDNS()
	return 0
}

// clearReadOnly 去掉只读属性：有些安全软件和教程会给 hosts 加上它，加了之后管理员也写不进去。
func clearReadOnly(path string) {
	if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o200 == 0 {
		_ = os.Chmod(path, 0o666)
	}
}

func quiet(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

func flushDNS() { _ = quiet(filepath.Join(systemDir(), "ipconfig.exe"), "/flushdns") }
