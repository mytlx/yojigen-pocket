package platform

import "testing"

func TestChooseCopyKey(t *testing.T) {
	cases := []struct {
		name                        string
		windowClass, process, focus string
		want                        copyKey
	}{
		{"Windows Terminal", "CASCADIA_HOSTING_WINDOW_CLASS", "WindowsTerminal.exe", "TermControl", copyNone},
		{"传统控制台", "ConsoleWindowClass", "cmd.exe", "", copyNone},
		{"Git Bash", "mintty", "mintty.exe", "", copyNone},
		{"只认出进程名", "SomeWindow", "Alacritty.exe", "", copyNone},
		{"VS Code 的终端", "Chrome_WidgetWin_1", "Code.exe", "xterm-helper-textarea", copyNone},
		{"VS Code 的编辑区", "Chrome_WidgetWin_1", "Code.exe", "inputarea monaco-mouse-cursor-text", copyCtrlInsert},
		{"JetBrains", "SunAwtFrame", "idea64.exe", "", copyCtrlInsert},
		{"浏览器", "Chrome_WidgetWin_1", "chrome.exe", "", copyCtrlC},
		{"记事本", "Notepad", "notepad.exe", "RichEditD2DPT", copyCtrlC},
	}
	for _, tc := range cases {
		if got := chooseCopyKey(tc.windowClass, tc.process, tc.focus); got != tc.want {
			t.Errorf("%s: chooseCopyKey(%q, %q, %q) = %d, want %d", tc.name, tc.windowClass, tc.process, tc.focus, got, tc.want)
		}
	}
}
