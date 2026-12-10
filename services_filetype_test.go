package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestWithExt(t *testing.T) {
	for _, c := range [][3]string{
		{"照片.jpg", "png", "照片.png"},
		{"照片", "png", "照片.png"},
		{"报告 v1.2", "docx", "报告 v1.2.docx"},
		{"合同.最终版", "pdf", "合同.最终版.pdf"},
		{"a.mp3", "tar.gz", "a.tar.gz"},
		{".hidden", "png", ".hidden.png"},
		{"a.", "png", "a.png"},
		{"a.7zip", "7z", "a.7z"},
	} {
		if got := withExt(c[0], c[1]); got != c[2] {
			t.Errorf("%s 改成 %s：得到 %s，应为 %s", c[0], c[1], got, c[2])
		}
	}
}

func TestFileTypesRename(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	s := &FileTypes{}
	gif := write("a.jpg", "GIF89a\x01\x00\x01\x00\x00\x00\x00;")
	write("b.txt", "文字\n")
	write(".hidden", "x")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}

	// 拖进来一个文件夹：里面的文件，不含隐藏的和下一层的；重复的只算一次
	got := s.Analyze(context.Background(), []string{dir, gif, filepath.Join(dir, "没有")})
	if len(got.Files) != 3 || got.Files[0].Report.Suggest != "gif" || got.Files[1].Report.Verdict != "ok" || got.Files[2].Error != "文件不在了" {
		t.Fatalf("%+v", got)
	}

	to, err := s.Rename(gif, "gif")
	if err != nil || filepath.Base(to) != "a.gif" {
		t.Fatalf("%s %v", to, err)
	}
	if err := s.Restore(to, gif); err != nil {
		t.Fatal(err)
	}
	write("a.gif", "别的文件")
	if _, err := s.Rename(gif, "gif"); err == nil {
		t.Error("不能覆盖已有的文件")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.gif")); string(b) != "别的文件" {
		t.Error("已有的文件被动了")
	}
	for _, bad := range []string{"", "../x", "a/b", "PNG"} {
		if _, err := s.Rename(gif, bad); err == nil {
			t.Errorf("扩展名 %q 应该拒绝", bad)
		}
	}
	if err := s.Restore(gif, filepath.Join(dir, "sub", "a.jpg")); err == nil {
		t.Error("改回去不能换文件夹")
	}
}
