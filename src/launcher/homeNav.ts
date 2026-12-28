export type HomeDirection = "up" | "down" | "left" | "right";

export const HOME_STAGE_PAD_X = 28; // .pk-home-stage 左右各 14px
export const HOME_TILE_MIN_WIDTH = 86;
export const HOME_GRID_GAP = 2;

/** 按主窗口宽度动态计算首页列数，使每格保持在 86~97px 的方正比例区间。 */
export function calcHomeColumns(panelWidth: number): number {
  const width = Number.isFinite(panelWidth) && panelWidth > 0 ? panelWidth : 760;
  const inner = Math.max(HOME_TILE_MIN_WIDTH, width - HOME_STAGE_PAD_X);
  return Math.max(1, Math.floor((inner + HOME_GRID_GAP) / (HOME_TILE_MIN_WIDTH + HOME_GRID_GAP)));
}

/** 按动态列数截取首页可见条目：常用区最多 2 行，已固定区折叠时 1 行、展开时全部。 */
export function sliceHomeItems<T extends { pinned?: boolean }>(
  items: T[],
  cols: number,
  pinsExpanded: boolean,
): { visible: T[]; totalPins: number } {
  const width = Math.max(1, cols);
  const pinStart = items.findIndex((it) => it.pinned);
  if (pinStart < 0) {
    return { visible: items.slice(0, width * 2), totalPins: 0 };
  }
  const frequent = items.slice(0, Math.min(pinStart, width * 2));
  const allPins = items.slice(pinStart);
  const pins = pinsExpanded ? allPins : allPins.slice(0, width);
  return { visible: [...frequent, ...pins], totalPins: allPins.length };
}

/**
 * 首页方向键导航：把常用区与固定区各自按 cols 切成视觉行，
 * 上下移动时跨区保持列对齐并在目标行较短时夹紧到最后一列，左右环绕全部条目。
 */
export function moveHomeSelection(
  items: { pinned?: boolean }[],
  selected: number,
  dir: HomeDirection,
  cols: number,
): number {
  const n = items.length;
  if (n === 0) return 0;

  if (dir === "left") return (selected - 1 + n) % n;
  if (dir === "right") return (selected + 1) % n;

  const width = Math.max(1, cols);
  const split = items.findIndex((it) => it.pinned);
  const sections: [number, number][] =
    split <= 0
      ? [[0, n]]
      : [
          [0, split],
          [split, n],
        ];

  const rows: number[][] = [];
  for (const [start, end] of sections) {
    for (let i = start; i < end; i += width) {
      const row: number[] = [];
      for (let j = i; j < Math.min(i + width, end); j++) {
        row.push(j);
      }
      rows.push(row);
    }
  }

  let rowIdx = 0;
  let colIdx = 0;
  for (let r = 0; r < rows.length; r++) {
    const c = rows[r]!.indexOf(selected);
    if (c >= 0) {
      rowIdx = r;
      colIdx = c;
      break;
    }
  }

  const nextRowIdx = (rowIdx + (dir === "down" ? 1 : -1) + rows.length) % rows.length;
  const targetRow = rows[nextRowIdx]!;
  return targetRow[Math.min(colIdx, targetRow.length - 1)]!;
}
