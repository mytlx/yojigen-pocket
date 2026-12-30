//go:build windows

package providers

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/scripts"
	"yojigen-pocket/internal/store"
)

func findEverything(cfg *store.Config) string {
	if p := cfg.Files.EverythingPath; p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if all := EverythingCandidates(); len(all) > 0 {
		return all[0]
	}
	return ""
}

// EverythingCandidates 列出这台电脑上找得到的 es.exe：PATH 里的，Everything 的安装目录，
// 以及 Scoop、Chocolatey、winget 装的位置。设置里的下拉框列的就是这些。
func EverythingCandidates() []string {
	var out []string
	add := func(p string) {
		if p == "" || slices.ContainsFunc(out, func(x string) bool { return strings.EqualFold(x, p) }) {
			return
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			out = append(out, p)
		}
	}
	add(platform.LookFirst("es.exe"))
	local, home := os.Getenv("LOCALAPPDATA"), os.Getenv("USERPROFILE")
	for _, dir := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), filepath.Join(local, "Programs")} {
		add(filepath.Join(dir, "Everything", "es.exe"))
		add(filepath.Join(dir, "Everything 1.5a", "es.exe"))
	}
	add(filepath.Join(home, "scoop", "apps", "everything-cli", "current", "es.exe"))
	add(filepath.Join(home, "scoop", "shims", "es.exe"))
	add(filepath.Join(os.Getenv("ProgramData"), "chocolatey", "bin", "es.exe"))
	add(filepath.Join(local, "Microsoft", "WinGet", "Links", "es.exe"))
	return out
}

// nativeSearch 用 Everything 的命令行工具 es.exe 搜索。输入原样透传，Everything 语法都能用。
func nativeSearch(ctx context.Context, text string, cfg *store.Config, limit int) ([]string, bool) {
	es := findEverything(cfg)
	if es == "" {
		return nil, false
	}
	args := []string{"-n", "50", text}
	if strings.ContainsAny(text, `\/`) {
		// 带路径的输入：路径片段要按完整路径匹配，拆成词交给 es.exe。
		args = append([]string{"-n", "50"}, everythingTerms(text)...)
	}
	lines, err := readLines(ctx, limit, es, args...)
	if err != nil {
		return nil, false
	}
	return lines, true
}

// EverythingStatus 返回 es.exe 的路径和是否可用。
func EverythingStatus(cfg *store.Config) (string, bool) {
	p := findEverything(cfg)
	return p, p != ""
}

func findEngine(cfg *store.Config) (string, string) {
	if findEverything(cfg) != "" {
		return "everything", "用 Everything 搜全盘，它的语法都能用：通配符 * ?、ext:pdf、size:>10mb、dm:today、路径里带 \\ 等。"
	}
	return "index", "没有找到 Everything 的命令行工具 es.exe，现在只搜设置里指定的目录。装上 Everything 和 es.exe 后可以搜全盘。"
}

// nativeFind 用 Everything 搜索。输入按词原样交给 es.exe，Everything 的语法都能用；类型筛选也翻译成它的语法。
func nativeFind(ctx context.Context, req FindRequest, cfg *store.Config) ([]string, string, string, bool) {
	es := findEverything(cfg)
	if es == "" {
		return nil, "", "", false
	}
	var filter []string
	switch req.Kind {
	case "", "all":
	case "folder":
		filter = append(filter, "folder:")
	default:
		if list := KindExts(req.Kind); len(list) > 0 {
			filter = append(filter, "ext:"+strings.Join(list, ";"))
		}
	}
	incDirs := req.includeDirs()
	excludes := req.excludeRules()
	// 复用 ? 替换空格，避免在 Windows argv 中嵌套双引号 + 末尾反斜杠导致 CommandLineToArgvW 转义异常。
	esPathToken := func(p string) string {
		p = strings.ReplaceAll(p, "/", `\`)
		return strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' {
				return '?'
			}
			return r
		}, p)
	}
	run := func(extra ...string) ([]string, string, error) {
		limit := req.Limit
		if len(excludes) > 0 {
			limit = min(req.Limit*4, 2000)
		}
		args := append([]string{"-n", strconv.Itoa(limit)}, extra...)
		if len(incDirs) == 1 {
			args = append(args, "-path", incDirs[0])
		} else if len(incDirs) > 1 {
			var parts []string
			for _, d := range incDirs {
				p := strings.TrimRight(esPathToken(d), `\`) + `\`
				parts = append(parts, "path:"+p+"*")
			}
			args = append(args, "<"+strings.Join(parts, "|")+">")
		}
		for _, ex := range excludes {
			if filepath.IsAbs(ex) {
				p := strings.TrimRight(esPathToken(ex), `\`) + `\`
				args = append(args, "!path:"+p+"*")
			} else {
				p := strings.Trim(esPathToken(ex), `\`)
				args = append(args, `!path:*\`+p+`\*`)
			}
		}
		args = append(args, filter...)
		args = append(args, everythingTerms(req.Query)...)
		cmd := platform.Command(ctx, es, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		var lines []string
		for _, l := range strings.Split(scripts.Decode(out), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				lines = append(lines, l)
			}
		}
		return lines, strings.TrimSpace(scripts.Decode(stderr.Bytes())), err
	}
	lines, msg, err := run()
	if err != nil && len(lines) == 0 {
		// Everything 1.5 测试版的实例名不一样，再试一次。
		if l2, _, err2 := run("-instance", "1.5a"); err2 == nil {
			lines, err = l2, nil
		}
	}
	if err != nil && len(lines) == 0 {
		if ctx.Err() != nil {
			return nil, "everything", "", true
		}
		if msg == "" {
			msg = err.Error()
		}
		// 多半是 Everything 没在运行，或者语法有误：说明原因，退回内置索引。
		return nil, "", "Everything 没有给出结果（" + msg + "），这次只搜了设置里指定的目录。请确认 Everything 正在运行、搜索语法没有写错。", false
	}
	_, note := findEngine(cfg)
	return lines, "everything", note, true
}
