package pluginsearch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/match"
)

func makeReq(text string, scoped bool) *core.Request {
	return &core.Request{Text: text, Query: match.NewQuery(text), Scoped: scoped}
}

func TestStoreCRUDAndPersistence(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir}
	docs := []Doc{
		{ID: "1", Title: "Go 并发笔记", Keywords: []string{"goroutine"}, Body: "使用 channel 和 select 协调协程", UpdatedAt: 100},
		{ID: "2", Title: "买牛奶", Subtitle: "今天", UpdatedAt: 200},
	}
	if err := s.Replace("editors", "notes", docs); err != nil {
		t.Fatalf("Replace failed: %v", err)
	}
	if err := s.Upsert("editors", "notes", []Doc{
		{ID: "2", Title: "买鲜牛奶", UpdatedAt: 300},
		{ID: "3", Title: "Redis 缓存设计", Body: "穿透 击穿 雪崩", UpdatedAt: 250},
	}); err != nil {
		t.Fatalf("Upsert failed: %v", err)
	}
	if err := s.Remove("editors", "notes", []string{"1"}); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}

	// 重新加载验证持久化
	s2 := &Store{Dir: dir}
	s2.Load()
	hits := s2.Search("editors", "notes", makeReq("", true), true, 10)
	if len(hits) != 2 {
		t.Fatalf("expected 2 docs after reload, got %d", len(hits))
	}
	if hits[0].Doc.ID != "2" || hits[0].Doc.Title != "买鲜牛奶" {
		t.Fatalf("unexpected first hit: %+v", hits[0])
	}

	// 清空作用域 & 移除扩展
	if err := s2.Clear("editors", "notes"); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "editors-index.json")); !os.IsNotExist(err) {
		t.Fatalf("expected index file removed after Clear, err=%v", err)
	}

	if err := s2.Replace("todo", "todo", []Doc{{ID: "t1", Title: "开会"}}); err != nil {
		t.Fatalf("Replace todo failed: %v", err)
	}
	s2.RemovePlugin("todo")
	if _, err := os.Stat(filepath.Join(dir, "todo-index.json")); !os.IsNotExist(err) {
		t.Fatalf("expected todo index file removed, err=%v", err)
	}
}

func TestStoreSearchTitlePinyinAndBodySnippet(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	longPrefix := strings.Repeat("前面是一段很长的介绍文字，", 10)
	err := s.Replace("editors", "notes", []Doc{
		{ID: "n1", Title: "系统架构设计", Body: longPrefix + "这里记录了 Redis 哨兵模式 和 集群部署 方案。" + strings.Repeat("后续补充内容。", 10)},
		{ID: "n2", Title: "周报", Keywords: []string{"weekly"}},
	})
	if err != nil {
		t.Fatalf("Replace failed: %v", err)
	}

	// 拼音匹配标题
	hits := s.Search("editors", "notes", makeReq("xtjg", false), false, 10)
	if len(hits) != 1 || hits[0].Doc.ID != "n1" {
		t.Fatalf("expected pinyin match n1, got %+v", hits)
	}

	// 多词正文匹配并生成摘要
	hits = s.Search("editors", "notes", makeReq("redis 集群", false), false, 10)
	if len(hits) != 1 || hits[0].Doc.ID != "n1" {
		t.Fatalf("expected body multi-term match n1, got %+v", hits)
	}
	if !strings.Contains(hits[0].Snippet, "Redis") || hits[0].Score != 0.55 {
		t.Fatalf("unexpected body snippet/score: %+v", hits[0])
	}

	// 全局空查询不返回
	if empty := s.Search("editors", "notes", makeReq("", false), false, 10); len(empty) != 0 {
		t.Fatalf("expected no results for empty global query, got %d", len(empty))
	}
}

func TestStoreLimit(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	docs := make([]Doc, MaxDocsPerPlugin+1)
	for i := range docs {
		docs[i] = Doc{ID: string(rune(0x4e00 + i)), Title: "item"}
	}
	if err := s.Replace("big", "s", docs); err == nil {
		t.Fatalf("expected error exceeding MaxDocsPerPlugin")
	}
}
