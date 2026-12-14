//go:build !darwin && !windows

package hosts

import "errors"

func systemPath() string { return "/etc/hosts" }

type systemElevated struct{}

var errUnsupported = errors.New("这个系统上还不能请求管理员权限")

func (systemElevated) Write(_, _, _, _ string) error { return errUnsupported }
func (systemElevated) Grant(string, bool) error      { return errUnsupported }

func flushDNS() {}

// Helper 只在 Windows 上用。
func Helper([]string) (int, bool) { return 0, false }
