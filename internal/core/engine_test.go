package core

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"yojigen-pocket/internal/match"
	"yojigen-pocket/internal/store"
)

type fakeHost struct {
	copied string
	opened []string
	hidden int
	cfg    *store.ConfigStore
}

func (h *fakeHost) OpenTarget(t string) error   { h.opened = append(h.opened, t); return nil }
func (h *fakeHost) Reveal(string)               {}
func (h *fakeHost) CopyText(t string)           { h.copied = t }
func (h *fakeHost) CopyImageFile(string) error  { return nil }
func (h *fakeHost) CopyFiles([]string) error    { return nil }
func (h *fakeHost) ReadClipboardText() string   { return "" }
func (h *fakeHost) PasteToFront() error         { return nil }
func (h *fakeHost) TypeToFront(string) error    { return nil }
func (h *fakeHost) Notify(string, string)       {}
func (h *fakeHost) HidePanel()                  { h.hidden++ }
func (h *fakeHost) EditFile(string) error       { return nil }
func (h *fakeHost) OpenSettings(string, string) {}
func (h *fakeHost) SetItemEnabled(id string, enabled bool) error {
	if h.cfg == nil {
		return nil
	}
	return h.cfg.Update(func(c *store.Config) {
		c.Disabled = slices.DeleteFunc(c.Disabled, func(x string) bool { return x == id })
		if !enabled {
			c.Disabled = append(c.Disabled, id)
		}
	})
}

type fakeProvider struct {
	id    string
	async bool
	items []string
	ep    string
}

func (p *fakeProvider) Info() Info { return Info{ID: p.id, Title: p.id, Async: p.async} }
func (p *fakeProvider) Search(_ context.Context, req *Request) []Item {
	var out []Item
	for _, t := range p.items {
		r := match.Prepare(t).Match(req.Query)
		if r.OK && r.Score > 0 {
			out = append(out, Item{ID: p.id + ":" + t, Title: t, Source: p.id, Score: r.Score, Highlights: r.Positions,
				Actions: []Action{{Type: ActionOpen, Target: t}}})
		}
	}
	return out
}

func newEngine(t *testing.T, ps ...Provider) (*Engine, *fakeHost, *store.ConfigStore) {
	t.Helper()
	dir := t.TempDir()
	cfg := store.NewConfigStore(filepath.Join(dir, "config.json"))
	if err := cfg.Update(func(c *store.Config) {
		c.Modules = map[string]store.Module{}
		for _, p := range ps {
			c.Modules[p.Info().ID] = store.Module{Enabled: true, Global: true, Weight: 1}
		}
		c.Modules["pfx"] = store.Module{Enabled: true, Weight: 1, Prefix: "f"}
		c.Modules["sym"] = store.Module{Enabled: true, Weight: 1, Prefix: "="}
	}); err != nil {
		t.Fatal(err)
	}
	h := &fakeHost{cfg: cfg}
	return NewEngine(h, cfg, store.NewUsage(filepath.Join(dir, "usage.json")), ps...), h, cfg
}

func titles(e *Engine, t *testing.T, q QueryRequest) []string {
	t.Helper()
	var last Batch
	if err := e.Query(context.Background(), q, func(b Batch) error { last = b; return nil }); err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, it := range last.Items {
		out = append(out, it.Title)
	}
	return out
}

// 黄金测试：输入 → 期望的前几名。
func TestRankingGolden(t *testing.T) {
	apps := &fakeProvider{id: "apps", items: []string{"Google Chrome", "Calculator", "Visual Studio Code", "微信", "网易云音乐", "系统设置", "Code Runner"}}
	e, _, _ := newEngine(t, apps)
	cases := []struct {
		q    string
		want []string
	}{
		{"wx", []string{"微信"}},
		{"weixin", []string{"微信"}},
		{"vsc", []string{"Visual Studio Code"}},
		{"chrome", []string{"Google Chrome"}},
		{"code", []string{"Code Runner", "Visual Studio Code"}},
		{"sz", []string{"系统设置"}},
		{"yyy", []string{"网易云音乐"}},
	}
	for _, c := range cases {
		got := titles(e, t, QueryRequest{Text: c.q})
		if len(got) < len(c.want) || !slices.Equal(got[:len(c.want)], c.want) {
			t.Errorf("%q: 得到 %v，期望开头是 %v", c.q, got, c.want)
		}
	}
}

// 按前缀记录：选过几次之后，同样的输入应该把它排到第一。
func TestUsageMovesItemToTop(t *testing.T) {
	apps := &fakeProvider{id: "apps", items: []string{"Calculator", "Calendar", "Chrome"}}
	e, _, _ := newEngine(t, apps)
	if got := titles(e, t, QueryRequest{Text: "c"}); got[0] != "Chrome" {
		t.Fatalf("初始顺序不符合预期：%v", got)
	}
	for range 3 {
		if err := e.Execute(context.Background(), ExecRequest{Item: "apps:Calculator", Query: "c"}, func(ExecEvent) {}); err != nil {
			t.Fatal(err)
		}
	}
	if got := titles(e, t, QueryRequest{Text: "c"}); got[0] != "Calculator" {
		t.Errorf("选过三次后应排第一：%v", got)
	}
}

func TestPrefixRouting(t *testing.T) {
	apps := &fakeProvider{id: "apps", items: []string{"report"}}
	pfx := &fakeProvider{id: "pfx", items: []string{"report.pdf"}}
	sym := &fakeProvider{id: "sym", items: []string{"12"}}
	e, _, cfg := newEngine(t, apps, pfx, sym)
	_ = cfg
	if got := titles(e, t, QueryRequest{Text: "f report"}); !slices.Equal(got, []string{"report.pdf"}) {
		t.Errorf("字母前缀 + 空格应只走对应模块：%v", got)
	}
	if got := titles(e, t, QueryRequest{Text: "=12"}); !slices.Equal(got, []string{"12"}) {
		t.Errorf("符号前缀不需要空格：%v", got)
	}
	if got := titles(e, t, QueryRequest{Text: "report"}); !slices.Equal(got, []string{"report"}) {
		t.Errorf("无前缀时只走全局模块：%v", got)
	}
}

func TestAsyncResultsArriveLater(t *testing.T) {
	local := &fakeProvider{id: "apps", items: []string{"alpha"}}
	remote := &fakeProvider{id: "files", async: true, items: []string{"alpha.txt"}}
	e, _, _ := newEngine(t, local, remote)
	var batches []Batch
	_ = e.Query(context.Background(), QueryRequest{Text: "alpha"}, func(b Batch) error {
		batches = append(batches, b)
		return nil
	})
	if len(batches) < 2 {
		t.Fatalf("应至少两批：%d", len(batches))
	}
	if len(batches[0].Items) != 1 || batches[0].Done {
		t.Errorf("第一批只应有本地结果：%+v", batches[0])
	}
	last := batches[len(batches)-1]
	if len(last.Items) != 2 || !last.Done {
		t.Errorf("最后一批应合并全部结果：%+v", last)
	}
}

func TestConfirmGate(t *testing.T) {
	ran := false
	p := &resolverProvider{item: Item{ID: "x:y", Title: "danger", Source: "x", Actions: []Action{{
		Type: ActionFunc, Confirm: "确定？", Fn: func(context.Context, *Run) error { ran = true; return nil },
	}}}}
	e, _, _ := newEngine(t, p)
	var events []ExecEvent
	emit := func(ev ExecEvent) { events = append(events, ev) }
	if err := e.Execute(context.Background(), ExecRequest{Item: "x:y"}, emit); err != nil {
		t.Fatal(err)
	}
	if ran || len(events) != 1 || events[0].Kind != "confirm" {
		t.Fatalf("未确认前不应执行：ran=%v events=%+v", ran, events)
	}
	if err := e.Execute(context.Background(), ExecRequest{Item: "x:y", Confirmed: true}, emit); err != nil {
		t.Fatal(err)
	}
	if !ran {
		t.Errorf("确认后应执行")
	}
}

type resolverProvider struct{ item Item }

func (p *resolverProvider) Info() Info                              { return Info{ID: "x", Title: "x"} }
func (p *resolverProvider) Search(context.Context, *Request) []Item { return nil }
func (p *resolverProvider) Resolve(id string) (Item, bool) {
	if id == p.item.ID {
		return p.item, true
	}
	return Item{}, false
}

func TestDisabledHidden(t *testing.T) {
	apps := &fakeProvider{id: "apps", items: []string{"alpha", "alpine"}}
	e, _, cfg := newEngine(t, apps)
	if err := cfg.Update(func(c *store.Config) { c.Disabled = []string{"apps:alpha"} }); err != nil {
		t.Fatal(err)
	}
	if got := titles(e, t, QueryRequest{Text: "alp"}); !slices.Equal(got, []string{"alpine"}) {
		t.Errorf("被隐藏的项不应出现：%v", got)
	}
	// 所属的功能停用了，命令也不出现；重新启用就回来。
	e.OwnerOf = func(id string) string {
		if id == "apps:alpine" {
			return "apps:alpha"
		}
		return ""
	}
	if got := titles(e, t, QueryRequest{Text: "alp"}); len(got) != 0 {
		t.Errorf("功能停用后它的命令不应出现：%v", got)
	}
	if err := cfg.Update(func(c *store.Config) { c.Disabled = nil }); err != nil {
		t.Fatal(err)
	}
	if got := titles(e, t, QueryRequest{Text: "alp"}); len(got) != 2 {
		t.Errorf("重新启用后都应出现：%v", got)
	}
}

type bottomProvider struct{}

func (bottomProvider) Info() Info { return Info{ID: "web", Title: "web"} }
func (bottomProvider) Search(context.Context, *Request) []Item {
	return []Item{{ID: "web:x", Title: "search", Source: "web", Bottom: true, Score: 1, Ephem: true,
		Actions: []Action{{Type: ActionOpen, Target: "x"}}}}
}

// 兜底项总在最后，并且界面要能认出它（有了真正的结果时，选中项不能停在兜底项上）。
func TestFallbackIsLastAndMarked(t *testing.T) {
	apps := &fakeProvider{id: "apps", items: []string{"alpha"}}
	e, _, _ := newEngine(t, bottomProvider{}, apps)
	var last Batch
	if err := e.Query(context.Background(), QueryRequest{Text: "alpha"}, func(b Batch) error { last = b; return nil }); err != nil {
		t.Fatal(err)
	}
	if len(last.Items) != 2 || last.Items[0].Title != "alpha" || !last.Items[1].Bottom {
		t.Errorf("顺序或标记不对：%+v", last.Items)
	}
}

// 发给界面的结果不带动作的内容，完整内容留在后端。
func TestForUIStripsActionContent(t *testing.T) {
	p := &resolverProvider{item: Item{ID: "x:y", Title: "t", Source: "x", Preview: &Preview{Type: "text", Text: strings.Repeat("字", maxPreviewText+10)}, Actions: []Action{
		{Type: ActionCopy, Title: "复制", Text: "秘密内容"},
	}}}
	e, h, _ := newEngine(t, p)
	it, _ := e.Resolve("x:y")
	ui := e.forUI([]Item{it})[0]
	if ui.Actions[0].Text != "" {
		t.Errorf("动作内容不应发给界面：%+v", ui.Actions[0])
	}
	if n := len([]rune(ui.Preview.Text)); n != maxPreviewText+1 {
		t.Errorf("预览应被截断：%d", n)
	}
	e.register([]Item{it})
	if err := e.Execute(context.Background(), ExecRequest{Item: "x:y"}, func(ExecEvent) {}); err != nil {
		t.Fatal(err)
	}
	if h.copied != "秘密内容" {
		t.Errorf("执行时应使用后端保留的完整内容：%q", h.copied)
	}
}

func TestForUISanitizesInvalidUTF8(t *testing.T) {
	bad := "你好\xe4\xb8世界\xff"
	e, _, _ := newEngine(t)
	ui := e.forUI([]Item{
		{
			ID:      "notes:1",
			Title:   bad,
			Preview: &Preview{Type: "text", Text: bad, Info: bad},
		},
		{
			ID:      "files:1",
			Title:   "file",
			Preview: &Preview{Type: "file", Text: bad},
		},
	})
	for i, it := range ui {
		if !utf8.ValidString(it.Title) || !utf8.ValidString(it.Preview.Text) || !utf8.ValidString(it.Preview.Info) {
			t.Errorf("item %d still contains invalid UTF-8: %+v", i, it)
		}
	}
}

type payloadProvider struct{ fakeProvider }

func (p *payloadProvider) SearchPayload(_ context.Context, req *Request, pl *Payload) []Item {
	var out []Item
	for _, name := range []string{"翻译", "文本处理"} {
		it := Item{ID: "features:" + name, Title: name, Source: p.id, Score: 0.8, Actions: []Action{{Type: ActionCopy, Text: pl.Text}}}
		if name == "文本处理" {
			it.Score = 0.7
		}
		if req.Text != "" {
			r := match.Prepare(name).Match(req.Query)
			if !r.OK || r.Score <= 0 {
				continue
			}
			it.Score = r.Score
		}
		out = append(out, it)
	}
	return out
}

// 带入一个文件名：照常能搜到这个文件，后面跟着能处理这段文字的功能，网页搜索在最后。
func TestPayloadQueryKeepsRecognition(t *testing.T) {
	files := &fakeProvider{id: "files", async: true, items: []string{"report.pdf"}}
	feats := &payloadProvider{fakeProvider{id: "features"}}
	e, h, _ := newEngine(t, bottomProvider{}, files, feats)
	p := &Payload{Kind: PayloadText, Text: "report.pdf"}
	var last Batch
	if err := e.Query(context.Background(), QueryRequest{Payload: p}, func(b Batch) error { last = b; return nil }); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, it := range last.Items {
		got = append(got, it.Title)
	}
	if strings.Join(got, "|") != "report.pdf|翻译|文本处理|search" {
		t.Fatalf("顺序：%v", got)
	}
	if last.Mode != "results" || !last.Done {
		t.Errorf("批次：%+v", last)
	}

	// 块后面输入功能名：只列出能处理它的功能，执行时用的是带入的文字。
	if err := e.Query(context.Background(), QueryRequest{Text: "wbcl", Payload: p}, func(b Batch) error { last = b; return nil }); err != nil {
		t.Fatal(err)
	}
	if len(last.Items) != 1 || last.Items[0].Title != "文本处理" {
		t.Fatalf("按功能名过滤：%+v", last.Items)
	}
	if err := e.Execute(context.Background(), ExecRequest{Item: last.Items[0].ID}, func(ExecEvent) {}); err != nil {
		t.Fatal(err)
	}
	if h.copied != "report.pdf" {
		t.Errorf("功能应拿到带入的文字：%q", h.copied)
	}
}

// 长文字、多行文字不拿去匹配应用和文件，只给功能和网页搜索。
func TestPayloadLongTextSkipsRecognition(t *testing.T) {
	apps := &fakeProvider{id: "apps", items: []string{"第一行"}}
	feats := &payloadProvider{fakeProvider{id: "features"}}
	e, _, cfg := newEngine(t, apps, feats)
	_ = cfg
	var last Batch
	_ = e.Query(context.Background(), QueryRequest{Payload: &Payload{Kind: PayloadText, Text: "第一行\n第二行"}}, func(b Batch) error { last = b; return nil })
	for _, it := range last.Items {
		if it.Title == "第一行" {
			t.Errorf("多行文字不应匹配应用")
		}
	}
	if len(last.Items) != 2 {
		t.Errorf("应只有两个功能：%+v", last.Items)
	}
}

// 名字同样对得上时，应用排在命令前面；但只是沾边的应用不该压过完全匹配的命令。
func TestAppsBeforeCommands(t *testing.T) {
	cfg := store.DefaultConfig()
	e := &Engine{usage: store.NewUsage(filepath.Join(t.TempDir(), "usage.json"))}
	req := newRequest("weixin", "", false, Context{})
	out := e.rank(cfg, req, []Item{
		{ID: "system:a", Title: "命令", Source: "system", Score: 0.98, Actions: []Action{{}}},
		{ID: "features:b", Title: "功能", Source: "features", Score: 0.97, Actions: []Action{{}}},
		{ID: "apps:wx", Title: "微信", Source: "apps", Score: 0.98, Actions: []Action{{}}},
	})
	if out[0].ID != "apps:wx" {
		t.Fatalf("同样匹配时应用应该在最前，得到 %s", out[0].ID)
	}
	out = e.rank(cfg, req, []Item{
		{ID: "system:a", Title: "命令", Source: "system", Score: 0.98, Actions: []Action{{}}},
		{ID: "apps:x", Title: "只是前缀", Source: "apps", Score: 0.90, Actions: []Action{{}}},
	})
	if out[0].ID != "system:a" {
		t.Fatalf("完全匹配的命令应该排在只是前缀匹配的应用前面，得到 %s", out[0].ID)
	}
}

// 一个模块可以配多个前缀；几个都对得上时取最长的。
func TestMultiplePrefixes(t *testing.T) {
	apps := &fakeProvider{id: "apps", items: []string{"report"}}
	pfx := &fakeProvider{id: "pfx", items: []string{"report.pdf"}}
	sym := &fakeProvider{id: "sym", items: []string{"12"}}
	long := &fakeProvider{id: "long", items: []string{"12 long"}}
	e, _, cfg := newEngine(t, apps, pfx, sym, long)
	if err := cfg.Update(func(c *store.Config) {
		c.Modules["pfx"] = store.Module{Enabled: true, Weight: 1, Prefix: "f file，文件"}
		c.Modules["sym"] = store.Module{Enabled: true, Weight: 1, Prefix: "= calc"}
		c.Modules["long"] = store.Module{Enabled: true, Weight: 1, Prefix: "=="}
	}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"f report", "file report", "文件 report"} {
		if got := titles(e, t, QueryRequest{Text: q}); !slices.Equal(got, []string{"report.pdf"}) {
			t.Errorf("%q 应该走文件模块：%v", q, got)
		}
	}
	if got := titles(e, t, QueryRequest{Text: "calc 12"}); !slices.Equal(got, []string{"12"}) {
		t.Errorf("第二个前缀也要生效：%v", got)
	}
	if got := titles(e, t, QueryRequest{Text: "==12"}); !slices.Equal(got, []string{"12 long"}) {
		t.Errorf("== 和 = 都对得上时取长的：%v", got)
	}
	if got := titles(e, t, QueryRequest{Text: "filereport"}); slices.Equal(got, []string{"report.pdf"}) {
		t.Errorf("字母前缀后面没有空格时不算前缀：%v", got)
	}
}

// 首页上常用的那几项可以「从常用中移除」：删掉使用记录，首页上就没有了；固定的和默认入口没有这一项。
func TestHomeForget(t *testing.T) {
	apps := &fakeProvider{id: "apps", items: []string{"Calculator", "Chrome"}}
	e, _, _ := newEngine(t, apps)
	ctx := context.Background()
	for _, id := range []string{"apps:Calculator", "apps:Chrome"} {
		titles(e, t, QueryRequest{Text: "c"})
		if err := e.Execute(ctx, ExecRequest{Item: id, Query: "c"}, func(ExecEvent) {}); err != nil {
			t.Fatal(err)
		}
	}
	e.usage.TogglePin(store.Entry{ID: "apps:Chrome", Title: "Chrome"})
	home := func() []Item {
		var last Batch
		if err := e.Query(ctx, QueryRequest{}, func(b Batch) error { last = b; return nil }); err != nil {
			t.Fatal(err)
		}
		return last.Items
	}
	forgetAt := func(it Item) int {
		return slices.IndexFunc(it.Actions, func(a Action) bool { return a.Title == "从常用中移除" })
	}
	items := home()
	calc := slices.IndexFunc(items, func(it Item) bool { return it.ID == "apps:Calculator" })
	chrome := slices.IndexFunc(items, func(it Item) bool { return it.ID == "apps:Chrome" })
	if calc < 0 || chrome < 0 {
		t.Fatalf("首页应有这两项：%v", items)
	}
	if forgetAt(items[chrome]) >= 0 {
		t.Error("固定的不该有「从常用中移除」")
	}
	i := forgetAt(items[calc])
	if i < 0 || items[calc].Actions[i-1].Title != "固定到首页" {
		t.Fatalf("常用的应有「从常用中移除」，跟在「固定到首页」后面：%+v", items[calc].Actions)
	}
	if err := e.Execute(ctx, ExecRequest{Item: "apps:Calculator", Action: i}, func(ExecEvent) {}); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(home(), func(it Item) bool { return it.ID == "apps:Calculator" }) {
		t.Error("移除后首页上不该再有它")
	}
}

type deletableProvider struct {
	gone bool
}

func (p *deletableProvider) Info() Info { return Info{ID: "snip", Title: "片段"} }
func (p *deletableProvider) Search(context.Context, *Request) []Item {
	if p.gone {
		return nil
	}
	return []Item{{ID: "snip:签名", Title: "签名", Source: "snip", Score: 1, Actions: []Action{{Type: ActionCopy, Text: "旧正文"}}}}
}
func (p *deletableProvider) Resolve(id string) (Item, bool) {
	items := p.Search(context.Background(), nil)
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
	}
	return Item{}, false
}

func homeBatch(e *Engine, t *testing.T) Batch {
	t.Helper()
	var last Batch
	if err := e.Query(context.Background(), QueryRequest{}, func(b Batch) error { last = b; return nil }); err != nil {
		t.Fatal(err)
	}
	return last
}

func findItem(b Batch, id string) *Item {
	for i := range b.Items {
		if b.Items[i].ID == id {
			return &b.Items[i]
		}
	}
	return nil
}

// 固定到首页的项：数据源找不到它（删掉了）就不再显示；刷新多少次动作数量都不变；来源停用后首页和范围搜索都看不到。
func TestHomePinnedItemDeletedOrSourceOff(t *testing.T) {
	snip := &deletableProvider{}
	plain := &fakeProvider{id: "plain", items: []string{"plain item"}}
	e, _, cfg := newEngine(t, snip, plain)
	if got := titles(e, t, QueryRequest{Text: "plain"}); !slices.Contains(got, "plain item") {
		t.Fatalf("先搜到它（进了结果缓存）：%v", got)
	}
	e.usage.TogglePin(store.Entry{ID: "snip:签名", Title: "签名", Source: "snip"})
	e.usage.TogglePin(store.Entry{ID: "plain:plain item", Title: "plain item", Source: "plain"})

	var counts []int
	for range 4 {
		b := homeBatch(e, t)
		it := findItem(b, "plain:plain item")
		if it == nil || findItem(b, "snip:签名") == nil {
			t.Fatalf("两个固定项都应在首页：%v", b.Items)
		}
		counts = append(counts, len(it.Actions))
	}
	for _, n := range counts[1:] {
		if n != counts[0] {
			t.Fatalf("首页刷新时动作不能越叠越多：%v", counts)
		}
	}

	snip.gone = true
	if it := findItem(homeBatch(e, t), "snip:签名"); it != nil {
		t.Fatalf("删掉的片段不该再出现在首页：%+v", it)
	}

	snip.gone = false
	if err := cfg.Update(func(c *store.Config) {
		m := c.Modules["snip"]
		m.Enabled = false
		c.Modules["snip"] = m
	}); err != nil {
		t.Fatal(err)
	}
	if it := findItem(homeBatch(e, t), "snip:签名"); it != nil {
		t.Fatalf("来源停用后固定项不该出现在首页：%+v", it)
	}
	if got := titles(e, t, QueryRequest{Scope: "snip", Text: ""}); len(got) != 0 {
		t.Fatalf("来源停用后范围搜索也不该有结果：%v", got)
	}
}

type entranceProvider struct {
	id         string
	title      string
	scopeTitle string
}

func (p *entranceProvider) Info() Info { return Info{ID: p.id, Title: p.title} }
func (p *entranceProvider) Search(context.Context, *Request) []Item {
	return nil
}
func (p *entranceProvider) Entrance() Scope {
	return Scope{ID: p.id, Title: p.scopeTitle}
}

func TestEntranceMatchesPrefixesAndTitle(t *testing.T) {
	ports := &entranceProvider{id: "ports", title: "端口管理", scopeTitle: "监听端口"}
	e, _, cfg := newEngine(t, ports)
	if err := cfg.Update(func(c *store.Config) {
		c.Modules["ports"] = store.Module{Enabled: true, Global: false, Weight: 1, Prefix: "port dk"}
	}); err != nil {
		t.Fatal(err)
	}

	query := func(text string) *Item {
		var last Batch
		if err := e.Query(context.Background(), QueryRequest{Text: text}, func(b Batch) error {
			last = b
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return findItem(last, "scope:ports")
	}

	for _, q := range []string{"port", "dk"} {
		it := query(q)
		if it == nil || !it.Exact {
			t.Fatalf("%q 应精确命中 scope:ports，得到 %+v", q, it)
		}
	}
	if it := query("por"); it == nil || len(it.Highlights) != 0 {
		t.Fatalf("\"por\" 应命中 scope:ports 且不高亮标题，得到 %+v", it)
	}
	if it := query("端口管理"); it == nil {
		t.Fatalf("\"端口管理\" 应命中 scope:ports")
	}
	if it := query("端口"); it == nil || len(it.Highlights) == 0 {
		t.Fatalf("\"端口\" 应命中 scope:ports 并高亮标题，得到 %+v", it)
	}
}

func TestHomeFrequentBeforePinnedAndIndependentQuota(t *testing.T) {
	var names []string
	for i := range 40 {
		names = append(names, fmt.Sprintf("app%02d", i))
	}
	apps := &fakeProvider{id: "apps", items: names}
	e, _, _ := newEngine(t, apps)
	// 先搜一遍让 fakeProvider 的条目进入引擎注册表（fakeProvider 未实现 Resolver）。
	titles(e, t, QueryRequest{Text: "app"})

	// 先记录 38 个常用项，无固定项时应最多展示 homeSize（26）个。
	for i := range 38 {
		id := "apps:" + names[i]
		e.usage.Record("x", store.Entry{ID: id, Title: names[i], Source: "apps"})
	}
	b := homeBatch(e, t)
	if len(b.Items) != homeSize {
		t.Fatalf("无固定项时首页应展示 %d 个常用项，实际 %d", homeSize, len(b.Items))
	}
	for _, it := range b.Items {
		if it.Pinned {
			t.Fatalf("不应有固定项：%+v", it)
		}
	}

	// 再固定 10 个项（均在常用记录里，应去重只出现在固定区）：
	// 常用区仍保留 homeSize 个排在前面，固定区独立名额展示全部 10 个，共 homeSize+10 个。
	for i := range 10 {
		id := "apps:" + names[i+28]
		e.usage.TogglePin(store.Entry{ID: id, Title: names[i+28], Source: "apps"})
	}
	b = homeBatch(e, t)
	if len(b.Items) != homeSize+10 {
		t.Fatalf("有 10 个固定项时应展示 %d 个常用 + 10 个固定 = %d 项，实际 %d", homeSize, homeSize+10, len(b.Items))
	}
	seen := map[string]bool{}
	for i, it := range b.Items {
		if seen[it.ID] {
			t.Fatalf("首页存在重复项：%s", it.ID)
		}
		seen[it.ID] = true
		wantPinned := i >= homeSize
		if it.Pinned != wantPinned {
			t.Fatalf("第 %d 项 (%s) Pinned=%v，期望 %v", i, it.ID, it.Pinned, wantPinned)
		}
	}
}

func TestHomeSortModeSwitch(t *testing.T) {
	apps := &fakeProvider{id: "apps", items: []string{"Alpha", "Beta"}}
	e, _, cfg := newEngine(t, apps)
	ctx := context.Background()

	// 先让两项进入注册表，再把 Alpha 多次执行使其频次明显高于 Beta
	titles(e, t, QueryRequest{Text: "a"})
	titles(e, t, QueryRequest{Text: "b"})
	for range 12 {
		if err := e.Execute(ctx, ExecRequest{Item: "apps:Alpha", Query: "a"}, func(ExecEvent) {}); err != nil {
			t.Fatal(err)
		}
	}
	// 等待超过 Windows 默认时钟粒度，确保 Beta 的 Last 时间严格晚于 Alpha
	time.Sleep(25 * time.Millisecond)
	// 最后执行一次 Beta，使其 Last 更新
	if err := e.Execute(ctx, ExecRequest{Item: "apps:Beta", Query: "b"}, func(ExecEvent) {}); err != nil {
		t.Fatal(err)
	}

	// 默认 frecency：Alpha 频次远高于 Beta 且刚用不久，仍应排在 Beta 前面，动作文案为「从常用中移除」
	b1 := homeBatch(e, t)
	if len(b1.Items) < 2 || b1.Items[0].ID != "apps:Alpha" || b1.Items[1].ID != "apps:Beta" {
		t.Fatalf("frecency 模式排序不符合预期：%+v", b1.Items)
	}
	if !slices.ContainsFunc(b1.Items[0].Actions, func(a Action) bool { return a.Title == "从常用中移除" }) {
		t.Fatalf("frecency 模式应显示「从常用中移除」：%+v", b1.Items[0].Actions)
	}

	// 切换为 recent：最后使用的 Beta 应排第 1，动作文案为「从最近使用中移除」
	if err := cfg.Update(func(c *store.Config) { c.HomeSort = "recent" }); err != nil {
		t.Fatal(err)
	}
	b2 := homeBatch(e, t)
	if len(b2.Items) < 2 || b2.Items[0].ID != "apps:Beta" || b2.Items[1].ID != "apps:Alpha" {
		t.Fatalf("recent 模式排序不符合预期：%+v", b2.Items)
	}
	if !slices.ContainsFunc(b2.Items[0].Actions, func(a Action) bool { return a.Title == "从最近使用中移除" }) {
		t.Fatalf("recent 模式应显示「从最近使用中移除」：%+v", b2.Items[0].Actions)
	}
}

type fakeDedupProvider struct {
	id    string
	items map[string]Item
}

func (f *fakeDedupProvider) Info() Info                      { return Info{ID: f.id, Title: f.id} }
func (f *fakeDedupProvider) Search(context.Context, *Request) []Item { return nil }
func (f *fakeDedupProvider) Resolve(id string) (Item, bool) {
	it, ok := f.items[id]
	return it, ok
}

func TestHomeDedupAcrossScopeAndFeature(t *testing.T) {
	p := &fakeDedupProvider{
		id: "mix",
		items: map[string]Item{
			"mix:scope":   {ID: "mix:scope", Title: "文本片段", Source: "mix", Dedup: "scope:snippets"},
			"mix:feature": {ID: "mix:feature", Title: "文本片段", Source: "mix", Dedup: "scope:snippets"},
			"mix:other":   {ID: "mix:other", Title: "其他", Source: "mix"},
		},
	}
	e, _, _ := newEngine(t, p)
	e.usage.Record("s", store.Entry{ID: "mix:scope", Title: "文本片段", Source: "mix"})
	e.usage.Record("f", store.Entry{ID: "mix:feature", Title: "文本片段", Source: "mix"})
	e.usage.Record("o", store.Entry{ID: "mix:other", Title: "其他", Source: "mix"})

	b := homeBatch(e, t)
	count := 0
	for _, it := range b.Items {
		if it.Title == "文本片段" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("同 Dedup 的首页项应只保留 1 条，实际 %d：%+v", count, b.Items)
	}
}

func TestRecordUsageAndSecondaryOpenAction(t *testing.T) {
	openView := &resolverProvider{item: Item{
		ID:     "x:demo",
		Title:  "演示工具",
		Source: "x",
		Actions: []Action{
			{Type: ActionCopy, Title: "默认动作", Text: "x"},
			{Type: ActionFunc, Title: "在独立窗口打开", Fn: func(context.Context, *Run) error { return nil }},
			{Type: ActionCopy, Title: "复制路径", Text: "/tmp/a"},
			{Type: ActionView, Title: "在主窗口里打开", View: &View{Type: "feature", Feature: "demo", Title: "演示工具"}},
		},
	}}
	ephem := &resolverProvider{item: Item{
		ID:      "ephem:1",
		Title:   "临时项",
		Source:  "ephem",
		Ephem:   true,
		Actions: []Action{{Type: ActionCopy, Text: "tmp"}},
	}}
	e, _, _ := newEngine(t, openView, ephem)
	ctx := context.Background()

	// 不存在的 ID 或临时项不应记录。
	if e.RecordUsage("") || e.RecordUsage("missing:item") || e.RecordUsage("ephem:1") {
		t.Fatal("空 ID、不存在项或 Ephem 项不应记录使用")
	}
	if !e.RecordUsage("x:demo") {
		t.Fatal("有效项应记录成功")
	}
	if got := homeBatch(e, t); findItem(got, "x:demo") == nil {
		t.Fatalf("RecordUsage 后首页应出现 x:demo：%v", got.Items)
	}
	countOf := func(id string) int {
		for _, en := range e.usage.Recent(10) {
			if en.ID == id {
				return en.Count
			}
		}
		return 0
	}
	if c := countOf("x:demo"); c != 1 {
		t.Fatalf("记录次数应为 1，实际 %d", c)
	}

	// 二级动作「复制路径」不记使用。
	if err := e.Execute(ctx, ExecRequest{Item: "x:demo", Action: 2}, func(ExecEvent) {}); err != nil {
		t.Fatal(err)
	}
	if c := countOf("x:demo"); c != 1 {
		t.Fatalf("普通二级动作不应记录使用，实际 %d", c)
	}

	// 二级动作「在独立窗口打开」应记使用。
	if err := e.Execute(ctx, ExecRequest{Item: "x:demo", Action: 1}, func(ExecEvent) {}); err != nil {
		t.Fatal(err)
	}
	if c := countOf("x:demo"); c != 2 {
		t.Fatalf("「在独立窗口打开」应记录使用，实际 %d", c)
	}

	// 二级 ActionView 动作应记使用。
	if err := e.Execute(ctx, ExecRequest{Item: "x:demo", Action: 3}, func(ExecEvent) {}); err != nil {
		t.Fatal(err)
	}
	if c := countOf("x:demo"); c != 3 {
		t.Fatalf("二级 ActionView 应记录使用，实际 %d", c)
	}
}
