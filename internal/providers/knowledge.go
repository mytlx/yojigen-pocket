package providers

import (
	"context"
	"strings"

	"yojigen-pocket/internal/core"
)

// Knowledge 是「个人内容」聚合搜索：同时检索笔记/草稿/待办等静态索引扩展、文本片段和剪贴板历史。
type Knowledge struct {
	Snippets  *Snippets
	Clipboard *Clipboard
	Plugins   *Plugins
	Stickies  func(req *core.Request) []core.Item
}

// Info 实现 core.Provider。
func (k *Knowledge) Info() core.Info {
	return core.Info{ID: "knowledge", Title: "个人内容", Icon: "svg:book-open"}
}

// Entrance 实现 core.Entrance。
func (k *Knowledge) Entrance() core.Scope {
	return core.Scope{
		ID:          "knowledge",
		Title:       "个人内容",
		Icon:        "svg:book-open",
		Placeholder: "搜索笔记、草稿、待办、片段与剪贴板…",
	}
}

// Search 实现 core.Provider：只在前缀（默认 ? / ？）或作用域内触发，不重复污染全局搜索。
func (k *Knowledge) Search(ctx context.Context, req *core.Request) []core.Item {
	if !req.Scoped {
		return nil
	}
	empty := strings.TrimSpace(req.Text) == ""
	var out []core.Item

	if k.Plugins != nil {
		out = append(out, k.Plugins.SearchAllIndex(ctx, req)...)
	}
	if k.Snippets != nil {
		items := k.Snippets.Search(ctx, req)
		if empty && len(items) > 15 {
			items = items[:15]
		}
		for i := range items {
			if items[i].SourceLabel == "" {
				items[i].SourceLabel = "文本片段"
			}
			// 保持合理排序，不让无时间排序的片段把收藏剪贴板和最近笔记挤下去。
			items[i].Score *= 0.92
		}
		out = append(out, items...)
	}
	if k.Stickies != nil {
		items := k.Stickies(req)
		for i := range items {
			if items[i].SourceLabel == "" {
				items[i].SourceLabel = "便利贴"
			}
			items[i].Score *= 0.94
		}
		out = append(out, items...)
	}
	if k.Clipboard != nil {
		items := k.Clipboard.Search(ctx, req)
		if empty && len(items) > 15 {
			items = items[:15]
		}
		for i := range items {
			items[i].SourceLabel = "剪贴板"
			if items[i].Pinned {
				items[i].Score = min(items[i].Score, 1.05)
			} else {
				items[i].Score *= 0.85
			}
		}
		out = append(out, items...)
	}
	return out
}
