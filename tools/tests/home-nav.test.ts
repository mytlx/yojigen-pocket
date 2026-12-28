import { describe, expect, it } from "bun:test";
import { moveHomeSelection } from "../../src/launcher/homeNav";

const freq = (n: number) => Array.from({ length: n }, () => ({ pinned: false }));
const pins = (n: number) => Array.from({ length: n }, () => ({ pinned: true }));

describe("moveHomeSelection", () => {
  it("空列表返回 0", () => {
    expect(moveHomeSelection([], 0, "down", 8)).toBe(0);
    expect(moveHomeSelection([], 3, "left", 8)).toBe(0);
  });

  it("左右移动在全部条目间环绕", () => {
    const items = [...freq(3), ...pins(2)];
    expect(moveHomeSelection(items, 0, "left", 8)).toBe(4);
    expect(moveHomeSelection(items, 4, "right", 8)).toBe(0);
    expect(moveHomeSelection(items, 2, "right", 8)).toBe(3);
  });

  it("单区块网格上下按列移动并环绕", () => {
    const items = freq(12); // cols=8: [0..7], [8..11]
    expect(moveHomeSelection(items, 2, "down", 8)).toBe(10);
    expect(moveHomeSelection(items, 6, "down", 8)).toBe(11); // 第二行较短，夹紧到末尾
    expect(moveHomeSelection(items, 10, "up", 8)).toBe(2);
    expect(moveHomeSelection(items, 1, "up", 8)).toBe(9);
    expect(moveHomeSelection(items, 7, "up", 8)).toBe(11);
  });

  it("双区块不等长行：常用 5 个 + 固定 4 个", () => {
    const items = [...freq(5), ...pins(4)]; // rows: [0,1,2,3,4], [5,6,7,8]
    expect(moveHomeSelection(items, 0, "down", 8)).toBe(5);
    expect(moveHomeSelection(items, 2, "down", 8)).toBe(7);
    expect(moveHomeSelection(items, 4, "down", 8)).toBe(8); // 固定行只有 4 列，夹紧到 8
    expect(moveHomeSelection(items, 6, "up", 8)).toBe(1);
    expect(moveHomeSelection(items, 8, "up", 8)).toBe(3);
    expect(moveHomeSelection(items, 8, "down", 8)).toBe(3); // 从末行回到首行
    expect(moveHomeSelection(items, 1, "up", 8)).toBe(6); // 从首行回到末行
  });

  it("全为固定项时按单区块处理", () => {
    const items = pins(10); // rows: [0..7], [8,9]
    expect(moveHomeSelection(items, 1, "down", 8)).toBe(9);
    expect(moveHomeSelection(items, 5, "down", 8)).toBe(9);
    expect(moveHomeSelection(items, 8, "up", 8)).toBe(0);
  });
});
