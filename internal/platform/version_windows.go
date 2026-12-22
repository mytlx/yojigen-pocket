package platform

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// SyncInstalledVersion 在 Windows 原地更新后同步“设置 > 应用”里的 DisplayVersion 注册表字段。
// 仅当安装目录与当前可执行文件目录一致且注册表项已存在时更新；便携版或权限不足时静默跳过。
func SyncInstalledVersion(identifier, version string) {
	if identifier == "" || version == "" {
		return
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	exeDir := filepath.Clean(filepath.Dir(exe))

	keyPath := `Software\Microsoft\Windows\CurrentVersion\Uninstall\` + identifier
	k, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()

	loc, _, err := k.GetStringValue("InstallLocation")
	if err != nil || loc == "" {
		return
	}
	if !strings.EqualFold(filepath.Clean(loc), exeDir) {
		return
	}
	cur, _, err := k.GetStringValue("DisplayVersion")
	if err == nil && cur == version {
		return
	}
	_ = k.SetStringValue("DisplayVersion", version)
}
