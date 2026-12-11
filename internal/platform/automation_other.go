//go:build !darwin

package platform

import "errors"

// Automation 只在 macOS 上有意义。
func Automation(string) AutomationStatus { return AutomationUnknown }

// OpenAutomationSettings 只在 macOS 上有意义。
func OpenAutomationSettings() {}

// LockScreen 在这里没有直接的接口，调用方用系统命令。
func LockScreen() error { return errors.New("没有直接锁屏的接口") }
