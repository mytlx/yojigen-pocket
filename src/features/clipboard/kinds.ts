import type { ClipView } from "../../mygo";

/** 卡片按内容分的样子：同样是文字，链接、颜色、代码各有各的显示。 */
export type Look = "text" | "code" | "link" | "color" | "image" | "files";

export const lookLabels: Record<Look, string> = {
  text: "文字",
  code: "代码",
  link: "链接",
  color: "颜色",
  image: "图片",
  files: "文件",
};

const colorPattern = /^(#(?:[0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})|(?:rgb|hsl)a?\(\s*[\d.]+%?(?:\s*[,\s]\s*[\d.]+%?){2}(?:\s*[,/]\s*[\d.]+%?)?\s*\))$/i;

/** 一段文字是不是一个颜色值（#ff8800、rgb(…)、hsl(…)）。 */
export function colorOf(text: string): string | null {
  const t = text.trim();
  return t.length <= 40 && colorPattern.test(t) ? t : null;
}

/** 一段文字是不是一个网址：只有一行、没有空格，http(s) 开头，或者形如 www.example.com、example.com/…（光是 readme.md 不算）。 */
export function linkOf(text: string): URL | null {
  const t = text.trim();
  if (!t || t.length > 2048 || /\s/.test(t)) return null;
  const withScheme = /^https?:\/\//i.test(t) ? t : (/^www\.[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,}(?:[/?#:]|$)/i.test(t) || /^[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,}(?::\d+)?[/?#]/i.test(t)) ? `https://${t}` : "";
  if (!withScheme) return null;
  try {
    const u = new URL(withScheme);
    return u.hostname.includes(".") || u.hostname === "localhost" ? u : null;
  } catch {
    return null;
  }
}

/** 看起来像代码：多行，并且有缩进，或者到处是括号和分号。 */
export function looksLikeCode(text: string): boolean {
  const lines = text.split("\n").filter((l) => l.trim());
  if (lines.length < 2) return false;
  if (lines.filter((l) => /^(\t| {2,})\S/.test(l)).length >= Math.max(1, lines.length / 4)) return true;
  return lines.filter((l) => /[;{}]\s*$/.test(l)).length >= lines.length / 2;
}

export function lookOf(it: Pick<ClipView, "kind" | "text">): Look {
  if (it.kind === "image") return "image";
  if (it.kind === "files") return "files";
  const text = it.text ?? "";
  if (colorOf(text)) return "color";
  if (linkOf(text)) return "link";
  if (looksLikeCode(text)) return "code";
  return "text";
}

/** 卡片底部的说明：多少字、多大、几个文件。 */
export function metaOf(it: ClipView): string {
  if (it.kind === "image") return [it.w && it.h ? `${it.w} × ${it.h}` : "", it.size].filter(Boolean).join(" · ");
  if (it.kind === "files") return `${it.files?.length ?? 0} 个文件`;
  const lines = it.lines ?? 1;
  return lines > 1 ? `${it.chars ?? 0} 字 · ${lines} 行` : `${it.chars ?? 0} 字`;
}

/** 来源应用的名字：Windows 上去掉 .exe。 */
export const appName = (app?: string) => (app ?? "").replace(/\.exe$/i, "");

export interface Group {
  key: string;
  title: string;
  items: ClipView[];
}

/**
 * 分组：置顶的在最前面，其余按复制的日子分成今天、昨天、七天内、更早。
 * 搜索时按匹配程度排，不按日子分（置顶的仍在前面）。
 */
export function groupClips(items: ClipView[], now: Date, searching: boolean): Group[] {
  const pinned = items.filter((it) => it.pinned);
  const rest = items.filter((it) => !it.pinned);
  const groups: Group[] = [];
  if (pinned.length) groups.push({ key: "pinned", title: "置顶", items: pinned });
  if (searching) {
    if (rest.length) groups.push({ key: "found", title: pinned.length ? "其他" : "", items: rest });
    return groups;
  }
  const day = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const spans: [string, string, number][] = [
    ["today", "今天", day],
    ["yesterday", "昨天", day - 86400000],
    ["week", "七天内", day - 6 * 86400000],
    ["older", "更早", -Infinity],
  ];
  for (const [key, title, since] of spans) {
    const taken = rest.filter((it) => it.time >= since && !groups.some((g) => g.items.includes(it)));
    if (taken.length) groups.push({ key, title, items: taken });
  }
  return groups;
}

type Box = { top: number; bottom: number; left: number; right: number };

/**
 * 卡片网格里按方向键：左右是前一张、后一张；上下找上一行、下一行里横向最近的那张（分组之间也一样）。
 * 返回新的序号，走不动时原样返回。
 */
export function moveInGrid(boxes: Box[], from: number, key: "ArrowUp" | "ArrowDown" | "ArrowLeft" | "ArrowRight"): number {
  if (!boxes.length) return from;
  if (from < 0 || from >= boxes.length) return 0;
  if (key === "ArrowLeft") return Math.max(0, from - 1);
  if (key === "ArrowRight") return Math.min(boxes.length - 1, from + 1);
  const cur = boxes[from]!;
  const down = key === "ArrowDown";
  const center = (b: Box) => (b.left + b.right) / 2;
  const ahead = boxes.map((b, i) => ({ b, i })).filter(({ b }) => (down ? b.top >= cur.bottom - 2 : b.bottom <= cur.top + 2));
  if (!ahead.length) return from;
  // 最近的一行：往下取最上面的，往上取最下面的。
  const edge = down ? Math.min(...ahead.map(({ b }) => b.top)) : Math.max(...ahead.map(({ b }) => b.bottom));
  const row = ahead.filter(({ b }) => Math.abs((down ? b.top : b.bottom) - edge) < 4);
  row.sort((a, b) => Math.abs(center(a.b) - center(cur)) - Math.abs(center(b.b) - center(cur)));
  return row[0]!.i;
}
