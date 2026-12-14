// Package reminders 替扩展保管定时提醒：扩展的页面没开着时，到点也能通知。
package reminders

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"yojigen-pocket/internal/store"
)

// Reminder 是一条提醒。
type Reminder struct {
	ID    string `json:"id"`
	At    int64  `json:"at"` // 毫秒时间戳
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	Tool  string `json:"tool,omitempty"` // 点通知时打开的工具
}

const (
	// Max 是一个扩展最多能登记多少条。
	Max = 2000
	// expire 之前的提醒不再补发：关机一个星期回来，没人想看一串过期的通知。
	expire = 72 * time.Hour
	// poll 是最长多久看一次表。电脑睡眠时计时器会停，醒来后靠它赶上。
	poll = 30 * time.Second
)

// Scheduler 按时间把提醒交给 Fire。
type Scheduler struct {
	// Dir 里每个扩展一个文件：<扩展 ID>-reminders.json。
	Dir string
	// Fire 在到点时调用，一次可能有几条（错过的一起补）。
	Fire func(plugin string, due []Reminder)
	// Active 报告扩展现在是不是启用着；停用期间提醒留着不发。
	Active func(plugin string) bool
	// Now 在测试里替换。
	Now func() time.Time

	mu      sync.Mutex
	items   map[string][]Reminder
	timer   *time.Timer
	stopped bool
}

const suffix = "-reminders.json"

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Scheduler) file(plugin string) string { return filepath.Join(s.Dir, plugin+suffix) }

// Start 读出保存的提醒并开始计时。
func (s *Scheduler) Start() {
	s.mu.Lock()
	s.items = map[string][]Reminder{}
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		plugin, ok := strings.CutSuffix(e.Name(), suffix)
		if !ok || e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.Dir, e.Name()))
		var list []Reminder
		if err == nil && json.Unmarshal(raw, &list) == nil && len(list) > 0 {
			s.items[plugin] = list
		}
	}
	s.mu.Unlock()
	s.Check()
}

// Stop 停止计时，登记的内容留在文件里。
func (s *Scheduler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	if s.timer != nil {
		s.timer.Stop()
	}
}

// Set 换掉一个扩展登记的全部提醒。已经过去的时间不收：那是补发，不是提醒。
func (s *Scheduler) Set(plugin string, list []Reminder) error {
	now := s.now().UnixMilli()
	seen := map[string]bool{}
	keep := make([]Reminder, 0, len(list))
	for _, r := range list {
		switch {
		case r.ID == "" || len(r.ID) > 200:
			return errors.New("提醒要有 id，不超过 200 个字符")
		case seen[r.ID]:
			return fmt.Errorf("提醒的 id 重复了：%s", r.ID)
		case strings.TrimSpace(r.Title) == "":
			return errors.New("提醒要有标题")
		}
		seen[r.ID] = true
		r.Title, r.Body = clip(r.Title, 200), clip(r.Body, 500)
		if r.At > now {
			keep = append(keep, r)
		}
	}
	if len(keep) > Max {
		return fmt.Errorf("提醒太多了（最多 %d 条）", Max)
	}
	slices.SortFunc(keep, func(a, b Reminder) int { return int(min(1, max(-1, a.At-b.At))) })
	s.mu.Lock()
	// 到点了、还没来得及发的不能被页面的一次保存顶掉。
	for _, r := range s.items[plugin] {
		if r.At <= now && !seen[r.ID] {
			keep = append([]Reminder{r}, keep...)
		}
	}
	err := s.save(plugin, keep)
	s.mu.Unlock()
	s.Check()
	return err
}

// Remove 删掉一个扩展的全部提醒（卸载时）。
func (s *Scheduler) Remove(plugin string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.save(plugin, nil)
}

// Pending 返回一个扩展还没到点的提醒。
func (s *Scheduler) Pending(plugin string) []Reminder {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.items[plugin])
}

func (s *Scheduler) save(plugin string, list []Reminder) error {
	if s.items == nil {
		s.items = map[string][]Reminder{}
	}
	if len(list) == 0 {
		delete(s.items, plugin)
		if err := os.Remove(s.file(plugin)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	s.items[plugin] = list
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	return store.WriteFileAtomic(s.file(plugin), raw)
}

// Check 发出到点的提醒，再定下一次。扩展重新启用后也调用一次，补上停用期间错过的。
func (s *Scheduler) Check() {
	now := s.now()
	due := map[string][]Reminder{}
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	next := time.Duration(-1)
	for plugin, list := range s.items {
		if s.Active != nil && !s.Active(plugin) {
			continue
		}
		var rest []Reminder
		for _, r := range list {
			wait := time.UnixMilli(r.At).Sub(now)
			switch {
			case wait > 0:
				rest = append(rest, r)
				if next < 0 || wait < next {
					next = wait
				}
			case wait > -expire:
				due[plugin] = append(due[plugin], r)
			}
		}
		if len(rest) != len(list) {
			// 先存再发：存不下去也照样发，顶多重复一次，不会漏掉。
			_ = s.save(plugin, rest)
		}
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if next >= 0 {
		s.timer = time.AfterFunc(min(next, poll), s.Check)
	}
	s.mu.Unlock()
	for plugin, list := range due {
		s.Fire(plugin, list)
	}
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
