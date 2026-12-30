import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import type { Item, Preview } from "../mygo";
import { Icon } from "../shared/icons";
import { Pin } from "lucide-preact";
import { FilePreview } from "../shared/filepreview";

/** 把命中的字符高亮。 */
function Highlighted({ text, positions }: { text: string; positions?: number[] }) {
  if (!positions?.length) return <>{text}</>;
  const set = new Set(positions);
  const out: preact.ComponentChildren[] = [];
  let run = "";
  let runHit = false;
  Array.from(text).forEach((ch, i) => {
    const hit = set.has(i);
    if (hit !== runHit && run) {
      out.push(runHit ? <mark>{run}</mark> : run);
      run = "";
    }
    run += ch;
    runHit = hit;
  });
  if (run) out.push(runHit ? <mark>{run}</mark> : run);
  return <>{out}</>;
}

// 窗口出现或列表变化时，指针没动 WebKit 也会发 mousemove。只有指针真的移动才改变选中项，
// 否则键盘选中的行会被静止的指针抢走。
let lastPointer: { x: number; y: number } | null = null;
function pointerMoved(e: MouseEvent) {
  const moved = lastPointer !== null && (lastPointer.x !== e.screenX || lastPointer.y !== e.screenY);
  lastPointer = { x: e.screenX, y: e.screenY };
  return moved;
}

interface ListProps {
  items: Item[];
  selected: number;
  onSelect: (i: number) => void;
  onRun: (i: number) => void;
  onActions: (i: number, at: { x: number; y: number }) => void;
  modHeld: boolean;
  indexLabel: string;
}

/**
 * 选中块：一个独立的底块滑到选中的那一行，带回弹。
 * 换了一批结果（打字）时直接跳过去，只有上下移动选择时才滑动，免得打字时晃眼。
 */
function useCursor(selected: number, items: Item[], container: preact.RefObject<HTMLElement>, selector: string, grid = false, layoutKey?: string | number) {
  const cursor = useRef<HTMLDivElement>(null);
  const lastItems = useRef(items);
  const lastLayout = useRef(layoutKey);
  useLayoutEffect(() => {
    const el = cursor.current;
    const target = container.current?.querySelectorAll<HTMLElement>(selector)[selected];
    if (!el || !target) {
      if (el) el.style.opacity = "0";
      return;
    }
    const jump = lastItems.current !== items || lastLayout.current !== layoutKey;
    lastItems.current = items;
    lastLayout.current = layoutKey;
    el.classList.toggle("is-instant", jump);
    el.style.opacity = "1";
    el.style.height = `${target.offsetHeight}px`;
    if (grid) el.style.width = `${target.offsetWidth}px`;
    el.style.transform = `translate(${grid ? target.offsetLeft : 0}px, ${target.offsetTop}px)`;
    if (jump) void el.offsetWidth; // 立即生效，再恢复过渡
    if (jump) requestAnimationFrame(() => el.classList.remove("is-instant"));
  }, [selected, items, layoutKey]);
  return cursor;
}

export function Results(props: ListProps & { done: boolean; showSource: boolean; showPreview: boolean; showMeta: boolean }) {
  const { items, selected, onSelect, onRun, onActions, modHeld, indexLabel, done, showSource, showPreview, showMeta } = props;
  const current = items[selected];
  // 文件有预览区和属性区两个开关，开着任意一个就显示右侧；其他内容只看预览的开关。
  const isFile = current?.preview?.type === "file";
  const preview = (isFile ? showPreview || showMeta : showPreview) ? current?.preview : undefined;
  const list = useRef<HTMLDivElement>(null);
  const cursor = useCursor(selected, items, list, ".pk-row");

  if (items.length === 0) {
    return <div class="pk-empty">{done ? "没有找到结果" : "正在搜索…"}</div>;
  }
  return (
    <div class={`pk-results${preview ? " has-preview" : ""}`}>
      <div id="pk-results-list" class="pk-list" role="listbox" ref={list}>
        <div class="pk-cursor" ref={cursor} />
        {items.map((item, i) => (
          <div
            key={item.id}
            id={`pk-opt-${i}`}
            role="option"
            aria-selected={i === selected}
            class={`pk-row${i === selected ? " is-selected" : ""}${item.error ? " is-error" : ""}`}
            onMouseMove={(e) => pointerMoved(e) && i !== selected && onSelect(i)}
            onClick={() => onRun(i)}
            onContextMenu={(e) => {
              e.preventDefault();
              onActions(i, { x: e.clientX, y: e.clientY });
            }}
          >
            <Icon icon={item.icon} size={rowIcon} />
            <div class="pk-row-text">
              <div class="pk-row-title">
                <Highlighted text={item.title} positions={item.highlights} />
              </div>
              {item.subtitle && <div class="pk-row-subtitle">{item.subtitle}</div>}
            </div>
            <div class="pk-row-meta">
              {item.pinned && <Pin class="pk-row-pin" size={13} strokeWidth={2} />}
              {modHeld && i < 9 ? (
                <span class="pk-row-index">
                  <kbd>{indexLabel}</kbd>
                  <kbd>{i + 1}</kbd>
                </span>
              ) : (
                showSource && !preview && item.sourceLabel && <span class="pk-row-badge">{item.sourceLabel}</span>
              )}
            </div>
          </div>
        ))}
      </div>
      {preview &&
        (isFile ? (
          <div class="pk-preview" key={current!.id}>
            <FilePreview path={preview.text ?? ""} showPreview={showPreview} showMeta={showMeta} />
          </div>
        ) : (
          <PreviewPane key={current!.id} preview={preview} />
        ))}
    </div>
  );
}

const rowIcon = 30;

function PreviewPane({ preview }: { preview: Preview }) {
  return (
    <div class="pk-preview">
      {preview.type === "image" && (
        <div class="pk-preview-image">
          <img src={preview.url} alt="" draggable={false} />
        </div>
      )}
      {(preview.type === "text" || preview.type === "code") && <pre class={`pk-preview-text${preview.type === "code" ? " is-code" : ""}`}>{preview.text}</pre>}
      {preview.info && <div class="pk-preview-info">{preview.info}</div>}
    </div>
  );
}

/** 拖动固定的图标时的状态。位置都相对首页网格，格子都一样大，开始拖时量一次就够。 */
interface TileDrag {
  id: string;
  from: number;
  to: number;
  slots: { left: number; top: number }[];
  grab: { x: number; y: number }; // 按下的点在图标里的位置
  origin: { left: number; top: number }; // 网格在窗口里的位置
  pointer: { x: number; y: number };
}

function moveItem<T>(list: T[], from: number, to: number): T[] {
  const out = list.slice();
  const [it] = out.splice(from, 1);
  out.splice(to, 0, it!);
  return out;
}

/**
 * 首页：没有固定项时只展示常用图标；有固定项时分为「常用（上）」与「已固定（下）」两区。
 * 固定的几个可以拖动调整顺序：只在固定区里换位置，拖到常用区上面算放到最近的固定位置；
 * 拖动时 Esc 取消。
 */
export function Home({
  items,
  selected,
  onSelect,
  onRun,
  onActions,
  onReorder,
  totalPins,
  pinsExpanded,
  onTogglePins,
  columns,
  panelWidth,
  modHeld,
  indexLabel,
}: ListProps & {
  onReorder?: (items: Item[], index: number) => void;
  totalPins?: number;
  pinsExpanded?: boolean;
  onTogglePins?: () => void;
  columns?: number;
  panelWidth?: number;
}) {
  const grid = useRef<HTMLDivElement>(null);
  const [drag, setDrag] = useState<TileDrag | null>(null);
  const dragRef = useRef<TileDrag | null>(null);
  const settle = useRef<{ id: string; x: number; y: number } | null>(null);
  const lastOrder = useRef<string[]>([]);
  const stopListening = useRef<(() => void) | null>(null);
  // 拖动的监听挂在按下那一刻；用 ref 拿最新的列表和回调，免得拿到按下时的旧值。
  const latest = useRef({ items, onReorder });
  latest.current = { items, onReorder };
  const shown = drag ? moveItem(items, drag.from, drag.to) : items;
  const cols = Math.max(1, columns ?? 8);
  const cursor = useCursor(selected, items, grid, ".pk-tile", true, panelWidth);
  const pinStart = items.findIndex((it) => it.pinned);
  const hasPins = pinStart >= 0;
  const hasFrequent = pinStart !== 0 && items.length > 0;
  const pinnedCount = hasPins ? items.length - pinStart : 0;
  const canTogglePins = Boolean(onTogglePins && totalPins && totalPins > cols);
  const gridStyle = { gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` };

  const tileEls = () => Array.from(grid.current?.querySelectorAll<HTMLElement>(".pk-tile") ?? []);
  const offsetOf = (d: TileDrag) => {
    const rect = grid.current?.getBoundingClientRect();
    const ox = rect?.left ?? d.origin.left;
    const oy = rect?.top ?? d.origin.top;
    return {
      x: d.pointer.x - ox - d.grab.x - d.slots[d.to]!.left,
      y: d.pointer.y - oy - d.grab.y - d.slots[d.to]!.top,
    };
  };
  const follow = (d: TileDrag) => {
    const el = tileEls()[d.to];
    if (!el) return;
    const o = offsetOf(d);
    el.style.transform = `translate(${o.x}px, ${o.y}px) scale(1.06)`;
  };

  // 换了位置：被拖的那个跟着指针，别的图标从原来的格子滑到新格子。
  useLayoutEffect(() => {
    const els = tileEls();
    const ids = shown.map((it) => it.id);
    const before = lastOrder.current;
    lastOrder.current = ids;
    const d = dragRef.current;
    const slots = d?.slots;
    if (d) follow(d);
    if (slots && before.length === ids.length) {
      ids.forEach((id, i) => {
        const was = before.indexOf(id);
        if (id === d!.id || was < 0 || was === i || !slots[was] || !slots[i]) return;
        els[i]?.animate([{ transform: `translate(${slots[was]!.left - slots[i]!.left}px, ${slots[was]!.top - slots[i]!.top}px)` }, { transform: "none" }], {
          duration: 220,
          easing: "cubic-bezier(0.2, 0.8, 0.2, 1)",
        });
      });
    }
    // 松手：从指针下面落回格子里。
    const s = settle.current;
    if (!d && s) {
      settle.current = null;
      const el = els[ids.indexOf(s.id)];
      if (el) {
        el.style.transform = "";
        el.animate([{ transform: `translate(${s.x}px, ${s.y}px) scale(1.06)` }, { transform: "none" }], { duration: 240, easing: "cubic-bezier(0.2, 0.8, 0.2, 1)" });
      }
    }
  });

  useEffect(
    () => () => {
      stopListening.current?.();
      dragRef.current = null;
    },
    [],
  );

  function endDrag(cancel: boolean) {
    const d = dragRef.current;
    dragRef.current = null;
    if (!d) return;
    if (cancel) d.to = d.from;
    settle.current = { id: d.id, ...offsetOf(d) };
    setDrag(null);
    const { items: now, onReorder: save } = latest.current;
    // 拖的过程中列表换过（比如首页刷新了）就不算数。
    if (d.to !== d.from && now[d.from]?.id === d.id) save?.(moveItem(now, d.from, d.to), d.to);
  }

  function startPress(e: MouseEvent, index: number) {
    if (e.button !== 0 || !onReorder || !items[index]?.pinned || pinnedCount < 2) return;
    e.preventDefault(); // 不选中文字、不拖出图片，焦点留在搜索框
    const start = { x: e.clientX, y: e.clientY };
    let cancelled = false; // 按了 Esc：这次按住就作废，直到松开
    const move = (ev: MouseEvent) => {
      if (cancelled) return;
      let d = dragRef.current;
      const begin = !d;
      if (!d) {
        if (Math.hypot(ev.clientX - start.x, ev.clientY - start.y) < 4) return;
        const box = grid.current!.getBoundingClientRect();
        const slots = tileEls().map((el) => ({ left: el.offsetLeft, top: el.offsetTop }));
        const own = slots[index]!;
        d = {
          id: items[index]!.id,
          from: index,
          to: index,
          slots,
          grab: { x: start.x - box.left - own.left, y: start.y - box.top - own.top },
          origin: { left: box.left, top: box.top },
          pointer: start,
        };
        dragRef.current = d;
      }
      d.pointer = { x: ev.clientX, y: ev.clientY };
      // 落在哪一格：只在固定区里找离指针最近的格子，拖到常用区上面时吸附到最近的固定格。
      const rect = grid.current?.getBoundingClientRect();
      const ox = rect?.left ?? d.origin.left;
      const oy = rect?.top ?? d.origin.top;
      const tile = tileEls()[pinStart];
      const w = tile?.offsetWidth ?? 0;
      const h = tile?.offsetHeight ?? 0;
      const px = ev.clientX - ox;
      const py = ev.clientY - oy;
      let to = d.to;
      let best = Infinity;
      for (let i = pinStart; i < d.slots.length; i++) {
        const s = d.slots[i]!;
        const dist = Math.hypot(s.left + w / 2 - px, s.top + h / 2 - py);
        if (dist < best) {
          best = dist;
          to = i;
        }
      }
      if (begin || to !== d.to) {
        d.to = to;
        setDrag({ ...d });
      } else follow(d);
    };
    const up = () => {
      const dragged = cancelled || !!dragRef.current;
      endDrag(false);
      stopListening.current?.();
      // 拖过（或按 Esc 取消了）再松手，浏览器还会补一个 click，别让它把图标打开。
      if (dragged) {
        const swallow = (ev: Event) => {
          ev.stopPropagation();
          ev.preventDefault();
        };
        window.addEventListener("click", swallow, { capture: true, once: true });
        setTimeout(() => window.removeEventListener("click", swallow, true), 0);
      }
    };
    const key = (ev: KeyboardEvent) => {
      if (ev.key !== "Escape" || !dragRef.current) return;
      ev.preventDefault();
      ev.stopPropagation();
      cancelled = true;
      endDrag(true);
    };
    window.addEventListener("mousemove", move, true);
    window.addEventListener("mouseup", up, true);
    window.addEventListener("keydown", key, true);
    stopListening.current?.();
    stopListening.current = () => {
      window.removeEventListener("mousemove", move, true);
      window.removeEventListener("mouseup", up, true);
      window.removeEventListener("keydown", key, true);
      stopListening.current = null;
    };
  }

  const renderTile = (item: Item, i: number) => (
    <div
      key={item.id}
      id={`pk-opt-${i}`}
      role="option"
      aria-selected={!drag && i === selected}
      class={`pk-tile${!drag && i === selected ? " is-selected" : ""}${drag?.id === item.id ? " is-dragged" : ""}${item.pinned && onReorder && pinnedCount > 1 ? " is-movable" : ""}`}
      title={item.subtitle ? `${item.title}\n${item.subtitle}` : item.title}
      onMouseDown={(e) => startPress(e, i)}
      onMouseMove={(e) => pointerMoved(e) && !dragRef.current && i !== selected && onSelect(i)}
      onClick={() => !dragRef.current && onRun(i)}
      onContextMenu={(e) => {
        e.preventDefault();
        if (!dragRef.current) onActions(i, { x: e.clientX, y: e.clientY });
      }}
    >
      <Icon icon={item.icon} size={42} />
      <div class="pk-tile-title">{item.title}</div>
      {modHeld && !drag && i < 9 && (
        <span class="pk-tile-index">
          <kbd>{indexLabel}</kbd>
          <kbd>{i + 1}</kbd>
        </span>
      )}
    </div>
  );

  if (items.length === 0) {
    return <div class="pk-empty">输入内容开始搜索。常用的项目会出现在这里。</div>;
  }
  return (
    <div id="pk-results-list" class={`pk-home${drag ? " is-dragging" : ""}`} role="listbox">
      <div class="pk-home-stage" ref={grid}>
        <div class="pk-cursor is-tile" ref={cursor} />
        {hasPins ? (
          <>
            {hasFrequent && (
              <div class="pk-home-grid" style={gridStyle}>{shown.slice(0, pinStart).map((item, i) => renderTile(item, i))}</div>
            )}
            <div class={`pk-home-head is-pinned${hasFrequent ? "" : " is-first"}`}>
              <span class="pk-home-title">已固定</span>
              {canTogglePins && (
                <button
                  type="button"
                  tabIndex={-1}
                  class="pk-home-toggle"
                  onClick={onTogglePins}
                >
                  {pinsExpanded ? "收起" : `展开 (${totalPins})`}
                </button>
              )}
            </div>
            <div class="pk-home-grid" style={gridStyle}>{shown.slice(pinStart).map((item, idx) => renderTile(item, pinStart + idx))}</div>
          </>
        ) : (
          <div class="pk-home-grid" style={gridStyle}>{shown.map((item, i) => renderTile(item, i))}</div>
        )}
      </div>
    </div>
  );
}
