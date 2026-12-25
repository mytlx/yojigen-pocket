package providers

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/match"
	"yojigen-pocket/internal/store"
)

type stubHost struct {
	copied string
}

func (s *stubHost) OpenTarget(string) error       { return nil }
func (s *stubHost) Reveal(string)                 {}
func (s *stubHost) CopyText(t string)             { s.copied = t }
func (s *stubHost) CopyImageFile(string) error    { return nil }
func (s *stubHost) CopyFiles([]string) error      { return nil }
func (s *stubHost) ReadClipboardText() string     { return "" }
func (s *stubHost) PasteToFront() error           { return nil }
func (s *stubHost) TypeToFront(string) error      { return nil }
func (s *stubHost) Notify(string, string)         {}
func (s *stubHost) HidePanel()                    {}
func (s *stubHost) EditFile(string) error         { return nil }
func (s *stubHost) OpenSettings(string, string)   {}
func (s *stubHost) SetItemEnabled(string, bool) error { return nil }

func TestPluginBackendSearchPrefixAndAction(t *testing.T) {
	dir := t.TempDir()
	plugDir := filepath.Join(dir, "radar")
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"id": "radar",
		"name": "雷达",
		"api": 4,
		"permissions": { "search": true },
		"backend": { "command": ["echo"] },
		"search": [
			{ "id": "ports", "title": "监听端口", "mode": "backend", "prefixes": ["port"] }
		]
	}`
	if err := os.WriteFile(filepath.Join(plugDir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	plugins := &Plugins{Dir: dir, URL: func(id, p string) string { return "" }}
	plugins.Reload()

	var calledMethod string
	var calledParams []any
	pbs := &PluginBackendSearch{
		Plugins: plugins,
		CallSearch: func(_ context.Context, plugID, method string, params []any) (any, error) {
			if plugID != "radar" || method != "search" {
				t.Fatalf("unexpected search call: %s %s", plugID, method)
			}
			return map[string]any{
				"items": []map[string]any{
					{
						"id":       "3000",
						"title":    ":3000 node",
						"subtitle": "PID 1234",
						"actions": []map[string]any{
							{
								"type":     "backend",
								"title":    "结束进程",
								"method":   "action",
								"params":   []any{"kill", 1234},
								"keepOpen": true,
							},
						},
					},
				},
			}, nil
		},
		CallAction: func(_ context.Context, plugID, method string, params []any) (any, error) {
			calledMethod = method
			calledParams = params
			return map[string]any{"toast": "已结束", "copy": "1234", "refresh": true}, nil
		},
	}

	// 普通关键词不触发 backend（global 默认 false）
	if got := pbs.Search(context.Background(), &core.Request{Text: "hello", First: "hello", Query: match.NewQuery("hello")}); len(got) != 0 {
		t.Fatalf("expected no results for non-prefix global query, got %d", len(got))
	}

	// 前缀匹配触发
	req := &core.Request{Text: "port 3000", First: "port", Rest: "3000", Query: match.NewQuery("port 3000")}
	items := pbs.Search(context.Background(), req)
	if len(items) != 1 || items[0].Title != ":3000 node" || !items[0].Exact {
		t.Fatalf("unexpected backend search items: %+v", items)
	}

	// 通过 Engine 执行自定义 backend 动作，验证 toast / copy / refresh
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore := store.NewConfigStore(cfgPath)
	usage := store.NewUsage(filepath.Join(t.TempDir(), "usage.json"))
	h := &stubHost{}
	eng := core.NewEngine(h, cfgStore, usage, plugins, pbs)
	var batchItems []core.Item
	if err := eng.Query(context.Background(), core.QueryRequest{Text: "port 3000"}, func(b core.Batch) error {
		batchItems = b.Items
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(batchItems) == 0 || batchItems[0].ID != items[0].ID {
		t.Fatalf("expected backend item registered in engine, got %+v", batchItems)
	}
	var events []core.ExecEvent
	if err := eng.Execute(context.Background(), core.ExecRequest{Item: batchItems[0].ID, Action: 0}, func(ev core.ExecEvent) {
		events = append(events, ev)
	}); err != nil {
		t.Fatal(err)
	}
	if calledMethod != "action" || len(calledParams) != 2 || calledParams[0] != "kill" {
		t.Fatalf("unexpected action RPC call: method=%q params=%v", calledMethod, calledParams)
	}
	if h.copied != "1234" {
		t.Fatalf("expected copied '1234', got %q", h.copied)
	}
	var sawToast, sawRefresh bool
	for _, ev := range events {
		if ev.Kind == "toast" && ev.Text == "已结束" {
			sawToast = true
		}
		if ev.Kind == "refresh" {
			sawRefresh = true
		}
	}
	if !sawToast || !sawRefresh {
		t.Fatalf("expected toast and refresh events, got %+v", events)
	}
}
