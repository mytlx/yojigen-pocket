import { describe, expect, it } from "bun:test";
import { calcHomeColumns, moveHomeSelection, sliceHomeItems } from "../../src/launcher/homeNav";

const freq = (n: number) => Array.from({ length: n }, (_, i) => ({ id: `f${i}`, pinned: false }));
const pins = (n: number) => Array.from({ length: n }, (_, i) => ({ id: `p${i}`, pinned: true }));

describe("calcHomeColumns", () => {
  it("在不同窗口宽度下动态计算出合理列数", () => {
    expect(calcHomeColumns(520)).toBe(5);
    expect(calcHomeColumns(600)).toBe(6);
    expect(calcHomeColumns(680)).toBe(7);
    expect(calcHomeColumns(760)).toBe(8);
    expect(calcHomeColumns(820)).toBe(9);
    expect(calcHomeColumns(840)).toBe(9);
    expect(calcHomeColumns(880)).toBe(9);
    expect(calcHomeColumns(1000)).toBe(11);
    expect(calcHomeColumns(1200)).toBe(13);
  });

  it("非法或非正宽度兜底按 760px 计算", () => {
    expect(calcHomeColumns(0)).toBe(8);
    expect(calcHomeColumns(-100)).toBe(8);
    expect(calcHomeColumns(Number.NaN)).toBe(8);
  });
});

describe("sliceHomeItems", () => {
  it("无固定项时按 2 行截取常用项", () => {
    const items = freq(26);
    expect(sliceHomeItems(items, 5, false).visible).toHaveLength(10);
    expect(sliceHomeItems(items, 8, false).visible).toHaveLength(16);
    expect(sliceHomeItems(items, 13, false).visible).toHaveLength(26);
    expect(sliceHomeItems(items, 8, false).totalPins).toBe(0);
  });

  it("极窄 5 列：常用 2 行 10 项，已固定折叠 1 行 5 项、展开全部", () => {
    const items = [...freq(20), ...pins(9)];
    const collapsed = sliceHomeItems(items, 5, false);
    expect(collapsed.totalPins).toBe(9);
    expect(collapsed.visible.filter((it) => !it.pinned)).toHaveLength(10);
    expect(collapsed.visible.filter((it) => it.pinned)).toHaveLength(5);

    const expanded = sliceHomeItems(items, 5, true);
    expect(expanded.visible.filter((it) => !it.pinned)).toHaveLength(10);
    expect(expanded.visible.filter((it) => it.pinned)).toHaveLength(9);
  });

  it("默认 8 列与极宽 13 列：常用铺满 2 行，已固定按当前列数折叠", () => {
    const items = [...freq(26), ...pins(15)];
    const at8 = sliceHomeItems(items, 8, false);
    expect(at8.visible.filter((it) => !it.pinned)).toHaveLength(16);
    expect(at8.visible.filter((it) => it.pinned)).toHaveLength(8);
    expect(at8.totalPins).toBe(15);

    const at13 = sliceHomeItems(items, 13, false);
    expect(at13.visible.filter((it) => !it.pinned)).toHaveLength(26);
    expect(at13.visible.filter((it) => it.pinned)).toHaveLength(13);
    expect(at13.totalPins).toBe(15);
  });

  it("全为固定项时正确折叠与展开", () => {
    const items = pins(12);
    expect(sliceHomeItems(items, 8, false)).toEqual({
      visible: items.slice(0, 8),
      totalPins: 12,
    });
    expect(sliceHomeItems(items, 8, true)).toEqual({
      visible: items,
      totalPins: 12,
    });
  });
});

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
