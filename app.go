package main

import (
	"context"
	_ "embed"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/dict"
	"yojigen-pocket/internal/hosts"
	"yojigen-pocket/internal/netcfg"
	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/pluginsearch"
	"yojigen-pocket/internal/providers"
	"yojigen-pocket/internal/reader"
	"yojigen-pocket/internal/reminders"
	"yojigen-pocket/internal/scripts"
	"yojigen-pocket/internal/seed"
	"yojigen-pocket/internal/store"
)

//go:embed assets/tray.png
var trayIconTemplate []byte

//go:embed assets/tray-color.png
var trayIconColor []byte

// App 把引擎、窗口和系统能力粘在一起。
type App struct {
	log     *appLogger // 测试用自己的日志；正式运行时为空，用全局的 appLog
	paths   store.Paths
	config  *store.ConfigStore
	usage   *store.Usage
	engine  *core.Engine
	host    *host
	version string

	apps      *providers.Apps
	clipboard *providers.Clipboard
	snippets            *providers.Snippets
	commands            *providers.Scripts
	plugins             *providers.Plugins
	knowledge           *providers.Knowledge
	ports               *providers.Ports
	pluginBackendSearch *providers.PluginBackendSearch
	files               *providers.Files

	panel    *mygo.Window
	settings *mygo.Window
	tray     *mygo.Tray
	// trayItems 是托盘菜单现在的各项（端到端测试读它、点它）；trayHotkeysOff 是菜单上「禁用全部快捷键」勾着没有。
	trayMu         sync.Mutex
	trayItems      []*mygo.MenuItem
	trayHotkeysOff atomic.Bool
	trayClipPaused atomic.Bool
	trayWinKeyHook atomic.Bool

	features *providers.Features
	system   *providers.System
	self     *providers.Self
	web      *providers.Web
	library  *reader.Library
	dict     *dict.Manager
	hosts    *hosts.Manager

	detachedMu  sync.Mutex
	detached    map[int]*detachedWindow
	pendingView atomic.Pointer[core.View]

	payloads          payloadStore
	auto              *autoEngine
	pluginHost        *pluginHost
	reminders         *reminders.Scheduler
	pluginSearch      *pluginsearch.Store
	media             *mediaServer
	calcHistory       *calcHistory
	wintools          *providers.WinTools
	selectionSlowHook func() string // 测试用：代替模拟复制
	selectionHook     func() string
	pendingPayload    atomic.Pointer[core.Payload]
	summoning         atomic.Bool

	stateMu    sync.Mutex
	state      appState
	stateTimer *time.Timer
	expectedX  atomic.Int64 // 程序自己摆放主窗口的位置：和它不同的移动才是用户拖的
	expectedY  atomic.Int64

	blurGrace  atomic.Int64 // 这个时间点之前失去焦点不隐藏（截图结束后系统会把焦点还给之前的应用）
	dragMu     sync.Mutex
	dragOrigin map[int]mygo.Point
	shooter    *shooter
	pinShots   *pinManager
	stickies   *stickyManager
	studies    *studyHub
	// 正在拖主窗口的边缘调整大小：期间的位置不算用户挪动了主窗口。
	resizing     atomic.Bool
	resizeOrigin mygo.Rectangle // 由 dragMu 保护

	queryMu     sync.Mutex
	queryCancel context.CancelFunc

	hotkeyMu     sync.Mutex
	hotkeyErrors map[string]string // 注册失败的热键：命令 ID（主热键为 "main"）→ 错误
	regByID      map[string]string // 当前已注册的全局热键：ID → accel
	// hotkeysSuspended 为真时不注册任何全局热键：设置里正在录快捷键，按下的组合要交给页面，而不是触发它。
	hotkeysSuspended bool
	// activeBlockRule 是当前前台程序命中的屏蔽规则；activeBlockSig 用于判断规则是否变化。
	activeBlockRule *store.AppBlockRule
	activeBlockSig  string
	blockWatch      sync.Once
	blockCheckCh    chan struct{}
	frontHook       atomic.Pointer[platform.App] // 端到端测试里假装前台是某个程序
	hotkeyCapture   atomic.Bool

	urlMu      sync.Mutex
	pendingURL string
	isReady    bool

	blurPaused          atomic.Bool
	panelMemMu          sync.Mutex
	panelSuspendTimer   *time.Timer
	overlayMu           sync.Mutex
	overlaySlots        map[string]*overlaySlot
	overlayActive       string
	overlayTarget       overlayTarget
	overlayPinned       atomic.Bool
	overlayPasting      atomic.Bool
	overlayResizing     atomic.Bool
	overlayResizeOrigin mygo.Rectangle
	overlayResizeWA     mygo.Rectangle
	overlayResizeMode   string
	overlayResizeFeat   string
	quitting      atomic.Bool
	lastHidden    atomic.Int64
	panelInTool   atomic.Bool
	hostsSwitchMu sync.Mutex
	runCtx        context.Context
	cancel        context.CancelFunc
	updater       *appUpdater
}

// ready 在应用就绪后初始化一切。
func (a *App) ready() {
	platform.FixPath()
	a.version = mygo.App.Version()
	a.paths = store.ResolvePaths(mygo.IsDev())
	if err := a.paths.Ensure(); err != nil {
		logError("app", "创建用户目录失败：%v", err)
	}
	if _, err := os.Stat(a.paths.Config); os.IsNotExist(err) {
		if err := seed.Install(a.paths.Home); err != nil {
			logError("app", "写入示例文件失败：%v", err)
		}
	}
	a.config = store.NewConfigStore(a.paths.Config)
	a.migrateAIConfig()
	a.configureLog()
	logInfo("app", "启动 Yojigen Pocket %s（%s/%s）", a.version, runtime.GOOS, runtime.GOARCH)
	logDebug("app", "用户目录：%s", a.paths.Home)
	a.detached = map[int]*detachedWindow{}
	a.blockCheckCh = make(chan struct{}, 1)
	a.dragOrigin = map[int]mygo.Point{}
	a.shooter = newShooter(a)
	a.pinShots = newPinManager(a)
	a.stickies = newStickyManager(a)
	a.studies = newStudyHub()
	a.loadState()
	a.library = reader.Open(filepath.Join(a.paths.Data, "reader"))
	a.openDict()
	a.usage = store.NewUsage(a.paths.Data + "/usage.json")
	a.host = &host{a: a}

	ctx, cancel := context.WithCancel(context.Background())
	a.runCtx = ctx
	a.cancel = cancel

	a.startMedia()
	a.registerProtocols()
	a.buildEngine(ctx)

	cfg := a.config.Get()
	a.trayHotkeysOff.Store(cfg.HotkeysOff)
	a.trayClipPaused.Store(cfg.Clipboard.Paused)
	a.trayWinKeyHook.Store(cfg.WinKeyHook)
	platform.SetKeyHookCallbacks(
		func(accel string) { HotkeyCaptured.Broadcast(accel) },
		func(ev platform.KeyHookEvent) { InputTestKey.Broadcast(ev) },
	)
	a.applyProxy(cfg)
	a.applyTheme(cfg)
	a.createPanel(cfg)
	a.initUpdater()
	a.createTray()
	a.pluginHost.restoreFloats()
	a.stickies.restoreOpen()
	a.startReminders()
	a.ensureBlockWatch(cfg)
	a.applyHotkeys(cfg)
	a.applyPin(cfg)
	a.watchHome(ctx)
	mygo.Theme.OnUpdated(func() { ThemeChanged.Broadcast(mygo.Theme.IsDark()) })

}

func (a *App) flushPendingURL() {
	a.urlMu.Lock()
	pending := a.pendingURL
	a.pendingURL = ""
	a.isReady = true
	a.urlMu.Unlock()
	if pending != "" {
		a.handleURL(pending)
	}
}

func (a *App) buildEngine(ctx context.Context) {
	get := a.config.Get
	a.apps = &providers.Apps{
		List: func() ([]providers.AppEntry, error) {
			list, err := mygo.Shell.InstalledApps()
			if err != nil {
				return nil, err
			}
			out := make([]providers.AppEntry, len(list))
			chinese := platform.PrefersChinese()
			// Windows：查出每个应用实际运行的程序和开始菜单里的快捷方式，右键菜单才有“在文件夹中显示”等。
			files, _ := platform.AppFiles()
			for i, x := range list {
				e := providers.AppEntry{ID: x.ID, Name: x.Name, Path: x.Path}
				if f, ok := files[x.ID]; ok {
					e.Program, e.Shortcut = f.Program, f.Shortcut
				}
				// macOS 只按本进程的语言给一个名字。把中英文名都读出来：
				// 显示跟系统语言走，另一个留作别名，两种写法都搜得到。
				if zh, en := platform.AppNames(x.Path); zh != "" || en != "" {
					e.Alt = []string{zh, en, x.Name}
					if chinese && zh != "" {
						e.Name = zh
					}
				}
				out[i] = e
			}
			return out, nil
		},
		Launch: func(e providers.AppEntry) error {
			return launchApp(e.Path)
		},
	}
	go func() {
		if err := a.apps.Refresh(); err != nil {
			logError("apps", "读取应用列表失败：%v", err)
		}
	}()

	a.clipboard = &providers.Clipboard{Config: get, Source: clipSource{}, Dir: a.paths.Data,
		Enabled: func() bool { return a.config.Get().Modules["clipboard"].Enabled },
		Changed: func() { ClipboardChanged.Broadcast(struct{}{}) }}
	if err := a.clipboard.Load(); err != nil {
		logWarn("clipboard", "%v", err)
	}
	a.clipboard.Start(ctx)
	go a.pruneCachesLoop(ctx)

	a.snippets = &providers.Snippets{Dir: a.paths.Snippets}
	a.snippets.Reload()

	a.commands = &providers.Scripts{
		Dir: a.paths.Commands,
		Runner: &scripts.Runner{
			DataDir:      a.paths.Data,
			CacheDir:     a.paths.Cache,
			Interpreters: func() map[string]string { return a.config.Get().Interpreters },
		},
		Host: func() core.Host { return a.host },
	}
	a.commands.Reload()

	a.pluginHost = newPluginHost(a)
	a.startPluginSearch()
	a.plugins = &providers.Plugins{
		Dir: a.paths.Plugins, URL: a.pluginURL,
		Disabled:  func(id string) bool { return slices.Contains(a.config.Get().DisabledPlugins, id) },
		OpenFloat: a.pluginHost.toggleFloat,
		Detach: func(v *core.View) error {
			_, err := a.detach(detachRequestFor(v))
			return err
		},
		Index:    a.pluginSearch,
		OpenTool: a.openPluginTool,
	}
	a.plugins.Custom = a.customKeywords
	a.plugins.Reload()
	go func() {
		a.syncEditorsDir("notes")
		a.syncEditorsDir("scratches")
	}()
	a.knowledge = &providers.Knowledge{
		Snippets:  a.snippets,
		Clipboard: a.clipboard,
		Plugins:   a.plugins,
		Stickies:  a.stickies.search,
	}
	a.ports = &providers.Ports{}
	a.pluginBackendSearch = &providers.PluginBackendSearch{
		Plugins:    a.plugins,
		CallSearch: a.pluginHost.backendSearch,
		CallAction: a.pluginHost.backendAction,
		OpenTool:   a.openPluginTool,
	}

	a.files = &providers.Files{Config: get}
	a.auto = newAutoEngine(filepath.Join(a.paths.Data, "auto.json"))
	a.auto.onStatus = func(st AutoStatus) { AutoChanged.Broadcast(st) }
	a.auto.onHotkeys = func() { a.applyHotkeys(a.config.Get()) }
	a.calcHistory = &calcHistory{file: filepath.Join(a.paths.Data, "calc-history.json")}
	a.calcHistory.load()
	a.wintools = providers.NewWinTools()
	a.system = providers.NewSystem()
	a.self = providers.NewSelf(a.selfCommands())
	a.web = &providers.Web{Config: get}
	a.features = providers.NewFeatures(a.featureCommands(), func(v *core.View) error {
		_, err := a.detach(detachRequestFor(v))
		return err
	})
	a.features.PayloadCommands = a.payloadCommands()
	a.features.Custom = a.customKeywords
	a.openHosts()
	windows := &providers.Windows{
		List: func() []providers.WindowEntry {
			var out []providers.WindowEntry
			for _, w := range a.windowList() {
				out = append(out, providers.WindowEntry{ID: w.ID, Title: w.Title, Icon: w.Icon})
			}
			return out
		},
		Focus: a.focusWindow,
	}

	a.engine = core.NewEngine(a.host, a.config, a.usage,
		a.apps,
		a.features,
		windows,
		a.commands,
		a.plugins,
		a.pluginBackendSearch,
		a.system,
		a.self,
		providers.Calc{Record: a.calcHistory.add},
		providers.NewTools(),
		a.snippets,
		a.clipboard,
		a.knowledge,
		a.ports,
		a.files,
		providers.Paths{},
		providers.Shell{},
		a.wintools,
		a.web,
	)
	a.engine.OwnerOf = a.features.OwnerOf
	a.engine.IconURL = iconURL
}

func (a *App) selfCommands() []*providers.SelfCommand {
	return []*providers.SelfCommand{
		{ID: "settings", Title: "打开设置", Subtitle: "通用、外观、快捷键、道具库与扩展", Icon: "svg:settings",
			Keywords: []string{"settings", "preferences", "config", "偏好设置"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.openSettings("", "")
				return nil
			}},
		{ID: "catalog", Title: "道具库", Subtitle: "分类查看全部功能、扩展和脚本", Icon: "svg:layout-grid",
			Keywords: []string{"djk", "catalog", "gadgets", "all", "全部功能"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.openCatalog()
				return nil
			}},
		{ID: "extensions", Title: "扩展商店", Subtitle: "安装、更新、停用和卸载扩展", Icon: "svg:puzzle",
			Keywords: []string{"kzsd", "kz", "extensions", "store", "plugins", "扩展", "插件"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.openSettings("extensions", "store")
				return nil
			}},
		{ID: "hotkeys", Title: "快捷键设置", Subtitle: "唤出热键、各项直达快捷键与冲突检查", Icon: "svg:keyboard",
			Keywords: []string{"hotkeys", "shortcuts", "keymap", "快捷键", "热键"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.openSettings("hotkeys", "")
				return nil
			}},
		{ID: "translate-settings", Title: "翻译设置", Subtitle: "翻译服务接口、密钥与自动朗读", Icon: "svg:languages",
			Keywords: []string{"translate settings", "翻译设置"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.openSettings("translate", "")
				return nil
			}},
		{ID: "ocr-settings", Title: "文字识别设置", Subtitle: "截图文字识别引擎与识别语言", Icon: "svg:scan-text",
			Keywords: []string{"ocr settings", "识别设置", "文字识别设置"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.openSettings("ocr", "")
				return nil
			}},
		{ID: "speech-settings", Title: "语音朗读设置", Subtitle: "单词词典发音、语音合成引擎与音色", Icon: "svg:volume",
			Keywords: []string{"tts", "speech", "发音设置", "语音设置", "朗读设置"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.openSettings("speech", "")
				return nil
			}},
		{ID: "logs", Title: "运行日志", Subtitle: "查看或导出软件运行与错误日志", Icon: "svg:file",
			Keywords: []string{"logs", "diagnostic", "日志", "报错"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.openSettings("logs", "")
				return nil
			}},
		{ID: "new-command", Title: "新建脚本命令", Subtitle: "选一种语言，用模板写一个自己的工具", Icon: "svg:plus",
			Keywords: []string{"new command", "new script", "create"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.openSettings("scripts", "new")
				return nil
			}},
		{ID: "open-home", Title: "打开配置目录", Subtitle: "所有配置、脚本和扩展都在这里", Icon: "svg:folder",
			Keywords: []string{"config folder", "home", "data"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				return openPath(a.paths.Home)
			}},
		{ID: "reload", Title: "重新加载", Subtitle: "重新读取配置、脚本和扩展", Icon: "svg:refresh",
			Keywords: []string{"reload", "refresh"}, KeepOpen: true,
			Run: func(_ context.Context, r *core.Run) error {
				a.reloadAll()
				r.Toast("已重新加载")
				return nil
			}},
		{ID: "check-update", Title: "检查更新", Subtitle: "检查 Yojigen Pocket 新版本并查看更新日志", Icon: "svg:refresh",
			Keywords: []string{"update", "upgrade", "version", "gx", "jcgx", "版本", "更新", "升级"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				a.openSettings("about", "check")
				return nil
			}},
		{ID: "clipboard-pause", Title: "暂停 / 恢复剪贴板记录", Subtitle: "手动开关剪贴板历史记录", Icon: "svg:eye-off",
			Keywords: []string{"pause", "clip", "zanting", "暂停", "恢复", "剪贴板"}, KeepOpen: true,
			Run: func(_ context.Context, r *core.Run) error {
				next := !a.config.Get().Clipboard.Paused
				if err := a.setClipboardPaused(next); err != nil {
					return err
				}
				if next {
					r.Toast("已暂停剪贴板记录")
				} else {
					r.Toast("已恢复剪贴板记录")
				}
				return nil
			}},
		{ID: "clear-usage", Title: "清空使用记录", Subtitle: "排序回到初始状态，首页只保留固定项", Icon: "svg:eraser",
			Keywords: []string{"clear usage", "reset"}, Confirm: "确定清空使用记录？固定的项目会保留。", KeepOpen: true,
			Run: func(_ context.Context, r *core.Run) error {
				a.usage.Clear()
				r.Toast("已清空使用记录")
				r.Refresh()
				return nil
			}},
		{ID: "quit", Title: "退出 Yojigen Pocket", Subtitle: "完全退出，不再响应快捷键", Icon: "svg:power",
			Keywords: []string{"quit", "exit"},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				mygo.App.Quit()
				return nil
			}},
	}
}

func (a *App) reloadAll() {
	a.config.Reload()
	a.commands.Reload()
	a.plugins.Reload()
	a.pluginHost.prune()
	a.snippets.Reload()
	go func() { _ = a.apps.Refresh() }()
	a.configApplied()
	ResultsChanged.Broadcast(struct{}{})
	UserAssetsChanged.Broadcast(a.userAssets())
}

func (a *App) flush() {
	if a.updater != nil {
		a.updater.Stop()
	}
	if a.cancel != nil {
		a.cancel()
	}
	if a.usage != nil {
		_ = a.usage.Flush()
	}
	if a.clipboard != nil {
		_ = a.clipboard.Flush()
	}
}

// --- 窗口 ---

func material(cfg *store.Config) mygo.Vibrancy {
	if !platform.GlassSupported() {
		return mygo.VibrancyNone
	}
	switch cfg.Appearance.Material {
	case "clear":
		return mygo.VibrancyGlassClear
	case "hud":
		return mygo.VibrancyHUD
	case "none":
		return mygo.VibrancyNone
	}
	return mygo.VibrancyGlass
}

func (a *App) createPanel(cfg *store.Config) {
	width := cfg.Appearance.Width
	glass := platform.GlassSupported()
	opts := mygo.WindowOptions{
		Title:         "Yojigen Pocket",
		Panel:         true,
		Hidden:        true,
		Frameless:     true,
		Transparent:   glass,
		CornerRadius:  panelRadius,
		Width:         width,
		Height:        panelInitialHeight,
		DisableResize: true,
		URL:           "/",
	}
	if glass {
		// Windows 上只有创建时带材质的窗口才能切换材质，所以始终带上。
		opts.Vibrancy = mygo.VibrancyGlass
	} else {
		opts.BackgroundColor = "light-dark(#f4f5f7, #1d1f24)"
	}
	a.panel = newWindow(opts)
	// 手动打开时直接显示主窗口，让人知道它已经在运行了；开机启动时安静地待在后台。
	if !mygo.App.WasOpenedAtLogin() && os.Getenv("POCKET_HIDDEN") == "" {
		a.panel.OnReadyToShow(func() {
			a.showPanel("")
			a.flushPendingURL()
			a.scheduleClipboardPrewarm()
		})
	} else {
		a.panel.OnReadyToShow(func() {
			a.flushPendingURL()
			if a.panel != nil && !a.panel.IsDestroyed() && !a.panel.IsVisible() {
				a.schedulePanelSuspend()
			}
			a.scheduleClipboardPrewarm()
		})
	}
	if glass && material(cfg) != mygo.VibrancyGlass {
		a.panel.SetVibrancy(material(cfg))
	}
	a.panel.OnClose(func(e *mygo.CloseEvent) { // Esc、Cmd-W、Alt-F4
		// App.Quit 会逐个关闭窗口，这里拒绝的话整个退出都会被取消，所以退出时要放行。
		if a.quitting.Load() {
			return
		}
		e.PreventDefault()
		a.hidePanel()
	})
	a.panel.OnBlur(func() {
		if wait := a.blurGrace.Load() - time.Now().UnixMilli(); wait > 0 {
			// 刚截完图：系统会把焦点还给之前的应用。不隐藏，稍后把焦点拿回来。
			time.AfterFunc(time.Duration(wait+80)*time.Millisecond, func() {
				if a.panel.IsVisible() && !a.panel.IsFocused() {
					a.panel.Focus()
				}
			})
			return
		}
		if a.config.Get().HideOnBlur && !a.blurPaused.Load() && os.Getenv("POCKET_KEEP_OPEN") == "" {
			a.hidePanel()
		}
	})
	a.panel.OnMove(a.panelMoved)
}

const (
	panelRadius        = 18
	panelInitialHeight = 200
)

// resizePanel 让窗口跟随页面内容的大小。没有用 WindowOptions.FitContent：
// macOS 上不可调整大小的窗口 isZoomed 恒为真，mygo 会把它当成最大化而不再跟随。
// 窗口的左上角保持不动，内容变化时输入框不会跳。
func (a *App) resizePanel(width, height int) {
	if a.panel == nil || width <= 0 || height <= 0 || a.resizing.Load() {
		return
	}
	x, y := a.panel.Position()
	d := mygo.Screen.DisplayNearestPoint(mygo.Point{X: x, Y: y})
	if limit := d.WorkArea.Height * 9 / 10; limit > 0 {
		height = min(height, limit)
	}
	if w, h := a.panel.ContentSize(); w != width || h != height {
		a.panel.SetContentSize(width, height)
	}
}

const (
	panelSuspendDelay     = 30 * time.Second
	clipboardPrewarmDelay = 3 * time.Second
)

func (a *App) scheduleClipboardPrewarm() {
	if os.Getenv("POCKET_NO_PREWARM") != "" {
		return
	}
	time.AfterFunc(clipboardPrewarmDelay, func() {
		if a.quitting.Load() {
			return
		}
		a.prewarmClipboardOverlay()
	})
}

func (a *App) wakePanel() {
	a.panelMemMu.Lock()
	if a.panelSuspendTimer != nil {
		a.panelSuspendTimer.Stop()
		a.panelSuspendTimer = nil
	}
	a.panelMemMu.Unlock()
	if a.panel != nil && !a.panel.IsDestroyed() {
		a.panel.Page().SetMemoryTarget(mygo.MemoryNormal)
		a.panel.Page().Resume()
	}
}

func (a *App) schedulePanelSuspend() {
	if a.panel == nil || a.panel.IsDestroyed() {
		return
	}
	a.panel.Page().SetMemoryTarget(mygo.MemoryLow)
	a.panelMemMu.Lock()
	if a.panelSuspendTimer != nil {
		a.panelSuspendTimer.Stop()
	}
	a.panelSuspendTimer = time.AfterFunc(panelSuspendDelay, func() {
		a.panelMemMu.Lock()
		a.panelSuspendTimer = nil
		a.panelMemMu.Unlock()
		if a.quitting.Load() || a.panel == nil || a.panel.IsDestroyed() || a.panel.IsVisible() || a.blurPaused.Load() {
			return
		}
		a.panel.Page().Suspend(nil)
		debug.FreeOSMemory()
	})
	a.panelMemMu.Unlock()
}

func (a *App) hidePanel() {
	if a.panel == nil || !a.panel.IsVisible() {
		return
	}
	a.panel.Hide()
	a.blurPaused.Store(false)
	a.lastHidden.Store(time.Now().UnixMilli())
	if !a.hasDetachedFeature("inputtest") {
		a.setKeyTestHook(false)
	}
	a.schedulePanelSuspend()
}

// showPanel 显示主窗口。query 非空时填入输入框。
func (a *App) showPanel(query string) { a.showPanelWith(query, true) }

// showPanelWith 显示主窗口。activate 为假时只显示、不拿焦点（见 togglePanel）。
func (a *App) showPanelWith(query string, activate bool) {
	if a.panel == nil {
		return
	}
	a.wakePanel()
	cfg := a.config.Get()
	if a.resizing.Load() { // 拖边缘拖到一半被收起来了
		a.endResize()
	}
	platform.CaptureFront()

	payload := a.pendingPayload.Swap(nil)
	view := a.pendingView.Swap(nil)
	inTool := a.panelInTool.Load()
	if payload == nil && query == "" && view == nil && !inTool && cfg.AutoFillSeconds > 0 && cfg.Modules["clipboard"].Enabled {
		// 刚复制的内容（文字、图片、文件）自动带进来，每次复制只带一次。
		if e := a.clipboard.Recent(time.Duration(cfg.AutoFillSeconds) * time.Second); e != nil {
			payload = a.entryPayload(e)
		}
	}

	// 上下文抓取不能挡住显示。
	go func() {
		c := core.Context{Clipboard: mygo.Clipboard.ReadText()}
		if payload != nil && payload.Source == "selection" {
			c.Selection = payload.Text
		}
		app := platform.FrontApp()
		c.FgProcess, c.FgTitle = app.Name, app.Title
		a.engine.SetContext(c)
	}()
	a.apps.RefreshIfStale(5 * time.Minute)

	a.placePanel(cfg)

	shown := PanelShownEvent{Query: query, View: view, Payload: a.payloadInfo(payload)}
	if query == "" && view == nil && payload == nil {
		hiddenFor := time.Since(time.UnixMilli(a.lastHidden.Load()))
		shown.Keep = hiddenFor < time.Duration(cfg.RememberSeconds)*time.Second
	}
	_ = PanelShown.Emit(a.panel, shown)
	if !activate {
		a.panel.ShowInactive()
		return
	}
	a.panel.Show()
	a.panel.Focus()
}

// resumePanel 把主窗口原样显示回来（截图期间临时收起），页面上的内容不变。
func (a *App) resumePanel() {
	if a.panel == nil {
		return
	}
	a.wakePanel()
	a.blurGrace.Store(time.Now().Add(900 * time.Millisecond).UnixMilli())
	_ = PanelShown.Emit(a.panel, PanelShownEvent{Resume: true})
	a.panel.Show()
	a.panel.Focus()
}

// togglePanel 是唤出热键：显示或隐藏主窗口。显示前先读取前台应用里选中的文字。
func (a *App) togglePanel() {
	if a.panel != nil && a.panel.IsVisible() {
		a.hidePanel()
		return
	}
	if !a.summoning.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.summoning.Store(false)
		// 当前停留在工具页面或命令作用域时，唤出直接恢复原状态，不抓取外部选中文字。
		if a.panelInTool.Load() {
			a.showPanel("")
			return
		}
		// 快的路：选中的文字能直接读到（或者根本不用读），几毫秒，读完就显示。
		text, done := a.selectionFast()
		if done {
			if text != "" {
				a.pendingPayload.Store(a.payloads.put(core.Payload{Kind: core.PayloadText, Text: text, Source: "selection"}))
			}
			a.showPanel("")
			return
		}
		// 慢的路要模拟一次复制，得趁原来的窗口还有焦点时做，可能要等一两百毫秒。
		// 不让这段等待挡住窗口：先把窗口亮出来（不抢焦点），复制完再把焦点拿过来，
		// 读到的文字随后补进搜索框。
		a.showPanelWith("", false)
		text = a.selectionSlow()
		if text != "" && a.panel.IsVisible() {
			p := a.payloads.put(core.Payload{Kind: core.PayloadText, Text: text, Source: "selection"})
			c := a.engine.Context()
			c.Selection = text
			a.engine.SetContext(c)
			_ = PayloadArrived.Emit(a.panel, *a.payloadInfo(p))
		}
		if a.panel.IsVisible() {
			a.panel.Show()
			a.panel.Focus()
		}
	}()
}

// openSettings 打开设置窗口。窗口只有一个，已打开时跳到指定分区。
func (a *App) openSettings(section, arg string) {
	if section == "hotkeys" {
		arg = hotkeyID(arg)
	}
	if a.settings != nil && !a.settings.IsDestroyed() {
		a.settings.Show()
		a.settings.Focus()
		mygo.App.Focus()
		if section != "" {
			_ = SettingsNavigate.Emit(a.settings, SettingsTarget{Section: section, Arg: arg})
		}
		return
	}
	u := "/settings.html"
	if section != "" {
		u += "?section=" + url.QueryEscape(section) + "&arg=" + url.QueryEscape(arg)
	}
	glass := platform.GlassSupported()
	cfg := a.config.Get()
	opts := mygo.WindowOptions{
		Title:         "Yojigen Pocket 设置",
		Width:         1040, // 道具库的卡片网格要这么宽
		Height:        700,
		MinWidth:      780,
		MinHeight:     520,
		StateKey:      "settings",
		TitleBarStyle: mygo.TitleBarHidden,
		Hidden:        true,
		Transparent:   glass,
		URL:           u,
	}
	if glass && cfg.Appearance.Material != "none" {
		opts.Vibrancy = mygo.VibrancySidebar
	} else {
		opts.BackgroundColor = "light-dark(#f4f5f7, #1d1f24)"
	}
	win := newWindow(opts)
	a.settings = win
	win.OnReadyToShow(func() {
		a.registerHotkeyCapture(win)
		win.Show()
		win.Focus()
		mygo.App.Focus()
	})
	win.OnClosed(func() {
		a.settings = nil
		a.suspendHotkeys(false) // 录到一半就关了窗口：把热键恢复回来
		a.setHotkeyRecording(false)
		a.updatePolicy()
	})
	a.updatePolicy()
}

func (a *App) createTray() {
	icon := trayIconColor
	if runtime.GOOS == "darwin" {
		icon = trayIconTemplate
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:           icon,
		IconIsTemplate: runtime.GOOS == "darwin",
		ToolTip:        "Yojigen Pocket",
		Menu:           a.trayMenu(nil),
	})
	if err != nil {
		logError("tray", "创建托盘图标失败：%v", err)
		return
	}
	// Windows 托盘左键触发 OnClick、右键弹出 Menu；macOS/Linux 有 Menu 时左键直接展开菜单（Linux 注册 OnClick 还会拖慢菜单响应）。
	if runtime.GOOS == "windows" {
		tray.OnClick(func() { a.showPanel("") })
	}
	a.tray = tray
}

// --- 配置应用 ---

func (a *App) applyTheme(cfg *store.Config) {
	switch cfg.Appearance.Theme {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

func (a *App) applyProxy(cfg *store.Config) {
	if err := netcfg.Apply(netcfg.Config{
		Mode:     cfg.Proxy.Mode,
		Scheme:   cfg.Proxy.Scheme,
		Host:     cfg.Proxy.Host,
		Port:     cfg.Proxy.Port,
		Username: cfg.Proxy.Username,
		Password: cfg.Proxy.Password,
	}); err != nil {
		logWarn("proxy", "网络代理配置未生效：%v", err)
	}
}

func (a *App) ensureBlockWatch(cfg *store.Config) {
	if len(cfg.BlockRules) == 0 {
		return
	}
	a.blockWatch.Do(func() {
		if a.blockCheckCh == nil {
			a.blockCheckCh = make(chan struct{}, 1)
		}
		ctx := a.runCtx
		if ctx == nil {
			ctx = context.Background()
		}
		go a.watchBlockedApps(ctx)
	})
}

func (a *App) triggerBlockCheck() {
	if a.blockCheckCh == nil {
		return
	}
	select {
	case a.blockCheckCh <- struct{}{}:
	default:
	}
}

// configApplied 让新配置生效：代理、主题、材质、热键，并通知所有窗口。
func (a *App) configApplied() {
	cfg := a.config.Get()
	a.configureLog()
	a.applyProxy(cfg)
	a.applyTheme(cfg)
	if a.panel != nil && platform.GlassSupported() {
		a.panel.SetVibrancy(material(cfg))
	}
	a.ensureBlockWatch(cfg)
	a.syncBlockedApp()
	a.applyHotkeys(cfg)
	a.applyPin(cfg)
	if a.clipboard != nil {
		a.clipboard.Prune() // 改短了保留天数或条数，马上按新设置清理
	}
	hotkeysChanged := a.trayHotkeysOff.Swap(cfg.HotkeysOff) != cfg.HotkeysOff
	clipPausedChanged := a.trayClipPaused.Swap(cfg.Clipboard.Paused) != cfg.Clipboard.Paused
	winKeyHookChanged := a.trayWinKeyHook.Swap(cfg.WinKeyHook) != cfg.WinKeyHook
	if hotkeysChanged || clipPausedChanged || winKeyHookChanged {
		a.refreshTray(a.windowList()) // 托盘菜单里的勾跟着变
	}
	if a.updater != nil {
		a.updater.ApplyConfig(cfg)
	}
	ConfigChanged.Broadcast(a.configView())
}

func (a *App) setClipboardPaused(paused bool) error {
	err := a.config.Update(func(c *store.Config) {
		c.Clipboard.Paused = paused
	})
	if err != nil {
		return err
	}
	a.configApplied()
	ClipboardChanged.Broadcast(struct{}{})
	return nil
}

func (a *App) currentFrontApp() platform.App {
	if fake := a.frontHook.Load(); fake != nil {
		return *fake
	}
	return platform.FrontAppQuick()
}

func (a *App) matchedBlockRule(cfg *store.Config, front platform.App) *store.AppBlockRule {
	if cfg == nil || len(cfg.BlockRules) == 0 {
		return nil
	}
	for i := range cfg.BlockRules {
		r := &cfg.BlockRules[i]
		if platform.AppMatches(r.App, front) {
			cp := *r
			cp.Hotkeys = slices.Clone(r.Hotkeys)
			return &cp
		}
	}
	return nil
}

func ruleSignature(r *store.AppBlockRule) string {
	if r == nil {
		return ""
	}
	hks := slices.Clone(r.Hotkeys)
	slices.Sort(hks)
	return strings.ToLower(r.App) + "|" + r.Mode + "|" + strings.Join(hks, ",")
}

func ruleBlocksHotkey(r *store.AppBlockRule, id string) bool {
	if r == nil {
		return false
	}
	switch r.Mode {
	case "only":
		return slices.Contains(r.Hotkeys, id)
	case "except":
		return !slices.Contains(r.Hotkeys, id)
	default: // "all"
		return true
	}
}

// syncBlockedApp 检查当前前台程序是否命中屏蔽规则，变化时更新状态并增量调整快捷键。
func (a *App) syncBlockedApp() {
	if a.config == nil {
		return
	}
	cfg := a.config.Get()
	rule := a.matchedBlockRule(cfg, a.currentFrontApp())
	sig := ruleSignature(rule)
	a.hotkeyMu.Lock()
	changed := a.activeBlockSig != sig
	a.activeBlockSig = sig
	a.activeBlockRule = rule
	a.hotkeyMu.Unlock()
	if !changed {
		return
	}
	switch {
	case rule == nil:
		logInfo("hotkey", "屏蔽的程序离开前台，恢复快捷键")
	case rule.Mode == "only":
		logInfo("hotkey", "%s 在前台，按规则暂停 %d 个快捷键", rule.App, len(rule.Hotkeys))
	case rule.Mode == "except":
		logInfo("hotkey", "%s 在前台，按规则仅保留 %d 个快捷键", rule.App, len(rule.Hotkeys))
	default:
		logInfo("hotkey", "%s 在前台，暂停全部快捷键", rule.App)
	}
	a.applyHotkeys(cfg)
}

// watchBlockedApps 监听前台程序切换：Windows 使用 SetWinEventHook(EVENT_SYSTEM_FOREGROUND)
// 零轮询即时响应；其他平台回退为 500ms 轻量检查。
func (a *App) watchBlockedApps(ctx context.Context) {
	a.syncBlockedApp()
	if platform.WatchForeground(ctx, a.triggerBlockCheck) {
		for {
			select {
			case <-ctx.Done():
				return
			case <-a.blockCheckCh:
				a.syncBlockedApp()
			}
		}
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.blockCheckCh:
			a.syncBlockedApp()
		case <-ticker.C:
			a.syncBlockedApp()
		}
	}
}

// setHotkeysOff 打开或关掉「禁用全部快捷键」：托盘菜单和设置里的开关都走这里。
func (a *App) setHotkeysOff(off bool) {
	if err := a.config.Update(func(c *store.Config) { c.HotkeysOff = off }); err != nil {
		logError("hotkey", "保存设置失败：%v", err)
		return
	}
	a.configApplied()
}

// setWinKeyHook 热开关 Windows 低级键盘钩子（WH_KEYBOARD_LL）。
func (a *App) setWinKeyHook(on bool) {
	if err := a.config.Update(func(c *store.Config) { c.WinKeyHook = on }); err != nil {
		logError("hotkey", "保存设置失败：%v", err)
		return
	}
	a.configApplied()
}

func (a *App) setHotkeyRecording(active bool) {
	if err := platform.SetKeyHookRecording(active); err != nil {
		logWarn("hotkey", "切换快捷键录制钩子失败：%v", err)
	}
}

func (a *App) setKeyTestHook(active bool) {
	if err := platform.SetKeyHookTest(active); err != nil {
		logWarn("hotkey", "切换按键测试钩子失败：%v", err)
	}
}

func (a *App) hasDetachedFeature(feature string) bool {
	a.detachedMu.Lock()
	defer a.detachedMu.Unlock()
	for _, d := range a.detached {
		if d.info.Feature == feature {
			return true
		}
	}
	return false
}

// applyHotkeys 重新注册全部全局热键。注册失败的记下来显示在设置里。
// suspendHotkeys 暂停或恢复全部全局热键。
func (a *App) suspendHotkeys(suspend bool) {
	a.hotkeyMu.Lock()
	changed := a.hotkeysSuspended != suspend
	a.hotkeysSuspended = suspend
	a.hotkeyMu.Unlock()
	a.hotkeyCapture.Store(suspend)
	if changed {
		a.applyHotkeys(a.config.Get())
	}
}

// newWindow 创建窗口，并关掉 WebView 和系统自带的菜单：
//   - 右键菜单由页面自己画（src/shared/contextmenu.js 和各功能的菜单）。在这里拦，嵌在页面里的
//     PDF、扩展和脚本的页面也都管得到。
//   - Windows 上单按 Alt 不再把焦点交给窗口的系统菜单，Alt 加数字这类快捷键松手后能接着打字。
func newWindow(opts mygo.WindowOptions) *mygo.Window {
	win := mygo.NewWindow(opts)
	win.Page().OnContextMenu(func(e *mygo.ContextMenuEvent) { e.PreventDefault() })
	win.OnReadyToShow(func() { platform.KeepAltInPage(win.NativeHandle()) })
	return win
}

func (a *App) registerHotkeyCapture(win *mygo.Window) {
	platform.RegisterHotkeyCapture(win.NativeHandle(), &a.hotkeyCapture, func(accel string) {
		_ = HotkeyCaptured.Emit(win, accel)
	})
}

func (a *App) applyHotkeys(cfg *store.Config) {
	a.hotkeyMu.Lock()
	defer a.hotkeyMu.Unlock()
	if a.regByID == nil {
		a.regByID = map[string]string{}
	}
	unregisterAll := func() {
		for id, accel := range a.regByID {
			mygo.GlobalShortcut.Unregister(accel)
			delete(a.regByID, id)
		}
	}
	if a.hotkeysSuspended {
		unregisterAll()
		if err := platform.ConfigureKeyHook(cfg.WinKeyHook && !cfg.HotkeysOff, nil); err != nil {
			logWarn("hotkey", "更新低级键盘钩子失败：%v", err)
		}
		return
	}
	if cfg.HotkeysOff {
		unregisterAll()
		_ = platform.ConfigureKeyHook(false, nil)
		a.hotkeyErrors = nil // 没注册，也就谈不上注册失败
		logDebug("hotkey", "全部快捷键已禁用")
		return
	}
	// 每次 applyHotkeys 也实时同步一次当前前台规则（配置刚改完时立刻生效）。
	rule := a.matchedBlockRule(cfg, a.currentFrontApp())
	a.activeBlockRule = rule
	a.activeBlockSig = ruleSignature(rule)

	type wantEntry struct {
		accel string
		fn    func()
	}
	want := map[string]wantEntry{}
	errs := map[string]string{}
	owner := map[string]string{} // 已占用组合键（统一写法）→ 用着它的那一项

	plan := func(id, accel string, fn func()) bool {
		if accel == "" || ruleBlocksHotkey(rule, id) {
			return false
		}
		key := accelKey(accel)
		if first, taken := owner[key]; taken {
			errs[id] = "和「" + a.hotkeyOwnerName(first) + "」用了同一个快捷键"
			return false
		}
		owner[key] = id
		want[id] = wantEntry{accel: accel, fn: fn}
		return true
	}

	mainHotkey := a.mainHotkey(cfg)
	if !ruleBlocksHotkey(rule, "main") {
		if !plan("main", mainHotkey, a.togglePanel) && mainHotkey == store.DefaultHotkey {
			plan("fallback", "Alt+Shift+Space", a.togglePanel)
		}
	}
	for _, b := range a.hotkeyBindings(cfg) {
		plan(b.id, b.accel, b.run)
	}

	// 第一步：只注销不再需要或组合键已变更的热键，未受影响的保持不断开。
	for id, oldAccel := range a.regByID {
		w, ok := want[id]
		if !ok || w.accel != oldAccel {
			mygo.GlobalShortcut.Unregister(oldAccel)
			delete(a.regByID, id)
		}
	}

	// 第二步：只注册新增或变更的热键；注册失败的主热键退回备选组合，开启低级键盘钩子时兜底接管 Win+V 等系统占用热键。
	var hookBindings []platform.HookBinding
	order := slices.Sorted(maps.Keys(want))
	for _, id := range order {
		w := want[id]
		if cur, ok := a.regByID[id]; ok && cur == w.accel {
			continue
		}
		hotkeyID := id
		fn := w.fn
		wrapped := func() {
			// 前台刚换成被屏蔽程序、还没来得及注销的那一下：二次校验不响应。
			if ruleBlocksHotkey(a.matchedBlockRule(a.config.Get(), a.currentFrontApp()), hotkeyID) {
				return
			}
			fn()
		}
		if err := mygo.GlobalShortcut.Register(w.accel, wrapped); err != nil {
			if cfg.WinKeyHook && platform.KeyHookSupported() {
				if errHook := platform.CanHookAccel(w.accel); errHook == nil {
					hookBindings = append(hookBindings, platform.HookBinding{ID: id, Accel: w.accel, Fn: wrapped})
					continue
				} else {
					errs[id] = errHook.Error()
					continue
				}
			}
			errs[id] = err.Error()
			if id == "main" && mainHotkey == store.DefaultHotkey {
				fbAccel := "Alt+Shift+Space"
				if _, taken := owner[accelKey(fbAccel)]; !taken {
					if err2 := mygo.GlobalShortcut.Register(fbAccel, func() {
						if ruleBlocksHotkey(a.matchedBlockRule(a.config.Get(), a.currentFrontApp()), "main") {
							return
						}
						a.togglePanel()
					}); err2 == nil {
						owner[accelKey(fbAccel)] = "fallback"
						a.regByID["fallback"] = fbAccel
						errs["main"] = "Alt+Space 已被其他程序占用，暂时改用 Alt+Shift+Space。可以在设置里换一个。"
					}
				}
			}
			continue
		}
		a.regByID[id] = w.accel
	}
	if err := platform.ConfigureKeyHook(cfg.WinKeyHook, hookBindings); err != nil {
		for _, b := range hookBindings {
			errs[b.ID] = err.Error()
		}
	}

	// 每次改设置都会重新同步一遍，只记新出现的问题，免得同一条警告反复刷。
	for id, msg := range errs {
		if a.hotkeyErrors[id] != msg {
			logWarn("hotkey", "快捷键没有生效（%s）：%s", a.hotkeyOwnerName(id), msg)
		}
	}
	logDebug("hotkey", "已注册 %d 个快捷键", len(a.regByID))
	a.hotkeyErrors = errs
}

// mainHotkey 是实际生效的唤出快捷键。
func (a *App) mainHotkey(cfg *store.Config) string {
	if v := os.Getenv("POCKET_HOTKEY"); v != "" {
		return v // 测试和开发时临时覆盖，不抢正式版的热键
	}
	return cfg.Hotkey
}

// hotkeyBinding 是一个要注册的全局快捷键。
type hotkeyBinding struct {
	id, accel string
	run       func()
}

// hotkeyBindings 按注册顺序列出唤出快捷键以外的全部全局快捷键：直达快捷键（含脚本头部写的）、连点器和键盘宏、摸鱼阅读。
// 按 ID 排好序：两项撞了同一个组合键时，每次都是同一项生效，提示也稳定。
func (a *App) hotkeyBindings(cfg *store.Config) []hotkeyBinding {
	var out []hotkeyBinding
	all := map[string]string{}
	for id, k := range a.commands.Hotkeys() {
		all[id] = k
	}
	for id, k := range cfg.Hotkeys {
		all[id] = k
	}
	for _, id := range slices.Sorted(maps.Keys(all)) {
		if a.itemOff(cfg, id) {
			continue // 停用的项不占快捷键
		}
		out = append(out, hotkeyBinding{id, all[id], func() { a.runByHotkey(id) }})
	}
	autoKeys := a.auto.hotkeys()
	for _, id := range slices.Sorted(maps.Keys(autoKeys)) {
		if a.itemOff(cfg, id) {
			continue
		}
		out = append(out, hotkeyBinding{id, autoKeys[id], func() { a.auto.toggle(id, a.host.Notify) }})
	}
	// 窗口置顶只有 Windows 能做；别的系统上（测试时强制显示了设置页）不去占这个组合键。
	if platform.PinSupported() && !a.itemOff(cfg, pinHotkeyID) {
		// 放到后台做：目标程序卡死时，动它的窗口要一直等，不能拖住快捷键所在的线程。
		out = append(out, hotkeyBinding{pinHotkeyID, cfg.Pin.Hotkey, func() { go a.togglePin() }})
	}
	for _, b := range []hotkeyBinding{
		{"reader-boss", cfg.Reader.BossKey, a.toggleReader},
		{"reader-prev", cfg.Reader.PrevKey, func() { a.readerCommand("prev") }},
		{"reader-next", cfg.Reader.NextKey, func() { a.readerCommand("next") }},
	} {
		if !a.itemOff(cfg, b.id) {
			out = append(out, b)
		}
	}
	return out
}

// itemOff 报告一项是不是被停用了：在道具库里关掉的、所属的功能或扩展整个停用了的、内置模块被关掉的。
// 停用的项搜不到，快捷键不注册，从道具库、快捷键、URI 都打不开。软件自身命令（self:*）始终可用。
func (a *App) itemOff(cfg *store.Config, id string) bool {
	if strings.HasPrefix(id, "self:") {
		return false
	}
	switch id {
	case "reader-boss":
		// 老板键就是「隐藏/显示阅读器」的快捷键，单独关掉那个命令它也不响应。
		return slices.Contains(cfg.Disabled, "features:reader") || slices.Contains(cfg.Disabled, store.BossCommand)
	case "reader-prev", "reader-next":
		return slices.Contains(cfg.Disabled, "features:reader")
	case "auto:clicker":
		return slices.Contains(cfg.Disabled, "features:clicker")
	case pinHotkeyID:
		return slices.Contains(cfg.Disabled, "features:pin")
	}
	if strings.HasPrefix(id, "macro:") {
		return slices.Contains(cfg.Disabled, "features:macro")
	}
	if slices.Contains(cfg.Disabled, id) {
		return true
	}
	if owner := a.features.OwnerOf(id); owner != "" {
		return slices.Contains(cfg.Disabled, owner)
	}
	if name, ok := strings.CutPrefix(id, "module:"); ok {
		m, exists := cfg.Modules[name]
		return exists && !m.Enabled
	}
	if plug, _, ok := a.plugins.OwnerOf(id); ok {
		return slices.Contains(cfg.DisabledPlugins, plug)
	}
	return false
}

// accelKey 把组合键统一成一种规范写法（按当前系统展开 CmdOrCtrl、归一化修饰键别名与顺序），用来比较两个组合键是不是同一个。
func accelKey(accel string) string {
	s := strings.TrimSpace(accel)
	if s == "" {
		return ""
	}
	raw := strings.Split(s, "+")
	var parts []string
	for _, p := range raw {
		if t := strings.TrimSpace(p); t != "" {
			parts = append(parts, t)
		}
	}
	if strings.HasSuffix(s, "++") || s == "+" {
		parts = append(parts, "+")
	}
	mac := runtime.GOOS == "darwin"
	var mods []string
	addMod := func(m string) {
		if !slices.Contains(mods, m) {
			mods = append(mods, m)
		}
	}
	var keys []string
	for _, p := range parts {
		low := strings.ToLower(p)
		switch low {
		case "cmdorctrl":
			if mac {
				addMod("cmd")
			} else {
				addMod("ctrl")
			}
		case "cmd", "command", "⌘":
			if mac {
				addMod("cmd")
			} else {
				addMod("win")
			}
		case "win", "windows", "super", "meta":
			if mac {
				addMod("cmd")
			} else {
				addMod("win")
			}
		case "ctrl", "control", "⌃":
			addMod("ctrl")
		case "alt", "option", "opt", "⌥":
			addMod("alt")
		case "shift", "⇧":
			addMod("shift")
		case "return":
			keys = append(keys, "enter")
		case "esc":
			keys = append(keys, "escape")
		case "arrowup":
			keys = append(keys, "up")
		case "arrowdown":
			keys = append(keys, "down")
		case "arrowleft":
			keys = append(keys, "left")
		case "arrowright":
			keys = append(keys, "right")
		default:
			keys = append(keys, low)
		}
	}
	modOrder := map[string]int{"cmd": 0, "win": 1, "ctrl": 2, "alt": 3, "shift": 4}
	slices.SortFunc(mods, func(a, b string) int { return modOrder[a] - modOrder[b] })
	return strings.Join(append(mods, keys...), "+")
}

// hotkeyID 把「隐藏/显示阅读器」这个命令换成老板键：两个说的是同一个快捷键。
func hotkeyID(id string) string {
	if id == store.BossCommand {
		return "reader-boss"
	}
	return id
}

// hotkeyTaken 返回已经用着这个组合键的另一项的 ID；没人用时返回空。
func (a *App) hotkeyTaken(cfg *store.Config, id, accel string) string {
	key := accelKey(accel)
	if key == "" {
		return ""
	}
	if id != "main" && key == accelKey(a.mainHotkey(cfg)) {
		return "main"
	}
	for _, b := range a.hotkeyBindings(cfg) {
		if hotkeyID(b.id) != hotkeyID(id) && b.accel != "" && accelKey(b.accel) == key {
			return b.id
		}
	}
	return ""
}

// hotkeyOwnerName 是一个快捷键使用者给人看的名字（提示“和谁重复了”用）。
func (a *App) hotkeyOwnerName(id string) string {
	switch id {
	case "main", "fallback":
		return "唤出 Yojigen Pocket"
	case "reader-boss":
		return "摸鱼阅读的老板键"
	case "reader-prev":
		return "摸鱼阅读的上一页"
	case "reader-next":
		return "摸鱼阅读的下一页"
	case "auto:clicker":
		return "连点器"
	case pinHotkeyID:
		return "窗口置顶"
	}
	if strings.HasPrefix(id, "macro:") {
		return "键盘宏"
	}
	if name, ok := strings.CutPrefix(id, "module:"); ok {
		if meta, ok := moduleMeta[name]; ok {
			return meta.title
		}
	}
	if a.engine != nil {
		if it, ok := a.engine.Resolve(id); ok {
			return it.Title
		}
	}
	return id
}

func normalizeHotkeyInputMode(v string) string {
	switch v {
	case "selection", "clipboard", "both", "none":
		return v
	default:
		return "selection"
	}
}

func resolveHotkeyInput(mode string, readSelection, readClipboard func() string) string {
	clipboardText := func() string {
		if text := readClipboard(); strings.TrimSpace(text) != "" {
			return text
		}
		return ""
	}
	switch normalizeHotkeyInputMode(mode) {
	case "none":
		return ""
	case "clipboard":
		return clipboardText()
	case "both":
		if text := readSelection(); text != "" {
			return text
		}
		return clipboardText()
	default:
		return readSelection()
	}
}

// featureSkipsDefaultSelection 报告某功能页在用户未显式配置热键带入方式时，是否应跳过默认划词读取/模拟复制。
// 剪贴板历史本身不应反向模拟 Ctrl+C 碰剪贴板；其余不接收文本 input 的功能也没必要触发等待和模拟复制。
func featureSkipsDefaultSelection(feature string) bool {
	switch feature {
	case "clipboard", "snippets", "sticky", "reader", "hosts", "pin", "clicker", "macro", "inputtest", "ocr", "filetype", "random":
		return true
	}
	return false
}

func (a *App) runByHotkey(id string) {
	go func() {
		cfg := a.config.Get()
		if a.itemOff(cfg, id) {
			return // 停用的项不注册快捷键；URI 和测试钩子也走这里，同样不执行
		}
		detach := cfg.DetachOnHotkey[id]
		inputMode := cfg.HotkeyInput[id]
		// 内置模块：有页面的开页面（计算器、剪贴板、文件搜索），其余的带着前缀打开搜索框。
		if name, isModule := strings.CutPrefix(id, "module:"); isModule {
			page, hasPage := modulePages[name]
			if !hasPage {
				a.recordUsage("scope:" + name)
				a.openModule(name)
				return
			}
			id = page
			if !detach {
				detach = cfg.DetachOnHotkey[id]
			}
			if inputMode == "" {
				inputMode = cfg.HotkeyInput[id]
			}
		}
		it, ok := a.engine.Resolve(id)
		isView := ok && len(it.Actions) > 0 && it.Actions[0].Type == core.ActionView && it.Actions[0].View != nil
		if isView && (id == "features:clipboard" || id == "features:snippets") {
			feat := strings.TrimPrefix(id, "features:")
			if a.overlayWindowMode(feat) != "panel" {
				a.recordUsage(it.ID)
				a.toggleOverlay(feat)
				return
			}
		}
		// 功能页和脚本：按该快捷键的带入设置读取选中的文字或剪贴板文字。
		// 功能页直接填进输入框；脚本可以用 {selection} 和 POCKET_SELECTION 拿到。
		captured := ""
		skipDefaultSel := isView && it.Actions[0].View.Type == "feature" && inputMode == "" && featureSkipsDefaultSelection(it.Actions[0].View.Feature)
		if ok && !skipDefaultSel && ((isView && it.Actions[0].View.Type == "feature") || it.Source == "scripts") {
			// 带入的内容可能来自剪贴板；上下文里的“选中文字”只记真正选中的，
			// 免得脚本的 {selection} / POCKET_SELECTION 拿到的其实是剪贴板。
			selected := ""
			captured = resolveHotkeyInput(inputMode, func() string {
				selected = a.captureSelection()
				return selected
			}, mygo.Clipboard.ReadText)
			c := a.engine.Context()
			c.Selection = selected
			a.engine.SetContext(c)
		}
		if isView {
			view := *it.Actions[0].View
			if captured != "" && view.Type == "feature" && view.Input == "" {
				view.Input = captured
			}
			v := &view
			if (detach || cfg.DetachOnHotkey[id]) && (v.Type == "feature" || v.URL != "") {
				if _, err := a.detach(detachRequestFor(v)); err != nil {
					a.host.Notify("打开失败", err.Error())
					return
				}
				a.recordUsage(it.ID)
				return
			}
			a.recordUsage(it.ID)
			a.showPanelWithView(v)
			return
		}
		err := a.engine.ExecuteByID(context.Background(), id, func(ev core.ExecEvent) {
			// 需要界面的结果（视图、作用域）：把主窗口打开再交给页面处理。
			switch ev.Kind {
			case "view":
				a.showPanelWithView(ev.View)
			case "scope", "input", "toast", "error", "append", "done":
				if !a.panel.IsVisible() {
					a.showPanel("")
				}
				_ = ExternalEvent.Emit(a.panel, ev)
			}
		})
		if err != nil {
			a.host.Notify("命令执行失败", err.Error())
		}
	}()
}

// handleURL 处理 yojigen-pocket:// 链接。
//
//	yojigen-pocket://query?q=文字     打开主窗口并填入文字
//	yojigen-pocket://run/<命令 ID>    执行命令。来自网页的链接可能是诱导，
//	                                  所以只有白名单里的命令会直接执行，其余只是填入搜索框。
func (a *App) handleURL(raw string) {
	// 被链接唤起启动时，链接可能比窗口先到。
	a.urlMu.Lock()
	if !a.isReady {
		a.pendingURL = raw
		a.urlMu.Unlock()
		return
	}
	a.urlMu.Unlock()

	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	switch u.Host {
	case "query":
		a.showPanel(u.Query().Get("q"))
	case "run":
		id := strings.TrimPrefix(path.Clean(u.EscapedPath()), "/")
		if unescaped, err := url.PathUnescape(id); err == nil {
			id = unescaped
		}
		if slices.Contains(a.config.Get().URIAllowlist, id) {
			a.runByHotkey(id)
			return
		}
		if it, ok := a.engine.Resolve(id); ok {
			a.showPanel(it.Title)
		} else {
			a.showPanel("")
		}
	default:
		a.showPanel("")
	}
}

// watchHome 监听用户目录：文件一变就重新加载对应的部分。
func (a *App) watchHome(ctx context.Context) {
	w, err := mygo.WatchFiles(ctx, a.paths.Home, mygo.FileWatchOptions{
		Recursive: true,
		Debounce:  200 * time.Millisecond,
		Ignore: func(p string, isDir bool) bool {
			top, _, _ := strings.Cut(p, "/")
			switch top {
			case "data", "cache", "logs", ".git":
				return true
			}
			return false
		},
	})
	if err != nil {
		logError("app", "监听用户目录失败：%v", err)
		return
	}
	go func() {
		for {
			events, err := w.Next(ctx)
			if err != nil {
				return
			}
			a.onHomeChanged(events)
		}
	}()
}

func (a *App) onHomeChanged(events []mygo.FileEvent) {
	var config, commands, plugins, snippets, ui, notes, scratches bool
	for _, e := range events {
		top, _, _ := strings.Cut(e.Path, "/")
		switch top {
		case "config.json":
			config = true
		case "commands":
			commands = true
		case "plugins":
			plugins = true
		case "snippets":
			snippets = true
		case "ui":
			ui = true
		case "notes":
			notes = true
		case "scratches":
			scratches = true
		}
	}
	if commands {
		a.commands.Reload()
		a.applyHotkeys(a.config.Get())
	}
	if plugins {
		a.plugins.Reload()
		a.pluginHost.prune()
		a.applyHotkeys(a.config.Get())
	}
	if snippets {
		a.snippets.Reload()
	}
	if notes {
		go a.syncEditorsDir("notes")
	}
	if scratches {
		go a.syncEditorsDir("scratches")
	}
	if config && a.config.Reload() {
		a.configApplied()
	}
	if commands || plugins || snippets || config || notes || scratches {
		ResultsChanged.Broadcast(struct{}{})
	}
	if ui {
		UserAssetsChanged.Broadcast(a.userAssets())
	}
}
