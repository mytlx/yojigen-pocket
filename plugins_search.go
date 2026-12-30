package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/pluginsearch"
	"yojigen-pocket/internal/providers"
	"yojigen-pocket/internal/scripts"
)

func (a *App) startPluginSearch() {
	a.pluginSearch = &pluginsearch.Store{
		Dir: filepath.Join(a.paths.Data, "plugins"),
	}
	a.pluginSearch.Load()
}

// openPluginTool 打开指定扩展工具并带上 args；若已分离在独立窗口则直接激活它。
func (a *App) openPluginTool(pluginID, toolID string, args map[string]string) error {
	v, ok := a.plugins.ViewOf(pluginID, toolID)
	if !ok {
		return errors.New("找不到这个扩展工具，或扩展已被停用")
	}
	view := *v
	merged := map[string]string{}
	maps.Copy(merged, view.Args)
	maps.Copy(merged, args)
	// 带上时间戳：连续两次从搜索打开同一项时参数也不同，已打开的页面会再次收到 onEnter。
	merged["_ts"] = strconv.FormatInt(time.Now().UnixMilli(), 10)
	view.Args = merged
	if a.detachedOpen(detachRequestFor(&view).key()) {
		if _, err := a.detach(detachRequestFor(&view)); err == nil {
			a.recordUsage(pluginItemID(pluginID, toolID))
			return nil
		}
	}
	a.recordUsage(pluginItemID(pluginID, toolID))
	a.showPanelWithView(&view)
	return nil
}

func validateIndexScope(m providers.Manifest, scope string) error {
	if scope == "" {
		return errors.New("缺少搜索作用域 ID")
	}
	for _, sp := range m.Search {
		if sp.ID == scope && sp.EffectiveMode() == "index" {
			return nil
		}
	}
	return fmt.Errorf("plugin.json 未声明 index 模式的搜索作用域「%s」", scope)
}

func decodeDocs(rawArg any) ([]pluginsearch.Doc, error) {
	if rawArg == nil {
		return nil, nil
	}
	raw, err := json.Marshal(rawArg)
	if err != nil {
		return nil, err
	}
	var docs []pluginsearch.Doc
	if err := json.Unmarshal(raw, &docs); err != nil {
		return nil, errors.New("搜索索引格式不对：需要 [{ id, title, subtitle?, keywords?, body?, tool?, args?, preview?, actions?, updatedAt? }]")
	}
	return docs, nil
}

func decodeStrings(rawArg any) ([]string, error) {
	if rawArg == nil {
		return nil, nil
	}
	raw, err := json.Marshal(rawArg)
	if err != nil {
		return nil, err
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, errors.New("需要字符串数组")
	}
	return list, nil
}

// searchCall 处理 pocket.search.*。
func (h *pluginHost) searchCall(m providers.Manifest, id, tool, name string, args callArgs) (any, error) {
	if !m.Permissions.Search {
		return nil, errPermission
	}
	if h.a.pluginSearch == nil {
		return nil, errors.New("搜索索引服务尚未初始化")
	}
	scope := args.str(0)
	if scope == "" {
		scope = tool
	}
	if err := validateIndexScope(m, scope); err != nil {
		return nil, err
	}
	switch name {
	case "replace":
		docs, err := decodeDocs(argAt(args, 1))
		if err != nil {
			return nil, err
		}
		return nil, h.a.pluginSearch.Replace(id, scope, docs)
	case "upsert":
		docs, err := decodeDocs(argAt(args, 1))
		if err != nil {
			return nil, err
		}
		return nil, h.a.pluginSearch.Upsert(id, scope, docs)
	case "remove":
		ids, err := decodeStrings(argAt(args, 1))
		if err != nil {
			return nil, err
		}
		return nil, h.a.pluginSearch.Remove(id, scope, ids)
	case "clear":
		return nil, h.a.pluginSearch.Clear(id, scope)
	}
	return nil, fmt.Errorf("不支持的调用：search.%s", name)
}

func argAt(args callArgs, i int) any {
	if i < len(args) {
		return args[i]
	}
	return nil
}

var (
	reEditorFrontmatter = regexp.MustCompile(`(?s)^---[ \t]*\r?\n(?:(.*?)\r?\n)?---[ \t]*(?:\r?\n|$)`)
	binarySkipExts      = map[string]bool{
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
		".avif": true, ".svg": true, ".ico": true, ".bmp": true, ".heic": true,
		".tif": true, ".tiff": true, ".pdf": true, ".zip": true, ".exe": true,
		".dll": true, ".so": true, ".dylib": true, ".bin": true, ".wasm": true,
	}
)

// syncEditorsDir 在启动及外部编辑器修改 notes/ 或 scratches/ 时同步 editors 静态搜索索引。
func (a *App) syncEditorsDir(scope string) {
	if a.pluginSearch == nil || a.plugins == nil {
		return
	}
	m, _, ok := a.plugins.ManifestOf("editors")
	if !ok || !m.Permissions.Search {
		return
	}
	if validateIndexScope(m, scope) != nil {
		return
	}
	dirName := scope
	if scope == "scratch" {
		dirName = "scratches"
	} else if scope == "scratches" {
		scope = "scratch"
		dirName = "scratches"
	}
	root := filepath.Join(a.paths.Home, dirName)
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return
	}
	isNote := scope == "notes"
	const maxReadSize = 128 << 10
	const maxBodyLen = 32 << 10
	const maxPreviewLen = 4000
	var docs []pluginsearch.Doc
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if p != root && strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if isNote && ext != ".md" {
			return nil
		}
		if !isNote && binarySkipExts[ext] {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		info, err := d.Info()
		if err != nil {
			return nil
		}
		var content string
		if info.Size() <= maxReadSize {
			if raw, err := os.ReadFile(p); err == nil {
				content = scripts.Decode(raw)
			}
		}
		baseTitle := strings.TrimSuffix(name, filepath.Ext(name))
		title := baseTitle
		body := content
		var tags []string
		if isNote {
			if fm := reEditorFrontmatter.FindStringSubmatch(content); len(fm) == 2 {
				body = content[len(fm[0]):]
				ft, fg := parseSimpleFrontmatter(fm[1])
				if ft != "" {
					title = ft
				}
				tags = fg
			}
		}
		dirPart := ""
		if idx := strings.LastIndex(rel, "/"); idx > 0 {
			dirPart = rel[:idx]
		}
		var subParts []string
		if dirPart != "" {
			subParts = append(subParts, dirPart)
		}
		for _, tg := range tags {
			subParts = append(subParts, "#"+tg)
		}
		if len(subParts) == 0 {
			if isNote {
				subParts = append(subParts, "Markdown 笔记")
			} else {
				subParts = append(subParts, rel)
			}
		}
		keywords := append([]string{baseTitle}, tags...)
		if dirPart != "" {
			keywords = append(keywords, strings.Split(dirPart, "/")...)
		}
		body = clipUTF8Bytes(body, maxBodyLen)
		previewText := clipUTF8Bytes(content, maxPreviewLen)
		openTitle := "打开笔记"
		icon := "svg:notebook"
		previewType := "text"
		if !isNote {
			openTitle = "打开草稿"
			icon = "svg:code"
			previewType = "code"
		}
		docs = append(docs, pluginsearch.Doc{
			ID:       rel,
			Title:    title,
			Subtitle: strings.Join(subParts, " · "),
			Keywords: keywords,
			Body:     body,
			Icon:     icon,
			Tool:     scope,
			Args:     map[string]string{"path": rel},
			Preview:  &core.Preview{Type: previewType, Text: previewText},
			Actions: []pluginsearch.ActionSpec{
				{Type: "openTool", Title: openTitle, Tool: scope, Args: map[string]string{"path": rel}},
				{Type: "copy", Title: "复制正文", Text: body},
			},
			UpdatedAt: info.ModTime().UnixMilli(),
		})
		return nil
	})
	_ = a.pluginSearch.Replace("editors", scope, docs)
}

func clipUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		if utf8.ValidString(s) {
			return s
		}
		return strings.ToValidUTF8(s, "\ufffd")
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	out := s[:cut]
	if utf8.ValidString(out) {
		return out
	}
	return strings.ToValidUTF8(out, "\ufffd")
}

func parseSimpleFrontmatter(front string) (title string, tags []string) {
	lines := strings.Split(front, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(strings.TrimRight(lines[i], "\r"))
		if rest, ok := strings.CutPrefix(line, "title:"); ok {
			title = strings.Trim(strings.TrimSpace(rest), `"'`)
			continue
		}
		if rest, ok := strings.CutPrefix(line, "tags:"); ok {
			rest = strings.TrimSpace(rest)
			if strings.HasPrefix(rest, "[") && strings.HasSuffix(rest, "]") {
				for _, t := range strings.Split(rest[1:len(rest)-1], ",") {
					if t = strings.Trim(strings.TrimSpace(t), `"'`); t != "" {
						tags = append(tags, t)
					}
				}
			} else if rest != "" {
				for _, t := range strings.FieldsFunc(rest, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' }) {
					if t = strings.TrimSpace(t); t != "" {
						tags = append(tags, t)
					}
				}
			} else {
				for i+1 < len(lines) {
					next := strings.TrimSpace(strings.TrimRight(lines[i+1], "\r"))
					if after, ok := strings.CutPrefix(next, "- "); ok {
						i++
						if t := strings.Trim(strings.TrimSpace(after), `"'`); t != "" {
							tags = append(tags, t)
						}
					} else {
						break
					}
				}
			}
		}
	}
	return title, tags
}
