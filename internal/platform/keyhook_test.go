package platform

import (
	"runtime"
	"testing"
)

func TestParseWinAccelAndCanHook(t *testing.T) {
	cases := []struct {
		in   string
		mods uint8
		vk   uint16
		ok   bool
	}{
		{"Win+V", hookModWin, 'V', true},
		{"win + shift + s", hookModWin | hookModShift, 'S', true},
		{"Ctrl+Shift+Space", hookModCtrl | hookModShift, 0x20, true},
		{"CmdOrCtrl+Alt+K", hookModCtrl | hookModAlt, 'K', true},
		{"PrintScreen", 0, 0x2C, true},
		{"PrtSc", 0, 0x2C, true},
		{"F12", 0, 0x7B, true},
		{"A", 0, 0, false},
		{"Win+Ctrl", 0, 0, false},
		{"", 0, 0, false},
	}
	for _, tc := range cases {
		mods, vk, ok := ParseWinAccel(tc.in)
		if ok != tc.ok || mods != tc.mods || vk != tc.vk {
			t.Errorf("ParseWinAccel(%q) = (%d, 0x%X, %v), want (%d, 0x%X, %v)", tc.in, mods, vk, ok, tc.mods, tc.vk, tc.ok)
		}
	}

	for _, allowed := range []string{"Win+V", "Ctrl+Shift+Space", "PrintScreen", "F12"} {
		if err := CanHookAccel(allowed); err != nil {
			t.Errorf("CanHookAccel(%q) unexpected error: %v", allowed, err)
		}
	}
	for _, rejected := range []string{"Win+L", "Ctrl+Alt+Delete", "Ctrl+Alt+Del", "A"} {
		if err := CanHookAccel(rejected); err == nil {
			t.Errorf("CanHookAccel(%q) expected error, got nil", rejected)
		}
	}
}

func TestVKToDOMAndFormatCapturedAccel(t *testing.T) {
	cases := []struct {
		vk       uint16
		scan     uint32
		extended bool
		code     string
		key      string
		accel    string
	}{
		{0x5B, 0, true, "MetaLeft", "Meta", ""},
		{0x5C, 0, true, "MetaRight", "Meta", ""},
		{0x2C, 0, true, "PrintScreen", "PrintScreen", "PrintScreen"},
		{0x0D, 0, false, "Enter", "Enter", "Enter"},
		{0x0D, 0, true, "NumpadEnter", "Enter", "Enter"},
		{0x26, 0, true, "ArrowUp", "ArrowUp", "Up"},
		{0x26, 0, false, "Numpad8", "ArrowUp", ""},
		{0xA0, 0, false, "ShiftLeft", "Shift", ""},
		{0x10, 0x36, false, "ShiftRight", "Shift", ""},
		{'V', 0, false, "KeyV", "v", "V"},
	}
	for _, tc := range cases {
		code, key, accel := vkToDOM(tc.vk, tc.scan, tc.extended)
		if code != tc.code || key != tc.key || accel != tc.accel {
			t.Errorf("vkToDOM(0x%X, 0x%X, %v) = (%q, %q, %q), want (%q, %q, %q)",
				tc.vk, tc.scan, tc.extended, code, key, accel, tc.code, tc.key, tc.accel)
		}
	}

	if got := formatCapturedAccel(hookModWin, "V"); got != "Win+V" {
		t.Errorf("formatCapturedAccel(Win, V) = %q", got)
	}
	if got := formatCapturedAccel(0, "PrintScreen"); got != "PrintScreen" {
		t.Errorf("formatCapturedAccel(0, PrintScreen) = %q", got)
	}
	if got := formatCapturedAccel(0, "F10"); got != "F10" {
		t.Errorf("formatCapturedAccel(0, F10) = %q", got)
	}
	if got := formatCapturedAccel(0, "A"); got != "" {
		t.Errorf("formatCapturedAccel(0, A) = %q, want empty", got)
	}
}

func TestKeyHookLifecycle(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	t.Cleanup(StopKeyHook)

	if err := ConfigureKeyHook(true, []HookBinding{{ID: "test", Accel: "Win+V", Fn: func() {}}}); err != nil {
		t.Fatalf("ConfigureKeyHook(true) failed: %v", err)
	}
	if !KeyHookRunning() {
		t.Fatal("expected key hook to be running after enabling with binding")
	}

	if err := ConfigureKeyHook(false, nil); err != nil {
		t.Fatalf("ConfigureKeyHook(false) failed: %v", err)
	}
	if KeyHookRunning() {
		t.Fatal("expected key hook to stop immediately when disabled")
	}

	if err := SetKeyHookRecording(true); err != nil {
		t.Fatalf("SetKeyHookRecording(true) failed: %v", err)
	}
	if KeyHookRunning() {
		t.Fatal("expected key hook to remain stopped while master switch is off")
	}

	if err := ConfigureKeyHook(true, nil); err != nil {
		t.Fatalf("ConfigureKeyHook(true, nil) with recording active failed: %v", err)
	}
	if !KeyHookRunning() {
		t.Fatal("expected key hook to start when master switch is on and recording is active")
	}

	StopKeyHook()
	if KeyHookRunning() {
		t.Fatal("expected key hook to stop after StopKeyHook")
	}
}
