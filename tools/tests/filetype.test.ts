import { expect, test } from "bun:test";
import { hexRows } from "../../src/features/filetype/hex";

test("文件开头按 16 个字节一行排，标出对上特征的字节", () => {
  const head = "89504e470d0a1a0a0000000d494844520000";
  const rows = hexRows(head, [[0, 4], [12, 16]], 4);
  expect(rows.map((r) => r.offset)).toEqual(["0000", "0010"]);
  expect(rows[0]!.cells).toHaveLength(16);
  expect(rows[1]!.cells).toHaveLength(2);
  expect(rows[0]!.cells.map((c) => c.char).join("")).toBe("·PNG········IHDR");
  expect(rows[0]!.cells.map((c) => (c.marked ? "x" : ".")).join("")).toBe("xxxx........xxxx");
  expect(hexRows("00".repeat(256), [], 4)).toHaveLength(4);
  expect(hexRows("", [], 4)).toHaveLength(0);
});
