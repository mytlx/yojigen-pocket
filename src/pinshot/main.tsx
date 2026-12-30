import { render } from "preact";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  ArrowUpRight,
  Check,
  Circle,
  Copy,
  FlipHorizontal2,
  Grid3x3,
  Highlighter,
  ListOrdered,
  Maximize2,
  Minimize2,
  MoreHorizontal,
  Pencil,
  Redo2,
  RotateCw,
  Save,
  ScanText,
  Square,
  Type,
  Undo2,
  X,
} from "lucide-preact";
import { Launcher, PinShot, events, type MenuEntry, type PinShotInfo } from "../mygo";
import "../shared/tokens.css";
import "./pinshot.css";
import { applyAppearance } from "../shared/theme";
import { reportPageErrors } from "../shared/errors";
import {
  DEFAULT_STYLE,
  EffectCache,
  IDENTITY_TRANSFORM,
  PALETTE,
  STROKE_WIDTHS,
  appendSmoothPoint,
  contrastInk,
  exportAnnotatedPNG,
  nextAnnotationId,
  nextStepNumber,
  renderAnnotations,
  type Annotation,
  type ImageTransform,
  type ToolId,
  type ToolStyle,
} from "../capture/annotate";

reportPageErrors("pinshot");

const mac = navigator.platform.startsWith("Mac");
const THUMB_SIZE = 72;
const MIN_ZOOM = 0.2;
const MAX_ZOOM = 4.0;

const tools: { id: ToolId; label: string; icon: typeof Square }[] = [
  { id: "rect", label: "矩形", icon: Square },
  { id: "ellipse", label: "椭圆", icon: Circle },
  { id: "arrow", label: "箭头", icon: ArrowUpRight },
  { id: "pen", label: "画笔", icon: Pencil },
  { id: "marker", label: "荧光笔", icon: Highlighter },
  { id: "mosaic", label: "马赛克", icon: Grid3x3 },
  { id: "text", label: "文字", icon: Type },
  { id: "step", label: "序号", icon: ListOrdered },
];

interface SavedBounds {
  x: number;
  y: number;
  w: number;
  h: number;
}

interface TextDraft {
  x: number; // 原生像素坐标
  y: number;
  value: string;
}

/** Snipaste 风格悬浮贴图窗口：支持图片/文字贴图、滚轮缩放、透明调节、旋转翻转、双击缩略图、行内标注、鼠标穿透、OCR 与导出。 */
function App() {
  const [info, setInfo] = useState<PinShotInfo | null>(null);
  const [imgEl, setImgEl] = useState<HTMLImageElement | null>(null);
  const [zoom, setZoom] = useState(1);
  const [opacity, setOpacity] = useState(1);
  const [shadow, setShadow] = useState(true);
  const [allSpaces, setAllSpaces] = useState(true);
  const [clickThrough, setClickThrough] = useState(false);
  const [thumb, setThumb] = useState(false);
  const [transform, setTransform] = useState<ImageTransform>(IDENTITY_TRANSFORM);
  const [hud, setHud] = useState("");
  const [closing, setClosing] = useState(false);

  // 行内标注状态（复用与截图同一套矢量/像素标注引擎）
  const [annotating, setAnnotating] = useState(false);
  const [tool, setTool] = useState<ToolId>("arrow");
  const [style, setStyle] = useState<ToolStyle>(DEFAULT_STYLE);
  const [annotations, setAnnotations] = useState<Annotation[]>([]);
  const [redoStack, setRedoStack] = useState<Annotation[]>([]);
  const [draft, setDraft] = useState<Annotation | null>(null);
  const [textDraft, setTextDraft] = useState<TextDraft | null>(null);

  const stageRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const textInputRef = useRef<HTMLTextAreaElement>(null);
  const effectCache = useRef(new EffectCache());
  const savedBeforeThumb = useRef<SavedBounds | null>(null);
  const hudTimer = useRef<ReturnType<typeof setTimeout>>();

  // 单通道拖拽合并，确保 120fps 零 IPC 堆积
  const dragRef = useRef<{
    pointer: number;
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

  // 单通道缩放窗口尺寸更新
  const boundsBusy = useRef(false);
  const boundsQueued = useRef<SavedBounds | null>(null);

  const flashHud = useCallback((msg: string, ms = 1100) => {
    setHud(msg);
    clearTimeout(hudTimer.current);
    hudTimer.current = setTimeout(() => setHud(""), ms);
  }, []);

  const loadImage = useCallback(async (url: string) => {
    const img = new Image();
    img.crossOrigin = "anonymous";
    img.src = url;
    await img.decode();
    setImgEl(img);
  }, []);

  useEffect(() => {
    void PinShot.info().then(async (meta) => {
      if (!meta) return;
      setInfo(meta);
      setOpacity(meta.opacity);
      setShadow(meta.shadow);
      setAllSpaces(meta.allSpaces);
      setClickThrough(meta.clickThrough);
      if (meta.kind === "image" && meta.url) {
        await loadImage(meta.url);
      }
    });
    const off = events.pinshotState.on((patch) => {
      if (patch.clickThrough !== undefined) {
        setClickThrough(patch.clickThrough);
        flashHud(patch.clickThrough ? "已开启鼠标穿透" : "已恢复鼠标交互");
      }
    });
    return () => off();
  }, [loadImage, flashHud]);

  const applyBounds = useCallback((target: SavedBounds) => {
    const clamped: SavedBounds = {
      x: Math.round(target.x),
      y: Math.round(target.y),
      w: Math.max(48, Math.round(target.w)),
      h: Math.max(48, Math.round(target.h)),
    };
    if (boundsBusy.current) {
      boundsQueued.current = clamped;
      return;
    }
    boundsBusy.current = true;
    const run = (b: SavedBounds) => {
      void PinShot.setBounds(b.x, b.y, b.w, b.h).finally(() => {
        const next = boundsQueued.current;
        boundsQueued.current = null;
        if (next) run(next);
        else boundsBusy.current = false;
      });
    };
    run(clamped);
  }, []);

  // 计算逻辑基准宽高（考虑 Retina 缩放比与 90°/270° 旋转）
  const baseSize = useMemo(() => {
    if (!info) return { w: 240, h: 160 };
    const s = Math.max(1, info.scale || 1);
    const rw = info.kind === "image" ? Math.max(48, Math.round(info.width / s)) : info.width;
    const rh = info.kind === "image" ? Math.max(48, Math.round(info.height / s)) : info.height;
    const swapped = transform.rotate === 90 || transform.rotate === 270;
    return swapped ? { w: rh, h: rw } : { w: rw, h: rh };
  }, [info, transform.rotate]);

  const commitAnnotation = useCallback((a: Annotation) => {
    setAnnotations((prev) => [...prev, a]);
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
      setRedoStack((r) => [...r, prev[prev.length - 1]!]);
      return prev.slice(0, -1);
    });
  }, []);

  const redo = useCallback(() => {
    setRedoStack((prev) => {
      if (prev.length === 0) return prev;
      setAnnotations((a) => [...a, prev[prev.length - 1]!]);
      return prev.slice(0, -1);
    });
  }, []);

  // 渲染贴图图像（含旋转/翻转，确保 90°/270° 旋转时 100% 满幅贴合窗口无黑边）+ 实时标注画布
  useLayoutEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas || !imgEl || !info || info.kind !== "image") return;
    const nw = imgEl.naturalWidth || imgEl.width;
    const nh = imgEl.naturalHeight || imgEl.height;
    const swapped = transform.rotate === 90 || transform.rotate === 270;
    const cw = swapped ? nh : nw;
    const ch = swapped ? nw : nh;
    if (canvas.width !== cw || canvas.height !== ch) {
      canvas.width = cw;
      canvas.height = ch;
    }
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    ctx.clearRect(0, 0, cw, ch);
    ctx.save();
    ctx.translate(cw / 2, ch / 2);
    ctx.rotate((transform.rotate * Math.PI) / 180);
    ctx.scale(transform.flipH ? -1 : 1, transform.flipV ? -1 : 1);
    ctx.drawImage(imgEl, -nw / 2, -nh / 2, nw, nh);
    ctx.restore();
    if (annotations.length > 0 || draft) {
      renderAnnotations(ctx, imgEl, { x: 0, y: 0 }, annotations, draft, Math.max(1, info.scale || 1), effectCache.current);
    }
  }, [imgEl, info, transform, annotations, draft]);

  useEffect(() => {
    if (textDraft) requestAnimationFrame(() => textInputRef.current?.focus());
  }, [textDraft]);

  const buildCurrentPNG = useCallback((): string => {
    if (!imgEl || !info || info.kind !== "image") return "";
    const hasEdits = annotations.length > 0 || transform.rotate !== 0 || transform.flipH || transform.flipV;
    if (!hasEdits) return "";
    return exportAnnotatedPNG(
      imgEl,
      { x: 0, y: 0, w: imgEl.naturalWidth || imgEl.width, h: imgEl.naturalHeight || imgEl.height },
      annotations,
      Math.max(1, info.scale || 1),
      effectCache.current,
      transform,
    );
  }, [imgEl, info, annotations, transform]);

  // 进入标注模式前若已旋转/翻转，先将变换烘焙到原图，确保马赛克/模糊与坐标 1:1 严格对齐。
  const enterAnnotating = useCallback(async () => {
    if (!imgEl || !info || info.kind !== "image") return;
    if (transform.rotate !== 0 || transform.flipH || transform.flipV) {
      const png = exportAnnotatedPNG(
        imgEl,
        { x: 0, y: 0, w: imgEl.naturalWidth || imgEl.width, h: imgEl.naturalHeight || imgEl.height },
        [],
        Math.max(1, info.scale || 1),
        effectCache.current,
        transform,
      );
      try {
        const nextURL = await PinShot.updateImage(png);
        await loadImage(nextURL);
        const swapped = transform.rotate === 90 || transform.rotate === 270;
        setInfo((prev) =>
          prev
            ? {
                ...prev,
                url: nextURL,
                width: swapped ? prev.height : prev.width,
                height: swapped ? prev.width : prev.height,
              }
            : prev,
        );
        setTransform(IDENTITY_TRANSFORM);
      } catch (err) {
        flashHud(err instanceof Error ? err.message : String(err), 2000);
        return;
      }
    }
    setAnnotating(true);
  }, [imgEl, info, transform, loadImage, flashHud]);

  // 烘焙标注到后端原图并退出标注模式
  const finishAnnotating = useCallback(async () => {
    if (textDraft) commitTextDraft();
    if (!imgEl || !info) {
      setAnnotating(false);
      return;
    }
    if (annotations.length > 0 || transform.rotate !== 0 || transform.flipH || transform.flipV) {
      const png = exportAnnotatedPNG(
        imgEl,
        { x: 0, y: 0, w: imgEl.naturalWidth || imgEl.width, h: imgEl.naturalHeight || imgEl.height },
        annotations,
        Math.max(1, info.scale || 1),
        effectCache.current,
        transform,
      );
      try {
        const nextURL = await PinShot.updateImage(png);
        await loadImage(nextURL);
        const swapped = transform.rotate === 90 || transform.rotate === 270;
        setInfo((prev) =>
          prev
            ? {
                ...prev,
                url: nextURL,
                width: swapped ? prev.height : prev.width,
                height: swapped ? prev.width : prev.height,
              }
            : prev,
        );
        setTransform(IDENTITY_TRANSFORM);
        setAnnotations([]);
        setRedoStack([]);
        flashHud("标注已应用");
      } catch (err) {
        flashHud(err instanceof Error ? err.message : String(err), 2000);
      }
    }
    setAnnotating(false);
  }, [textDraft, commitTextDraft, imgEl, info, annotations, transform, loadImage, flashHud]);

  const scaleTo = useCallback(
    async (nextZoom: number) => {
      if (thumb) return;
      const z = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, Math.round(nextZoom * 100) / 100));
      const b = await PinShot.bounds();
      if (!b || b.length < 4) return;
      const [x, y, curW, curH] = b as [number, number, number, number];
      const nextW = Math.max(64, Math.round(baseSize.w * z));
      const nextH = Math.max(48, Math.round(baseSize.h * z));
      const cx = x + curW / 2;
      const cy = y + curH / 2;
      setZoom(z);
      applyBounds({ x: cx - nextW / 2, y: cy - nextH / 2, w: nextW, h: nextH });
      flashHud(`${Math.round(z * 100)}%`);
    },
    [thumb, baseSize.w, baseSize.h, applyBounds, flashHud],
  );

  const rotateCW = useCallback(async () => {
    if (!info || info.kind !== "image" || thumb) return;
    const nextRot = ((transform.rotate + 90) % 360) as ImageTransform["rotate"];
    const b = await PinShot.bounds();
    if (b && b.length >= 4) {
      const [x, y, curW, curH] = b as [number, number, number, number];
      const cx = x + curW / 2;
      const cy = y + curH / 2;
      applyBounds({ x: cx - curH / 2, y: cy - curW / 2, w: curH, h: curW });
    }
    setTransform((t) => ({ ...t, rotate: nextRot }));
    flashHud(`旋转 ${nextRot}°`);
  }, [info, thumb, transform.rotate, applyBounds, flashHud]);

  const flipH = useCallback(() => {
    if (!info || info.kind !== "image") return;
    setTransform((t) => ({ ...t, flipH: !t.flipH }));
    flashHud("水平翻转");
  }, [info, flashHud]);

  const flipV = useCallback(() => {
    if (!info || info.kind !== "image") return;
    setTransform((t) => ({ ...t, flipV: !t.flipV }));
    flashHud("垂直翻转");
  }, [info, flashHud]);

  const toggleThumb = useCallback(async () => {
    if (annotating) return;
    const b = await PinShot.bounds();
    if (!b || b.length < 4) return;
    const [x, y, w, h] = b as [number, number, number, number];
    if (!thumb) {
      savedBeforeThumb.current = { x, y, w, h };
      setThumb(true);
      applyBounds({ x, y, w: THUMB_SIZE, h: THUMB_SIZE });
      flashHud("缩略图");
    } else {
      const prev = savedBeforeThumb.current ?? { x, y, w: baseSize.w, h: baseSize.h };
      setThumb(false);
      applyBounds({ x, y, w: prev.w, h: prev.h });
      flashHud("已恢复");
    }
  }, [annotating, thumb, baseSize.w, baseSize.h, applyBounds, flashHud]);

  const adjustOpacity = useCallback(
    (next: number) => {
      const v = Math.min(1, Math.max(0.15, Math.round(next * 100) / 100));
      setOpacity(v);
      void PinShot.setOpacity(v);
      flashHud(`透明度 ${Math.round(v * 100)}%`);
    },
    [flashHud],
  );

  const toggleShadow = useCallback(() => {
    const next = !shadow;
    setShadow(next);
    void PinShot.setShadow(next);
    flashHud(next ? "阴影与边框：开" : "纯无边框模式");
  }, [shadow, flashHud]);

  const toggleAllSpaces = useCallback(() => {
    const next = !allSpaces;
    setAllSpaces(next);
    void PinShot.setAllSpaces(next);
    flashHud(next ? "跨桌面跟随：开" : "仅当前桌面");
  }, [allSpaces, flashHud]);

  const toggleClickThrough = useCallback(() => {
    const next = !clickThrough;
    setClickThrough(next);
    void PinShot.setClickThrough(next);
  }, [clickThrough]);

  const doCopy = useCallback(() => {
    const png = buildCurrentPNG();
    void PinShot.copy(png).then(
      () => flashHud("已复制"),
      (e: Error) => flashHud(e.message, 2000),
    );
  }, [buildCurrentPNG, flashHud]);

  const doSave = useCallback(() => {
    if (!info || info.kind !== "image") return;
    const png = buildCurrentPNG();
    void PinShot.save(png).then(
      (ok) => ok && flashHud("已保存 PNG"),
      (e: Error) => flashHud(e.message, 2000),
    );
  }, [info, buildCurrentPNG, flashHud]);

  const doOCR = useCallback(() => {
    if (!info || info.kind !== "image") return;
    const png = buildCurrentPNG();
    void PinShot.ocr(png).catch((e: Error) => flashHud(e.message, 2000));
  }, [info, buildCurrentPNG, flashHud]);

  const doClose = useCallback(() => {
    setClosing(true);
    setTimeout(() => void PinShot.close(), 110);
  }, []);

  const nudgeWindow = useCallback(
    async (dx: number, dy: number) => {
      const b = await PinShot.bounds();
      if (!b || b.length < 4) return;
      const [x, y, w, h] = b as [number, number, number, number];
      applyBounds({ x: x + dx, y: y + dy, w, h });
    },
    [applyBounds],
  );

  // 右键原生系统菜单（无惧小窗口裁切）
  const openContextMenu = useCallback(
    (clientX: number, clientY: number) => {
      const isImg = info?.kind === "image";
      const items: { entry: MenuEntry; run?: () => void }[] = [
        { entry: { label: isImg ? "复制图片" : "复制文字", shortcut: "mod+c" }, run: doCopy },
        ...(isImg
          ? [
              { entry: { label: "保存为 PNG…", shortcut: "mod+s" }, run: doSave },
              { entry: { label: "识别文字（OCR）", shortcut: "o" }, run: doOCR },
              { entry: { label: annotating ? "完成标注" : "标注编辑", shortcut: "a" }, run: () => (annotating ? void finishAnnotating() : void enterAnnotating()) },
              { entry: { label: "" } },
              { entry: { label: "恢复 100% 原始尺寸", shortcut: "1" }, run: () => void scaleTo(1) },
              { entry: { label: "顺时针旋转 90°", shortcut: "r" }, run: () => void rotateCW() },
              { entry: { label: "水平翻转", shortcut: "h" }, run: flipH },
              { entry: { label: "垂直翻转", shortcut: "v" }, run: flipV },
            ]
          : []),
        { entry: { label: "" } },
        { entry: { label: thumb ? "从缩略图恢复" : "缩略图模式（双击）" }, run: () => void toggleThumb() },
        { entry: { label: shadow ? "✓ 窗口阴影与边框" : "窗口阴影与边框" }, run: toggleShadow },
        { entry: { label: allSpaces ? "✓ 跨桌面置顶跟随" : "跨桌面置顶跟随" }, run: toggleAllSpaces },
        { entry: { label: clickThrough ? "✓ 鼠标穿透" : "开启鼠标穿透（可在托盘恢复）", shortcut: "x" }, run: toggleClickThrough },
        { entry: { label: "" } },
        { entry: { label: "关闭当前贴图", shortcut: "esc" }, run: doClose },
        { entry: { label: "关闭全部贴图" }, run: () => void PinShot.closeAll() },
      ];
      void Launcher.popupMenu(
        items.map((x) => x.entry),
        Math.round(clientX),
        Math.round(clientY),
      ).then((idx) => {
        if (idx >= 0) items[idx]?.run?.();
      });
    },
    [info?.kind, annotating, thumb, shadow, allSpaces, clickThrough, doCopy, doSave, doOCR, finishAnnotating, scaleTo, rotateCW, flipH, flipV, toggleThumb, toggleShadow, toggleAllSpaces, toggleClickThrough, doClose],
  );

  // 键盘快捷键
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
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
      const ctrl = mac ? e.metaKey : e.ctrlKey;
      const k = e.key.toLowerCase();
      if (e.key === "Escape") {
        e.preventDefault();
        if (annotating) void finishAnnotating();
        else doClose();
        return;
      }
      if (ctrl && k === "w") {
        e.preventDefault();
        doClose();
        return;
      }
      if (ctrl && k === "c") {
        e.preventDefault();
        doCopy();
        return;
      }
      if (ctrl && k === "s") {
        e.preventDefault();
        doSave();
        return;
      }
      if (annotating && ctrl && k === "z") {
        e.preventDefault();
        if (e.shiftKey) redo();
        else undo();
        return;
      }
      if (ctrl || e.altKey || e.metaKey) return;
      if (k === "a" && info?.kind === "image" && !thumb) {
        e.preventDefault();
        if (annotating) void finishAnnotating();
        else void enterAnnotating();
      } else if (k === "r" && !annotating) {
        e.preventDefault();
        void rotateCW();
      } else if (k === "h" && !annotating) {
        e.preventDefault();
        flipH();
      } else if (k === "v" && !annotating) {
        e.preventDefault();
        flipV();
      } else if (k === "o" && !annotating) {
        e.preventDefault();
        doOCR();
      } else if (k === "x" && !annotating) {
        e.preventDefault();
        toggleClickThrough();
      } else if ((k === "1" || k === "0") && !annotating) {
        e.preventDefault();
        void scaleTo(1);
      } else if ((e.key === "=" || e.key === "+") && !annotating) {
        e.preventDefault();
        void scaleTo(zoom + 0.15);
      } else if (e.key === "-" && !annotating) {
        e.preventDefault();
        void scaleTo(zoom - 0.15);
      } else if (e.key === "[" && !annotating) {
        e.preventDefault();
        adjustOpacity(opacity - 0.1);
      } else if (e.key === "]" && !annotating) {
        e.preventDefault();
        adjustOpacity(opacity + 0.1);
      } else if (!annotating && (e.key === "ArrowLeft" || e.key === "ArrowRight" || e.key === "ArrowUp" || e.key === "ArrowDown")) {
        e.preventDefault();
        const step = e.shiftKey ? 10 : 1;
        const dx = e.key === "ArrowLeft" ? -step : e.key === "ArrowRight" ? step : 0;
        const dy = e.key === "ArrowUp" ? -step : e.key === "ArrowDown" ? step : 0;
        void nudgeWindow(dx, dy);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [textDraft, commitTextDraft, annotating, finishAnnotating, doClose, doCopy, doSave, redo, undo, info?.kind, thumb, rotateCW, flipH, flipV, doOCR, toggleClickThrough, scaleTo, zoom, adjustOpacity, opacity, nudgeWindow]);

  // 滚轮缩放 / 透明调节
  const onWheel = (e: WheelEvent) => {
    if (annotating) return;
    e.preventDefault();
    const dir = e.deltaY < 0 ? 1 : -1;
    if (e.metaKey || e.ctrlKey || e.shiftKey) {
      adjustOpacity(opacity + dir * 0.08);
    } else {
      void scaleTo(zoom * (dir > 0 ? 1.1 : 1 / 1.1));
    }
  };

  // 将指针事件转换为源图像素坐标（支持标注）
  const toImgPixel = (e: PointerEvent): [number, number] => {
    const el = canvasRef.current;
    if (!el) return [0, 0];
    const r = el.getBoundingClientRect();
    const x = Math.min(el.width - 1, Math.max(0, Math.round(((e.clientX - r.left) / Math.max(1, r.width)) * el.width)));
    const y = Math.min(el.height - 1, Math.max(0, Math.round(((e.clientY - r.top) / Math.max(1, r.height)) * el.height)));
    return [x, y];
  };

  // 窗口单通道拖拽
  const flushDrag = (d: NonNullable<typeof dragRef.current>) => {
    if (d.inFlight || !d.ready) return;
    if (d.dx === d.lastDx && d.dy === d.lastDy) {
      d.dirty = false;
      return;
    }
    d.inFlight = true;
    d.dirty = false;
    const sx = d.dx;
    const sy = d.dy;
    d.lastDx = sx;
    d.lastDy = sy;
    const step = (d.pending ?? d.ready).then(() => PinShot.dragMove(sx, sy));
    d.pending = step;
    void step.finally(() => {
      d.inFlight = false;
      if (dragRef.current === d && d.dirty) flushDrag(d);
    });
  };

  const onPointerDown = (e: PointerEvent) => {
    if (e.button === 2) return;
    if (e.button !== 0) return;

    if (annotating && info?.kind === "image") {
      e.stopPropagation();
      const [x, y] = toImgPixel(e);
      if (tool === "text") {
        if (textDraft) commitTextDraft();
        setTextDraft({ x, y, value: "" });
        return;
      }
      if (tool === "step") {
        if (textDraft) commitTextDraft();
        commitAnnotation({ id: nextAnnotationId(), tool: "step", x, y, num: nextStepNumber(annotations), color: style.color, width: style.width });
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
          setDraft({ id, tool: "mosaic", mode: style.blurMode, shape: style.mosaicShape, points: [{ x, y }], x1: x, y1: y, x2: x, y2: y, width: style.width });
          break;
      }
      return;
    }

    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    dragRef.current = {
      pointer: e.pointerId,
      x: e.screenX,
      y: e.screenY,
      dx: 0,
      dy: 0,
      lastDx: 0,
      lastDy: 0,
      inFlight: false,
      dirty: false,
    };
  };

  const onPointerMove = (e: PointerEvent) => {
    if (draft && info) {
      const [x, y] = toImgPixel(e);
      const sc = Math.max(1, info.scale || 1);
      setDraft((cur) => {
        if (!cur) return null;
        if (cur.tool === "pen" || cur.tool === "marker") return { ...cur, points: appendSmoothPoint(cur.points, { x, y }, 2 * sc) };
        if (cur.tool === "mosaic") {
          return cur.shape === "brush" ? { ...cur, points: appendSmoothPoint(cur.points, { x, y }, 3 * sc) } : { ...cur, x2: x, y2: y };
        }
        if (cur.tool === "rect" || cur.tool === "ellipse" || cur.tool === "arrow") return { ...cur, x2: x, y2: y };
        return cur;
      });
      return;
    }

    const d = dragRef.current;
    if (!d || d.pointer !== e.pointerId) return;
    const dx = Math.round(e.screenX - d.x);
    const dy = Math.round(e.screenY - d.y);
    if (dx === d.dx && dy === d.dy) return;
    d.dx = dx;
    d.dy = dy;
    d.dirty = true;
    if (!d.ready) {
      if (Math.abs(dx) + Math.abs(dy) < 3) return;
      d.ready = PinShot.dragStart();
      d.pending = d.ready;
    }
    if (!d.inFlight) flushDrag(d);
  };

  const onPointerUp = () => {
    if (draft) {
      const done = draft;
      setDraft(null);
      commitAnnotation(done);
      return;
    }
    dragRef.current = undefined;
  };

  if (!info) return null;
  const isImage = info.kind === "image";
  const compact = thumb || innerWidth < 250 || innerHeight < 110;

  return (
    <div
      ref={stageRef}
      class={`ps-root${shadow ? " has-rim" : ""}${thumb ? " is-thumb" : ""}${annotating ? " is-annotating" : ""}${closing ? " is-closing" : ""}`}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerUp}
      onPointerCancel={onPointerUp}
      onWheel={onWheel}
      onDblClick={() => !annotating && void toggleThumb()}
      onContextMenu={(e) => {
        e.preventDefault();
        openContextMenu(e.clientX, e.clientY);
      }}
    >
      {isImage ? (
        <div class="ps-stage">
          <canvas ref={canvasRef} class={`ps-canvas${thumb ? " is-cover" : ""}`} />
          {annotating && textDraft && canvasRef.current && (
            <textarea
              ref={textInputRef}
              class={`ps-text-input${style.textBg ? " is-bg" : ""}`}
              style={{
                left: `${(textDraft.x / Math.max(1, canvasRef.current.width)) * 100}%`,
                top: `${(textDraft.y / Math.max(1, canvasRef.current.height)) * 100}%`,
                color: style.textBg ? contrastInk(style.color) : style.color,
                background: style.textBg ? style.color : "transparent",
                fontSize: `${Math.round(14 + style.width * 2)}px`,
              }}
              value={textDraft.value}
              placeholder="输入标注…"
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
        </div>
      ) : (
        <div class="ps-note">
          <pre>{info.text}</pre>
        </div>
      )}

      {/* 居中瞬态 HUD 提示（缩放百分比 / 透明度 / 操作反馈） */}
      {hud && <div class="ps-toast">{hud}</div>}

      {/* 悬停液态玻璃微型控制条（未悬停完全隐藏，不遮挡画面） */}
      {!annotating && (
        <div class={`ps-hud${compact ? " is-compact" : ""}`} onPointerDown={(e) => e.stopPropagation()} onDblClick={(e) => e.stopPropagation()}>
          {thumb ? (
            <>
              <button type="button" title="展开原图（双击）" onClick={() => void toggleThumb()}>
                <Maximize2 size={13} />
              </button>
              <button type="button" class="is-close" title="关闭（Esc）" onClick={doClose}>
                <X size={13} />
              </button>
            </>
          ) : (
            <>
              {isImage && !compact && (
                <>
                  <button type="button" title="标注编辑（A）" onClick={() => void enterAnnotating()}>
                    <Pencil size={13} />
                  </button>
                  <button type="button" title="旋转 90°（R）" onClick={() => void rotateCW()}>
                    <RotateCw size={13} />
                  </button>
                  <button type="button" title="水平翻转（H）" onClick={flipH}>
                    <FlipHorizontal2 size={13} />
                  </button>
                  <button type="button" title="识别文字（O）" onClick={doOCR}>
                    <ScanText size={13} />
                  </button>
                  <hr />
                </>
              )}
              <button type="button" title={`复制（${mac ? "⌘C" : "Ctrl+C"}）`} onClick={doCopy}>
                <Copy size={13} />
              </button>
              {isImage && !compact && (
                <button type="button" title={`保存 PNG（${mac ? "⌘S" : "Ctrl+S"}）`} onClick={doSave}>
                  <Save size={13} />
                </button>
              )}
              <button type="button" title="缩略图模式（双击）" onClick={() => void toggleThumb()}>
                <Minimize2 size={13} />
              </button>
              <button
                type="button"
                title="更多选项（右键）"
                onClick={(e) => {
                  const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
                  openContextMenu(r.left, r.top);
                }}
              >
                <MoreHorizontal size={13} />
              </button>
              <hr />
              <button type="button" class="is-close" title="关闭（Esc）" onClick={doClose}>
                <X size={13} />
              </button>
            </>
          )}
        </div>
      )}

      {/* 贴图内联标注工具条 */}
      {annotating && isImage && (
        <div class="ps-annbar" onPointerDown={(e) => e.stopPropagation()} onDblClick={(e) => e.stopPropagation()}>
          <div class="ps-ann-row">
            {tools.map((t) => {
              const Icon = t.icon;
              return (
                <button key={t.id} type="button" class={tool === t.id ? "is-on" : ""} title={t.label} onClick={() => setTool(t.id)}>
                  <Icon size={13} />
                </button>
              );
            })}
            <hr />
            <button type="button" title="撤销" disabled={annotations.length === 0} onClick={undo}>
              <Undo2 size={13} />
            </button>
            <button type="button" title="重做" disabled={redoStack.length === 0} onClick={redo}>
              <Redo2 size={13} />
            </button>
            <button type="button" class="is-done" title="完成并应用标注（Esc）" onClick={() => void finishAnnotating()}>
              <Check size={13} strokeWidth={2.5} />
            </button>
          </div>
          <div class="ps-ann-row is-sub">
            {STROKE_WIDTHS.map((w, i) => (
              <button key={w} type="button" class={`ps-dot-btn${style.width === w ? " is-on" : ""}`} onClick={() => setStyle((s) => ({ ...s, width: w }))}>
                <i style={{ width: `${4 + i * 2.5}px`, height: `${4 + i * 2.5}px` }} />
              </button>
            ))}
            {tool !== "mosaic" && (
              <>
                <hr />
                {PALETTE.slice(0, 7).map((p) => (
                  <button
                    key={p.color}
                    type="button"
                    class={`ps-swatch${style.color === p.color ? " is-on" : ""}`}
                    style={{ background: p.color }}
                    title={p.name}
                    onClick={() => setStyle((s) => ({ ...s, color: p.color }))}
                  />
                ))}
              </>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

void Promise.all([Launcher.info(), Launcher.config()]).then(([info, config]) => {
  applyAppearance(config, info);
  document.documentElement.style.background = "transparent";
  events.configChanged.on((c) => applyAppearance(c, info));
});
render(<App />, document.getElementById("app")!);
