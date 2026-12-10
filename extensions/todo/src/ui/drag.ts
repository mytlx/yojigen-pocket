/** 拖到了哪里：data-drop 的内容；落在任务行上时说明是前面还是后面。 */
export interface Drop {
  to: string;
  after: boolean;
}

/**
 * 用指针事件做的拖动（WebView 里原生拖放的图像和光标都不好控制）。
 * 移动超过几个像素才算开始，所以不影响点击。attr 指明找哪种落点，accept 可以拒绝。
 */
export function startDrag(e: PointerEvent, label: string, onDrop: (d: Drop) => void, attr = "drop", accept: (to: string) => boolean = () => true) {
  if (e.button !== 0 || !e.isPrimary) return;
  const x0 = e.clientX;
  const y0 = e.clientY;
  let ghost: HTMLElement | null = null;
  let over: HTMLElement | null = null;
  let drop: Drop | null = null;
  let scroll = 0;

  const mark = (el: HTMLElement | null, how: string) => {
    if (over && over !== el) delete over.dataset.over;
    over = el;
    if (el) el.dataset.over = how;
  };
  const move = (ev: PointerEvent) => {
    if (!ghost) {
      if (Math.hypot(ev.clientX - x0, ev.clientY - y0) < 5) return;
      ghost = document.createElement("div");
      ghost.className = "td-ghost";
      ghost.textContent = label;
      document.body.append(ghost);
      document.documentElement.classList.add("is-dragging");
      getSelection()?.removeAllRanges();
    }
    ev.preventDefault();
    ghost.style.transform = `translate(${ev.clientX + 10}px, ${ev.clientY + 6}px)`;
    const hit = document.elementFromPoint(ev.clientX, ev.clientY);
    const el = hit?.closest<HTMLElement>(`[data-${attr}]`) ?? null;
    const to = el?.getAttribute(`data-${attr}`) ?? "";
    if (!el || !accept(to)) {
      mark(null, "");
      drop = null;
    } else {
      const r = el.getBoundingClientRect();
      const after = ev.clientY > r.top + r.height / 2;
      drop = { to, after };
      mark(el, el.hasAttribute("data-line") ? (after ? "after" : "before") : "in");
    }
    // 靠近列表的上下边缘时自动滚动。
    const pane = hit?.closest<HTMLElement>("[data-scroll]");
    cancelAnimationFrame(scroll);
    if (pane) {
      const r = pane.getBoundingClientRect();
      const d = ev.clientY < r.top + 28 ? -6 : ev.clientY > r.bottom - 28 ? 6 : 0;
      const run = () => {
        pane.scrollTop += d;
        scroll = requestAnimationFrame(run);
      };
      if (d) run();
    }
  };
  const end = (ev: Event) => {
    cancelAnimationFrame(scroll);
    window.removeEventListener("pointermove", move);
    window.removeEventListener("pointerup", end);
    window.removeEventListener("pointercancel", end);
    window.removeEventListener("keydown", esc, true);
    if (!ghost) return;
    ghost.remove();
    document.documentElement.classList.remove("is-dragging");
    mark(null, "");
    // 松手的那一下不再当成点击。
    const eat = (c: Event) => c.stopPropagation();
    window.addEventListener("click", eat, { capture: true, once: true });
    setTimeout(() => window.removeEventListener("click", eat, true));
    if (ev.type === "pointerup" && drop) onDrop(drop);
  };
  const esc = (ev: KeyboardEvent) => {
    if (ev.key !== "Escape" || !ghost) return;
    ev.preventDefault();
    ev.stopImmediatePropagation();
    end(ev);
  };
  window.addEventListener("pointermove", move);
  window.addEventListener("pointerup", end);
  window.addEventListener("pointercancel", end);
  window.addEventListener("keydown", esc, true);
}
