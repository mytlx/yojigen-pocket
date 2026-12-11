package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// Program 是在这台电脑上找到的一个程序。
type Program struct {
	Name string
	Path string
}

// programSpec 描述去哪找一个程序：在每个 base 下面试 rel 里的相对路径，rel 可以带 * 通配。
type programSpec struct {
	name string
	rel  []string
}

// findPrograms 按 specs 的顺序找，找到的每个路径只列一次。name 为空时用所在目录的名字
// （JetBrains 的目录名带版本号，比如 IntelliJ IDEA 2024.3）。
func findPrograms(bases []string, specs []programSpec) []Program {
	var out []Program
	seen := map[string]bool{}
	for _, s := range specs {
		for _, base := range bases {
			if base == "" {
				continue
			}
			for _, rel := range s.rel {
				matches, _ := filepath.Glob(filepath.Join(base, rel))
				for _, p := range matches {
					key := strings.ToLower(p)
					if seen[key] {
						continue
					}
					if _, err := os.Stat(p); err != nil {
						continue
					}
					seen[key] = true
					name := s.name
					if name == "" {
						name = programDirName(p)
					}
					out = append(out, Program{Name: name, Path: p})
				}
			}
		}
	}
	return out
}

// programDirName 从 …/IntelliJ IDEA 2024.3/bin/idea64.exe 取出 IntelliJ IDEA 2024.3。
func programDirName(p string) string {
	dir := filepath.Dir(p)
	if strings.EqualFold(filepath.Base(dir), "bin") {
		dir = filepath.Dir(dir)
	}
	return filepath.Base(dir)
}
