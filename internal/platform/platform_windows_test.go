//go:build windows

package platform

import "testing"

func TestFormatAltSpaceAccelerator(t *testing.T) {
	cases := []struct {
		win, ctrl, shift bool
		want             string
	}{
		{false, false, false, "Alt+Space"},
		{false, false, true, "Alt+Shift+Space"},
		{false, true, false, "Ctrl+Alt+Space"},
		{true, false, false, "Win+Alt+Space"},
		{true, true, true, "Win+Ctrl+Alt+Shift+Space"},
	}
	for _, tc := range cases {
		if got := formatAltSpaceAccelerator(tc.win, tc.ctrl, tc.shift); got != tc.want {
			t.Errorf("formatAltSpaceAccelerator(%v, %v, %v) = %q, want %q", tc.win, tc.ctrl, tc.shift, got, tc.want)
		}
	}
}

func TestSwallowKeyMenu(t *testing.T) {
	for _, c := range []struct {
		key             uintptr
		recording, want bool
	}{{0, false, true}, {'1', false, true}, {' ', false, false}, {' ', true, true}, {0, true, true}} {
		if got := swallowKeyMenu(c.key, c.recording); got != c.want {
			t.Errorf("key=%q recording=%v：%v", rune(c.key), c.recording, got)
		}
	}
}
