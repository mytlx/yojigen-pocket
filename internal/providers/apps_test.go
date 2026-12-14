package providers

import (
	"slices"
	"testing"

	"yojigen-pocket/internal/core"
)

func TestAppFileActions(t *testing.T) {
	titles := func(it core.Item) []string {
		var out []string
		for _, a := range it.Actions {
			out = append(out, a.Title)
		}
		return out
	}
	a := &Apps{}

	// Windows 的开始菜单应用：Path 不是文件，文件相关的动作用实际运行的程序。
	win := AppEntry{ID: "idea", Name: "IntelliJ IDEA", Path: `shell:AppsFolder\idea`,
		Program: `C:\JetBrains\bin\idea64.exe`, Shortcut: `C:\Start Menu\IntelliJ IDEA.lnk`}
	it := a.item(win)
	if it.Subtitle != win.Program {
		t.Errorf("副标题应是程序的位置：%q", it.Subtitle)
	}
	for _, act := range it.Actions {
		if act.Type == core.ActionReveal && act.Target != win.Program || act.Type == core.ActionCopy && act.Text != win.Program {
			t.Errorf("%s 应该用程序的位置：%+v", act.Title, act)
		}
	}
	want := []string{"打开", "在文件夹中显示", "复制路径"}
	if onWindows {
		want = []string{"打开", "以管理员身份运行", "在文件夹中显示", "复制路径", "属性"}
	}
	if got := titles(it); !slices.Equal(got, want) {
		t.Errorf("动作：%q，应为 %q", got, want)
	}

	// 只有快捷方式时，文件相关的动作用快捷方式。
	if f := (AppEntry{Path: `shell:AppsFolder\x`, Shortcut: `C:\x.lnk`}).File(); f != `C:\x.lnk` {
		t.Errorf("只有快捷方式：%q", f)
	}
	// macOS：Path 就是 .app。
	if f := (AppEntry{Path: "/Applications/Safari.app"}).File(); f != "/Applications/Safari.app" {
		t.Errorf("macOS 应用：%q", f)
	}
	// 商店应用没有文件，只能打开。
	store := a.item(AppEntry{ID: "calc", Name: "计算器", Path: `shell:AppsFolder\Microsoft.WindowsCalculator_8wekyb3d8bbwe!App`})
	if got := titles(store); !slices.Equal(got, []string{"打开"}) || store.Subtitle != "应用" {
		t.Errorf("商店应用：%q %q", got, store.Subtitle)
	}
}

func TestFileActionsAdminAndProperties(t *testing.T) {
	has := func(actions []core.Action, title string) bool {
		return slices.ContainsFunc(actions, func(a core.Action) bool { return a.Title == title })
	}
	exe := fileActions(`C:\tools\x.exe`, false)
	txt := fileActions(`C:\tools\x.txt`, false)
	dir := fileActions(`C:\tools`, true)
	if has(exe, "以管理员身份运行") != onWindows || has(txt, "以管理员身份运行") || has(dir, "以管理员身份运行") {
		t.Error("只有 Windows 上的程序能以管理员身份运行")
	}
	if has(exe, "属性") != onWindows || has(dir, "属性") != onWindows {
		t.Error("Windows 上文件和文件夹都有“属性”")
	}
	if exe[0].Title != "打开" {
		t.Errorf("回车还是打开：%q", exe[0].Title)
	}
}
