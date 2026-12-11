export interface TreeNode {
  path: string;
  name: string;
  isDir: boolean;
  children?: TreeNode[];
}

export const DEFAULT_SIDEBAR_W = 210;
export const MIN_SIDEBAR_W = 150;
export const MAX_SIDEBAR_W = 380;

export const DEFAULT_OUTLINE_W = 180;
export const MIN_OUTLINE_W = 130;
export const MAX_OUTLINE_W = 360;

export const MIN_EDITOR_W = 260;
export const RESIZER_W = 10;

export interface PanelBounds {
  defaultWidth: number;
  minWidth: number;
  maxWidth: number;
}

export const DEFAULT_SIDEBAR_BOUNDS: PanelBounds = {
  defaultWidth: DEFAULT_SIDEBAR_W,
  minWidth: MIN_SIDEBAR_W,
  maxWidth: MAX_SIDEBAR_W,
};

export const DEFAULT_OUTLINE_BOUNDS: PanelBounds = {
  defaultWidth: DEFAULT_OUTLINE_W,
  minWidth: MIN_OUTLINE_W,
  maxWidth: MAX_OUTLINE_W,
};

export const clamp = (n: number, min: number, max: number) => Math.max(min, Math.min(max, Math.round(n)));

/** 校验并归一化侧栏宽度边界（确保 80 <= min <= default <= max <= 900）。 */
export function normalizePanelBounds(input: Partial<PanelBounds> | undefined, fallback: PanelBounds): PanelBounds {
  const num = (v: unknown, fb: number) => (typeof v === "number" && Number.isFinite(v) && v > 0 ? Math.round(v) : fb);
  const rawMin = clamp(num(input?.minWidth, fallback.minWidth), 80, 700);
  const rawMax = clamp(num(input?.maxWidth, fallback.maxWidth), rawMin, 900);
  const rawDef = clamp(num(input?.defaultWidth, fallback.defaultWidth), rawMin, rawMax);
  return { defaultWidth: rawDef, minWidth: rawMin, maxWidth: rawMax };
}

/** 根据容器总宽计算文件栏与大纲栏本次渲染的可用宽度，窄窗口时临时压窄但不改写持久化偏好。 */
export function computePanelWidths(params: {
  containerWidth: number;
  sidebarOpen: boolean;
  outlineOpen: boolean;
  sidebarWidth: number;
  outlineWidth: number;
  sidebarBounds?: PanelBounds;
  outlineBounds?: PanelBounds;
}): { sidebar: number; outline: number } {
  const sb = params.sidebarBounds ? normalizePanelBounds(params.sidebarBounds, DEFAULT_SIDEBAR_BOUNDS) : DEFAULT_SIDEBAR_BOUNDS;
  const ob = params.outlineBounds ? normalizePanelBounds(params.outlineBounds, DEFAULT_OUTLINE_BOUNDS) : DEFAULT_OUTLINE_BOUNDS;
  let side = clamp(params.sidebarWidth || sb.defaultWidth, sb.minWidth, sb.maxWidth);
  let outline = clamp(params.outlineWidth || ob.defaultWidth, ob.minWidth, ob.maxWidth);
  if (params.containerWidth <= 0) return { sidebar: side, outline };

  const resizers = (params.sidebarOpen ? RESIZER_W : 0) + (params.outlineOpen ? RESIZER_W : 0);
  const budget = Math.max(0, params.containerWidth - resizers - MIN_EDITOR_W);
  if (params.sidebarOpen && params.outlineOpen) {
    if (side + outline > budget) {
      const ratio = budget > 0 ? budget / (side + outline) : 0;
      const nextSide = Math.max(Math.min(sb.minWidth, Math.floor(params.containerWidth * 0.32)), Math.floor(side * ratio));
      const nextOutline = Math.max(Math.min(ob.minWidth, Math.floor(params.containerWidth * 0.28)), budget - nextSide);
      side = Math.min(side, nextSide);
      outline = Math.min(outline, nextOutline);
    }
  } else if (params.sidebarOpen) {
    side = Math.min(side, Math.max(Math.min(sb.minWidth, Math.floor(params.containerWidth * 0.4)), budget));
  } else if (params.outlineOpen) {
    outline = Math.min(outline, Math.max(Math.min(ob.minWidth, Math.floor(params.containerWidth * 0.4)), budget));
  }
  return { sidebar: side, outline };
}

/** 拖动单侧分隔条时计算该栏允许的新宽度，保证编辑区至少保留 MIN_EDITOR_W。 */
export function clampDragWidth(params: {
  which: "sidebar" | "outline";
  rawWidth: number;
  containerWidth: number;
  otherWidth: number;
  otherOpen: boolean;
  bounds?: PanelBounds;
}): number {
  const fb = params.which === "sidebar" ? DEFAULT_SIDEBAR_BOUNDS : DEFAULT_OUTLINE_BOUNDS;
  const b = params.bounds ? normalizePanelBounds(params.bounds, fb) : fb;
  let limit = b.maxWidth;
  if (params.containerWidth > 0) {
    const resizers = RESIZER_W + (params.otherOpen ? RESIZER_W : 0);
    const other = params.otherOpen ? params.otherWidth : 0;
    limit = Math.min(b.maxWidth, Math.max(b.minWidth, params.containerWidth - resizers - MIN_EDITOR_W - other));
  }
  return clamp(params.rawWidth, b.minWidth, limit);
}

/** 计算当前文件栏里从上到下可见的条目路径，供 Shift 范围选择使用。 */
export function visibleTreePaths(tree: TreeNode[], open: Record<string, boolean>, matches: TreeNode[] | null): string[] {
  if (matches) return matches.map((n) => n.path);
  const out: string[] = [];
  const walk = (nodes: TreeNode[]) => {
    for (const n of nodes) {
      out.push(n.path);
      if (n.isDir && open[n.path] && n.children) walk(n.children);
    }
  };
  walk(tree);
  return out;
}

/** 按当前可见列表顺序返回 anchor 到 target 之间的连续路径切片。 */
export function selectRange(visible: string[], anchor: string, target: string): string[] {
  const to = visible.indexOf(target);
  if (to < 0) return [target];
  const from = visible.indexOf(anchor);
  if (from < 0) return [target];
  const [start, end] = from <= to ? [from, to] : [to, from];
  return visible.slice(start, end + 1);
}

/**
 * 归一化待删除路径：去重，并去掉已被选中的祖先文件夹覆盖的子路径，
 * 避免父目录移到废纸篓后子文件报错，也能保持废纸篓里的目录完整。
 */
export function normalizeDeleteTargets(paths: string[]): string[] {
  const unique = Array.from(new Set(paths.filter(Boolean))).sort((a, b) => a.length - b.length || a.localeCompare(b));
  const out: string[] = [];
  for (const p of unique) {
    if (!out.some((parent) => p.startsWith(parent + "/"))) out.push(p);
  }
  return out;
}

export interface FileSearchMatcher {
  test: (name: string) => boolean;
  invalid: boolean;
}

/**
 * 编译文件搜索匹配器：
 * - forceRegex 为 true 或形如 /pattern/flags 时按正则表达式匹配；
 * - 包含 * 或 ? 时按通配符（* 匹配任意长度，? 匹配单字符）匹配；
 * - 其余按不区分大小写的子串匹配。
 */
export function compileFileSearch(raw: string, forceRegex: boolean): FileSearchMatcher | null {
  const q = raw.trim();
  if (!q) return null;

  const compileRegex = (pattern: string, flags: string): FileSearchMatcher => {
    try {
      const normalizedFlags = flags.includes("i") ? flags : `${flags}i`;
      const re = new RegExp(pattern, normalizedFlags.replace(/g/g, ""));
      return { test: (name) => re.test(name), invalid: false };
    } catch {
      return { test: () => false, invalid: true };
    }
  };

  if (forceRegex) return compileRegex(q, "i");

  const literalRegex = /^\/(.+)\/([a-z]*)$/i.exec(q);
  if (literalRegex) return compileRegex(literalRegex[1]!, literalRegex[2] ?? "");

  if (/[*?]/.test(q)) {
    const escaped = q
      .replace(/[.+^${}()|[\]\\]/g, "\\$&")
      .replace(/\*/g, ".*")
      .replace(/\?/g, ".");
    const re = new RegExp(`^${escaped}$`, "i");
    return { test: (name) => re.test(name), invalid: false };
  }

  const lower = q.toLowerCase();
  return { test: (name) => name.toLowerCase().includes(lower), invalid: false };
}

/** 从选中路径集合中挑出属于文件夹的路径。 */
export function filterDirPaths(tree: TreeNode[], paths: string[]): string[] {
  const dirs = new Set<string>();
  const mark = (nodes: TreeNode[]) => {
    for (const n of nodes) {
      if (!n.isDir) continue;
      dirs.add(n.path);
      if (n.children) mark(n.children);
    }
  };
  mark(tree);
  return paths.filter((p) => dirs.has(p));
}

/** 按自然序比较两个字符串（连续数字按数值大小比较）。 */
export function naturalCompare(a: string, b: string): number {
  const ra = Array.from(a);
  const rb = Array.from(b);
  let ia = 0;
  let ib = 0;
  let zeroTie = 0;
  let caseTie = 0;
  const isDigit = (c: string) => c >= "0" && c <= "9";

  while (ia < ra.length && ib < rb.length) {
    if (isDigit(ra[ia]!) && isDigit(rb[ib]!)) {
      let ja = ia;
      let jb = ib;
      while (ja < ra.length && isDigit(ra[ja]!)) ja++;
      while (jb < rb.length && isDigit(rb[jb]!)) jb++;
      let za = ia;
      let zb = ib;
      while (za < ja && ra[za] === "0") za++;
      while (zb < jb && rb[zb] === "0") zb++;
      const la = ja - za;
      const lb = jb - zb;
      if (la !== lb) return la - lb;
      for (let k = 0; k < la; k++) {
        if (ra[za + k] !== rb[zb + k]) return ra[za + k]! < rb[zb + k]! ? -1 : 1;
      }
      if (zeroTie === 0 && ja - ia !== jb - ib) zeroTie = ja - ia < jb - ib ? -1 : 1;
      ia = ja;
      ib = jb;
      continue;
    }
    const ca = ra[ia]!.toLowerCase();
    const cb = rb[ib]!.toLowerCase();
    if (ca !== cb) return ca < cb ? -1 : 1;
    if (caseTie === 0 && ra[ia] !== rb[ib]) caseTie = ra[ia]! < rb[ib]! ? -1 : 1;
    ia++;
    ib++;
  }
  if (ia !== ra.length || ib !== rb.length) return ia === ra.length ? -1 : 1;
  return zeroTie || caseTie;
}

function splitExt(name: string): [string, string] {
  const dot = name.lastIndexOf(".");
  return dot > 0 ? [name.slice(0, dot), name.slice(dot)] : [name, ""];
}

/** 递归排序文件树：文件夹在前，同类型内按去掉扩展名后的自然数字顺序排列。 */
export function sortTreeNodes<T extends TreeNode>(nodes: T[]): T[] {
  return [...nodes]
    .map((n) => (n.isDir && n.children ? { ...n, children: sortTreeNodes(n.children) } : n))
    .sort((a, b) => {
      if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
      if (!a.isDir) {
        const [sa, ea] = splitExt(a.name);
        const [sb, eb] = splitExt(b.name);
        return naturalCompare(sa, sb) || naturalCompare(ea, eb);
      }
      return naturalCompare(a.name, b.name);
    });
}

/** 文件栏的排序：按什么排、倒过来没有、文件夹是不是放在前面。 */
export type SortKey = "name" | "modified" | "created" | "size" | "type";
export interface SortSpec {
  key: SortKey;
  /** 倒序：名称、类型是 Z→A；时间是新的在前；大小是大的在前。 */
  desc: boolean;
  foldersFirst: boolean;
}
export const DEFAULT_SORT: SortSpec = { key: "name", desc: false, foldersFirst: true };
export const SORT_KEYS: { key: SortKey; label: string }[] = [
  { key: "name", label: "名称" },
  { key: "modified", label: "修改时间" },
  { key: "created", label: "创建时间" },
  { key: "size", label: "大小" },
  { key: "type", label: "类型" },
];

/** 换一种排法时的默认方向：时间和大小一般想看新的、大的，名称和类型从 A 开始。 */
export const defaultDesc = (key: SortKey) => key === "modified" || key === "created" || key === "size";

/** 两个方向在菜单里怎么说。 */
export function sortDirectionLabels(key: SortKey): { asc: string; desc: string } {
  if (key === "modified" || key === "created") return { asc: "旧的在前", desc: "新的在前" };
  if (key === "size") return { asc: "小的在前", desc: "大的在前" };
  return { asc: "A → Z", desc: "Z → A" };
}

export function normalizeSort(v: unknown): SortSpec {
  const o = (v && typeof v === "object" ? v : {}) as Partial<SortSpec>;
  const key = SORT_KEYS.some((k) => k.key === o.key) ? (o.key as SortKey) : DEFAULT_SORT.key;
  return { key, desc: typeof o.desc === "boolean" ? o.desc : defaultDesc(key), foldersFirst: o.foldersFirst !== false };
}

interface SortableNode extends TreeNode {
  size?: number;
  modified?: number;
  created?: number;
  children?: SortableNode[];
}

/**
 * 按 spec 排整棵树（每一层都排）。文件夹的修改时间取它里面最新的那个（改了里面的笔记，
 * 文件夹跟着往前），大小是里面全部文件加起来，创建时间是它自己的。比不出先后的按名称排。
 */
export function sortTree<T extends SortableNode>(nodes: T[], spec: SortSpec): T[] {
  const latest = new Map<string, number>();
  const total = new Map<string, number>();
  const measure = (n: SortableNode): [number, number] => {
    if (!n.isDir) return [n.modified ?? 0, n.size ?? 0];
    let m = n.modified ?? 0;
    let sz = 0;
    for (const c of n.children ?? []) {
      const [cm, cs] = measure(c);
      m = Math.max(m, cm);
      sz += cs;
    }
    latest.set(n.path, m);
    total.set(n.path, sz);
    return [m, sz];
  };
  nodes.forEach(measure);
  const value = (n: SortableNode): number => {
    switch (spec.key) {
      case "modified":
        return n.isDir ? (latest.get(n.path) ?? 0) : (n.modified ?? 0);
      case "created":
        return n.created ?? n.modified ?? 0;
      case "size":
        return n.isDir ? (total.get(n.path) ?? 0) : (n.size ?? 0);
      default:
        return 0;
    }
  };
  const byName = (a: SortableNode, b: SortableNode) => {
    if (a.isDir || b.isDir) return naturalCompare(a.name, b.name);
    const [sa, ea] = splitExt(a.name);
    const [sb, eb] = splitExt(b.name);
    return naturalCompare(sa, sb) || naturalCompare(ea, eb);
  };
  const dir = spec.desc ? -1 : 1;
  const compare = (a: SortableNode, b: SortableNode): number => {
    if (spec.foldersFirst && a.isDir !== b.isDir) return a.isDir ? -1 : 1;
    let c = 0;
    if (spec.key === "name") c = byName(a, b);
    else if (spec.key === "type") c = naturalCompare(a.isDir ? "" : splitExt(a.name)[1].toLowerCase(), b.isDir ? "" : splitExt(b.name)[1].toLowerCase());
    else c = value(a) - value(b);
    return c * dir || byName(a, b);
  };
  const walk = (list: T[]): T[] =>
    [...list].map((n) => (n.isDir && n.children ? { ...n, children: walk(n.children as T[]) } : n)).sort(compare);
  return walk(nodes);
}

/** 收集目标文件夹及其全部嵌套子文件夹路径。 */
export function collectNestedDirs(tree: TreeNode[], roots: string[]): string[] {
  const rootSet = new Set(roots);
  const out: string[] = [];
  const collectSubtree = (nodes: TreeNode[]) => {
    for (const n of nodes) {
      if (!n.isDir) continue;
      out.push(n.path);
      if (n.children) collectSubtree(n.children);
    }
  };
  const walk = (nodes: TreeNode[]) => {
    for (const n of nodes) {
      if (!n.isDir) continue;
      if (rootSet.has(n.path)) {
        out.push(n.path);
        if (n.children) collectSubtree(n.children);
      } else if (n.children) {
        walk(n.children);
      }
    }
  };
  walk(tree);
  return Array.from(new Set(out));
}
