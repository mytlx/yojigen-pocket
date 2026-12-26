import { useRef } from "preact/hooks";
import { Windows } from "../mygo";

const edges = ["n", "s", "w", "e", "nw", "ne", "sw", "se"] as const;

/**
 * 主窗口边缘的拖动条：打开着能分离的页面时，拖边缘就是调整大小（和 uTools 一样）。
 * 拖的时候主窗口跟着变，松手后由 onDone 换成同样位置、同样大小的独立窗口。
 * 使用单通道合并（single-flight coalescing）：同一时刻最多仅有一笔 resizeMove 在途，
 * 彻底杜绝高频拖拽时 IPC 排队堆积造成的掉帧与拖尾卡顿。
 */
export function ResizeEdges({ onStart, onDone, onCancel }: { onStart: () => void; onDone: () => void; onCancel: () => void }) {
  const drag = useRef<{
    pointer: number;
    edge: string;
    x: number;
    y: number;
    dx: number;
    dy: number;
    lastDx: number;
    lastDy: number;
    inFlight: boolean;
    dirty: boolean;
    ready?: Promise<void>;
    pending?: Promise<unknown>;
  }>();

  const flushMove = (d: NonNullable<typeof drag.current>) => {
    if (d.inFlight || !d.ready) return;
    if (d.dx === d.lastDx && d.dy === d.lastDy) {
      d.dirty = false;
      return;
    }
    d.inFlight = true;
    d.dirty = false;
    const sentDx = d.dx;
    const sentDy = d.dy;
    d.lastDx = sentDx;
    d.lastDy = sentDy;
    const base = d.pending ?? d.ready;
    const step = base.then(() => Windows.resizeMove(d.edge, sentDx, sentDy));
    d.pending = step;
    void step.finally(() => {
      d.inFlight = false;
      if (drag.current === d && d.dirty) flushMove(d);
    });
  };

  const finish = (ok: boolean) => {
    const d = drag.current;
    drag.current = undefined;
    if (!d || !d.ready) return; // 只是点了一下
    const tail = d.pending ?? d.ready;
    if (ok && (d.dx || d.dy)) {
      if (d.dx !== d.lastDx || d.dy !== d.lastDy) {
        void tail.then(() => Windows.resizeMove(d.edge, d.dx, d.dy)).then(onDone);
      } else {
        void tail.then(onDone);
      }
    } else {
      void tail.then(() => Windows.resizeCancel()).then(onCancel);
    }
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
            drag.current = {
              pointer: e.pointerId,
              edge,
              x: e.screenX,
              y: e.screenY,
              dx: 0,
              dy: 0,
              lastDx: 0,
              lastDy: 0,
              inFlight: false,
              dirty: false,
            };
          }}
          onPointerMove={(e) => {
            const d = drag.current;
            if (!d || d.pointer !== e.pointerId) return;
            const nextDx = /[we]/.test(d.edge) ? Math.round(e.screenX - d.x) : 0;
            const nextDy = /[ns]/.test(d.edge) ? Math.round(e.screenY - d.y) : 0;
            if (nextDx === d.dx && nextDy === d.dy) return;
            d.dx = nextDx;
            d.dy = nextDy;
            d.dirty = true;
            if (!d.ready) {
              if (Math.abs(d.dx) + Math.abs(d.dy) < 4) return;
              onStart();
              d.ready = Windows.resizeStart();
              d.pending = d.ready;
            }
            if (!d.inFlight) flushMove(d);
          }}
          onPointerUp={() => finish(true)}
          onPointerCancel={() => finish(false)}
          onLostPointerCapture={() => finish(false)}
        />
      ))}
    </>
  );
}
