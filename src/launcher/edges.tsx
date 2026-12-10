import { useRef } from "preact/hooks";
import { Windows } from "../mygo";

const edges = ["n", "s", "w", "e", "nw", "ne", "sw", "se"] as const;

/**
 * 主窗口边缘的拖动条：打开着能分离的页面时，拖边缘就是调整大小（和 uTools 一样）。
 * 拖的时候主窗口跟着变，松手后由 onDone 换成同样位置、同样大小的独立窗口。
 */
export function ResizeEdges({ onStart, onDone, onCancel }: { onStart: () => void; onDone: () => void; onCancel: () => void }) {
  const drag = useRef<{ pointer: number; edge: string; x: number; y: number; dx: number; dy: number; frame: number; ready?: Promise<void> }>();

  const move = (d: NonNullable<typeof drag.current>) => d.ready?.then(() => Windows.resizeMove(d.edge, d.dx, d.dy));

  const finish = (ok: boolean) => {
    const d = drag.current;
    drag.current = undefined;
    if (!d) return;
    cancelAnimationFrame(d.frame);
    if (!d.ready) return; // 只是点了一下
    if (ok && (d.dx || d.dy)) void move(d)?.then(onDone);
    else void d.ready.then(() => Windows.resizeCancel()).then(onCancel);
  };

  return (
    <>
      {edges.map((edge) => (
        <div
          key={edge}
          class={`pk-edge is-${edge}`}
          aria-hidden="true"
          onPointerDown={(e) => {
            if (e.button !== 0 || drag.current) return;
            e.preventDefault();
            e.currentTarget.setPointerCapture(e.pointerId);
            drag.current = { pointer: e.pointerId, edge, x: e.screenX, y: e.screenY, dx: 0, dy: 0, frame: 0 };
          }}
          onPointerMove={(e) => {
            const d = drag.current;
            if (!d || d.pointer !== e.pointerId) return;
            d.dx = /[we]/.test(d.edge) ? Math.round(e.screenX - d.x) : 0;
            d.dy = /[ns]/.test(d.edge) ? Math.round(e.screenY - d.y) : 0;
            if (!d.ready) {
              if (Math.abs(d.dx) + Math.abs(d.dy) < 4) return;
              onStart();
              d.ready = Windows.resizeStart();
            }
            if (d.frame) return;
            d.frame = requestAnimationFrame(() => {
              d.frame = 0;
              if (drag.current === d) void move(d);
            });
          }}
          onPointerUp={() => finish(true)}
          onPointerCancel={() => finish(false)}
          onLostPointerCapture={() => finish(false)}
        />
      ))}
    </>
  );
}
