import { render, type ComponentChildren } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { Check } from "lucide-preact";
import "./menu.css";

/** 菜单里的一项。`"-"` 是分隔线，只有 title 的是一行小标题。 */
export type MenuEntry =
  | "-"
  | { title: string }
  | {
      label: string;
      icon?: ComponentChildren;
      /** 右侧的快捷键提示。 */
      hint?: string;
      danger?: boolean;
      disabled?: boolean;
      /** 有值时是勾选项（排序方式、开关）。 */
      checked?: boolean;
      /** 危险的操作：第一次点变成这句话，再点一次才执行。 */
      confirm?: string;
      onSelect: () => void;
    };

type MenuAction = Extract<MenuEntry, { label: string }>;
const isAction = (e: MenuEntry): e is MenuAction => typeof e === "object" && "label" in e;

/** 去掉条件拼接留下的空位，以及开头、结尾和连续的分隔线。 */
export function tidyMenu(entries: (MenuEntry | false | null | undefined | "")[]): MenuEntry[] {
  const out: MenuEntry[] = [];
  for (const e of entries) {
    if (!e) continue;
    if (e === "-" && (out.length === 0 || out[out.length - 1] === "-")) continue;
    out.push(e);
  }
  while (out[out.length - 1] === "-") out.pop();
  return out;
}

let host: HTMLDivElement | null = null;
let onClosed: (() => void) | undefined;

/** 菜单开着吗？页面级的快捷键要先看一眼，开着就让给菜单。 */
export const menuOpen = () => host !== null;

export function closeMenu() {
  if (!host) return;
  render(null, host);
  host.remove();
  host = null;
  const done = onClosed;
  onClosed = undefined;
  done?.();
}

/**
 * 在某个位置弹出菜单。画在 body 上：页面切换动画里带 transform，画在里面的话 fixed 会按动画元素定位。
 * 不抢焦点，键盘（↑ ↓ 回车 Esc，以及打首字）在捕获阶段接管，关掉之后焦点还在原来的输入框里。
 */
export function showMenu(at: { x: number; y: number }, entries: (MenuEntry | false | null | undefined | "")[], opts: { keyboard?: boolean; onClose?: () => void } = {}) {
  closeMenu();
  const list = tidyMenu(entries);
  if (!list.some(isAction)) return;
  host = document.createElement("div");
  host.className = "pk-ctx-host";
  document.body.append(host);
  onClosed = opts.onClose;
  render(<Menu x={at.x} y={at.y} entries={list} keyboard={!!opts.keyboard} />, host);
}

/** 右键事件直接弹菜单：拦下系统自带的那个。 */
export function showMenuAt(e: MouseEvent, entries: (MenuEntry | false | null | undefined | "")[], onClose?: () => void) {
  e.preventDefault();
  e.stopPropagation();
  showMenu({ x: e.clientX, y: e.clientY }, entries, { onClose });
}

function Menu({ x, y, entries, keyboard }: { x: number; y: number; entries: MenuEntry[]; keyboard: boolean }) {
  const usable = entries.map((e, i) => (isAction(e) && !e.disabled ? i : -1)).filter((i) => i >= 0);
  const [active, setActive] = useState(keyboard ? (usable[0] ?? -1) : -1);
  const [asking, setAsking] = useState(-1);
  const box = useRef<HTMLDivElement>(null);
  const [place, setPlace] = useState({ left: x, top: y });
  const latest = useRef({ active, asking });
  latest.current = { active, asking };

  useLayoutEffect(() => {
    const r = box.current?.getBoundingClientRect();
    if (!r) return;
    // 用 offset 尺寸：弹出动画刚开始时 getBoundingClientRect 量到的是缩小的。
    const w = box.current!.offsetWidth;
    const h = box.current!.offsetHeight;
    setPlace({ left: Math.max(6, Math.min(x, window.innerWidth - w - 6)), top: Math.max(6, Math.min(y, window.innerHeight - h - 6)) });
  }, [x, y]);

  useLayoutEffect(() => {
    const el = box.current;
    const row = el?.querySelector<HTMLElement>(".is-active");
    if (!el || !row) return;
    if (row.offsetTop < el.scrollTop) el.scrollTop = row.offsetTop - 4;
    else if (row.offsetTop + row.offsetHeight > el.scrollTop + el.clientHeight) el.scrollTop = row.offsetTop + row.offsetHeight - el.clientHeight + 4;
  }, [active]);

  const choose = (i: number) => {
    const e = entries[i];
    if (!e || !isAction(e) || e.disabled) return;
    if (e.confirm && latest.current.asking !== i) {
      setAsking(i);
      setActive(i);
      return;
    }
    closeMenu();
    e.onSelect();
  };

  useEffect(() => {
    const step = (d: number) => {
      const at = usable.indexOf(latest.current.active);
      const next = at < 0 ? (d > 0 ? 0 : usable.length - 1) : (at + d + usable.length) % usable.length;
      setActive(usable[next] ?? -1);
      setAsking(-1);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      if (["Shift", "Control", "Alt", "Meta"].includes(e.key)) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      if (e.key === "Escape" || e.key === "Tab" || ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k")) closeMenu();
      else if (e.key === "ArrowDown") step(1);
      else if (e.key === "ArrowUp") step(-1);
      else if (e.key === "Home") setActive(usable[0] ?? -1);
      else if (e.key === "End") setActive(usable[usable.length - 1] ?? -1);
      else if (e.key === "Enter" || e.key === " ") choose(latest.current.active);
      else if (/^[1-9]$/.test(e.key)) choose(usable[Number(e.key) - 1] ?? -1);
    };
    const away = (e: Event) => {
      if (box.current?.contains(e.target as Node)) return;
      // 点菜单外面只是关菜单，不会误触下面的东西；右键则放过去，直接换成那里的菜单。
      if ((e as MouseEvent).button === 0) {
        e.preventDefault();
        e.stopPropagation();
        window.addEventListener("click", (c) => c.stopPropagation(), { capture: true, once: true });
        setTimeout(closeMenu);
      } else closeMenu();
    };
    const close = () => closeMenu();
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("mousedown", away, true);
    window.addEventListener("blur", close);
    window.addEventListener("resize", close);
    return () => {
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("mousedown", away, true);
      window.removeEventListener("blur", close);
      window.removeEventListener("resize", close);
    };
  }, []);

  return (
    <div class="pk-ctx" ref={box} role="menu" style={{ left: `${place.left}px`, top: `${place.top}px` }} onContextMenu={(e) => e.preventDefault()}>
      {entries.map((e, i) =>
        e === "-" ? (
          <div key={i} class="pk-ctx-sep" />
        ) : !isAction(e) ? (
          <div key={i} class="pk-ctx-title">{e.title}</div>
        ) : (
          <button
            key={i}
            type="button"
            role={e.checked === undefined ? "menuitem" : "menuitemcheckbox"}
            aria-checked={e.checked}
            tabIndex={-1}
            class={`pk-ctx-item${i === active ? " is-active" : ""}${e.danger ? " is-danger" : ""}${asking === i ? " is-asking" : ""}`}
            disabled={e.disabled}
            onMouseDown={(ev) => ev.preventDefault()}
            onMouseMove={() => i !== latest.current.active && (setActive(i), setAsking(-1))}
            onClick={() => choose(i)}
          >
            <span class="pk-ctx-icon">{e.checked ? <Check size={14} strokeWidth={2.4} /> : e.icon}</span>
            <span class="pk-ctx-label">{asking === i ? e.confirm : e.label}</span>
            {e.hint && asking !== i && <kbd>{e.hint}</kbd>}
          </button>
        ),
      )}
    </div>
  );
}
