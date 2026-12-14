// Package dict 是离线词典：英汉词条、近义词、例句、汉英词条四个词库。
// 词库不随应用带，用户在设置里下载（或导入自己下载好的文件），处理成本机的索引文件之后查词不联网。
package dict

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

// Source 是一个词库要下载的文件。
type Source struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Size     int64  `json:"size"` // 大约多大，没有拿到长度时用来算进度
	Optional bool   `json:"optional,omitempty"`
	sha256   string // 内容固定的文件校验摘要；每天更新的只能检查格式
}

// pack 是一个词库。
type pack struct {
	id, name, desc, license, home string
	sources                       []Source
	outputs                       []string
	build                         func(ctx context.Context, src map[string]string, dir string) (int, error)
}

// ECDICT 固定在一个提交上：内容不变，摘要对得上，走镜像下载也不怕被换掉。
const ecdictBase = "https://raw.githubusercontent.com/skywind3000/ECDICT/39cfb9672c0906b63569e0453c2e6abfb9ab182a/"

var packs = []pack{
	{
		id: "ecdict", name: "英汉词典", desc: "77 万词条：音标、释义、词形变化、考试和词频标记，另有词根词缀和近义词辨析", license: "ECDICT · MIT", home: "https://github.com/skywind3000/ECDICT",
		sources: []Source{
			{Name: "ecdict.csv", URL: ecdictBase + "ecdict.csv", Size: 66009548, sha256: "d1ecbdf9ee2b920afb6f430ca6b6bb9f559588cf0dff86e04bd255f9390843cc"},
			{Name: "wordroot.txt", URL: ecdictBase + "wordroot.txt", Size: 370702, Optional: true, sha256: "4b400dc5980e4a362fa12c7a49b326bb621c4e6bebd5f37146fbdcbe9db6bb6e"},
			{Name: "resemble.txt", URL: ecdictBase + "resemble.txt", Size: 529302, Optional: true, sha256: "925cb321dd3871f13fa2e00d288e28a5e544525bb8860b916c0d8c2341e80ecc"},
		},
		outputs: []string{fileECDICT, fileRoots, fileResemble}, build: buildECDICT,
	},
	{
		id: "wordnet", name: "近义词与英文释义", desc: "15 万个词的同义词、反义词、英英释义和用法例句", license: "WordNet 3.1 · WordNet 许可", home: "https://wordnet.princeton.edu/",
		sources: []Source{{Name: "wn3.1.dict.tar.gz", URL: "https://wordnetcode.princeton.edu/wn3.1.dict.tar.gz", Size: 16358468, sha256: "3f7d8be8ef6ecc7167d39b10d66954ec734280b5bdcd57f7d9eafe429d11c22a"}},
		outputs: []string{fileWordNet}, build: buildWordNet,
	},
	{
		id: "examples", name: "中英例句", desc: "几万条中英对照的句子，查英文和中文都能用", license: "Tatoeba · CC BY 2.0", home: "https://tatoeba.org/",
		sources: []Source{
			{Name: "eng-cmn_links.tsv.bz2", URL: "https://downloads.tatoeba.org/exports/per_language/eng/eng-cmn_links.tsv.bz2", Size: 482563},
			{Name: "cmn_sentences.tsv.bz2", URL: "https://downloads.tatoeba.org/exports/per_language/cmn/cmn_sentences.tsv.bz2", Size: 1261523},
			{Name: "eng_sentences.tsv.bz2", URL: "https://downloads.tatoeba.org/exports/per_language/eng/eng_sentences.tsv.bz2", Size: 24971714},
		},
		outputs: []string{fileExamples, fileExamplesOld}, build: buildExamples,
	},
	{
		id: "cedict", name: "汉英词典", desc: "12 万个中文词的拼音、繁简写法和英文释义", license: "CC-CEDICT · CC BY-SA 4.0", home: "https://cc-cedict.org/",
		sources: []Source{{Name: "cedict_1_0_ts_utf-8_mdbg.txt.gz", URL: "https://www.mdbg.net/chinese/export/cedict/cedict_1_0_ts_utf-8_mdbg.txt.gz", Size: 3990478}},
		outputs: []string{fileCEDICT}, build: buildCEDICT,
	},
}

func packByID(id string) *pack {
	for i := range packs {
		if packs[i].id == id {
			return &packs[i]
		}
	}
	return nil
}

// Status 是一个词库的状态。
type Status struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Desc      string   `json:"desc"`
	License   string   `json:"license"`
	Home      string   `json:"home"`
	Sources   []Source `json:"sources"`
	Installed bool     `json:"installed"`
	Count     int      `json:"count,omitempty"`
	Bytes     int64    `json:"bytes,omitempty"`     // 占用的磁盘空间
	UpdatedAt int64    `json:"updatedAt,omitempty"` // 毫秒
	Phase     string   `json:"phase,omitempty"`     // 正在做的事：wait | download | build
	Done      int64    `json:"done,omitempty"`
	Total     int64    `json:"total,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// meta 记在 <词库>.json 里，有它才算装好了。
type meta struct {
	Count     int   `json:"count"`
	UpdatedAt int64 `json:"updatedAt"`
}

type job struct {
	phase       string
	done, total int64
	cancel      context.CancelFunc
}

// Manager 管理装在 dir 里的词库。
type Manager struct {
	dir   string
	cache string
	// Client 是下载用的客户端。
	Client *http.Client
	// Resolve 给出一个地址的几个下载地址（镜像在前）。
	Resolve func(url string) []string
	// OnChange 在安装状态变化时调用，进度变化不会太密。
	OnChange func()

	mu       sync.RWMutex // 保护打开的词库文件：查词读锁，换文件写锁
	ecdict   *table
	cedict   *table
	wordnet  *table
	examples *table
	small    *lazyExtras
	closed   bool

	jobMu   sync.Mutex
	jobs    map[string]*job
	errs    map[string]string
	lastOut time.Time
	buildMu sync.Mutex // 一次只处理一个词库：处理英汉词典要用两三百 MB 内存
}

// New 打开 dir 里已经装好的词库；下载的临时文件放在 cache 里。
func New(dir, cache string) *Manager {
	m := &Manager{dir: dir, cache: cache, jobs: map[string]*job{}, errs: map[string]string{}, small: &lazyExtras{}}
	m.reopen()
	return m
}

// Upgrade 把旧版装的词库换成新的格式。在后台做，设好 OnChange 之后调用。
func (m *Manager) Upgrade() {
	if m.oldExamples() {
		go m.upgradeExamples()
	}
}

// reopen 重新打开词库文件。坏掉的当作没装，错误记在状态里。
func (m *Manager) reopen() {
	m.closeLocked()
	open := func(id, file string) *table {
		if !m.installed(id) || (id == "examples" && m.oldExamples()) {
			return nil
		}
		t, err := openTable(filepath.Join(m.dir, file))
		if err != nil {
			m.setError(id, err.Error())
			return nil
		}
		return t
	}
	m.ecdict = open("ecdict", fileECDICT)
	m.wordnet = open("wordnet", fileWordNet)
	m.cedict = open("cedict", fileCEDICT)
	m.examples = open("examples", fileExamples)
	m.small = &lazyExtras{}
}

func (m *Manager) closeLocked() {
	for _, t := range []*table{m.ecdict, m.wordnet, m.cedict, m.examples} {
		if t != nil {
			t.close()
		}
	}
	m.ecdict, m.wordnet, m.cedict, m.examples = nil, nil, nil, nil
}

// Close 关掉打开的文件，停下正在下载的。
func (m *Manager) Close() {
	m.jobMu.Lock()
	for _, j := range m.jobs {
		j.cancel()
	}
	m.jobMu.Unlock()
	m.mu.Lock()
	m.closeLocked()
	m.closed = true
	m.mu.Unlock()
}

func (m *Manager) metaFile(id string) string { return filepath.Join(m.dir, id+".json") }

func (m *Manager) readMeta(id string) (meta, bool) {
	var v meta
	data, err := os.ReadFile(m.metaFile(id))
	return v, err == nil && json.Unmarshal(data, &v) == nil
}

func (m *Manager) installed(id string) bool { _, ok := m.readMeta(id); return ok }

func (m *Manager) setError(id, text string) {
	m.jobMu.Lock()
	defer m.jobMu.Unlock()
	if text == "" {
		delete(m.errs, id)
	} else {
		m.errs[id] = text
	}
}

// Status 列出全部词库。
func (m *Manager) Status() []Status {
	m.jobMu.Lock()
	defer m.jobMu.Unlock()
	out := make([]Status, 0, len(packs))
	for _, p := range packs {
		s := Status{ID: p.id, Name: p.name, Desc: p.desc, License: p.license, Home: p.home, Sources: p.sources, Error: m.errs[p.id]}
		if v, ok := m.readMeta(p.id); ok {
			s.Installed, s.Count, s.UpdatedAt = true, v.Count, v.UpdatedAt
			for _, f := range p.outputs {
				if st, err := os.Stat(filepath.Join(m.dir, f)); err == nil {
					s.Bytes += st.Size()
				}
			}
		}
		if j := m.jobs[p.id]; j != nil {
			s.Phase, s.Done, s.Total = j.phase, j.done, j.total
		}
		out = append(out, s)
	}
	return out
}

// changed 通知状态变了；force 为假时一秒最多几次。
func (m *Manager) changed(force bool) {
	m.jobMu.Lock()
	if !force && time.Since(m.lastOut) < 200*time.Millisecond {
		m.jobMu.Unlock()
		return
	}
	m.lastOut = time.Now()
	m.jobMu.Unlock()
	if m.OnChange != nil {
		m.OnChange()
	}
}

func (m *Manager) progress(id, phase string, done, total int64) {
	m.jobMu.Lock()
	j := m.jobs[id]
	force := false
	if j != nil {
		force = j.phase != phase
		j.phase, j.done, j.total = phase, done, total
	}
	m.jobMu.Unlock()
	if j != nil {
		m.changed(force)
	}
}

// begin 登记一个任务；同一个词库不能同时装两次。
func (m *Manager) begin(id string) (context.Context, func(error), error) {
	m.jobMu.Lock()
	defer m.jobMu.Unlock()
	if m.jobs[id] != nil {
		return nil, nil, errors.New("这个词库正在安装")
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.jobs[id] = &job{phase: "wait", cancel: cancel}
	delete(m.errs, id)
	return ctx, func(err error) {
		stopped := ctx.Err() != nil
		cancel()
		m.jobMu.Lock()
		delete(m.jobs, id)
		if err != nil && !stopped {
			m.errs[id] = err.Error()
		}
		m.jobMu.Unlock()
		m.changed(true)
	}, nil
}

// Install 在后台下载并安装一个词库，进度看 Status。done 在结束时调用（可以为空）。
func (m *Manager) Install(id string, done func(error)) error {
	p := packByID(id)
	if p == nil {
		return fmt.Errorf("没有这个词库：%s", id)
	}
	ctx, finish, err := m.begin(id)
	if err != nil {
		return err
	}
	m.changed(true)
	go func() {
		err := m.install(ctx, p)
		finish(err)
		if done != nil {
			done(err)
		}
	}()
	return nil
}

func (m *Manager) install(ctx context.Context, p *pack) error {
	dir := filepath.Join(m.cache, "dict", p.id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var total int64
	for _, s := range p.sources {
		total += s.Size
	}
	files := map[string]string{}
	var before int64
	for _, s := range p.sources {
		path := filepath.Join(dir, s.Name)
		m.progress(p.id, "download", before, total) // 连上之前也要看得出在下载
		err := m.download(ctx, s, path, func(n int64) { m.progress(p.id, "download", before+n, total) })
		if err != nil {
			if s.Optional && ctx.Err() == nil {
				continue
			}
			return err
		}
		files[s.Name] = path
		before += s.Size
	}
	if err := m.build(ctx, p, files); err != nil {
		// 下载到的内容处理不了，留着也没用，下次重新下。
		if ctx.Err() == nil {
			_ = os.RemoveAll(dir)
		}
		return err
	}
	_ = os.RemoveAll(dir)
	return nil
}

// build 处理源文件，成功之后换掉原来的词库。
func (m *Manager) build(ctx context.Context, p *pack, files map[string]string) error {
	m.progress(p.id, "wait", 0, 0)
	m.buildMu.Lock()
	defer m.buildMu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m.progress(p.id, "build", 0, 0)
	tmp := filepath.Join(m.dir, ".build-"+p.id)
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	defer debug.FreeOSMemory()
	count, err := p.build(ctx, files, tmp)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(meta{Count: count, UpdatedAt: time.Now().UnixMilli()})

	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeLocked() // Windows 上换不掉打开着的文件
	defer m.reopen()
	_ = os.Remove(m.metaFile(p.id))
	for _, f := range p.outputs {
		dst := filepath.Join(m.dir, f)
		if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(filepath.Join(tmp, f), dst); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.WriteFile(m.metaFile(p.id), data, 0o644)
}

// copySuffix 是浏览器重复下载时加在名字后面的序号：ecdict (1).csv
var copySuffix = regexp.MustCompile(`(?i) ?\(\d+\)`)

// Import 用自己下载好的文件安装。文件按名字认，要和下载地址里的一样。
func (m *Manager) Import(id string, paths []string, done func(error)) error {
	p := packByID(id)
	if p == nil {
		return fmt.Errorf("没有这个词库：%s", id)
	}
	files := map[string]string{}
	for _, path := range paths {
		name := copySuffix.ReplaceAllString(filepath.Base(path), "")
		for _, s := range p.sources {
			if strings.EqualFold(name, s.Name) {
				files[s.Name] = path
			}
		}
	}
	var missing []string
	for _, s := range p.sources {
		if files[s.Name] == "" && !s.Optional {
			missing = append(missing, s.Name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("还缺这些文件：%s", strings.Join(missing, "、"))
	}
	ctx, finish, err := m.begin(id)
	if err != nil {
		return err
	}
	m.changed(true) // 导入大文件要好几秒，进度条马上就要出来
	go func() {
		err := m.build(ctx, p, files)
		finish(err)
		if done != nil {
			done(err)
		}
	}()
	return nil
}

// Cancel 停下正在进行的安装。已经下载的部分留着，下次接着下。
func (m *Manager) Cancel(id string) {
	m.jobMu.Lock()
	defer m.jobMu.Unlock()
	if j := m.jobs[id]; j != nil {
		j.cancel()
	}
}

// Remove 删掉一个词库。
func (m *Manager) Remove(id string) error {
	p := packByID(id)
	if p == nil {
		return fmt.Errorf("没有这个词库：%s", id)
	}
	m.mu.Lock()
	m.closeLocked()
	err := os.Remove(m.metaFile(id))
	if os.IsNotExist(err) {
		err = nil
	}
	for _, f := range p.outputs {
		if e := os.Remove(filepath.Join(m.dir, f)); e != nil && !os.IsNotExist(e) && err == nil {
			err = e
		}
	}
	m.reopen()
	m.mu.Unlock()
	m.setError(id, "")
	m.changed(true)
	return err
}

// Ready 报告有没有装任何一个能查词的词库。
func (m *Manager) Ready() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.ecdict != nil || m.wordnet != nil || m.cedict != nil
}
