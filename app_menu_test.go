package main

import "testing"

func TestMenuAccelerator(t *testing.T) {
	for in, want := range map[string]string{
		"enter":         "Enter",
		"mod+enter":     "CmdOrCtrl+Enter",
		"mod+shift+p":   "CmdOrCtrl+Shift+P",
		"mod+backspace": "CmdOrCtrl+Backspace",
		"alt+up":        "Alt+Up",
		"":              "",
		"mod+F13":       "", // 认不出的就不显示
		"hyper+k":       "",
	} {
		if got := menuAccelerator(in); got != want {
			t.Errorf("%q → %q，应为 %q", in, got, want)
		}
	}
}
