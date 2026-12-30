import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { memo } from "preact/compat";
import {
  CalendarDays,
  ChevronDown,
  ClipboardPaste,
  Code2,
  Copy,
  Eye,
  EyeOff,
  FileText,
  Files,
  FolderOpen,
  Forward,
  Image as ImageIcon,
  Languages,
  Link2,
  Maximize2,
  Minimize2,
  MoreHorizontal,
  Palette,
  PauseCircle,
  Pin,
  PlayCircle,
  Save,
  ScanText,
  Search,
  Settings2,
  ShieldAlert,
  Star,
  StarOff,
  StickyNote,
  Trash2,
  X,
  ZoomIn,
  ZoomOut,
  type LucideIcon,
} from "lucide-preact";
import { Clips, Launcher, PinShot, Sticky, events, type ClipView } from "../mygo";
import { menuOpen, showMenuAt, type MenuEntry } from "../shared/menu";
import { Btn, Empty, Seg, useDebounced } from "./ui";
import { appName, colorOf, dayLabel, groupClips, imageRows, linkOf, lookLabels, lookOf, metaOf, moveInGrid, parseTimeQuery, shortcutLabel, type Look } from "./clipboard/kinds";
import type { FeatureCtx, FeatureProps } from "./types";

import "./clipboard/style.css";

type Filter = "" | "favorite" | "text" | "image" | "files";
const filters: { value: Filter | "all"; label: string }[] = [
  { value: "all", label: "全部" },
  { value: "favorite", label: "收藏" },
  { value: "text", label: "文字" },
  { value: "image", label: "图片" },
  { value: "files", label: "文件" },
];

const lookIcons: Record<Look, LucideIcon> = { text: FileText, code: Code2, link: Link2, color: Palette, image: ImageIcon, files: Files };

const fileName = (p: string) => p.split(/[\\/]/).filter(Boolean).pop() ?? p;
const clock = (t: number) => {
  const d = new Date(t);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

// 收起了哪些分组，下次打开还收着。
const collapsedKey = "pocket.clipboard.collapsed";
function loadCollapsed(): Set<string> {
  try {
    return new Set(JSON.parse(localStorage.getItem(collapsedKey) ?? "[]") as string[]);
  } catch {
    return new Set();
  }
}
const folderOf = (p: string) => p.slice(0, Math.max(0, p.length - fileName(p).length)).replace(/[\\/]$/, "");

// 渐进渲染步长：首屏只挂载 48 张卡片（2~3 屏内容），切换筛选和拖拽改变窗口大小时 DOM 极轻、零掉帧；
// 向下滚动或键盘向下移动时无缝按批扩展。
const INITIAL_RENDER_LIMIT = 48;
const RENDER_BATCH_STEP = 60;
const LIST_TEXT_CAP = 2400;

function filterLocally(list: ClipView[], filter: Filter): ClipView[] {
  if (!filter) return list;
  if (filter === "favorite") return list.filter((it) => it.favorite);
  return list.filter((it) => it.kind === filter);
}

function sameItemIds(a: ClipView[] | null, b: ClipView[]): boolean {
  if (!a || a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) {
    if (a[i]!.id !== b[i]!.id || a[i]!.favorite !== b[i]!.favorite || a[i]!.note !== b[i]!.note || a[i]!.masked !== b[i]!.masked) {
      return false;
    }
  }
  return true;
}

/**
 * 剪贴板历史：一张张卡片，收藏的在最前面，其余按日子分组，分组可以收起。图片直接显示缩略图，按空格看大图。
 * 回车粘贴到之前的窗口（独立窗口里是复制），右键有更多操作。搜索框里也能写时间：昨天、12月5日、最近 3 天……
 */
export function ClipboardTool({ input, args, ctx }: FeatureProps) {
  const isOverlay = args?.mode === "overlay";
  const [overlayMode, setOverlayMode] = useState(args?.om || "drawer-right");
  const [overlayPinned, setOverlayPinned] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const isCaret = isOverlay && overlayMode === "caret";
  const isDrawer = isOverlay && !isCaret;
  const mac = ctx.platform === "darwin";
  const chainKey = mac ? "⌘E" : "Ctrl+E";
  const sc = (shortcut: string) => shortcutLabel(shortcut, ctx.platform);
  // 按序号直接粘贴：macOS 是 ⌘1–9，Windows 和别处一样是 Alt+1–9。
  const indexMod = mac ? "⌘" : "Alt+";
  const [query, setQuery] = useState(input);
  const [filter, setFilter] = useState<Filter>("");
  const [items, setItems] = useState<ClipView[] | null>(null);
  const [selectedId, setSelectedId] = useState("");
  const [peek, setPeek] = useState(false);
  const [confirmClear, setConfirmClear] = useState(false);
  const [modHeld, setModHeld] = useState(false);
  const [collapsed, setCollapsed] = useState(loadCollapsed);
  const [noteFor, setNoteFor] = useState<ClipView | null>(null);
  const [paused, setPaused] = useState(false);
  const [clickAction, setClickAction] = useState<"double" | "single">("double");
  const [renderLimit, setRenderLimit] = useState(INITIAL_RENDER_LIMIT);
  // 点掉时间标签以后，这串搜索词就按字面搜。
  const [literal, setLiteral] = useState("");
  const field = useRef<HTMLInputElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  const allCache = useRef<ClipView[] | null>(null);
  const debounced = useDebounced(query, 80);
  const time = useMemo(() => (debounced.trim() && debounced !== literal ? parseTimeQuery(debounced, new Date()) : null), [debounced, literal]);
  const text = time ? time.rest : debounced;
  const want = useRef({ text, filter, since: 0, until: 0 });
  want.current = { text, filter, since: time?.since ?? 0, until: time?.until ?? 0 };

  const load = useCallback((forceRemote = false) => {
    const w = want.current;
    const isPureFilter = !w.text.trim() && !w.since && !w.until;
    // 无搜索词时优先利用内存缓存同步秒切「全部 / 收藏 / 文字 / 图片 / 文件」，0ms 响应不阻塞按钮滑块动画。
    if (!forceRemote && isPureFilter && allCache.current) {
      const quick = filterLocally(allCache.current, w.filter);
      setItems((prev) => (sameItemIds(prev, quick) ? prev : quick));
      // 「全部」直接命中全量缓存；「收藏」因后端始终优先排在最前，只要收藏数未达上限也已完备；
      // 其余分类在全量列表未触及 1000 条上限时同样完备，无需再发多余 IPC。
      if (!w.filter || (w.filter === "favorite" && quick.length < 1000) || allCache.current.length < 1000) return;
    }
    void Clips.list(w.text, w.filter, w.since, w.until).then((r) => {
      const list = r ?? [];
      if (isPureFilter && !w.filter) {
        allCache.current = list;
      }
      // 等结果的时候又换了搜索词或筛选：这份已经过时了。
      const now = want.current;
      if (w.text === now.text && w.filter === now.filter && w.since === now.since && w.until === now.until) {
        setItems((prev) => (sameItemIds(prev, list) ? prev : list));
      }
    });
  }, []);
  useEffect(() => {
    if (args?.om) setOverlayMode(args.om);
  }, [args?.om]);
  useEffect(() => {
    field.current?.focus();
    void Clips.paused().then(setPaused);
    if (isOverlay) void Clips.overlayPinned().then(setOverlayPinned);
    void Launcher.config().then((c) => {
      setPaused(!!c.config.clipboard.paused);
      setClickAction(c.config.clipboard.clickAction === "single" ? "single" : "double");
    });
    const offClip = events.clipboardChanged.on(() => {
      allCache.current = null;
      load(true);
      void Clips.paused().then(setPaused);
    });
    const offCfg = events.configChanged.on((c) => {
      setPaused(!!c.config.clipboard.paused);
      setClickAction(c.config.clipboard.clickAction === "single" ? "single" : "double");
    });
    const offOverlay = isOverlay
      ? events.overlayShown.on((e) => {
          setOverlayMode(e.mode || "drawer-right");
          setOverlayPinned(e.pinned);
          setSearchOpen(false);
          allCache.current = null;
          lastIndex.current = 0;
          setQuery("");
          setLiteral("");
          setPeek(false);
          setSelectedId("");
          setConfirmClear(false);
          want.current = { text: "", filter: want.current.filter, since: 0, until: 0 };
          load(true);
          if (scroller.current) scroller.current.scrollTop = 0;
          requestAnimationFrame(() => field.current?.focus());
        })
      : () => {};
    return () => {
      offClip();
      offCfg();
      offOverlay();
    };
  }, [isOverlay]);
  useEffect(() => load(false), [text, filter, time?.since, time?.until]);
  useEffect(() => ctx.remember(query), [query]);

  const searching = text.trim() !== "";
  const favoriteOnly = filter === "favorite";
  const isShut = (g: { key: string; title: string }) => Boolean(g.title) && collapsed.has(g.key);
  const groups = useMemo(() => groupClips(items ?? [], new Date(), searching, favoriteOnly), [items, searching, favoriteOnly]);
  const flat = useMemo(() => groups.flatMap((g) => (isShut(g) ? [] : g.items)), [groups, collapsed]);
  const visibleGroups = useMemo(() => {
    let budget = renderLimit;
    const out: { key: string; title: string; total: number; items: ClipView[] }[] = [];
    for (const g of groups) {
      const shut = isShut(g);
      if (shut) {
        out.push({ key: g.key, title: g.title, total: g.items.length, items: [] });
        continue;
      }
      if (budget <= 0) break;
      const slice = g.items.length > budget ? g.items.slice(0, budget) : g.items;
      budget -= slice.length;
      out.push({ key: g.key, title: g.title, total: g.items.length, items: slice });
    }
    return out;
  }, [groups, collapsed, renderLimit]);
  const toggleGroup = (key: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (!next.delete(key)) next.add(key);
      localStorage.setItem(collapsedKey, JSON.stringify([...next]));
      return next;
    });
  // 选中的那张按编号记：收藏、删除、刷新之后还是它；它不在了就停在原来的位置附近。
  const lastIndex = useRef(0);
  let index = flat.findIndex((it) => it.id === selectedId);
  if (index < 0) index = Math.min(lastIndex.current, flat.length - 1);
  lastIndex.current = Math.max(index, 0);
  const current = index >= 0 ? flat[index] : undefined;
  const select = (it?: ClipView) => it && setSelectedId(it.id);
  // 换了搜索词，回到第一张并重置首屏渲染配额，保持极速丝滑。
  useEffect(() => {
    lastIndex.current = 0;
    setSelectedId("");
    setRenderLimit(INITIAL_RENDER_LIMIT);
    if (scroller.current) scroller.current.scrollTop = 0;
  }, [debounced]);

  // 点击顶部「全部 / 收藏 / 文字 / 图片 / 文件」单帧同步切换，避免先改筛选再由 effect 二次重渲染造成滑块卡顿。
  const switchFilter = useCallback(
    (next: Filter) => {
      if (next === filter) return;
      lastIndex.current = 0;
      setFilter(next);
      setSelectedId("");
      setRenderLimit(INITIAL_RENDER_LIMIT);
      if (scroller.current) scroller.current.scrollTop = 0;
      if (!text.trim() && !time && allCache.current) {
        const quick = filterLocally(allCache.current, next);
        setItems((prev) => (sameItemIds(prev, quick) ? prev : quick));
      }
    },
    [filter, text, time],
  );
  useEffect(() => {
    if (index >= renderLimit - 12 && renderLimit < flat.length) {
      setRenderLimit((n) => Math.min(flat.length, Math.max(n + RENDER_BATCH_STEP, index + 24)));
    }
  }, [index, renderLimit, flat.length]);
  useEffect(() => {
    if (!flat.length && peek) setPeek(false);
  }, [flat.length]);

  // 选中的卡片滚到看得见的地方：仅当实际切换了选中项时执行，避免切换筛选或窗口缩放时多余强制回流。
  const prevSelectedId = useRef("");
  useLayoutEffect(() => {
    const id = current?.id ?? "";
    if (!id || id === prevSelectedId.current) return;
    prevSelectedId.current = id;
    const box = scroller.current;
    const card = box?.querySelector<HTMLElement>(".cb-card.is-selected");
    if (!box || !card) return;
    const b = box.getBoundingClientRect();
    const r = card.getBoundingClientRect();
    if (r.top < b.top + 28) box.scrollTop -= b.top + 28 - r.top;
    else if (r.bottom > b.bottom - 8) box.scrollTop += r.bottom - b.bottom + 8;
  }, [current?.id]);

  // 按住 ⌘（Windows 上是 Alt）时在前九张上标出数字。
  useEffect(() => {
    const on = (e: KeyboardEvent) => setModHeld(mac ? e.metaKey : e.altKey && !e.ctrlKey);
    const off = () => setModHeld(false);
    window.addEventListener("keydown", on);
    window.addEventListener("keyup", on);
    window.addEventListener("blur", off);
    return () => {
      window.removeEventListener("keydown", on);
      window.removeEventListener("keyup", on);
      window.removeEventListener("blur", off);
    };
  }, [mac]);

  const fail = (e: Error) => ctx.toast(e.message, true);
  const use = (it?: ClipView) => {
    if (!it) return;
    void Clips.paste(it.id).then((pasted) => {
      if (!pasted) ctx.toast(ctx.detached ? "已复制，切到要用的窗口粘贴" : "已复制");
    }, fail);
  };
  const copy = (it?: ClipView) => it && void Clips.copy(it.id).then(() => ctx.toast("已复制"), fail);
  const favorite = (it?: ClipView) => {
    if (!it) return;
    setSelectedId(it.id);
    if (!it.favorite && collapsed.has("favorite")) {
      setCollapsed((prev) => {
        const next = new Set(prev);
        next.delete("favorite");
        localStorage.setItem(collapsedKey, JSON.stringify([...next]));
        return next;
      });
    }
    void Clips.toggleFavorite(it.id).then((on) => ctx.toast(on ? "已收藏，右键可以写备注" : "已取消收藏"), fail);
  };
  const toggleMask = (it?: ClipView) => {
    if (!it) return;
    setSelectedId(it.id);
    void Clips.toggleMask(it.id).then((on) => ctx.toast(on ? "已设为打码显示" : "已取消打码"), fail);
  };
  const togglePause = () => {
    const next = !paused;
    void Clips.setPaused(next).then(() => {
      setPaused(next);
      ctx.toast(next ? "已暂停剪贴板记录" : "已恢复剪贴板记录");
    }, fail);
  };
  const saveNote = (it: ClipView, note: string) => {
    setNoteFor(null);
    field.current?.focus();
    if (note.trim() === (it.note ?? "")) return;
    void Clips.setNote(it.id, note).then(() => ctx.toast(note.trim() ? (it.favorite ? "备注已保存" : "已收藏并写上备注") : "已删除备注"), fail);
  };
  const remove = (it?: ClipView) => {
    if (!it) return;
    const next = flat[index + 1] ?? flat[index - 1];
    if (it.id === current?.id && next) setSelectedId(next.id);
    void Clips.remove(it.id);
  };

  const menu = (e: MouseEvent, it: ClipView) => {
    setSelectedId(it.id);
    showMenuAt(e, clipMenu(it, ctx, { use, copy, favorite, toggleMask, remove, note: () => setNoteFor(it), preview: () => setPeek(true) }));
  };

  // 滚动时在右边浮出看到的是哪天的内容，像时间轴一样。
  // 浮标是单独的组件，滚动时只有它重画；整页上千张卡片跟着重画会掉帧。一帧最多算一次。
  const stamp = useRef<(s: Stamp | null) => void>();
  const stampTimer = useRef<ReturnType<typeof setTimeout>>();
  const scrollFrame = useRef(0);
  const toggleOverlayPin = () => {
    const next = !overlayPinned;
    setOverlayPinned(next);
    void Clips.setOverlayPinned(next);
  };
  const openOverlayMenu = (e: MouseEvent) => {
    showMenuAt(e, [
      { label: paused ? "恢复记录" : "暂停记录", icon: paused ? <PlayCircle size={14} /> : <PauseCircle size={14} />, onSelect: togglePause },
      { label: "清空历史（保留收藏）", icon: <Trash2 size={14} />, danger: true, disabled: !(items ?? []).some((it) => !it.favorite), onSelect: () => setConfirmClear(true) },
      "-",
      { label: "剪贴板设置", icon: <Settings2 size={14} />, onSelect: () => ctx.openSettings("clipboard") },
    ]);
  };
  const byId = useMemo(() => new Map((items ?? []).map((it) => [it.id, it])), [items]);
  const live = useRef({ byId, favoriteOnly, totalFlat: flat.length, renderLimit });
  live.current = { byId, favoriteOnly, totalFlat: flat.length, renderLimit };
  const updateStamp = () => {
    scrollFrame.current = 0;
    const box = scroller.current;
    if (!box) return;
    // 接近底部时无缝增量挂载下一批卡片，保持滚动与缩放始终轻量。
    if (live.current.renderLimit < live.current.totalFlat && box.scrollHeight - box.scrollTop - box.clientHeight < 520) {
      setRenderLimit((n) => Math.min(live.current.totalFlat, n + RENDER_BATCH_STEP));
    }
    if (box.scrollHeight <= box.clientHeight + 40) return;
    const line = box.getBoundingClientRect().top + 34;
    const sections = box.getElementsByClassName("cb-group");
    let section: HTMLElement | undefined;
    for (const g of sections) {
      if (g.getBoundingClientRect().bottom > line) {
        section = g as HTMLElement;
        break;
      }
    }
    if (!section) return;
    // 卡片按顺序排，越往后越靠下：二分找到最后一张顶边在线上方的。
    const cards = section.getElementsByClassName("cb-card");
    let lo = 0;
    let hi = cards.length - 1;
    let at = cards.length ? 0 : -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (cards[mid]!.getBoundingClientRect().top <= line) {
        at = mid;
        lo = mid + 1;
      } else hi = mid - 1;
    }
    const { byId, favoriteOnly: favOnly } = live.current;
    const it = at >= 0 ? byId.get((cards[at] as HTMLElement).dataset.id ?? "") : undefined;
    const label = it ? (favOnly ? "收藏" : `${dayLabel(it.time, new Date())} ${clock(it.time)}`) : section.dataset.title;
    if (!label) return;
    const ratio = box.scrollTop / (box.scrollHeight - box.clientHeight);
    stamp.current?.({ label, top: 6 + ratio * (box.clientHeight - 40) });
    clearTimeout(stampTimer.current);
    stampTimer.current = setTimeout(() => stamp.current?.(null), 900);
  };
  const onScroll = () => {
    if (!scrollFrame.current) scrollFrame.current = requestAnimationFrame(updateStamp);
  };
  useEffect(
    () => () => {
      clearTimeout(stampTimer.current);
      cancelAnimationFrame(scrollFrame.current);
    },
    [],
  );

  // 卡片上的操作经由这个引用调用：卡片的属性不变时就不用重画。
  const act = useRef<CardActions>(null!);
  act.current = { select, use, favorite, menu };
  const order = useMemo(() => (modHeld ? new Map(flat.slice(0, 9).map((it, i) => [it.id, i])) : null), [flat, modHeld]);

  const chainRef = useRef<() => void>(() => {});
  chainRef.current = () => {
    if (noteFor) return;
    if (!current || current.kind !== "text") {
      ctx.toast("当前选中项不是文字，暂不支持直接回流");
      return;
    }
    if ((current.chars ?? 0) > LIST_TEXT_CAP) {
      void Clips.text(current.id).then((t) => {
        if (t.trim()) ctx.chain(t);
      });
    } else if ((current.text ?? "").trim()) {
      ctx.chain(current.text ?? "");
    }
  };
  useEffect(() => ctx.registerChain?.(() => chainRef.current()), [ctx.registerChain]);

  // 窗口级捕获监听键盘：焦点在滚动区、工具栏按钮或切换窗口回来时，空格预览和方向键依然灵敏，不会误触发页面向下滚动。
  const onKeyRef = useRef<(e: KeyboardEvent) => void>(() => {});
  onKeyRef.current = (e: KeyboardEvent) => {
    if (e.defaultPrevented || e.isComposing || e.keyCode === 229 || noteFor || menuOpen()) return;
    const cmd = mac ? e.metaKey : e.ctrlKey;
    const digit = /^Digit([1-9])$/.exec(e.code)?.[1];
    const target = e.target as HTMLElement | null;
    const inEditable = !!target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable);
    const empty = !query;
    const isSpace = e.key === " " || e.code === "Space";

    if (peek) {
      if (e.key === "Escape" || (isSpace && !cmd && !e.altKey) || (cmd && e.key.toLowerCase() === "y")) {
        e.preventDefault();
        e.stopPropagation();
        setPeek(false);
        return;
      }
      if (e.key.length === 1 && !cmd && !e.altKey) setPeek(false); // 直接打字：关掉预览，字照常进搜索框
    }
    if (isCaret && cmd && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "f") {
      e.preventDefault();
      e.stopPropagation();
      setSearchOpen(true);
      requestAnimationFrame(() => field.current?.focus());
      return;
    }
    if (isCaret && !peek && e.key === "Escape" && (searchOpen || query)) {
      e.preventDefault();
      e.stopPropagation();
      setQuery("");
      setLiteral("");
      setSearchOpen(false);
      requestAnimationFrame(() => field.current?.focus());
      return;
    }
    if (e.key === "ArrowUp" || e.key === "ArrowDown" || ((e.key === "ArrowLeft" || e.key === "ArrowRight") && (empty || peek || !inEditable))) {
      e.preventDefault();
      e.stopPropagation();
      const cards = [...(scroller.current?.querySelectorAll<HTMLElement>(".cb-card") ?? [])].map((c) => c.getBoundingClientRect());
      const key = peek ? (e.key === "ArrowUp" ? "ArrowLeft" : e.key === "ArrowDown" ? "ArrowRight" : e.key) : e.key;
      select(flat[moveInGrid(cards, index, key)]);
    } else if (e.key === "Enter" && !e.altKey) {
      if (target?.tagName === "BUTTON" && !peek) return;
      e.preventDefault();
      e.stopPropagation();
      if (cmd) copy(current);
      else use(current);
    } else if ((isSpace && !cmd && !e.altKey && (!inEditable || empty)) || (cmd && !e.shiftKey && e.key.toLowerCase() === "y")) {
      // 焦点不在输入框里，或者搜索框为空：拦截空格，彻底避免浏览器默认向下滚动。
      e.preventDefault();
      e.stopPropagation();
      if (current) setPeek(true);
    } else if (cmd && e.key === "Backspace") {
      e.preventDefault();
      e.stopPropagation();
      remove(current);
    } else if (cmd && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "s") {
      e.preventDefault();
      e.stopPropagation();
      favorite(current);
    } else if (digit && (mac ? e.metaKey && !e.ctrlKey : e.altKey && !e.ctrlKey && !e.metaKey)) {
      e.preventDefault();
      e.stopPropagation();
      use(flat[Number(digit) - 1]);
    }
  };
  useEffect(() => {
    const down = (e: KeyboardEvent) => onKeyRef.current(e);
    window.addEventListener("keydown", down, true);
    return () => window.removeEventListener("keydown", down, true);
  }, []);

  const singleClick = clickAction === "single";
  const filterLabel = filters.find((f) => f.value === (filter || "all"))!.label;
  const caretSearching = isCaret && (searchOpen || !!query);
  const timeChip = time && (
    <span class="cb-time-chip" title={`只看${time.label}复制的；点 × 按字面搜「${debounced.trim()}」`}>
      <CalendarDays size={12} />
      {time.label}
      <button
        type="button"
        aria-label="不按时间筛选"
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => setLiteral(debounced)}
      >
        <X size={11} />
      </button>
    </span>
  );
  const searchInput = (
    <input
      ref={field}
      class={isCaret && !caretSearching ? "cb-sr-input" : "fx-search-input"}
      placeholder={isOverlay ? "搜索剪贴板…" : "搜索剪贴板、备注或日期…"}
      value={query}
      spellcheck={false}
      onCompositionStart={() => {
        if (isCaret) setSearchOpen(true);
      }}
      onInput={(e) => {
        const v = (e.target as HTMLInputElement).value;
        setQuery(v);
        if (isCaret && v) setSearchOpen(true);
      }}
    />
  );
  return (
    <div class={`fx-page cb${isOverlay ? " is-overlay" : ""}${isCaret ? " is-caret" : ""}${isDrawer ? " is-drawer" : ""}`}>
      {isCaret ? (
        <div class="cb-ov-bar" style={{ "--app-region": "drag" } as Record<string, string>}>
          <label
            class={caretSearching ? "fx-search cb-ov-search" : "cb-sr-wrap"}
            style={{ "--app-region": "no-drag" } as Record<string, string>}
          >
            {caretSearching && <Search size={13} />}
            {searchInput}
            {caretSearching && timeChip}
            {caretSearching && (
              <button
                type="button"
                class="cb-ov-clear"
                title="收起搜索（Esc）"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  setQuery("");
                  setLiteral("");
                  setSearchOpen(false);
                  requestAnimationFrame(() => field.current?.focus());
                }}
              >
                <X size={12} />
              </button>
            )}
          </label>
          {!caretSearching && (
            <>
              <div class="cb-ov-tabs" role="tablist" style={{ "--app-region": "no-drag" } as Record<string, string>}>
                {filters.map((f) => {
                  const val = f.value === "all" ? "" : f.value;
                  const on = filter === val;
                  return (
                    <button
                      key={f.value}
                      type="button"
                      role="tab"
                      aria-selected={on}
                      class={`cb-ov-tab${on ? " is-on" : ""}`}
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => switchFilter(val)}
                    >
                      {f.label}
                    </button>
                  );
                })}
              </div>
              <span class="fx-spacer" />
            </>
          )}
          <div class="cb-ov-actions" style={{ "--app-region": "no-drag" } as Record<string, string>}>
            {!caretSearching && (
              <button
                type="button"
                class="cb-ov-btn"
                title={`搜索（直接打字或 ${sc("mod+f")}）`}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  setSearchOpen(true);
                  requestAnimationFrame(() => field.current?.focus());
                }}
              >
                <Search size={13} />
              </button>
            )}
            <button
              type="button"
              class={`cb-ov-btn${overlayPinned ? " is-on" : ""}`}
              title={overlayPinned ? "取消钉住" : "临时钉住（失焦与粘贴后保持显示）"}
              onMouseDown={(e) => e.preventDefault()}
              onClick={toggleOverlayPin}
            >
              <Pin size={13} />
            </button>
            <button type="button" class="cb-ov-btn" title="更多操作" onMouseDown={(e) => e.preventDefault()} onClick={openOverlayMenu}>
              <MoreHorizontal size={14} />
            </button>
            <button type="button" class="cb-ov-btn" title="关闭（Esc）" onMouseDown={(e) => e.preventDefault()} onClick={() => void Clips.hideOverlay()}>
              <X size={13} />
            </button>
          </div>
        </div>
      ) : isDrawer ? (
        <div class="cb-ov-bar is-drawer">
          <div class="cb-ov-top">
            <label class="fx-search cb-ov-search">
              <Search size={13} />
              {searchInput}
              {timeChip}
            </label>
            <div class="cb-ov-actions">
              <button
                type="button"
                class={`cb-ov-btn${overlayPinned ? " is-on" : ""}`}
                title={overlayPinned ? "取消钉住" : "临时钉住（失焦与粘贴后保持显示）"}
                onMouseDown={(e) => e.preventDefault()}
                onClick={toggleOverlayPin}
              >
                <Pin size={13} />
              </button>
              <button type="button" class="cb-ov-btn" title="更多操作" onMouseDown={(e) => e.preventDefault()} onClick={openOverlayMenu}>
                <MoreHorizontal size={14} />
              </button>
              <button type="button" class="cb-ov-btn" title="关闭（Esc）" onMouseDown={(e) => e.preventDefault()} onClick={() => void Clips.hideOverlay()}>
                <X size={13} />
              </button>
            </div>
          </div>
          <div class="cb-ov-tabs is-drawer" role="tablist">
            {filters.map((f) => {
              const val = f.value === "all" ? "" : f.value;
              const on = filter === val;
              return (
                <button
                  key={f.value}
                  type="button"
                  role="tab"
                  aria-selected={on}
                  class={`cb-ov-tab${on ? " is-on" : ""}`}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => switchFilter(val)}
                >
                  {f.label}
                </button>
              );
            })}
          </div>
        </div>
      ) : (
        <div class="fx-toolbar">
          <label class="fx-search">
            <Search size={15} />
            {searchInput}
            {timeChip}
          </label>
          <Seg value={(filter || "all") as Filter | "all"} options={filters} onChange={(k) => switchFilter(k === "all" ? "" : k)} />
          <Btn small ghost={!paused} on={paused} icon title={paused ? "恢复剪贴板记录" : "暂停剪贴板记录"} onClick={togglePause}>
            {paused ? <PlayCircle size={14} /> : <PauseCircle size={14} />}
          </Btn>
          {confirmClear ? (
            <span class="fx-inline">
              收藏的会保留
              <Btn small danger onClick={() => { setConfirmClear(false); void Clips.clear(); }}>
                确定清空
              </Btn>
              <Btn small ghost onClick={() => setConfirmClear(false)}>
                取消
              </Btn>
            </span>
          ) : (
            <Btn small ghost icon title="清空历史（收藏的会保留）" disabled={!(items ?? []).some((it) => !it.favorite)} onClick={() => setConfirmClear(true)}>
              <Trash2 size={14} />
            </Btn>
          )}
          <Btn small ghost icon title="剪贴板设置" onClick={() => ctx.openSettings("clipboard")}>
            <Settings2 size={14} />
          </Btn>
        </div>
      )}

      {isOverlay && confirmClear && (
        <div class="cb-ov-confirm">
          <span>清空历史（收藏保留）？</span>
          <span class="fx-spacer" />
          <Btn small danger onClick={() => { setConfirmClear(false); void Clips.clear(); }}>
            确定
          </Btn>
          <Btn small ghost onClick={() => setConfirmClear(false)}>
            取消
          </Btn>
        </div>
      )}

      {paused && (
        <div class="cb-paused-bar">
          <PauseCircle size={14} />
          <span>剪贴板记录已暂停，新复制的内容不会入库</span>
          <span class="fx-spacer" />
          <Btn small onClick={togglePause}>恢复记录</Btn>
        </div>
      )}

      {items === null ? (
        <div class="cb-scroll" />
      ) : groups.length === 0 ? (
        <Empty
          title={query ? "没有找到" : filter === "favorite" ? "还没有收藏的内容" : filter ? `还没有复制过${filterLabel}` : "还没有剪贴板历史"}
          desc={
            time
              ? `${time.label}没有匹配的记录`
              : query
                ? "试试换个关键词、备注或应用名"
                : filter === "favorite"
                  ? `右键或按 ${sc("mod+s")} 收藏，不会被自动清理`
                  : "复制的内容会出现在这里"
          }
        />
      ) : (
        <div class="cb-scroll-wrap">
          <div class="cb-scroll fx-scroll" ref={scroller} onScroll={onScroll}>
            {visibleGroups.map((g) => {
              const shut = isShut(g);
              return (
                <section key={g.key} class={`cb-group${shut ? " is-collapsed" : ""}`} data-title={g.title}>
                  {g.title && (
                    <button type="button" class="cb-group-title" aria-expanded={!shut} title={shut ? "展开" : "收起"} onMouseDown={(e) => e.preventDefault()} onClick={() => toggleGroup(g.key)}>
                      <ChevronDown class="cb-group-arrow" size={12} />
                      {g.key === "favorite" && <Star class="cb-group-star" size={11} />}
                      {g.title}
                      <span>{g.total}</span>
                    </button>
                  )}
                  {!shut && (
                    <div class="cb-grid">
                      {g.items.map((it) => {
                        const n = order?.get(it.id);
                        return <Card key={it.id} it={it} selected={it === current} badge={n === undefined ? "" : `${indexMod}${n + 1}`} singleClick={singleClick} compact={isOverlay} act={act} />;
                      })}
                    </div>
                  )}
                </section>
              );
            })}
          </div>
          <ScrollStamp bind={stamp} />
        </div>
      )}

      {!isCaret && (
        <div class="fx-meta cb-foot">
          <span>{flat.length} 条</span>
          <span>
            {singleClick ? "单击" : "双击/回车"}
            {ctx.detached ? "复制" : "粘贴"}
          </span>
          <span>空格预览</span>
          {!isDrawer && (
            <>
              <span>{chainKey} 继续处理</span>
              <span>{sc("mod+s")} 收藏</span>
              <span>
                {indexMod}1–9 直接{ctx.detached ? "复制" : "粘贴"}
              </span>
            </>
          )}
        </div>
      )}

      {peek && current && (
        <Peek
          it={current}
          ctx={ctx}
          compact={isOverlay}
          position={`${index + 1} / ${flat.length}`}
          onClose={() => setPeek(false)}
          onUse={() => use(current)}
          onCopy={() => copy(current)}
          onFavorite={() => favorite(current)}
          onToggleMask={() => toggleMask(current)}
          onNote={() => setNoteFor(current)}
          onRemove={() => remove(current)}
          onMenu={(e) => menu(e, current)}
        />
      )}

      {noteFor && <NoteEditor it={noteFor} onSave={(note) => saveNote(noteFor, note)} onCancel={() => { setNoteFor(null); field.current?.focus(); }} />}
    </div>
  );
}

/** 写备注：一个小框，回车保存，Esc 取消。写了备注的同时收藏它。 */
function NoteEditor(props: { it: ClipView; onSave: (note: string) => void; onCancel: () => void }) {
  const [value, setValue] = useState(props.it.note ?? "");
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    input.current?.focus();
    input.current?.select();
  }, []);
  return (
    <div class="cb-peek cb-note-layer" onMouseDown={(e) => e.target === e.currentTarget && props.onCancel()}>
      <div class="cb-note-card">
        <div class="cb-note-title">
          <StickyNote size={14} />
          {props.it.note ? "修改备注" : "写个备注"}
          <span>{props.it.favorite ? "可以用备注搜到它" : "会同时收藏这一条"}</span>
        </div>
        <input
          ref={input}
          class="ui-input"
          value={value}
          maxLength={200}
          placeholder="比如：测试环境的地址"
          onInput={(e) => setValue((e.target as HTMLInputElement).value)}
          onKeyDown={(e) => {
            if (e.isComposing) return;
            if (e.key === "Escape") {
              e.preventDefault();
              e.stopPropagation();
              props.onCancel();
            } else if (e.key === "Enter") {
              e.preventDefault();
              props.onSave(value);
            }
          }}
        />
        <div class="cb-note-actions">
          {props.it.note && (
            <Btn small ghost danger onClick={() => props.onSave("")}>
              删除备注
            </Btn>
          )}
          <span class="fx-spacer" />
          <Btn small ghost onClick={props.onCancel}>
            取消
          </Btn>
          <Btn small primary onClick={() => props.onSave(value)}>
            保存
          </Btn>
        </div>
      </div>
    </div>
  );
}

interface Handlers {
  use: (it: ClipView) => void;
  copy: (it: ClipView) => void;
  favorite: (it: ClipView) => void;
  toggleMask: (it: ClipView) => void;
  note: () => void;
  remove: (it: ClipView) => void;
  preview: () => void;
}

/** 右键菜单：常用的在上面，按内容多出几项，删除在最后。 */
function clipMenu(it: ClipView, ctx: FeatureCtx, h: Handlers): (MenuEntry | false | null)[] {
  const sc = (shortcut: string) => shortcutLabel(shortcut, ctx.platform);
  const look = lookOf(it);
  const link = !it.masked && look === "link" ? linkOf(it.text ?? "") : null;
  return [
    !ctx.detached && { label: "粘贴", icon: <ClipboardPaste size={14} />, hint: sc("enter"), onSelect: () => h.use(it) },
    { label: "复制", icon: <Copy size={14} />, hint: ctx.detached ? sc("enter") : sc("mod+enter"), onSelect: () => h.copy(it) },
    { label: "预览", icon: <Eye size={14} />, hint: "空格", onSelect: h.preview },
    "-",
    { label: it.favorite ? "取消收藏" : "收藏", icon: it.favorite ? <StarOff size={14} /> : <Star size={14} />, hint: sc("mod+s"), onSelect: () => h.favorite(it) },
    it.kind === "text" && {
      label: it.masked ? "取消打码" : "设为打码",
      icon: it.masked ? <Eye size={14} /> : <EyeOff size={14} />,
      onSelect: () => h.toggleMask(it),
    },
    { label: it.note ? "修改备注…" : "写备注…", icon: <StickyNote size={14} />, onSelect: h.note },
    "-",
    !!it.cleanUrl && {
      label: `清洗追踪参数并复制（去 ${it.cleanRemoved ?? 0} 项）`,
      icon: <Link2 size={14} />,
      onSelect: () => void Clips.copyText(it.cleanUrl!).then(() => ctx.toast("已复制清洗后的链接")),
    },
    !!it.timestamp && {
      label: `复制本地时间（${it.timestamp}）`,
      icon: <CalendarDays size={14} />,
      onSelect: () => void Clips.copyText(it.timestamp!).then(() => ctx.toast("已复制本地时间")),
    },
    link && { label: "打开链接", icon: <Link2 size={14} />, onSelect: () => void Launcher.openExternal(link.href).catch((e: Error) => ctx.toast(e.message, true)) },
    it.kind === "text" && !it.masked && look !== "color" && { label: "翻译", icon: <Languages size={14} />, onSelect: () => ctx.open("translate", it.text ?? "") },
    it.kind === "text" && { label: "继续处理（作为输入）", icon: <Forward size={14} />, onSelect: () => ctx.chain(it.text ?? "") },
    it.kind === "text" && !it.masked && {
      label: "贴成便利贴",
      icon: <StickyNote size={14} />,
      onSelect: () =>
        void Sticky.createFromClip(it.id).then(
          () => ctx.toast("已贴成桌面便利贴"),
          (e: Error) => ctx.toast(e.message, true),
        ),
    },
    it.kind === "image" && { label: "识别文字", icon: <ScanText size={14} />, onSelect: () => void Clips.imageFile(it.id).then((image) => image && ctx.open("ocr", "", { image })) },
    it.kind === "image" && {
      label: "另存为…",
      icon: <Save size={14} />,
      onSelect: () => void Clips.saveImage(it.id).then((dst) => dst && ctx.toast("已保存"), (e: Error) => ctx.toast(e.message, true)),
    },
    it.kind === "files" && { label: "在文件夹中显示", icon: <FolderOpen size={14} />, onSelect: () => void Clips.reveal(it.id) },
    "-",
    { label: "删除", icon: <Trash2 size={14} />, hint: sc("mod+backspace"), danger: true, onSelect: () => h.remove(it) },
  ];
}

function TypeTag({ look }: { look: Look }) {
  const I = lookIcons[look];
  return (
    <span class="cb-type">
      <I size={12} strokeWidth={2.2} />
      {lookLabels[look]}
    </span>
  );
}

type Stamp = { label: string; top: number };

/** 滚动时右边浮出的时间。自己管自己的状态，更新它不会让整个列表重画。 */
function ScrollStamp({ bind }: { bind: { current?: (s: Stamp | null) => void } }) {
  const [stamp, setStamp] = useState<Stamp | null>(null);
  useEffect(() => {
    bind.current = setStamp;
    return () => {
      bind.current = undefined;
    };
  }, []);
  return stamp ? (
    <div class="cb-stamp" style={{ top: `${stamp.top}px` }}>
      {stamp.label}
    </div>
  ) : null;
}

interface CardActions {
  select: (it: ClipView) => void;
  use: (it: ClipView) => void;
  favorite: (it: ClipView) => void;
  menu: (e: MouseEvent, it: ClipView) => void;
}

/** 一张卡片。属性没变就不重画：选中另一张、按住 ⌘ 时只有相关的几张重画。纯 CSS 动效零 JS 开销。 */
const Card = memo(function Card(props: { it: ClipView; selected: boolean; badge: string; singleClick: boolean; compact: boolean; act: { current: CardActions } }) {
  const { it, act } = props;
  const look = lookOf(it);
  // 图片按比例多占几行，宽屏截图、竖图都能看清；浮窗紧凑模式下统一由 CSS 控高。
  const rows = props.compact ? 2 : look === "image" ? imageRows(it.w, it.h) : 2;
  return (
    <div
      class={`cb-card is-${look}${props.selected ? " is-selected" : ""}${it.favorite ? " is-favorite" : ""}`}
      data-id={it.id}
      style={rows !== 2 ? { gridRow: `span ${rows}` } : undefined}
      onMouseDown={(e) => {
        e.preventDefault(); // 焦点留在搜索框里，键盘接着能用
        act.current.select(it);
      }}
      onClick={(e) => {
        if (props.singleClick && e.button === 0) act.current.use(it);
      }}
      onDblClick={() => {
        if (!props.singleClick) act.current.use(it);
      }}
      onContextMenu={(e) => act.current.menu(e, it)}
    >
      <div class="cb-card-head">
        <TypeTag look={look} />
        <span class="cb-when">{it.when}</span>
        {props.badge ? (
          <kbd class="cb-badge">{props.badge}</kbd>
        ) : (
          <button
            type="button"
            class={`cb-fav${it.favorite ? " is-on" : ""}`}
            title={it.favorite ? "取消收藏" : "收藏（不会被自动清理）"}
            aria-label={it.favorite ? "取消收藏" : "收藏"}
            onMouseDown={(e) => {
              e.stopPropagation();
              e.preventDefault();
            }}
            onClick={(e) => {
              e.stopPropagation();
              act.current.favorite(it);
            }}
          >
            <Star size={12} strokeWidth={2.2} />
          </button>
        )}
      </div>
      <CardBody it={it} look={look} />
      <div class="cb-card-foot">
        {it.appIcon && <img class="cb-app-icon" src={it.appIcon} alt="" draggable={false} />}
        {it.note ? (
          <span class="cb-note" title={it.note}>
            {it.note}
          </span>
        ) : (
          <>
            {it.app && <span class="cb-app">{appName(it.app)}</span>}
            <span class="cb-meta">{metaOf(it)}</span>
          </>
        )}
      </div>
    </div>
  );
});

function imageStageMode(w?: number, h?: number): "cover" | "stage" | "small" {
  if (!w || !h) return "stage";
  if (w <= 128 && h <= 128) return "small";
  const ratio = w / h;
  // 常规比例（横屏截图、方图、常规竖图）铺满展示无留白；超长竖图与超扁宽图用柔光画布居中展示，不裁切关键内容。
  if (ratio >= 0.72 && ratio <= 2.1) return "cover";
  return "stage";
}

function CardBody({ it, look }: { it: ClipView; look: Look }) {
  if (look === "image") {
    const src = it.thumb || it.image || "";
    const mode = imageStageMode(it.w, it.h);
    const ratio = it.w && it.h ? it.w / it.h : 1;
    const ratioTag = mode === "stage" ? (ratio > 2.1 ? "宽图" : ratio < 0.72 ? "长图" : "") : "";
    return (
      <div class={`cb-body cb-img is-${mode}`}>
        <img src={src} alt="" loading="lazy" decoding="async" draggable={false} />
        {ratioTag && <span class="cb-img-tag">{ratioTag}</span>}
      </div>
    );
  }
  if (look === "files") {
    const files = it.files ?? [];
    return (
      <div class="cb-body cb-files">
        {files.slice(0, files.length > 3 ? 2 : 3).map((f, i) => (
          <div class="cb-file" key={f}>
            {it.fileIcons?.[i] ? <img src={it.fileIcons[i]} alt="" draggable={false} /> : <FileText size={16} />}
            <span>{fileName(f)}</span>
          </div>
        ))}
        {files.length > 3 && <div class="cb-file-more">还有 {files.length - 2} 个</div>}
        {files.length === 1 && <div class="cb-file-dir">{folderOf(files[0]!)}</div>}
      </div>
    );
  }
  const text = it.text ?? "";
  if (it.masked) {
    return (
      <div class="cb-body cb-masked">
        <span class="cb-mask-badge">
          <EyeOff size={12} /> {it.maskReason || "已打码"}
        </span>
        <div class="cb-mask-value">{it.maskedText || "••••••"}</div>
      </div>
    );
  }
  if (it.timestamp) {
    return (
      <div class="cb-body cb-ts">
        <div class="cb-ts-local">{it.timestamp}</div>
        <div class="cb-ts-raw">{text.trim()}</div>
      </div>
    );
  }
  if (look === "color") {
    const c = colorOf(text)!;
    return (
      <div class="cb-body cb-color">
        <span class="cb-swatch" style={{ background: c }} />
        <span class="cb-color-value">{c}</span>
      </div>
    );
  }
  if (look === "link") {
    const u = linkOf(text)!;
    return (
      <div class="cb-body cb-link">
        <div class="cb-link-host">
          {u.hostname.replace(/^www\./, "")}
          {it.cleanUrl && <span class="cb-clean-tag">含 {it.cleanRemoved} 个追踪参数</span>}
        </div>
        <div class="cb-link-url">{text.trim()}</div>
      </div>
    );
  }
  return <div class={`cb-body cb-text${look === "code" ? " is-code" : ""}`}>{text.slice(0, 600)}</div>;
}

/** 预览：盖在页面上的大卡片。文字全文、图片原图，左右键看前一条、后一条。 */
function Peek(props: {
  it: ClipView;
  ctx: FeatureCtx;
  compact?: boolean;
  position: string;
  onClose: () => void;
  onUse: () => void;
  onCopy: () => void;
  onFavorite: () => void;
  onToggleMask: () => void;
  onNote: () => void;
  onRemove: () => void;
  onMenu: (e: MouseEvent) => void;
}) {
  const { it, ctx, compact } = props;
  const look = lookOf(it);
  const [full, setFull] = useState<string | null>(null);
  const [actual, setActual] = useState(false);
  const [zoom, setZoom] = useState(1);
  const [canvasTone, setCanvasTone] = useState<"ambient" | "dark" | "checker">("ambient");
  const [revealed, setRevealed] = useState(false);
  useEffect(() => {
    setFull(null);
    setActual(false);
    setZoom(1);
    setRevealed(false);
    // 列表里的文字只带摘要，预览要全文。
    if (it.kind === "text" && (it.chars ?? 0) > LIST_TEXT_CAP) void Clips.text(it.id).then(setFull);
  }, [it.id]);
  const text = full ?? it.text ?? "";
  const showMasked = !!it.masked && !revealed;
  const color = !showMasked && look === "color" ? colorOf(text) : null;
  const zoomed = actual || zoom !== 1;
  const stepZoom = (delta: number) => {
    setActual(true);
    setZoom((z) => Math.round(Math.min(4, Math.max(0.25, z + delta)) * 100) / 100);
  };
  const resetZoom = () => {
    setActual(false);
    setZoom(1);
  };
  const toggleActual = () => {
    if (zoomed) resetZoom();
    else {
      setActual(true);
      setZoom(1);
    }
  };
  const imageStyle =
    zoomed && it.w
      ? { width: `${Math.round((it.w / devicePixelRatio) * zoom)}px` }
      : zoomed
        ? { transform: `scale(${zoom})`, transformOrigin: "top left" }
        : undefined;
  return (
    <div class="cb-peek" onMouseDown={(e) => e.target === e.currentTarget && props.onClose()}>
      <div class={`cb-peek-card is-${look}`} onContextMenu={props.onMenu}>
        <div class="cb-peek-head">
          <TypeTag look={look} />
          <span class="cb-peek-meta">
            {[metaOf(it), appName(it.app), it.when].filter(Boolean).join(" · ")}
          </span>
          <span class="fx-spacer" />
          {look === "image" && (
            <div class="cb-peek-zoom">
              <Btn small ghost icon title="缩小" onClick={() => stepZoom(-0.25)}>
                <ZoomOut size={13} />
              </Btn>
              <button
                type="button"
                class="cb-zoom-pill"
                title={zoomed ? "点击恢复适应窗口" : "点击切换到 1:1 原图大小"}
                onMouseDown={(e) => e.preventDefault()}
                onClick={toggleActual}
              >
                {zoomed ? `${Math.round(zoom * 100)}%` : "适应"}
              </button>
              <Btn small ghost icon title="放大" onClick={() => stepZoom(0.25)}>
                <ZoomIn size={13} />
              </Btn>
              <Btn
                small
                ghost
                icon
                title={zoomed ? "适应窗口" : "1:1 原始大小"}
                onClick={toggleActual}
              >
                {zoomed ? <Minimize2 size={13} /> : <Maximize2 size={13} />}
              </Btn>
              <button
                type="button"
                class="cb-tone-pill"
                title="切换图片预览背景（柔光 / 深色 / 透明格）"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => setCanvasTone((t) => (t === "ambient" ? "dark" : t === "dark" ? "checker" : "ambient"))}
              >
                {canvasTone === "ambient" ? "柔光" : canvasTone === "dark" ? "深底" : "网格"}
              </button>
            </div>
          )}
          <span class="cb-peek-pos">{props.position}</span>
          <Btn small ghost icon title="关闭（空格或 Esc）" onClick={props.onClose}>
            <X size={14} />
          </Btn>
        </div>
        {it.note && (
          <div class="cb-peek-note">
            <StickyNote size={13} />
            {it.note}
          </div>
        )}
        <div
          class={`cb-peek-body${zoomed ? " is-actual" : ""}${look === "image" ? ` tone-${canvasTone}` : ""}`}
          onWheel={(e) => {
            if (look === "image" && (e.metaKey || e.ctrlKey)) {
              e.preventDefault();
              stepZoom(e.deltaY < 0 ? 0.2 : -0.2);
            }
          }}
        >
          {look === "image" ? (
            <>
              {canvasTone === "ambient" && it.image && !zoomed && (
                <div class="cb-peek-ambient" aria-hidden="true" style={{ backgroundImage: `url(${JSON.stringify(it.image)})` }} />
              )}
              <img
                src={it.image}
                alt=""
                draggable={false}
                style={imageStyle}
                title={zoomed ? "点一下适应窗口（也可 ⌘/Ctrl+滚轮缩放）" : "点一下看原始大小（也可 ⌘/Ctrl+滚轮缩放）"}
                onClick={toggleActual}
              />
            </>
          ) : look === "files" ? (
            <div class="cb-peek-files">
              {(it.files ?? []).map((f, i) => (
                <div class="cb-peek-file" key={f}>
                  {it.fileIcons?.[i] ? <img src={it.fileIcons[i]} alt="" draggable={false} /> : <FileText size={18} />}
                  <div>
                    <div class="cb-peek-file-name">{fileName(f)}</div>
                    <div class="cb-peek-file-dir">{folderOf(f)}</div>
                  </div>
                </div>
              ))}
            </div>
          ) : color ? (
            <div class="cb-peek-color">
              <span class="cb-swatch" style={{ background: color }} />
              <code>{color}</code>
            </div>
          ) : showMasked ? (
            <div class="cb-peek-masked">
              <div class="cb-mask-badge">
                <ShieldAlert size={13} /> 已打码 · {it.maskReason || "敏感内容"}
              </div>
              <pre class="cb-peek-text is-code">{it.maskedText || "••••••"}</pre>
              <Btn small onClick={() => setRevealed(true)}>
                <Eye size={13} /> 临时查看明文
              </Btn>
            </div>
          ) : (
            <pre class={`cb-peek-text${look === "code" ? " is-code" : ""}`}>{text}</pre>
          )}
        </div>
        <div class="cb-peek-foot">
          {!compact && <span class="fx-meta">← → 上一条、下一条</span>}
          {!compact && <span class="fx-spacer" />}
          {compact ? (
            <>
              <Btn small ghost icon title={it.favorite ? "取消收藏" : "收藏"} on={it.favorite} onClick={props.onFavorite}>
                {it.favorite ? <StarOff size={14} /> : <Star size={14} />}
              </Btn>
              <button type="button" class="ui-btn is-small is-ghost is-icon" title="更多操作" onClick={props.onMenu}>
                <MoreHorizontal size={15} />
              </button>
              {it.kind === "text" && it.masked && revealed && (
                <Btn small ghost onClick={() => setRevealed(false)}>
                  <EyeOff size={14} /> 隐藏
                </Btn>
              )}
              <span class="fx-spacer" />
              <Btn small onClick={props.onCopy}>
                <Copy size={14} /> 复制
              </Btn>
              {!ctx.detached && (
                <Btn small primary onClick={props.onUse}>
                  <ClipboardPaste size={14} /> 粘贴
                </Btn>
              )}
            </>
          ) : (
            <>
              {it.kind === "text" && it.masked && revealed && (
                <Btn small ghost onClick={() => setRevealed(false)}>
                  <EyeOff size={14} /> 隐藏
                </Btn>
              )}
              {it.cleanUrl && (
                <Btn small ghost onClick={() => void Clips.copyText(it.cleanUrl!).then(() => ctx.toast("已复制清洗后的链接"))}>
                  <Link2 size={14} /> 去追踪复制
                </Btn>
              )}
              {it.timestamp && (
                <Btn small ghost onClick={() => void Clips.copyText(it.timestamp!).then(() => ctx.toast("已复制本地时间"))}>
                  <CalendarDays size={14} /> 复制时间
                </Btn>
              )}
              {it.kind === "text" && (
                <Btn small ghost icon title={`继续处理（${ctx.platform === "darwin" ? "⌘E" : "Ctrl+E"} 带回主搜索框）`} onClick={() => ctx.chain(text)}>
                  <Forward size={14} />
                </Btn>
              )}
              {it.kind === "text" && (
                <Btn small ghost icon title={it.masked ? "取消打码" : "设为打码"} on={it.masked} onClick={props.onToggleMask}>
                  {it.masked ? <Eye size={14} /> : <EyeOff size={14} />}
                </Btn>
              )}
              {it.kind === "text" && !it.masked && (
                <Btn
                  small
                  ghost
                  icon
                  title="贴成桌面便利贴（可随时编辑）"
                  onClick={() =>
                    void Sticky.createFromClip(it.id).then(
                      () => ctx.toast("已贴成桌面便利贴"),
                      (e: Error) => ctx.toast(e.message, true),
                    )
                  }
                >
                  <StickyNote size={14} />
                </Btn>
              )}
              {(it.kind === "image" || (it.kind === "text" && !it.masked)) && (
                <Btn
                  small
                  ghost
                  icon
                  title="贴图到屏幕（Snipaste 悬浮置顶）"
                  onClick={() =>
                    void PinShot.pinClip(it.id).then(
                      () => ctx.toast("已贴图到屏幕"),
                      (e: Error) => ctx.toast(e.message, true),
                    )
                  }
                >
                  <Pin size={14} />
                </Btn>
              )}
              <Btn small ghost icon title={it.favorite ? "取消收藏" : "收藏"} on={it.favorite} onClick={props.onFavorite}>
                {it.favorite ? <StarOff size={14} /> : <Star size={14} />}
              </Btn>
              <Btn small ghost icon title={it.note ? "修改备注" : "写备注"} onClick={props.onNote}>
                <StickyNote size={14} />
              </Btn>
              <Btn small ghost icon title="删除" onClick={props.onRemove}>
                <Trash2 size={14} />
              </Btn>
              <Btn small onClick={props.onCopy}>
                <Copy size={14} /> 复制
              </Btn>
              {!ctx.detached && (
                <Btn small primary onClick={props.onUse}>
                  <ClipboardPaste size={14} /> 粘贴
                </Btn>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
}
