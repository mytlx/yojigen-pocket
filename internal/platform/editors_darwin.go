package platform

import (
	"os"
	"path/filepath"
)

// 常见的图形界面编辑器。终端里的 vim、nvim 打不开窗口，不列。
var darwinEditors = []string{
	"Visual Studio Code", "Visual Studio Code - Insiders", "Cursor", "Windsurf", "Trae", "Kiro", "Antigravity", "Zed",
	"Sublime Text", "Nova", "BBEdit", "CotEditor", "TextMate",
	"IntelliJ IDEA", "IntelliJ IDEA Ultimate", "IntelliJ IDEA CE", "IntelliJ IDEA Community Edition",
	"WebStorm", "GoLand", "PyCharm", "PyCharm Professional Edition", "PyCharm CE", "PyCharm Community Edition",
	"CLion", "PhpStorm", "RubyMine", "Rider", "DataGrip", "Fleet", "Android Studio", "Xcode", "TextEdit",
}

// FindEditors 找装了的编辑器：/Applications、~/Applications（JetBrains Toolbox 装在这里）和系统自带的。
func FindEditors() []Program {
	home, _ := os.UserHomeDir()
	bases := []string{"/Applications", filepath.Join(home, "Applications"), "/System/Applications"}
	var specs []programSpec
	for _, name := range darwinEditors {
		specs = append(specs, programSpec{name: name, rel: []string{name + ".app"}})
	}
	return findPrograms(bases, specs)
}
