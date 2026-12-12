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

func TestIsFilePath(t *testing.T) {
	for p, want := range map[string]bool{
		`C:\Program Files\JetBrains\bin\idea64.exe`:     true,
		`\\server\share\tool.exe`:                       true,
		`::{20D04FE0-3AEA-1069-A2D8-08002B30309D}`:      false,
		`Microsoft.WindowsCalculator_8wekyb3d8bbwe!App`: false,
		"": false,
	} {
		if got := isFilePath(p); got != want {
			t.Errorf("isFilePath(%q) = %v", p, got)
		}
	}
}

// AppFiles 和 RevealInFolder 要有真实的开始菜单和资源管理器，这里只确认列得出来、路径都像文件。
func TestAppFilesListsPrograms(t *testing.T) {
	files, err := AppFiles()
	if err != nil {
		t.Skip(err)
	}
	for id, f := range files {
		if f.Program != "" && !isFilePath(f.Program) || f.Shortcut != "" && !isFilePath(f.Shortcut) {
			t.Errorf("%s：%+v", id, f)
		}
	}
}
