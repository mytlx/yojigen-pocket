import type { ComponentChildren } from "preact";
import { useLayoutEffect, useRef } from "preact/hooks";
import {
  Code2,
  ListTree,
  Minimize2,
  Pencil,
  Plus,
  Quote,
  Sparkles,
  Unlink,
  X,
} from "lucide-preact";
import type { Mode } from "./document";

/**
 * 选中块跟着选中项移动，像一滴液体：往右移时右边先到、左边慢一拍跟上（往左反过来），
 * 中途被拉长，落定时回弹一下。第一次出现、容器尺寸变化时直接就位，不播动画。
 */
function useSlidingThumb(
  containerRef: preact.RefObject<HTMLElement>,
  thumbRef: preact.RefObject<HTMLElement>,
  selector: string,
  deps: unknown[],
) {
  const last = useRef<{ left: number; width: number } | null>(null);
  useLayoutEffect(() => {
    const box = containerRef.current;
    const thumb = thumbRef.current;
    if (!box || !thumb) return;
    const place = (instant: boolean) => {
      const target = box.querySelector<HTMLElement>(selector);
      if (!target) {
        thumb.style.opacity = "0";
        last.current = null;
        return;
      }
      const left = target.offsetLeft;
      const width = target.offsetWidth;
      const prev = last.current;
      if (instant || !prev) {
        thumb.style.transition = "none";
      } else if (left !== prev.left || width !== prev.width) {
        const lead = "300ms var(--jx-soft, ease-out)";
        const trail = "560ms var(--jx-soft, ease-out) 50ms";
        const toRight = left + width / 2 > prev.left + prev.width / 2;
        thumb.style.transition = [
          `left ${toRight ? trail : lead}`,
          `right ${toRight ? lead : trail}`,
          "top 300ms ease",
          "height 300ms ease",
          "opacity 160ms",
        ].join(", ");
      }
      thumb.style.opacity = "1";
      thumb.style.left = `${left}px`;
      thumb.style.right = `${box.clientWidth - left - width}px`;
      thumb.style.width = "auto";
      thumb.style.top = `${target.offsetTop}px`;
      thumb.style.height = `${target.offsetHeight}px`;
      if (instant || !prev) {
        void thumb.offsetWidth;
        thumb.style.transition = "";
      }
      last.current = { left, width };
    };
    place(false);
    if (typeof ResizeObserver === "undefined") return;
    // ResizeObserver 开始观察时会先回调一次：尺寸没变就别管，否则会把刚开始的动画打断（以前的滑块就是这样一直不动）。
    let size = `${box.clientWidth}x${box.clientHeight}`;
    const ro = new ResizeObserver(() => {
      const now = `${box.clientWidth}x${box.clientHeight}`;
      if (now === size) return;
      size = now;
      place(true);
    });
    ro.observe(box);
    return () => ro.disconnect();
  }, deps);
}

const modeGlyph: Record<Mode, ComponentChildren> = {
  tree: <ListTree size={13} />,
  format: <Sparkles size={13} />,
  minify: <Minimize2 size={13} />,
  escape: <Quote size={13} />,
  unescape: <Unlink size={13} />,
  xml: <Code2 size={13} />,
};

export function SlidingModes({
  mode,
  modes,
  onChange,
}: {
  mode: Mode;
  modes: Record<Mode, string>;
  onChange: (m: Mode) => void;
}) {
  const boxRef = useRef<HTMLDivElement>(null);
  const thumbRef = useRef<HTMLSpanElement>(null);
  const keys = Object.keys(modes) as Mode[];
  useSlidingThumb(boxRef, thumbRef, 'button[aria-pressed="true"]', [mode]);

  return (
    <div class="jx-modes" role="tablist" aria-label="处理模式" ref={boxRef}>
      <span class="jx-modes-thumb" aria-hidden="true" ref={thumbRef} />
      {keys.map((m) => (
        <button
          type="button"
          key={m}
          role="tab"
          aria-selected={mode === m}
          aria-pressed={mode === m}
          onClick={() => onChange(m)}
        >
          <span class="jx-mode-ic" aria-hidden="true">
            {modeGlyph[m]}
          </span>
          <span>{modes[m]}</span>
        </button>
      ))}
    </div>
  );
}

export interface TabItem {
  id: number;
  name: string;
  initial: string;
}

export type TabHealth = "empty" | "valid" | "error";

export function SlidingTabs({
  tabs,
  active,
  rename,
  health,
  onSelect,
  onStartRename,
  onCommitRename,
  onClose,
  onAdd,
}: {
  tabs: TabItem[];
  active: number;
  rename: number;
  health: Record<number, TabHealth>;
  onSelect: (id: number) => void;
  onStartRename: (id: number) => void;
  onCommitRename: (id: number, name: string) => void;
  onClose: (id: number) => void;
  onAdd: () => void;
}) {
  const navRef = useRef<HTMLElement>(null);
  const thumbRef = useRef<HTMLSpanElement>(null);
  useSlidingThumb(navRef, thumbRef, ".jx-tab.current", [
    active,
    rename,
    tabs.map((t) => `${t.id}:${t.name}`).join("|"),
  ]);

  useLayoutEffect(() => {
    const el = navRef.current?.querySelector<HTMLElement>(".jx-tab.current");
    el?.scrollIntoView({ block: "nearest", inline: "nearest", behavior: "smooth" });
  }, [active]);

  return (
    <nav class="jx-tabs" aria-label="JSON 文档" ref={navRef}>
      <span class="jx-tabs-thumb" aria-hidden="true" ref={thumbRef} />
      {tabs.map((t) => {
        const isCurrent = active === t.id;
        const st = health[t.id] ?? (t.initial.trim() ? "valid" : "empty");
        return (
          <div key={t.id} class={"jx-tab" + (isCurrent ? " current" : "")}>
            <span
              class={`jx-tab-dot is-${st}`}
              title={
                st === "error"
                  ? "存在语法错误"
                  : st === "valid"
                    ? "JSON 有效"
                    : "空白文档"
              }
            />
            {rename === t.id ? (
              <input
                ref={(node) => {
                  if (node && document.activeElement !== node) {
                    node.focus();
                    node.select();
                  }
                }}
                aria-label="标签名称"
                defaultValue={t.name}
                onFocus={(e) => e.currentTarget.select()}
                onBlur={(e) => {
                  const name = e.currentTarget.value.trim() || t.name;
                  onCommitRename(t.id, name);
                }}
                onKeyDown={(e) => {
                  if (e.key === "Enter") e.currentTarget.blur();
                  if (e.key === "Escape") {
                    e.stopPropagation();
                    e.currentTarget.value = t.name;
                    e.currentTarget.blur();
                  }
                }}
              />
            ) : (
              <button
                type="button"
                class="jx-tab-label"
                onClick={() => onSelect(t.id)}
                onDblClick={() => onStartRename(t.id)}
              >
                {t.name}
              </button>
            )}
            {isCurrent && rename !== t.id && (
              <button
                type="button"
                class="jx-tab-act"
                title="重命名标签"
                onClick={() => onStartRename(t.id)}
              >
                <Pencil size={11} />
              </button>
            )}
            {tabs.length > 1 && (
              <button
                type="button"
                class="jx-tab-act is-close"
                title={"关闭 " + t.name}
                onClick={() => onClose(t.id)}
              >
                <X size={12} />
              </button>
            )}
          </div>
        );
      })}
      <button
        type="button"
        class="jx-tab-add"
        title="新建标签"
        aria-label="新建标签"
        onClick={onAdd}
      >
        <Plus size={14} />
      </button>
    </nav>
  );
}

export function SlidingSwitch({
  checked,
  label,
  title,
  onChange,
}: {
  checked: boolean;
  label: string;
  title?: string;
  onChange: (next: boolean) => void;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      class={"jx-switch-pill" + (checked ? " is-on" : "")}
      title={title}
      onClick={() => onChange(!checked)}
    >
      <span class="jx-switch-track" aria-hidden="true">
        <span class="jx-switch-knob" />
      </span>
      <span class="jx-switch-text">{label}</span>
    </button>
  );
}

export function SlidingScope({
  scope,
  treeAvailable,
  options,
  onSelect,
}: {
  scope: "text" | "node";
  treeAvailable: boolean;
  options: { key: "text" | "node"; label: string; icon: ComponentChildren }[];
  onSelect: (k: "text" | "node") => void;
}) {
  const boxRef = useRef<HTMLDivElement>(null);
  const thumbRef = useRef<HTMLSpanElement>(null);
  useSlidingThumb(boxRef, thumbRef, 'button[aria-pressed="true"]', [
    scope,
    treeAvailable,
  ]);

  return (
    <div class="jx-searchmodes" ref={boxRef}>
      <span class="jx-searchmodes-thumb" aria-hidden="true" ref={thumbRef} />
      {options.map((o) => (
        <button
          type="button"
          key={o.key}
          aria-pressed={o.key === scope}
          disabled={o.key === "node" && !treeAvailable}
          onClick={() => onSelect(o.key)}
        >
          {o.icon}
          <span>{o.label}</span>
        </button>
      ))}
    </div>
  );
}
