/** 框选与贴图用到的几何及色彩计算。坐标单位为画面像素，左上角是 0,0。 */

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}
export interface Size {
  w: number;
  h: number;
}
export type Handle = "n" | "s" | "e" | "w" | "nw" | "ne" | "sw" | "se";
export const handles: Handle[] = ["nw", "n", "ne", "e", "se", "s", "sw", "w"];

export type ColorFormat = "hex" | "rgb" | "hsl";

const clamp = (v: number, lo: number, hi: number) => Math.min(Math.max(v, lo), hi);

/** 从一个像素拖到另一个像素，两头都算在里面。 */
export function span(x1: number, y1: number, x2: number, y2: number, screen: Size): Rect {
  const l = clamp(Math.min(x1, x2), 0, screen.w - 1);
  const t = clamp(Math.min(y1, y2), 0, screen.h - 1);
  const r = clamp(Math.max(x1, x2), 0, screen.w - 1);
  const b = clamp(Math.max(y1, y2), 0, screen.h - 1);
  return { x: l, y: t, w: r - l + 1, h: b - t + 1 };
}

/** 整块挪动，碰到屏幕边就停。 */
export function move(r: Rect, dx: number, dy: number, screen: Size): Rect {
  return { ...r, x: clamp(r.x + dx, 0, screen.w - r.w), y: clamp(r.y + dy, 0, screen.h - r.h) };
}

/** 拖一条边或一个角。拖过了对面那条边就翻过去。 */
export function resize(r: Rect, handle: Handle, dx: number, dy: number, screen: Size): Rect {
  let [l, t, right, bottom] = [r.x, r.y, r.x + r.w, r.y + r.h];
  if (handle.includes("w")) l = clamp(l + dx, 0, screen.w);
  if (handle.includes("e")) right = clamp(right + dx, 0, screen.w);
  if (handle.includes("n")) t = clamp(t + dy, 0, screen.h);
  if (handle.includes("s")) bottom = clamp(bottom + dy, 0, screen.h);
  if (l > right) [l, right] = [right, l];
  if (t > bottom) [t, bottom] = [bottom, t];
  const x = Math.min(l, screen.w - 1);
  const y = Math.min(t, screen.h - 1);
  return { x, y, w: Math.max(1, right - x), h: Math.max(1, bottom - y) };
}

const arrows: Record<string, [number, number, Handle, Handle]> = {
  ArrowLeft: [-1, 0, "w", "e"],
  ArrowRight: [1, 0, "e", "w"],
  ArrowUp: [0, -1, "n", "s"],
  ArrowDown: [0, 1, "s", "n"],
};

/** 方向键微调一个像素：直接按是挪动，grow 是往那边扩大，shrink 是从对面往那边缩小。不是方向键返回 null。 */
export function nudge(r: Rect, key: string, mode: "move" | "grow" | "shrink", screen: Size): Rect | null {
  const a = arrows[key];
  if (!a) return null;
  const [dx, dy, near, far] = a;
  if (mode === "move") return move(r, dx, dy, screen);
  if (mode === "grow") return resize(r, near, dx, dy, screen);
  return (dx ? r.w : r.h) > 1 ? resize(r, far, dx, dy, screen) : r;
}

export const contains = (r: Rect, x: number, y: number) => x >= r.x && y >= r.y && x < r.x + r.w && y < r.y + r.h;

/** 鼠标下面最前面的那个窗口；没有窗口就是整个屏幕。 */
export function windowAt(windows: Rect[], x: number, y: number, screen: Size): Rect {
  return windows.find((r) => contains(r, x, y)) ?? { x: 0, y: 0, w: screen.w, h: screen.h };
}

/** 工具条放在选区右下角的外面；下面放不下就放上面，都放不下放在选区里面。单位是页面的像素。 */
export function placeToolbar(r: Rect, bar: Size, screen: Size, gap = 8): { x: number; y: number } {
  const x = clamp(r.x + r.w - bar.w, gap, Math.max(gap, screen.w - bar.w - gap));
  const below = r.y + r.h + gap;
  if (below + bar.h <= screen.h) return { x, y: below };
  const above = r.y - gap - bar.h;
  if (above >= 0) return { x, y: above };
  return { x, y: Math.max(gap, Math.min(r.y + r.h, screen.h) - bar.h - gap) };
}

/** 计算主工具条与二级属性栏的组合位置，确保两者都不超出屏幕边界且紧贴不遮挡。 */
export function placeToolbarPair(
  r: Rect,
  bar: Size,
  sub: Size | null,
  screen: Size,
  gap = 10,
  subGap = 7,
): { bar: { x: number; y: number }; sub: { x: number; y: number } | null } {
  const totalH = sub ? bar.h + subGap + sub.h : bar.h;
  const barX = clamp(r.x + r.w - bar.w, gap, Math.max(gap, screen.w - bar.w - gap));
  const below = r.y + r.h + gap;
  if (below + totalH <= screen.h) {
    const subPos = sub
      ? { x: clamp(barX, gap, Math.max(gap, screen.w - sub.w - gap)), y: below + bar.h + subGap }
      : null;
    return { bar: { x: barX, y: below }, sub: subPos };
  }
  const above = r.y - gap - bar.h;
  if (above - (sub ? subGap + sub.h : 0) >= gap) {
    const subPos = sub
      ? { x: clamp(barX, gap, Math.max(gap, screen.w - sub.w - gap)), y: above - subGap - sub.h }
      : null;
    return { bar: { x: barX, y: above }, sub: subPos };
  }
  const insideY = Math.max(gap, Math.min(r.y + r.h, screen.h) - bar.h - gap);
  const subPos = sub
    ? {
        x: clamp(barX, gap, Math.max(gap, screen.w - sub.w - gap)),
        y: insideY - subGap - sub.h >= gap ? insideY - subGap - sub.h : Math.min(screen.h - sub.h - gap, insideY + bar.h + subGap),
      }
    : null;
  return { bar: { x: barX, y: insideY }, sub: subPos };
}

/** 放大镜跟着鼠标，放在右下方，碰到屏幕边就换到另一侧。 */
export function placeLens(x: number, y: number, lens: Size, screen: Size, gap = 18): { x: number; y: number } {
  return {
    x: x + gap + lens.w <= screen.w ? x + gap : Math.max(0, x - gap - lens.w),
    y: y + gap + lens.h <= screen.h ? y + gap : Math.max(0, y - gap - lens.h),
  };
}

export const hex = (r: number, g: number, b: number) =>
  "#" + [r, g, b].map((v) => v.toString(16).padStart(2, "0")).join("").toUpperCase();

export const rgbStr = (r: number, g: number, b: number) => `rgb(${r}, ${g}, ${b})`;

export function hslStr(r: number, g: number, b: number): string {
  const rn = r / 255;
  const gn = g / 255;
  const bn = b / 255;
  const max = Math.max(rn, gn, bn);
  const min = Math.min(rn, gn, bn);
  const d = max - min;
  const l = (max + min) / 2;
  let h = 0;
  let s = 0;
  if (d > 0) {
    s = d / (1 - Math.abs(2 * l - 1));
    switch (max) {
      case rn:
        h = ((gn - bn) / d + (gn < bn ? 6 : 0)) * 60;
        break;
      case gn:
        h = ((bn - rn) / d + 2) * 60;
        break;
      default:
        h = ((rn - gn) / d + 4) * 60;
        break;
    }
  }
  return `hsl(${Math.round(h)}, ${Math.round(s * 100)}%, ${Math.round(l * 100)}%)`;
}

export function formatColor(r: number, g: number, b: number, format: ColorFormat): string {
  if (format === "rgb") return rgbStr(r, g, b);
  if (format === "hsl") return hslStr(r, g, b);
  return hex(r, g, b);
}

export function nextColorFormat(format: ColorFormat): ColorFormat {
  if (format === "hex") return "rgb";
  if (format === "rgb") return "hsl";
  return "hex";
}

/** 识别常见设计比例标签，用于在尺寸角标旁轻量提示。 */
export function aspectRatioLabel(w: number, h: number): string {
  if (w < 8 || h < 8) return "";
  const ratio = w / h;
  const common: [number, string][] = [
    [1, "1:1"],
    [16 / 9, "16:9"],
    [9 / 16, "9:16"],
    [16 / 10, "16:10"],
    [4 / 3, "4:3"],
    [3 / 4, "3:4"],
    [3 / 2, "3:2"],
    [2 / 3, "2:3"],
    [21 / 9, "21:9"],
  ];
  for (const [target, label] of common) {
    if (Math.abs(ratio - target) / target <= 0.015) return label;
  }
  return "";
}
