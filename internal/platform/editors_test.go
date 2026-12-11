package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindPrograms(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	touch := func(p string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	touch(filepath.Join(a, "Zed", "zed.exe"))
	touch(filepath.Join(b, "Zed", "zed.exe"))
	touch(filepath.Join(b, "JetBrains", "GoLand 2025.1", "bin", "goland64.exe"))
	got := findPrograms([]string{a, "", b}, []programSpec{
		{"Zed", []string{filepath.Join("Zed", "zed.exe")}},
		{"", []string{filepath.Join("JetBrains", "*", "bin", "goland64.exe")}},
		{"Missing", []string{"nope.exe"}},
	})
	if len(got) != 3 || got[0].Path != filepath.Join(a, "Zed", "zed.exe") || got[2].Name != "GoLand 2025.1" {
		t.Errorf("找到的程序：%+v", got)
	}
}
