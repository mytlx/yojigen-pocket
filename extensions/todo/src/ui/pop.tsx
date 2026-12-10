import { render, type ComponentChildren } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";

let host: HTMLDivElement | null = null;
let closed: (() => void) | undefined;

export const popOpen = () => host !== null;

export function closePop() {
  if (!host) return;
  render(null, host);
  host.remove();
  host = null;
  const done = closed;
  closed = undefined;
  done?.();
}

export type Anchor = Element | { x: number; y: number };

/** 在一个元素旁边弹出一块面板。点外面、按 Esc 关掉；关掉后焦点回到原来的地方。 */
export function openPop(anchor: Anchor, content: () => ComponentChildren, onClose?: () => void) {
  closePop();
  const back = document.activeElement as HTMLElement | null;
  const rect = anchor instanceof Element ? anchor.getBoundingClientRect() : new DOMRect(anchor.x, anchor.y, 0, 0);
  host = document.createElement("div");
  document.body.append(host);
  closed = () => {
    back?.isConnected && back.focus({ preventScroll: true });
    onClose?.();
  };
  render(<Pop rect={rect} content={content} />, host);
}

function Pop({ rect, content }: { rect: DOMRect; content: () => ComponentChildren }) {
  const box = useRef<HTMLDivElement>(null);
  const [place, setPlace] = useState({ left: rect.left, top: rect.bottom + 4 });
  useLayoutEffect(() => {
    const el = box.current!;
    const fit = () => {
      const w = el.offsetWidth;
      const h = el.offsetHeight;
      const below = rect.bottom + 4 + h <= innerHeight - 6;
      const above = rect.top - 4 - h >= 6;
      setPlace({
        left: Math.max(6, Math.min(rect.left, innerWidth - w - 6)),
        top: below ? rect.bottom + 4 : above ? rect.top - 4 - h : Math.max(6, innerHeight - h - 6),
      });
    };
    fit();
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  useEffect(() => {
    const away = (e: Event) => {
      const t = e.target as Element;
      if (!box.current?.contains(t) && !t.closest?.(".pk-ctx")) closePop();
    };
    const key = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.isComposing || document.querySelector(".pk-ctx")) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      closePop();
    };
    window.addEventListener("pointerdown", away, true);
    window.addEventListener("keydown", key, true);
    window.addEventListener("resize", closePop);
    return () => {
      window.removeEventListener("pointerdown", away, true);
      window.removeEventListener("keydown", key, true);
      window.removeEventListener("resize", closePop);
    };
  }, []);
  return (
    <div class="td-pop" ref={box} role="dialog" style={{ left: `${place.left}px`, top: `${place.top}px` }}>
      {content()}
    </div>
  );
}
