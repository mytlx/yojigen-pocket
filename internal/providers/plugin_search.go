package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"yojigen-pocket/internal/core"
)

// PluginBackendSearch 调用扩展的后端程序（mode: "backend"）实时提供搜索候选（API 4）。
type PluginBackendSearch struct {
	Plugins    *Plugins
	CallSearch func(ctx context.Context, pluginID, method string, params []any) (any, error)
	CallAction func(ctx context.Context, pluginID, method string, params []any) (any, error)
	OpenTool   func(plugin, tool string, args map[string]string) error
}

// Info 实现 core.Provider。
func (p *PluginBackendSearch) Info() core.Info {
	return core.Info{
		ID:    "plugin-search",
		Title: "扩展动态搜索",
		Icon:  "svg:puzzle",
		Async: true,
		Delay: 120 * time.Millisecond,
	}
}

// ScopeDelay 实现 core.AsyncScoper。
func (p *PluginBackendSearch) ScopeDelay(scope string) (time.Duration, bool) {
	rest, ok := strings.CutPrefix(scope, "plugin-search:")
	if !ok || p.Plugins == nil {
		return 0, false
	}
	plugID, searchID, ok := strings.Cut(rest, "/")
	if !ok {
		return 0, false
	}
	for _, ap := range p.Plugins.SearchProviders("backend") {
		if ap.PluginID == plugID && ap.Def.ID == searchID {
			return time.Duration(ap.Def.EffectiveDelay()) * time.Millisecond, true
		}
	}
	return 0, false
}

type backendSearchTarget struct {
	ap            ActiveSearchProvider
	query         string
	scoped        bool
	prefixMatched bool
}

type backendSearchResult struct {
	Items []backendItem `json:"items"`
}

type backendItem struct {
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	Subtitle string          `json:"subtitle,omitempty"`
	Icon     string          `json:"icon,omitempty"`
	Score    float64         `json:"score,omitempty"`
	Preview  *core.Preview   `json:"preview,omitempty"`
	Actions  []backendAction `json:"actions,omitempty"`
}

type backendAction struct {
	Type     string            `json:"type"` // copy | paste | open | reveal | openTool | notify | backend
	Title    string            `json:"title,omitempty"`
	Text     string            `json:"text,omitempty"`
	Target   string            `json:"target,omitempty"`
	Tool     string            `json:"tool,omitempty"`
	Args     map[string]string `json:"args,omitempty"`
	Method   string            `json:"method,omitempty"`
	Params   []any             `json:"params,omitempty"`
	Confirm  string            `json:"confirm,omitempty"`
	KeepOpen bool              `json:"keepOpen,omitempty"`
	Shortcut string            `json:"shortcut,omitempty"`
}

// Search 实现 core.Provider。
func (p *PluginBackendSearch) Search(ctx context.Context, req *core.Request) []core.Item {
	if p.Plugins == nil || p.CallSearch == nil {
		return nil
	}
	providers := p.Plugins.SearchProviders("backend")
	if len(providers) == 0 {
		return nil
	}

	var targets []backendSearchTarget
	if rest, ok := strings.CutPrefix(req.Scope, "plugin-search:"); ok {
		plugID, searchID, has := strings.Cut(rest, "/")
		if !has {
			return nil
		}
		for _, ap := range providers {
			if ap.PluginID == plugID && ap.Def.ID == searchID {
				targets = append(targets, backendSearchTarget{ap: ap, query: req.Text, scoped: true})
				break
			}
		}
	} else if !req.Scoped {
		first := strings.ToLower(req.First)
		for _, ap := range providers {
			if hasPrefix(ap.Def.Prefixes, first) {
				targets = append(targets, backendSearchTarget{
					ap:            ap,
					query:         req.Rest,
					scoped:        true,
					prefixMatched: true,
				})
			} else if ap.Def.EffectiveGlobal() && strings.TrimSpace(req.Text) != "" {
				targets = append(targets, backendSearchTarget{ap: ap, query: req.Text})
			}
		}
	}
	if len(targets) == 0 {
		return nil
	}

	var (
		mu  sync.Mutex
		out []core.Item
		wg  sync.WaitGroup
	)
	for _, tgt := range targets {
		wg.Go(func() {
			if ctx.Err() != nil {
				return
			}
			callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			raw, err := p.CallSearch(callCtx, tgt.ap.PluginID, "search", []any{
				map[string]any{
					"scope":  tgt.ap.Def.ID,
					"query":  tgt.query,
					"scoped": tgt.scoped,
				},
			})
			if err != nil || raw == nil || ctx.Err() != nil {
				return
			}
			items := p.convertResults(tgt, raw)
			if len(items) == 0 {
				return
			}
			mu.Lock()
			out = append(out, items...)
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}

func (p *PluginBackendSearch) convertResults(tgt backendSearchTarget, raw any) []core.Item {
	buf, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var res backendSearchResult
	if err := json.Unmarshal(buf, &res); err != nil {
		return nil
	}
	defaultIcon := tgt.ap.Def.Icon
	if defaultIcon == "" {
		defaultIcon = tgt.ap.PluginIcon
	}
	weight := tgt.ap.Def.EffectiveWeight()
	if tgt.scoped {
		weight = 1
	}
	out := make([]core.Item, 0, len(res.Items))
	for i, bi := range res.Items {
		if strings.TrimSpace(bi.Title) == "" {
			continue
		}
		id := bi.ID
		if id == "" {
			id = fmt.Sprintf("%d", i)
		}
		icon := bi.Icon
		if icon == "" {
			icon = defaultIcon
		}
		score := bi.Score
		if score <= 0 {
			score = max(0.5, 1-float64(i)*0.005)
		}
		score *= weight
		if tgt.prefixMatched {
			score = max(score, 0.95)
		}
		actions := p.convertActions(tgt.ap.PluginID, tgt.ap.Def.Tool, bi)
		if len(actions) == 0 {
			actions = []core.Action{{Type: core.ActionCopy, Title: "复制", Text: bi.Title}}
		}
		out = append(out, core.Item{
			ID:          "plugin-search:" + tgt.ap.PluginID + "/" + tgt.ap.Def.ID + "/" + id,
			Title:       bi.Title,
			Subtitle:    bi.Subtitle,
			Icon:        icon,
			Source:      "plugin-search",
			SourceLabel: tgt.ap.Def.Title,
			Preview:     bi.Preview,
			Actions:     actions,
			Ephem:       true,
			Score:       score,
			Exact:       tgt.prefixMatched && i == 0,
		})
	}
	return out
}

func (p *PluginBackendSearch) convertActions(pluginID, defaultTool string, bi backendItem) []core.Action {
	out := make([]core.Action, 0, len(bi.Actions))
	for _, a := range bi.Actions {
		switch a.Type {
		case "copy":
			title := a.Title
			if title == "" {
				title = "复制"
			}
			out = append(out, core.Action{Type: core.ActionCopy, Title: title, Text: a.Text, Shortcut: a.Shortcut, KeepOpen: a.KeepOpen})
		case "paste":
			title := a.Title
			if title == "" {
				title = "粘贴到当前窗口"
			}
			out = append(out, core.Action{Type: core.ActionPaste, Title: title, Text: a.Text, Shortcut: a.Shortcut, KeepOpen: a.KeepOpen})
		case "open":
			if strings.HasPrefix(a.Target, "http://") || strings.HasPrefix(a.Target, "https://") {
				title := a.Title
				if title == "" {
					title = "打开链接"
				}
				out = append(out, core.Action{Type: core.ActionOpen, Title: title, Target: a.Target, Shortcut: a.Shortcut, KeepOpen: a.KeepOpen})
			}
		case "reveal":
			if a.Target != "" {
				title := a.Title
				if title == "" {
					title = "在文件夹中显示"
				}
				out = append(out, core.Action{Type: core.ActionReveal, Title: title, Target: a.Target, Shortcut: a.Shortcut, KeepOpen: a.KeepOpen})
			}
		case "notify":
			title := a.Title
			if title == "" {
				title = "通知"
			}
			out = append(out, core.Action{Type: core.ActionNotify, Title: title, Text: a.Text, Shortcut: a.Shortcut, KeepOpen: a.KeepOpen})
		case "openTool":
			tool := a.Tool
			if tool == "" {
				tool = defaultTool
			}
			if tool != "" && p.OpenTool != nil {
				args := a.Args
				title := a.Title
				if title == "" {
					title = "打开"
				}
				out = append(out, core.Action{
					Type:     core.ActionFunc,
					Title:    title,
					Shortcut: a.Shortcut,
					KeepOpen: a.KeepOpen,
					Fn: func(_ context.Context, _ *core.Run) error {
						return p.OpenTool(pluginID, tool, args)
					},
				})
			}
		case "backend":
			method := a.Method
			if method == "" {
				method = "action"
			}
			params := a.Params
			title := a.Title
			if title == "" {
				title = "执行"
			}
			caller := p.CallAction
			if caller == nil {
				caller = p.CallSearch
			}
			out = append(out, core.Action{
				Type:     core.ActionFunc,
				Title:    title,
				Confirm:  a.Confirm,
				Shortcut: a.Shortcut,
				KeepOpen: a.KeepOpen,
				Fn: func(ctx context.Context, r *core.Run) error {
					res, err := caller(ctx, pluginID, method, params)
					if err != nil {
						return err
					}
					if m, ok := res.(map[string]any); ok {
						if errMsg, _ := m["error"].(string); errMsg != "" {
							return fmt.Errorf("%s", errMsg)
						}
						if cp, _ := m["copy"].(string); cp != "" {
							r.Host.CopyText(cp)
						}
						if toast, _ := m["toast"].(string); toast != "" {
							r.Toast(toast)
						}
						if ref, _ := m["refresh"].(bool); ref {
							r.Refresh()
						}
					}
					return nil
				},
			})
		}
	}
	return out
}
