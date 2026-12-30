package sticky

import (
	"path/filepath"
	"testing"
)

func TestNormalizeColor(t *testing.T) {
	cases := map[string]string{
		"":        "yellow",
		"YELLOW":  "yellow",
		"glass":   "glass",
		"#AABBCC": "#aabbcc",
		"#123456": "#123456",
		"#xyz":    "yellow",
		"red":     "yellow",
	}
	for in, want := range cases {
		if got := NormalizeColor(in); got != want {
			t.Errorf("NormalizeColor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTitleOf(t *testing.T) {
	if got := TitleOf(""); got != "空白便利贴" {
		t.Errorf("empty title = %q", got)
	}
	if got := TitleOf("\n  - [ ] 买牛奶\n第二行"); got != "买牛奶" {
		t.Errorf("checklist title = %q", got)
	}
}

func TestStorePersistenceAndLifecycle(t *testing.T) {
	p := filepath.Join(t.TempDir(), "stickies.json")
	s := Open(p)

	n1 := s.Create("第一条便签", "#112233", 100, 120, 300, 260)
	if n1.Color != "#112233" || !n1.Open || !n1.AlwaysOnTop {
		t.Fatalf("unexpected created note: %+v", n1)
	}
	n2 := s.Create("   ", "green", 120, 140, 280, 240)

	// 穿透态不应持久化到磁盘
	if _, ok := s.Update(n1.ID, func(n *Note) {
		n.ClickThrough = true
		n.Collapsed = true
		n.Opacity = 0.8
	}); !ok {
		t.Fatal("update failed")
	}

	s2 := Open(p)
	got, ok := s2.Get(n1.ID)
	if !ok {
		t.Fatal("note not persisted across reload")
	}
	if got.ClickThrough {
		t.Fatal("clickThrough must be reset to false on startup")
	}
	if !got.Collapsed || got.Opacity != 0.8 || got.Color != "#112233" {
		t.Fatalf("unexpected reloaded fields: %+v", got)
	}

	// 空便签归档时直接删除；有内容便签归档后保留
	archived, ok := s2.Archive(n2.ID)
	if !ok || archived {
		t.Fatalf("empty note should be deleted on archive: archived=%v ok=%v", archived, ok)
	}
	if _, ok := s2.Get(n2.ID); ok {
		t.Fatal("empty note should not exist after archive")
	}
	archived, ok = s2.Archive(n1.ID)
	if !ok || !archived {
		t.Fatalf("non-empty note should be archived: archived=%v ok=%v", archived, ok)
	}
	got, ok = s2.Get(n1.ID)
	if !ok || got.Open {
		t.Fatalf("archived note should remain with Open=false: ok=%v %+v", ok, got)
	}

	// 重新打开与永久删除
	if got, ok = s2.SetOpen(n1.ID, true); !ok || !got.Open {
		t.Fatalf("SetOpen(true) failed: ok=%v %+v", ok, got)
	}
	if !s2.Delete(n1.ID) {
		t.Fatal("Delete failed")
	}
	if len(s2.List()) != 0 {
		t.Fatalf("expected empty store, got %d", len(s2.List()))
	}
}
