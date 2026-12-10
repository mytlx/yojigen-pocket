package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"yojigen-pocket/internal/fileformat"

	"github.com/egoist/mygo"
)

// FileTypes 是「文件格式分析」的服务。
type FileTypes struct{ a *App }

// maxFormatFiles 是一次最多分析的文件数。
const maxFormatFiles = 300

// FormatResult 是一个文件的分析结果；读不了时只有错误。
type FormatResult struct {
	Path   string             `json:"path"`
	Name   string             `json:"name"`
	Report *fileformat.Report `json:"report"`
	Error  string             `json:"error"`
}

// FormatBatch 是一批文件的分析结果。
type FormatBatch struct {
	Files   []FormatResult `json:"files"`
	Skipped int            `json:"skipped"` // 太多了，没有分析的
}

// Count 是特征库里的格式数。
func (t *FileTypes) Count() int { return fileformat.Count() }

// Pick 让用户选择文件。
func (t *FileTypes) Pick(ctx context.Context) ([]string, error) {
	t.a.blurPaused.Store(true)
	defer t.a.blurPaused.Store(false)
	return mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: "选择要分析的文件", Multiple: true})
}

// Analyze 分析一批文件。文件夹换成它里面的文件，不往更深处走。
func (t *FileTypes) Analyze(ctx context.Context, paths []string) FormatBatch {
	out := FormatBatch{Files: []FormatResult{}}
	seen := map[string]bool{}
	add := func(path string) {
		if seen[path] || ctx.Err() != nil {
			return
		}
		seen[path] = true
		if len(out.Files) >= maxFormatFiles {
			out.Skipped++
			return
		}
		r := FormatResult{Path: path, Name: filepath.Base(path)}
		rep, err := fileformat.Analyze(path)
		if err != nil {
			r.Error = formatError(err)
		}
		r.Report = rep
		out.Files = append(out.Files, r)
	}
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil || !info.IsDir() {
			add(p)
			continue
		}
		list, err := os.ReadDir(p)
		if err != nil {
			add(p)
			continue
		}
		for _, e := range list {
			if e.Type().IsRegular() && !strings.HasPrefix(e.Name(), ".") {
				add(filepath.Join(p, e.Name()))
			}
		}
	}
	return out
}

func formatError(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "文件不在了"
	case errors.Is(err, fs.ErrPermission):
		return "没有权限读这个文件"
	}
	return err.Error()
}

// withExt 换掉文件名里的扩展名；没有扩展名的接在后面。
func withExt(name, ext string) string {
	if old := fileformat.Ext(name); old != "" && "."+old != name {
		name = strings.TrimSuffix(name, "."+old)
	}
	return strings.TrimSuffix(name, ".") + "." + ext
}

// Rename 把文件的扩展名改成 ext，返回新的路径。
func (t *FileTypes) Rename(path, ext string) (string, error) {
	if !regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9]+)?$`).MatchString(ext) {
		return "", errors.New("扩展名不对：" + ext)
	}
	to := filepath.Join(filepath.Dir(path), withExt(filepath.Base(path), ext))
	return to, moveFile(path, to)
}

// Restore 把改过的名字改回去。
func (t *FileTypes) Restore(path, original string) error {
	if filepath.Dir(path) != filepath.Dir(original) {
		return errors.New("只能改回原来的文件夹")
	}
	return moveFile(path, original)
}

// moveFile 改名，不覆盖已有的文件。
func moveFile(from, to string) error {
	src, err := os.Lstat(from)
	if err != nil {
		return errors.New(formatError(err))
	}
	// 不区分大小写的磁盘上，只改大小写时会找到自己。
	if dst, err := os.Lstat(to); err == nil && !os.SameFile(src, dst) {
		return fmt.Errorf("这个文件夹里已经有 %s 了，没有改", filepath.Base(to))
	}
	if err := os.Rename(from, to); err != nil {
		return fmt.Errorf("改不了名字：%s", formatError(err))
	}
	return nil
}
