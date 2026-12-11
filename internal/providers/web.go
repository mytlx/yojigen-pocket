package providers

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/match"
	"yojigen-pocket/internal/store"
)

// Web 是网页搜索和网址别名，条目来自配置。
type Web struct {
	Config func() *store.Config
}

// Info 实现 core.Provider。
func (w *Web) Info() core.Info { return core.Info{ID: "web", Title: "网页", Icon: "svg:globe"} }

var urlLike = regexp.MustCompile(`^(https?://\S+|[a-zA-Z0-9-]+(\.[a-zA-Z0-9-]+)*\.(com|cn|net|org|io|dev|app|ai|co|me|tv|edu|gov)(/\S*)?)$`)

func expandURL(tpl, q string) string {
	return strings.ReplaceAll(tpl, "{q}", url.QueryEscape(q))
}

// entries 是没停用的条目。停用一条是把它的 web:entry:<Key> 放进 Config.Disabled，
// 和道具库里停用一样；这里过滤掉，带着搜索词的那几条也就不出现了。
func (w *Web) entries() []store.WebEntry {
	cfg := w.Config()
	if len(cfg.Disabled) == 0 {
		return cfg.Web
	}
	return slices.DeleteFunc(slices.Clone(cfg.Web), func(e store.WebEntry) bool {
		return slices.Contains(cfg.Disabled, store.WebEntryID(e.Key))
	})
}

// matchEntry 用名称和全部关键词去匹配输入。
func matchEntry(q match.Query, e store.WebEntry) match.Result {
	var keys []*match.Target
	for _, k := range e.Keywords() {
		keys = append(keys, match.Prepare(k))
	}
	return match.Best(q, match.Prepare(e.Title), keys...)
}

// Search 实现 core.Provider。
func (w *Web) Search(_ context.Context, req *core.Request) []core.Item {
	web := w.entries()
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return nil
	}
	var out []core.Item
	if urlLike.MatchString(text) {
		target := text
		if !strings.Contains(target, "://") {
			target = "https://" + target
		}
		out = append(out, core.Item{
			ID: "web:open", Title: "打开 " + target, Subtitle: "在浏览器中打开", Icon: "svg:globe",
			Source: "web", Ephem: true, Score: 1.6,
			Actions: []core.Action{{Type: core.ActionOpen, Title: "打开", Target: target}},
		})
	}
	exactKey := false
	for _, e := range web {
		if hasKeyword(e.Keywords(), req.First) {
			exactKey = true
			if req.Rest != "" || !strings.Contains(e.URL, "{q}") {
				out = append(out, w.searchItem(e, req.Rest, true))
			} else {
				out = append(out, w.promptItem(e, 1.5))
			}
		}
	}
	if exactKey {
		return out
	}
	for _, e := range web {
		r := matchEntry(req.Query, e)
		if r.OK && r.Score >= 0.7 {
			item := w.promptItem(e, r.Score)
			item.Highlights = r.Positions
			out = append(out, item)
		}
	}
	// 打开了「列在最后」的：输入什么都给一条用它搜索，排在列表最后。
	n := 0
	for _, e := range web {
		if !e.Fallback && !req.Scoped {
			continue
		}
		if !strings.Contains(e.URL, "{q}") {
			continue
		}
		item := w.searchItem(e, text, false)
		item.Bottom = !req.Scoped
		item.Score = 1 - float64(n)*0.01
		n++
		out = append(out, item)
	}
	return out
}

func (w *Web) searchItem(e store.WebEntry, q string, exact bool) core.Item {
	target := expandURL(e.URL, q)
	title := "在 " + e.Title + " 搜索“" + q + "”"
	if !strings.Contains(e.URL, "{q}") {
		title = "打开 " + e.Title
	}
	return core.Item{
		ID:       "web:" + e.Key + ":" + q,
		Title:    title,
		Subtitle: target,
		Icon:     iconOr(e.Icon, "svg:globe"),
		Source:   "web",
		Exact:    exact,
		Score:    1,
		Ephem:    true,
		Actions: []core.Action{
			{Type: core.ActionOpen, Title: "打开", Target: target},
			{Type: core.ActionCopy, Title: "复制链接", Text: target, KeepOpen: true},
		},
	}
}

func (w *Web) promptItem(e store.WebEntry, score float64) core.Item {
	key := e.Key
	return core.Item{
		ID:       "web:entry:" + e.Key,
		Title:    e.Title,
		Subtitle: "输入 " + strings.Join(e.Keywords(), " 或 ") + " 加空格搜索",
		Icon:     iconOr(e.Icon, "svg:globe"),
		Source:   "web",
		Score:    score,
		Complete: key + " ",
		Actions: []core.Action{{Type: core.ActionFunc, Title: "使用", KeepOpen: true, Fn: func(_ context.Context, r *core.Run) error {
			r.SetInput(key + " ")
			return nil
		}}},
	}
}

// Resolve 实现 core.Resolver。
func (w *Web) Resolve(id string) (core.Item, bool) {
	key, ok := strings.CutPrefix(id, "web:entry:")
	if !ok {
		return core.Item{}, false
	}
	for _, e := range w.Config().Web {
		if e.Key == key {
			return w.promptItem(e, 1), true
		}
	}
	return core.Item{}, false
}

func iconOr(icon, fallback string) string {
	if icon == "" {
		return fallback
	}
	return icon
}

// CatalogItems 实现 core.Lister。
func (w *Web) CatalogItems() []core.Item {
	var out []core.Item
	for _, e := range w.Config().Web {
		it := w.promptItem(e, 1)
		it.Subtitle = "关键词 " + strings.Join(e.Keywords(), "、") + " · " + e.URL
		out = append(out, it)
	}
	return out
}
