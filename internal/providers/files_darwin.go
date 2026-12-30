//go:build darwin

package providers

import (
	"context"
	"os"
	"slices"
	"strings"

	"yojigen-pocket/internal/store"
)

func findEngine(*store.Config) (string, string) {
	return "spotlight", "用系统的“聚焦”索引搜索。支持 * 和 ? 通配符，多个词用空格隔开表示都要包含。"
}

func spotlightQuote(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// nativeFind 用 Spotlight 搜索：每个词都要出现在文件名里，带通配符的词按通配符匹配。
// 路径片段（Library/Application Support/JetBrains）让聚焦按最后一段名字找，再按完整路径筛一遍。
func nativeFind(ctx context.Context, req FindRequest, _ *store.Config) ([]string, string, string, bool) {
	var conds, frags []string
	for _, t := range queryTokens(req.Query) {
		if frag, ok := pathFragment(t); ok {
			frags = append(frags, frag)
			if t = lastSegment(frag); t == "" {
				continue
			}
		}
		if strings.ContainsAny(t, "*?") {
			conds = append(conds, `kMDItemFSName == "`+spotlightQuote(t)+`"c`)
		} else {
			conds = append(conds, `kMDItemFSName == "*`+spotlightQuote(t)+`*"cd`)
		}
	}
	switch req.Kind {
	case "", "all":
	case "folder":
		conds = append(conds, `kMDItemContentType == "public.folder"`)
	case "app":
		conds = append(conds, `kMDItemContentTypeTree == "com.apple.application"`)
	default:
		var alt []string
		for _, e := range KindExts(req.Kind) {
			alt = append(alt, `kMDItemFSName == "*.`+e+`"c`)
		}
		if len(alt) > 0 {
			conds = append(conds, "("+strings.Join(alt, " || ")+")")
		}
	}
	incDirs := req.includeDirs()
	excludes := req.excludeRules()
	if len(conds) == 0 {
		if len(incDirs) == 0 {
			return nil, "spotlight", "", true
		}
		conds = append(conds, `kMDItemFSName == "*"`) // 只指定了文件夹：列出里面的东西
	}
	args := []string{}
	if len(incDirs) > 0 {
		for _, d := range incDirs {
			args = append(args, "-onlyin", d)
		}
	} else if req.Scope != "all" {
		if home, err := os.UserHomeDir(); err == nil {
			args = append(args, "-onlyin", home)
		}
	}
	args = append(args, strings.Join(conds, " && "))
	limit := req.Limit
	if len(frags) > 0 || len(excludes) > 0 {
		limit = min(req.Limit*20, 5000) // 后面还要按路径片段或排除目录筛掉一些，多要一点
	}
	lines, err := readLines(ctx, limit, "mdfind", args...)
	if err != nil {
		return nil, "", "", false
	}
	if len(frags) > 0 || len(excludes) > 0 {
		kept := lines[:0]
		for _, l := range lines {
			if len(frags) > 0 && slices.ContainsFunc(frags, func(f string) bool { return !pathMatch(f, l) }) {
				continue
			}
			if isExcludedPath(l, excludes) {
				continue
			}
			kept = append(kept, l)
			if len(kept) >= req.Limit {
				break
			}
		}
		lines = kept
	}
	_, note := findEngine(nil)
	return lines, "spotlight", note, true
}

// nativeSearch 用 Spotlight 搜索文件名。
func nativeSearch(ctx context.Context, text string, _ *store.Config, limit int) ([]string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, false
	}
	lines, err := readLines(ctx, limit, "mdfind", "-onlyin", home, "-name", text)
	if err != nil {
		return nil, false
	}
	return lines, true
}

// EverythingCandidates 只在 Windows 上有意义。
func EverythingCandidates() []string { return nil }

// EverythingStatus 只在 Windows 上有意义。
func EverythingStatus(*store.Config) (string, bool) { return "", false }
