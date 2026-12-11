package platform

import (
	"os"
	"path/filepath"
)

// FindEditors 找装了的编辑器：用户目录下的 Programs（VS Code 等默认装在这里）、Program Files，
// JetBrains 的各个 IDE（版本号在目录名里，用通配找），最后是系统自带的记事本。
func FindEditors() []Program {
	local := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")
	bases := []string{local, os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")}
	specs := []programSpec{
		{"Visual Studio Code", []string{`Microsoft VS Code\Code.exe`}},
		{"Visual Studio Code - Insiders", []string{`Microsoft VS Code Insiders\Code - Insiders.exe`}},
		{"Cursor", []string{`cursor\Cursor.exe`}},
		{"Windsurf", []string{`Windsurf\Windsurf.exe`}},
		{"Trae", []string{`Trae\Trae.exe`}},
		{"Kiro", []string{`Kiro\Kiro.exe`}},
		{"Zed", []string{`Zed\Zed.exe`}},
		{"Sublime Text", []string{`Sublime Text\sublime_text.exe`, `Sublime Text 3\sublime_text.exe`, `Sublime Text 4\sublime_text.exe`}},
		{"Notepad++", []string{`Notepad++\notepad++.exe`}},
		{"", jetbrainsGlobs()},
	}
	out := findPrograms(bases, specs)
	out = append(out, findPrograms([]string{os.Getenv("SystemRoot")}, []programSpec{{"记事本", []string{`System32\notepad.exe`}}})...)
	return out
}

// jetbrainsGlobs 是 JetBrains 各个 IDE 的位置：安装包装在 Program Files\JetBrains\<名字 版本>\bin，
// Toolbox 装在用户目录的 Programs\<名字>\bin。
func jetbrainsGlobs() []string {
	var out []string
	for _, exe := range []string{"idea64", "webstorm64", "goland64", "pycharm64", "clion64", "phpstorm64", "rubymine64", "rider64", "datagrip64", "studio64"} {
		out = append(out, `JetBrains\*\bin\`+exe+`.exe`, `*\bin\`+exe+`.exe`)
	}
	return out
}
