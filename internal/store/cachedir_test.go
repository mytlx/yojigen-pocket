package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneCache(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	put := func(name string, size int, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		at := now.Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }

	stale := put("stale.png", 100, 40*24*time.Hour)
	oldest := put("oldest.png", 400, 20*24*time.Hour)
	older := put("older.png", 400, 10*24*time.Hour)
	recent := put("recent.png", 400, time.Hour)
	if err := os.Mkdir(filepath.Join(dir, "ql-work"), 0o700); err != nil {
		t.Fatal(err)
	}

	// 30 天没用的删掉；剩下 1200 字节，上限 900：从最久没用的删起，删一个就够。
	n, freed := PruneCache(dir, 30*24*time.Hour, 900)
	if n != 2 || freed != 500 {
		t.Errorf("删了 %d 个、%d 字节，应为 2 个、500 字节", n, freed)
	}
	if exists(stale) || exists(oldest) || !exists(older) || !exists(recent) {
		t.Error("应该删掉最久没用的两个，留下最近用过的")
	}
	if !exists(filepath.Join(dir, "ql-work")) {
		t.Error("子目录不归它管")
	}
	if n, _ := PruneCache(filepath.Join(dir, "missing"), time.Hour, 1); n != 0 {
		t.Error("目录不存在时什么也不做")
	}
}

func TestTouchCache(t *testing.T) {
	p := filepath.Join(t.TempDir(), "icon.png")
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(p, old, old)
	TouchCache(p)
	if info, _ := os.Stat(p); time.Since(info.ModTime()) > time.Minute {
		t.Error("用过之后修改时间应该推到现在")
	}
	// 一天之内用过的不再写磁盘。
	recent := time.Now().Add(-time.Hour)
	_ = os.Chtimes(p, recent, recent)
	TouchCache(p)
	if info, _ := os.Stat(p); !info.ModTime().Equal(recent) && info.ModTime().Sub(recent).Abs() > time.Second {
		t.Error("一天之内用过的不必再推后")
	}
}
