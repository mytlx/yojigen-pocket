//go:build !windows

package platform

// RevealInFolder 只在 Windows 上用；其他系统由调用方用 mygo 的 ShowItemInFolder。
func RevealInFolder(string) error { return ErrUnsupported }

// ShowProperties 只在 Windows 上有。
func ShowProperties(string) error { return ErrUnsupported }

// AppFile 是开始菜单里一个应用对应的文件，只在 Windows 上有。
type AppFile struct {
	Program  string
	Shortcut string
}

// AppFiles 只在 Windows 上有意义。
func AppFiles() (map[string]AppFile, error) { return nil, ErrUnsupported }
