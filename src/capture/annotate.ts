/**
 * Snipaste 级矢量与像素级标注渲染引擎（被截图框选与屏幕贴图共用）。
 * 所有坐标均以「源图原生像素」保存，确保 Retina 导出锐利且调整选区时标注锚点不漂移。
 */

import type { Rect } from "./geometry";

export type ToolId = "rect" | "ellipse" | "arrow" | "pen" | "marker" | "mosaic" | "text" | "step";

export interface Point {
  x: number;
  y: number;
}

export interface ToolStyle {
  color: string;
  width: number; // 逻辑粗细（渲染时乘以画面比例）
  filled: boolean;
  rounded: boolean;
  straightLine: boolean;
  blurMode: "mosaic" | "blur";
  mosaicShape: "brush" | "rect";
  textBg: boolean;
}

export const PALETTE = [
  { color: "#FF3B30", name: "朱砂红" },
  { color: "#FF9500", name: "琥珀橙" },
  { color: "#FFCC00", name: "柠檬黄" },
  { color: "#34C759", name: "翡翠绿" },
  { color: "#00C7BE", name: "青碧" },
  { color: "#007AFF", name: "深空蓝" },
  { color: "#AF52DE", name: "魅影紫" },
  { color: "#FFFFFF", name: "纯白" },
  { color: "#1C1C1E", name: "曜石黑" },
] as const;

export const STROKE_WIDTHS = [2, 4, 7, 11] as const;

export const DEFAULT_STYLE: ToolStyle = {
  color: "#FF3B30",
  width: 4,
  filled: false,
  rounded: true,
  straightLine: false,
  blurMode: "mosaic",
  mosaicShape: "brush",
  textBg: false,
};

export type Annotation =
  | { id: string; tool: "rect"; x1: number; y1: number; x2: number; y2: number; color: string; width: number; filled: boolean; rounded: boolean }
  | { id: string; tool: "ellipse"; x1: number; y1: number; x2: number; y2: number; color: string; width: number; filled: boolean }
  | { id: string; tool: "arrow"; x1: number; y1: number; x2: number; y2: number; color: string; width: number; straightLine: boolean }
  | { id: string; tool: "pen"; points: Point[]; color: string; width: number }
  | { id: string; tool: "marker"; points: Point[]; color: string; width: number }
  | { id: string; tool: "mosaic"; mode: "mosaic" | "blur"; shape: "brush" | "rect"; points: Point[]; x1: number; y1: number; x2: number; y2: number; width: number }
  | { id: string; tool: "text"; x: number; y: number; text: string; color: string; width: number; textBg: boolean }
  | { id: string; tool: "step"; x: number; y: number; num: number; color: string; width: number };

export interface ImageTransform {
  rotate: 0 | 90 | 180 | 270;
  flipH: boolean;
  flipV: boolean;
}

export const IDENTITY_TRANSFORM: ImageTransform = { rotate: 0, flipH: false, flipV: false };

let seq = 0;
export function nextAnnotationId(): string {
  return `a${++seq}`;
}

/** 计算下一个序号徽章编号（永远是当前列表最大序号 + 1，撤销后自动回退）。 */
export function nextStepNumber(list: Annotation[]): number {
  let max = 0;
  for (const a of list) {
    if (a.tool === "step" && a.num > max) max = a.num;
  }
  return max + 1;
}

/** 采样点距离过滤，减少冗余轨迹点让贝塞尔曲线更顺滑、历史栈更轻。 */
export function appendSmoothPoint(points: Point[], p: Point, minDist = 2.5): Point[] {
  const last = points[points.length - 1];
  if (last && Math.hypot(p.x - last.x, p.y - last.y) < minDist) return points;
  return [...points, p];
}

/** 判断颜色偏亮还是偏暗，用于给徽章/文字背景选最高对比度前景色。 */
export function contrastInk(hexColor: string): string {
  const m = /^#?([0-9a-f]{6})$/i.exec(hexColor);
  if (!m) return "#FFFFFF";
  const n = parseInt(m[1]!, 16);
  const r = (n >> 16) & 255;
  const g = (n >> 8) & 255;
  const b = n & 255;
  const lum = 0.299 * r + 0.587 * g + 0.114 * b;
  return lum > 186 ? "#181A20" : "#FFFFFF";
}

/** 离屏像素化 / 高斯模糊缓存，确保马赛克涂抹与缩放全程 120fps 零卡顿。 */
export class EffectCache {
  private source: HTMLImageElement | null = null;
  private mosaics = new Map<number, HTMLCanvasElement>();
  private blurs = new Map<number, HTMLCanvasElement>();

  private resetIfChanged(source: HTMLImageElement) {
    if (this.source !== source) {
      this.source = source;
      this.mosaics.clear();
      this.blurs.clear();
    }
  }

  getMosaic(source: HTMLImageElement, blockSize: number): HTMLCanvasElement {
    this.resetIfChanged(source);
    const bs = Math.max(6, Math.round(blockSize));
    const hit = this.mosaics.get(bs);
    if (hit) return hit;

    const w = source.naturalWidth || source.width;
    const h = source.naturalHeight || source.height;
    const sw = Math.max(1, Math.ceil(w / bs));
    const sh = Math.max(1, Math.ceil(h / bs));

    const tiny = document.createElement("canvas");
    tiny.width = sw;
    tiny.height = sh;
    const tctx = tiny.getContext("2d")!;
    tctx.imageSmoothingEnabled = true;
    tctx.drawImage(source, 0, 0, sw, sh);

    const out = document.createElement("canvas");
    out.width = w;
    out.height = h;
    const octx = out.getContext("2d")!;
    octx.imageSmoothingEnabled = false;
    octx.drawImage(tiny, 0, 0, sw, sh, 0, 0, w, h);

    if (this.mosaics.size >= 4) this.mosaics.clear();
    this.mosaics.set(bs, out);
    return out;
  }

  getBlur(source: HTMLImageElement, radius: number): HTMLCanvasElement {
    this.resetIfChanged(source);
    const rad = Math.max(6, Math.round(radius));
    const hit = this.blurs.get(rad);
    if (hit) return hit;

    const w = source.naturalWidth || source.width;
    const h = source.naturalHeight || source.height;
    // 用半分辨率模糊再放大回原尺寸：在 5K Retina 屏幕上快 4 倍且观感更柔顺无硬边。
    const scale = w > 1600 || h > 1600 ? 0.5 : 1;
    const bw = Math.max(1, Math.round(w * scale));
    const bh = Math.max(1, Math.round(h * scale));

    const tmp = document.createElement("canvas");
    tmp.width = bw;
    tmp.height = bh;
    const tctx = tmp.getContext("2d")!;
    tctx.filter = `blur(${Math.max(4, Math.round(rad * scale))}px)`;
    tctx.drawImage(source, 0, 0, bw, bh);

    const out = document.createElement("canvas");
    out.width = w;
    out.height = h;
    const octx = out.getContext("2d")!;
    octx.imageSmoothingEnabled = true;
    octx.drawImage(tmp, 0, 0, bw, bh, 0, 0, w, h);

    if (this.blurs.size >= 4) this.blurs.clear();
    this.blurs.set(rad, out);
    return out;
  }
}

/**
 * 将标注列表绘制到画布上。
 * - origin: 裁剪区在源图中的原生像素原点（截图界面为 rect.x, rect.y；贴图窗口为 0, 0）
 * - scale: 源图原生像素 / 逻辑 CSS 像素（Retina 为 2）
 */
export function renderAnnotations(
  ctx: CanvasRenderingContext2D,
  source: HTMLImageElement,
  origin: Point,
  annotations: Annotation[],
  draft: Annotation | null,
  scale: number,
  cache: EffectCache,
) {
  const all = draft ? [...annotations, draft] : annotations;
  if (all.length === 0) return;

  ctx.save();
  ctx.translate(-origin.x, -origin.y);
  for (const a of all) {
    drawAnnotation(ctx, source, a, scale, cache);
  }
  ctx.restore();
}

function drawAnnotation(ctx: CanvasRenderingContext2D, source: HTMLImageElement, a: Annotation, scale: number, cache: EffectCache) {
  const s = Math.max(1, scale);
  switch (a.tool) {
    case "mosaic":
      drawMosaicOrBlur(ctx, source, a, s, cache);
      return;
    case "rect": {
      const x = Math.min(a.x1, a.x2);
      const y = Math.min(a.y1, a.y2);
      const w = Math.abs(a.x2 - a.x1);
      const h = Math.abs(a.y2 - a.y1);
      if (w < 1 && h < 1) return;
      const lw = a.width * s;
      const r = a.rounded ? Math.min(8 * s, w / 4, h / 4) : 0;
      ctx.save();
      ctx.beginPath();
      if (r > 0) roundRectPath(ctx, x, y, w, h, r);
      else ctx.rect(x, y, w, h);
      if (a.filled) {
        ctx.fillStyle = a.color;
        ctx.globalAlpha = 0.24;
        ctx.fill();
        ctx.globalAlpha = 1;
      }
      ctx.shadowColor = "rgba(0,0,0,0.22)";
      ctx.shadowBlur = 4 * s;
      ctx.shadowOffsetY = 1 * s;
      ctx.strokeStyle = a.color;
      ctx.lineWidth = lw;
      ctx.lineJoin = "round";
      ctx.stroke();
      ctx.restore();
      return;
    }
    case "ellipse": {
      const cx = (a.x1 + a.x2) / 2;
      const cy = (a.y1 + a.y2) / 2;
      const rx = Math.abs(a.x2 - a.x1) / 2;
      const ry = Math.abs(a.y2 - a.y1) / 2;
      if (rx < 1 && ry < 1) return;
      ctx.save();
      ctx.beginPath();
      ctx.ellipse(cx, cy, rx, ry, 0, 0, Math.PI * 2);
      if (a.filled) {
        ctx.fillStyle = a.color;
        ctx.globalAlpha = 0.24;
        ctx.fill();
        ctx.globalAlpha = 1;
      }
      ctx.shadowColor = "rgba(0,0,0,0.22)";
      ctx.shadowBlur = 4 * s;
      ctx.shadowOffsetY = 1 * s;
      ctx.strokeStyle = a.color;
      ctx.lineWidth = a.width * s;
      ctx.stroke();
      ctx.restore();
      return;
    }
    case "arrow": {
      const dx = a.x2 - a.x1;
      const dy = a.y2 - a.y1;
      const len = Math.hypot(dx, dy);
      if (len < 2) return;
      ctx.save();
      ctx.shadowColor = "rgba(0,0,0,0.28)";
      ctx.shadowBlur = 5 * s;
      ctx.shadowOffsetY = 1.5 * s;
      if (a.straightLine) {
        ctx.beginPath();
        ctx.moveTo(a.x1, a.y1);
        ctx.lineTo(a.x2, a.y2);
        ctx.strokeStyle = a.color;
        ctx.lineWidth = a.width * s;
        ctx.lineCap = "round";
        ctx.stroke();
      } else {
        drawSnipasteArrow(ctx, a.x1, a.y1, a.x2, a.y2, a.width * s, a.color);
      }
      ctx.restore();
      return;
    }
    case "pen": {
      if (a.points.length < 2) return;
      ctx.save();
      traceSmoothCurve(ctx, a.points);
      ctx.strokeStyle = a.color;
      ctx.lineWidth = a.width * s;
      ctx.lineCap = "round";
      ctx.lineJoin = "round";
      ctx.stroke();
      ctx.restore();
      return;
    }
    case "marker": {
      if (a.points.length < 2) return;
      ctx.save();
      traceSmoothCurve(ctx, a.points);
      ctx.strokeStyle = a.color;
      ctx.globalAlpha = 0.38;
      ctx.lineWidth = Math.max(14, a.width * 3.4) * s;
      ctx.lineCap = "round";
      ctx.lineJoin = "round";
      ctx.stroke();
      ctx.restore();
      return;
    }
    case "step": {
      const r = (11 + a.width * 0.9) * s;
      ctx.save();
      ctx.shadowColor = "rgba(0,0,0,0.34)";
      ctx.shadowBlur = 8 * s;
      ctx.shadowOffsetY = 2 * s;
      ctx.beginPath();
      ctx.arc(a.x, a.y, r, 0, Math.PI * 2);
      ctx.fillStyle = a.color;
      ctx.fill();
      ctx.shadowColor = "transparent";
      ctx.lineWidth = 2 * s;
      ctx.strokeStyle = "#FFFFFF";
      ctx.stroke();

      ctx.fillStyle = contrastInk(a.color);
      ctx.font = `700 ${Math.round(r * 1.16)}px -apple-system, BlinkMacSystemFont, "SF Pro Display", "Segoe UI", sans-serif`;
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      ctx.fillText(String(a.num), a.x, a.y + 0.8 * s);
      ctx.restore();
      return;
    }
    case "text": {
      const lines = a.text.split("\n");
      if (lines.every((l) => !l)) return;
      const fontSize = Math.round((14 + a.width * 2.2) * s);
      const lineHeight = Math.round(fontSize * 1.32);
      ctx.save();
      ctx.font = `600 ${fontSize}px -apple-system, BlinkMacSystemFont, "PingFang SC", "SF Pro Text", "Microsoft YaHei", sans-serif`;
      ctx.textBaseline = "top";
      ctx.textAlign = "left";
      let maxW = 0;
      for (const l of lines) maxW = Math.max(maxW, ctx.measureText(l).width);
      const totalH = lines.length * lineHeight;
      if (a.textBg) {
        const padX = 10 * s;
        const padY = 6 * s;
        ctx.shadowColor = "rgba(0,0,0,0.28)";
        ctx.shadowBlur = 10 * s;
        ctx.shadowOffsetY = 2 * s;
        ctx.fillStyle = a.color;
        ctx.beginPath();
        roundRectPath(ctx, a.x - padX, a.y - padY, maxW + padX * 2, totalH + padY * 2, 7 * s);
        ctx.fill();
        ctx.shadowColor = "transparent";
        ctx.fillStyle = contrastInk(a.color);
        lines.forEach((l, i) => ctx.fillText(l, a.x, a.y + i * lineHeight));
      } else {
        ctx.lineWidth = Math.max(2.5, fontSize * 0.14);
        ctx.lineJoin = "round";
        ctx.strokeStyle = contrastInk(a.color) === "#FFFFFF" ? "rgba(0,0,0,0.68)" : "rgba(255,255,255,0.86)";
        ctx.shadowColor = "rgba(0,0,0,0.28)";
        ctx.shadowBlur = 6 * s;
        ctx.shadowOffsetY = 1.5 * s;
        lines.forEach((l, i) => {
          ctx.strokeText(l, a.x, a.y + i * lineHeight);
          ctx.fillStyle = a.color;
          ctx.fillText(l, a.x, a.y + i * lineHeight);
        });
      }
      ctx.restore();
      return;
    }
  }
}

/**
 * 绘制 Snipaste 经典楔形实心箭头：尾部细圆、向箭颈渐粗、双翼微微内收，视觉凌厉高级。
 */
function drawSnipasteArrow(ctx: CanvasRenderingContext2D, x1: number, y1: number, x2: number, y2: number, strokePx: number, color: string) {
  const dx = x2 - x1;
  const dy = y2 - y1;
  const len = Math.hypot(dx, dy);
  if (len < 1) return;

  const ux = dx / len;
  const uy = dy / len;
  const nx = -uy;
  const ny = ux;

  const headLen = Math.min(len * 0.45, Math.max(strokePx * 3.8, 16));
  const headHalfW = headLen * 0.42;
  const neckHalfW = Math.max(strokePx * 0.48, 2);
  const tailHalfW = Math.max(strokePx * 0.16, 0.9);

  // 箭翼略微后掠，视觉更锐利
  const baseDist = len - headLen * 0.82;
  const wingDist = len - headLen;

  const bx = x1 + ux * baseDist;
  const by = y1 + uy * baseDist;
  const wx = x1 + ux * wingDist;
  const wy = y1 + uy * wingDist;

  ctx.beginPath();
  ctx.moveTo(x1 + nx * tailHalfW, y1 + ny * tailHalfW);
  ctx.lineTo(bx + nx * neckHalfW, by + ny * neckHalfW);
  ctx.lineTo(wx + nx * headHalfW, wy + ny * headHalfW);
  ctx.lineTo(x2, y2);
  ctx.lineTo(wx - nx * headHalfW, wy - ny * headHalfW);
  ctx.lineTo(bx - nx * neckHalfW, by - ny * neckHalfW);
  ctx.lineTo(x1 - nx * tailHalfW, y1 - ny * tailHalfW);
  ctx.closePath();

  ctx.fillStyle = color;
  ctx.fill();
}

function drawMosaicOrBlur(
  ctx: CanvasRenderingContext2D,
  source: HTMLImageElement,
  a: Extract<Annotation, { tool: "mosaic" }>,
  scale: number,
  cache: EffectCache,
) {
  const blockSize = Math.max(8, (a.width * 2.1 + 4) * scale);
  const effectCanvas = a.mode === "blur" ? cache.getBlur(source, blockSize * 0.9) : cache.getMosaic(source, blockSize);

  if (a.shape === "rect") {
    const x = Math.min(a.x1, a.x2);
    const y = Math.min(a.y1, a.y2);
    const w = Math.abs(a.x2 - a.x1);
    const h = Math.abs(a.y2 - a.y1);
    if (w < 2 || h < 2) return;
    ctx.save();
    ctx.beginPath();
    ctx.rect(x, y, w, h);
    ctx.clip();
    ctx.imageSmoothingEnabled = a.mode === "blur";
    ctx.drawImage(effectCanvas, 0, 0);
    ctx.restore();
    return;
  }

  if (a.points.length < 1) return;
  const brushW = Math.max(16, (a.width * 3.8 + 8) * scale);
  ctx.save();
  // 在当前画布使用 pattern 填充路径：直接把整张模糊/马赛克画布作为图案对齐源图原点，零额外离屏内存！
  const pat = ctx.createPattern(effectCanvas, "no-repeat");
  if (pat) {
    ctx.strokeStyle = pat;
    ctx.fillStyle = pat;
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    ctx.lineWidth = brushW;
    if (a.points.length === 1) {
      ctx.beginPath();
      ctx.arc(a.points[0]!.x, a.points[0]!.y, brushW / 2, 0, Math.PI * 2);
      ctx.fill();
    } else {
      traceSmoothCurve(ctx, a.points);
      ctx.stroke();
    }
  }
  ctx.restore();
}

function traceSmoothCurve(ctx: CanvasRenderingContext2D, points: Point[]) {
  ctx.beginPath();
  ctx.moveTo(points[0]!.x, points[0]!.y);
  if (points.length === 2) {
    ctx.lineTo(points[1]!.x, points[1]!.y);
    return;
  }
  for (let i = 1; i < points.length - 1; i++) {
    const cur = points[i]!;
    const next = points[i + 1]!;
    ctx.quadraticCurveTo(cur.x, cur.y, (cur.x + next.x) / 2, (cur.y + next.y) / 2);
  }
  const last = points[points.length - 1]!;
  ctx.lineTo(last.x, last.y);
}

function roundRectPath(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number) {
  ctx.moveTo(x + r, y);
  ctx.arcTo(x + w, y, x + w, y + h, r);
  ctx.arcTo(x + w, y + h, x, y + h, r);
  ctx.arcTo(x, y + h, x, y, r);
  ctx.arcTo(x, y, x + w, y, r);
  ctx.closePath();
}

/**
 * 将源图裁剪区域 + 全部标注 + 可选旋转/翻转合成为全分辨率 PNG DataURL。
 */
export function exportAnnotatedPNG(
  source: HTMLImageElement,
  crop: Rect,
  annotations: Annotation[],
  scale: number,
  cache: EffectCache,
  transform: ImageTransform = IDENTITY_TRANSFORM,
): string {
  const base = document.createElement("canvas");
  base.width = Math.max(1, Math.round(crop.w));
  base.height = Math.max(1, Math.round(crop.h));
  const bctx = base.getContext("2d")!;
  bctx.drawImage(source, crop.x, crop.y, crop.w, crop.h, 0, 0, base.width, base.height);
  renderAnnotations(bctx, source, { x: crop.x, y: crop.y }, annotations, null, scale, cache);

  const rotated = transform.rotate === 90 || transform.rotate === 270;
  if (transform.rotate === 0 && !transform.flipH && !transform.flipV) {
    return base.toDataURL("image/png");
  }

  const out = document.createElement("canvas");
  out.width = rotated ? base.height : base.width;
  out.height = rotated ? base.width : base.height;
  const octx = out.getContext("2d")!;
  octx.translate(out.width / 2, out.height / 2);
  octx.rotate((transform.rotate * Math.PI) / 180);
  octx.scale(transform.flipH ? -1 : 1, transform.flipV ? -1 : 1);
  octx.drawImage(base, -base.width / 2, -base.height / 2);
  return out.toDataURL("image/png");
}
