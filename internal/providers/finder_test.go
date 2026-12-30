package providers

import (
	"testing"
	"time"

	"yojigen-pocket/internal/store"
)

func TestFindHelpers(t *testing.T) {
	if got := queryTokens(`报告 "季度 总结" *.pdf`); len(got) != 3 || got[1] != "季度 总结" {
		t.Errorf("拆词：%q", got)
	}
	cases := []struct {
		pattern, name string
		want          bool
	}{
		{"报告", "年度报告.docx", true},
		{"*.PDF", "a.pdf", true},
		{"a?.txt", "ab.txt", true},
		{"a?.txt", "abc.txt", false},
		{"*.pdf", "a.pdf.bak", false},
	}
	for _, c := range cases {
		if got := globMatch(c.pattern, c.name); got != c.want {
			t.Errorf("globMatch(%q, %q) = %v", c.pattern, c.name, got)
		}
	}
	if e := KindExts("image"); len(e) < 8 || KindExts("folder") != nil {
		t.Errorf("类型的扩展名：%v", e)
	}
}

func TestFindPathFragments(t *testing.T) {
	for _, c := range []struct {
		in   string
		frag bool
	}{
		{`AppData\Local\JetBrains`, true},
		{"Library/Application Support", true},
		{`C:\Users`, true},
		{"JetBrains", false},
		{"ext:pdf", false},
		{`path:AppData\Local`, false},
		{"https://example.com", false},
	} {
		if _, ok := pathFragment(c.in); ok != c.frag {
			t.Errorf("pathFragment(%q) = %v", c.in, ok)
		}
	}

	full := `C:\Users\me\AppData\Local\JetBrains\IntelliJIdea2025.2\log\idea.log`
	for _, c := range []struct {
		frag string
		want bool
	}{
		{`AppData\Local\JetBrains`, true},
		{"appdata/local/jetbrains", true}, // 大小写和分隔符都不管
		{`Local\JetBrains\*\log`, true},   // * 能跨过文件夹
		{`JetBrains\Intelli?Idea`, true},
		{`AppData\Roaming\JetBrains`, false},
		{`Local\*.txt`, false},
	} {
		if got := pathMatch(c.frag, full); got != c.want {
			t.Errorf("pathMatch(%q) = %v", c.frag, got)
		}
	}

	if got := lastSegment(`AppData\Local\JetBrains\`); got != "JetBrains" {
		t.Errorf("lastSegment = %q", got)
	}
	if got := lastSegment("/"); got != "" {
		t.Errorf("lastSegment(/) = %q", got)
	}

	got := everythingTerms(`idea AppData/Local/JetBrains "Program Files\JetBrains" JetBrains\*.xml ext:log`)
	want := []string{"idea", `path:AppData\Local\JetBrains`, `path:*Program?Files\JetBrains*`, `path:*JetBrains\*.xml`, "ext:log"}
	if len(got) != len(want) {
		t.Fatalf("everythingTerms = %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("everythingTerms[%d] = %q，应为 %q", i, got[i], want[i])
		}
	}
}

func TestFindIndexMatchesPath(t *testing.T) {
	f := &Files{}
	f.index = []string{
		"/home/me/AppData/Local/JetBrains",
		"/home/me/AppData/Local/JetBrains/idea.log",
		"/home/me/AppData/Roaming/JetBrains/options.xml",
		"/home/me/JetBrains-notes.md",
	}
	f.indexed = time.Now()
	got := f.findIndex(FindRequest{Query: `AppData\Local\JetBrains`, Limit: 10}, &store.Config{})
	if len(got) != 2 || got[0] != f.index[0] || got[1] != f.index[1] {
		t.Errorf("按路径片段找：%q", got)
	}
	// 路径片段和普通的词一起用：普通的词仍然只看文件名。
	got = f.findIndex(FindRequest{Query: "AppData/Local log", Limit: 10}, &store.Config{})
	if len(got) != 1 || got[0] != f.index[1] {
		t.Errorf("路径片段加文件名：%q", got)
	}
}

func TestFindIncludeAndExcludeDirs(t *testing.T) {
	f := &Files{}
	f.index = []string{
		"/work/proj-a/src/app.ts",
		"/work/proj-a/node_modules/pkg/index.ts",
		"/work/proj-a/dist/app.ts",
		"/work/proj-b/src/main.ts",
		"/work/proj-c/src/other.ts",
	}
	f.indexed = time.Now()

	// 多指定目录 + 按文件夹名与绝对路径双重排除
	got := f.findIndex(FindRequest{
		Query:       "*.ts",
		Dirs:        []string{"/work/proj-a", "/work/proj-b"},
		ExcludeDirs: []string{"node_modules", "/work/proj-a/dist"},
		Limit:       20,
	}, &store.Config{})

	want := []string{"/work/proj-a/src/app.ts", "/work/proj-b/src/main.ts"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("include+exclude = %v, want %v", got, want)
	}

	// 仅指定目录、搜索词为空时列出非排除目录内容
	got = f.findIndex(FindRequest{
		Dirs:        []string{"/work/proj-a"},
		ExcludeDirs: []string{"node_modules"},
		Limit:       20,
	}, &store.Config{})
	if len(got) != 2 || got[0] != "/work/proj-a/src/app.ts" || got[1] != "/work/proj-a/dist/app.ts" {
		t.Fatalf("dirs only with exclude = %v", got)
	}
}
