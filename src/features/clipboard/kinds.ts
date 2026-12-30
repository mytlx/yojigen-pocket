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

const weekdays = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"];
const dayStart = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate());
const ymd = (d: Date) => `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`;

/** 一天的叫法：今天、昨天，一周内写几月几日和星期，再早写几月几日，不是今年的带上年份。 */
export function dayLabel(time: number, now: Date): string {
  const d = new Date(time);
  const days = Math.round((dayStart(now).getTime() - dayStart(d).getTime()) / 86400000);
  if (days === 0) return "今天";
  if (days === 1) return "昨天";
  const md = `${d.getMonth() + 1}月${d.getDate()}日`;
  if (d.getFullYear() !== now.getFullYear()) return `${d.getFullYear()}年${md}`;
  return days > 0 && days < 7 ? `${md} ${weekdays[d.getDay()]}` : md;
}

/**
 * 分组：
 * - 全部等日常浏览视图严格按时间倒序（收藏留在原本时间位置，不再霸占顶部）；
 * - 仅看「收藏」时平铺展示按时间倒序的收藏条目；
 * - 搜索时将收藏排在最前，便于快速命中备注或长期保存的片段。
 */
export function groupClips(items: ClipView[], now: Date, searching: boolean, favoriteOnly = false): Group[] {
  if (favoriteOnly) {
    return items.length ? [{ key: "favorite", title: "", items: [...items].sort((a, b) => b.time - a.time) }] : [];
  }
  const groups: Group[] = [];
  if (searching) {
    const favorites = items.filter((it) => it.favorite);
    const rest = items.filter((it) => !it.favorite);
    if (favorites.length) groups.push({ key: "favorite", title: "收藏", items: favorites });
    if (rest.length) groups.push({ key: "found", title: favorites.length ? "其他" : "", items: rest });
    return groups;
  }
  const ordered = [...items].sort((a, b) => b.time - a.time);
  const weekAgo = dayStart(now).getTime() - 6 * 86400000;
  for (const it of ordered) {
    const d = new Date(it.time);
    let key: string;
    let title: string;
    if (it.time >= weekAgo) {
      key = `day-${ymd(d)}`;
      title = dayLabel(it.time, now);
    } else {
      key = `month-${d.getFullYear()}-${d.getMonth() + 1}`;
      title = d.getFullYear() === now.getFullYear() ? `${d.getMonth() + 1}月` : `${d.getFullYear()}年${d.getMonth() + 1}月`;
    }
    const last = groups[groups.length - 1];
    if (last?.key === key) last.items.push(it);
    else {
      const same = groups.find((g) => g.key === key);
      if (same) same.items.push(it);
      else groups.push({ key, title, items: [it] });
    }
  }
  return groups;
}

export interface TimeRange {
  since: number;
  until: number;
  /** 显示在搜索框旁边的说明，比如「昨天」「12月5日」「最近 3 天」。 */
  label: string;
  /** 去掉时间以后剩下的搜索词。 */
  rest: string;
}

const cnDigits: Record<string, number> = { 一: 1, 二: 2, 两: 2, 三: 3, 四: 4, 五: 5, 六: 6, 七: 7, 八: 8, 九: 9, 十: 10 };
const num = (s: string) => (/^\d+$/.test(s) ? Number(s) : cnDigits[s] ?? NaN);

/**
 * 从搜索词里认出时间：今天、昨天、前天、本周、上周、本月、上个月、最近 N 天、N 天前，
 * 以及 12月5日、12-5、12/5、2026-12-05、11月 这样的日期。认出来就从搜索词里拿掉，其余照常搜。
 * 认不出返回 null。
 */
export function parseTimeQuery(query: string, now: Date): TimeRange | null {
  const today = dayStart(now);
  const day = 86400000;
  const at = (y: number, m: number, d: number) => new Date(y, m - 1, d).getTime();
  const valid = (y: number, m: number, d: number) => {
    const t = new Date(y, m - 1, d);
    return m >= 1 && m <= 12 && t.getMonth() === m - 1 && t.getDate() === d;
  };
  // 没写年份的日期：今年的；要是比今天还晚，就是去年的。
  const guessYear = (m: number, d: number) => (at(now.getFullYear(), m, d) > today.getTime() ? now.getFullYear() - 1 : now.getFullYear());
  const oneDay = (t: number, label: string) => ({ since: t, until: t + day, label });
  const monday = today.getTime() - ((today.getDay() + 6) % 7) * day;
  const rules: [RegExp, (m: RegExpMatchArray) => Omit<TimeRange, "rest"> | null][] = [
    [/^(今天|今日)$/, () => oneDay(today.getTime(), "今天")],
    [/^(昨天|昨日)$/, () => oneDay(today.getTime() - day, "昨天")],
    [/^前天$/, () => oneDay(today.getTime() - 2 * day, "前天")],
    [/^(本周|这周|这星期|本星期)$/, () => ({ since: monday, until: today.getTime() + day, label: "本周" })],
    [/^(上周|上星期)$/, () => ({ since: monday - 7 * day, until: monday, label: "上周" })],
    [/^(本月|这个月|这月)$/, () => ({ since: at(now.getFullYear(), now.getMonth() + 1, 1), until: today.getTime() + day, label: "本月" })],
    [/^(上个月|上月)$/, () => ({ since: at(now.getFullYear(), now.getMonth(), 1), until: at(now.getFullYear(), now.getMonth() + 1, 1), label: "上个月" })],
    [/^(?:最近|近)?(\d+|[一二两三四五六七八九十])\s*天(?:内|以内)?$/, (m) => {
      const n = num(m[1]!);
      return n >= 1 && n <= 3650 && /内|最近|近/.test(m[0]!) ? { since: today.getTime() - (n - 1) * day, until: today.getTime() + day, label: `最近 ${n} 天` } : null;
    }],
    [/^(\d+|[一二两三四五六七八九十])\s*天前$/, (m) => {
      const n = num(m[1]!);
      return n >= 1 && n <= 3650 ? oneDay(today.getTime() - n * day, dayLabel(today.getTime() - n * day, now)) : null;
    }],
    // 月和日之间只认 - / 月：3.14 这种更可能是要搜的数字。
    [/^(?:(\d{4})[-/.年])?(\d{1,2})[-/月](\d{1,2})[日号]?$/, (m) => {
      const mo = Number(m[2]);
      const d = Number(m[3]);
      const y = m[1] ? Number(m[1]) : guessYear(mo, d);
      return valid(y, mo, d) ? oneDay(at(y, mo, d), dayLabel(at(y, mo, d), now)) : null;
    }],
    [/^(?:(\d{4})[-/.年])?(\d{1,2})月(?:份)?$|^(\d{4})-(\d{1,2})$/, (m) => {
      const y0 = m[1] ?? m[3];
      const mo = Number(m[2] ?? m[4]);
      if (mo < 1 || mo > 12) return null;
      const y = y0 ? Number(y0) : at(now.getFullYear(), mo, 1) > today.getTime() ? now.getFullYear() - 1 : now.getFullYear();
      return { since: at(y, mo, 1), until: at(y, mo + 1, 1), label: y === now.getFullYear() ? `${mo}月` : `${y}年${mo}月` };
    }],
  ];
  const words = query.trim().split(/\s+/).filter(Boolean);
  for (let i = 0; i < words.length; i++) {
    for (const [re, make] of rules) {
      const m = words[i]!.match(re);
      const r = m && make(m);
      if (r) return { ...r, rest: words.filter((_, j) => j !== i).join(" ") };
    }
  }
  return null;
}

/** 快捷键的写法：macOS 用符号（⌘⇧P），Windows 写字（Ctrl+Shift+P）。 */
export function shortcutLabel(shortcut: string, platform: string): string {
  const mac = platform === "darwin";
  const names: Record<string, [string, string]> = {
    mod: ["⌘", "Ctrl"],
    shift: ["⇧", "Shift"],
    alt: ["⌥", "Alt"],
    enter: ["↵", "Enter"],
    backspace: ["⌫", "Backspace"],
  };
  const parts = shortcut.split("+").map((p) => names[p.toLowerCase()]?.[mac ? 0 : 1] ?? p.toUpperCase());
  return parts.join(mac ? "" : "+");
}

/**
 * 图片卡片在网格里占几行。网格一行 63px、行距 10px，普通卡片占两行（136px），图片区 73px 高；
 * 每多一行图片区高 73px。按卡片里图片区约 212px 宽、照比例算要多高，占两到四行：
 * 宽屏截图三行，方图和竖图四行，很扁的长图两行。
 */
export function imageRows(w?: number, h?: number): number {
  if (!w || !h) return 3;
  return Math.min(4, Math.max(2, 1 + Math.round((212 * h) / w / 73)));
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
