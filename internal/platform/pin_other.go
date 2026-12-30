//go:build !windows

package platform

// PinSupported 报告这个系统能不能置顶别的程序的窗口。
func PinSupported() bool { return false }

// OnPinChange 设置置顶的窗口有增减时的回调。
func OnPinChange(func()) {}

// PinOptions 返回当前生效的边框样式和排除的程序列表副本。
func PinOptions() (PinStyle, []string) { return PinStyle{}, nil }

// SetPinOptions 换边框的样子和排除的程序。
func SetPinOptions(PinStyle, []string) {}

// TogglePin 置顶前台窗口；它已经置顶了就取消。
func TogglePin() (PinResult, error) { return PinResult{}, ErrPinUnsupported }

// PinnedWindows 列出现在置顶的窗口。
func PinnedWindows() []PinnedWindow { return nil }

// Unpin 取消一个窗口的置顶。
func Unpin(uint64) error { return ErrPinUnsupported }

// UnpinAll 取消全部置顶。
func UnpinAll() {}

// AccentColor 返回系统的强调色，读不到时为空。
func AccentColor() string { return "" }
