package seed

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yojigen-pocket/internal/scripts"
)

func TestInstall(t *testing.T) {
	home := t.TempDir()
	if err := Install(home); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"README.md", "ui/theme.css", "ui/user.css", "ui/user.js"} {
		if _, err := os.Stat(filepath.Join(home, p)); err != nil {
			t.Errorf("缺少 %s", p)
		}
	}
	// 用户改过的文件不能被覆盖。
	theme := filepath.Join(home, "ui/theme.css")
	if err := os.WriteFile(theme, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Install(home); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(theme); string(raw) != "mine" {
		t.Errorf("不应覆盖已有文件")
	}
}

// 随程序附带的示例脚本，元数据不能写错。
func TestSeedScriptsParse(t *testing.T) {
	for _, dir := range []string{"files/darwin/commands/示例", "files/windows/commands/示例"} {
		entries, err := files.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 4 {
			t.Errorf("%s 应有 4 个示例，实际 %d", dir, len(entries))
		}
		for _, e := range entries {
			raw, err := files.ReadFile(dir + "/" + e.Name())
			if err != nil {
				t.Fatal(err)
			}
			c := scripts.Parse(e.Name(), raw)
			if len(c.Problems) > 0 {
				t.Errorf("%s: %v", e.Name(), c.Problems)
			}
			if c.Desc == "" || c.Icon == "" || c.Mode == scripts.ModeSilent {
				t.Errorf("%s 作为示例应写明说明、图标和输出模式：%+v", e.Name(), c)
			}
		}
	}
}

// 早期版本附带的 color-tool 和内置的「颜色转换」重复，不再预装。
func TestInstallNoSamplePlugin(t *testing.T) {
	home := t.TempDir()
	if err := Install(home); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "plugins", "color-tool")); err == nil {
		t.Errorf("不应再预装 color-tool")
	}
}

func TestScaffoldExtension(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugins", "my-tool")
	if err := ScaffoldExtension(dir, "my-tool", `我的 "工具"`); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		ID       string   `json:"id"`
		Name     string   `json:"name"`
		Keywords []string `json:"keywords"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("生成的 plugin.json 不是合法的 JSON：%v", err)
	}
	if m.ID != "my-tool" || m.Name != `我的 "工具"` || len(m.Keywords) != 1 || m.Keywords[0] != "my-tool" {
		t.Errorf("清单内容不对：%+v", m)
	}
	page, _ := os.ReadFile(filepath.Join(dir, "index.html"))
	if !strings.Contains(string(page), "plugins/my-tool") || strings.Contains(string(page), "{{") {
		t.Errorf("网页里的占位符没有换掉")
	}
	if err := ScaffoldExtension(dir, "my-tool", "x"); err == nil {
		t.Errorf("目录已经存在时应该报错")
	}
}
