package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseLogTags(t *testing.T) {
	cases := []struct{ in, level, source, text string }{
		{"启动", levelInfo, "", "启动"},
		{"[ERROR] 网络异常", levelError, "", "网络异常"},
		{"[WARN] [hotkey] 被占用", levelWarn, "hotkey", "被占用"},
		{"[DEBUG] [ext:sql-toolkit] 连接", levelDebug, "ext:sql-toolkit", "连接"},
		{"[not a tag with spaces] 正文", levelInfo, "", "[not a tag with spaces] 正文"},
		{"goroutine panic: boom", levelError, "", "goroutine panic: boom"},
	}
	for _, c := range cases {
		level, source, text := parseLogTags(c.in, "")
		if level != c.level || source != c.source || text != c.text {
			t.Errorf("parseLogTags(%q) = %q %q %q", c.in, level, source, text)
		}
	}
}

func TestParseLogTextReadsOldAndNewFormats(t *testing.T) {
	text := "2026/11/18 10:00:00 启动版本 0.2.1\n" +
		"2026/11/18 10:00:01 [ERROR] 网络异常\n原因详情\n" +
		"2026/11/18 10:00:02 读取应用列表失败：权限不足\n" +
		"2026/12/09 08:30:00.250 [WARN] [hotkey] 快捷键没有生效\n"
	got := parseLogText(text)
	if len(got) != 4 {
		t.Fatalf("got %d entries: %+v", len(got), got)
	}
	if got[1].Level != levelError || got[1].Message != "网络异常\n原因详情" {
		t.Errorf("multi-line error: %+v", got[1])
	}
	if got[2].Level != levelError {
		t.Errorf("old failure without level should be error: %+v", got[2])
	}
	if got[3].Level != levelWarn || got[3].Source != "hotkey" || got[3].Time%1000 != 250 {
		t.Errorf("new format: %+v", got[3])
	}
}

func TestLoggerFeedAndEpoch(t *testing.T) {
	l := newAppLogger(io.Discard)
	l.add(levelInfo, "app", "一")
	l.add(levelDebug, "app", "调试信息默认不记")
	l.add(levelError, "app", "二")
	all, epoch, reset := l.since("", 0)
	if !reset || len(all) != 2 {
		t.Fatalf("first read: reset=%v %+v", reset, all)
	}
	l.add(levelWarn, "hotkey", "三")
	next, epoch2, reset := l.since(epoch, all[len(all)-1].Seq)
	if reset || epoch2 != epoch || len(next) != 1 || next[0].Message != "三" {
		t.Fatalf("incremental read: reset=%v %+v", reset, next)
	}
	l.debug.Store(true)
	l.add(levelDebug, "app", "现在记了")
	if got, _, _ := l.since(epoch, next[0].Seq); len(got) != 1 {
		t.Fatalf("debug entry missing: %+v", got)
	}
}

func TestLoggerRingDropsOldestAndResetsStaleCursor(t *testing.T) {
	l := newAppLogger(io.Discard)
	l.add(levelInfo, "", "最早的一条")
	_, epoch, _ := l.since("", 0)
	for i := range logRingSize + logRingSize/4 {
		l.add(levelInfo, "", fmt.Sprint(i))
	}
	got, _, reset := l.since(epoch, 1)
	if !reset {
		t.Fatal("cursor older than the ring should reset")
	}
	if len(got) > logRingSize+logRingSize/8 || got[0].Message == "最早的一条" {
		t.Fatalf("ring not trimmed: %d entries, first %q", len(got), got[0].Message)
	}
}

func TestLoggerFileRotationSeedAndClear(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	old := "2026/11/18 10:00:00 [ERROR] 上次的错误\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	l := newAppLogger(io.Discard)
	l.add(levelInfo, "app", "seed 之前就有的")
	l.seed(path)
	entries := l.snapshot()
	if len(entries) != 2 || !entries[0].Prior || entries[0].Message != "上次的错误" || entries[1].Prior {
		t.Fatalf("seed: %+v", entries)
	}

	l.configure(path, true, false)
	big := strings.Repeat("x", 64<<10)
	for range logFileLimit/len(big)*3 + 2 {
		l.add(levelInfo, "", big)
	}
	for _, p := range []string{path, path + ".1", path + ".2"} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if st.Size() > logFileLimit+int64(len(big))+128 {
			t.Fatalf("%s too large: %d", p, st.Size())
		}
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Fatal("keeps more archives than logArchives")
	}

	_, epoch, _ := l.since("", 0)
	if err := l.clear(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Fatal("archive remains after clear")
	}
	l.add(levelInfo, "", "清空之后")
	got, _, reset := l.since(epoch, 0)
	if !reset || len(got) != 1 {
		t.Fatalf("after clear: reset=%v %+v", reset, got)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasSuffix(string(data), "] 清空之后\n") || strings.Count(string(data), "\n") != 1 {
		t.Fatalf("file after clear: %q", data)
	}
	l.configure(path, false, false)
}

func TestLogFilter(t *testing.T) {
	e := LogEntry{Level: levelWarn, Source: "hotkey", Message: "Alt+Space 被占用"}
	for _, c := range []struct {
		f    LogFilter
		want bool
	}{
		{LogFilter{}, true},
		{LogFilter{Level: levelWarn}, true},
		{LogFilter{Level: levelError}, false},
		{LogFilter{Source: "hotkey", Query: "alt+space"}, true},
		{LogFilter{Query: "HOTKEY"}, true},
		{LogFilter{Query: "翻译"}, false},
	} {
		if got := c.f.match(e); got != c.want {
			t.Errorf("%+v.match = %v", c.f, got)
		}
	}
}
