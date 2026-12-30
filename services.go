package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/netcfg"
	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/providers"
	"yojigen-pocket/internal/sticky"
	"yojigen-pocket/internal/store"
)

func ctxBackground() context.Context { return context.Background() }

// 后端发给页面的事件。
var (
	// PanelShown 在主窗口显示时发送。
	PanelShown = mygo.NewEvent[PanelShownEvent]("panel:shown")
	// ConfigChanged 在配置变化后发送给所有窗口。
	ConfigChanged = mygo.NewEvent[ConfigView]("config:changed")
	// ThemeChanged 在系统深浅色变化时发送。
	ThemeChanged = mygo.NewEvent[bool]("theme:changed")
	// ResultsChanged 告诉界面数据源有变化，当前查询要重新跑。
	ResultsChanged = mygo.NewEvent[struct{}]("results:changed")
	// UserAssetsChanged 在 ui 目录的文件变化后发送。
	UserAssetsChanged = mygo.NewEvent[UserAssets]("assets:changed")
	// SettingsNavigate 让已打开的设置窗口跳到某个分区。
	SettingsNavigate = mygo.NewEvent[SettingsTarget]("settings:navigate")
	// ExternalEvent 是直达热键等非界面入口产生的执行事件。
	ExternalEvent = mygo.NewEvent[core.ExecEvent]("exec:external")
	// WindowsChanged 在独立窗口打开、关闭、显示、隐藏后发送。
	WindowsChanged = mygo.NewEvent[[]WindowInfo]("windows:changed")
	// FeatureInput 让已打开的独立窗口换上新的输入。
	FeatureInput = mygo.NewEvent[FeatureInputEvent]("feature:input")
	// ReaderCommand 是发给阅读器的命令：prev、next、autopage。
	ReaderCommand = mygo.NewEvent[string]("reader:command")
	// PayloadArrived 在主窗口已经显示之后补上带入的内容（选中的文字读得慢时）。
	PayloadArrived = mygo.NewEvent[PayloadInfo]("panel:payload")
	// ClipboardChanged 在剪贴板历史有变化时发送（剪贴板页据此刷新）。
	ClipboardChanged = mygo.NewEvent[struct{}]("clipboard:changed")
	// OverlayShown 在剪贴板快捷浮窗（贴边抽屉 / 光标浮窗）每次唤出时发送。
	OverlayShown = mygo.NewEvent[OverlayShowEvent]("overlay:shown")
	// StickyChanged 在桌面便利贴新建、编辑、开关、归档或删除后广播。
	StickyChanged = mygo.NewEvent[struct{}]("sticky:changed")
	// StickyUpdated 在后端主动更新单张便利贴状态（如托盘取消穿透）时发送给该窗口。
	StickyUpdated = mygo.NewEvent[sticky.Note]("sticky:updated")
	// HotkeyCaptured 在系统保留按键（如 Windows 的 Alt+Space）被窗口快捷键录制拦截时发送。
	HotkeyCaptured = mygo.NewEvent[string]("hotkey:captured")
	// InputTestKey 在 Windows 低级键盘钩子开启且按键测试运行时实时发送底层按键事件。
	InputTestKey = mygo.NewEvent[platform.KeyHookEvent]("inputtest:key")
	// UpdateChanged 在主程序版本检查或更新下载状态变化时发送。
	UpdateChanged = mygo.NewEvent[UpdateSnapshot]("update:changed")
)

// PanelShownEvent 描述这次唤出。
type PanelShownEvent struct {
	View    *core.View   `json:"view,omitempty"`    // 直接进入的页面
	Payload *PayloadInfo `json:"payload,omitempty"` // 带入的内容：选中的文字、刚复制的文字、图片或文件
	Query   string       `json:"query,omitempty"`   // 外部指定的输入
	Keep    bool         `json:"keep,omitempty"`    // 保留上次的输入
	Resume  bool         `json:"resume,omitempty"`  // 原样显示回来，页面什么都不用改
}

// SettingsTarget 是设置窗口要跳转的位置。
type SettingsTarget struct {
	Section string `json:"section"`
	Arg     string `json:"arg,omitempty"`
}

// UserAssets 是用户的主题和界面钩子文件内容。
type UserAssets struct {
	ThemeCSS string `json:"themeCss"`
	UserCSS  string `json:"userCss"`
	UserJS   string `json:"userJs"`
}

// AppInfo 是页面启动时需要的信息。
type AppInfo struct {
	E2E            bool        `json:"e2e,omitempty"` // 测试构建：允许端到端测试查看扩展页面内部
	Platform       string      `json:"platform"`      // darwin | windows | linux
	Version        string      `json:"version"`
	GlassSupported bool        `json:"glassSupported"`
	Dark           bool        `json:"dark"`
	Paths          store.Paths `json:"paths"`
}

// ConfigView 是配置和它的错误状态。
type ConfigView struct {
	Config       store.Config      `json:"config"`
	LoadError    string            `json:"loadError,omitempty"`
	HotkeyErrors map[string]string `json:"hotkeyErrors,omitempty"`
	OpenAtLogin  bool              `json:"openAtLogin"`
	SystemAccent string            `json:"systemAccent,omitempty"`
}

func (a *App) configView() ConfigView {
	a.hotkeyMu.Lock()
	errs := a.hotkeyErrors
	a.hotkeyMu.Unlock()
	v := ConfigView{
		Config:       *a.config.Get(),
		LoadError:    a.config.LoadError(),
		HotkeyErrors: errs,
		OpenAtLogin:  mygo.App.OpenAtLogin(),
	}
	if c := mygo.Theme.Preferences().Accent; c.A != 0 {
		v.SystemAccent = fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return v
}

func (a *App) userAssets() UserAssets {
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(a.paths.UI, name))
		if err != nil {
			return ""
		}
		return string(raw)
	}
	return UserAssets{ThemeCSS: read("theme.css"), UserCSS: read("user.css"), UserJS: read("user.js")}
}

// Launcher 是主窗口页面调用的服务。
type Launcher struct{ a *App }

// Info 返回页面启动时需要的信息。
func (l *Launcher) Info() AppInfo {
	return AppInfo{
		Platform:       runtime.GOOS,
		Version:        l.a.version,
		GlassSupported: platform.GlassSupported(),
		Dark:           mygo.Theme.IsDark(),
		Paths:          l.a.paths,
		E2E:            allowSecondInstance, // 只有测试构建里为真
	}
}

// Config 返回当前配置。
func (l *Launcher) Config() ConfigView { return l.a.configView() }

// Assets 返回用户的主题和钩子文件。
func (l *Launcher) Assets() UserAssets { return l.a.userAssets() }

// Query 执行一次查询，结果分批推送。新查询会取消上一次。
func (l *Launcher) Query(ctx context.Context, req core.QueryRequest, out *mygo.Channel[core.Batch]) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l.a.queryMu.Lock()
	if l.a.queryCancel != nil {
		l.a.queryCancel()
	}
	l.a.queryCancel = cancel
	l.a.queryMu.Unlock()

	req.Payload = l.a.payloads.get(req.PayloadID)
	err := l.a.engine.Query(ctx, req, func(b core.Batch) error {
		if ctx.Err() != nil {
			return nil
		}
		return out.Send(b)
	})
	if errors.Is(err, mygo.ErrChannelClosed) {
		return nil
	}
	if err != nil && ctx.Err() == nil {
		logError("query", "查询 %q 失败：%v", req.Text, err)
	}
	return err
}

// Execute 执行一个动作，过程中的事件通过 out 推送。
func (l *Launcher) Execute(ctx context.Context, req core.ExecRequest, out *mygo.Channel[core.ExecEvent]) error {
	start := time.Now()
	logDebug("action", "执行 %s（第 %d 个动作）", req.Item, req.Action+1)
	err := l.a.engine.Execute(ctx, req, func(ev core.ExecEvent) { _ = out.Send(ev) })
	switch {
	case err != nil && ctx.Err() == nil:
		logWarn("action", "执行 %s 失败（%s）：%v", req.Item, sinceMillis(start), err)
	case time.Since(start) > 3*time.Second:
		logDebug("action", "%s 执行了 %s", req.Item, sinceMillis(start))
	}
	if err != nil && ctx.Err() == nil && !l.a.panel.IsVisible() {
		// 窗口已经隐藏，界面上的提示看不到，改用系统通知。
		l.a.host.Notify("执行失败", err.Error())
	}
	return err
}

// Hide 隐藏主窗口。
func (l *Launcher) Hide() { l.a.hidePanel() }

// SetInTool 记录主窗口当前是否停留在工具页面或命令作用域中（隐藏后不自动重置）。
func (l *Launcher) SetInTool(active bool) { l.a.panelInTool.Store(active) }

// ClipboardPayload 把剪贴板里的内容（文件、图片或文字）做成一块带进搜索框。剪贴板是空的时返回 null。
func (l *Launcher) ClipboardPayload() *PayloadInfo {
	return l.a.payloadInfo(l.a.clipboardPayload("paste"))
}

// TextPayload 把一段输出文字做成 Super Payload 带回主搜索框（用于回流连招）。
func (l *Launcher) TextPayload(text string) *PayloadInfo {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	p := l.a.payloads.put(core.Payload{Kind: core.PayloadText, Text: text, Source: "chain"})
	return l.a.payloadInfo(p)
}

// PayloadText 返回文字块的完整文字（按退格把块变回可以编辑的文字时用）。
func (l *Launcher) PayloadText(id string) string {
	if p := l.a.payloads.get(id); p != nil && p.Kind == core.PayloadText {
		return p.Text
	}
	return ""
}

// PopupMenu 在调用它的窗口里弹出系统自带的右键菜单，返回选中的那一项，没选返回 -1。
// 主窗口用它：菜单可以伸到窗口外面，不用为了放下菜单把窗口撑大。
func (l *Launcher) PopupMenu(ctx context.Context, entries []MenuEntry, x, y int) int {
	return l.a.popupMenu(mygo.CallerWindow(ctx), entries, x, y)
}

// ReorderPins 按首页上拖好的顺序保存固定的几项。
func (l *Launcher) ReorderPins(ids []string) { l.a.usage.ReorderPins(ids) }

// RecordUsage 记录一次前端内部跳转打开的功能页，使之计入首页排序。
func (l *Launcher) RecordUsage(id string) { l.a.recordUsage(id) }

// Resize 让主窗口跟随页面内容的大小。
func (l *Launcher) Resize(width, height int) { l.a.resizePanel(width, height) }

// CopyText 复制文本（文本视图里按回车复制全文）。
func (l *Launcher) CopyText(text string) { mygo.Clipboard.WriteText(text) }

// OpenExternal 用默认浏览器打开链接（Markdown 视图里的链接）。
func (l *Launcher) OpenExternal(target string) error {
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		return errors.New("只能打开 http / https 链接")
	}
	l.a.hidePanel()
	return openExternal(target)
}

// OpenSettings 打开设置窗口；section 可写成 "分区:参数" 直接定位到子项。
func (l *Launcher) OpenSettings(section string) {
	l.a.hidePanel()
	sec, arg, _ := strings.Cut(section, ":")
	l.a.openSettings(sec, arg)
}

// FilePreview 读取文件预览。
func (l *Launcher) FilePreview(path string) *providers.FileDetail { return l.a.fileDetail(path) }

// PauseBlur 在打开系统对话框时暂停失焦隐藏。
func (l *Launcher) PauseBlur(paused bool) { l.a.blurPaused.Store(paused) }

// PickFile 打开文件选择框（表单的 file 字段用）。
func (l *Launcher) PickFile(ctx context.Context) (string, error) {
	l.a.blurPaused.Store(true)
	defer l.a.blurPaused.Store(false)
	files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx)})
	if err != nil || len(files) == 0 {
		return "", err
	}
	return files[0], nil
}

// PluginCall 转发插件的请求。主页面只把来自当前插件 iframe 的消息转过来，
// PluginCall 是扩展页面里 window.pocket 的调用入口：tool 是页面属于哪个工具，按清单里声明的权限放行。
func (l *Launcher) PluginCall(ctx context.Context, plugin, tool, method string, args []any) (any, error) {
	return l.a.pluginHost.call(ctx, plugin, tool, method, args)
}

// Settings 是设置窗口调用的服务。
type Settings struct{ a *App }

// Info 返回页面启动时需要的信息。
func (s *Settings) Info() AppInfo { return (&Launcher{a: s.a}).Info() }

// Get 返回当前配置。
func (s *Settings) Get() ConfigView { return s.a.configView() }

// Save 保存配置并立即生效。
func (s *Settings) Save(cfg store.Config) (ConfigView, error) {
	c := cfg
	if err := s.a.config.Save(&c); err != nil {
		return ConfigView{}, err
	}
	s.a.configApplied()
	return s.a.configView(), nil
}

// Reset 恢复默认配置。
func (s *Settings) Reset() (ConfigView, error) {
	return s.Save(*store.DefaultConfig())
}

// TestProxy 使用指定代理配置发起轻量连通性测试，返回往返延迟（毫秒）。
func (s *Settings) TestProxy(ctx context.Context, cfg store.ProxyConfig) (int64, error) {
	return netcfg.Test(ctx, netcfg.Config{
		Mode:     cfg.Mode,
		Scheme:   cfg.Scheme,
		Host:     cfg.Host,
		Port:     cfg.Port,
		Username: cfg.Username,
		Password: cfg.Password,
	})
}

// PathOption 是路径下拉框里的一项：在这台电脑上找到的程序。
type PathOption struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Icon string `json:"icon"`
}

// DetectEditors 找这台电脑上装了的编辑器，列在「默认外部编辑器」的下拉框里。
func (s *Settings) DetectEditors() []PathOption {
	out := []PathOption{}
	for _, p := range platform.FindEditors() {
		out = append(out, PathOption{Name: p.Name, Path: p.Path, Icon: iconURL("file", p.Path)})
	}
	return out
}

// DetectEverything 找 es.exe（只有 Windows 有），列在「es.exe 路径」的下拉框里。
func (s *Settings) DetectEverything() []PathOption {
	out := []PathOption{}
	for _, p := range providers.EverythingCandidates() {
		name := "Everything"
		switch low := strings.ToLower(p); {
		case strings.Contains(low, `\scoop\`):
			name = "Scoop"
		case strings.Contains(low, `\chocolatey\`):
			name = "Chocolatey"
		case strings.Contains(low, `\winget\`):
			name = "winget"
		}
		out = append(out, PathOption{Name: name, Path: p, Icon: iconURL("file", p)})
	}
	return out
}

// PickProgram 打开选择框选一个程序（macOS 上可以直接选 .app），选了的位置填进路径框。
func (s *Settings) PickProgram(ctx context.Context, title string) (string, error) {
	opts := mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: title, ButtonLabel: "选择"}
	switch runtime.GOOS {
	case "darwin":
		opts.DefaultPath = "/Applications"
	case "windows":
		opts.Filters = []mygo.FileFilter{{Name: "程序", Extensions: []string{"exe", "cmd", "bat"}}, {Name: "所有文件", Extensions: []string{"*"}}}
	}
	files, err := mygo.Dialog.Open(opts)
	if err != nil || len(files) == 0 {
		return "", err
	}
	return files[0], nil
}

// RunningApp 是一个正在运行的程序，设置里挑屏蔽的程序时列出来。
type RunningApp struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Icon string `json:"icon"`
}

// RunningApps 列出正在运行的程序（有窗口的那些），不含 Pocket 自己。
func (s *Settings) RunningApps() []RunningApp {
	self, _ := os.Executable()
	out := []RunningApp{}
	for _, app := range platform.RunningApps() {
		if self != "" && app.Path != "" && strings.HasPrefix(self, app.Path) {
			continue // Windows 上是同一个 exe，macOS 上 exe 在这个 .app 里面
		}
		out = append(out, RunningApp{Name: app.Name, Path: app.Path, Icon: iconURL("file", app.Path)})
	}
	return out
}

// SetOpenAtLogin 设置开机启动。
func (s *Settings) SetOpenAtLogin(open bool) error { return mygo.App.SetOpenAtLogin(open) }

// ModuleInfo 描述一个搜索来源（内置模块）。
type ModuleInfo struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Icon        string `json:"icon"`
	Description string `json:"description"`
	// Internal 是内部来源：功能、窗口、脚本、扩展、系统、Pocket。它们在别处有更细的开关
	// （道具库里的每一项、扩展分区里的每个扩展），关掉整个来源还会搜不到「打开设置」，
	// 所以「搜索来源」页只在它被关掉时才列出来，给一个恢复的地方。
	Internal bool `json:"internal,omitempty"`
}

var moduleDescriptions = map[string]string{
	"apps":      "搜索并打开已安装的应用，支持拼音和首字母",
	"scripts":   "commands 目录里的脚本，任何语言都可以",
	"plugins":   "plugins 目录里的扩展",
	"system":    "锁屏、睡眠、关机、清空回收站、系统设置页",
	"self":      "打开设置、重新加载、退出等",
	"calc":      "四则运算、函数、进制和单位换算",
	"tools":     "Base64、URL、JSON、哈希、UUID、时间戳……",
	"snippets":  "常用文字模板，回车粘贴到当前窗口",
	"clipboard": "记录复制过的文字、图片和文件",
	"knowledge": "聚合搜索笔记、代码草稿、待办、文本片段与剪贴板（默认前缀 ? 或 ？）",
	"ports":     "查看本机监听端口与进程，一键结束或强杀（默认前缀 port / dk）",
	"files":     fileModuleDescription(),
	"paths":     "以 / 或 ~ 或盘符开头时逐级浏览文件夹",
	"shell":     "运行一行命令，输出显示在窗口里",
	"web":       "关键词搜索和网址别名，也是无结果时的兜底",
	"features":  "翻译、截图识别、摸鱼阅读和各种开发工具",
	"windows":   "在搜索里切换到已分离的独立窗口",
	"wintools":  "服务、环境变量、磁盘清理这些 Windows 自带的管理工具",
}

func fileModuleDescription() string {
	if runtime.GOOS == "windows" {
		return "用 Everything 搜索全盘文件；未安装时搜索指定目录"
	}
	return "用 Spotlight 搜索文件名"
}

// Modules 返回「搜索来源」页的模块：先是面向用户的来源，名字和顺序和道具库一样；
// 「Windows 工具」只在 Windows 上算；最后是内部来源（Internal）。
func (s *Settings) Modules() []ModuleInfo {
	var out []ModuleInfo
	for _, id := range moduleOrder {
		meta := moduleMeta[id]
		out = append(out, ModuleInfo{ID: id, Title: meta.title, Icon: meta.icon, Description: moduleDescriptions[id]})
	}
	for _, p := range s.a.engine.Providers() {
		info := p.Info()
		if _, user := moduleMeta[info.ID]; user {
			continue
		}
		if info.ID == "wintools" {
			if runtime.GOOS == "windows" {
				out = append(out, ModuleInfo{ID: info.ID, Title: info.Title, Icon: info.Icon, Description: moduleDescriptions[info.ID]})
			}
			continue
		}
		out = append(out, ModuleInfo{ID: info.ID, Title: info.Title, Icon: info.Icon, Description: moduleDescriptions[info.ID], Internal: true})
	}
	return out
}

// Commands 返回全部脚本命令。
func (s *Settings) Commands() []providers.CommandInfo {
	list := s.a.commands.Commands()
	for i := range list {
		list[i].Icon = s.a.engine.NormalizeIcon(list[i].Icon)
	}
	return list
}

// CreateCommand 从模板新建脚本并用编辑器打开。
func (s *Settings) CreateCommand(language, name string) (string, error) {
	path, err := s.a.commands.CreateCommand(language, name)
	if err != nil {
		return "", err
	}
	return path, s.a.host.EditFile(path)
}

// CommandTarget 是可绑定快捷键的命令。
type CommandTarget struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Icon     string `json:"icon,omitempty"`
	Source   string `json:"source"`
}

// SearchCommands 搜索可以绑定快捷键的命令。
func (s *Settings) SearchCommands(ctx context.Context, text string) ([]CommandTarget, error) {
	var last core.Batch
	err := s.a.engine.Query(ctx, core.QueryRequest{Text: text}, func(b core.Batch) error {
		last = b
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := []CommandTarget{}
	seen := map[string]bool{}
	for _, it := range last.Items {
		if it.Error || it.Ephem || seen[it.ID] || !hotkeyable(it.Source, it.ID) {
			continue
		}
		seen[it.ID] = true
		if id := hotkeyID(it.ID); id != it.ID { // 老板键只列一条
			if t, ok := s.a.describeTarget(id); ok && !seen[id] {
				seen[id] = true
				out = append(out, t)
			}
			continue
		}
		out = append(out, CommandTarget{ID: it.ID, Title: it.Title, Subtitle: it.Subtitle, Icon: it.Icon, Source: it.Source})
	}
	// 内置模块不是搜索结果，但道具库里能给它们绑快捷键（按下打开页面或带着前缀打开搜索框），这里也要能搜到。
	q := strings.ToLower(strings.TrimSpace(text))
	for _, id := range moduleOrder {
		if q == "" {
			break
		}
		t, ok := s.a.moduleTarget(id)
		prefixes := s.a.config.Get().Modules[id].Prefixes()
		_, hasPage := modulePages[id]
		if !ok || seen[t.ID] || (!hasPage && len(prefixes) == 0) { // 没有页面也没有前缀：按下快捷键没有东西可以打开
			continue
		}
		if strings.Contains(strings.ToLower(t.Title), q) || slices.ContainsFunc(prefixes, func(p string) bool { return strings.EqualFold(p, q) }) {
			seen[t.ID] = true
			out = append(out, t)
		}
	}
	for _, rt := range readerTargets(s.a) {
		if q == "" || seen[rt.ID] {
			continue
		}
		if strings.Contains(strings.ToLower(rt.Title), q) || strings.Contains(strings.ToLower(rt.Subtitle), q) || strings.Contains("moyu reader boss 摸鱼阅读老板键翻页", q) {
			seen[rt.ID] = true
			out = append(out, rt)
		}
	}
	return out, nil
}

// hotkeyable 报告一个搜索结果能不能绑直达快捷键。剪贴板记录、计算结果、窗口这些是临时的，不能绑。
func hotkeyable(source, id string) bool {
	switch source {
	case "apps", "features", "scripts", "plugins", "system", "self", "snippets":
		return true
	case "web":
		return strings.HasPrefix(id, "web:entry:") // 网页搜索的入口本身，不是带着某个搜索词的那一条
	}
	return false
}

// moduleTarget 是一个内置模块作为快捷键目标时的显示信息。模块没有对应的数据源，engine.Resolve 解析不了它。
func (a *App) moduleTarget(name string) (CommandTarget, bool) {
	meta, ok := moduleMeta[name]
	if !ok {
		return CommandTarget{}, false
	}
	return CommandTarget{ID: "module:" + name, Title: meta.title, Subtitle: "内置模块 · " + moduleDescriptions[name], Icon: a.engine.NormalizeIcon(meta.icon), Source: "module"}, true
}

// ResolveCommands 按 ID 查询命令的显示信息（设置页列出已绑定的快捷键、停用的项目用）。
func (s *Settings) ResolveCommands(ids []string) []CommandTarget {
	out := make([]CommandTarget, 0, len(ids))
	for _, id := range ids {
		if t, ok := s.a.describeTarget(id); ok {
			out = append(out, t)
		} else {
			out = append(out, CommandTarget{ID: id, Title: id, Subtitle: "已找不到这个命令"})
		}
	}
	return out
}

func readerTargets(a *App) []CommandTarget {
	icon := a.engine.NormalizeIcon("svg:book-open")
	return []CommandTarget{
		{ID: "reader-boss", Title: "摸鱼阅读：老板键", Subtitle: "一键藏起或叫回阅读窗口", Icon: icon, Source: "reader"},
		{ID: "reader-prev", Title: "摸鱼阅读：上一页", Subtitle: "不用切过去就能全局翻页", Icon: icon, Source: "reader"},
		{ID: "reader-next", Title: "摸鱼阅读：下一页", Subtitle: "不用切过去就能全局翻页", Icon: icon, Source: "reader"},
	}
}

// describeTarget 查一项给人看的名字、说明和图标：内置模块、摸鱼阅读热键、搜索里有的项，
// 还有整个停用了的扩展的工具（搜索里没有它们，但快捷键表、停用列表里还要显示名字）。
func (a *App) describeTarget(id string) (CommandTarget, bool) {
	if name, ok := strings.CutPrefix(id, "module:"); ok {
		return a.moduleTarget(name)
	}
	for _, rt := range readerTargets(a) {
		if rt.ID == id {
			return rt, true
		}
	}
	if it, ok := a.engine.Resolve(id); ok {
		return CommandTarget{ID: id, Title: it.Title, Subtitle: it.Subtitle, Icon: it.Icon, Source: it.Source}, true
	}
	if strings.HasPrefix(id, "plugins:") {
		for _, e := range a.plugins.ToolEntries() {
			if e.Item.ID == id {
				return CommandTarget{ID: id, Title: e.Item.Title, Subtitle: e.Item.Subtitle, Icon: a.engine.NormalizeIcon(e.Item.Icon), Source: "plugins"}, true
			}
		}
	}
	return CommandTarget{}, false
}

// HotkeyRow 是「设置 → 快捷键」总表里的一行。
type HotkeyRow struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Icon     string `json:"icon,omitempty"`
	Accel    string `json:"accel"`
	// Kind 说明这一行怎么改：item 是给某一项绑的（配置里的 hotkeys）；script 是脚本头部写的默认快捷键，
	// 在这里改会覆盖它、清掉就回到默认；reader 是摸鱼阅读的三个键；auto 是连点器和键盘宏，
	// 存在它们自己的数据里，只能去 Feature 那个功能页改。
	Kind    string          `json:"kind"`
	Default string          `json:"default,omitempty"` // 脚本头部写的快捷键
	Error   string          `json:"error,omitempty"`   // 注册失败的原因，或者和谁重复了
	Off     bool            `json:"off,omitempty"`     // 这一项停用了，快捷键暂时不生效
	Missing bool            `json:"missing,omitempty"` // 绑的东西已经不在了
	Tools   []CommandTarget `json:"tools,omitempty"`   // 绑在一个多工具扩展整体上：按下去什么也打不开，从这里选一个工具改绑过去
	Feature string          `json:"feature,omitempty"` // Kind 为 auto 时，在哪个功能页里改
	Old     string          `json:"old,omitempty"`     // 以前给老板键另外绑的那个，等用户选一个
}

// Hotkeys 列出全部全局快捷键（唤出快捷键除外，它在页面顶上单独一节）：
// 给各项绑的、脚本自带的、摸鱼阅读的、连点器和键盘宏的。
func (s *Settings) Hotkeys() []HotkeyRow {
	a := s.a
	cfg := a.config.Get()
	a.hotkeyMu.Lock()
	errs := maps.Clone(a.hotkeyErrors)
	a.hotkeyMu.Unlock()

	defaults := a.commands.Hotkeys()
	ids := map[string]bool{}
	for id := range defaults {
		ids[id] = true
	}
	for id := range cfg.Hotkeys {
		ids[id] = true
	}
	delete(ids, store.BossCommand) // 并到老板键那一行
	var items []HotkeyRow
	for id := range ids {
		row := HotkeyRow{ID: id, Kind: "item", Accel: defaults[id], Default: defaults[id], Error: errs[id], Off: a.itemOff(cfg, id)}
		if _, ok := defaults[id]; ok {
			row.Kind = "script"
		}
		if k, ok := cfg.Hotkeys[id]; ok {
			row.Accel = k
		}
		if t, ok := a.describeTarget(id); ok {
			row.Title, row.Subtitle, row.Icon = t.Title, t.Subtitle, t.Icon
		} else if plug, single, ok := a.plugins.OwnerOf(id); ok && !single && !strings.Contains(id, "/") {
			// 以前「网页插件」一节给整个扩展绑快捷键；多工具的扩展按下去不知道开哪个
			for _, e := range a.plugins.ToolEntries() {
				if e.Plugin != plug {
					continue
				}
				if row.Title == "" {
					row.Title, row.Icon = e.PluginTitle, a.engine.NormalizeIcon(e.Item.Icon)
				}
				row.Tools = append(row.Tools, CommandTarget{ID: e.Item.ID, Title: e.Item.Title, Icon: a.engine.NormalizeIcon(e.Item.Icon), Source: "plugins"})
			}
			row.Subtitle = "绑在整个扩展上，按下去打不开任何工具：选一个工具改绑过去"
		} else {
			row.Title, row.Subtitle, row.Missing = id, "已找不到这一项：它可能被删掉或卸载了", true
		}
		items = append(items, row)
	}
	slices.SortFunc(items, func(x, y HotkeyRow) int {
		if c := strings.Compare(hotkeyGroup(x.ID), hotkeyGroup(y.ID)); c != 0 {
			return c
		}
		return strings.Compare(x.Title, y.Title)
	})

	r := cfg.Reader
	readerVals := map[string]string{"reader-boss": r.BossKey, "reader-prev": r.PrevKey, "reader-next": r.NextKey}
	var reader []HotkeyRow
	for _, rt := range readerTargets(a) {
		accel := readerVals[rt.ID]
		if accel == "" {
			continue
		}
		row := HotkeyRow{
			ID: rt.ID, Title: rt.Title, Subtitle: rt.Subtitle, Icon: rt.Icon, Accel: accel,
			Kind: "reader", Error: errs[rt.ID], Off: a.itemOff(cfg, rt.ID),
		}
		if rt.ID == "reader-boss" {
			row.Old = cfg.Hotkeys[store.BossCommand]
		}
		reader = append(reader, row)
	}

	var auto []HotkeyRow
	for _, h := range a.auto.hotkeyList() {
		row := HotkeyRow{
			ID: h.id, Title: h.name, Accel: h.accel, Kind: "auto", Error: errs[h.id],
			Off: a.itemOff(cfg, h.id), Feature: "macro", Icon: a.engine.NormalizeIcon("svg:keyboard-macro"),
		}
		if h.id == "auto:clicker" {
			row.Feature, row.Icon, row.Subtitle = "clicker", a.engine.NormalizeIcon("svg:mouse-click"), "开始或停止连点"
		} else {
			row.Subtitle = "运行或停止这个宏"
		}
		auto = append(auto, row)
	}
	if a.features.Def("pin") != nil && cfg.Pin.Hotkey != "" {
		auto = append(auto, HotkeyRow{
			ID: pinHotkeyID, Title: "窗口置顶", Subtitle: "置顶或取消置顶前台窗口", Accel: cfg.Pin.Hotkey, Kind: "auto",
			Feature: "pin", Icon: a.engine.NormalizeIcon("svg:pin"), Error: errs[pinHotkeyID], Off: a.itemOff(cfg, pinHotkeyID),
		})
	}
	return slices.Concat(items, reader, auto)
}

// hotkeyGroup 决定快捷键表里的先后：功能、模块、扩展、脚本、其余。
func hotkeyGroup(id string) string {
	for i, p := range []string{"features:", "module:", "plugins:", "scripts:"} {
		if strings.HasPrefix(id, p) {
			return string(rune('a' + i))
		}
	}
	return "z"
}

// SetHotkey 改一个快捷键：唤出快捷键（main）、窗口内分离键（window:detach）、给某一项绑的直达快捷键，
// 或者摸鱼阅读的三个键。accel 为空表示去掉（脚本自带的快捷键回到默认）。
// 全局快捷键如果已经给了别的项就不保存，返回和谁重复了；保存了但注册失败时返回失败原因。
func (s *Settings) SetHotkey(id, accel string) (string, error) {
	a := s.a
	id = hotkeyID(id)
	if id != "window:detach" {
		if other := a.hotkeyTaken(a.config.Get(), id, accel); other != "" {
			return "和「" + a.hotkeyOwnerName(other) + "」用了同一个快捷键", nil
		}
	}
	err := a.config.Update(func(c *store.Config) {
		switch id {
		case "main":
			if accel != "" {
				c.Hotkey = accel
			}
		case "window:detach":
			if accel != "" {
				c.Keys.Detach = accel
			}
		case "reader-boss":
			c.Reader.BossKey = accel
			if accel != "" {
				c.DropOldBossKey() // 选定了一个，以前另外绑的就不留了
			}
		case "reader-prev":
			c.Reader.PrevKey = accel
		case "reader-next":
			c.Reader.NextKey = accel
		default:
			if accel == "" {
				delete(c.Hotkeys, id)
			} else {
				c.Hotkeys[id] = accel
			}
		}
	})
	if err != nil {
		return "", err
	}
	a.configApplied()
	if id == "window:detach" {
		return "", nil
	}
	a.hotkeyMu.Lock()
	defer a.hotkeyMu.Unlock()
	return a.hotkeyErrors[id], nil
}

// SetHotkeyOptions 单独更新某项直达快捷键的「独立窗口打开」与「带入内容」选项，避免全量保存冲掉刚改的热键。
func (s *Settings) SetHotkeyOptions(id string, detach bool, inputMode string) error {
	err := s.a.config.Update(func(c *store.Config) {
		if detach {
			c.DetachOnHotkey[id] = true
		} else {
			delete(c.DetachOnHotkey, id)
		}
		mode := normalizeHotkeyInputMode(inputMode)
		if mode == "selection" {
			delete(c.HotkeyInput, id)
		} else {
			c.HotkeyInput[id] = mode
		}
	})
	if err != nil {
		return err
	}
	s.a.configApplied()
	return nil
}

// MoveHotkey 把一个快捷键连同“独立窗口”“带入”的选择改绑到另一项上
// （绑在整个多工具扩展上的快捷键，改绑到其中一个工具）。
func (s *Settings) MoveHotkey(from, to string) error {
	if from == to || to == "" {
		return nil
	}
	err := s.a.config.Update(func(c *store.Config) {
		k, ok := c.Hotkeys[from]
		if !ok {
			return
		}
		delete(c.Hotkeys, from)
		c.Hotkeys[to] = k
		if c.DetachOnHotkey[from] {
			delete(c.DetachOnHotkey, from)
			c.DetachOnHotkey[to] = true
		}
		if m, ok := c.HotkeyInput[from]; ok {
			delete(c.HotkeyInput, from)
			c.HotkeyInput[to] = m
		}
	})
	if err != nil {
		return err
	}
	s.a.configApplied()
	return nil
}

// Snippets 返回全部文本片段。
func (s *Settings) Snippets() []providers.Snippet { return s.a.snippets.List() }

// SaveSnippet 新建或更新文本片段。
func (s *Settings) SaveSnippet(oldName, name, body string) error {
	return s.a.snippets.Save(oldName, name, body)
}

// DeleteSnippet 删除文本片段。
func (s *Settings) DeleteSnippet(name string) error { return s.a.snippets.Delete(name) }

// OpenFolder 打开用户目录下的某个位置。
func (s *Settings) OpenFolder(which string) error {
	p := s.a.paths
	target := map[string]string{
		"home": p.Home, "commands": p.Commands, "plugins": p.Plugins, "snippets": p.Snippets,
		"ui": p.UI, "logs": p.Logs,
	}[which]
	if target == "" {
		return fmt.Errorf("未知的目录：%s", which)
	}
	return openPath(target)
}

// EditFile 用编辑器打开文件。只能打开用户目录里的文件。
func (s *Settings) EditFile(path string) error {
	rel, err := filepath.Rel(s.a.paths.Home, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return errors.New("只能打开配置目录里的文件")
	}
	return s.a.host.EditFile(path)
}

// EditUserFile 打开 ui 目录下的 theme.css / user.css / user.js，不存在时先创建。
func (s *Settings) EditUserFile(name string) error {
	if !slices.Contains([]string{"theme.css", "user.css", "user.js"}, name) {
		return fmt.Errorf("未知的文件：%s", name)
	}
	p := filepath.Join(s.a.paths.UI, name)
	if _, err := os.Stat(p); os.IsNotExist(err) {
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			return err
		}
	}
	return s.a.host.EditFile(p)
}

// Reveal 在文件管理器中显示。
func (s *Settings) Reveal(path string) { s.a.host.Reveal(path) }

// ClearUsage 清空使用记录。
func (s *Settings) ClearUsage() { s.a.usage.Clear() }

// ClearClipboard 清空剪贴板历史。
func (s *Settings) ClearClipboard() { s.a.clipboard.Clear() }

// DoctorItem 是一项环境检查结果。
type DoctorItem struct {
	Title  string `json:"title"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Action string `json:"action,omitempty"` // 可执行的修复动作
}

// Doctor 检查运行环境：解释器、辅助功能权限、文件搜索、热键。
func (s *Settings) Doctor() []DoctorItem {
	var out []DoctorItem
	check := func(title string, names ...string) {
		for _, n := range names {
			if p, err := exec.LookPath(n); err == nil {
				out = append(out, DoctorItem{Title: title, OK: true, Detail: p})
				return
			}
		}
		out = append(out, DoctorItem{Title: title, Detail: "未找到，对应语言的脚本无法运行"})
	}
	if runtime.GOOS == "darwin" {
		trusted := platform.AccessibilityTrusted()
		item := DoctorItem{Title: "辅助功能权限", OK: trusted, Detail: "已授权，可以自动粘贴、模拟按键"}
		if !trusted {
			item.Detail = "未授权：回车只会复制，不会自动粘贴；连点器和键盘宏用不了。" + staleGrantHint
			item.Action = "accessibility"
		}
		out = append(out, item)
	}
	if runtime.GOOS == "darwin" {
		ok := platform.ScreenCaptureAllowed()
		item := DoctorItem{Title: "屏幕录制权限", OK: ok, Detail: "已授权，可以截图识别文字"}
		if !ok {
			item.Detail = "未授权：截图识别只能截到桌面背景。授权后要重启本应用才生效。" + staleGrantHint
			item.Action = "screen"
		}
		out = append(out, item)
		disk := platform.FullDiskAccess()
		item = DoctorItem{Title: "完全磁盘访问权限（可选）", OK: disk, Detail: "已授权，文件搜索能搜到其他应用数据目录里的文件"}
		if !disk {
			item.Detail = "未授权：其他应用数据目录里的文件（比如微信收到的文件）搜不到，系统会把这部分结果去掉。不需要的话可以不管。授权后要重启本应用"
			item.Action = "disk"
		}
		out = append(out, item)
		out = append(out, automationItem())
		if platform.AdHocSigned() {
			out = append(out, DoctorItem{Title: "应用签名", OK: true, Detail: "这个版本没有固定的开发者签名。每次更新后，系统会把它当成一个新应用：上面的权限要点“重置”后重新授权"})
		}
	}
	if runtime.GOOS == "windows" {
		if p, ok := providers.EverythingStatus(s.a.config.Get()); ok {
			out = append(out, DoctorItem{Title: "Everything", OK: true, Detail: p})
		} else {
			out = append(out, DoctorItem{Title: "Everything", Detail: "未找到 es.exe，文件搜索只查指定目录。安装 Everything 和 ES 命令行工具后可搜全盘"})
		}
		admin := DoctorItem{Title: "管理员身份", OK: true, Detail: "以普通身份运行（推荐）。改 hosts、系统环境变量这些要管理员权限的事，用到时会单独弹出用户账户控制的确认框。以管理员身份运行的窗口里不能自动粘贴，回车只会复制"}
		if platform.IsAdmin() {
			admin.Detail = "本应用正以管理员身份运行。平时不需要这样：要管理员权限的事，用到时会单独弹出确认框"
		}
		out = append(out, admin)
		check("PowerShell", "pwsh.exe", "powershell.exe")
		check("Python", "python.exe", "python3.exe", "py.exe")
		check("Git Bash", "bash.exe")
	} else {
		check("Bash", "bash")
		check("Python", "python3")
	}
	check("Node.js", "node")
	s.a.hotkeyMu.Lock()
	errs := s.a.hotkeyErrors
	s.a.hotkeyMu.Unlock()
	if msg := errs["main"]; msg != "" {
		out = append(out, DoctorItem{Title: "主热键", Detail: msg})
	} else {
		out = append(out, DoctorItem{Title: "主热键", OK: true, Detail: s.a.config.Get().Hotkey})
	}
	out = append(out, DoctorItem{Title: "应用列表", OK: s.a.apps.Count() > 0, Detail: fmt.Sprintf("找到 %d 个应用", s.a.apps.Count())})
	return out
}

// ResetPanelPosition 让主窗口回到屏幕中间，忘掉拖动过的位置。
func (s *Settings) ResetPanelPosition() { s.a.resetPanelPosition() }

// automationItem 是「自动化」这项权限：重启、关机、清空废纸篓这些系统命令要控制 System Events 和访达。
// 只是查，不会弹框；System Events 没在运行时查不到它，就看访达的。
func automationItem() DoctorItem {
	finder, events := platform.Automation("com.apple.finder"), platform.Automation("com.apple.systemevents")
	item := DoctorItem{Title: "自动化权限", OK: true}
	switch {
	case finder == platform.AutomationDenied || events == platform.AutomationDenied:
		item.OK, item.Action = false, "automation"
		item.Detail = "被拒绝了：重启、关机、退出登录、清空废纸篓、切换深色模式这些系统命令用不了。点「去授权」，在 Yojigen Pocket 下面打开「System Events」和「访达」。" + staleGrantHint
	case finder == platform.AutomationAllowed && events != platform.AutomationNotAsked:
		item.Detail = "已授权，重启、关机、清空废纸篓这些系统命令可以用"
	default:
		item.Detail = "还没问过：第一次用重启、关机、清空废纸篓这些系统命令时，系统会问一次，点「好」就行。锁屏不需要这项权限"
	}
	return item
}

// staleGrantHint 解释 macOS 上最让人困惑的一种情况：系统设置里的开关开着，应用却没有权限。
const staleGrantHint = "系统设置里已经打开了还是这样？更新或重装之后，系统认的是旧版本的授权：点“重置”清掉旧记录，再重新打开开关"

// Permissions 报告系统权限的状态。disk 是“完全磁盘访问”，adhoc 表示应用没有固定的签名（更新后要重新授权）。
func (s *Settings) Permissions() map[string]bool {
	return map[string]bool{
		"accessibility": platform.AccessibilityTrusted(),
		"screen":        platform.ScreenCaptureAllowed(),
		"disk":          platform.FullDiskAccess(),
		"adhoc":         platform.AdHocSigned(),
	}
}

// ResetPermission 清掉系统里旧的授权记录，再把授权流程重新走一遍（kind：accessibility | screen | automation）。
// 自动化清掉之后不用做别的：下次用系统命令时，系统会重新问。
// 用来处理“系统设置里明明开着、应用却说没有权限”：更新或重装之后系统认的是旧版本。
func (s *Settings) ResetPermission(kind string) error {
	if err := platform.ResetPermission(kind); err != nil {
		return err
	}
	switch kind {
	case "accessibility":
		platform.PromptAccessibility() // 把应用重新加进列表，用户只需要打开开关
		platform.OpenAccessibilitySettings()
	case "screen":
		platform.RequestScreenCapture()
	}
	return nil
}

// OpenAutomation 打开系统设置里的「自动化」。
func (s *Settings) OpenAutomation() { platform.OpenAutomationSettings() }

// OpenFullDisk 打开系统设置里的“完全磁盘访问权限”。
func (s *Settings) OpenFullDisk() { platform.OpenFullDiskAccessSettings() }

// Relaunch 重启应用（授予系统权限后需要重启才生效）。
func (s *Settings) Relaunch() { mygo.App.Relaunch() }

// OpenScreenCapture 请求屏幕录制权限并打开设置页。
func (s *Settings) OpenScreenCapture() { platform.RequestScreenCapture() }

// OpenAccessibility 打开系统的辅助功能设置页。
func (s *Settings) OpenAccessibility() { platform.OpenAccessibilitySettings() }

// OpenCatalog 打开设置窗口的道具库分区。
func (s *Settings) OpenCatalog() { s.a.openCatalog() }

// PreviewPanel 显示或收起主窗口，方便在调整外观时看效果。预览期间点回设置窗口不会把它隐藏。
func (s *Settings) PreviewPanel(show bool) {
	if !show {
		s.a.hidePanel()
		return
	}
	s.a.blurPaused.Store(true)
	s.a.showPanel("")
}

// SuspendHotkeys 在设置里录快捷键时暂停全部全局热键：否则按下已经在用的组合（比如 Alt+Space）会直接触发它，录不进去。
func (s *Settings) SuspendHotkeys(suspend bool) { s.a.suspendHotkeys(suspend) }

// SetHotkeyRecording 通知后端当前是否正在录制快捷键（开启低级键盘钩子时可录制 Win 组合键和 PrtSc）。
func (s *Settings) SetHotkeyRecording(active bool) { s.a.setHotkeyRecording(active) }

// SetKeyTestHook 通知后端当前是否正在运行按键测试（开启低级键盘钩子时可回显 Win 键和 PrtSc）。
func (s *Settings) SetKeyTestHook(active bool) { s.a.setKeyTestHook(active) }
