package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"yojigen-pocket/internal/providers"
	"yojigen-pocket/internal/store"
)

func TestResolveHotkeyInputModes(t *testing.T) {
	calledSelection := false
	calledClipboard := false
	reset := func() {
		calledSelection = false
		calledClipboard = false
	}
	sel := func(v string) func() string {
		return func() string {
			calledSelection = true
			return v
		}
	}
	clip := func(v string) func() string {
		return func() string {
			calledClipboard = true
			return v
		}
	}

	reset()
	if got := resolveHotkeyInput("", sel("abc"), clip("xyz")); got != "abc" || !calledSelection || calledClipboard {
		t.Errorf("default mode got=%q sel=%v clip=%v", got, calledSelection, calledClipboard)
	}

	reset()
	if got := resolveHotkeyInput("clipboard", sel("abc"), clip("xyz")); got != "xyz" || calledSelection || !calledClipboard {
		t.Errorf("clipboard mode got=%q sel=%v clip=%v", got, calledSelection, calledClipboard)
	}

	reset()
	if got := resolveHotkeyInput("clipboard", sel("abc"), clip("   \n  ")); got != "" {
		t.Errorf("whitespace clipboard should return empty, got %q", got)
	}

	reset()
	if got := resolveHotkeyInput("both", sel("abc"), clip("xyz")); got != "abc" || !calledSelection || calledClipboard {
		t.Errorf("both mode with selection should skip clipboard, got=%q sel=%v clip=%v", got, calledSelection, calledClipboard)
	}

	reset()
	if got := resolveHotkeyInput("both", sel(""), clip("xyz")); got != "xyz" || !calledSelection || !calledClipboard {
		t.Errorf("both mode without selection should fall back to clipboard, got=%q sel=%v clip=%v", got, calledSelection, calledClipboard)
	}

	reset()
	if got := resolveHotkeyInput("none", sel("abc"), clip("xyz")); got != "" || calledSelection || calledClipboard {
		t.Errorf("none mode should read neither, got=%q sel=%v clip=%v", got, calledSelection, calledClipboard)
	}
}

func TestAccelKeyCanonical(t *testing.T) {
	if accelKey("Alt + Ctrl + T") != accelKey("ctrl+alt+t") {
		t.Errorf("modifier order should normalize: %q vs %q", accelKey("Alt + Ctrl + T"), accelKey("ctrl+alt+t"))
	}
	if accelKey("Option + Shift + Return") != accelKey("Alt+Shift+Enter") {
		t.Errorf("aliases should normalize: %q vs %q", accelKey("Option + Shift + Return"), accelKey("Alt+Shift+Enter"))
	}
	wantMod := "Ctrl+Shift+K"
	if runtime.GOOS == "darwin" {
		wantMod = "Cmd+Shift+K"
	}
	if accelKey("CmdOrCtrl + Shift + k") != accelKey(wantMod) {
		t.Errorf("CmdOrCtrl should match platform modifier: %q vs %q", accelKey("CmdOrCtrl + Shift + k"), accelKey(wantMod))
	}
}

func TestFeatureSkipsDefaultSelection(t *testing.T) {
	for _, f := range []string{"clipboard", "snippets", "sticky", "reader", "hosts", "pin", "clicker", "macro", "inputtest", "ocr", "filetype", "random"} {
		if !featureSkipsDefaultSelection(f) {
			t.Errorf("%q 应默认跳过划词模拟复制", f)
		}
	}
	for _, f := range []string{"translate", "json", "text", "calc", "codec", "hash", "regex", "jwt", "color", "urlparse", "timestamp", "find"} {
		if featureSkipsDefaultSelection(f) {
			t.Errorf("%q 不应默认跳过划词读取", f)
		}
	}
}

func TestItemOffCascadesAndProtectsSelf(t *testing.T) {
	dir := t.TempDir()
	plugDir := filepath.Join(dir, "demo")
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugDir, "plugin.json"), []byte(`{"name":"示例","keywords":["demo","示例"],"main":"index.html"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	disabled := true
	p := &providers.Plugins{
		Dir:      dir,
		URL:      func(id, entry string) string { return "/" + id + "/" + entry },
		Disabled: func(id string) bool { return disabled && id == "demo" },
	}
	p.Reload()

	// 停用扩展后，ToolOf 返回 false（不启动悬浮窗），但默认关键词仍然可读可改。
	if _, ok := p.ToolOf("demo", ""); ok {
		t.Errorf("disabled plugin should not pass ToolOf")
	}
	if got := p.DefaultKeywordsOf("plugins:demo"); !slices.Equal(got, []string{"demo", "示例"}) {
		t.Errorf("disabled plugin should still expose default keywords, got %v", got)
	}

	a := &App{plugins: p}
	cfg := store.DefaultConfig()
	cfg.Disabled = []string{"self:settings", "features:reader", "features:clicker", "features:macro"}
	cfg.DisabledPlugins = []string{"demo"}

	if a.itemOff(cfg, "self:settings") {
		t.Errorf("self:* commands must never be treated as disabled")
	}
	for _, id := range []string{"reader-boss", "reader-prev", "reader-next", "auto:clicker", "macro:m1", "plugins:demo"} {
		if !a.itemOff(cfg, id) {
			t.Errorf("expected %s to be off when its owner feature/plugin is disabled", id)
		}
	}
}

// 功能停用了，它下面的命令和快捷键一起停；命令自己的开关状态不受影响。
func TestCommandsFollowTheirFeature(t *testing.T) {
	a := &App{plugins: &providers.Plugins{}}
	a.features = providers.NewFeatures(a.featureCommands(), nil)
	for _, c := range a.features.AllCommands() {
		d := a.features.Def(c.Feature)
		if d == nil {
			t.Errorf("命令 %s 没有归到功能页下", c.ID)
		} else if d.Category != c.Category {
			t.Errorf("命令 %s 和它的功能不在同一类：%s、%s", c.ID, c.Category, d.Category)
		}
	}

	cfg := store.DefaultConfig()
	commands := []string{"features:reader-stealth", "features:reader-boss", "features:reader-autopage"}
	keys := []string{"reader-boss", "reader-prev", "reader-next"}
	check := func(want bool, ids ...string) {
		t.Helper()
		for _, id := range ids {
			if got := a.itemOff(cfg, id); got != want {
				t.Errorf("停用 %v 时 itemOff(%s) = %v", cfg.Disabled, id, got)
			}
		}
	}
	check(false, append(commands, keys...)...)
	cfg.Disabled = []string{"features:reader"}
	check(true, append(commands, keys...)...)
	check(false, "features:ocr", "features:ocr-capture")
	cfg.Disabled = []string{store.BossCommand}
	check(true, store.BossCommand, "reader-boss")
	check(false, "features:reader", "features:reader-stealth", "reader-prev", "reader-next")
	cfg.Disabled = []string{"features:ocr"}
	check(true, "features:ocr-capture", "features:ocr-copy", "features:ocr-translate")
}
