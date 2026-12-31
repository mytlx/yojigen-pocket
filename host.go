package main

import (
	"bytes"
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/protocol"
	"github.com/egoist/mygo/transfer"

	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/providers"
	"yojigen-pocket/internal/store"
)

func launchApp(path string) error {
	if path == "" {
		return errors.New("应用路径为空")
	}
	if runtime.GOOS == "windows" {
		return platform.ShellOpen("", path)
	}
	return mygo.Shell.LaunchApp(mygo.InstalledApp{Path: path})
}

func openPath(p string) error {
	if runtime.GOOS == "windows" {
		// 用默认动作，和双击一样：文件夹的默认动作可能已经被 Directory Opus 这类软件换成了它自己。
		return platform.ShellOpen("", p)
	}
	return mygo.Shell.OpenPath(p)
}

func openExternal(rawURL string) error {
	if runtime.GOOS == "windows" {
		return platform.ShellOpen("open", rawURL)
	}
	return mygo.Shell.OpenExternal(rawURL)
}

// revealPath 打开文件所在的文件夹并选中它。Windows 上走系统外壳的接口，
// 装了 Directory Opus 这类接管资源管理器的软件时由它打开；失败了再直接用资源管理器。
func revealPath(p string) {
	if runtime.GOOS == "windows" && platform.RevealInFolder(p) == nil {
		return
	}
	mygo.Shell.ShowItemInFolder(p)
}

func platformPaste() error { return platform.SendPaste() }

// openWith 让用户选一个应用来打开文件。
func openWith(p string) error {
	switch runtime.GOOS {
	case "windows":
		return platform.DetachedCommand("rundll32.exe", "shell32.dll,OpenAs_RunDLL", p).Start()
	case "darwin":
		apps, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "选择用来打开的应用", DefaultPath: "/Applications", Filters: []mygo.FileFilter{{Name: "应用", Extensions: []string{"app"}}}})
		if err != nil || len(apps) == 0 {
			return err
		}
		return platform.DetachedCommand("open", "-a", apps[0], p).Start()
	}
	return openPath(p)
}

// host 实现 core.Host：引擎需要的系统能力。
type host struct{ a *App }

func (h *host) OpenTarget(t string) error {
	if strings.Contains(t, "://") || strings.HasPrefix(t, "mailto:") {
		return openExternal(t)
	}
	return openPath(platform.ExpandHome(t))
}
func (h *host) Reveal(p string)   { revealPath(platform.ExpandHome(p)) }
func (h *host) CopyText(t string) { mygo.Clipboard.WriteText(t) }
func (h *host) CopyImageFile(p string) error {
	data, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return mygo.Clipboard.WriteImage(data)
}
func (h *host) CopyFiles(paths []string) error { return mygo.Clipboard.WriteFiles(paths...) }
func (h *host) ReadClipboardText() string      { return mygo.Clipboard.ReadText() }
func (h *host) PasteToFront() error            { return sendPaste() }
func (h *host) TypeToFront(t string) error     { return platform.SendText(t) }
func (h *host) HidePanel()                     { h.a.hidePanel() }
func (h *host) OpenSettings(section, arg string) {
	h.a.openSettings(section, arg)
}

func (h *host) SetItemEnabled(id string, enabled bool) error {
	return (&Catalog{a: h.a}).SetEnabled(id, enabled)
}

func (h *host) Notify(title, body string) {
	go func() {
		n := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body})
		if err := n.Show(); err != nil {
			logError("notify", "通知失败（%s：%s）：%v", title, body, err)
		}
	}()
}

func (h *host) EditFile(p string) error {
	if name, args := editorCommand(h.a.config.Get().Editor, p); name != "" {
		cmd := platform.DetachedCommand(name, args...)
		cmd.Dir = platform.WorkDir(p)
		return cmd.Start()
	}
	return platform.OpenInEditor(p)
}

// editorCommand 把设置里的编辑器变成要执行的命令。可以是：
//   - 程序的完整位置，带空格也行（下拉框里选的、浏览选的就是这样）；macOS 上的 .app 用 open -a 打开；
//   - 命令加参数，比如 code -n、subl -w；程序位置带空格又要加参数时，用双引号把位置括起来。
//
// 留空返回空，用系统默认的编辑器。
func editorCommand(editor, file string) (string, []string) {
	editor = strings.TrimSpace(editor)
	if editor == "" {
		return "", nil
	}
	if st, err := os.Stat(editor); err == nil {
		if runtime.GOOS == "darwin" && st.IsDir() && strings.HasSuffix(editor, ".app") {
			return "open", []string{"-a", editor, file}
		}
		return editor, []string{file}
	}
	parts := splitCommandLine(editor)
	if len(parts) == 0 {
		return "", nil
	}
	if runtime.GOOS == "darwin" && strings.HasSuffix(parts[0], ".app") {
		return "open", append([]string{"-a", parts[0], file}, prependArgs(parts[1:])...)
	}
	return parts[0], append(parts[1:], file)
}

// prependArgs 是 open -a 后面要传给程序本身的参数：open 要求写在 --args 后面。
func prependArgs(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	return append([]string{"--args"}, args...)
}

// splitCommandLine 按空白拆开命令行，双引号括起来的算一段（引号本身去掉）。
func splitCommandLine(s string) []string {
	var out []string
	var cur strings.Builder
	quoted, has := false, false
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
			has = true
		case (r == ' ' || r == '\t') && !quoted:
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if has {
		out = append(out, cur.String())
	}
	return out
}

// clipSource 从系统剪贴板读取内容。
type clipSource struct{}

func (clipSource) ReadText() string             { return mygo.Clipboard.ReadText() }
func (clipSource) ReadImage() []byte            { return mygo.Clipboard.ReadImage() }
func (clipSource) ReadFiles() ([]string, error) { return mygo.Clipboard.ReadFiles() }
func (clipSource) HasImage() bool {
	return slices.Contains(mygo.Clipboard.Formats(), transfer.PNG)
}

// --- 自定义协议 ---

// schemeURL 生成自定义协议的地址。WebView2 把自定义协议放在 http://<scheme>.localhost 下，
// 带子域名时是 http://<host>.<scheme>.localhost。
func schemeURL(scheme, host, pathAndQuery string) string {
	if runtime.GOOS == "windows" {
		if host == "" || host == "localhost" {
			return "http://" + scheme + ".localhost" + pathAndQuery
		}
		return "http://" + host + "." + scheme + ".localhost" + pathAndQuery
	}
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host + pathAndQuery
}

func iconURL(kind, p string) string {
	return schemeURL("pocketicon", "", "/"+kind+"?path="+url.QueryEscape(p))
}

// pluginURL 生成扩展页面的地址。
func (a *App) pluginURL(id, main string) string {
	p := "/" + strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(main)), "/")
	return schemeURL("pocketplugin", id, p)
}

var imageExts = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".svg", ".ico", ".bmp", ".heic", ".tiff", ".icns"}

func (a *App) registerProtocols() {
	if err := protocol.HandleFunc("pocketicon", a.serveIcon); err != nil {
		logError("app", "注册协议失败：%v", err)
	}
	if err := protocol.HandleFunc("pocketplugin", a.servePlugin); err != nil {
		logError("app", "注册协议失败：%v", err)
	}
	if err := protocol.HandleFunc("pocketshot", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/pin/") && a.pinShots != nil {
			a.pinShots.serve(w, r)
			return
		}
		a.shooter.serve(w, r)
	}); err != nil {
		logError("app", "注册协议失败：%v", err)
	}
}

// iconLocks 用固定分片锁避免按路径无限增长导致内存泄漏。
var iconLocks [64]sync.Mutex

// serveIcon 提供系统图标（/file）和图片文件（/image）。
func (a *App) serveIcon(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		http.NotFound(w, r)
		return
	}
	switch r.URL.Path {
	case "/image":
		// 只提供绝对路径下的图片：这个协议不是通用的文件读取接口，且对 SVG 等加 sandbox 防止脚本执行。
		if !filepath.IsAbs(p) || !slices.Contains(imageExts, strings.ToLower(filepath.Ext(p))) {
			http.Error(w, "not an image", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, filepath.Clean(p))
	case "/thumb":
		// 剪贴板里图片的缩略图：只认剪贴板目录里的图片。
		if a.clipboard == nil || filepath.Dir(filepath.Clean(p)) != filepath.Join(a.clipboard.Dir, "clipboard") || !slices.Contains(imageExts, strings.ToLower(filepath.Ext(p))) {
			http.Error(w, "not a clipboard image", http.StatusForbidden)
			return
		}
		thumb, err := providers.ClipThumb(p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=86400")
		http.ServeFile(w, r, thumb)
	case "/file":
		data, err := a.fileIcon(p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=3600")
		_, _ = w.Write(data)
	default:
		http.NotFound(w, r)
	}
}

const iconPixels = 96

func (a *App) fileIcon(p string) ([]byte, error) {
	key := p
	if info, err := os.Stat(p); err == nil {
		key += "|" + info.ModTime().String()
	}
	sum := sha1.Sum([]byte(key))
	name := hex.EncodeToString(sum[:])
	dir := filepath.Join(a.paths.Cache, "icons")
	cached := filepath.Join(dir, name+".png")
	if data, err := os.ReadFile(cached); err == nil {
		store.TouchCache(cached) // 记下最近用过，清理缓存时留着它
		return data, nil
	}
	mu := &iconLocks[sum[0]%uint8(len(iconLocks))]
	mu.Lock()
	defer mu.Unlock()
	if data, err := os.ReadFile(cached); err == nil {
		return data, nil
	}
	data, err := mygo.Shell.FileIcon(p, iconPixels)
	if err != nil {
		return nil, err
	}
	_ = os.MkdirAll(dir, 0o755)
	_ = store.WriteFileAtomic(cached, data)
	return data, nil
}

// sendPaste 往前台窗口发一次粘贴；端到端测试换成只记一笔。
var sendPaste = platform.SendPaste

// contextMenuJS 换掉浏览器自带的右键菜单，和应用自己的页面用同一份（见文件开头的说明）。
//
//go:embed src/shared/contextmenu.js
var contextMenuJS string

// pluginRuntime 是扩展页面里的 window.pocket。扩展跑在 iframe 里，只能用这里列出的能力：
// 请求经由宿主页面转发给后端，后端按清单里声明的权限放行。
const pluginRuntime = `(() => {
  let seq = 0;
  let context = null;
  let resolveReady;
  const pending = new Map();
  const listeners = {};
  const ready = new Promise((r) => (resolveReady = r));
  let parentOrigin = "*";
  try {
    if (document.referrer) {
      const refOrigin = new URL(document.referrer).origin;
      if (refOrigin && refOrigin !== "null") parentOrigin = refOrigin;
    }
  } catch {}
  const post = (msg) => window.parent.postMessage(msg, parentOrigin);
  const emit = (name, data) => (listeners[name] || []).slice().forEach((fn) => { try { fn(data); } catch (e) { console.error(e); } });
  const on = (name, fn) => {
    (listeners[name] = listeners[name] || []).push(fn);
    return () => { listeners[name] = (listeners[name] || []).filter((f) => f !== fn); };
  };
  // 外观跟着宿主走：把宿主页面上的主题属性、CSS 变量及计算后的公共色彩 token 一并同步过来。
  const applyTheme = (t) => {
    if (!t) return;
    const el = document.documentElement;
    for (const [k, v] of Object.entries(t.attrs || {})) el.setAttribute(k, v);
    if (typeof t.style === "string") el.style.cssText = t.style;
    if (t.vars && typeof t.vars === "object") {
      for (const [k, v] of Object.entries(t.vars)) {
        if (v) el.style.setProperty(k, v);
      }
    }
  };
  window.addEventListener("message", (e) => {
    if (e.source !== window.parent || !e.data) return;
    if (e.origin && e.origin !== "null") parentOrigin = e.origin;
    const d = e.data;
    if (d.__pocketReply === true) {
      const p = pending.get(d.id);
      if (!p) return;
      pending.delete(d.id);
      d.error ? p.reject(new Error(d.error)) : p.resolve(d.result);
    } else if (d.__pocketEvent) {
      if (d.__pocketEvent === "theme") applyTheme(d.data);
      if (d.__pocketEvent === "enter") { context = Object.assign({}, context, d.data); pocket.context = context; }
      emit(d.__pocketEvent, d.data);
    } else if (d.__pocketEval && context && context.e2e) {
      // 只在测试构建里：让端到端测试能看到页面里面。
      Promise.resolve().then(() => (0, eval)(d.code)).then(
        (result) => post({ __pocketEvalReply: true, id: d.id, result }),
        (err) => post({ __pocketEvalReply: true, id: d.id, error: String(err) }),
      );
    }
  });
  const call = (method, ...args) => new Promise((resolve, reject) => {
    const id = ++seq;
    pending.set(id, { resolve, reject });
    post({ __pocket: true, id, method, args });
  });
  // 串行发送 setStorage：后端每次 IPC 调用在独立 goroutine 里执行，排队发送保证同一页面连续写入时顺序不乱。
  let storageQueue = Promise.resolve();
  const setStorageQueued = (key, value) => {
    const next = storageQueue.then(() => call("setStorage", String(key), value));
    storageQueue = next.catch(() => {});
    return next;
  };
  // 分离窗口快捷键（⌘D / Ctrl+D）：在捕获阶段最先拦下，交给宿主。
  // 页面里的编辑器也占着这个键（CodeMirror 的“选中下一个相同的词”），等它处理完就收不到了。
  // 认物理键位（e.code）：输入法开着时 e.key 是 "Process"，换了键盘布局也不是 "d"。
  window.addEventListener("keydown", (e) => {
    const k = context && context.detachKey;
    if (!k) return;
    const mac = context.platform === "darwin";
    const mod = mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
    const key = /^Key[A-Z]$/.test(e.code) ? e.code.slice(3).toLowerCase() : /^Digit\d$/.test(e.code) ? e.code.slice(5) : (e.key || "").toLowerCase();
    if (key !== k.key || !!k.mod !== mod || !!k.shift !== e.shiftKey || !!k.alt !== e.altKey) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    if (!e.repeat) post({ __pocket: true, method: "ui.detach" });
  }, true);
  // Esc 返回（仅主窗口面板有效，独立窗口按 Esc 不关闭）：页面自己没处理时才交给宿主。
  window.addEventListener("keydown", (e) => {
    if (e.defaultPrevented || e.isComposing) return;
    if (e.key === "Escape") {
      if (context && (context.detached || context.float)) return;
      e.preventDefault();
      post({ __pocket: true, method: "back" });
    }
  });
  // Ctrl + 滚轮：WebView 默认会缩放整个页面，拦掉。扩展想用它调字号可以自己处理这个事件。
  window.addEventListener("wheel", (e) => { if (e.ctrlKey) e.preventDefault(); }, { passive: false, capture: true });
  const pocket = (window.pocket = {
    api: 4,
    context: null,
    ready,
    call,
    on,
    onEnter(fn) { const off = on("enter", fn); if (context) fn(context); return off; },
    // 老接口，保留。
    copyText: (text) => call("copyText", String(text)),
    readClipboard: () => call("readClipboard"),
    readClipboardImage: () => call("readClipboardImage"),
    pasteText: (text) => call("pasteText", String(text)),
    openExternal: (url) => call("openExternal", String(url)),
    notify: (title, body) => call("notify", String(title), String(body ?? "")),
    hide: () => call("hide"),
    getStorage: (key) => call("getStorage", String(key)),
    setStorage: setStorageQueued,
    ui: {
      toast: (text, error) => call("ui.toast", String(text), !!error),
      copy: (text, label) => call("ui.copy", String(text), label),
      close: () => call("ui.close"),
      detach: () => call("ui.detach"),
      remember: (value) => call("ui.remember", String(value ?? "")),
    },
    storage: { get: (key) => call("getStorage", String(key)), set: setStorageQueued },
    fs: {
      tree: (root = "") => call("fs.tree", root),
      read: (root, path) => call("fs.read", root, path),
      write: (root, path, content) => call("fs.write", root, path, content),
      createFile: (root, dir, name, content = "") => call("fs.createFile", root, dir, name, content),
      writeBinary: (root, dir, name, base64) => call("fs.writeBinary", root, dir, name, base64),
      assetUrl: (root, path) => call("fs.assetUrl", root, path),
      createFolder: (root, dir, name) => call("fs.createFolder", root, dir, name),
      rename: (root, path, name) => call("fs.rename", root, path, name),
      move: (root, path, dir) => call("fs.move", root, path, dir),
      delete: (root, path) => call("fs.delete", root, path),
      reveal: (root, path = "") => call("fs.reveal", root, path),
      abs: (root, path = "") => call("fs.abs", root, path),
      open: (root, path) => call("fs.open", root, path),
      openWith: (root, path) => call("fs.openWith", root, path),
      pick: (exts = []) => call("fs.pick", exts),
      saveAs: (name, content) => call("fs.saveAs", name, content),
    },
    fetch: (url, options = {}) => call("fetch", String(url), options),
    runner: {
      languages: () => call("runner.languages"),
      format: (lang, code) => call("runner.format", lang, code),
      stop: () => call("runner.stop"),
      run(request, onEvent) {
        const id = Date.now() + "-" + ++seq;
        const off = on("run", (d) => { if (d && d.id === id && onEvent) onEvent(d.event); });
        return call("runner.run", request, id).finally(off);
      },
    },
    window: {
      info: () => call("window.info"),
      move: (dx, dy) => call("window.move", dx, dy),
      ground: () => call("window.ground"),
      resize: (width, height) => call("window.resize", width, height),
      dragStart: () => call("window.dragStart"),
      dragMove: (dx, dy) => call("window.dragMove", dx, dy),
      setAlwaysOnTop: (on) => call("window.setAlwaysOnTop", !!on),
      close: () => call("window.close"),
    },
    reminders: {
      set: (list) => call("reminders.set", list),
      list: () => call("reminders.list"),
    },
    search: {
      replace: (scope, docs) => call("search.replace", scope, docs),
      upsert: (scope, docs) => call("search.upsert", scope, docs),
      remove: (scope, ids) => call("search.remove", scope, ids),
      clear: (scope) => call("search.clear", scope),
    },
    backend: {
      call: (method, ...params) => call("backend.call", method, ...params),
      on: (fn) => on("backend", fn),
    },
  });
  call("init").then((c) => {
    context = c;
    pocket.context = c;
    applyTheme(c.theme);
    resolveReady(c);
    emit("enter", c);
  });
})();`

// setPluginCORS 只对当前被请求扩展自身的源（pocketplugin://<id> 或 http://<id>.pocketplugin.localhost[:port]）开放跨域读取，
// 供构建工具生成的 <script type="module" crossorigin> 和 <link rel="stylesheet" crossorigin> 使用，拒绝其他扩展或外部站点。
func setPluginCORS(w http.ResponseWriter, r *http.Request, id string) {
	origin := r.Header.Get("Origin")
	if origin == "" || id == "" {
		return
	}
	u, err := url.Parse(origin)
	if err != nil {
		return
	}
	host := strings.ToLower(u.Hostname())
	if (u.Scheme == "pocketplugin" && host == id) || (u.Scheme == "http" && host == id+".pocketplugin.localhost") {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
	}
}

// servePlugin 提供插件的文件。地址的 host 部分是插件 ID。
func (a *App) servePlugin(w http.ResponseWriter, r *http.Request) {
	id := strings.ToLower(r.URL.Hostname())
	if id == "" {
		id = strings.ToLower(r.Host)
	}
	if h, _, err := net.SplitHostPort(id); err == nil {
		id = h
	}
	id = strings.TrimSuffix(id, ".pocketplugin.localhost")
	setPluginCORS(w, r, id)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dir, ok := a.plugins.DirOf(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/__pocket.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(pluginRuntime + "\n" + contextMenuJS))
		return
	}
	root, err := os.OpenRoot(dir) // os.Root 保证路径逃不出插件目录，符号链接也不行
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	f, err := root.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	// 不用 mygo.FileServer：它和 http.FileServer 一样会把 /index.html 重定向到 /，
	// 而自定义协议的 iframe 不跟随重定向，页面会是空白。
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// --- 插件存储 ---

func (a *App) pluginStoragePath(id string) string {
	return filepath.Join(a.paths.Data, "plugins", id+".json")
}

var pluginStorageMu sync.Mutex

func (a *App) pluginStorageGet(id, key string) (any, error) {
	pluginStorageMu.Lock()
	defer pluginStorageMu.Unlock()
	values := map[string]any{}
	raw, err := os.ReadFile(a.pluginStoragePath(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("插件数据已损坏：%w", err)
	}
	return values[key], nil
}

func (a *App) pluginStorageSet(id, key string, value any) error {
	pluginStorageMu.Lock()
	defer pluginStorageMu.Unlock()
	values := map[string]any{}
	path := a.pluginStoragePath(id)
	rawOld, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else if len(bytes.TrimSpace(rawOld)) > 0 {
		if err := json.Unmarshal(rawOld, &values); err != nil {
			return fmt.Errorf("插件数据已损坏，已拒绝覆盖：%w", err)
		}
	}
	values[key] = value
	raw, err := json.Marshal(values)
	if err != nil {
		return err
	}
	if len(raw) > 4<<20 {
		return errors.New("插件数据超过 4 MB 上限")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return store.WriteFileAtomic(path, raw)
}
