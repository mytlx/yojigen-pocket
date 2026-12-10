package hosts

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"testing"
)

// 提权执行的脚本，在自己的临时文件上以普通身份跑一遍：内容、核对、退出码都要对。
func TestWriteScript(t *testing.T) {
	dir := t.TempDir()
	path, src := filepath.Join(dir, "ho'sts"), filepath.Join(dir, "a b.tmp")
	_ = os.WriteFile(path, []byte("old\n"), 0o640)
	_ = os.WriteFile(src, []byte("new\n"), 0o600)
	run := func(sumNew, sumOld string) int {
		err := exec.Command("/bin/sh", "-c", writeScript(path, src, sumNew, sumOld)).Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		return 0
	}
	read := func() string { b, _ := os.ReadFile(path); return string(b) }
	if code := run(sum([]byte("other")), sum([]byte("old\n"))); code != 4 || read() != "old\n" {
		t.Errorf("要写的内容被换过：%d %q", code, read())
	}
	if code := run(sum([]byte("new\n")), sum([]byte("other"))); code != 3 || read() != "old\n" {
		t.Errorf("hosts 被别的程序改过：%d %q", code, read())
	}
	if code := run(sum([]byte("new\n")), sum([]byte("old\n"))); code != 0 || read() != "new\n" {
		t.Errorf("写入：%d %q", code, read())
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Errorf("权限不能变：%v", info.Mode())
	}
}

// 加上和收回写权限的命令是成对的：只读的文件加上之后能写，收回之后不能。
func TestGrantScript(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	m := &Manager{Path: filepath.Join(t.TempDir(), "hosts")}
	_ = os.WriteFile(m.Path, []byte("x"), 0o444)
	for _, allow := range []bool{true, false} {
		if out, err := exec.Command("/bin/sh", "-c", grantScript(m.Path, u.Username, allow)).CombinedOutput(); err != nil {
			t.Fatalf("%v：%s", err, out)
		}
		if m.writable() != allow {
			t.Errorf("allow=%v 时 writable=%v", allow, m.writable())
		}
	}
}
