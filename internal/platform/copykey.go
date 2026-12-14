package platform

import (
	"errors"
	"strings"
)

// ErrCopySkipped 表示前台是终端，没有模拟复制：终端里没选中文字时，Ctrl+C 会中断正在运行的程序。
var ErrCopySkipped = errors.New("前台是终端，不模拟复制")

// copyKey 是读选中文字时要模拟的复制键（Windows）。
type copyKey int

const (
	copyCtrlC      copyKey = iota // 一般应用
	copyCtrlInsert                // 自带终端的编辑器：Ctrl+Insert 在编辑区同样是复制，落到终端里也不会中断程序
	copyNone                      // 终端：一个键都不按，只靠 UI Automation 读
)

// 终端窗口的窗口类名（小写）。
var terminalWindowClasses = map[string]bool{
	"consolewindowclass":            true, // 传统控制台 conhost：cmd、PowerShell、WSL
	"cascadia_hosting_window_class": true, // Windows Terminal
	"pseudoconsolewindow":           true,
	"mintty":                        true, // Git Bash、MSYS2、Cygwin
	"virtualconsoleclass":           true, // ConEmu、Cmder
	"putty":                         true,
	"kitty":                         true,
}

// 终端程序的进程名（小写）。
var terminalProcesses = map[string]bool{
	"windowsterminal.exe": true, "openconsole.exe": true, "conhost.exe": true,
	"cmd.exe": true, "powershell.exe": true, "pwsh.exe": true, "wsl.exe": true, "wslhost.exe": true, "bash.exe": true,
	"mintty.exe": true, "conemu.exe": true, "conemu64.exe": true, "cmder.exe": true,
	"alacritty.exe": true, "wezterm-gui.exe": true, "wezterm.exe": true, "rio.exe": true, "ghostty.exe": true,
	"putty.exe": true, "kitty.exe": true, "mobaxterm.exe": true, "tabby.exe": true, "hyper.exe": true,
	"termius.exe": true, "warp.exe": true, "windterm.exe": true, "xshell.exe": true, "securecrt.exe": true,
	"electerm.exe": true, "fluentterminal.app.exe": true, "contour.exe": true,
}

// 自带终端面板的编辑器和 IDE 的进程名（小写）。
var editorWithTerminalProcesses = map[string]bool{
	"code.exe": true, "code - insiders.exe": true, "codium.exe": true, "vscodium.exe": true,
	"cursor.exe": true, "windsurf.exe": true, "trae.exe": true, "kiro.exe": true, "positron.exe": true,
	"zed.exe": true, "devenv.exe": true, "eclipse.exe": true, "fleet.exe": true,
	"idea64.exe": true, "idea.exe": true, "pycharm64.exe": true, "goland64.exe": true, "webstorm64.exe": true,
	"clion64.exe": true, "rider64.exe": true, "datagrip64.exe": true, "phpstorm64.exe": true,
	"rubymine64.exe": true, "rustrover64.exe": true, "dataspell64.exe": true, "aqua64.exe": true,
	"studio64.exe": true, "writerside64.exe": true,
}

// chooseCopyKey 按前台窗口的类名、进程名和焦点控件的类名决定模拟哪个复制键。
func chooseCopyKey(windowClass, process, focusClass string) copyKey {
	windowClass = strings.ToLower(windowClass)
	process = strings.ToLower(process)
	if terminalWindowClasses[windowClass] || terminalProcesses[process] {
		return copyNone
	}
	// 网页里的终端（VS Code、Hyper、Tabby 等用的 xterm.js），焦点在它隐藏的输入框上。
	if strings.Contains(strings.ToLower(focusClass), "xterm") {
		return copyNone
	}
	if editorWithTerminalProcesses[process] {
		return copyCtrlInsert
	}
	return copyCtrlC
}
