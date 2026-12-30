//go:build !windows && !darwin

package platform

// CaretScreenPoint 在其他平台返回 ok=false，由调用方回退到鼠标位置。
func CaretScreenPoint() (x, y int, ok bool) { return 0, 0, false }
