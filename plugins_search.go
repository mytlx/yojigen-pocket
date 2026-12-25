package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strconv"
	"time"

	"yojigen-pocket/internal/pluginsearch"
	"yojigen-pocket/internal/providers"
)

func (a *App) startPluginSearch() {
	a.pluginSearch = &pluginsearch.Store{
		Dir: filepath.Join(a.paths.Data, "plugins"),
	}
	a.pluginSearch.Load()
}

// openPluginTool 打开指定扩展工具并带上 args；若已分离在独立窗口则直接激活它。
func (a *App) openPluginTool(pluginID, toolID string, args map[string]string) error {
	v, ok := a.plugins.ViewOf(pluginID, toolID)
	if !ok {
		return errors.New("找不到这个扩展工具，或扩展已被停用")
	}
	view := *v
	merged := map[string]string{}
	maps.Copy(merged, view.Args)
	maps.Copy(merged, args)
	// 带上时间戳：连续两次从搜索打开同一项时参数也不同，已打开的页面会再次收到 onEnter。
	merged["_ts"] = strconv.FormatInt(time.Now().UnixMilli(), 10)
	view.Args = merged
	if a.detachedOpen(detachRequestFor(&view).key()) {
		if _, err := a.detach(detachRequestFor(&view)); err == nil {
			return nil
		}
	}
	a.showPanelWithView(&view)
	return nil
}

func validateIndexScope(m providers.Manifest, scope string) error {
	if scope == "" {
		return errors.New("缺少搜索作用域 ID")
	}
	for _, sp := range m.Search {
		if sp.ID == scope && sp.EffectiveMode() == "index" {
			return nil
		}
	}
	return fmt.Errorf("plugin.json 未声明 index 模式的搜索作用域「%s」", scope)
}

func decodeDocs(rawArg any) ([]pluginsearch.Doc, error) {
	if rawArg == nil {
		return nil, nil
	}
	raw, err := json.Marshal(rawArg)
	if err != nil {
		return nil, err
	}
	var docs []pluginsearch.Doc
	if err := json.Unmarshal(raw, &docs); err != nil {
		return nil, errors.New("搜索索引格式不对：需要 [{ id, title, subtitle?, keywords?, body?, tool?, args?, preview?, actions?, updatedAt? }]")
	}
	return docs, nil
}

func decodeStrings(rawArg any) ([]string, error) {
	if rawArg == nil {
		return nil, nil
	}
	raw, err := json.Marshal(rawArg)
	if err != nil {
		return nil, err
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, errors.New("需要字符串数组")
	}
	return list, nil
}

// searchCall 处理 pocket.search.*。
func (h *pluginHost) searchCall(m providers.Manifest, id, tool, name string, args callArgs) (any, error) {
	if !m.Permissions.Search {
		return nil, errPermission
	}
	if h.a.pluginSearch == nil {
		return nil, errors.New("搜索索引服务尚未初始化")
	}
	scope := args.str(0)
	if scope == "" {
		scope = tool
	}
	if err := validateIndexScope(m, scope); err != nil {
		return nil, err
	}
	switch name {
	case "replace":
		docs, err := decodeDocs(argAt(args, 1))
		if err != nil {
			return nil, err
		}
		return nil, h.a.pluginSearch.Replace(id, scope, docs)
	case "upsert":
		docs, err := decodeDocs(argAt(args, 1))
		if err != nil {
			return nil, err
		}
		return nil, h.a.pluginSearch.Upsert(id, scope, docs)
	case "remove":
		ids, err := decodeStrings(argAt(args, 1))
		if err != nil {
			return nil, err
		}
		return nil, h.a.pluginSearch.Remove(id, scope, ids)
	case "clear":
		return nil, h.a.pluginSearch.Clear(id, scope)
	}
	return nil, fmt.Errorf("不支持的调用：search.%s", name)
}

func argAt(args callArgs, i int) any {
	if i < len(args) {
		return args[i]
	}
	return nil
}
