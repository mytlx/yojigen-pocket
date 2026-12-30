package sticky

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"yojigen-pocket/internal/store"
)

const (
	DefaultWidth  = 280
	DefaultHeight = 240
	MinWidth      = 180
	MaxWidth      = 720
	MinHeight     = 120
	MaxHeight     = 800
	MinOpacity    = 0.35
	MaxOpacity    = 1.0
	DefaultFont   = 14
	MinFont       = 12
	MaxFont       = 22
	DefaultColor  = "yellow"
)

var presetColors = map[string]bool{
	"yellow": true,
	"green":  true,
	"blue":   true,
	"purple": true,
	"pink":   true,
	"glass":  true,
}

// Note 是一条持久化保存的桌面便利贴。
type Note struct {
	ID           string  `json:"id"`
	Text         string  `json:"text"`
	Color        string  `json:"color"`                  // yellow | green | blue | purple | pink | glass | #rrggbb
	X            int     `json:"x"`
	Y            int     `json:"y"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	Collapsed    bool    `json:"collapsed,omitempty"`    // 卷帘收起成单行标题条
	Locked       bool    `json:"locked,omitempty"`       // 锁定只读（不可改字/选字，仍可拖动）
	ClickThrough bool    `json:"clickThrough,omitempty"` // 运行时鼠标穿透（重启不自动保持，避免找不回）
	AlwaysOnTop  bool    `json:"alwaysOnTop"`
	AllSpaces    bool    `json:"allSpaces"`
	Opacity      float64 `json:"opacity"`
	FontSize     int     `json:"fontSize"`
	Open         bool    `json:"open"` // true=贴在桌面，false=已归档保留
	CreatedAt    int64   `json:"createdAt"`
	UpdatedAt    int64   `json:"updatedAt"`
}

// NormalizeColor 规范化底色：支持预设名、毛玻璃或 #RRGGBB 自定义色。
func NormalizeColor(c string) string {
	c = strings.ToLower(strings.TrimSpace(c))
	if presetColors[c] {
		return c
	}
	if len(c) == 7 && c[0] == '#' {
		valid := true
		for i := 1; i < 7; i++ {
			ch := c[i]
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
				valid = false
				break
			}
		}
		if valid {
			return c
		}
	}
	return DefaultColor
}

// TitleOf 提取便利贴第一行非空文本作为标题（用于折叠条与管理列表）。
func TitleOf(text string) string {
	for _, line := range strings.Split(text, "\n") {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		// 去掉常见清单前缀让标题更清爽
		s = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(s, "- [ ]"), "- [x]"))
		s = strings.TrimSpace(strings.TrimPrefix(s, "- [X]"))
		if s == "" {
			continue
		}
		if utf8.RuneCountInString(s) > 40 {
			r := []rune(s)
			return string(r[:40]) + "…"
		}
		return s
	}
	return "空白便利贴"
}

func normalizeNote(n *Note) {
	n.Color = NormalizeColor(n.Color)
	if n.Width <= 0 {
		n.Width = DefaultWidth
	}
	n.Width = min(max(n.Width, MinWidth), MaxWidth)
	if n.Height <= 0 {
		n.Height = DefaultHeight
	}
	n.Height = min(max(n.Height, MinHeight), MaxHeight)
	if n.Opacity <= 0 {
		n.Opacity = 1.0
	}
	n.Opacity = min(max(n.Opacity, MinOpacity), MaxOpacity)
	if n.FontSize <= 0 {
		n.FontSize = DefaultFont
	}
	n.FontSize = min(max(n.FontSize, MinFont), MaxFont)
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Store 负责便利贴在本地 JSON 文件中的原子持久化。
type Store struct {
	path  string
	mu    sync.RWMutex
	notes []*Note
}

// Open 打开或创建便利贴存储文件；启动时统一重置鼠标穿透，防止用户重启后点不到便签。
func Open(path string) *Store {
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	if err == nil && len(raw) > 0 {
		var list []*Note
		if json.Unmarshal(raw, &list) == nil {
			for _, n := range list {
				if n == nil || strings.TrimSpace(n.ID) == "" {
					continue
				}
				normalizeNote(n)
				n.ClickThrough = false
				s.notes = append(s.notes, n)
			}
		}
	}
	return s
}

func (s *Store) saveLocked() error {
	cp := make([]Note, len(s.notes))
	for i, n := range s.notes {
		v := *n
		v.ClickThrough = false // 穿透态绝不落盘
		cp[i] = v
	}
	data, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFileAtomic(s.path, data)
}

// List 返回全部便利贴（打开的在前，按更新时间倒序）。
func (s *Store) List() []Note {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Note, len(s.notes))
	for i, n := range s.notes {
		out[i] = *n
	}
	slices.SortFunc(out, func(a, b Note) int {
		if a.Open != b.Open {
			if a.Open {
				return -1
			}
			return 1
		}
		if a.UpdatedAt > b.UpdatedAt {
			return -1
		}
		if a.UpdatedAt < b.UpdatedAt {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// Get 按 ID 获取便利贴副本。
func (s *Store) Get(id string) (Note, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, n := range s.notes {
		if n.ID == id {
			return *n, true
		}
	}
	return Note{}, false
}

// Create 新建一张桌面便利贴并立即落盘。
func (s *Store) Create(text, color string, x, y, w, h int) Note {
	now := time.Now().UnixMilli()
	n := &Note{
		ID:          newID(),
		Text:        text,
		Color:       color,
		X:           x,
		Y:           y,
		Width:       w,
		Height:      h,
		AlwaysOnTop: true,
		AllSpaces:   true,
		Opacity:     1.0,
		FontSize:    DefaultFont,
		Open:        true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	normalizeNote(n)
	s.mu.Lock()
	s.notes = append(s.notes, n)
	_ = s.saveLocked()
	cp := *n
	s.mu.Unlock()
	return cp
}

// Update 更新指定便利贴并保存（若文本或底色变化则自动刷新 UpdatedAt）。
func (s *Store) Update(id string, fn func(*Note)) (Note, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.notes {
		if n.ID != id {
			continue
		}
		oldText, oldColor := n.Text, n.Color
		fn(n)
		normalizeNote(n)
		if n.Text != oldText || n.Color != oldColor {
			n.UpdatedAt = time.Now().UnixMilli()
		}
		_ = s.saveLocked()
		return *n, true
	}
	return Note{}, false
}

// Archive 关闭便利贴：空便签直接删除，有内容的归档保留以便找回。
func (s *Store) Archive(id string) (archived bool, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, n := range s.notes {
		if n.ID != id {
			continue
		}
		if strings.TrimSpace(n.Text) == "" {
			s.notes = slices.Delete(s.notes, i, i+1)
			_ = s.saveLocked()
			return false, true
		}
		n.Open = false
		n.ClickThrough = false
		n.UpdatedAt = time.Now().UnixMilli()
		_ = s.saveLocked()
		return true, true
	}
	return false, false
}

// SetOpen 切换便利贴打开/归档状态。
func (s *Store) SetOpen(id string, open bool) (Note, bool) {
	return s.Update(id, func(n *Note) {
		n.Open = open
		if !open {
			n.ClickThrough = false
		}
	})
}

// Delete 永久删除一张便利贴。
func (s *Store) Delete(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, n := range s.notes {
		if n.ID != id {
			continue
		}
		s.notes = slices.Delete(s.notes, i, i+1)
		_ = s.saveLocked()
		return true
	}
	return false
}
