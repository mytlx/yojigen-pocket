package main

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/ocr"
	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/providers"
	"yojigen-pocket/internal/store"
	"yojigen-pocket/internal/translate"
)

// --- 独立窗口 ---

// DetachRequest 描述要分离出来的页面：内置功能页，或网页插件。
type DetachRequest struct {
	Feature string            `json:"feature,omitempty"`
	Input   string            `json:"input,omitempty"`
	Args    map[string]string `json:"args,omitempty"`
	URL     string            `json:"url,omitempty"`    // 网页插件的地址
	Plugin  string            `json:"plugin,omitempty"` // 网页插件 ID
	Title   string            `json:"title"`
	Icon    string            `json:"icon,omitempty"`
	Height  int               `json:"height,omitempty"`
	Width   int               `json:"width,omitempty"`
	Mode    string            `json:"mode,omitempty"`    // stealth：摸鱼小窗
	Resized bool              `json:"resized,omitempty"` // 拖主窗口的边缘调整了大小：独立窗口接在主窗口的位置上，大小也一样
}

// WindowInfo 是一个已分离的窗口。
type WindowInfo struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Icon    string `json:"icon,omitempty"`
	Feature string `json:"feature,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Visible bool   `json:"visible"`
}

type detachedWindow struct {
	win  *mygo.Window
	key  string // 同一个功能只开一个窗口
	info WindowInfo
}

// FeatureInputEvent 让已经打开的独立窗口换上新的输入。
type FeatureInputEvent struct {
	Input string            `json:"input"`
	Args  map[string]string `json:"args,omitempty"`
}

func (r DetachRequest) key() string {
	switch {
	case r.Mode == "stealth":
		return "reader-stealth"
	case r.Plugin != "":
		// 一个扩展可以有几个工具，各开各的窗口。
		if tool := r.Args["tool"]; tool != "" && tool != r.Plugin {
			return "plugin-" + r.Plugin + "-" + tool
		}
		return "plugin-" + r.Plugin
	}
	return "feature-" + r.Feature
}

// detach 把功能页分离成独立窗口。同一个功能已经有窗口时，切过去并换上新的输入。
// featureWidths 是需要更宽窗口的功能页分离出来时的宽度。
var featureWidths = map[string]int{"find": 1080, "clipboard": 880, "snippets": 820, "sticky": 760, "calc": 760, "wintools": 820, "pin": 760, "filetype": 860, "macro": 980, "clicker": 820, "inputtest": 1000}

// 独立窗口最小的宽和高。拖主窗口边缘时也只能缩到这么小。
const detachedMinWidth, detachedMinHeight = 420, 300

// dragEdge 算出拖动一条边（或一个角）之后的窗口位置：对面那条边不动。
func dragEdge(r mygo.Rectangle, edge string, dx, dy int) mygo.Rectangle {
	if strings.Contains(edge, "w") {
		dx = min(dx, r.Width-detachedMinWidth)
		r.X, r.Width = r.X+dx, r.Width-dx
	} else if strings.Contains(edge, "e") {
		r.Width = max(r.Width+dx, detachedMinWidth)
	}
	if strings.Contains(edge, "n") {
		dy = min(dy, r.Height-detachedMinHeight)
		r.Y, r.Height = r.Y+dy, r.Height-dy
	} else if strings.Contains(edge, "s") {
		r.Height = max(r.Height+dy, detachedMinHeight)
	}
	return r
}

// endResize 结束拖边缘：主窗口回到拖动之前的位置和大小，之后照常跟随内容。
func (a *App) endResize() {
	a.dragMu.Lock()
	origin := a.resizeOrigin
	a.dragMu.Unlock()
	// 位置变化的通知可能晚一点才到：先记好该在哪，panelMoved 就不会当成用户挪动的。
	a.expectedX.Store(int64(origin.X))
	a.expectedY.Store(int64(origin.Y))
	a.panel.SetBounds(origin)
	a.resizing.Store(false)
}

// modulePages 是有独立页面的内置模块：模块 ID → 功能页的 ID。
var modulePages = map[string]string{"calc": "features:calc", "clipboard": "features:clipboard", "snippets": "features:snippets", "files": "features:find"}

// openModule 带着模块的前缀打开搜索框（没有独立页面的模块）。
func (a *App) openModule(name string) {
	if prefixes := a.config.Get().Modules[name].Prefixes(); len(prefixes) > 0 {
		a.showPanel(prefixes[0] + " ")
		return
	}
	a.showPanel("")
}

func (a *App) detach(req DetachRequest) (int, error) {
	if req.Resized && a.resizing.Load() {
		defer a.endResize()
	}
	if req.Feature == "" && req.URL == "" {
		return 0, errors.New("这个页面不能分离")
	}
	var bounds mygo.Rectangle // 不为空时，独立窗口放在这里
	if req.Resized && a.resizing.Load() {
		bounds = a.panel.Bounds()
	}
	key := req.key()
	a.detachedMu.Lock()
	for id, d := range a.detached {
		if d.key == key {
			a.detachedMu.Unlock()
			if req.Input != "" || len(req.Args) > 0 {
				_ = FeatureInput.Emit(d.win, FeatureInputEvent{Input: req.Input, Args: req.Args})
			}
			if bounds.Width > 0 {
				d.win.SetBounds(bounds)
			}
			a.focusWindow(id)
			a.hidePanel()
			return id, nil
		}
	}
	a.detachedMu.Unlock()

	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	set("f", req.Feature)
	set("q", req.Input)
	set("u", req.URL)
	set("p", req.Plugin)
	set("t", req.Title)
	set("i", req.Icon)
	set("m", req.Mode)
	if req.Height > 0 {
		q.Set("h", strconv.Itoa(req.Height))
	}
	if len(req.Args) > 0 {
		raw, _ := json.Marshal(req.Args)
		q.Set("a", string(raw))
	}
	cfg := a.config.Get()
	glass := platform.GlassSupported()
	opts := mygo.WindowOptions{
		Title:     req.Title,
		URL:       "/feature.html?" + q.Encode(),
		Hidden:    true,
		StateKey:  key,
		MinWidth:  detachedMinWidth,
		MinHeight: detachedMinHeight,
	}
	if req.Mode == "stealth" {
		// 摸鱼小窗：无边框、透明、置顶、不进任务栏，看起来不像一个窗口。
		opts.Frameless, opts.Transparent, opts.AlwaysOnTop, opts.SkipTaskbar, opts.DisableShadow = true, true, true, true, true
		opts.Width, opts.Height, opts.MinWidth, opts.MinHeight = 560, 84, 200, 32
	} else {
		width := max(cfg.Appearance.Width, 640, featureWidths[req.Feature], req.Width)
		height := 600
		if req.Height > 0 {
			height = req.Height + 56
		}
		opts.Width, opts.Height = width, height
		opts.TitleBarStyle = mygo.TitleBarHidden
		opts.Transparent = glass
		if glass && cfg.Appearance.Material != "none" {
			opts.Vibrancy = mygo.VibrancyUnderWindow
		} else {
			opts.BackgroundColor = "light-dark(#f4f5f7, #1d1f24)"
		}
	}
	win := newWindow(opts)
	if req.Plugin != "" {
		a.pluginHost.bindPeerWindow(req.Plugin, win)
	}
	id := win.ID()
	d := &detachedWindow{win: win, key: key, info: WindowInfo{ID: id, Title: req.Title, Icon: req.Icon, Feature: req.Feature, Mode: req.Mode}}
	a.detachedMu.Lock()
	a.detached[id] = d
	a.detachedMu.Unlock()
	if bounds.Width > 0 {
		win.SetBounds(bounds) // 记住的上次的位置和大小这次不用
	}
	shown := make(chan struct{})
	win.OnReadyToShow(func() {
		if req.Mode == "stealth" {
			win.ShowInactive()
		} else {
			win.Show()
			win.Focus()
		}
		a.windowsChanged()
		close(shown)
	})
	win.OnClosed(func() {
		a.detachedMu.Lock()
		delete(a.detached, id)
		a.detachedMu.Unlock()
		if req.Feature == "inputtest" && !a.hasDetachedFeature("inputtest") {
			a.setKeyTestHook(false)
		}
		a.windowsChanged()
	})
	win.OnShow(a.windowsChanged)
	win.OnHide(a.windowsChanged)
	if bounds.Width > 0 {
		// 独立窗口显示出来再收起主窗口，看起来就是同一个窗口。
		select {
		case <-shown:
		case <-time.After(3 * time.Second):
		}
	}
	// 单独弹出剪贴板/文本片段独立窗口时，若主窗口正停留在翻译等工具页，不要把它顶没。
	if !((req.Feature == "clipboard" || req.Feature == "snippets") && a.panelInTool.Load()) {
		a.hidePanel()
	}
	a.updatePolicy()
	return id, nil
}

func (a *App) windowList() []WindowInfo {
	a.detachedMu.Lock()
	defer a.detachedMu.Unlock()
	out := make([]WindowInfo, 0, len(a.detached))
	for _, d := range a.detached {
		info := d.info
		info.Visible = !d.win.IsDestroyed() && d.win.IsVisible()
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (a *App) focusWindow(id int) {
	a.detachedMu.Lock()
	d := a.detached[id]
	a.detachedMu.Unlock()
	if d == nil || d.win.IsDestroyed() {
		return
	}
	d.win.Page().SetMemoryTarget(mygo.MemoryNormal)
	d.win.Page().Resume()
	if d.info.Mode == "stealth" {
		d.win.ShowInactive()
		return
	}
	d.win.Show()
	d.win.Focus()
	mygo.App.Focus()
}

// windowsChanged 通知各个页面和托盘：独立窗口有变化。
func (a *App) windowsChanged() {
	list := a.windowList()
	WindowsChanged.Broadcast(list)
	a.refreshTray(list)
	a.updatePolicy()
}

// updatePolicy 在 macOS 上：有普通窗口（独立功能窗口、设置）开着时出现在程序坞和 ⌘Tab 里，
// 全部关掉后回到只在菜单栏的状态。摸鱼小窗不算。
func (a *App) updatePolicy() {
	if runtime.GOOS != "darwin" {
		return
	}
	regular := a.settings != nil && !a.settings.IsDestroyed()
	for _, w := range a.windowList() {
		if w.Mode != "stealth" {
			regular = true
		}
	}
	want := mygo.ActivationPolicyAccessory
	if regular {
		want = mygo.ActivationPolicyRegular
	}
	if mygo.App.ActivationPolicy() != want {
		mygo.App.SetActivationPolicy(want)
	}
}

// showPanelWithView 显示主窗口并直接进入一个页面（热键、道具库、截图识别等入口）。
func (a *App) showPanelWithView(v *core.View) {
	if v != nil {
		shown := *v
		shown.Icon = a.engine.NormalizeIcon(v.Icon)
		v = &shown
	}
	a.pendingView.Store(v)
	a.showPanel("")
}

// --- 摸鱼阅读 ---

func (a *App) readerWindows() []*detachedWindow {
	a.detachedMu.Lock()
	defer a.detachedMu.Unlock()
	var out []*detachedWindow
	for _, d := range a.detached {
		if d.info.Feature == "reader" {
			out = append(out, d)
		}
	}
	return out
}

// toggleReader 是老板键：有阅读窗口在显示就全部藏起来，否则显示出来；还没有窗口时打开摸鱼小窗。
func (a *App) toggleReader() {
	if a.itemOff(a.config.Get(), "features:reader") {
		return
	}
	wins := a.readerWindows()
	if len(wins) == 0 {
		_, _ = a.detach(DetachRequest{Feature: "reader", Mode: "stealth", Title: "摸鱼阅读", Icon: "svg:book-open"})
		return
	}
	anyVisible := false
	for _, d := range wins {
		if d.win.IsVisible() {
			anyVisible = true
		}
	}
	for _, d := range wins {
		if anyVisible {
			d.win.Hide()
			d.win.Page().SetMemoryTarget(mygo.MemoryLow)
			d.win.Page().Suspend(nil)
		} else {
			d.win.Page().SetMemoryTarget(mygo.MemoryNormal)
			d.win.Page().Resume()
			d.win.ShowInactive()
		}
	}
	if anyVisible {
		debug.FreeOSMemory()
	}
}

// closeStealth 关掉摸鱼小窗。停用摸鱼阅读之后老板键不再响应，藏着的小窗就叫不回来了。
func (a *App) closeStealth() {
	for _, d := range a.readerWindows() {
		if d.info.Mode == "stealth" {
			d.win.Close()
		}
	}
}

// readerCommand 把全局翻页等命令发给正在显示的阅读窗口。
func (a *App) readerCommand(cmd string) {
	if a.itemOff(a.config.Get(), "features:reader") {
		return
	}
	for _, d := range a.readerWindows() {
		if d.win.IsVisible() {
			_ = ReaderCommand.Emit(d.win, cmd)
		}
	}
	if a.panel != nil && a.panel.IsVisible() {
		_ = ReaderCommand.Emit(a.panel, cmd)
	}
}

// --- 截图识别 ---

func cleanupOld(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= keep {
		return
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, n := range names[:len(names)-keep] {
		_ = os.Remove(filepath.Join(dir, n))
	}
}

// secretStore 存放密钥。端到端测试的构建换成内存里的，不碰用户真实的钥匙串。
type secretStore interface {
	Get(name string) ([]byte, error)
	Set(name string, value []byte) error
	Delete(name string) error
}

type mygoSecrets struct{}

func (mygoSecrets) Get(name string) ([]byte, error)    { return mygo.Secrets.Get(name) }
func (mygoSecrets) Set(name string, value []byte) error { return mygo.Secrets.Set(name, value) }
func (mygoSecrets) Delete(name string) error           { return mygo.Secrets.Delete(name) }

var secrets secretStore = mygoSecrets{}

func (a *App) secret(name string) string {
	v, err := secrets.Get(name)
	if err != nil {
		return ""
	}
	return string(v)
}

func (a *App) recognize(ctx context.Context, path string) (ocr.Result, error) {
	cfg := a.config.Get()
	engines := cfg.OCR.EffectiveEngines(cfg.AI)
	var lastErr error
	for i, id := range engines {
		var opts ocr.Options
		if id == "system" {
			opts = ocr.Options{
				Engine:   "system",
				Language: cfg.OCR.Language,
				TempDir:  filepath.Join(a.paths.Cache, "ocr"),
			}
		} else if p, ok := cfg.AI.Find(id); ok {
			opts = ocr.Options{
				Engine:   p.Kind,
				Language: cfg.OCR.Language,
				Model:    a.aiLLMConfig(p),
				TempDir:  filepath.Join(a.paths.Cache, "ocr"),
			}
		} else {
			continue
		}
		res, err := ocr.Recognize(ctx, path, opts)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return ocr.Result{}, ctx.Err()
		}
		if i < len(engines)-1 {
			name := "系统离线"
			if id != "system" {
				name = translate.ProviderName(cfg.AI, id)
			}
			logWarn("ocr", "%s 识别失败，切换下一个引擎：%v", name, err)
		}
	}
	if lastErr != nil {
		return ocr.Result{}, lastErr
	}
	return ocr.Result{}, errors.New("没有可用的文字识别引擎")
}

var errScreenPermission = errors.New("没有「屏幕录制」权限，截不到其他应用的窗口。请在「系统设置 → 隐私与安全性 → 屏幕录制」里允许 Yojigen Pocket，然后重启本应用")

// showOCR 显示主窗口并进入图片文字识别页。截图刚结束时系统会把焦点还给之前的应用，所以给一小段保护时间。
func (a *App) showOCR(args map[string]string) {
	a.blurGrace.Store(time.Now().Add(900 * time.Millisecond).UnixMilli())
	a.showPanelWithView(&core.View{Type: "feature", Feature: "ocr", Title: "图片文字识别", Icon: "svg:scan-text", Args: args})
}

// featureCommands 是功能页之外的命令：截图识别的几种用法、摸鱼阅读的控制。
func (a *App) featureCommands() []*providers.FeatureCommand {
	return []*providers.FeatureCommand{
		{ID: "ocr-capture", Feature: "ocr", Title: "截图识别文字", Icon: "svg:scan-text", Category: "效率工具", Desc: "框选屏幕区域，识别里面的文字",
			Keywords: []string{"ocr", "jt", "jietu", "screenshot", "截图", "截图识别"},
			Run:      a.captureCommand(shotOCR)},
		{ID: "ocr-copy", Feature: "ocr", Title: "截图识别并复制", Icon: "svg:scan-text", Category: "效率工具", Desc: "识别后直接复制文字，不打开窗口",
			Keywords: []string{"ocrc", "jtfz", "截图复制"},
			Run:      a.captureCommand(shotOCRCopy)},
		{ID: "ocr-translate", Feature: "ocr", Title: "截图识别并翻译", Icon: "svg:languages", Category: "效率工具", Desc: "识别后带着文字打开翻译",
			Keywords: []string{"ocrt", "jtfy", "截图翻译"},
			Run:      a.captureCommand(shotTranslate)},
		{ID: "screenshot", Feature: "ocr", Title: "截图到剪贴板", Icon: "svg:crop", Category: "效率工具", Desc: "框选屏幕区域，支持标注、马赛克、贴图、复制、保存与识别文字",
			Keywords: []string{"jp", "jieping", "snip", "capture", "截屏", "屏幕截图"},
			Run:      a.captureCommand(shotCopy)},
		{ID: "screenshot-pin", Feature: "ocr", Title: "截图并贴图", Icon: "svg:pin", Category: "效率工具", Desc: "框选屏幕区域并直接钉在屏幕上悬浮置顶（Snipaste 贴图）",
			Keywords: []string{"tie", "tietu", "snipaste", "pinshot", "贴图", "截图贴图", "屏幕贴图"},
			Run:      a.captureCommand(shotPin)},
		{ID: "pin-clipboard", Feature: "ocr", Title: "贴图剪贴板", Icon: "svg:pin", Category: "效率工具", Desc: "将剪贴板里的图片或文字立刻悬浮贴在屏幕上",
			Keywords: []string{"tie", "tietu", "pinclip", "f3", "剪贴板贴图", "贴图"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				if err := a.pinFromClipboard(); err != nil {
					a.host.Notify("无法贴图", err.Error())
				}
				return nil
			}},
		{ID: "pin-toggle", Feature: "ocr", Title: "隐藏/显示全部贴图", Icon: "svg:eye-off", Category: "效率工具", Desc: "一键收起或恢复屏幕上所有的悬浮贴图",
			Keywords: []string{"pinhide", "贴图隐藏", "贴图显示"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.pinShots.toggleAllVisible()
				return nil
			}},
		{ID: "pin-clear", Feature: "ocr", Title: "关闭全部贴图", Icon: "svg:trash", Category: "效率工具", Desc: "关闭屏幕上全部悬浮贴图窗口",
			Keywords: []string{"pinclear", "清空贴图", "关闭贴图"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.pinShots.closeAll()
				return nil
			}},
		{ID: "sticky-new", Feature: "sticky", Title: "新建便利贴", Icon: "svg:sticky", Category: "效率工具", Desc: "在桌面新建一张可编辑便签，支持自定义底色、收起与穿透",
			Keywords: []string{"blt", "bianlitie", "newsticky", "新建便利贴", "新建便签"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				_, err := a.stickies.create("", "")
				return err
			}},
		{ID: "sticky-clipboard", Feature: "sticky", Title: "剪贴板贴成便利贴", Icon: "svg:sticky", Category: "效率工具", Desc: "把当前剪贴板的文字贴成桌面可编辑便利贴",
			Keywords: []string{"bltc", "贴文字", "剪贴板便利贴"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				_, err := a.stickies.create(strings.TrimSpace(mygo.Clipboard.ReadText()), "")
				return err
			}},
		{ID: "sticky-toggle", Feature: "sticky", Title: "隐藏/显示全部便利贴", Icon: "svg:eye-off", Category: "效率工具", Desc: "一键收起或恢复桌面上全部便利贴",
			Keywords: []string{"blth", "隐藏便利贴", "显示便利贴"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.stickies.toggleAllVisible()
				return nil
			}},
		{ID: "sticky-reset-ct", Feature: "sticky", Title: "取消全部便利贴穿透", Icon: "svg:sticky", Category: "效率工具", Desc: "让所有处于鼠标穿透态的便利贴恢复可点击编辑",
			Keywords: []string{"bltct", "取消穿透", "取消便利贴穿透"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.stickies.resetClickThrough()
				return nil
			}},
		{ID: "reader-stealth", Feature: "reader", Title: "摸鱼小窗", Icon: "svg:book-open", Category: "效率工具", Desc: "以无边框、半透明的小窗继续阅读",
			Keywords: []string{"mymo", "stealth", "小窗"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				_, err := a.detach(DetachRequest{Feature: "reader", Mode: "stealth", Title: "摸鱼阅读", Icon: "svg:book-open"})
				return err
			}},
		{ID: "reader-boss", Feature: "reader", Title: "隐藏/显示阅读器", Icon: "svg:eye-off", Category: "效率工具", Desc: "老板键：一键藏起或叫回阅读窗口",
			Keywords: []string{"boss", "laobanjian", "老板键"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.toggleReader()
				return nil
			}},
		{ID: "reader-autopage", Feature: "reader", Title: "开始/停止自动翻页", Icon: "svg:play", Category: "效率工具", Desc: "摸鱼阅读按设置的间隔自动翻页",
			Keywords: []string{"zdfy", "autopage"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.readerCommand("autopage")
				return nil
			}},
	}
}

// --- 托盘 ---

func (a *App) trayMenu(list []WindowInfo) *mygo.Menu {
	items := []*mygo.MenuItem{
		{Label: "打开 Yojigen Pocket", Click: func(*mygo.MenuItem, *mygo.Window) { a.showPanel("") }},
		{Label: "道具库…", Click: func(*mygo.MenuItem, *mygo.Window) { a.openCatalog() }},
		{Label: "设置…", Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettings("", "") }},
		mygo.Separator(),
		// 打开后一个全局快捷键都不响应，玩游戏、用别的软件的快捷键时用；要用 Pocket 就从这个托盘图标打开。
		{Label: "禁用全部快捷键", Type: mygo.MenuItemCheckbox, Checked: a.config.Get().HotkeysOff,
			Click: func(it *mygo.MenuItem, _ *mygo.Window) { a.setHotkeysOff(it.Checked) }},
		{Label: "暂停剪贴板记录", Type: mygo.MenuItemCheckbox, Checked: a.config.Get().Clipboard.Paused,
			Click: func(it *mygo.MenuItem, _ *mygo.Window) { _ = a.setClipboardPaused(it.Checked) }},
	}
	if runtime.GOOS == "windows" {
		items = append(items, &mygo.MenuItem{
			Label:   "低级键盘钩子（支持 Win+V）",
			Type:    mygo.MenuItemCheckbox,
			Checked: a.config.Get().WinKeyHook,
			Click:   func(it *mygo.MenuItem, _ *mygo.Window) { a.setWinKeyHook(it.Checked) },
		})
	}
	if a.stickies != nil {
		n := a.stickies.openCount()
		label := "桌面便利贴"
		if n > 0 {
			label = fmt.Sprintf("桌面便利贴（%d）", n)
		}
		stickySub := []*mygo.MenuItem{
			{Label: "新建便利贴", Click: func(*mygo.MenuItem, *mygo.Window) { _, _ = a.stickies.create("", "") }},
		}
		if n > 0 {
			stickySub = append(stickySub, &mygo.MenuItem{Label: "隐藏/显示全部便利贴", Click: func(*mygo.MenuItem, *mygo.Window) { a.stickies.toggleAllVisible() }})
		}
		if a.stickies.hasClickThrough() {
			stickySub = append(stickySub, &mygo.MenuItem{Label: "取消全部鼠标穿透", Click: func(*mygo.MenuItem, *mygo.Window) { a.stickies.resetClickThrough() }})
		}
		stickySub = append(stickySub,
			mygo.Separator(),
			&mygo.MenuItem{Label: "管理全部便利贴…", Click: func(*mygo.MenuItem, *mygo.Window) { _ = a.openItem("features:sticky", false) }},
		)
		items = append(items, &mygo.MenuItem{Label: label, Submenu: stickySub})
	}
	if a.pinShots != nil && a.pinShots.count() > 0 {
		n := a.pinShots.count()
		pinSub := []*mygo.MenuItem{
			{Label: "隐藏/显示全部贴图", Click: func(*mygo.MenuItem, *mygo.Window) { a.pinShots.toggleAllVisible() }},
		}
		if a.pinShots.hasClickThrough() {
			pinSub = append(pinSub, &mygo.MenuItem{Label: "取消全部鼠标穿透", Click: func(*mygo.MenuItem, *mygo.Window) { a.pinShots.resetClickThrough() }})
		}
		pinSub = append(pinSub,
			mygo.Separator(),
			&mygo.MenuItem{Label: "关闭全部贴图", Click: func(*mygo.MenuItem, *mygo.Window) { a.pinShots.closeAll() }},
		)
		items = append(items, &mygo.MenuItem{Label: fmt.Sprintf("屏幕贴图（%d）", n), Submenu: pinSub})
	}
	if len(list) > 0 {
		var sub []*mygo.MenuItem
		for _, w := range list {
			id := w.ID
			label := w.Title
			if !w.Visible {
				label += "（已隐藏）"
			}
			sub = append(sub, &mygo.MenuItem{Label: label, Click: func(*mygo.MenuItem, *mygo.Window) { a.focusWindow(id) }})
		}
		items = append(items, &mygo.MenuItem{Label: "独立窗口", Submenu: sub})
	}
	items = append(items,
		mygo.Separator(),
		a.trayUpdateMenuItem(),
		&mygo.MenuItem{Label: "打开配置目录", Click: func(*mygo.MenuItem, *mygo.Window) { _ = openPath(a.paths.Home) }},
		&mygo.MenuItem{Label: "重新加载", Click: func(*mygo.MenuItem, *mygo.Window) { a.reloadAll() }},
	)
	if runtime.GOOS == "windows" {
		if platform.IsAdmin() {
			items = append(items, &mygo.MenuItem{Label: "已以管理员身份运行", Disabled: true})
		} else {
			items = append(items, &mygo.MenuItem{Label: "以管理员身份重启", Click: func(*mygo.MenuItem, *mygo.Window) { go a.relaunchAsAdmin() }})
		}
	}
	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	)
	a.trayMu.Lock()
	a.trayItems = items
	a.trayMu.Unlock()
	return mygo.NewMenu(items)
}

func (a *App) relaunchAsAdmin() {
	exe, err := os.Executable()
	if err != nil {
		logError("app", "获取当前程序路径失败：%v", err)
		if a.host != nil {
			a.host.Notify("提权失败", err.Error())
		}
		return
	}
	if err := platform.StartAsAdmin(exe, "--wait-pid", strconv.Itoa(os.Getpid())); err != nil {
		if errors.Is(err, platform.ErrAdminCanceled) {
			return
		}
		logError("app", "以管理员身份重启失败：%v", err)
		if a.host != nil {
			a.host.Notify("以管理员身份重启失败", err.Error())
		}
		return
	}
	logInfo("app", "正在以管理员身份重启")
	mygo.App.Quit()
}

func (a *App) trayUpdateMenuItem() *mygo.MenuItem {
	if a.updater != nil {
		snap := a.updater.State()
		switch {
		case snap.Status == "ready" && snap.LatestVersion != "":
			return &mygo.MenuItem{
				Label: "重启以更新到 v" + snap.LatestVersion,
				Click: func(*mygo.MenuItem, *mygo.Window) { a.updater.Relaunch() },
			}
		case snap.Status == "available" && snap.HasBadge && snap.LatestVersion != "":
			return &mygo.MenuItem{
				Label: "发现新版本 v" + snap.LatestVersion + "…",
				Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettings("about", "") },
			}
		}
	}
	return &mygo.MenuItem{
		Label: "检查更新…",
		Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettings("about", "check") },
	}
}

func (a *App) refreshTray(list []WindowInfo) {
	if a.tray != nil {
		a.tray.SetMenu(a.trayMenu(list))
	}
}

// --- 道具库 ---

// openCatalog 打开道具库。它是设置窗口里的一个分区，托盘菜单、搜「道具库」、设置里的接口都走这里。
func (a *App) openCatalog() { a.openSettings("catalog", "") }

// --- 朗读（网页的语音合成不可用时的后备） ---

var (
	speakMu     sync.Mutex
	speakCancel context.CancelFunc
	voicesOnce  sync.Once
	macVoices   map[string]string // 语言 → 声音
)

var voiceLine = regexp.MustCompile(`^(.+?)\s{2,}([a-z]{2}_[A-Z]{2})\s+#`)

func macVoiceFor(lang string) string {
	voicesOnce.Do(func() {
		macVoices = map[string]string{}
		out, err := exec.Command("say", "-v", "?").Output()
		if err != nil {
			return
		}
		for _, line := range strings.Split(string(out), "\n") {
			m := voiceLine.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			locale := m[2]
			if _, ok := macVoices[locale]; !ok {
				macVoices[locale] = strings.TrimSpace(m[1])
			}
		}
	})
	want := map[string]string{"zh": "zh_CN", "zh-TW": "zh_TW", "en": "en_US", "ja": "ja_JP", "ko": "ko_KR", "fr": "fr_FR", "de": "de_DE", "es": "es_ES", "ru": "ru_RU", "pt": "pt_BR", "it": "it_IT"}[lang]
	return macVoices[want]
}

// 文字通过环境变量交给 PowerShell。放在命令行参数里的话，-Command 会把它按空格拆开，
// 结果只读第一个词（英文句子读到第一个空格就停）。
const winSpeak = `Add-Type -AssemblyName System.Speech
$s = New-Object System.Speech.Synthesis.SpeechSynthesizer
$c = $env:POCKET_SPEAK_CULTURE
if ($c) {
  $v = $s.GetInstalledVoices() | Where-Object { $_.Enabled -and $_.VoiceInfo.Culture.Name -like ($c + '*') } | Select-Object -First 1
  if ($v) { $s.SelectVoice($v.VoiceInfo.Name) }
}
$r = 0
[void][int]::TryParse($env:POCKET_SPEAK_RATE, [ref]$r)
$s.Rate = $r
$s.Speak($env:POCKET_SPEAK_TEXT)`

// speakSystem 用系统语音朗读，读完或被打断后返回。rate 是语速增减的百分比。
func speakSystem(text, lang string, rate int) error {
	speakMu.Lock()
	if speakCancel != nil {
		speakCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	speakCancel = cancel
	speakMu.Unlock()
	defer cancel()
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		var args []string
		if v := macVoiceFor(lang); v != "" {
			args = append(args, "-v", v)
		}
		if rate != 0 {
			args = append(args, "-r", strconv.Itoa(max(90, 180+180*rate/100))) // 每分钟的词数，默认大约 180
		}
		// 文字从标准输入给，开头是减号也不会被当成参数。
		cmd = platform.Command(ctx, "say", args...)
		cmd.Stdin = strings.NewReader(text)
	case "windows":
		ps := platform.LookFirst("powershell.exe")
		if ps == "" {
			return errors.New("找不到 PowerShell")
		}
		culture := map[string]string{"zh": "zh-CN", "zh-TW": "zh-TW", "en": "en-US", "ja": "ja-JP", "ko": "ko-KR", "fr": "fr-FR", "de": "de-DE", "es": "es-ES", "ru": "ru-RU"}[lang]
		cmd = platform.Command(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", winSpeak)
		cmd.Env = append(os.Environ(), "POCKET_SPEAK_TEXT="+text, "POCKET_SPEAK_CULTURE="+culture,
			"POCKET_SPEAK_RATE="+strconv.Itoa(max(-10, min(rate/10, 10)))) // System.Speech 的语速是 -10 到 10
	default:
		return platform.ErrUnsupported
	}
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("系统语音朗读失败：%v", err)
	}
	return nil
}

// speak 在后台用系统语音朗读（不等读完）。
func speak(text, lang string) error {
	go func() {
		if err := speakSystem(translate.Truncate(text, 2000), lang, 0); err != nil {
			logError("speech", "%v", err)
		}
	}()
	return nil
}

func stopSpeaking() {
	speakMu.Lock()
	defer speakMu.Unlock()
	if speakCancel != nil {
		speakCancel()
		speakCancel = nil
	}
}

// --- 哈希 ---

func hashAll(r io.Reader) (map[string]string, error) {
	hs := map[string]hash.Hash{"md5": md5.New(), "sha1": sha1.New(), "sha256": sha256.New(), "sha512": sha512.New()}
	writers := make([]io.Writer, 0, len(hs))
	for _, h := range hs {
		writers = append(writers, h)
	}
	if _, err := io.Copy(io.MultiWriter(writers...), r); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for k, h := range hs {
		out[k] = hex.EncodeToString(h.Sum(nil))
	}
	return out, nil
}

// --- 道具库数据 ---

// CatalogItem 是道具库里的一项。
type CatalogItem struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Subtitle  string   `json:"subtitle,omitempty"`
	Icon      string   `json:"icon,omitempty"`
	Category  string   `json:"category"`
	Keywords  []string `json:"keywords,omitempty"`
	Prefix    string   `json:"prefix,omitempty"` // 内置模块的前缀
	Hotkey    string   `json:"hotkey,omitempty"`
	Kind      string   `json:"kind"` // item | module
	Enabled   bool     `json:"enabled"`
	CanDetach bool     `json:"canDetach"`
	CanHotkey bool     `json:"canHotkey,omitempty"` // 能不能绑直达快捷键
	Path      string   `json:"path,omitempty"`
	// 关键词（内置模块就是前缀）：能不能在这里改、自带的是什么、是不是改过、哪些和别的项撞了。
	CanKeywords     bool              `json:"canKeywords,omitempty"`
	DefaultKeywords []string          `json:"defaultKeywords,omitempty"`
	CustomKeywords  bool              `json:"customKeywords,omitempty"`
	Conflicts       []KeywordConflict `json:"conflicts,omitempty"`
	// 扩展的工具：属于哪个扩展、那个扩展是不是整个停用了（停用的扩展的卡片照样列出来，灰着显示）。
	Plugin      string `json:"plugin,omitempty"`
	PluginTitle string `json:"pluginTitle,omitempty"`
	PluginOff   bool   `json:"pluginOff,omitempty"`
	// 扩展只有这一个工具：卡片上的开关就是整个扩展的开关。
	PluginSingle bool `json:"pluginSingle,omitempty"`
	// 功能下的命令：属于哪个功能页（道具库里收在它下面）、那个功能是不是停用了。
	Owner    string `json:"owner,omitempty"`
	OwnerOff bool   `json:"ownerOff,omitempty"`
	// 以前给「隐藏/显示阅读器」另外绑过的快捷键，和老板键不一样，等用户选一个。
	OldHotkey string `json:"oldHotkey,omitempty"`
	// 软件本身的命令（打开设置、道具库、退出等）不允许停用。
	Locked bool `json:"locked,omitempty"`
}

// 道具库的分类顺序。
var catalogOrder = []string{"效率工具", "开发工具", "游戏", "内置模块", "扩展", "脚本命令", "系统指令", "网页搜索", "文本片段", "Pocket"}

// moduleCatalogCategory 将需要直接暴露在道具库工具分类里的内置模块归到对应分类。
var moduleCatalogCategory = map[string]string{
	"ports": "开发工具",
}

func moduleCategory(id string) string {
	if cat, ok := moduleCatalogCategory[id]; ok {
		return cat
	}
	return "内置模块"
}

func (a *App) catalogItems() []CatalogItem {
	cfg := a.config.Get()
	hotkeys := a.commands.Hotkeys()
	for id, k := range cfg.Hotkeys {
		hotkeys[id] = k
	}
	hotkeys[store.BossCommand] = cfg.HotkeyOf(store.BossCommand)
	var out []CatalogItem
	owners := a.keywordOwners(cfg)
	add := func(it core.Item, category string, keywords []string) *CatalogItem {
		ui := a.engine.NormalizeIcon(it.Icon)
		canDetach := false
		if len(it.Actions) > 0 && it.Actions[0].View != nil {
			v := it.Actions[0].View
			canDetach = v.Type == "feature" || (v.Type == "panel" && v.URL != "")
		}
		item := CatalogItem{
			ID: it.ID, Title: it.Title, Subtitle: it.Subtitle, Icon: ui, Category: category, Keywords: keywords,
			Hotkey: hotkeys[it.ID], Kind: "item", Enabled: !slices.Contains(cfg.Disabled, it.ID), CanDetach: canDetach, CanHotkey: true, Path: it.Path,
		}
		if defaults, ok := a.defaultKeywords(it.ID); ok {
			item.CanKeywords, item.DefaultKeywords = true, defaults
			_, item.CustomKeywords = cfg.Keywords[it.ID]
		}
		if item.Owner = a.features.OwnerOf(it.ID); item.Owner != "" {
			item.OwnerOff = a.itemOff(cfg, item.Owner)
		}
		if it.ID == store.BossCommand {
			item.OldHotkey = cfg.Hotkeys[store.BossCommand]
		}
		isCommand := strings.HasPrefix(it.ID, "features:") && a.features.Def(strings.TrimPrefix(it.ID, "features:")) == nil
		if item.Enabled && !isCommand {
			item.Conflicts = conflictsOf(owners, a.ownerKey(it.ID), keywords)
		}
		out = append(out, item)
		return &out[len(out)-1]
	}
	for _, it := range a.features.CatalogItems() {
		add(it, it.SourceLabel, a.features.KeywordsOf(it.ID))
	}
	// 内置模块：按前缀或全局搜索使用的能力。
	defaults := store.DefaultConfig()
	for _, id := range moduleOrder {
		m := cfg.Modules[id]
		meta := moduleMeta[id]
		_, hasPage := modulePages[id]
		item := CatalogItem{
			ID: "module:" + id, Title: meta.title, Subtitle: moduleDescriptions[id], Icon: meta.icon, Category: moduleCategory(id),
			Prefix: m.Prefix, Kind: "module", Enabled: m.Enabled,
			// 有页面的能开独立窗口；有页面或有前缀的能绑快捷键（按下就是打开它）。
			Hotkey: hotkeys["module:"+id], CanDetach: hasPage, CanHotkey: hasPage || m.Prefix != "",
			CanKeywords: true, DefaultKeywords: defaults.Modules[id].Prefixes(), CustomKeywords: m.Prefix != defaults.Modules[id].Prefix,
		}
		if m.Enabled {
			item.Conflicts = conflictsOf(owners, "module:"+id, m.Prefixes())
		}
		out = append(out, item)
	}
	for _, e := range a.plugins.ToolEntries() {
		it := e.Item
		// 扩展里的工具可以声明自己归到哪一类（效率工具、开发工具），没写的归到“扩展”。
		category := "扩展"
		if slices.Contains(catalogOrder, it.SourceLabel) {
			category = it.SourceLabel
		}
		item := add(it, category, a.plugins.KeywordsOf(it.ID))
		item.Plugin, item.PluginTitle, item.PluginOff, item.PluginSingle = e.Plugin, e.PluginTitle, e.PluginOff, e.Single
		if e.PluginOff {
			item.Enabled, item.Conflicts = false, nil
		}
	}
	for _, it := range a.commands.CatalogItems() {
		add(it, "脚本命令", a.commands.KeywordsOf(it.ID))
	}
	for _, it := range a.system.CatalogItems() {
		add(it, "系统指令", nil)
	}
	web := cfg.Web
	for _, it := range a.web.CatalogItems() {
		var kws []string
		key := strings.TrimPrefix(it.ID, "web:entry:")
		if i := slices.IndexFunc(web, func(e store.WebEntry) bool { return e.Key == key }); i >= 0 {
			kws = web[i].Keywords()
		}
		add(it, "网页搜索", kws)
	}
	for _, it := range a.snippets.CatalogItems() {
		add(it, "文本片段", nil)
	}
	for _, it := range a.self.CatalogItems() {
		item := add(it, "Pocket", nil)
		item.Enabled = true
		item.Locked = true
	}
	order := map[string]int{}
	for i, c := range catalogOrder {
		order[c] = i
	}
	sort.SliceStable(out, func(i, j int) bool { return order[out[i].Category] < order[out[j].Category] })
	return out
}

// recordUsage 记录一次非搜索入口打开并通知首页刷新排序。
func (a *App) recordUsage(id string) {
	if a.engine != nil && a.engine.RecordUsage(id) {
		ResultsChanged.Broadcast(struct{}{})
	}
}

func pluginItemID(pluginID, toolID string) string {
	if toolID == "" || toolID == pluginID {
		return "plugins:" + pluginID
	}
	return "plugins:" + pluginID + "/" + toolID
}

// openItem 以默认动作打开一项：功能页在主窗口里打开（或直接分离），其他命令直接执行。
func (a *App) openItem(id string, detached bool) error {
	if a.itemOff(a.config.Get(), id) {
		return errors.New("这一项已停用，先把它打开")
	}
	if name, ok := strings.CutPrefix(id, "module:"); ok {
		page, hasPage := modulePages[name]
		if !hasPage {
			a.recordUsage("scope:" + name)
			a.openModule(name)
			return nil
		}
		id = page
	}
	it, ok := a.engine.Resolve(id)
	if !ok {
		return fmt.Errorf("找不到：%s", id)
	}
	if len(it.Actions) > 0 && it.Actions[0].Type == core.ActionView && it.Actions[0].View != nil {
		v := it.Actions[0].View
		if !detached && (it.ID == "features:clipboard" || it.ID == "features:snippets") {
			feat := strings.TrimPrefix(it.ID, "features:")
			if a.overlayWindowMode(feat) != "panel" {
				a.recordUsage(it.ID)
				a.toggleOverlay(feat)
				return nil
			}
		}
		if detached {
			_, err := a.detach(detachRequestFor(v))
			if err == nil {
				a.recordUsage(it.ID)
			}
			return err
		}
		a.recordUsage(it.ID)
		a.showPanelWithView(v)
		return nil
	}
	a.runByHotkey(id)
	return nil
}

func detachRequestFor(v *core.View) DetachRequest {
	return DetachRequest{Feature: v.Feature, Input: v.Input, Args: v.Args, URL: v.URL, Plugin: v.Plugin, Title: v.Title, Icon: v.Icon, Height: v.Height, Width: v.Width}
}
