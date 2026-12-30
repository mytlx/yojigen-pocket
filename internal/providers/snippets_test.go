package providers

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestExtractSnippetFields(t *testing.T) {
	body := "你好 {input:收件人}，关于 {input:主题=周报}，再次感谢 {input:收件人}。"
	fields := ExtractSnippetFields(body)
	if len(fields) != 2 {
		t.Fatalf("expected 2 unique fields, got %d: %+v", len(fields), fields)
	}
	if fields[0].Name != "收件人" || fields[0].Optional {
		t.Errorf("unexpected field 0: %+v", fields[0])
	}
	if fields[1].Name != "主题" || fields[1].Default != "周报" || !fields[1].Optional {
		t.Errorf("unexpected field 1: %+v", fields[1])
	}
}

func TestExpandTemplateWith(t *testing.T) {
	now := time.Date(2026, 12, 25, 16, 5, 9, 0, time.Local)
	body := "[{date:YYYY/MM/DD} {time:HH:mm:ss}] 你好 {input:收件人}，{input:主题=周报}：{cursor}，谢谢！\r\n祝好"
	got, back := expandTemplateAt(body, "CLIP", map[string]string{"收件人": "小明"}, now)
	want := "[2026/12/25 16:05:09] 你好 小明，周报：，谢谢！\r\n祝好"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// "，谢谢！\n祝好" => 7 个 rune
	if back != 7 {
		t.Errorf("expected cursorBack=7, got %d", back)
	}

	got2, back2 := expandTemplateAt("a{cursor}b{cursor}c", "", nil, now)
	if got2 != "abc" || back2 != 2 {
		t.Errorf("multiple cursor markers: got (%q, %d), want (\"abc\", 2)", got2, back2)
	}
}

func TestSanitizeGroup(t *testing.T) {
	cases := map[string]string{
		"":              "",
		"SQL":           "SQL",
		"SQL/慢查询":       "SQL/慢查询",
		`..\etc\passwd`: "etc/passwd",
		"/.hidden/a":    "hidden/a",
		"a / .. / b":    "a/b",
	}
	for in, want := range cases {
		if got := sanitizeGroup(in); got != want {
			t.Errorf("sanitizeGroup(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSnippetsGroupsFilterSaveDelete(t *testing.T) {
	dir := t.TempDir()
	s := &Snippets{Dir: dir}
	idRoot, err := s.SaveInGroup("", "", "问候", "你好，很高兴认识你")
	if err != nil || idRoot != "问候" {
		t.Fatalf("save root failed: id=%q err=%v", idRoot, err)
	}
	idSQL, err := s.SaveInGroup("", "SQL", "慢查询", "SELECT * FROM {input:表名=orders} WHERE {cursor}")
	if err != nil || idSQL != "SQL/慢查询" {
		t.Fatalf("save grouped failed: id=%q err=%v", idSQL, err)
	}
	// 同名在不同分组允许
	if _, err := s.SaveInGroup("", "SQL", "问候", "SELECT 'hi'"); err != nil {
		t.Fatalf("same name in another group should succeed: %v", err)
	}
	// 同分组大小写重名应拒绝
	if _, err := s.SaveInGroup("", "sql", "慢查询", "dup"); err == nil {
		t.Fatalf("case-insensitive duplicate in same group should fail")
	}

	if groups := s.Groups(); !slices.Equal(groups, []string{"SQL"}) {
		t.Fatalf("Groups() = %v, want [SQL]", groups)
	}
	got, ok := s.Get("SQL/慢查询")
	if !ok || !got.HasFields || !got.HasCursor || got.Group != "SQL" {
		t.Fatalf("unexpected snippet metadata: ok=%v %+v", ok, got)
	}

	// 按正文关键词搜索
	if hits := s.Filter("orders", ""); len(hits) != 1 || hits[0].ID != "SQL/慢查询" {
		t.Fatalf("body search failed: %+v", hits)
	}
	// 按分组过滤
	if hits := s.Filter("", "SQL"); len(hits) != 2 {
		t.Fatalf("group filter expected 2 items, got %d", len(hits))
	}

	// 移动分组并清理空目录
	movedID, err := s.SaveInGroup("SQL/慢查询", "数据库", "查询模板", "SELECT 1")
	if err != nil || movedID != "数据库/查询模板" {
		t.Fatalf("move group failed: id=%q err=%v", movedID, err)
	}
	if err := s.Delete("SQL/问候"); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "SQL")); !os.IsNotExist(err) {
		t.Fatalf("empty SQL directory should have been removed, err=%v", err)
	}
	if groups := s.Groups(); !slices.Equal(groups, []string{"数据库"}) {
		t.Fatalf("Groups() after move/delete = %v, want [数据库]", groups)
	}
}
