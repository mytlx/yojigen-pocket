package providers

import (
	"testing"
)

func TestWinToolsFind(t *testing.T) {
	w := NewWinTools()
	first := func(q string) string {
		r := w.Find(q)
		if len(r) == 0 {
			return ""
		}
		return r[0].Name
	}
	for q, want := range map[string]string{
		"services":  "services.msc", // 原名
		"服务":        "services.msc", // 中文名
		"fw":        "services.msc", // 拼音首字母
		"sysdm":     "sysdm.cpl",
		"环境变量":      "环境变量",
		"compmgmt":  "compmgmt.msc",
		"main.cpl":  "main.cpl",
		"zhucebiao": "regedit", // 全拼
	} {
		if got := first(q); got != want {
			t.Errorf("搜 %q：第一个是 %q，应为 %q", q, got, want)
		}
	}
	// 说明里的词也搜得到，但排在名字命中的后面。
	if r := w.Find("分区"); len(r) == 0 || r[0].Name != "diskmgmt.msc" {
		t.Errorf("按说明搜“分区”应该找到磁盘管理：%v", r)
	}
	if n := len(w.Find("")); n < 60 {
		t.Errorf("不输入时应该列出全部，只有 %d 个", n)
	}
	names := map[string]bool{}
	for _, tool := range w.Find("") {
		if names[tool.Name] {
			t.Errorf("重复的名字：%s", tool.Name)
		}
		names[tool.Name] = true
	}
}

func TestWinToolsAdmin(t *testing.T) {
	w := NewWinTools()
	actions := func(name string) []string {
		it, ok := w.Resolve("wintools:" + name)
		if !ok {
			t.Fatalf("没有 %s", name)
		}
		var out []string
		for _, a := range it.Actions {
			out = append(out, a.Title)
		}
		return out
	}
	// 环境变量普通身份打开时系统变量是灰的，所以默认以管理员身份打开，另给一个只改用户变量的。
	if got := actions("环境变量"); len(got) != 3 || got[0] != "以管理员身份打开" || got[1] != "以普通身份打开（只改自己的用户变量）" {
		t.Errorf("环境变量的动作：%v", got)
	}
	if got := actions("hosts"); got[0] != "以管理员身份打开" || got[1] != "以普通身份打开" {
		t.Errorf("hosts 的动作：%v", got)
	}
	if got := actions("cmd"); got[0] != "打开" || got[1] != "以管理员身份打开" {
		t.Errorf("命令提示符的动作：%v", got)
	}
}

func TestExpandPercent(t *testing.T) {
	t.Setenv("POCKET_TEST_ROOT", `C:\Windows`)
	for in, want := range map[string]string{
		`notepad.exe %POCKET_TEST_ROOT%\System32\drivers\etc\hosts`: `notepad.exe C:\Windows\System32\drivers\etc\hosts`,
		`a %POCKET_NO_SUCH_VAR% b`:                                  `a %POCKET_NO_SUCH_VAR% b`,
		`100% done`:                                                 `100% done`,
		`%% x`:                                                      `%% x`,
		`rundll32.exe sysdm.cpl,EditEnvironmentVariables`: `rundll32.exe sysdm.cpl,EditEnvironmentVariables`,
	} {
		if got := expandPercent(in); got != want {
			t.Errorf("expandPercent(%q) = %q，应该是 %q", in, got, want)
		}
	}
}
