package hosts

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"os/user"
	"strings"
)

func systemPath() string { return "/etc/hosts" }

type systemElevated struct{}

// quote 给 shell 的参数加单引号。
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// writeScript 是以管理员身份执行的脚本。先复制到只有 root 能改的地方再核对，
// 核对之后内容就不会再变；原地写入，保留文件的所有者和权限。
func writeScript(path, src, sum, old string) string {
	p := quote(path)
	return `set -e
t=$(/usr/bin/mktemp /private/var/tmp/pocket-hosts.XXXXXX)
trap '/bin/rm -f "$t"' EXIT
/bin/cat ` + quote(src) + ` > "$t"
hash() { /usr/bin/shasum -a 256 "$1" | /usr/bin/cut -c1-64; }
[ "$(hash "$t")" = ` + sum + ` ] || exit 4
[ -e ` + p + ` ] || /usr/bin/touch ` + p + `
[ "$(hash ` + p + `)" = ` + old + ` ] || exit 3
/bin/cat "$t" > ` + p + `
/usr/bin/dscacheutil -flushcache || true
/usr/bin/killall -HUP mDNSResponder || true`
}

// asAdmin 让系统弹出授权框，再以管理员身份执行脚本。密码由系统处理，本应用看不到。
func asAdmin(script, prompt string) error {
	cmd := exec.Command("/usr/bin/osascript",
		"-e", "on run argv",
		"-e", "do shell script (item 1 of argv) with prompt (item 2 of argv) with administrator privileges",
		"-e", "end run", script, prompt)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	msg := strings.TrimSpace(stderr.String())
	switch {
	case err == nil:
		return nil
	case strings.Contains(msg, "(-128)"):
		return ErrCanceled
	case strings.HasSuffix(msg, "(3)"):
		return ErrChanged
	case msg != "":
		return errors.New("没有写成：" + msg)
	}
	return fmt.Errorf("没有写成：%w", err)
}

func (systemElevated) Write(path, src, sum, old string) error {
	return asAdmin(writeScript(path, src, sum, old), "Yojigen Pocket 要修改 hosts 文件。")
}

// grantScript 用访问控制列表给当前用户加上写这一个文件的权限，不改文件的所有者。
// 授权前先清除同款旧条目避免重复叠加，撤销时循环清干净避免单次 -a 残留。
func grantScript(path, name string, allow bool) string {
	rule := quote("user:" + name + " allow write,append")
	p := quote(path)
	if allow {
		return "while /bin/chmod -a " + rule + " " + p + " 2>/dev/null; do :; done\n/bin/chmod +a " + rule + " " + p
	}
	return "while /bin/chmod -a " + rule + " " + p + " 2>/dev/null; do :; done"
}

func (systemElevated) Grant(path string, allow bool) error {
	u, err := user.Current()
	if err != nil {
		return err
	}
	prompt := "Yojigen Pocket 要允许你的账号直接修改 hosts 文件。"
	if !allow {
		prompt = "Yojigen Pocket 要收回直接修改 hosts 文件的权限。"
	}
	return asAdmin(grantScript(path, u.Username, allow), prompt)
}

// flushDNS 清掉 DNS 缓存。mDNSResponder 自己会盯着 hosts 文件，这里只是让它更快生效。
func flushDNS() { _ = exec.Command("/usr/bin/dscacheutil", "-flushcache").Run() }

// Helper 只在 Windows 上用。
func Helper([]string) (int, bool) { return 0, false }
