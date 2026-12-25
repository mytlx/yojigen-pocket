package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestStore(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(filepath.Dir(dir), "outside.md")
	s := &Store{Dir: filepath.Join(dir, "notes"), Exts: []string{".md"}}

	p, err := s.CreateFile("", "2026-11-14 笔记.md", "# 你好")
	if err != nil || p != "2026-11-14 笔记.md" {
		t.Fatalf("新建：%q %v", p, err)
	}
	p2, _ := s.CreateFile("", "2026-11-14 笔记.md", "")
	p3, _ := s.CreateFile("", "2026-11-14 笔记.md", "")
	if p2 != "2026-11-14 笔记 2.md" || p3 != "2026-11-14 笔记 3.md" {
		t.Fatalf("重名应该自动加序号：%q %q", p2, p3)
	}
	folder, err := s.CreateFolder("", "工作")
	if err != nil || folder != "工作" {
		t.Fatalf("新建文件夹：%q %v", folder, err)
	}
	moved, err := s.Move(p2, folder)
	if err != nil || moved != "工作/2026-11-14 笔记 2.md" {
		t.Fatalf("移动：%q %v", moved, err)
	}
	renamed, err := s.Rename(moved, "周报.md")
	if err != nil || renamed != "工作/周报.md" {
		t.Fatalf("改名：%q %v", renamed, err)
	}
	if err := s.Write(renamed, "正文"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Read(renamed); got != "正文" {
		t.Fatalf("读回来不对：%q", got)
	}
	if _, err := s.Rename(renamed, "../逃出去.md"); err == nil {
		t.Fatal("名字里带路径应该被拒绝")
	}
	if _, err := s.Rename(p, "2026-11-14 笔记 3.md"); err == nil {
		t.Fatal("改成已有的名字应该报错，不能覆盖")
	}
	if _, err := s.Rename(p, "换类型.exe"); err == nil {
		t.Fatal("不允许的扩展名应该被拒绝")
	}
	if _, err := s.Move(folder, folder); err == nil {
		t.Fatal("文件夹不能移到自己里面")
	}

	// 路径再怎么写也出不了这个目录。
	for _, bad := range []string{"../outside.md", "工作/../../outside.md", "/etc/passwd", `..\outside.md`} {
		_ = s.Write(bad, "x")
		if _, err := os.Stat(outside); err == nil {
			t.Fatalf("写到了目录外面：%q", bad)
		}
	}
	if _, err := s.Read("/etc/hosts"); err == nil {
		t.Fatal("读到了目录外面的文件")
	}

	_ = os.WriteFile(filepath.Join(s.Dir, "别的.txt"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(s.Dir, ".隐藏.md"), []byte("x"), 0o644)
	tree, err := s.Tree()
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 3 || !tree[0].IsDir || tree[0].Name != "工作" || len(tree[0].Children) != 1 || tree[0].Children[0].Path != "工作/周报.md" {
		t.Fatalf("目录树不对（文件夹在前、只列 .md、不列隐藏文件）：%+v", tree)
	}
	abs, err := s.Abs(renamed)
	if err != nil || abs != filepath.Join(s.Dir, "工作", "周报.md") {
		t.Fatalf("绝对路径：%q %v", abs, err)
	}
	if err := s.Remove(folder); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(renamed); err == nil {
		t.Fatal("删掉的文件不该还读得到")
	}

	// 二进制图片写入：自动建目录、重名加序号、越界拒绝
	imgPath, err := s.CreateBinary("img", "shot.png", []byte{0x89, 0x50, 0x4e, 0x47})
	if err != nil || imgPath != "img/shot.png" {
		t.Fatalf("CreateBinary 1: %q %v", imgPath, err)
	}
	imgPath2, err := s.CreateBinary("img", "shot.png", []byte{0x89, 0x50, 0x4e, 0x47})
	if err != nil || imgPath2 != "img/shot 2.png" {
		t.Fatalf("CreateBinary 2: %q %v", imgPath2, err)
	}
	if _, err := s.CreateBinary("../escape", "shot.png", []byte{1}); err == nil {
		t.Fatal("越界目录写入应该被拒绝")
	}
}

func TestNaturalSort(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: filepath.Join(dir, "notes"), Exts: []string{".md"}}
	for _, name := range []string{"2026-11-16 笔记 10.md", "2026-11-16 笔记 3.md", "2026-11-16 笔记.md", "笔记20.md", "笔记3.md", "笔记10.md", "笔记1.md", "笔记2.md", "笔记03.md", "a20b.md", "a3b.md"} {
		if _, err := s.CreateFile("", name, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, folder := range []string{"第10章", "第2章", "第1章"} {
		if _, err := s.CreateFolder("", folder); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := s.Tree()
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(tree))
	for i, n := range tree {
		got[i] = n.Name
	}
	want := []string{"第1章", "第2章", "第10章", "2026-11-16 笔记.md", "2026-11-16 笔记 3.md", "2026-11-16 笔记 10.md", "a3b.md", "a20b.md", "笔记1.md", "笔记2.md", "笔记3.md", "笔记03.md", "笔记10.md", "笔记20.md"}
	if len(got) != len(want) {
		t.Fatalf("数量不对: got=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("自然排序不对:\n got=%v\nwant=%v", got, want)
		}
	}
}

// 保存用的临时文件每次都不一样：目录里原有的同名文件不受影响，两个窗口同时保存同一篇也不会失败。
func TestWriteUsesPrivateTempFile(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	backup := filepath.Join(s.Dir, "note.md.tmp~")
	if err := os.WriteFile(backup, []byte("backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Write("note.md", "new"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(backup); err != nil || string(b) != "backup" {
		t.Fatalf("目录里原有的文件被动了：%q %v", b, err)
	}

	a, b := strings.Repeat("A", 1<<20), strings.Repeat("B", 1<<20)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for _, body := range []string{a, b} {
		wg.Go(func() {
			for range 10 {
				if err := s.Write("note.md", body); err != nil {
					errs <- err
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("同时保存失败：%v", err)
	}
	got, err := s.Read("note.md")
	if err != nil || (got != a && got != b) {
		t.Fatalf("最后的内容应是其中一份完整的：len=%d %v", len(got), err)
	}
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp~") && e.Name() != "note.md.tmp~" {
			t.Errorf("留下了临时文件：%s", e.Name())
		}
	}
	if _, err := s.CreateBinary("", "pic.png", []byte("png")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFile("", "huge.md", strings.Repeat("a", maxFileSize+1)); err == nil {
		t.Fatal("CreateFile should reject content larger than maxFileSize")
	}
}
