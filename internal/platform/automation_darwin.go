//go:build darwin

package platform

import (
	"errors"
	"os/exec"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	coreServicesLib = "/System/Library/Frameworks/CoreServices.framework/CoreServices"
	aeLib           = "/System/Library/Frameworks/CoreServices.framework/Frameworks/AE.framework/AE"
	loginLib        = "/System/Library/PrivateFrameworks/login.framework/Versions/Current/login"
)

var (
	aeOnce                          sync.Once
	aeCreateDesc, aeDispose, aePerm uintptr
)

func loadAE() bool {
	aeOnce.Do(func() {
		for _, path := range []string{coreServicesLib, aeLib} {
			lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				continue
			}
			aeCreateDesc, _ = purego.Dlsym(lib, "AECreateDesc")
			aeDispose, _ = purego.Dlsym(lib, "AEDisposeDesc")
			aePerm, _ = purego.Dlsym(lib, "AEDeterminePermissionToAutomateTarget")
			if aeCreateDesc != 0 && aeDispose != 0 && aePerm != 0 {
				return
			}
		}
	})
	return aeCreateDesc != 0 && aeDispose != 0 && aePerm != 0
}

type aeDesc struct {
	descriptorType uint32
	dataHandle     uintptr
}

// Automation 查本应用能不能控制另一个应用（按应用标识，比如 com.apple.finder）。
// 只是查，不会弹出授权框。对方没在运行时查不了，返回 AutomationUnknown。
func Automation(bundleID string) AutomationStatus {
	if !loadAE() || bundleID == "" {
		return AutomationUnknown
	}
	const typeApplicationBundleID, typeWildCard = 0x62756e64, 0x2a2a2a2a // 'bund'、'****'
	id := []byte(bundleID)
	var desc aeDesc
	r, _, _ := purego.SyscallN(aeCreateDesc, typeApplicationBundleID, uintptr(unsafe.Pointer(&id[0])), uintptr(len(id)), uintptr(unsafe.Pointer(&desc)))
	if int16(r) != 0 {
		return AutomationUnknown
	}
	defer purego.SyscallN(aeDispose, uintptr(unsafe.Pointer(&desc)))
	st, _, _ := purego.SyscallN(aePerm, uintptr(unsafe.Pointer(&desc)), typeWildCard, typeWildCard, 0)
	switch int32(st) {
	case 0:
		return AutomationAllowed
	case -1743: // errAEEventNotPermitted
		return AutomationDenied
	case -1744: // errAEEventWouldRequireUserConsent
		return AutomationNotAsked
	}
	return AutomationUnknown // -600：对方没在运行
}

// OpenAutomationSettings 打开系统设置里的「自动化」。
func OpenAutomationSettings() {
	_ = exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_Automation").Start()
}

func lockScreenFunc() (uintptr, error) {
	lib, err := purego.Dlopen(loginLib, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return 0, err
	}
	fn, err := purego.Dlsym(lib, "SACLockScreenImmediate")
	if err != nil || fn == 0 {
		return 0, errors.New("这个系统版本没有直接锁屏的接口")
	}
	return fn, nil
}

// LockScreen 直接锁屏。用的是系统登录窗口自己的接口，不需要辅助功能和自动化权限；
// 拿不到这个接口时返回错误，调用方再用别的办法。
func LockScreen() error {
	fn, err := lockScreenFunc()
	if err != nil {
		return err
	}
	purego.SyscallN(fn)
	return nil
}
