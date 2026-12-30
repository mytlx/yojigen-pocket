import { render } from "preact";
import { useCallback, useEffect, useRef, useState } from "preact/hooks";
import { ChevronDown, Pin, X } from "lucide-preact";
import { Clips, Launcher, Windows, events, type WindowInfo } from "../mygo";
import "../shared/tokens.css";
import "../shared/motion.css";
import "../shared/controls.css";
import "../launcher/launcher.css";
import "./detached.css";
import { Icon } from "../shared/icons";
import { applyAppearance, applyUserStyles } from "../shared/theme";
import { FeatureHost, PanelView, type ActiveView } from "../launcher/views";
import type { FeatureCtx } from "../features/types";
import { featureIcons as icons, featureTitles as titles } from "../features/meta";
import { installTooltips } from "../shared/tooltip";
import { installZoom } from "../shared/zoom";
import { installContextMenu } from "../shared/nativemenu";
import { reportPageErrors } from "../shared/errors";

reportPageErrors("detached");

installTooltips();
installZoom();
installContextMenu();

const params = new URLSearchParams(location.search);
const initial: ActiveView = {
  type: params.get("u") ? "panel" : "feature",
  feature: params.get("f") ?? undefined,
  input: params.get("q") ?? "",
  args: params.get("a") ? (JSON.parse(params.get("a")!) as Record<string, string>) : {},
  url: params.get("u") ?? undefined,
  plugin: params.get("p") ?? undefined,
  title: params.get("t") ?? "Yojigen Pocket",
  icon: params.get("i") ?? undefined,
  height: Number(params.get("h") ?? 0) || undefined,
  content: "",
};
const stealth = params.get("m") === "stealth";
const isOverlay = params.get("m") === "overlay";
document.title = initial.title ?? "Yojigen Pocket";

/** 独立窗口：自己的标题栏（可拖动、置顶、切换窗口），下面是功能页。 */
function App() {
  const [view, setView] = useState(initial);
  const [platform, setPlatform] = useState("darwin");
  const platformRef = useRef(platform);
  platformRef.current = platform;
  const [toast, setToast] = useState<{ text: string; error?: boolean } | null>(null);
  const [windows, setWindows] = useState<WindowInfo[]>([]);
  const [me, setMe] = useState(0);
  const [menu, setMenu] = useState(false);
  const [top, setTop] = useState(false);
  const [version, setVersion] = useState(0); // 换了新输入时重新挂载功能页
  const [overlayMode, setOverlayMode] = useState(params.get("om") || "drawer-right");
  const [overlayPinned, setOverlayPinned] = useState(false);
  const [overlaySeq, setOverlaySeq] = useState(1);
  const timer = useRef<ReturnType<typeof setTimeout>>();
  const featureChain = useRef<(() => void) | null>(null);

  const registerChain = useCallback((fn: () => void) => {
    featureChain.current = fn;
    return () => {
      if (featureChain.current === fn) featureChain.current = null;
    };
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mac = platformRef.current === "darwin";
      const mod = mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
      if (!mod || e.altKey || e.shiftKey || e.code !== "KeyE") return;
      if (!featureChain.current) return;
      e.preventDefault();
      e.stopPropagation();
      if (!e.repeat) featureChain.current();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, []);

  useEffect(() => {
    void (async () => {
      const [i, c, assets] = await Promise.all([Launcher.info(), Launcher.config(), Launcher.assets()]);
      setPlatform(i.platform);
      applyAppearance(c, i);
      applyUserStyles(assets);
      document.documentElement.dataset.window = stealth ? "stealth" : isOverlay ? "overlay" : "detached";
    })();
    if (isOverlay) {
      void Clips.overlayPinned().then(setOverlayPinned);
    } else {
      void Windows.list().then(setWindows);
      void Windows.current().then((w) => setMe(w.id));
      void Windows.isTop().then(setTop);
    }
    const offs = [
      events.configChanged.on((c) => void Launcher.info().then((i) => applyAppearance(c, i))),
      events.assetsChanged.on(applyUserStyles),
      events.windowsChanged.on(setWindows),
      events.featureInput.on((f) => {
        setView((v) => ({ ...v, input: f.input, args: f.args ?? v.args }));
        setVersion((n) => n + 1);
      }),
      events.overlayShown.on((e) => {
        if (!isOverlay) return;
        setOverlayMode(e.mode || "drawer-right");
        setOverlayPinned(e.pinned);
        setOverlaySeq(e.seq);
      }),
    ];
    return () => offs.forEach((off) => off());
  }, []);

  useEffect(() => {
    if (!isOverlay) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing || e.keyCode === 229 || e.key !== "Escape") return;
      e.preventDefault();
      void Clips.hideOverlay();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const showToast = (text: string, error = false) => {
    setToast({ text, error });
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setToast(null), error ? 4500 : 1600);
  };

  const ctx: FeatureCtx = {
    detached: !isOverlay,
    stealth,
    platform,
    toast: showToast,
    copy: (t, label) => Launcher.copyText(t).then(() => showToast(label ?? "已复制")),
    open: (feature, input, args) => {
      void Launcher.recordUsage(`features:${feature}`).catch(() => {});
      void Windows.detach({ feature, input, args, title: titles[feature] ?? feature, icon: icons[feature] });
    },
    chain: (text) => {
      if (text.trim()) void Windows.chainText(text);
    },
    registerChain,
    close: () => {
      if (isOverlay) void Clips.hideOverlay();
      else void Windows.control("close", 0);
    },
    detach: () => {},
    remember: () => {},
    openSettings: (section) => void Launcher.openSettings(section),
  };

  if (stealth) {
    return <FeatureHost view={view} ctx={ctx} fill key={version} />;
  }

  if (isOverlay) {
    const enterClass = overlaySeq % 2 === 0 ? "is-enter-b" : "is-enter-a";
    const overlayView: ActiveView = { ...view, args: { ...view.args, mode: "overlay" } };
    const togglePin = () => {
      const next = !overlayPinned;
      setOverlayPinned(next);
      void Clips.setOverlayPinned(next);
    };
    return (
      <div class={`dt-overlay is-${overlayMode} ${enterClass}`}>
        <header
          class="dt-overlay-head"
          style={overlayMode === "caret" ? ({ "--app-region": "drag" } as Record<string, string>) : undefined}
        >
          <div class="dt-overlay-title">
            <Icon icon={view.icon} size={18} />
            <span>{view.title}</span>
          </div>
          <span class="dt-spacer" />
          <div class="dt-tools" style={{ "--app-region": "no-drag" } as Record<string, string>}>
            <button
              type="button"
              class={`ui-btn is-small is-icon${overlayPinned ? " is-on" : ""}`}
              title={overlayPinned ? "取消钉住（恢复失焦与粘贴后自动隐藏）" : "临时钉住（失焦与粘贴后保持显示）"}
              onClick={togglePin}
            >
              <Pin size={14} />
            </button>
            <button
              type="button"
              class="ui-btn is-small is-icon"
              title="关闭（Esc）"
              onClick={() => void Clips.hideOverlay()}
            >
              <X size={14} />
            </button>
          </div>
        </header>
        <main class="dt-overlay-body">
          <FeatureHost view={overlayView} ctx={ctx} fill />
        </main>
        {toast && (
          <div class={`dt-toast${toast.error ? " is-error" : ""}`} key={toast.text}>
            {toast.text}
          </div>
        )}
      </div>
    );
  }

  const others = windows.filter((w) => w.id !== me);
  return (
    <div class="dt-window">
      <header class="dt-titlebar" style={{ "--app-region": "drag" } as Record<string, string>}>
        <div class="dt-title">
          <Icon icon={view.icon} size={20} />
          <span>{view.title}</span>
        </div>
        <span class="dt-spacer" />
        <div class="dt-tools" style={{ "--app-region": "no-drag" } as Record<string, string>}>
          <div class="dt-switch">
            <button type="button" class={`ui-btn is-small${menu ? " is-on" : ""}`} onClick={() => setMenu(!menu)} title="切换到其他窗口">
              窗口 {windows.length > 1 ? `· ${windows.length}` : ""} <ChevronDown size={13} />
            </button>
            {menu && (
              <div class="dt-menu" onMouseLeave={() => setMenu(false)}>
                <button type="button" onClick={() => { setMenu(false); void Launcher.openSettings(""); }}>
                  <Icon icon="svg:settings" size={18} /> 设置
                </button>
                <button type="button" onClick={() => { setMenu(false); void Windows.showPanel(); }}>
                  <Icon icon="svg:pocket" size={18} /> 主窗口（快捷键唤出）
                </button>
                {others.length > 0 && <div class="dt-menu-sep" />}
                {others.map((w) => (
                  <button type="button" key={w.id} onClick={() => { setMenu(false); void Windows.focus(w.id); }}>
                    <Icon icon={w.icon} size={18} /> {w.title}
                    {!w.visible && <em>已隐藏</em>}
                  </button>
                ))}
              </div>
            )}
          </div>
          <button type="button" class={`ui-btn is-small is-icon${top ? " is-on" : ""}`} title={top ? "取消置顶" : "置顶"} onClick={() => { void Windows.control("top", top ? 0 : 1); setTop(!top); }}>
            <Pin size={14} />
          </button>
        </div>
      </header>
      <main class="dt-body" key={version}>
        {view.type === "panel" ? <PanelView view={view} onClose={() => void Windows.control("close", 0)} fill detached hooks={{ toast: ctx.toast, remember: ctx.remember }} /> : <FeatureHost view={view} ctx={ctx} fill />}
      </main>
      {toast && (
        <div class={`dt-toast${toast.error ? " is-error" : ""}`} key={toast.text}>
          {toast.text}
        </div>
      )}
    </div>
  );
}


render(<App />, document.getElementById("app")!);
