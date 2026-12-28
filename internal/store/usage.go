package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Entry 是一个结果项的使用记录，同时保存一份快照，供首页和置顶显示。
type Entry struct {
	ID       string         `json:"id"`
	Title    string         `json:"title"`
	Subtitle string         `json:"subtitle,omitempty"`
	Icon     string         `json:"icon,omitempty"`
	Source   string         `json:"source"`
	Count    int            `json:"count"`
	Last     time.Time      `json:"last"`
	Prefixes map[string]int `json:"prefixes,omitempty"`
}

type usageFile struct {
	Entries map[string]*Entry `json:"entries"`
	Pins    []*Entry          `json:"pins"`
}

// Usage 记录「输入前缀 → 选中项」，用于排序和首页。
type Usage struct {
	mu    sync.RWMutex
	path  string
	data  usageFile
	timer *time.Timer
	now   func() time.Time
	// loadErr 是使用记录文件读不出来的原因，这时不往回写。
	loadErr error
}

const (
	maxPrefixLen     = 6
	maxPrefixPerItem = 200
	maxEntries       = 2000
)

// NewUsage 读取使用记录。文件损坏时先改名留作备份，再从空开始，不影响启动；
// 文件读不出来（没有权限之类）时之后也不往回写，免得把固定项和使用记录覆盖掉。
func NewUsage(path string) *Usage {
	u := &Usage{path: path, now: time.Now, data: usageFile{Entries: map[string]*Entry{}}}
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		var f usageFile
		if json.Unmarshal(raw, &f) == nil && f.Entries != nil {
			u.data = f
		} else if berr := BackupBroken(path); berr != nil {
			u.loadErr = berr
		}
	case !errors.Is(err, fs.ErrNotExist):
		u.loadErr = err
	}
	return u
}

// Record 记录一次使用。
func (u *Usage) Record(query string, snapshot Entry) {
	u.mu.Lock()
	defer u.mu.Unlock()
	e := u.data.Entries[snapshot.ID]
	if e == nil {
		e = &Entry{ID: snapshot.ID, Prefixes: map[string]int{}}
		u.data.Entries[snapshot.ID] = e
	}
	e.Title, e.Subtitle, e.Icon, e.Source = snapshot.Title, snapshot.Subtitle, snapshot.Icon, snapshot.Source
	e.Count++
	e.Last = u.now()
	if e.Prefixes == nil {
		e.Prefixes = map[string]int{}
	}
	runes := []rune(strings.ToLower(strings.TrimSpace(query)))
	for i := 1; i <= min(len(runes), maxPrefixLen); i++ {
		if len(e.Prefixes) >= maxPrefixPerItem {
			break
		}
		e.Prefixes[string(runes[:i])]++
	}
	u.prune()
	u.scheduleSave()
}

// prune 限制记录总数，淘汰最久未用的。
func (u *Usage) prune() {
	if len(u.data.Entries) <= maxEntries {
		return
	}
	all := make([]*Entry, 0, len(u.data.Entries))
	for _, e := range u.data.Entries {
		all = append(all, e)
	}
	slices.SortFunc(all, func(a, b *Entry) int { return a.Last.Compare(b.Last) })
	for _, e := range all[:len(all)-maxEntries] {
		delete(u.data.Entries, e.ID)
	}
}

// Boost 返回使用记录带来的加分。
func (u *Usage) Boost(query, id string, halfLifeDays float64) float64 {
	u.mu.RLock()
	defer u.mu.RUnlock()
	e := u.data.Entries[id]
	if e == nil {
		return 0
	}
	days := u.now().Sub(e.Last).Hours() / 24
	decay := math.Pow(2, -days/halfLifeDays)
	q := []rune(strings.ToLower(strings.TrimSpace(query)))
	if len(q) > maxPrefixLen {
		q = q[:maxPrefixLen]
	}
	nq := e.Prefixes[string(q)]
	return (0.30*math.Log2(1+float64(nq)) + 0.10*math.Log2(1+float64(e.Count))) * decay
}

// Top 返回首页「常用」前 n 项：对数频次衰减 + 24 小时快速衰减的短期近因加分。
// 这样高频主力应用位置依然稳定，同时刚用过 1~2 次的新功能也能及时顶进首页。
func (u *Usage) Top(n int, halfLifeDays float64) []Entry {
	u.mu.RLock()
	defer u.mu.RUnlock()
	if halfLifeDays <= 0 {
		halfLifeDays = 14
	}
	now := u.now()
	type scored struct {
		e Entry
		s float64
	}
	all := make([]scored, 0, len(u.data.Entries))
	for _, e := range u.data.Entries {
		hours := max(0.0, now.Sub(e.Last).Hours())
		days := hours / 24
		freq := math.Log2(1+float64(e.Count)) * math.Pow(2, -days/halfLifeDays)
		recency := 2.5 * math.Pow(2, -hours/24)
		all = append(all, scored{*e, freq + recency})
	}
	slices.SortFunc(all, func(a, b scored) int {
		if a.s != b.s {
			if a.s > b.s {
				return -1
			}
			return 1
		}
		if c := b.e.Last.Compare(a.e.Last); c != 0 {
			return c
		}
		return strings.Compare(a.e.ID, b.e.ID)
	})
	out := make([]Entry, 0, min(n, len(all)))
	for _, s := range all[:min(n, len(all))] {
		out = append(out, s.e)
	}
	return out
}

// Recent 返回最近使用的 n 项，严格按最后使用时间倒序排列。
func (u *Usage) Recent(n int) []Entry {
	u.mu.RLock()
	defer u.mu.RUnlock()
	all := make([]Entry, 0, len(u.data.Entries))
	for _, e := range u.data.Entries {
		all = append(all, *e)
	}
	slices.SortFunc(all, func(a, b Entry) int {
		if c := b.Last.Compare(a.Last); c != 0 {
			return c
		}
		if a.Count != b.Count {
			if a.Count > b.Count {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	if n < len(all) {
		all = all[:n]
	}
	return all
}

// Pins 返回置顶项。
func (u *Usage) Pins() []Entry {
	u.mu.RLock()
	defer u.mu.RUnlock()
	out := make([]Entry, len(u.data.Pins))
	for i, p := range u.data.Pins {
		out[i] = *p
	}
	return out
}

// IsPinned 判断是否已置顶。
func (u *Usage) IsPinned(id string) bool {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return slices.ContainsFunc(u.data.Pins, func(e *Entry) bool { return e.ID == id })
}

// TogglePin 切换置顶，返回切换后的状态。
func (u *Usage) TogglePin(snapshot Entry) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	defer u.scheduleSave()
	i := slices.IndexFunc(u.data.Pins, func(e *Entry) bool { return e.ID == snapshot.ID })
	if i >= 0 {
		u.data.Pins = slices.Delete(u.data.Pins, i, i+1)
		return false
	}
	u.data.Pins = append(u.data.Pins, &snapshot)
	return true
}

// ReorderPins 按 ids 的顺序重排这几项置顶：它们换着坐原来那几个位置，
// 不在 ids 里的（比如停用了、首页上看不到的）留在原处。不认识的 ID 忽略。
func (u *Usage) ReorderPins(ids []string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	byID := map[string]*Entry{}
	for _, p := range u.data.Pins {
		byID[p.ID] = p
	}
	var order []*Entry
	seen := map[string]bool{}
	for _, id := range ids {
		if p := byID[id]; p != nil && !seen[id] {
			seen[id] = true
			order = append(order, p)
		}
	}
	if len(order) < 2 {
		return
	}
	next := 0
	for i, p := range u.data.Pins {
		if seen[p.ID] {
			u.data.Pins[i] = order[next]
			next++
		}
	}
	u.scheduleSave()
}

// Forget 删除一项的使用记录（不影响置顶）。
func (u *Usage) Forget(id string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.data.Entries, id)
	u.scheduleSave()
}

// Clear 清空使用记录（不影响置顶）。
func (u *Usage) Clear() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.data.Entries = map[string]*Entry{}
	u.scheduleSave()
}

func (u *Usage) scheduleSave() {
	if u.timer != nil {
		u.timer.Stop()
	}
	u.timer = time.AfterFunc(800*time.Millisecond, func() { _ = u.Flush() })
}

// Flush 立即写盘。使用记录当初没读出来时不写，保留原文件。
func (u *Usage) Flush() error {
	if u.loadErr != nil {
		return u.loadErr
	}
	u.mu.RLock()
	raw, err := json.Marshal(u.data)
	u.mu.RUnlock()
	if err != nil {
		return err
	}
	return WriteFileAtomic(u.path, raw)
}
