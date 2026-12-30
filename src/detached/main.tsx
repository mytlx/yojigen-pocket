import { render } from "preact";
import { useCallback, useEffect, useRef, useState } from "preact/hooks";
import { ChevronDown, Pin } from "lucide-preact";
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
  const [overlayResizing, setOverlayResizing] = useState(false);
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
    if (!isOverlay) {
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
    const overlayView: ActiveView = { ...view, args: { ...view.args, mode: "overlay", om: overlayMode } };
    return (
      <div class={`dt-overlay is-${overlayMode} ${enterClass}${overlayResizing ? " is-resizing" : ""}`}>
        <main class="dt-overlay-body">
          <FeatureHost view={overlayView} ctx={ctx} fill />
        </main>
        <OverlayResizeEdges
          mode={overlayMode}
          onStart={() => setOverlayResizing(true)}
          onDone={() => setOverlayResizing(false)}
          onCancel={() => setOverlayResizing(false)}
        />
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


const caretEdges = ["n", "s", "w", "e", "nw", "ne", "sw", "se"] as const;

/** 浮窗边缘缩放手柄：贴边模式只放开内侧边，光标模式放开四边四角。采用单通道合并防止高频 IPC 排队掉帧。 */
function OverlayResizeEdges({ mode, onStart, onDone, onCancel }: { mode: string; onStart: () => void; onDone: () => void; onCancel: () => void }) {
  const edges = mode === "drawer-right" ? (["w"] as const) : mode === "drawer-left" ? (["e"] as const) : caretEdges;
  const drag = useRef<{
    pointer: number;
    edge: string;
    x: number;
    y: number;
    dx: number;
    dy: number;
    lastDx: number;
    lastDy: number;
    inFlight: boolean;
    dirty: boolean;
    ready?: Promise<void>;
    pending?: Promise<unknown>;
  }>();

  const flushMove = (d: NonNullable<typeof drag.current>) => {
    if (d.inFlight || !d.ready) return;
    if (d.dx === d.lastDx && d.dy === d.lastDy) {
      d.dirty = false;
      return;
    }
    d.inFlight = true;
    d.dirty = false;
    const sentDx = d.dx;
    const sentDy = d.dy;
    d.lastDx = sentDx;
    d.lastDy = sentDy;
    const base = d.pending ?? d.ready;
    const step = base.then(() => Clips.overlayResizeMove(d.edge, sentDx, sentDy));
    d.pending = step;
    void step.finally(() => {
      d.inFlight = false;
      if (drag.current === d && d.dirty) flushMove(d);
    });
  };

  const finish = (save: boolean) => {
    const d = drag.current;
    drag.current = undefined;
    if (!d || !d.ready) return;
    const tail = d.pending ?? d.ready;
    if (save && (d.dx || d.dy) && (d.dx !== d.lastDx || d.dy !== d.lastDy)) {
      void tail
        .then(() => Clips.overlayResizeMove(d.edge, d.dx, d.dy))
        .then(() => Clips.overlayResizeEnd(true))
        .then(onDone);
    } else {
      void tail.then(() => Clips.overlayResizeEnd(save)).then(save ? onDone : onCancel);
    }
  };

  return (
    <>
      {edges.map((edge) => (
        <div
          key={edge}
          class={`dt-edge is-${edge}`}
          aria-hidden="true"
          onPointerDown={(e) => {
            if (e.button !== 0 || drag.current) return;
            e.preventDefault();
            e.currentTarget.setPointerCapture(e.pointerId);
            drag.current = {
              pointer: e.pointerId,
              edge,
              x: e.screenX,
              y: e.screenY,
              dx: 0,
              dy: 0,
              lastDx: 0,
              lastDy: 0,
              inFlight: false,
              dirty: false,
            };
          }}
          onPointerMove={(e) => {
            const d = drag.current;
            if (!d || d.pointer !== e.pointerId) return;
            const nextDx = /[we]/.test(d.edge) ? Math.round(e.screenX - d.x) : 0;
            const nextDy = /[ns]/.test(d.edge) ? Math.round(e.screenY - d.y) : 0;
            if (nextDx === d.dx && nextDy === d.dy) return;
            d.dx = nextDx;
            d.dy = nextDy;
            d.dirty = true;
            if (!d.ready) {
              if (Math.abs(d.dx) + Math.abs(d.dy) < 3) return;
              onStart();
              d.ready = Clips.overlayResizeStart();
              d.pending = d.ready;
            }
            if (!d.inFlight) flushMove(d);
          }}
          onPointerUp={() => finish(true)}
          onPointerCancel={() => finish(false)}
          onLostPointerCapture={() => finish(false)}
        />
      ))}
    </>
  );
}

render(<App />, document.getElementById("app")!);
