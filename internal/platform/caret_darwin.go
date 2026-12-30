//go:build darwin

package platform

// CaretScreenPoint 在 macOS 上暂不读取输入光标（纯 Go 无 cgo），由调用方平滑回退到鼠标位置。
func CaretScreenPoint() (x, y int, ok bool) { return 0, 0, false }
