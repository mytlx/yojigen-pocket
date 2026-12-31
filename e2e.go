//go:build e2e

package main

// 只有带 -tags e2e 构建时才启用自动化接口和下面的测试钩子，用于端到端测试，不进入正式版本。
import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/hosts"
	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/providers"
)

var lastShot atomic.Pointer[Shot]

// E2E 是测试钩子：模拟「带着选中的文字唤出」等只能靠真实按键触发的流程。
type E2E struct{ a *App }

func init() {
	allowSecondInstance = true
	providers.ForceFeatures["wintools"] = true // 在 macOS 上也能测 Windows 工具页的搜索
	providers.ForceFeatures["pin"] = true      // 窗口置顶的设置页（置顶本身只有 Windows 能做）
	bindExtra = func(a *App) { mygo.Bind(&E2E{a: a}) }
	sendPaste = func() error { pastes.Add(1); return nil }
	menuHook = func(entries []MenuEntry) int {
		fakeMenu.Lock()
		defer fakeMenu.Unlock()
		fakeMenu.last = entries
		pick := fakeMenu.pick
		fakeMenu.pick = ""
		for i, m := range entries {
			if pick != "" && m.Label == pick && !m.Disabled {
				return i
			}
		}
		return -1
	}
	secrets = &memorySecrets{m: map[string][]byte{}}
	showReminder = func(id, title, body string) {
		shownReminders.mu.Lock()
		defer shownReminders.mu.Unlock()
		shownReminders.ids = append(shownReminders.ids, id)
		shownReminders.log = append(shownReminders.log, title+"｜"+body)
	}
	hostsSetup = func(a *App, m *hosts.Manager) {
		m.Path, m.Elevated, m.Flush = filepath.Join(a.paths.Data, "fake-hosts"), fakeAuth, func() {}
		_ = os.MkdirAll(a.paths.Data, 0o755)
		_ = os.WriteFile(m.Path, []byte("127.0.0.1 localhost\n10.9.9.9 old.example.com\n"), 0o444)
	}
}

// hostsAuth 代替系统的授权框，写的是测试目录里的假 hosts 文件。
type hostsAuth struct {
	count  atomic.Int64
	refuse atomic.Bool
}

var fakeAuth = &hostsAuth{}

func (h *hostsAuth) Write(path, src, _, _ string) error {
	h.count.Add(1)
	if h.refuse.Load() {
		return hosts.ErrCanceled
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	_ = os.Chmod(path, 0o644)
	defer os.Chmod(path, 0o444)
	return os.WriteFile(path, data, 0o644)
}

func (h *hostsAuth) Grant(path string, allow bool) error {
	h.count.Add(1)
	if allow {
		return os.Chmod(path, 0o644)
	}
	return os.Chmod(path, 0o444)
}

var shownReminders struct {
	mu  sync.Mutex
	ids []string
	log []string
}

// Reminders 返回弹过的提醒（测试里只记录，不真的弹通知）。
func (e *E2E) Reminders() []string {
	shownReminders.mu.Lock()
	defer shownReminders.mu.Unlock()
	return append([]string{}, shownReminders.log...)
}

// ClickReminder 当作点了第 i 条提醒的通知。
func (e *E2E) ClickReminder(i int) {
	shownReminders.mu.Lock()
	id := shownReminders.ids[i]
	shownReminders.mu.Unlock()
	e.a.openReminder(id)
}

// HostsAuth 设置假授权框接不接受，返回到现在为止弹过几次。
func (e *E2E) HostsAuth(refuse bool) int64 {
	fakeAuth.refuse.Store(refuse)
	return fakeAuth.count.Load()
}

// memorySecrets 代替系统的凭据管理器：测试既不能读到用户真实的密钥（会发出收费的请求），也不能改掉它们。
type memorySecrets struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (s *memorySecrets) Get(name string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[name], nil
}

func (s *memorySecrets) Set(name string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[name] = value
	return nil
}

func (s *memorySecrets) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, name)
	return nil
}

// Summon 像热键唤出一样显示主窗口，text 当作读到的选中文字。
func (e *E2E) Summon(text string) {
	if text != "" {
		e.a.pendingPayload.Store(e.a.payloads.put(core.Payload{Kind: core.PayloadText, Text: text, Source: "selection"}))
	}
	e.a.showPanel("")
}

// SummonFiles 像在文件管理器里选中文件后唤出一样，带着这些文件显示主窗口。
func (e *E2E) SummonFiles(paths []string) {
	e.a.pendingPayload.Store(e.a.payloads.put(core.Payload{Kind: core.PayloadFiles, Files: paths, Source: "selection"}))
	e.a.showPanel("")
}

// Hotkey 像按下某个命令的直达热键一样执行它。
func (e *E2E) Hotkey(id string) { e.a.runByHotkey(id) }

// ReadClipboard 读取当前系统剪贴板文字（供端到端测试校验复制结果，不借道无权限扩展）。
func (e *E2E) ReadClipboard() string { return mygo.Clipboard.ReadText() }

// Selection 通过辅助功能接口读取当前选中的文字（只读）。
func (e *E2E) Selection() map[string]any {
	text, ok := platform.SelectedText()
	return map[string]any{"text": text, "ok": ok, "trusted": platform.AccessibilityTrusted()}
}

// CopyImage 把一张图片放进剪贴板。
func (e *E2E) CopyImage(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return mygo.Clipboard.WriteImage(data)
}

// SetSelection 设定之后「读到的选中文字」，不去碰真实的前台应用。
func (e *E2E) SetSelection(text string) {
	e.a.selectionHook = func() string { return text }
}

// Resume 模拟截图期间收起主窗口、截完原样显示回来。
func (e *E2E) Resume() {
	e.a.hidePanel()
	e.a.resumePanel()
}

// ShowOCR 像截图命令结束后那样进入识别页。
func (e *E2E) ShowOCR(args map[string]string) { e.a.showOCR(args) }

// PanelPosition 返回主窗口的位置。
func (e *E2E) PanelPosition() []int {
	x, y := e.a.panel.Position()
	return []int{x, y}
}

// FakeScreen 让截图用一张画好的画面，不读真实的屏幕（测试构建没有「屏幕录制」权限也能测）。
func (e *E2E) FakeScreen() {
	e.a.shooter.grab = func(id int64) (*platform.Frame, error) {
		for _, d := range mygo.Screen.Displays() {
			if d.ID != id {
				continue
			}
			w, h := int(float64(d.Bounds.Width)*d.ScaleFactor), int(float64(d.Bounds.Height)*d.ScaleFactor)
			f := &platform.Frame{Width: w, Height: h, Pix: make([]byte, w*h*4)}
			for y := range h {
				for x := range w {
					// 每个像素的颜色由位置决定，截下来的图能核对是不是选的那一块。
					copy(f.Pix[(y*w+x)*4:], []byte{byte(x/8 + y/8), byte(y / 4), byte(x / 8), 255})
				}
			}
			return f, nil
		}
		return nil, errors.New("没有这个显示器")
	}
}

// Shoot 开始截图，完成后照常处理。跳过权限检查：画面是假的，不需要「屏幕录制」。
func (e *E2E) Shoot(action string) {
	go func() {
		shot, err := e.a.captureScreen(context.Background(), action)
		lastShot.Store(&shot)
		if err == nil && shot.Path != "" {
			e.a.useShot(shot)
		}
	}()
}

// LastShot 返回上一次截图的用法和文件，取出后清掉。
func (e *E2E) LastShot() []string {
	s := lastShot.Swap(nil)
	if s == nil {
		return nil
	}
	return []string{s.Action, s.Path}
}

// Displays 返回每个显示器的位置和大小。
func (e *E2E) Displays() [][]int {
	var out [][]int
	for _, d := range mygo.Screen.Displays() {
		out = append(out, []int{d.Bounds.X, d.Bounds.Y, d.Bounds.Width, d.Bounds.Height})
	}
	return out
}

var pastes atomic.Int64

// AddClip 直接往剪贴板历史里放一条，不碰系统剪贴板。kind 是 text、image（image 给图片的路径）或 files。
func (e *E2E) AddClip(kind, text, image string, files []string, app string, minutesAgo int) error {
	entry := providers.ClipEntry{Kind: kind, Text: text, Files: files, App: app, Time: time.Now().Add(-time.Duration(minutesAgo) * time.Minute)}
	var data []byte
	if kind == "image" {
		var err error
		if data, err = os.ReadFile(image); err != nil {
			return err
		}
	}
	return e.a.clipboard.Put(entry, data)
}

// Pastes 返回「粘贴到前台窗口」被调用了几次（测试里不真的发按键）。
func (e *E2E) Pastes() int64 { return pastes.Load() }

// fakeMenu 记下弹出的系统菜单，并替人选一项。
var fakeMenu struct {
	sync.Mutex
	pick string
	last []MenuEntry
}

// PickMenu 让下一次弹出的系统菜单选中这一项（按名字）；空字符串表示不选，直接关掉。
func (e *E2E) PickMenu(label string) {
	fakeMenu.Lock()
	defer fakeMenu.Unlock()
	fakeMenu.pick, fakeMenu.last = label, nil
}

// LastMenu 返回上一次弹出的系统菜单里的各项。
func (e *E2E) LastMenu() []MenuEntry {
	fakeMenu.Lock()
	defer fakeMenu.Unlock()
	return fakeMenu.last
}

// Bounds 返回一个窗口的位置和大小。
func (e *E2E) Bounds(id int) []int {
	w := mygo.WindowByID(id)
	if w == nil {
		return nil
	}
	b := w.Bounds()
	return []int{b.X, b.Y, b.Width, b.Height}
}

// TimeSummon 走一遍真实的唤出路径并计时（毫秒）：读取选中文字用辅助功能接口，只读，不发按键。
func (e *E2E) TimeSummon() map[string]int64 {
	e.a.hidePanel()
	time.Sleep(150 * time.Millisecond)
	hook := e.a.selectionHook
	e.a.selectionHook = nil
	defer func() { e.a.selectionHook = hook }()
	t0 := time.Now()
	text := e.a.captureSelection()
	t1 := time.Now()
	e.a.showPanel("")
	t2 := time.Now()
	return map[string]int64{"start": t0.UnixMilli(), "capture": t1.Sub(t0).Milliseconds(), "show": t2.Sub(t1).Milliseconds(), "len": int64(len(text))}
}

// SlowSummon 走真实的热键唤出路径，但把“模拟复制”换成等一会儿再返回 text：
// 用来验证读选中文字慢的时候，窗口也是立刻出现、内容随后补上。
func (e *E2E) SlowSummon(text string, delayMs int) {
	e.a.hidePanel()
	hook := e.a.selectionHook
	e.a.selectionHook = nil
	e.a.selectionSlowHook = func() string {
		time.Sleep(time.Duration(delayMs) * time.Millisecond)
		return text
	}
	go func() {
		time.Sleep(time.Duration(delayMs+400) * time.Millisecond)
		e.a.selectionSlowHook, e.a.selectionHook = nil, hook
	}()
	e.a.togglePanel()
}

// TrayEntry 是托盘菜单里的一项。
type TrayEntry struct {
	Label   string `json:"label"`
	Checked bool   `json:"checked,omitempty"`
}

// TrayMenu 返回托盘菜单现在的各项（分隔线不算）。
func (e *E2E) TrayMenu() []TrayEntry {
	e.a.trayMu.Lock()
	defer e.a.trayMu.Unlock()
	var out []TrayEntry
	for _, it := range e.a.trayItems {
		if it.Type != mygo.MenuItemSeparator && it.Label != "" {
			out = append(out, TrayEntry{it.Label, it.Checked})
		}
	}
	return out
}

// ClickTray 像点了托盘菜单里的一项那样执行它：勾选项先翻转再调用，和真菜单一样。
func (e *E2E) ClickTray(label string) bool {
	e.a.trayMu.Lock()
	var hit *mygo.MenuItem
	for _, it := range e.a.trayItems {
		if it.Label == label && it.Click != nil {
			hit = it
		}
	}
	e.a.trayMu.Unlock()
	if hit == nil {
		return false
	}
	if hit.Type == mygo.MenuItemCheckbox {
		hit.Checked = !hit.Checked
	}
	hit.Click(hit, nil)
	return true
}

// FakeFront 让屏蔽名单当作前台是这个程序；空字符串恢复成读真的前台。
func (e *E2E) FakeFront(name string) {
	if name == "" {
		e.a.frontHook.Store(nil)
		e.a.syncBlockedApp()
		return
	}
	e.a.frontHook.Store(&platform.App{Name: name})
	e.a.syncBlockedApp()
}

// Hotkeys 返回现在注册着的全局快捷键。
func (e *E2E) Hotkeys() []string {
	e.a.hotkeyMu.Lock()
	defer e.a.hotkeyMu.Unlock()
	out := make([]string, 0, len(e.a.regByID))
	for _, accel := range e.a.regByID {
		out = append(out, accel)
	}
	return out
}

// HotkeysSuspended 报告全局热键是不是暂停着（设置里正在录快捷键）。
func (e *E2E) HotkeysSuspended() bool {
	e.a.hotkeyMu.Lock()
	defer e.a.hotkeyMu.Unlock()
	return e.a.hotkeysSuspended
}

// recordingInjector 只记录、不发送：端到端测试里连点器和宏用它，不会碰到真实的鼠标键盘。
type recordingInjector struct {
	mu  sync.Mutex
	log []string
}

func (r *recordingInjector) add(s string) {
	r.mu.Lock()
	r.log = append(r.log, s)
	r.mu.Unlock()
}
func (r *recordingInjector) MousePos() (int, int, bool) { return 640, 360, true }
func (r *recordingInjector) MouseMove(x, y int) error {
	r.add(fmt.Sprintf("move %d,%d", x, y))
	return nil
}
func (r *recordingInjector) MouseButton(b string, down bool, n int) error {
	r.add(fmt.Sprintf("%s %v #%d", b, down, n))
	return nil
}
func (r *recordingInjector) MouseScroll(lines int) error {
	r.add(fmt.Sprintf("scroll %d", lines))
	return nil
}
func (r *recordingInjector) Key(code string, down bool) error {
	r.add(fmt.Sprintf("key %s %v", code, down))
	return nil
}
func (r *recordingInjector) Text(s string) error { r.add("text " + s); return nil }

// FakeInput 把连点器和宏的输入换成只记录的假实现，返回是否已经换上。
func (e *E2E) FakeInput() bool {
	e.a.auto.stop()
	e.a.auto.inject = &recordingInjector{}
	_, ok := e.a.auto.inject.(*recordingInjector)
	return ok
}

// InputLog 返回假实现记下的全部输入，并清空。
func (e *E2E) InputLog() []string {
	r, ok := e.a.auto.inject.(*recordingInjector)
	if !ok {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.log
	r.log = nil
	return out
}

// BackendRunning 报告一个扩展的后端进程是不是开着。
func (e *E2E) BackendRunning(id string) bool { return e.a.pluginHost.backendRunning(id) }

// ImportDict 从一个目录里安装全部离线词库，代替弹出来的文件选择框。
func (e *E2E) ImportDict(dir string) error {
	for _, st := range e.a.dict.Status() {
		var files []string
		for _, s := range st.Sources {
			files = append(files, filepath.Join(dir, s.Name))
		}
		if err := e.a.dict.Import(st.ID, files, nil); err != nil {
			return err
		}
	}
	return nil
}
