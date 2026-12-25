// Package pluginsearch 替扩展保管静态搜索索引：扩展页面关着、应用重启后，主搜索框也能毫秒级检索。
package pluginsearch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/match"
	"yojigen-pocket/internal/store"
)

const (
	// MaxDocsPerPlugin 是单个扩展最多可存入的索引条目数。
	MaxDocsPerPlugin = 5000
	maxTitleRunes    = 200
	maxSubtitleRunes = 300
	maxBodyBytes     = 64 << 10
	maxKeywords      = 24
	maxSnippetRunes  = 100
	fileSuffix       = "-index.json"
)

// ActionSpec 描述索引条目上声明的一条动作。
type ActionSpec struct {
	Type     string            `json:"type"` // openTool | copy | paste | open | reveal | notify
	Title    string            `json:"title,omitempty"`
	Tool     string            `json:"tool,omitempty"`
	Args     map[string]string `json:"args,omitempty"`
	Text     string            `json:"text,omitempty"`
	Target   string            `json:"target,omitempty"`
	Shortcut string            `json:"shortcut,omitempty"`
	KeepOpen bool              `json:"keepOpen,omitempty"`
}

// Doc 是一条由扩展推送给宿主代管的搜索文档。
type Doc struct {
	ID        string            `json:"id"`
	Title     string            `json:"title"`
	Subtitle  string            `json:"subtitle,omitempty"`
	Keywords  []string          `json:"keywords,omitempty"`
	Body      string            `json:"body,omitempty"`
	Icon      string            `json:"icon,omitempty"`
	Preview   *core.Preview     `json:"preview,omitempty"`
	Tool      string            `json:"tool,omitempty"`
	Args      map[string]string `json:"args,omitempty"`
	Actions   []ActionSpec      `json:"actions,omitempty"`
	UpdatedAt int64             `json:"updatedAt,omitempty"`
}

// Hit 是一次匹配结果。
type Hit struct {
	Plugin     string
	Scope      string
	Doc        Doc
	Score      float64
	Highlights []int
	Snippet    string
}

type compiledDoc struct {
	doc         Doc
	titleTarget *match.Target
	kwTargets   []*match.Target
	lowerBody   string
}

func compile(d Doc) *compiledDoc {
	c := &compiledDoc{
		doc:         d,
		titleTarget: match.Prepare(d.Title),
		lowerBody:   strings.ToLower(d.Body),
	}
	for _, kw := range d.Keywords {
		if kw = strings.TrimSpace(kw); kw != "" {
			c.kwTargets = append(c.kwTargets, match.Prepare(kw))
		}
	}
	return c
}

// Store 按扩展和作用域管理静态搜索索引，持久化到 <Dir>/<plugin>-index.json。
type Store struct {
	Dir string

	mu    sync.RWMutex
	index map[string]map[string][]*compiledDoc // plugin -> scope -> docs
}

func (s *Store) file(plugin string) string {
	return filepath.Join(s.Dir, plugin+fileSuffix)
}

// Load 读取 Dir 下全部扩展索引文件。损坏的文件会跳过，不影响启动。
func (s *Store) Load() {
	loaded := map[string]map[string][]*compiledDoc{}
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		plugin, ok := strings.CutSuffix(e.Name(), fileSuffix)
		if !ok || plugin == "" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.Dir, e.Name()))
		if err != nil {
			continue
		}
		var scopes map[string][]Doc
		if err := json.Unmarshal(raw, &scopes); err != nil {
			continue
		}
		compiled := map[string][]*compiledDoc{}
		for scope, docs := range scopes {
			list := make([]*compiledDoc, 0, len(docs))
			for _, d := range docs {
				if norm, ok := normalizeDoc(d); ok {
					list = append(list, compile(norm))
				}
			}
			if len(list) > 0 {
				compiled[scope] = list
			}
		}
		if len(compiled) > 0 {
			loaded[plugin] = compiled
		}
	}
	s.mu.Lock()
	s.index = loaded
	s.mu.Unlock()
}

func cleanUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, "\ufffd")
}

func normalizeDoc(d Doc) (Doc, bool) {
	d.ID = cleanUTF8(strings.TrimSpace(d.ID))
	d.Title = cleanUTF8(strings.TrimSpace(d.Title))
	if d.ID == "" || len(d.ID) > 512 || d.Title == "" {
		return Doc{}, false
	}
	d.Title = clipRunes(d.Title, maxTitleRunes)
	d.Subtitle = clipRunes(cleanUTF8(strings.TrimSpace(d.Subtitle)), maxSubtitleRunes)
	d.Body = cleanUTF8(clipBytes(d.Body, maxBodyBytes))
	if d.Preview != nil {
		p := *d.Preview
		p.Text = cleanUTF8(p.Text)
		p.URL = cleanUTF8(p.URL)
		p.Info = cleanUTF8(p.Info)
		d.Preview = &p
	}
	if len(d.Actions) > 0 {
		acts := slices.Clone(d.Actions)
		for i := range acts {
			acts[i].Title = cleanUTF8(acts[i].Title)
			acts[i].Text = cleanUTF8(acts[i].Text)
			acts[i].Target = cleanUTF8(acts[i].Target)
		}
		d.Actions = acts
	}
	if len(d.Keywords) > 0 {
		n := min(len(d.Keywords), maxKeywords)
		kws := make([]string, n)
		for i := range n {
			kws[i] = cleanUTF8(d.Keywords[i])
		}
		d.Keywords = kws
	}
	return d, true
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func clipBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// 向前回退到合法 UTF-8 边界。
	b := s[:n]
	for len(b) > 0 && !utf8.ValidString(b) {
		b = b[:len(b)-1]
	}
	return b
}

func (s *Store) totalLocked(plugin, excludeScope string) int {
	total := 0
	for sc, docs := range s.index[plugin] {
		if sc == excludeScope {
			continue
		}
		total += len(docs)
	}
	return total
}

func (s *Store) saveLocked(plugin string) error {
	scopes := s.index[plugin]
	if len(scopes) == 0 {
		delete(s.index, plugin)
		if err := os.Remove(s.file(plugin)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	plain := make(map[string][]Doc, len(scopes))
	for sc, docs := range scopes {
		if len(docs) == 0 {
			continue
		}
		list := make([]Doc, len(docs))
		for i, c := range docs {
			list[i] = c.doc
		}
		plain[sc] = list
	}
	if len(plain) == 0 {
		delete(s.index, plugin)
		if err := os.Remove(s.file(plugin)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := json.Marshal(plain)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	return store.WriteFileAtomic(s.file(plugin), raw)
}

// Replace 全量替换某个扩展指定作用域的索引文档。
func (s *Store) Replace(plugin, scope string, docs []Doc) error {
	if scope == "" {
		return errors.New("缺少搜索作用域 ID")
	}
	seen := map[string]bool{}
	compiled := make([]*compiledDoc, 0, len(docs))
	for _, raw := range docs {
		d, ok := normalizeDoc(raw)
		if !ok {
			continue
		}
		if seen[d.ID] {
			continue
		}
		seen[d.ID] = true
		compiled = append(compiled, compile(d))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.index == nil {
		s.index = map[string]map[string][]*compiledDoc{}
	}
	if s.totalLocked(plugin, scope)+len(compiled) > MaxDocsPerPlugin {
		return fmt.Errorf("搜索索引条目过多（单个扩展最多 %d 条）", MaxDocsPerPlugin)
	}
	if len(compiled) == 0 {
		if s.index[plugin] != nil {
			delete(s.index[plugin], scope)
		}
	} else {
		if s.index[plugin] == nil {
			s.index[plugin] = map[string][]*compiledDoc{}
		}
		s.index[plugin][scope] = compiled
	}
	return s.saveLocked(plugin)
}

// Upsert 新增或更新指定作用域中的文档。
func (s *Store) Upsert(plugin, scope string, docs []Doc) error {
	if scope == "" {
		return errors.New("缺少搜索作用域 ID")
	}
	if len(docs) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.index == nil {
		s.index = map[string]map[string][]*compiledDoc{}
	}
	cur := slices.Clone(s.index[plugin][scope])
	pos := make(map[string]int, len(cur))
	for i, c := range cur {
		pos[c.doc.ID] = i
	}
	for _, raw := range docs {
		d, ok := normalizeDoc(raw)
		if !ok {
			continue
		}
		c := compile(d)
		if idx, exists := pos[d.ID]; exists {
			cur[idx] = c
		} else {
			pos[d.ID] = len(cur)
			cur = append(cur, c)
		}
	}
	if s.totalLocked(plugin, scope)+len(cur) > MaxDocsPerPlugin {
		return fmt.Errorf("搜索索引条目过多（单个扩展最多 %d 条）", MaxDocsPerPlugin)
	}
	if len(cur) > 0 {
		if s.index[plugin] == nil {
			s.index[plugin] = map[string][]*compiledDoc{}
		}
		s.index[plugin][scope] = cur
	}
	return s.saveLocked(plugin)
}

// Remove 删除指定作用域中 ID 匹配的文档。
func (s *Store) Remove(plugin, scope string, ids []string) error {
	if scope == "" || len(ids) == 0 {
		return nil
	}
	drop := make(map[string]bool, len(ids))
	for _, id := range ids {
		drop[id] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.index[plugin][scope]
	if len(cur) == 0 {
		return nil
	}
	kept := make([]*compiledDoc, 0, len(cur))
	for _, c := range cur {
		if !drop[c.doc.ID] {
			kept = append(kept, c)
		}
	}
	if len(kept) == len(cur) {
		return nil
	}
	if len(kept) == 0 {
		delete(s.index[plugin], scope)
	} else {
		s.index[plugin][scope] = kept
	}
	return s.saveLocked(plugin)
}

// Clear 清空指定作用域的索引文档。
func (s *Store) Clear(plugin, scope string) error {
	if scope == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.index[plugin] == nil {
		return nil
	}
	if _, ok := s.index[plugin][scope]; !ok {
		return nil
	}
	delete(s.index[plugin], scope)
	return s.saveLocked(plugin)
}

// RemovePlugin 删除扩展的全部索引（卸载时调用）。
func (s *Store) RemovePlugin(plugin string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.index, plugin)
	_ = os.Remove(s.file(plugin))
}

// Search 在指定扩展的作用域中检索。
// - scoped 为 false 且查询为空时返回 nil（不在全局空查询里返回结果）；
// - scoped 为 true 且查询为空时按 UpdatedAt 倒序（均为 0 时保持原序）返回前 limit 条。
func (s *Store) Search(plugin, scope string, req *core.Request, scoped bool, limit int) []Hit {
	text := strings.TrimSpace(req.Text)
	if text == "" && !scoped {
		return nil
	}
	s.mu.RLock()
	docs := slices.Clone(s.index[plugin][scope])
	s.mu.RUnlock()
	if len(docs) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = 50
	}

	if text == "" {
		hasTime := false
		for _, c := range docs {
			if c.doc.UpdatedAt > 0 {
				hasTime = true
				break
			}
		}
		if hasTime {
			slices.SortStableFunc(docs, func(a, b *compiledDoc) int {
				switch {
				case a.doc.UpdatedAt > b.doc.UpdatedAt:
					return -1
				case a.doc.UpdatedAt < b.doc.UpdatedAt:
					return 1
				}
				return 0
			})
		}
		if len(docs) > limit {
			docs = docs[:limit]
		}
		out := make([]Hit, len(docs))
		for i, c := range docs {
			out[i] = Hit{Plugin: plugin, Scope: scope, Doc: c.doc, Score: 1 - float64(i)*0.001}
		}
		return out
	}

	terms := strings.Fields(strings.ToLower(text))
	var out []Hit
	for _, c := range docs {
		best := match.Best(req.Query, c.titleTarget, c.kwTargets...)
		score := 0.0
		var highlights []int
		if best.OK && best.Score > 0 {
			score = best.Score
			highlights = best.Positions
		}
		snippet := ""
		if c.lowerBody != "" && score < 0.55 {
			if sn, ok := matchBodyTerms(c.doc.Body, c.lowerBody, terms); ok {
				score = 0.55
				snippet = sn
			}
		}
		if score > 0 {
			out = append(out, Hit{
				Plugin:     plugin,
				Scope:      scope,
				Doc:        c.doc,
				Score:      score,
				Highlights: highlights,
				Snippet:    snippet,
			})
		}
	}
	slices.SortStableFunc(out, func(a, b Hit) int {
		switch {
		case a.Score > b.Score:
			return -1
		case a.Score < b.Score:
			return 1
		case a.Doc.UpdatedAt > b.Doc.UpdatedAt:
			return -1
		case a.Doc.UpdatedAt < b.Doc.UpdatedAt:
			return 1
		}
		return strings.Compare(a.Doc.Title, b.Doc.Title)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func matchBodyTerms(body, lowerBody string, terms []string) (string, bool) {
	if len(terms) == 0 {
		return "", false
	}
	firstIdx := -1
	for _, term := range terms {
		idx := strings.Index(lowerBody, term)
		if idx < 0 {
			return "", false
		}
		if firstIdx < 0 || idx < firstIdx {
			firstIdx = idx
		}
	}
	return extractSnippet(body, lowerBody, firstIdx, maxSnippetRunes), true
}

func extractSnippet(body, lowerBody string, lowerByteIdx, width int) string {
	runePos := utf8.RuneCountInString(lowerBody[:min(lowerByteIdx, len(lowerBody))])
	runes := []rune(body)
	if len(runes) == 0 {
		return ""
	}
	if runePos >= len(runes) {
		runePos = len(runes) - 1
	}
	before := width / 3
	start := max(0, runePos-before)
	end := min(len(runes), start+width)
	if end-start < width && start > 0 {
		start = max(0, end-width)
	}
	seg := string(runes[start:end])
	seg = strings.ReplaceAll(seg, "\r\n", " ")
	seg = strings.ReplaceAll(seg, "\n", " ")
	seg = strings.ReplaceAll(seg, "\r", " ")
	seg = strings.TrimSpace(seg)
	if start > 0 {
		seg = "…" + seg
	}
	if end < len(runes) {
		seg += "…"
	}
	return seg
}
