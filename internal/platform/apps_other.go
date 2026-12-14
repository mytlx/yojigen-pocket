//go:build !darwin && !windows

package platform

func FrontAppQuick() App { return App{} }
func RunningApps() []App { return nil }
