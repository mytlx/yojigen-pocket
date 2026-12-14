/** 十六进制的一行：偏移、16 个字节、对应的字符。 */
export interface HexRow {
  offset: string;
  cells: { hex: string; char: string; marked: boolean }[];
}

/** 把一串十六进制排成每行 16 个字节，标出对上特征的那些。marks 是 [从, 到) 的列表。 */
export function hexRows(head: string, marks: number[][], rows: number): HexRow[] {
  const out: HexRow[] = [];
  const total = Math.min(head.length / 2, rows * 16);
  for (let i = 0; i < total; i += 16) {
    const cells: HexRow["cells"] = [];
    for (let j = i; j < Math.min(i + 16, total); j++) {
      const hex = head.slice(j * 2, j * 2 + 2).toUpperCase();
      const code = parseInt(hex, 16);
      cells.push({ hex, char: code > 0x20 && code < 0x7f ? String.fromCharCode(code) : "·", marked: marks.some(([a = 0, b = 0]) => j >= a && j < b) });
    }
    out.push({ offset: i.toString(16).toUpperCase().padStart(4, "0"), cells });
  }
  return out;
}
