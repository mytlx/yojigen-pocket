package providers

import (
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
