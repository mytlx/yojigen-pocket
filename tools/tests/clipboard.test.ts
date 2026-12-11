import { expect, test } from "bun:test";
import { appName, colorOf, groupClips, linkOf, lookOf, looksLikeCode, metaOf, moveInGrid } from "../../src/features/clipboard/kinds";
import type { ClipView } from "../../src/mygo";

const clip = (over: Partial<ClipView>): ClipView => ({ id: Math.random().toString(36), kind: "text", label: "", time: 0, when: "", ...over });

test("认出颜色值", () => {
  for (const c of ["#fa0", "#FF8800", "#ff880080", "rgb(255, 136, 0)", "rgba(0 0 0 / 50%)", "hsl(30, 100%, 50%)", "  #abc\n"]) expect(colorOf(c)).not.toBeNull();
  for (const c of ["#ggg", "#12345", "rgb(1,2)", "红色", "#fa0 和 #fb0", "color: #fff"]) expect(colorOf(c)).toBeNull();
});

test("认出网址，不把句子和文件名当成网址", () => {
  expect(linkOf("https://example.com/a?b=1")?.hostname).toBe("example.com");
  expect(linkOf("github.com/anthropics")?.href).toBe("https://github.com/anthropics");
  expect(linkOf("www.baidu.com")?.hostname).toBe("www.baidu.com");
  expect(linkOf("http://localhost:3000")?.port).toBe("3000");
  for (const t of ["看看 https://example.com", "readme.md", "v1.2.3", "a.b", "https://", "hello"]) expect(linkOf(t)).toBeNull();
});

test("认出代码", () => {
  expect(looksLikeCode("function a() {\n  return 1;\n}")).toBe(true);
  expect(looksLikeCode("a = 1;\nb = 2;")).toBe(true);
  expect(looksLikeCode("第一行\n第二行")).toBe(false);
  expect(looksLikeCode("const a = 1;")).toBe(false);
});

test("卡片的样子和说明", () => {
  expect(lookOf({ kind: "text", text: "#2f6bff" })).toBe("color");
  expect(lookOf({ kind: "text", text: "https://a.com" })).toBe("link");
  expect(lookOf({ kind: "image" })).toBe("image");
  expect(lookOf({ kind: "text", text: "随便一段话" })).toBe("text");
  expect(metaOf(clip({ kind: "image", w: 1920, h: 1080, size: "245 KB" }))).toBe("1920 × 1080 · 245 KB");
  expect(metaOf(clip({ kind: "text", chars: 12, lines: 3 }))).toBe("12 字 · 3 行");
  expect(metaOf(clip({ kind: "files", files: ["/a", "/b"] }))).toBe("2 个文件");
  expect(appName("WeChat.exe")).toBe("WeChat");
});

test("分组：置顶在前，其余按日子分", () => {
  const now = new Date(2026, 11, 11, 15, 0);
  const at = (d: number, h = 10) => new Date(2026, 11, 11 - d, h).getTime();
  const items = [
    clip({ id: "p", pinned: true, time: at(30) }),
    clip({ id: "a", time: at(0, 14) }),
    clip({ id: "b", time: at(1) }),
    clip({ id: "c", time: at(3) }),
    clip({ id: "d", time: at(40) }),
  ];
  const g = groupClips(items, now, false);
  expect(g.map((x) => [x.title, x.items.map((i) => i.id).join("")])).toEqual([
    ["置顶", "p"],
    ["今天", "a"],
    ["昨天", "b"],
    ["七天内", "c"],
    ["更早", "d"],
  ]);
  expect(groupClips(items, now, true).map((x) => x.title)).toEqual(["置顶", "其他"]);
  expect(groupClips(items.slice(1), now, true).map((x) => x.title)).toEqual([""]);
  expect(groupClips([], now, false)).toEqual([]);
});

test("网格里按方向键", () => {
  // 第一组两行：三张、一张；第二组一行三张。
  const box = (row: number, col: number, top0 = 0) => ({ top: top0 + row * 110, bottom: top0 + row * 110 + 100, left: col * 210, right: col * 210 + 200 });
  const boxes = [box(0, 0), box(0, 1), box(0, 2), box(1, 0), box(0, 0, 260), box(0, 1, 260), box(0, 2, 260)];
  expect(moveInGrid(boxes, 1, "ArrowDown")).toBe(3);
  expect(moveInGrid(boxes, 3, "ArrowDown")).toBe(4);
  expect(moveInGrid(boxes, 6, "ArrowUp")).toBe(3);
  expect(moveInGrid(boxes, 2, "ArrowUp")).toBe(2);
  expect(moveInGrid(boxes, 5, "ArrowDown")).toBe(5);
  expect(moveInGrid(boxes, 3, "ArrowRight")).toBe(4);
  expect(moveInGrid(boxes, 0, "ArrowLeft")).toBe(0);
  expect(moveInGrid([], 0, "ArrowDown")).toBe(0);
});
