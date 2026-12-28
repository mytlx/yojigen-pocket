export type HomeDirection = "up" | "down" | "left" | "right";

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
