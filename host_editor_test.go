package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestEditorCommand(t *testing.T) {
	if got := splitCommandLine(`"C:\Program Files\Sublime Text\subl.exe"  -n	-w`); !slices.Equal(got, []string{`C:\Program Files\Sublime Text\subl.exe`, "-n", "-w"}) {
		t.Errorf("拆命令行：%q", got)
	}
	if name, _ := editorCommand("  ", "a.txt"); name != "" {
		t.Error("留空用系统默认")
	}
	name, args := editorCommand("code -n", "a.txt")
	if name != "code" || !slices.Equal(args, []string{"-n", "a.txt"}) {
		t.Errorf("命令加参数：%s %q", name, args)
	}
	// 位置里带空格，不加引号也行：整个是一个存在的程序。
	dir := filepath.Join(t.TempDir(), "My Editor")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "edit.exe")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if name, args := editorCommand(exe, "a.txt"); name != exe || !slices.Equal(args, []string{"a.txt"}) {
		t.Errorf("带空格的位置：%s %q", name, args)
	}
	if runtime.GOOS == "darwin" {
		app := filepath.Join(dir, "Visual Studio Code.app")
		if err := os.MkdirAll(app, 0o755); err != nil {
			t.Fatal(err)
		}
		if name, args := editorCommand(app, "a.txt"); name != "open" || !slices.Equal(args, []string{"-a", app, "a.txt"}) {
			t.Errorf(".app 用 open -a：%s %q", name, args)
		}
		if name, args := editorCommand(`"`+app+`" -n`, "a.txt"); name != "open" || !slices.Equal(args, []string{"-a", app, "a.txt", "--args", "-n"}) {
			t.Errorf(".app 加参数：%s %q", name, args)
		}
	}
}
