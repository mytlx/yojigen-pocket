//go:build !windows

package platform

import (
	"errors"
	"os"
	"time"
)

var errAdminWindowsOnly = errors.New("只有 Windows 上需要以管理员身份打开")

// IsAdmin 报告本应用自己是不是以管理员（root）身份运行的。
func IsAdmin() bool { return os.Geteuid() == 0 }

// StartAsAdmin 只在 Windows 上有意义。
func StartAsAdmin(string, ...string) error { return errAdminWindowsOnly }

// StartFileAsAdmin 只在 Windows 上有意义。
func StartFileAsAdmin(string) error { return errAdminWindowsOnly }

// RunAsAdminHidden 只在 Windows 上有意义。
func RunAsAdminHidden(string, []string, string) (uint32, error) { return 0, errAdminWindowsOnly }

// WaitProcessExit 只在 Windows 上用于提权重启时等待旧实例退出。
func WaitProcessExit(int, time.Duration) {}
