//go:build !windows

package platform

// KeyHookSupported 报告当前平台是否支持低级键盘钩子。
func KeyHookSupported() bool { return false }

// KeyHookRunning 报告低级键盘钩子线程当前是否已挂载运行。
func KeyHookRunning() bool { return false }

// SetKeyHookCallbacks 设置快捷键录制与按键测试的事件回调。
func SetKeyHookCallbacks(func(string), func(KeyHookEvent)) {}

// ConfigureKeyHook 热更新低级键盘钩子开关与兜底快捷键绑定。
func ConfigureKeyHook(bool, []HookBinding) error { return nil }

// SetKeyHookRecording 设置是否处于快捷键录制模式。
func SetKeyHookRecording(bool) error { return nil }

// SetKeyHookTest 设置是否处于按键测试模式。
func SetKeyHookTest(bool) error { return nil }

// StopKeyHook 卸载并停止低级键盘钩子线程。
func StopKeyHook() {}
