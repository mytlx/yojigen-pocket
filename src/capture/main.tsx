import { render } from "preact";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { Copy, Languages, Save, ScanText, X } from "lucide-preact";
import { Launcher, Screenshot, events, type ShotInfo } from "../mygo";
import "../shared/tokens.css";
import "./capture.css";
import { applyAppearance } from "../shared/theme";
import { installContextMenu } from "../shared/nativemenu";
import { reportPageErrors } from "../shared/errors";
import { handles, hex, move, nudge, placeLens, placeToolbar, resize, span, windowAt, type Handle, type Rect, type Size } from "./geometry";

reportPageErrors("capture");
installContextMenu();

const actions = [
  { id: "ocr", label: "识别文字", icon: ScanText },
  { id: "ocr-copy", label: "识别并复制", icon: ScanText },
  { id: "translate", label: "翻译", icon: Languages },
  { id: "copy", label: "复制", icon: Copy, key: "C" },
  { id: "save", label: "保存", icon: Save, key: "S" },
];

interface Shot {
  info: ShotInfo;
  image: HTMLImageElement;
  windows: Rect[];
  screen: Size;
}
/** 正在拖什么：新框一块、挪动选好的，或者拖它的一条边。坐标是画面的像素。 */
interface Drag {
  kind: "new" | "move" | Handle;
  x: number;
  y: number;
  from: Rect | null;
  moved: boolean;
}

const mac = navigator.platform.startsWith("Mac");
const mod = mac ? "⌘" : "Ctrl ";
const frames = (n: number): Promise<void> => new Promise((done) => requestAnimationFrame(() => (n > 1 ? void frames(n - 1).then(done) : done())));

/** 盖在一个显示器上的框选界面。没在截图时是完全透明的，窗口也藏着。 */
function App() {
  const [shot, setShot] = useState<Shot | null>(null);
  const [rect, setRect] = useState<Rect | null>(null); // 选好的；没有时鼠标下面的窗口是候选
  const [cursor, setCursor] = useState<{ x: number; y: number } | null>(null); // 页面的像素
  const [drag, setDrag] = useState<Drag | null>(null);
  const [error, setError] = useState("");
  const busy = useRef(false);

  const reset = () => {
    setRect(null);
    setDrag(null);
    setCursor(null);
    setError("");
    busy.current = false;
  };

  useLayoutEffect(() => {
    let current = "";
    const open = async () => {
      const info = await Screenshot.info();
      if (!info || info.token === current) return;
      current = info.token;
      const image = new Image();
      image.crossOrigin = "anonymous"; // 放大镜要读像素的颜色
      image.src = info.url;
      await image.decode();
      if (current !== info.token) return;
      reset();
      setShot({ info, image, windows: info.windows.map(([x, y, w, h]) => ({ x: x!, y: y!, w: w!, h: h! })), screen: { w: info.width, h: info.height } });
    };
    const off = events.shotChanged.on((token) => {
      if (token) return void open();
      current = "";
      setShot(null);
      reset();
      void frames(2).then(() => {
        if (!current) void Screenshot.hidden();
      });
    });
    const offClaim = events.shotClaimed.on(() => {
      setRect(null);
      setDrag(null);
      setCursor(null);
    });
    void open();
    return () => {
      off();
      offClaim();
    };
  }, []);

  // 画面已经放进页面，可以显示窗口了。
  useLayoutEffect(() => {
    if (shot) void Screenshot.ready(shot.info.token);
  }, [shot]);

  const finish = useCallback(
    (action: string, r: Rect | null) => {
      if (!shot || !r || busy.current) return;
      busy.current = true;
      setError("");
      void Screenshot.finish(shot.info.token, action, r.x, r.y, r.w, r.h).then(
        () => (busy.current = false),
        (err: Error) => {
          busy.current = false;
          setError(err.message);
        },
      );
    },
    [shot],
  );

  useEffect(() => {
    if (!shot) return;
    const onKey = (e: KeyboardEvent) => {
      const ctrl = mac ? e.metaKey : e.ctrlKey;
      const key = e.key.toLowerCase();
      if (e.key === "Escape") void Screenshot.cancel(shot.info.token);
      else if (drag) return;
      else if (e.key === "Enter") finish(shot.info.action, rect ?? (cursor && candidate(shot, cursor)));
      else if (ctrl && key === "a") setRect({ x: 0, y: 0, ...shot.screen });
      else if (ctrl && key === "c") finish("copy", rect);
      else if (ctrl && key === "s") finish("save", rect);
      else if (key === "c" && !rect && cursor) void Launcher.copyText(colorAt(shot.image, ...toPixel(shot, cursor))).then(() => setError("颜色已复制"));
      else if (rect) {
        const next = nudge(rect, e.key, ctrl ? "grow" : e.shiftKey ? "shrink" : "move", shot.screen);
        if (!next) return;
        setRect(next);
      } else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [shot, rect, drag, cursor, finish]);

  if (!shot) return null;
  const { info, screen } = shot;
  const shown = rect ?? (cursor ? candidate(shot, cursor) : null);

  const start = (e: PointerEvent, kind: Drag["kind"]) => {
    e.stopPropagation();
    if (e.button === 2) {
      // 右键：选好了就重新选，还没选就退出。
      if (rect) setRect(null);
      else void Screenshot.cancel(info.token);
      return;
    }
    if (e.button !== 0) return;
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    const [x, y] = toPixel(shot, { x: e.clientX, y: e.clientY });
    setDrag({ kind, x, y, from: rect, moved: false });
    setError("");
    if (kind === "new") void Screenshot.claim();
  };
  const onMove = (e: PointerEvent) => {
    const at = { x: e.clientX, y: e.clientY };
    setCursor(at);
    if (!drag) return;
    const [x, y] = toPixel(shot, at);
    const [dx, dy] = [x - drag.x, y - drag.y];
    if (!drag.moved) {
      if (Math.abs(dx) + Math.abs(dy) < 4) return;
      setDrag({ ...drag, moved: true });
    }
    if (drag.kind === "new") setRect(span(drag.x, drag.y, x, y, screen));
    else if (drag.from) setRect(drag.kind === "move" ? move(drag.from, dx, dy, screen) : resize(drag.from, drag.kind, dx, dy, screen));
  };
  const onUp = () => {
    if (!drag) return;
    setDrag(null);
    if (drag.kind !== "new") return;
    // 没拖动就是点了一下：还没选过时，选中鼠标下面的窗口。
    const picked = drag.moved ? rect : (rect ?? shown);
    setRect(picked);
    if (info.instant && (drag.moved || !drag.from)) finish(info.action, picked);
  };

  const lens = cursor && (!rect || drag) && drag?.kind !== "move";
  const pct = (r: Rect) => ({
    left: `${(r.x / screen.w) * 100}%`,
    top: `${(r.y / screen.h) * 100}%`,
    width: `${(r.w / screen.w) * 100}%`,
    height: `${(r.h / screen.h) * 100}%`,
  });

  return (
    <div
      class="cp-root"
      onPointerDown={(e) => start(e, "new")}
      onPointerMove={onMove}
      onPointerUp={onUp}
      onPointerCancel={() => setDrag(null)}
      onPointerLeave={() => !drag && setCursor(null)}
    >
      <Picture image={shot.image} />
      {shown ? (
        <div class={`cp-select${rect ? " is-picked" : ""}`} style={pct(shown)} onPointerDown={rect ? (e) => start(e, "move") : undefined} onDblClick={() => finish(info.action, rect)}>
          {rect && !drag?.moved && handles.map((h) => <i key={h} class={`cp-handle is-${h}`} onPointerDown={(e) => start(e, h)} />)}
          <span class={`cp-size${toPage(shot, shown).y < 30 ? " is-inside" : ""}`}>
            {shown.w} × {shown.h}
          </span>
        </div>
      ) : (
        <div class="cp-mask" />
      )}
      {lens && <Lens shot={shot} cursor={cursor} note={error} />}
      {rect && !drag && <Toolbar shot={shot} rect={rect} error={error} onAction={(a) => finish(a, rect)} onCancel={() => void Screenshot.cancel(info.token)} />}
    </div>
  );
}

const toPixel = (shot: Shot, p: { x: number; y: number }): [number, number] => [
  Math.min(shot.screen.w - 1, Math.max(0, Math.floor((p.x * shot.screen.w) / innerWidth))),
  Math.min(shot.screen.h - 1, Math.max(0, Math.floor((p.y * shot.screen.h) / innerHeight))),
];
const toPage = (shot: Shot, r: Rect): Rect => {
  const [kx, ky] = [innerWidth / shot.screen.w, innerHeight / shot.screen.h];
  return { x: r.x * kx, y: r.y * ky, w: r.w * kx, h: r.h * ky };
};
const candidate = (shot: Shot, cursor: { x: number; y: number }) => windowAt(shot.windows, ...toPixel(shot, cursor), shot.screen);

/** 截下来的画面。直接用已经解码好的图片，不再加载一遍。 */
function Picture({ image }: { image: HTMLImageElement }) {
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    image.className = "cp-image";
    image.draggable = false;
    box.current!.replaceChildren(image);
  }, [image]);
  return <div ref={box} />;
}

const lensCells = { w: 19, h: 13 };
const lensZoom = 8;

function drawLens(ctx: CanvasRenderingContext2D, image: HTMLImageElement, x: number, y: number) {
  const { width, height } = ctx.canvas;
  ctx.imageSmoothingEnabled = false;
  ctx.fillStyle = "#16181d";
  ctx.fillRect(0, 0, width, height);
  ctx.drawImage(image, x - (lensCells.w >> 1), y - (lensCells.h >> 1), lensCells.w, lensCells.h, 0, 0, width, height);
}

const probe = document.createElement("canvas");
probe.width = probe.height = 1;
function colorAt(image: HTMLImageElement, x: number, y: number) {
  const ctx = probe.getContext("2d", { willReadFrequently: true })!;
  ctx.drawImage(image, x, y, 1, 1, 0, 0, 1, 1);
  const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data;
  return hex(r!, g!, b!);
}

/** 放大镜：鼠标周围的像素、坐标和颜色。 */
function Lens({ shot, cursor, note }: { shot: Shot; cursor: { x: number; y: number }; note: string }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [x, y] = toPixel(shot, cursor);
  const color = colorAt(shot.image, x, y);
  useLayoutEffect(() => {
    drawLens(canvas.current!.getContext("2d")!, shot.image, x, y);
  }, [shot, x, y]);
  const size = { w: lensCells.w * lensZoom, h: lensCells.h * lensZoom + 62 };
  const pos = placeLens(cursor.x, cursor.y, size, { w: innerWidth, h: innerHeight });
  return (
    <div class="cp-lens" style={{ width: size.w, transform: `translate(${pos.x}px, ${pos.y}px)` }}>
      <div class="cp-lens-view">
        <canvas ref={canvas} width={lensCells.w * lensZoom} height={lensCells.h * lensZoom} />
        <i style={{ width: lensZoom, height: lensZoom }} />
      </div>
      <p>
        <span class="cp-swatch" style={{ background: color }} />
        {color}
        <em>
          {x}, {y}
        </em>
      </p>
      <p class="cp-tip">{note || "C 复制颜色 · 右键退出"}</p>
    </div>
  );
}

function Toolbar({ shot, rect, error, onAction, onCancel }: { shot: Shot; rect: Rect; error: string; onAction: (id: string) => void; onCancel: () => void }) {
  const bar = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState<Size | null>(null);
  useLayoutEffect(() => {
    const el = bar.current!;
    if (el.offsetWidth !== size?.w || el.offsetHeight !== size?.h) setSize({ w: el.offsetWidth, h: el.offsetHeight });
  });
  const pos = size ? placeToolbar(toPage(shot, rect), size, { w: innerWidth, h: innerHeight }) : { x: 0, y: 0 };
  const main = actions.find((a) => a.id === shot.info.action) ?? actions[0]!;
  return (
    <div
      ref={bar}
      class="cp-bar"
      style={{ transform: `translate(${pos.x}px, ${pos.y}px)`, visibility: size ? "visible" : "hidden" }}
      onPointerDown={(e) => e.stopPropagation()}
      onDblClick={(e) => e.stopPropagation()}
    >
      {error && <span class="cp-error">{error}</span>}
      {actions
        .filter((a) => a !== main && a.id !== "ocr-copy")
        .map((a) => (
          <button key={a.id} type="button" data-action={a.id} onClick={() => onAction(a.id)}>
            <a.icon size={15} />
            {a.label}
            {a.key && <kbd>{mod + a.key}</kbd>}
          </button>
        ))}
      <hr />
      <button type="button" class="is-icon" aria-label="取消" onClick={onCancel}>
        <X size={16} />
      </button>
      <button type="button" class="is-main" data-action={main.id} onClick={() => onAction(main.id)}>
        <main.icon size={15} />
        {main.label}
        <kbd>{mac ? "↩" : "Enter"}</kbd>
      </button>
    </div>
  );
}

void Promise.all([Launcher.info(), Launcher.config()]).then(([info, config]) => {
  applyAppearance(config, info);
  events.configChanged.on((c) => applyAppearance(c, info));
});
render(<App />, document.getElementById("app")!);
