import { render } from "preact";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  ArrowUpRight,
  Check,
  Circle,
  Copy,
  Grid3x3,
  Highlighter,
  Languages,
  ListOrdered,
  Pencil,
  Pin,
  Redo2,
  Save,
  ScanText,
  Square,
  Type,
  Undo2,
  X,
} from "lucide-preact";
import { Launcher, Screenshot, events, type ShotInfo } from "../mygo";
import "../shared/tokens.css";
import "./capture.css";
import { applyAppearance } from "../shared/theme";
import { installContextMenu } from "../shared/nativemenu";
import { reportPageErrors } from "../shared/errors";
import {
  aspectRatioLabel,
  formatColor,
  handles,
  nextColorFormat,
  move,
  nudge,
  placeLens,
  placeToolbarPair,
  resize,
  span,
  windowAt,
  type ColorFormat,
  type Handle,
  type Rect,
  type Size,
} from "./geometry";
import {
  DEFAULT_STYLE,
  EffectCache,
  PALETTE,
  STROKE_WIDTHS,
  appendSmoothPoint,
  contrastInk,
  exportAnnotatedPNG,
  nextAnnotationId,
  nextStepNumber,
  renderAnnotations,
  type Annotation,
  type ToolId,
  type ToolStyle,
} from "./annotate";

reportPageErrors("capture");
installContextMenu();

const actions = [
  { id: "pin", label: "贴图", icon: Pin, key: "T", cls: "is-pin" },
  { id: "ocr", label: "识别文字", icon: ScanText },
  { id: "ocr-copy", label: "识别并复制", icon: ScanText },
  { id: "translate", label: "翻译", icon: Languages },
  { id: "save", label: "保存", icon: Save, key: "S" },
  { id: "copy", label: "复制", icon: Copy, key: "C" },
] as const;

const tools: { id: ToolId; label: string; key: string; icon: typeof Square }[] = [
  { id: "rect", label: "矩形", key: "1", icon: Square },
  { id: "ellipse", label: "椭圆", key: "2", icon: Circle },
  { id: "arrow", label: "箭头", key: "3", icon: ArrowUpRight },
  { id: "pen", label: "画笔", key: "4", icon: Pencil },
  { id: "marker", label: "荧光笔", key: "5", icon: Highlighter },
  { id: "mosaic", label: "马赛克 / 模糊", key: "6", icon: Grid3x3 },
  { id: "text", label: "文字", key: "7", icon: Type },
  { id: "step", label: "序号标记", key: "8", icon: ListOrdered },
];

interface Shot {
  info: ShotInfo;
  image: HTMLImageElement;
  windows: Rect[];
  screen: Size;
  scale: number;
}

/** 正在拖什么：新框一块、挪动选好的，或者拖它的一条边。坐标是画面的像素。 */
interface Drag {
  kind: "new" | "move" | Handle;
  x: number;
  y: number;
  from: Rect | null;
  moved: boolean;
}

interface TextDraft {
  x: number; // 原生画面像素
  y: number;
  value: string;
}

const mac = navigator.platform.startsWith("Mac");
const mod = mac ? "⌘" : "Ctrl ";
const frames = (n: number): Promise<void> => new Promise((done) => requestAnimationFrame(() => (n > 1 ? void frames(n - 1).then(done) : done())));

/** 盖在一个显示器上的 Snipaste 风格框选与标注界面。没在截图时完全透明并隐藏。 */
function App() {
  const [shot, setShot] = useState<Shot | null>(null);
  const [rect, setRect] = useState<Rect | null>(null);
  const [cursor, setCursor] = useState<{ x: number; y: number } | null>(null);
  const [drag, setDrag] = useState<Drag | null>(null);
  const [tool, setTool] = useState<ToolId | null>(null);
  const [style, setStyle] = useState<ToolStyle>(DEFAULT_STYLE);
  const [annotations, setAnnotations] = useState<Annotation[]>([]);
  const [redoStack, setRedoStack] = useState<Annotation[]>([]);
  const [draft, setDraft] = useState<Annotation | null>(null);
  const [textDraft, setTextDraft] = useState<TextDraft | null>(null);
  const [spacePan, setSpacePan] = useState(false);
  const [colorFmt, setColorFmt] = useState<ColorFormat>("hex");
  const [error, setError] = useState("");
  const [stepBase, setStepBase] = useState(0);
  const [flash, setFlash] = useState(false);

  const busy = useRef(false);
  const effectCache = useRef(new EffectCache());
  const drawCanvas = useRef<HTMLCanvasElement>(null);
  const textInput = useRef<HTMLTextAreaElement>(null);
  const toastTimer = useRef<ReturnType<typeof setTimeout>>();

  const showNotice = useCallback((msg: string, ms = 1600) => {
    setError(msg);
    clearTimeout(toastTimer.current);
    if (msg && ms > 0) {
      toastTimer.current = setTimeout(() => setError(""), ms);
    }
  }, []);

  const reset = useCallback(() => {
    setRect(null);
    setDrag(null);
    setCursor(null);
    setTool(null);
    setAnnotations([]);
    setRedoStack([]);
    setDraft(null);
    setTextDraft(null);
    setSpacePan(false);
    setStepBase(0);
    setFlash(false);
    setError("");
    busy.current = false;
  }, []);

  useLayoutEffect(() => {
    let current = "";
    const open = async () => {
      const info = await Screenshot.info();
      if (!info || info.token === current) return;
      current = info.token;
      const image = new Image();
      image.crossOrigin = "anonymous";
      image.src = info.url;
      await image.decode();
      if (current !== info.token) return;
      reset();
      const scale = innerWidth > 0 ? info.width / innerWidth : 1;
      setShot({
        info,
        image,
        windows: info.windows.map(([x, y, w, h]) => ({ x: x!, y: y!, w: w!, h: h! })),
        screen: { w: info.width, h: info.height },
        scale: Math.max(1, scale),
      });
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
      reset();
    });
    void open();
    return () => {
      off();
      offClaim();
    };
  }, [reset]);

  useLayoutEffect(() => {
    if (shot) void Screenshot.ready(shot.info.token);
  }, [shot]);

  const commitAnnotation = useCallback((item: Annotation) => {
    setAnnotations((prev) => [...prev, item]);
    setRedoStack([]);
  }, []);

  const commitTextDraft = useCallback(() => {
    setTextDraft((cur) => {
      if (!cur) return null;
      const cleaned = cur.value.replace(/\s+$/, "");
      if (cleaned) {
        commitAnnotation({
          id: nextAnnotationId(),
          tool: "text",
          x: cur.x,
          y: cur.y,
          text: cleaned,
          color: style.color,
          width: style.width,
          textBg: style.textBg,
        });
      }
      return null;
    });
  }, [commitAnnotation, style.color, style.textBg, style.width]);

  const undo = useCallback(() => {
    setAnnotations((prev) => {
      if (prev.length === 0) return prev;
      const last = prev[prev.length - 1]!;
      setRedoStack((r) => [...r, last]);
      return prev.slice(0, -1);
    });
  }, []);

  const redo = useCallback(() => {
    setRedoStack((prev) => {
      if (prev.length === 0) return prev;
      const last = prev[prev.length - 1]!;
      setAnnotations((a) => [...a, last]);
      return prev.slice(0, -1);
    });
  }, []);

  // 实时重绘原生分辨率标注层（坐标锚定在屏幕像素，拖动/扩展选区时标注不漂移）。
  useLayoutEffect(() => {
    const canvas = drawCanvas.current;
    if (!canvas || !shot || !rect) return;
    if (canvas.width !== rect.w || canvas.height !== rect.h) {
      canvas.width = rect.w;
      canvas.height = rect.h;
    }
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    ctx.clearRect(0, 0, canvas.width, canvas.height);
    if (annotations.length > 0 || draft) {
      renderAnnotations(ctx, shot.image, { x: rect.x, y: rect.y }, annotations, draft, shot.scale, effectCache.current);
    }
  }, [shot, rect, annotations, draft]);

  useEffect(() => {
    if (textDraft) {
      requestAnimationFrame(() => textInput.current?.focus());
    }
  }, [textDraft]);

  const finish = useCallback(
    (action: string, r: Rect | null) => {
      if (!shot || !r || busy.current) return;
      // 若正在输入文字，先把文字落盘到标注列表中再导出。
      let finalList = annotations;
      if (textDraft) {
        const cleaned = textDraft.value.replace(/\s+$/, "");
        if (cleaned) {
          finalList = [
            ...annotations,
            {
              id: nextAnnotationId(),
              tool: "text",
              x: textDraft.x,
              y: textDraft.y,
              text: cleaned,
              color: style.color,
              width: style.width,
              textBg: style.textBg,
            },
          ];
        }
        setTextDraft(null);
      }
      busy.current = true;
      setError("");
      if (action === "copy" || action === "pin") setFlash(true);

      const req =
        finalList.length > 0
          ? Screenshot.finishAnnotated(
              shot.info.token,
              action,
              exportAnnotatedPNG(shot.image, r, finalList, shot.scale, effectCache.current),
              r.x,
              r.y,
              r.w,
              r.h,
            )
          : Screenshot.finish(shot.info.token, action, r.x, r.y, r.w, r.h);

      void req.then(
        () => {
          busy.current = false;
          setFlash(false);
        },
        (err: Error) => {
          busy.current = false;
          setFlash(false);
          showNotice(err.message, 2600);
        },
      );
    },
    [shot, annotations, textDraft, style.color, style.width, style.textBg, showNotice],
  );

  useEffect(() => {
    if (!shot) return;
    const onKeyDown = (e: KeyboardEvent) => {
      const ctrl = mac ? e.metaKey : e.ctrlKey;
      const key = e.key.toLowerCase();

      // 正在输入文字标注时，仅拦截 Escape / Enter 提交。
      if (textDraft) {
        if (e.key === "Escape") {
          e.preventDefault();
          setTextDraft(null);
        } else if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
          e.preventDefault();
          commitTextDraft();
        }
        return;
      }

      if (e.key === "Escape") {
        e.preventDefault();
        void Screenshot.cancel(shot.info.token);
        return;
      }
      if (e.code === "Space" && rect && tool) {
        e.preventDefault();
        setSpacePan(true);
        return;
      }
      if (e.key === "Shift" && !rect && cursor && !e.repeat) {
        setColorFmt((f) => nextColorFormat(f));
        return;
      }
      if (drag || draft) return;

      if (e.key === "Enter") {
        e.preventDefault();
        finish(shot.info.action, rect ?? (cursor && candidate(shot, cursor)));
        return;
      }
      if (ctrl && key === "z") {
        e.preventDefault();
        if (e.shiftKey) redo();
        else undo();
        return;
      }
      if (!mac && ctrl && key === "y") {
        e.preventDefault();
        redo();
        return;
      }
      if (ctrl && key === "a") {
        e.preventDefault();
        setRect({ x: 0, y: 0, ...shot.screen });
        return;
      }
      if (ctrl && key === "c") {
        e.preventDefault();
        finish("copy", rect);
        return;
      }
      if (ctrl && key === "s") {
        e.preventDefault();
        finish("save", rect);
        return;
      }
      if ((ctrl && key === "t") || (!ctrl && !e.altKey && key === "t" && rect)) {
        e.preventDefault();
        finish("pin", rect);
        return;
      }
      if (key === "c" && !rect && cursor) {
        e.preventDefault();
        const [r, g, b] = rgbAt(shot.image, ...toPixel(shot, cursor));
        const val = formatColor(r, g, b, colorFmt);
        void Launcher.copyText(val).then(() => showNotice(`已复制 ${val}`));
        return;
      }
      // 数字键 1–8 快速切换标注工具（已选好选区时）
      if (rect && !ctrl && !e.altKey && !e.metaKey && /^[1-8]$/.test(e.key)) {
        const pickedTool = tools[Number(e.key) - 1]?.id;
        if (pickedTool) {
          e.preventDefault();
          setTool((cur) => (cur === pickedTool ? null : pickedTool));
          return;
        }
      }
      if (rect) {
        const next = nudge(rect, e.key, ctrl ? "grow" : e.shiftKey ? "shrink" : "move", shot.screen);
        if (!next) return;
        e.preventDefault();
        setRect(next);
      }
    };
    const onKeyUp = (e: KeyboardEvent) => {
      if (e.code === "Space") setSpacePan(false);
    };
    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("keyup", onKeyUp);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("keyup", onKeyUp);
    };
  }, [shot, rect, drag, draft, cursor, tool, textDraft, colorFmt, finish, undo, redo, commitTextDraft, showNotice]);

  const nextStep = useMemo(() => Math.max(stepBase + 1, nextStepNumber(annotations)), [annotations, stepBase]);

  if (!shot) return null;
  const { info, screen } = shot;
  const shown = rect ?? (cursor ? candidate(shot, cursor) : null);
  const ratioTag = shown ? aspectRatioLabel(shown.w, shown.h) : "";

  const startDrag = (e: PointerEvent, kind: Drag["kind"]) => {
    e.stopPropagation();
    if (e.button === 2) {
      if (textDraft) {
        setTextDraft(null);
      } else if (tool) {
        setTool(null);
      } else if (rect) {
        setRect(null);
        setAnnotations([]);
        setRedoStack([]);
      } else {
        void Screenshot.cancel(info.token);
      }
      return;
    }
    if (e.button !== 0) return;
    if (textDraft) commitTextDraft();
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    const [x, y] = toPixel(shot, { x: e.clientX, y: e.clientY });
    setDrag({ kind, x, y, from: rect, moved: false });
    setError("");
    if (kind === "new") void Screenshot.claim();
  };

  const startAnnotate = (e: PointerEvent) => {
    if (e.button === 2) {
      startDrag(e, "move");
      return;
    }
    if (e.button !== 0 || !rect) return;
    if (!tool || spacePan) {
      startDrag(e, "move");
      return;
    }
    e.stopPropagation();
    const [x, y] = toPixel(shot, { x: e.clientX, y: e.clientY });

    if (tool === "text") {
      if (textDraft) commitTextDraft();
      setTextDraft({ x, y, value: "" });
      return;
    }
    if (tool === "step") {
      if (textDraft) commitTextDraft();
      commitAnnotation({
        id: nextAnnotationId(),
        tool: "step",
        x,
        y,
        num: nextStep,
        color: style.color,
        width: style.width,
      });
      return;
    }

    if (textDraft) commitTextDraft();
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    const id = nextAnnotationId();
    switch (tool) {
      case "rect":
        setDraft({ id, tool: "rect", x1: x, y1: y, x2: x, y2: y, color: style.color, width: style.width, filled: style.filled, rounded: style.rounded });
        break;
      case "ellipse":
        setDraft({ id, tool: "ellipse", x1: x, y1: y, x2: x, y2: y, color: style.color, width: style.width, filled: style.filled });
        break;
      case "arrow":
        setDraft({ id, tool: "arrow", x1: x, y1: y, x2: x, y2: y, color: style.color, width: style.width, straightLine: style.straightLine });
        break;
      case "pen":
        setDraft({ id, tool: "pen", points: [{ x, y }], color: style.color, width: style.width });
        break;
      case "marker":
        setDraft({ id, tool: "marker", points: [{ x, y }], color: style.color, width: style.width });
        break;
      case "mosaic":
        setDraft({
          id,
          tool: "mosaic",
          mode: style.blurMode,
          shape: style.mosaicShape,
          points: [{ x, y }],
          x1: x,
          y1: y,
          x2: x,
          y2: y,
          width: style.width,
        });
        break;
    }
  };

  const onMove = (e: PointerEvent) => {
    const at = { x: e.clientX, y: e.clientY };
    setCursor(at);
    const [x, y] = toPixel(shot, at);

    if (draft) {
      setDraft((cur) => {
        if (!cur) return null;
        if (cur.tool === "pen" || cur.tool === "marker") {
          return { ...cur, points: appendSmoothPoint(cur.points, { x, y }, 2 * shot.scale) };
        }
        if (cur.tool === "mosaic") {
          if (cur.shape === "brush") {
            return { ...cur, points: appendSmoothPoint(cur.points, { x, y }, 3 * shot.scale) };
          }
          return { ...cur, x2: x, y2: y };
        }
        if (cur.tool === "rect" || cur.tool === "ellipse" || cur.tool === "arrow") {
          // 按住 Shift 锁定正方形 / 正圆 / 45° 整数角箭头
          let tx = x;
          let ty = y;
          if (e.shiftKey) {
            const dx = x - cur.x1;
            const dy = y - cur.y1;
            if (cur.tool === "arrow") {
              const ang = Math.round(Math.atan2(dy, dx) / (Math.PI / 4)) * (Math.PI / 4);
              const d = Math.hypot(dx, dy);
              tx = Math.round(cur.x1 + Math.cos(ang) * d);
              ty = Math.round(cur.y1 + Math.sin(ang) * d);
            } else {
              const side = Math.max(Math.abs(dx), Math.abs(dy));
              tx = cur.x1 + Math.sign(dx || 1) * side;
              ty = cur.y1 + Math.sign(dy || 1) * side;
            }
          }
          return { ...cur, x2: tx, y2: ty };
        }
        return cur;
      });
      return;
    }

    if (!drag) return;
    const [dx, dy] = [x - drag.x, y - drag.y];
    if (!drag.moved) {
      if (Math.abs(dx) + Math.abs(dy) < 4) return;
      setDrag({ ...drag, moved: true });
    }
    if (drag.kind === "new") setRect(span(drag.x, drag.y, x, y, screen));
    else if (drag.from) setRect(drag.kind === "move" ? move(drag.from, dx, dy, screen) : resize(drag.from, drag.kind, dx, dy, screen));
  };

  const onUp = () => {
    if (draft) {
      const done = draft;
      setDraft(null);
      const valid =
        done.tool === "pen" || done.tool === "marker"
          ? done.points.length >= 2
          : done.tool === "mosaic"
            ? done.shape === "brush"
              ? done.points.length >= 1
              : Math.hypot(done.x2 - done.x1, done.y2 - done.y1) >= 4
            : done.tool === "rect" || done.tool === "ellipse" || done.tool === "arrow"
              ? Math.hypot(done.x2 - done.x1, done.y2 - done.y1) >= 4
              : true;
      if (valid) commitAnnotation(done);
      return;
    }
    if (!drag) return;
    setDrag(null);
    if (drag.kind !== "new") return;
    const picked = drag.moved ? rect : (rect ?? shown);
    setRect(picked);
    if (info.instant && (drag.moved || !drag.from)) finish(info.action, picked);
  };

  const showGuides = cursor && (!rect || drag?.kind === "new");
  const showLens = cursor && (!rect || drag) && drag?.kind !== "move" && !draft;
  const pct = (r: Rect) => ({
    left: `${(r.x / screen.w) * 100}%`,
    top: `${(r.y / screen.h) * 100}%`,
    width: `${(r.w / screen.w) * 100}%`,
    height: `${(r.h / screen.h) * 100}%`,
  });

  const selectClass = [
    "cp-select",
    rect ? "is-picked" : "is-hover-snap",
    drag ? "is-dragging" : "",
    tool && !spacePan ? `is-drawing is-tool-${tool}` : "",
    spacePan ? "is-panning" : "",
    flash ? "is-flash" : "",
  ]
    .filter(Boolean)
    .join(" ");

  const textPos =
    textDraft && rect
      ? {
          left: `${((textDraft.x - rect.x) / rect.w) * 100}%`,
          top: `${((textDraft.y - rect.y) / rect.h) * 100}%`,
        }
      : null;

  return (
    <div
      class="cp-root"
      onPointerDown={(e) => startDrag(e, "new")}
      onPointerMove={onMove}
      onPointerUp={onUp}
      onPointerCancel={() => {
        setDrag(null);
        setDraft(null);
      }}
      onPointerLeave={() => !drag && !draft && setCursor(null)}
    >
      <Picture image={shot.image} />

      {/* 全屏精密对齐辅助十字线（悬停选窗与新建框选时浮现） */}
      {showGuides && (
        <>
          <div class="cp-guide-x" style={{ transform: `translate3d(0, ${cursor.y}px, 0)` }} />
          <div class="cp-guide-y" style={{ transform: `translate3d(${cursor.x}px, 0, 0)` }} />
        </>
      )}

      {shown ? (
        <div
          class={selectClass}
          style={pct(shown)}
          onPointerDown={rect ? startAnnotate : undefined}
          onDblClick={() => {
            if (!tool && rect) finish(info.action, rect);
          }}
        >
          {/* 标注实时高分画布 */}
          {rect && <canvas ref={drawCanvas} class="cp-draw-layer" />}

          {/* 三分线构图参考网（拖拽或调整尺寸时柔顺显现） */}
          <div class="cp-thirds" aria-hidden="true">
            <i class="is-v1" />
            <i class="is-v2" />
            <i class="is-h1" />
            <i class="is-h2" />
          </div>

          {/* 四角精密 L 形取景卡口 */}
          <span class="cp-corner is-tl" aria-hidden="true" />
          <span class="cp-corner is-tr" aria-hidden="true" />
          <span class="cp-corner is-bl" aria-hidden="true" />
          <span class="cp-corner is-br" aria-hidden="true" />

          {/* 内联文字标注输入框 */}
          {textDraft && textPos && (
            <textarea
              ref={textInput}
              class={`cp-text-input${style.textBg ? " is-bg" : ""}`}
              style={{
                left: textPos.left,
                top: textPos.top,
                color: style.textBg ? contrastInk(style.color) : style.color,
                background: style.textBg ? style.color : "transparent",
                fontSize: `${Math.round(14 + style.width * 2.2)}px`,
              }}
              value={textDraft.value}
              placeholder="输入标注文字…"
              rows={1}
              onPointerDown={(e) => e.stopPropagation()}
              onInput={(e) => {
                const el = e.currentTarget;
                el.style.height = "auto";
                el.style.height = `${el.scrollHeight}px`;
                setTextDraft((cur) => (cur ? { ...cur, value: el.value } : null));
              }}
              onBlur={commitTextDraft}
            />
          )}

          {/* 八向调节手柄（绘制进行中暂时隐藏免误触） */}
          {rect && !drag?.moved && !draft && handles.map((h) => <i key={h} class={`cp-handle is-${h}`} onPointerDown={(e) => startDrag(e, h)} />)}

          {/* 尺寸浮标：.cp-size 保持纯 W × H 格式以确保精确对齐与测试兼容 */}
          <div class={`cp-badge-row${toPage(shot, shown).y < 36 ? " is-inside" : ""}`}>
            <span class="cp-size">
              {shown.w} × {shown.h}
            </span>
            {ratioTag && <span class="cp-ratio">{ratioTag}</span>}
            {rect && annotations.length > 0 && <span class="cp-ann-count">{annotations.length} 处标注</span>}
          </div>
        </div>
      ) : (
        <div class="cp-mask" />
      )}

      {showLens && <Lens shot={shot} cursor={cursor} format={colorFmt} note={error} />}

      {rect && !drag && !draft && (
        <Toolbar
          shot={shot}
          rect={rect}
          tool={tool}
          style={style}
          canUndo={annotations.length > 0}
          canRedo={redoStack.length > 0}
          nextStep={nextStep}
          error={error}
          onSelectTool={(t) => {
            if (textDraft) commitTextDraft();
            setTool((cur) => (cur === t ? null : t));
          }}
          onStyleChange={(patch) => setStyle((s) => ({ ...s, ...patch }))}
          onResetStep={() => setStepBase(0)}
          onUndo={undo}
          onRedo={redo}
          onAction={(a) => finish(a, rect)}
          onCancel={() => void Screenshot.cancel(info.token)}
        />
      )}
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

const lensCells = { w: 21, h: 13 };
const lensZoom = 9;

function drawLens(ctx: CanvasRenderingContext2D, image: HTMLImageElement, x: number, y: number) {
  const { width, height } = ctx.canvas;
  ctx.imageSmoothingEnabled = false;
  ctx.fillStyle = "#111318";
  ctx.fillRect(0, 0, width, height);
  ctx.drawImage(image, x - (lensCells.w >> 1), y - (lensCells.h >> 1), lensCells.w, lensCells.h, 0, 0, width, height);

  // 极细像素网格线，让逐像素对齐一目了然
  ctx.strokeStyle = "rgba(255, 255, 255, 0.08)";
  ctx.lineWidth = 1;
  ctx.beginPath();
  for (let i = 1; i < lensCells.w; i++) {
    const px = i * lensZoom + 0.5;
    ctx.moveTo(px, 0);
    ctx.lineTo(px, height);
  }
  for (let j = 1; j < lensCells.h; j++) {
    const py = j * lensZoom + 0.5;
    ctx.moveTo(0, py);
    ctx.lineTo(width, py);
  }
  ctx.stroke();
}

const probe = document.createElement("canvas");
probe.width = probe.height = 1;
function rgbAt(image: HTMLImageElement, x: number, y: number): [number, number, number] {
  const ctx = probe.getContext("2d", { willReadFrequently: true })!;
  ctx.drawImage(image, x, y, 1, 1, 0, 0, 1, 1);
  const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data;
  return [r!, g!, b!];
}

/** 放大镜：像素网格、中心十字准星、实时 HEX/RGB/HSL 色值与坐标。 */
function Lens({ shot, cursor, format, note }: { shot: Shot; cursor: { x: number; y: number }; format: ColorFormat; note: string }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [x, y] = toPixel(shot, cursor);
  const [r, g, b] = rgbAt(shot.image, x, y);
  const colorText = formatColor(r, g, b, format);
  const swatchBg = `rgb(${r}, ${g}, ${b})`;

  useLayoutEffect(() => {
    drawLens(canvas.current!.getContext("2d")!, shot.image, x, y);
  }, [shot, x, y]);

  const size = { w: lensCells.w * lensZoom, h: lensCells.h * lensZoom + 64 };
  const pos = placeLens(cursor.x, cursor.y, size, { w: innerWidth, h: innerHeight });
  return (
    <div class="cp-lens" style={{ width: size.w, transform: `translate3d(${pos.x}px, ${pos.y}px, 0)` }}>
      <div class="cp-lens-view">
        <canvas ref={canvas} width={lensCells.w * lensZoom} height={lensCells.h * lensZoom} />
        <i style={{ width: lensZoom, height: lensZoom }} />
      </div>
      <p class="cp-lens-color">
        <span class="cp-swatch" style={{ background: swatchBg }} />
        <span class="cp-color-code">{colorText}</span>
        <em>
          {x}, {y}
        </em>
      </p>
      <p class={`cp-tip${note ? " is-toast" : ""}`}>{note || `C 复制 · Shift ${format.toUpperCase()} · 右键退出`}</p>
    </div>
  );
}

interface ToolbarProps {
  shot: Shot;
  rect: Rect;
  tool: ToolId | null;
  style: ToolStyle;
  canUndo: boolean;
  canRedo: boolean;
  nextStep: number;
  error: string;
  onSelectTool: (t: ToolId) => void;
  onStyleChange: (patch: Partial<ToolStyle>) => void;
  onResetStep: () => void;
  onUndo: () => void;
  onRedo: () => void;
  onAction: (id: string) => void;
  onCancel: () => void;
}

function Toolbar(props: ToolbarProps) {
  const { shot, rect, tool, style, canUndo, canRedo, nextStep, error } = props;
  const bar = useRef<HTMLDivElement>(null);
  const sub = useRef<HTMLDivElement>(null);
  const [barSize, setBarSize] = useState<Size | null>(null);
  const [subSize, setSubSize] = useState<Size | null>(null);

  useLayoutEffect(() => {
    const el = bar.current;
    if (el && (el.offsetWidth !== barSize?.w || el.offsetHeight !== barSize?.h)) {
      setBarSize({ w: el.offsetWidth, h: el.offsetHeight });
    }
    const sel = sub.current;
    if (sel) {
      if (sel.offsetWidth !== subSize?.w || sel.offsetHeight !== subSize?.h) {
        setSubSize({ w: sel.offsetWidth, h: sel.offsetHeight });
      }
    } else if (subSize !== null) {
      setSubSize(null);
    }
  });

  const placement = barSize
    ? placeToolbarPair(toPage(shot, rect), barSize, tool ? (subSize ?? { w: 320, h: 38 }) : null, { w: innerWidth, h: innerHeight })
    : { bar: { x: 0, y: 0 }, sub: null };

  const main = actions.find((a) => a.id === shot.info.action) ?? actions[actions.length - 1]!;
  const secondaryActions = actions.filter((a) => a !== main && a.id !== "ocr-copy");

  return (
    <>
      <div
        ref={bar}
        class="cp-bar"
        style={{ transform: `translate3d(${placement.bar.x}px, ${placement.bar.y}px, 0)`, visibility: barSize ? "visible" : "hidden" }}
        onPointerDown={(e) => e.stopPropagation()}
        onDblClick={(e) => e.stopPropagation()}
      >
        {error && <span class="cp-error">{error}</span>}

        {/* 标注工具组 */}
        <div class="cp-group">
          {tools.map((t) => {
            const Icon = t.icon;
            const active = tool === t.id;
            return (
              <button
                key={t.id}
                type="button"
                class={`is-tool${active ? " is-active" : ""}`}
                title={`${t.label}（${t.key}）`}
                aria-label={t.label}
                aria-pressed={active}
                onClick={() => props.onSelectTool(t.id)}
              >
                <Icon size={15} strokeWidth={active ? 2.2 : 1.9} />
              </button>
            );
          })}
        </div>

        <hr />

        {/* 撤销 / 重做 */}
        <div class="cp-group">
          <button type="button" class="is-icon" title={`撤销（${mod}Z）`} aria-label="撤销" disabled={!canUndo} onClick={props.onUndo}>
            <Undo2 size={15} />
          </button>
          <button type="button" class="is-icon" title={`重做（${mac ? "⌘⇧Z" : "Ctrl Y"}）`} aria-label="重做" disabled={!canRedo} onClick={props.onRedo}>
            <Redo2 size={15} />
          </button>
        </div>

        <hr />

        {/* 快捷动作组 */}
        <div class="cp-group">
          {secondaryActions.map((a) => {
            const Icon = a.icon;
            return (
              <button
                key={a.id}
                type="button"
                class={"cls" in a ? a.cls : ""}
                data-action={a.id}
                title={"key" in a && a.key ? `${a.label}（${a.id === "pin" ? "T" : mod + a.key}）` : a.label}
                onClick={() => props.onAction(a.id)}
              >
                <Icon size={15} />
                {a.id === "pin" && <span>{a.label}</span>}
              </button>
            );
          })}
        </div>

        <hr />

        <button type="button" class="is-icon is-cancel" title="取消（Esc）" aria-label="取消" onClick={props.onCancel}>
          <X size={16} />
        </button>

        {/* 主动作按钮固定保持在最后一位 */}
        <button type="button" class="is-main" data-action={main.id} onClick={() => props.onAction(main.id)}>
          <main.icon size={15} strokeWidth={2.2} />
          <span>{main.label}</span>
          <kbd>{mac ? "↩" : "Enter"}</kbd>
        </button>
      </div>

      {/* 二级浮动属性面板：仅在激活标注工具时丝滑滑出 */}
      {tool && placement.sub && (
        <div
          ref={sub}
          class="cp-subbar"
          style={{ transform: `translate3d(${placement.sub.x}px, ${placement.sub.y}px, 0)`, visibility: subSize ? "visible" : "hidden" }}
          onPointerDown={(e) => e.stopPropagation()}
          onDblClick={(e) => e.stopPropagation()}
        >
          {/* 粗细 / 大小档位 */}
          <div class="cp-widths" role="group" aria-label="线宽">
            {STROKE_WIDTHS.map((w, idx) => (
              <button
                key={w}
                type="button"
                class={`cp-wdot${style.width === w ? " is-on" : ""}`}
                title={["细", "标准", "粗", "特粗"][idx]}
                onClick={() => props.onStyleChange({ width: w })}
              >
                <i style={{ width: `${5 + idx * 3}px`, height: `${5 + idx * 3}px` }} />
              </button>
            ))}
          </div>

          {/* 工具专属模式切换 */}
          {tool === "rect" && (
            <>
              <hr />
              <button type="button" class={`cp-pill${style.rounded ? " is-on" : ""}`} onClick={() => props.onStyleChange({ rounded: !style.rounded })}>
                圆角
              </button>
              <button type="button" class={`cp-pill${style.filled ? " is-on" : ""}`} onClick={() => props.onStyleChange({ filled: !style.filled })}>
                填充
              </button>
            </>
          )}
          {tool === "ellipse" && (
            <>
              <hr />
              <button type="button" class={`cp-pill${style.filled ? " is-on" : ""}`} onClick={() => props.onStyleChange({ filled: !style.filled })}>
                填充
              </button>
            </>
          )}
          {tool === "arrow" && (
            <>
              <hr />
              <button type="button" class={`cp-pill${!style.straightLine ? " is-on" : ""}`} onClick={() => props.onStyleChange({ straightLine: false })}>
                箭头
              </button>
              <button type="button" class={`cp-pill${style.straightLine ? " is-on" : ""}`} onClick={() => props.onStyleChange({ straightLine: true })}>
                直线
              </button>
            </>
          )}
          {tool === "mosaic" && (
            <>
              <hr />
              <button type="button" class={`cp-pill${style.blurMode === "mosaic" ? " is-on" : ""}`} onClick={() => props.onStyleChange({ blurMode: "mosaic" })}>
                像素马赛克
              </button>
              <button type="button" class={`cp-pill${style.blurMode === "blur" ? " is-on" : ""}`} onClick={() => props.onStyleChange({ blurMode: "blur" })}>
                高斯模糊
              </button>
              <hr />
              <button type="button" class={`cp-pill${style.mosaicShape === "brush" ? " is-on" : ""}`} onClick={() => props.onStyleChange({ mosaicShape: "brush" })}>
                涂抹
              </button>
              <button type="button" class={`cp-pill${style.mosaicShape === "rect" ? " is-on" : ""}`} onClick={() => props.onStyleChange({ mosaicShape: "rect" })}>
                框选
              </button>
            </>
          )}
          {tool === "text" && (
            <>
              <hr />
              <button type="button" class={`cp-pill${!style.textBg ? " is-on" : ""}`} onClick={() => props.onStyleChange({ textBg: false })}>
                描边字
              </button>
              <button type="button" class={`cp-pill${style.textBg ? " is-on" : ""}`} onClick={() => props.onStyleChange({ textBg: true })}>
                底牌字
              </button>
            </>
          )}
          {tool === "step" && (
            <>
              <hr />
              <span class="cp-step-hint">
                下一标号 <b style={{ background: style.color, color: contrastInk(style.color) }}>{nextStep}</b>
              </span>
            </>
          )}

          {/* 9 色工作室调色盘（马赛克工具不显示颜色） */}
          {tool !== "mosaic" && (
            <>
              <hr />
              <div class="cp-palette" role="group" aria-label="颜色">
                {PALETTE.map((p) => {
                  const on = style.color === p.color;
                  return (
                    <button
                      key={p.color}
                      type="button"
                      class={`cp-color-dot${on ? " is-on" : ""}${p.color === "#FFFFFF" ? " is-white" : ""}`}
                      style={{ background: p.color }}
                      title={p.name}
                      aria-label={p.name}
                      onClick={() => props.onStyleChange({ color: p.color })}
                    >
                      {on && <Check size={10} strokeWidth={3} color={contrastInk(p.color)} />}
                    </button>
                  );
                })}
              </div>
            </>
          )}
        </div>
      )}
    </>
  );
}

void Promise.all([Launcher.info(), Launcher.config()]).then(([info, config]) => {
  applyAppearance(config, info);
  events.configChanged.on((c) => applyAppearance(c, info));
});
render(<App />, document.getElementById("app")!);
