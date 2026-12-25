package hosts

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"yojigen-pocket/internal/store"
)

// Scheme 是一套方案。
type Scheme struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Group   string `json:"group,omitempty"`
	Content string `json:"content"`
	URL     string `json:"url,omitempty"` // 不为空时内容从这个地址获取
	On      bool   `json:"on"`
	Fetched int64  `json:"fetched,omitempty"` // 上次从网上更新的时间（毫秒）
}

// Group 是一组方案，例如“环境”。
type Group struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Single bool   `json:"single"` // 同一时间只能开一个：开发、测试、生产三选一
}

type data struct {
	Groups  []Group  `json:"groups"`
	Schemes []Scheme `json:"schemes"`
}

// State 是界面要的全部状态。
type State struct {
	Groups    []Group    `json:"groups"`
	Schemes   []Scheme   `json:"schemes"`
	Path      string     `json:"path"`
	System    string     `json:"system"`   // 文件里不归本应用管的内容
	Dirty     bool       `json:"dirty"`    // 勾选或内容改了，还没写进文件
	Writable  bool       `json:"writable"` // 不用授权就能写：切换立即生效
	Conflicts []Conflict `json:"conflicts"`
	Error     string     `json:"error,omitempty"`
}

// Backup 是一份备份。
type Backup struct {
	Name     string `json:"name"`
	Time     int64  `json:"time"`
	Size     int64  `json:"size"`
	Original bool   `json:"original,omitempty"` // 第一次写入之前的样子，一直保留
}

var (
	// ErrCanceled 表示用户在系统的授权框里点了取消。
	ErrCanceled = errors.New("已取消授权，hosts 没有改动")
	// ErrBusy 表示授权框还开着。
	ErrBusy = errors.New("上一次的授权还没有完成")
	// ErrChanged 表示等授权的时候文件被别的程序改了。
	ErrChanged = errors.New("hosts 文件刚刚被别的程序改过，请再试一次")
)

// Elevated 是需要管理员权限的操作，由系统弹出授权框，本应用不接触密码。
type Elevated interface {
	// Write 把 src 的内容写进 hosts。文件现在的内容必须还是 old，src 的内容必须是 sum。
	Write(path, src, sum, old string) error
	// Grant 让当前用户以后可以直接写 hosts；allow 为 false 时收回。
	Grant(path string, allow bool) error
}

// Manager 保存方案并写入 hosts 文件。
type Manager struct {
	Path     string // hosts 文件
	Elevated Elevated
	Client   *http.Client
	Flush    func() // 写入后清 DNS 缓存
	OnChange func()

	dir     string
	mu      sync.Mutex
	data    data
	writing sync.Mutex
}

// New 读取 dir 里保存的方案，管理系统的 hosts 文件。
func New(dir string) *Manager {
	m := &Manager{Path: systemPath(), Elevated: systemElevated{}, Client: http.DefaultClient, Flush: flushDNS, OnChange: func() {}, dir: dir}
	if raw, err := os.ReadFile(m.file()); err == nil {
		if json.Unmarshal(raw, &m.data) != nil {
			// 文件坏了：留一份，别在下次保存时覆盖掉。
			_ = os.Rename(m.file(), m.file()+".broken")
			m.data = data{}
		}
	}
	return m
}

func (m *Manager) file() string { return filepath.Join(m.dir, "schemes.json") }

func (m *Manager) read() ([]byte, error) {
	raw, err := os.ReadFile(m.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}

func (m *Manager) snapshot() data {
	m.mu.Lock()
	defer m.mu.Unlock()
	return data{slices.Clone(m.data.Groups), slices.Clone(m.data.Schemes)}
}

// ordered 按界面上从上到下的顺序排：先是没有分组的，再是各个分组。
func (d data) ordered() []Scheme {
	out := make([]Scheme, 0, len(d.Schemes))
	add := func(group string) {
		for _, s := range d.Schemes {
			if s.Group == group {
				out = append(out, s)
			}
		}
	}
	add("")
	for _, g := range d.Groups {
		add(g.ID)
	}
	return out
}

// State 返回当前状态。
func (m *Manager) State() State {
	d := m.snapshot()
	st := State{Groups: append([]Group{}, d.Groups...), Schemes: d.ordered(), Path: m.Path, Conflicts: []Conflict{}}
	raw, err := m.read()
	if err != nil {
		st.Error = "读不了 hosts 文件：" + err.Error()
		return st
	}
	next, conflicts := compose(raw, st.Schemes)
	st.System, st.Dirty, st.Writable = decode(base(raw)), !bytes.Equal(raw, next), m.writable()
	st.Conflicts = append(st.Conflicts, conflicts...)
	return st
}

// Schemes 按显示的顺序列出全部方案。
func (m *Manager) Schemes() []Scheme { return m.snapshot().ordered() }

// GroupName 返回分组的名字。
func (m *Manager) GroupName(id string) string {
	for _, g := range m.snapshot().Groups {
		if g.ID == id {
			return g.Name
		}
	}
	return ""
}

// Preview 返回现在的文件，和应用之后的样子。
func (m *Manager) Preview() (current, next string, err error) {
	raw, err := m.read()
	if err != nil {
		return "", "", err
	}
	out, _ := compose(raw, m.Schemes())
	return decode(raw), decode(out), nil
}

// decode 把文件内容变成可以显示的文字。Windows 上老的 hosts 里，中文注释常常是 GBK；
// 若已插入本应用的 UTF-8 托管块，分段解码可避免把 UTF-8 托管块误按 GB18030 解码导致乱码。
func decode(raw []byte) string {
	decodeSeg := func(seg []byte) string {
		if len(seg) == 0 {
			return ""
		}
		if !utf8.Valid(seg) {
			if s, err := simplifiedchinese.GB18030.NewDecoder().Bytes(seg); err == nil {
				seg = s
			}
		}
		return string(seg)
	}
	var text string
	before, block, after := split(raw)
	if len(block) > 0 {
		text = decodeSeg(before) + string(block) + decodeSeg(after)
	} else {
		text = decodeSeg(raw)
	}
	return strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
}

func (m *Manager) writable() bool {
	f, err := os.OpenFile(m.Path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

// change 改方案并保存。fn 返回错误时什么都不变。
func (m *Manager) change(fn func(d *data) error) error {
	m.mu.Lock()
	next := data{slices.Clone(m.data.Groups), slices.Clone(m.data.Schemes)}
	err := fn(&next)
	if err == nil {
		var raw []byte
		if raw, err = json.MarshalIndent(next, "", "  "); err == nil {
			if err = os.MkdirAll(m.dir, 0o755); err == nil {
				err = store.WriteFileAtomic(m.file(), raw)
			}
		}
	}
	if err == nil {
		m.data = next
	}
	m.mu.Unlock()
	if err == nil {
		m.OnChange()
	}
	return err
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (d *data) scheme(id string) (*Scheme, error) {
	for i := range d.Schemes {
		if d.Schemes[i].ID == id {
			return &d.Schemes[i], nil
		}
	}
	return nil, errors.New("这套方案已经不在了")
}

func (d *data) hasGroup(id string) bool {
	return slices.ContainsFunc(d.Groups, func(g Group) bool { return g.ID == id })
}

// SaveScheme 新建（ID 为空）或修改一套方案的名字、分组、内容和地址，返回 ID。开关用 Toggle。
func (m *Manager) SaveScheme(s Scheme) (string, error) {
	s.Name = oneLine(s.Name)
	if s.Name == "" {
		return "", errors.New("请填写名字")
	}
	if s.URL = strings.TrimSpace(s.URL); s.URL != "" {
		if u, err := url.Parse(s.URL); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return "", errors.New("地址要以 http:// 或 https:// 开头")
		}
	}
	err := m.change(func(d *data) error {
		if s.Group != "" && !d.hasGroup(s.Group) {
			s.Group = ""
		}
		if s.ID == "" {
			s.ID, s.On = newID(), false
			d.Schemes = append(d.Schemes, s)
			return nil
		}
		old, err := d.scheme(s.ID)
		if err != nil {
			return err
		}
		moved := old.Group != s.Group
		old.Name, old.Group, old.Content, old.URL = s.Name, s.Group, s.Content, s.URL
		if moved && old.On {
			d.turnOn(old.ID)
		}
		return nil
	})
	return s.ID, err
}

// turnOn 打开一套方案；单选的分组里，其他的跟着关掉。
func (d *data) turnOn(id string) {
	s, err := d.scheme(id)
	if err != nil {
		return
	}
	s.On = true
	for _, g := range d.Groups {
		if g.ID == s.Group && g.Single {
			for i := range d.Schemes {
				if d.Schemes[i].Group == g.ID && d.Schemes[i].ID != id {
					d.Schemes[i].On = false
				}
			}
		}
	}
}

// Toggle 打开或关掉一套方案。只改勾选，写进文件用 Apply。
func (m *Manager) Toggle(id string, on bool) error {
	return m.change(func(d *data) error {
		s, err := d.scheme(id)
		if err != nil {
			return err
		}
		if on {
			d.turnOn(id)
		} else {
			s.On = false
		}
		return nil
	})
}

// RemoveScheme 删除一套方案。
func (m *Manager) RemoveScheme(id string) error {
	return m.change(func(d *data) error {
		d.Schemes = slices.DeleteFunc(d.Schemes, func(s Scheme) bool { return s.ID == id })
		return nil
	})
}

// MoveScheme 把方案挪到某个分组里、排在 before 前面；before 为空时排到最后。
func (m *Manager) MoveScheme(id, group, before string) error {
	if id == before {
		return nil
	}
	return m.change(func(d *data) error {
		s, err := d.scheme(id)
		if err != nil {
			return err
		}
		item := *s
		if item.Group = group; group != "" && !d.hasGroup(group) {
			return errors.New("这个分组已经不在了")
		}
		d.Schemes = slices.DeleteFunc(d.Schemes, func(s Scheme) bool { return s.ID == id })
		at := len(d.Schemes)
		if i := slices.IndexFunc(d.Schemes, func(s Scheme) bool { return s.ID == before }); i >= 0 {
			at = i
		}
		d.Schemes = slices.Insert(d.Schemes, at, item)
		if item.On {
			d.turnOn(id)
		}
		return nil
	})
}

// SaveGroup 新建（ID 为空）或修改一个分组，返回 ID。
func (m *Manager) SaveGroup(g Group) (string, error) {
	if g.Name = oneLine(g.Name); g.Name == "" {
		return "", errors.New("请填写名字")
	}
	err := m.change(func(d *data) error {
		if g.ID == "" {
			g.ID = newID()
			d.Groups = append(d.Groups, g)
			return nil
		}
		i := slices.IndexFunc(d.Groups, func(x Group) bool { return x.ID == g.ID })
		if i < 0 {
			return errors.New("这个分组已经不在了")
		}
		d.Groups[i] = g
		if g.Single { // 改成单选：只留排在最前面的那个
			for _, s := range d.Schemes {
				if s.Group == g.ID && s.On {
					d.turnOn(s.ID)
					break
				}
			}
		}
		return nil
	})
	return g.ID, err
}

// RemoveGroup 删除分组，里面的方案移到分组外面。
func (m *Manager) RemoveGroup(id string) error {
	return m.change(func(d *data) error {
		d.Groups = slices.DeleteFunc(d.Groups, func(g Group) bool { return g.ID == id })
		for i := range d.Schemes {
			if d.Schemes[i].Group == id {
				d.Schemes[i].Group = ""
			}
		}
		return nil
	})
}

// MoveGroup 把分组往上或往下挪。
func (m *Manager) MoveGroup(id string, by int) error {
	return m.change(func(d *data) error {
		i := slices.IndexFunc(d.Groups, func(g Group) bool { return g.ID == id })
		if j := i + by; i >= 0 && j >= 0 && j < len(d.Groups) {
			d.Groups[i], d.Groups[j] = d.Groups[j], d.Groups[i]
		}
		return nil
	})
}

// Apply 把勾选的方案写进 hosts 文件。没有变化时什么都不做，也不会要求授权。
func (m *Manager) Apply() error {
	return m.rewrite(func(raw []byte) []byte {
		next, _ := compose(raw, m.Schemes())
		return next
	})
}

// SaveSystem 修改文件里不归本应用管的内容，同时应用勾选的方案。
func (m *Manager) SaveSystem(text string) error {
	return m.rewrite(func(raw []byte) []byte {
		text := strings.ReplaceAll(text, "\r\n", "\n")
		if bytes.Contains(raw, []byte("\r\n")) || (len(raw) == 0 && filepath.Separator == '\\') {
			text = strings.ReplaceAll(text, "\n", "\r\n")
		}
		next, _ := compose(append(bytes.Clone(bom(raw)), base([]byte(text))...), m.Schemes())
		return next
	})
}

func (m *Manager) rewrite(fn func(raw []byte) []byte) error {
	if !m.writing.TryLock() {
		return ErrBusy
	}
	defer m.writing.Unlock()
	raw, err := m.read()
	if err != nil {
		return fmt.Errorf("读不了 hosts 文件：%w", err)
	}
	next := fn(raw)
	if bytes.Equal(raw, next) {
		return nil
	}
	if err := m.backup(raw); err != nil {
		return fmt.Errorf("备份失败，没有改动 hosts：%w", err)
	}
	if err := m.write(raw, next); err != nil {
		return err
	}
	if got, err := m.read(); err != nil || !bytes.Equal(got, next) {
		return errors.New("写入之后内容又变了，可能被安全软件拦下了。请在它的设置里允许修改 hosts 文件")
	}
	m.Flush()
	m.OnChange()
	return nil
}

func (m *Manager) write(old, next []byte) error {
	// 有写权限就直接写。原地写，不换文件：换文件要有目录的写权限，还会丢掉原来的权限设置。
	if m.writable() {
		return writeInPlace(m.Path, next)
	}
	tmp, err := os.CreateTemp(m.dir, "apply-*.tmp") // 权限是 0600，别的用户改不了
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(next)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return m.Elevated.Write(m.Path, tmp.Name(), sum(next), sum(old))
}

func writeInPlace(path string, content []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err == nil {
		err = f.Truncate(int64(len(content)))
	}
	return errors.Join(err, f.Sync(), f.Close())
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Grant 让当前用户以后写 hosts 不再需要授权，或者收回。只影响这一个文件。
func (m *Manager) Grant(allow bool) error {
	if !m.writing.TryLock() {
		return ErrBusy
	}
	defer m.writing.Unlock()
	if err := m.Elevated.Grant(m.Path, allow); err != nil {
		return err
	}
	m.OnChange()
	if m.writable() != allow {
		return errors.New("系统没有接受这项权限设置，可能被安全软件拦下了")
	}
	return nil
}

// --- 备份 ---

const (
	originalBackup = "original.hosts"
	keepBackups    = 30
)

func (m *Manager) backupDir() string { return filepath.Join(m.dir, "backups") }

func (m *Manager) backup(raw []byte) error {
	dir := m.backupDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, originalBackup)); errors.Is(err, os.ErrNotExist) {
		return store.WriteFileAtomic(filepath.Join(dir, originalBackup), raw)
	}
	list := m.Backups()
	for _, b := range list { // 和已有的某一份一样就不用再存
		if old, err := os.ReadFile(filepath.Join(dir, b.Name)); err == nil && bytes.Equal(old, raw) {
			return nil
		}
	}
	if err := store.WriteFileAtomic(filepath.Join(dir, time.Now().Format("20060102-150405.000")+".hosts"), raw); err != nil {
		return err
	}
	n := 1
	for _, b := range list {
		if b.Original {
			continue
		}
		if n++; n > keepBackups {
			_ = os.Remove(filepath.Join(dir, b.Name))
		}
	}
	return nil
}

// Backups 列出备份，新的在前。
func (m *Manager) Backups() []Backup {
	out := []Backup{}
	files, _ := os.ReadDir(m.backupDir())
	for _, f := range files {
		info, err := f.Info()
		if err != nil || f.IsDir() || filepath.Ext(f.Name()) != ".hosts" {
			continue
		}
		out = append(out, Backup{Name: f.Name(), Time: info.ModTime().UnixMilli(), Size: info.Size(), Original: f.Name() == originalBackup})
	}
	slices.SortFunc(out, func(a, b Backup) int {
		if a.Original != b.Original { // 最初的那份固定在最后
			if a.Original {
				return 1
			}
			return -1
		}
		return strings.Compare(b.Name, a.Name)
	})
	return out
}

func (m *Manager) readBackup(name string) ([]byte, error) {
	if name != filepath.Base(name) || filepath.Ext(name) != ".hosts" {
		return nil, errors.New("没有这份备份")
	}
	return os.ReadFile(filepath.Join(m.backupDir(), name))
}

// BackupText 返回一份备份的内容。
func (m *Manager) BackupText(name string) (string, error) {
	raw, err := m.readBackup(name)
	return decode(raw), err
}

// Restore 把 hosts 文件还原成某一份备份，勾选也跟着变成当时的样子。
func (m *Manager) Restore(name string) error {
	raw, err := m.readBackup(name)
	if err != nil {
		return err
	}
	if err := m.rewrite(func([]byte) []byte { return raw }); err != nil {
		return err
	}
	on := namesIn(raw)
	return m.change(func(d *data) error {
		for i := range d.Schemes {
			d.Schemes[i].On = on[oneLine(d.Schemes[i].Name)]
		}
		return nil
	})
}

// --- 远程方案 ---

const maxRemote = 8 << 20

// Fetch 从方案的地址更新内容。只改方案，写进文件用 Apply。
func (m *Manager) Fetch(ctx context.Context, id string) error {
	d := m.snapshot()
	s, err := d.scheme(id)
	if err != nil {
		return err
	}
	if s.URL == "" {
		return errors.New("这套方案没有填地址")
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return err
	}
	resp, err := m.Client.Do(req)
	if err != nil {
		return fmt.Errorf("下载失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败：服务器返回 %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRemote+1))
	if err != nil {
		return fmt.Errorf("下载失败：%w", err)
	}
	if len(raw) > maxRemote {
		return errors.New("文件超过 8 MB，不像是 hosts 文件")
	}
	text := decode(raw)
	if !looksLikeHosts(text) {
		return errors.New("这个地址给的不是 hosts 文件")
	}
	return m.change(func(d *data) error {
		cur, err := d.scheme(id)
		if err != nil {
			return err
		}
		cur.Content, cur.Fetched = text, time.Now().UnixMilli()
		return nil
	})
}

// looksLikeHosts 看有效的行是不是占多数，挡住登录页、错误页这类内容。
func looksLikeHosts(text string) bool {
	good, bad := 0, 0
	for line := range strings.SplitSeq(text, "\n") {
		switch e := parseLine(strings.TrimSpace(line)); {
		case e.blank:
		case e.invalid != "":
			bad++
		default:
			good++
		}
	}
	return good > 0 && good >= bad
}
