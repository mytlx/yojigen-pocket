// Package seed 在第一次启动时写入示例脚本、文本片段和主题文件（只写一次：用户删掉之后不会再冒出来），
// 并提供「新建扩展」用的模板。
package seed

import (
	"embed"
	"encoding/json"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed all:files
var files embed.FS

//go:embed template/extension
var extensionTemplate embed.FS

// Install 把示例文件写入用户目录，已存在的文件不覆盖。
func Install(home string) error {
	dirs := []string{"files/common"}
	switch runtime.GOOS {
	case "darwin":
		dirs = append(dirs, "files/darwin")
	case "windows":
		dirs = append(dirs, "files/windows")
	}
	for _, root := range dirs {
		err := fs.WalkDir(files, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			target := filepath.Join(home, rel)
			if _, err := os.Stat(target); err == nil {
				return nil
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			data, err := files.ReadFile(p)
			if err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if strings.HasPrefix(filepath.ToSlash(rel), "commands/") {
				mode = 0o755 // 脚本要能直接执行
			}
			return os.WriteFile(target, data, mode)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ScaffoldExtension 在 dir 下按模板生成一个最小的扩展：一个 plugin.json 加一个网页。
// 模板里的 {{id}} 和 {{name}} 换成给定的值。dir 已经存在时报错，不覆盖任何东西。
func ScaffoldExtension(dir, id, name string) error {
	if _, err := os.Stat(dir); err == nil {
		return fs.ErrExist
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	jsonName, _ := json.Marshal(name) // 名字里可能有引号：按 JSON 字符串转义后去掉两边的引号
	return fs.WalkDir(extensionTemplate, "template/extension", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := extensionTemplate.ReadFile(p)
		if err != nil {
			return err
		}
		text := strings.ReplaceAll(string(data), "{{id}}", id)
		if strings.HasSuffix(p, ".json") {
			text = strings.ReplaceAll(text, "{{name}}", string(jsonName[1:len(jsonName)-1]))
		} else {
			text = strings.ReplaceAll(text, "{{name}}", html.EscapeString(name))
		}
		return os.WriteFile(filepath.Join(dir, filepath.Base(p)), []byte(text), 0o644)
	})
}
