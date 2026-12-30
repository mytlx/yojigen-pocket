package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseConfigKeepsDefaults(t *testing.T) {
	c, err := ParseConfig([]byte(`{"hotkey":"Ctrl+Space","modules":{"files":{"enabled":false}},"appearance":{"width":99999}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Hotkey != "Ctrl+Space" {
		t.Errorf("hotkey = %q", c.Hotkey)
	}
	if c.Appearance.Width != 1200 {
		t.Errorf("越界的宽度应被拉回：%d", c.Appearance.Width)
	}
	if c.Appearance.Rows != 8 {
		t.Errorf("缺失字段应保持默认：%d", c.Appearance.Rows)
	}
	f := c.Modules["files"]
	if f.Enabled || f.Prefix != "f" {
		t.Errorf("模块内缺失的字段应保持默认：%+v", f)
	}
	if !c.Modules["apps"].Enabled {
		t.Errorf("未提到的模块应保持默认")
	}
}

func TestBadConfigKeepsLastValid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	s := NewConfigStore(p)
	if err := s.Update(func(c *Config) { c.Hotkey = "Ctrl+Space" }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{\n  \"hotkey\": \n}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !s.Reload() {
		t.Fatal("内容变化应返回 true")
	}
	if s.Get().Hotkey != "Ctrl+Space" {
		t.Errorf("写错时应保留上一份有效配置，得到 %q", s.Get().Hotkey)
	}
	if s.LoadError() == "" {
		t.Errorf("应记录错误")
	}
	if err := os.WriteFile(p, []byte(`{"hotkey":"F1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s.Reload()
	if s.Get().Hotkey != "F1" || s.LoadError() != "" {
		t.Errorf("修好后应恢复：%q %q", s.Get().Hotkey, s.LoadError())
	}
}

func TestUsageBoostAndDecay(t *testing.T) {
	u := NewUsage(filepath.Join(t.TempDir(), "usage.json"))
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	u.now = func() time.Time { return now }
	for range 5 {
		u.Record("chr", Entry{ID: "a", Title: "Chrome"})
	}
	u.Record("c", Entry{ID: "b", Title: "Code"})

	if u.Boost("c", "a", 14) <= u.Boost("c", "b", 14) {
		t.Errorf("选过更多次的应加分更多")
	}
	if u.Boost("zzz", "a", 14) >= u.Boost("chr", "a", 14) {
		t.Errorf("命中前缀应比未命中加分更多")
	}
	fresh := u.Boost("c", "a", 14)
	now = now.AddDate(0, 0, 14)
	if got := u.Boost("c", "a", 14); got > fresh*0.51 || got < fresh*0.49 {
		t.Errorf("过一个半衰期应减半：%.3f → %.3f", fresh, got)
	}
	if top := u.Top(1, 14); len(top) != 1 || top[0].ID != "a" {
		t.Errorf("Top = %+v", top)
	}
}

func TestUsagePersists(t *testing.T) {
	p := filepath.Join(t.TempDir(), "usage.json")
	u := NewUsage(p)
	u.Record("x", Entry{ID: "a", Title: "A"})
	u.TogglePin(Entry{ID: "b", Title: "B"})
	if err := u.Flush(); err != nil {
		t.Fatal(err)
	}
	v := NewUsage(p)
	if !v.IsPinned("b") || len(v.Top(5, 14)) != 1 {
		t.Errorf("重新加载后数据丢失")
	}
	if v.TogglePin(Entry{ID: "b"}) || v.IsPinned("b") {
		t.Errorf("再次切换应取消置顶")
	}
}

func TestHotkeyInputNormalization(t *testing.T) {
	c, err := ParseConfig([]byte(`{"hotkeyInput":{"features:translate":"clipboard","features:json":"both","features:md":"none","features:hash":"selection","features:bad":"invalid"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.HotkeyInput) != 3 {
		t.Fatalf("HotkeyInput len = %d, got %+v", len(c.HotkeyInput), c.HotkeyInput)
	}
	if c.HotkeyInput["features:translate"] != "clipboard" || c.HotkeyInput["features:json"] != "both" || c.HotkeyInput["features:md"] != "none" {
		t.Errorf("保留的有效值不正确：%+v", c.HotkeyInput)
	}
	if _, ok := c.HotkeyInput["features:hash"]; ok {
		t.Errorf("默认值 selection 应被规范化移除")
	}
	if _, ok := c.HotkeyInput["features:bad"]; ok {
		t.Errorf("非法值应被规范化移除")
	}
}

// 老板键只留一份：以前在道具库里另外绑过的，没设老板键时转过来，两个不一样时留给用户选。
func TestOldBossKey(t *testing.T) {
	for _, c := range []struct{ boss, old, wantBoss, wantOld string }{
		{"", "Alt+Q", "Alt+Q", ""},
		{"Alt+Shift+M", "alt+shift+m", "Alt+Shift+M", ""},
		{"Alt+Shift+M", "Alt+Q", "Alt+Shift+M", "Alt+Q"},
		{"Alt+Shift+M", "", "Alt+Shift+M", ""},
	} {
		cfg := DefaultConfig()
		cfg.Reader.BossKey = c.boss
		cfg.Hotkeys = map[string]string{BossCommand: c.old}
		cfg.Normalize()
		if cfg.Reader.BossKey != c.wantBoss || cfg.Hotkeys[BossCommand] != c.wantOld {
			t.Errorf("老板键 %q、另外绑的 %q：得到 %q、%q", c.boss, c.old, cfg.Reader.BossKey, cfg.Hotkeys[BossCommand])
		}
		if got := cfg.HotkeyOf(BossCommand); got != c.wantBoss {
			t.Errorf("HotkeyOf 应该是老板键，得到 %q", got)
		}
	}
	// 用户清掉的老板键不会自己回来。
	cfg := DefaultConfig()
	cfg.Reader.BossKey = ""
	if cfg.Normalize(); cfg.Reader.BossKey != "" {
		t.Errorf("清掉的老板键又回来了：%q", cfg.Reader.BossKey)
	}
}

func TestUsageReorderPins(t *testing.T) {
	p := filepath.Join(t.TempDir(), "usage.json")
	u := NewUsage(p)
	for _, id := range []string{"a", "b", "c", "d"} {
		u.TogglePin(Entry{ID: id})
	}
	ids := func(u *Usage) string {
		var out []string
		for _, e := range u.Pins() {
			out = append(out, e.ID)
		}
		return strings.Join(out, ",")
	}
	u.ReorderPins([]string{"c", "a", "b", "d"})
	if got := ids(u); got != "c,a,b,d" {
		t.Errorf("整体重排：%s", got)
	}
	// b 停用了，首页上看不到：只排看得到的三项，b 留在原来的位置。
	u.ReorderPins([]string{"d", "c", "a"})
	if got := ids(u); got != "d,c,b,a" {
		t.Errorf("看不到的留在原处：%s", got)
	}
	u.ReorderPins([]string{"x", "a", "a"})
	u.ReorderPins(nil)
	if got := ids(u); got != "d,c,b,a" {
		t.Errorf("不认识的 ID 和只有一项时不动：%s", got)
	}
	if err := u.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := ids(NewUsage(p)); got != "d,c,b,a" {
		t.Errorf("重启后保留顺序：%s", got)
	}
}

func TestWebEntriesSurviveReload(t *testing.T) {
	c := DefaultConfig()
	find := func(c *Config, key string) *WebEntry {
		for i := range c.Web {
			if c.Web[i].Key == key {
				return &c.Web[i]
			}
		}
		return nil
	}
	if find(c, "g") == nil || find(c, "so") == nil || !slices.Contains(c.Disabled, "web:entry:so") || slices.Contains(c.Disabled, "web:entry:g") {
		t.Fatalf("新装时：搜索引擎打开，其余默认停用：%v", c.Disabled)
	}
	// 关掉百度的「列在最后」、删掉必应、改关键词：存盘再读回来要原样。
	find(c, "bd").Fallback = false
	find(c, "g").Keys = []string{"google", "谷歌"}
	c.Web = slices.DeleteFunc(c.Web, func(e WebEntry) bool { return e.Key == "bing" })
	raw, _ := json.Marshal(c)
	d, err := ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if find(d, "bd") == nil || find(d, "bd").Fallback {
		t.Errorf("关掉的不能又打开：%+v", find(d, "bd"))
	}
	if find(d, "bing") != nil {
		t.Error("删掉的不能再冒出来")
	}
	if got := find(d, "g").Keywords(); !slices.Equal(got, []string{"g", "google", "谷歌"}) {
		t.Errorf("多个关键词：%v", got)
	}
}

func TestWebPresetsForOldConfig(t *testing.T) {
	// 早先的配置：没有 webPresets，删过知乎，自己加过一个占了 so 的。
	old := `{"web":[{"key":"g","title":"Google","url":"https://www.google.com/search?q={q}","fallback":true},
		{"key":"so","title":"搜狗","url":"https://www.sogou.com/web?query={q}"}],"disabled":["apps:x"]}`
	c, err := ParseConfig([]byte(old))
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, e := range c.Web {
		keys = append(keys, e.Key)
	}
	if slices.Contains(keys, "zh") || slices.Contains(keys, "bd") {
		t.Errorf("第一版自带的，删过的不补：%v", keys)
	}
	if !slices.Contains(keys, "npm") || !slices.Contains(keys, "ddg") || c.WebPresets != webPresetVersion {
		t.Errorf("新加的要补上：%v", keys)
	}
	if n := len(slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return k != "so" })); n != 1 || c.Web[1].Title != "搜狗" {
		t.Errorf("关键词被自己用了的不补：%v", keys)
	}
	if !slices.Equal(c.Web[0].Keywords(), []string{"g", "google"}) {
		t.Errorf("原样的自带条目补上别名：%v", c.Web[0].Keywords())
	}
	if !slices.Contains(c.Disabled, "apps:x") || !slices.Contains(c.Disabled, "web:entry:npm") || slices.Contains(c.Disabled, "web:entry:ddg") {
		t.Errorf("补上的网站默认停用，搜索引擎打开，原来停用的还在：%v", c.Disabled)
	}
	// 补过一次以后，删掉 npm 也不会再补回来。
	c.Web = slices.DeleteFunc(c.Web, func(e WebEntry) bool { return e.Key == "npm" })
	raw, _ := json.Marshal(c)
	d, _ := ParseConfig(raw)
	for _, e := range d.Web {
		if e.Key == "npm" {
			t.Error("删掉的 npm 又回来了")
		}
	}
}

func TestBlockAppsNormalize(t *testing.T) {
	c, err := ParseConfig([]byte(`{"blockApps":[" Steam ","steam","","game.exe"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.BlockApps) != 0 {
		t.Errorf("旧 blockApps 应迁移后清空：%q", c.BlockApps)
	}
	want := []AppBlockRule{{App: "Steam", Mode: "all"}, {App: "game.exe", Mode: "all"}}
	if len(c.BlockRules) != len(want) || c.BlockRules[0].App != want[0].App || c.BlockRules[0].Mode != "all" || c.BlockRules[1].App != want[1].App || c.BlockRules[1].Mode != "all" {
		t.Errorf("去掉空白和重复（不分大小写）并迁移到 BlockRules：%+v", c.BlockRules)
	}
}

func TestPinConfig(t *testing.T) {
	// 旧配置里没有 pin：全用默认值
	c, err := ParseConfig([]byte(`{"hotkey":"Alt+Space"}`))
	if err != nil {
		t.Fatal(err)
	}
	if p := c.Pin; p.Hotkey != "Ctrl+Win+T" || !p.Border || !p.Rounded || !p.Sound || p.Thickness != DefaultPinThickness || p.Opacity != 100 || p.Color != "" || p.Exclude == nil {
		t.Errorf("默认的置顶设置不对：%+v", p)
	}
	// 只写了一部分：其余保持默认；写坏的值拉回范围
	c, err = ParseConfig([]byte(`{"pin":{"hotkey":"","sound":false,"thickness":500,"opacity":3,"color":"#FF8800","exclude":[" game.exe ","GAME.EXE","",  "obs64.exe"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	p := c.Pin
	if p.Hotkey != "" || p.Sound || !p.Border || p.Thickness != 40 || p.Opacity != 10 || p.Color != "#ff8800" {
		t.Errorf("置顶设置没有按文件里的来或没有拉回范围：%+v", p)
	}
	if !slices.Equal(p.Exclude, []string{"game.exe", "obs64.exe"}) {
		t.Errorf("排除列表要去空白、去重：%q", p.Exclude)
	}
	c, _ = ParseConfig([]byte(`{"pin":{"color":"red","thickness":0}}`))
	if c.Pin.Color != "" || c.Pin.Thickness != DefaultPinThickness {
		t.Errorf("不是 #rrggbb 的颜色改回跟随系统，粗细 0 回到默认：%+v", c.Pin)
	}
}

func TestUpdateConfig(t *testing.T) {
	// 旧配置里没有 update：默认开启每天一次检查，稳定版通道
	c, err := ParseConfig([]byte(`{"hotkey":"Alt+Space"}`))
	if err != nil {
		t.Fatal(err)
	}
	if u := c.Update; !u.AutoCheck || u.IntervalHours != 24 || u.AutoDownload || u.Channel != "stable" {
		t.Errorf("默认更新配置不对：%+v", u)
	}

	// 显式关闭自动检查与设置测试通道应当保留；非法周期与通道应被规范化
	c, err = ParseConfig([]byte(`{"update":{"autoCheck":false,"intervalHours":72,"autoDownload":true,"channel":"beta"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if u := c.Update; u.AutoCheck || u.IntervalHours != 72 || !u.AutoDownload || u.Channel != "beta" {
		t.Errorf("更新配置解析失败：%+v", u)
	}

	c, err = ParseConfig([]byte(`{"update":{"intervalHours":99,"channel":"nightly"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if u := c.Update; !u.AutoCheck || u.IntervalHours != 24 || u.Channel != "stable" {
		t.Errorf("越界更新配置应回到默认：%+v", u)
	}
}

func TestKnowledgePrefixMigration(t *testing.T) {
	// 老配置：没有 knowledge，且 web 仍占着默认 "?" -> 自动释放给 knowledge
	oldCfg, err := ParseConfig([]byte(`{"modules":{"web":{"enabled":true,"global":true,"weight":0.5,"prefix":"?"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if oldCfg.Modules["web"].Prefix != "" {
		t.Errorf("老配置升级时 web 默认 '?' 应被清空，实际 %q", oldCfg.Modules["web"].Prefix)
	}
	if oldCfg.Modules["knowledge"].Prefix != "? ？" {
		t.Errorf("knowledge 默认前缀应为 '? ？'，实际 %q", oldCfg.Modules["knowledge"].Prefix)
	}

	// 新配置（已包含 knowledge）：即使用户手动把 web 改回 "?" 也不覆盖
	newCfg, err := ParseConfig([]byte(`{"modules":{"knowledge":{"enabled":true,"global":false,"weight":1,"prefix":"k"},"web":{"enabled":true,"global":true,"weight":0.5,"prefix":"?"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if newCfg.Modules["web"].Prefix != "?" {
		t.Errorf("包含 knowledge 的配置不应覆盖用户自定义的 web 前缀，实际 %q", newCfg.Modules["web"].Prefix)
	}

	// knowledge 仅支持前缀/入口触发，global 始终规范化为 false
	globalCfg, err := ParseConfig([]byte(`{"modules":{"knowledge":{"enabled":true,"global":true,"weight":1,"prefix":"?"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if globalCfg.Modules["knowledge"].Global {
		t.Errorf("knowledge.global 应规范化为 false")
	}
}

func TestClipboardMaskConfigDefaultsAndOverrides(t *testing.T) {
	// 旧配置没有 maskSensitive / maskRules 时默认开启并包含全部 6 类
	oldCfg, err := ParseConfig([]byte(`{"clipboard":{"maxItems":500,"maxDays":7}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !oldCfg.Clipboard.MaskSensitive || len(oldCfg.Clipboard.MaskRules) != len(DefaultMaskRules()) {
		t.Errorf("旧配置应默认开启敏感打码：%#v", oldCfg.Clipboard)
	}

	// 显式关闭或清空规则列表应保留
	offCfg, err := ParseConfig([]byte(`{"clipboard":{"paused":true,"maskSensitive":false,"maskRules":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !offCfg.Clipboard.Paused || offCfg.Clipboard.MaskSensitive || len(offCfg.Clipboard.MaskRules) != 0 {
		t.Errorf("显式设置应被保留：%#v", offCfg.Clipboard)
	}
}

// 使用记录（含固定到首页的项）损坏时留备份，读不出来时不覆盖。
func TestUsageBrokenFileKept(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "usage.json")
	original := `{"entries":{"a":`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	u := NewUsage(path)
	backups, _ := filepath.Glob(path + ".broken-*")
	if len(backups) != 1 {
		t.Fatalf("应留一份备份：%v", backups)
	}
	if data, _ := os.ReadFile(backups[0]); string(data) != original {
		t.Fatalf("备份内容变了：%q", data)
	}
	if err := u.Flush(); err != nil {
		t.Fatal(err)
	}

	bad := filepath.Join(dir, "unreadable.json")
	if err := os.MkdirAll(filepath.Join(bad, "keep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := NewUsage(bad).Flush(); err == nil {
		t.Fatal("读不出来的使用记录不该被写回")
	}
	if _, err := os.Stat(filepath.Join(bad, "keep")); err != nil {
		t.Fatalf("原来的东西被动了：%v", err)
	}
}

// 几处同时改配置的不同字段，每一处都要留下来。
func TestConfigConcurrentUpdatesKeepAll(t *testing.T) {
	s := NewConfigStore(filepath.Join(t.TempDir(), "config.json"))
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- s.Update(func(c *Config) {
			close(started)
			<-release // 停在中间：别的更新在这时保存
			c.MaxResults = 42
		})
	}()
	<-started
	second := make(chan error, 1)
	go func() { second <- s.Update(func(c *Config) { c.HotkeysOff = true }) }()
	// 给第二处一点时间：不排队的话它会在第一处中途保存完，随后被第一处改回去。
	secondDone := false
	select {
	case err := <-second:
		if err != nil {
			t.Fatal(err)
		}
		secondDone = true
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !secondDone {
		if err := <-second; err != nil {
			t.Fatal(err)
		}
	}
	reread := NewConfigStore(s.path).Get()
	if reread.MaxResults != 42 || !reread.HotkeysOff {
		t.Fatalf("两处修改都应保存下来：MaxResults=%d HotkeysOff=%v", reread.MaxResults, reread.HotkeysOff)
	}
}

func TestProxyAndBlockRulesNormalize(t *testing.T) {
	c := DefaultConfig()
	c.Proxy = ProxyConfig{Mode: "manual", Host: "socks5h://127.0.0.1:1080", Port: 0}
	c.BlockApps = []string{"GameA.exe", " gameb.exe "}
	c.BlockRules = []AppBlockRule{
		{App: "gamea.exe", Mode: "only", Hotkeys: []string{"features:translate", "features:translate", " "}},
		{App: "GameC.exe", Mode: "all", Hotkeys: []string{"main"}},
	}
	c.Normalize()

	if c.Proxy.Mode != "manual" || c.Proxy.Scheme != "socks5" || c.Proxy.Host != "127.0.0.1" || c.Proxy.Port != 1080 {
		t.Fatalf("unexpected normalized proxy: %+v", c.Proxy)
	}
	if len(c.BlockApps) != 0 {
		t.Fatalf("expected legacy BlockApps cleared after migration, got %v", c.BlockApps)
	}
	if len(c.BlockRules) != 3 {
		t.Fatalf("expected 3 rules, got %+v", c.BlockRules)
	}
	if c.BlockRules[0].Mode != "only" || len(c.BlockRules[0].Hotkeys) != 1 || c.BlockRules[0].Hotkeys[0] != "features:translate" {
		t.Fatalf("unexpected rule 0: %+v", c.BlockRules[0])
	}
	if c.BlockRules[1].Mode != "all" || len(c.BlockRules[1].Hotkeys) != 0 {
		t.Fatalf("unexpected rule 1: %+v", c.BlockRules[1])
	}
	if c.BlockRules[2].App != "gameb.exe" || c.BlockRules[2].Mode != "all" {
		t.Fatalf("unexpected migrated rule 2: %+v", c.BlockRules[2])
	}
}

func TestUsageTopFrecencySurfacesNewItems(t *testing.T) {
	u := NewUsage(filepath.Join(t.TempDir(), "usage.json"))
	base := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)

	// 14 天前用了 40 次的老工具
	u.now = func() time.Time { return base.AddDate(0, 0, -14) }
	for range 40 {
		u.Record("old", Entry{ID: "old", Title: "Old"})
	}
	// 今天刚用了 1 次的新功能
	u.now = func() time.Time { return base }
	u.Record("new", Entry{ID: "new", Title: "New"})
	// 今天也活跃的高频主力（30 次）
	for range 30 {
		u.Record("main", Entry{ID: "main", Title: "Main"})
	}

	top := u.Top(3, 14)
	if len(top) != 3 || top[0].ID != "main" || top[1].ID != "new" || top[2].ID != "old" {
		t.Fatalf("今天活跃主力应居第 1、新功能应越过 14 天未用的老工具，实际 %+v", top)
	}

	// 过 3 天后再看：只用 1 次的 new 短期加分大幅衰减，old 的对数频次底盘更高，回到 new 前面
	u.now = func() time.Time { return base.AddDate(0, 0, 3) }
	topLater := u.Top(3, 14)
	if topLater[0].ID != "main" || topLater[1].ID != "old" || topLater[2].ID != "new" {
		t.Fatalf("3 天后仅用 1 次的新功能应自然回落到老工具之后，实际 %+v", topLater)
	}
}

func TestUsageRecentOrder(t *testing.T) {
	u := NewUsage(filepath.Join(t.TempDir(), "usage.json"))
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

	u.now = func() time.Time { return base }
	for range 10 {
		u.Record("a", Entry{ID: "a", Title: "A"})
	}
	u.now = func() time.Time { return base.Add(time.Minute) }
	u.Record("b", Entry{ID: "b", Title: "B"})
	u.now = func() time.Time { return base.Add(2 * time.Minute) }
	u.Record("c", Entry{ID: "c", Title: "C"})

	recent := u.Recent(2)
	if len(recent) != 2 || recent[0].ID != "c" || recent[1].ID != "b" {
		t.Fatalf("Recent 应严格按最后使用时间倒序，实际 %+v", recent)
	}
}

func TestHomeSortConfigNormalization(t *testing.T) {
	c1, err := ParseConfig([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if c1.HomeSort != "frecency" {
		t.Fatalf("默认 homeSort 应为 frecency，实际 %q", c1.HomeSort)
	}

	c2, err := ParseConfig([]byte(`{"homeSort":"recent"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c2.HomeSort != "recent" {
		t.Fatalf("homeSort=recent 应保留，实际 %q", c2.HomeSort)
	}

	c3, err := ParseConfig([]byte(`{"homeSort":"unknown"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c3.HomeSort != "frecency" {
		t.Fatalf("非法 homeSort 应规范化为 frecency，实际 %q", c3.HomeSort)
	}
}

func TestClipboardOverlayConfigNormalize(t *testing.T) {
	c1, err := ParseConfig([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if c1.Clipboard.WindowMode != "panel" || c1.Clipboard.ClickAction != "double" || !c1.Clipboard.HideAfterPaste {
		t.Fatalf("剪贴板浮窗默认值不对：%+v", c1.Clipboard)
	}
	if c1.Clipboard.DrawerWidth != 360 || c1.Clipboard.CaretWidth != 360 || c1.Clipboard.CaretHeight != 460 {
		t.Fatalf("剪贴板浮窗默认尺寸不对：%+v", c1.Clipboard)
	}

	c2, err := ParseConfig([]byte(`{"clipboard":{"windowMode":"drawer-right","clickAction":"single","hideAfterPaste":false,"drawerWidth":420,"caretWidth":500,"caretHeight":600}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c2.Clipboard.WindowMode != "drawer-right" || c2.Clipboard.ClickAction != "single" || c2.Clipboard.HideAfterPaste {
		t.Fatalf("显式配置应保留：%+v", c2.Clipboard)
	}
	if c2.Clipboard.DrawerWidth != 420 || c2.Clipboard.CaretWidth != 500 || c2.Clipboard.CaretHeight != 600 {
		t.Fatalf("显式尺寸应保留：%+v", c2.Clipboard)
	}

	c3, err := ParseConfig([]byte(`{"clipboard":{"windowMode":"bad","clickAction":"bad","drawerWidth":100,"caretWidth":9999,"caretHeight":50}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c3.Clipboard.WindowMode != "panel" || c3.Clipboard.ClickAction != "double" || !c3.Clipboard.HideAfterPaste {
		t.Fatalf("非法枚举应回退默认且缺失 hideAfterPaste 应为 true：%+v", c3.Clipboard)
	}
	if c3.Clipboard.DrawerWidth != 280 || c3.Clipboard.CaretWidth != 720 || c3.Clipboard.CaretHeight != 300 {
		t.Fatalf("越界尺寸应被夹紧：%+v", c3.Clipboard)
	}

	c4, err := ParseConfig([]byte(`{"clipboard":{"drawerWidth":999,"caretWidth":100,"caretHeight":2000}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c4.Clipboard.DrawerWidth != 640 || c4.Clipboard.CaretWidth != 280 || c4.Clipboard.CaretHeight != 900 {
		t.Fatalf("另一端越界尺寸应被夹紧：%+v", c4.Clipboard)
	}
}

func TestAIConfigNormalizeAndOrders(t *testing.T) {
	c, err := ParseConfig([]byte(`{
		"ai": {
			"migrated": true,
			"providers": [
				{"id": "ollama", "name": "", "kind": "openai", "baseUrl": " http://localhost:11434/v1 ", "model": " qwen3:1.7b ", "noThink": true},
				{"id": "ollama", "name": "dup", "kind": "claude", "model": "x"},
				{"id": " ", "name": "empty"},
				{"id": "gem", "name": "Gemini", "kind": "gemini", "model": "gemini-2.5-flash", "vision": true},
				{"id": "bad", "kind": "unknown", "model": "m1"}
			]
		},
		"translate": {
			"services": [
				{"id": "ollama", "on": true},
				{"id": "deleted-ai", "on": true},
				{"id": "gem", "on": false},
				{"id": "ollama", "on": false}
			],
			"study": {"providers": ["gem", "missing", "ollama", "gem"]}
		},
		"ocr": {
			"engines": ["gem", "missing", "system", "gem"]
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.AI.Providers) != 3 {
		t.Fatalf("应去重并过滤空 ID，得到 %+v", c.AI.Providers)
	}
	if c.AI.Providers[0].Name != "qwen3:1.7b" || c.AI.Providers[0].BaseURL != "http://localhost:11434/v1" {
		t.Fatalf("ollama 规范化不对：%+v", c.AI.Providers[0])
	}
	if c.AI.Providers[2].Kind != "openai" || c.AI.Providers[2].Name != "m1" {
		t.Fatalf("非法 kind 应回退 openai：%+v", c.AI.Providers[2])
	}
	var svcIDs []string
	for _, s := range c.Translate.Services {
		svcIDs = append(svcIDs, s.ID)
	}
	if got := strings.Join(svcIDs, ","); got != "ollama,gem,youdao,baidu" {
		t.Fatalf("翻译服务顺序不对：%s", got)
	}
	if got := strings.Join(c.Translate.Study.Providers, ","); got != "gem,ollama" {
		t.Fatalf("精读顺序不对：%s", got)
	}
	if got := strings.Join(c.OCR.EffectiveEngines(c.AI), ","); got != "gem,system" {
		t.Fatalf("OCR 引擎顺序不对：%s", got)
	}
}
