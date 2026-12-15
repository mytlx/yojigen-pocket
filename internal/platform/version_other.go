//go:build !windows

package platform

// SyncInstalledVersion 只在 Windows 上需要同步卸载项版本号。
func SyncInstalledVersion(string, string) {}
