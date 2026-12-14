import { expect, test } from "bun:test";
import { hex, move, nudge, placeLens, placeToolbar, resize, span, windowAt } from "../../src/capture/geometry";

const screen = { w: 1000, h: 600 };
const r = { x: 100, y: 100, w: 200, h: 150 };

test("框选：往哪个方向拖都一样，拖出屏幕就停在边上", () => {
  expect(span(10, 20, 30, 50, screen)).toEqual({ x: 10, y: 20, w: 21, h: 31 });
  expect(span(30, 50, 10, 20, screen)).toEqual({ x: 10, y: 20, w: 21, h: 31 });
  expect(span(990, 590, 5000, 5000, screen)).toEqual({ x: 990, y: 590, w: 10, h: 10 });
  expect(span(5, 5, -50, -50, screen)).toEqual({ x: 0, y: 0, w: 6, h: 6 });
});

test("挪动和拖手柄", () => {
  expect(move(r, -500, 10, screen)).toEqual({ x: 0, y: 110, w: 200, h: 150 });
  expect(move(r, 5000, 5000, screen)).toEqual({ x: 800, y: 450, w: 200, h: 150 });
  expect(resize(r, "se", 10, 20, screen)).toEqual({ x: 100, y: 100, w: 210, h: 170 });
  expect(resize(r, "nw", 10, 20, screen)).toEqual({ x: 110, y: 120, w: 190, h: 130 });
  // 把左边拖过右边
  expect(resize(r, "w", 250, 0, screen)).toEqual({ x: 300, y: 100, w: 50, h: 150 });
  // 缩没了也至少留一个像素，而且在屏幕里面
  expect(resize({ x: 900, y: 0, w: 100, h: 10 }, "w", 100, 0, screen)).toEqual({ x: 999, y: 0, w: 1, h: 10 });
});

test("方向键微调", () => {
  expect(nudge(r, "ArrowLeft", "move", screen)).toEqual({ ...r, x: 99 });
  expect(nudge(r, "ArrowLeft", "grow", screen)).toEqual({ ...r, x: 99, w: 201 });
  expect(nudge(r, "ArrowLeft", "shrink", screen)).toEqual({ ...r, w: 199 });
  expect(nudge(r, "ArrowDown", "shrink", screen)).toEqual({ ...r, y: 101, h: 149 });
  expect(nudge({ ...r, w: 1 }, "ArrowRight", "shrink", screen)).toEqual({ ...r, w: 1 });
  expect(nudge(r, "a", "move", screen)).toBeNull();
});

test("鼠标下面的窗口：最前面的优先，没有就是整个屏幕", () => {
  const windows = [{ x: 0, y: 0, w: 50, h: 50 }, { x: 0, y: 0, w: 500, h: 500 }];
  expect(windowAt(windows, 10, 10, screen)).toBe(windows[0]!);
  expect(windowAt(windows, 50, 10, screen)).toBe(windows[1]!);
  expect(windowAt(windows, 900, 10, screen)).toEqual({ x: 0, y: 0, ...screen });
});

test("工具条和放大镜不会跑到屏幕外面", () => {
  const bar = { w: 300, h: 40 };
  expect(placeToolbar(r, bar, screen)).toEqual({ x: 8, y: 258 });
  expect(placeToolbar({ x: 600, y: 400, w: 300, h: 200 }, bar, screen)).toEqual({ x: 600, y: 352 });
  expect(placeToolbar({ x: 0, y: 0, ...screen }, bar, screen)).toEqual({ x: 692, y: 552 });
  expect(placeLens(10, 10, { w: 150, h: 180 }, screen)).toEqual({ x: 28, y: 28 });
  expect(placeLens(990, 590, { w: 150, h: 180 }, screen)).toEqual({ x: 822, y: 392 });
  expect(hex(255, 0, 10)).toBe("#FF000A");
});
