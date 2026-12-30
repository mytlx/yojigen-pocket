import { expect, test } from "bun:test";
import { appName, colorOf, dayLabel, groupClips, imageRows, linkOf, lookOf, looksLikeCode, metaOf, moveInGrid, parseTimeQuery, shortcutLabel } from "../../src/features/clipboard/kinds";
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

test("分组：日常浏览严格按时间倒序（收藏不霸屏），仅看收藏平铺，搜索时收藏在前", () => {
  const now = new Date(2026, 11, 11, 15, 0); // 周五
  const at = (d: number, h = 10) => new Date(2026, 11, 11 - d, h).getTime();
  const items = [
    clip({ id: "f", favorite: true, time: at(30) }),
    clip({ id: "a", time: at(0, 14) }),
    clip({ id: "a2", time: at(0, 9) }),
    clip({ id: "b", time: at(1) }),
    clip({ id: "c", time: at(3) }),
    clip({ id: "d", time: at(20) }),
    clip({ id: "e", time: at(40) }),
    clip({ id: "g", time: new Date(2025, 10, 3).getTime() }),
  ];
  const g = groupClips(items, now, false);
  expect(g.map((x) => [x.title, x.items.map((i) => i.id).join(",")])).toEqual([
    ["今天", "a,a2"],
    ["昨天", "b"],
    ["12月8日 周二", "c"],
    ["11月", "d,f,e"],
    ["2025年11月", "g"],
  ]);
  expect(groupClips([items[0]!], now, false, true).map((x) => [x.title, x.items.map((i) => i.id).join(",")])).toEqual([["", "f"]]);
  expect(groupClips(items, now, true).map((x) => x.title)).toEqual(["收藏", "其他"]);
  expect(groupClips(items.slice(1), now, true).map((x) => x.title)).toEqual([""]);
  expect(groupClips([], now, false)).toEqual([]);
});

test("日子的叫法", () => {
  const now = new Date(2026, 11, 11, 15, 0);
  expect(dayLabel(new Date(2026, 11, 11, 1).getTime(), now)).toBe("今天");
  expect(dayLabel(new Date(2026, 11, 10, 23).getTime(), now)).toBe("昨天");
  expect(dayLabel(new Date(2026, 11, 6).getTime(), now)).toBe("12月6日 周日");
  expect(dayLabel(new Date(2026, 10, 2).getTime(), now)).toBe("11月2日");
  expect(dayLabel(new Date(2025, 11, 31).getTime(), now)).toBe("2025年12月31日");
});

test("从搜索词里认出时间", () => {
  const now = new Date(2026, 11, 11, 15, 0); // 2026-12-11 周五
  const d = (y: number, m: number, day: number) => new Date(y, m - 1, day).getTime();
  const range = (q: string) => {
    const r = parseTimeQuery(q, now);
    return r && [r.since, r.until, r.label, r.rest];
  };
  expect(range("今天")).toEqual([d(2026, 12, 11), d(2026, 12, 12), "今天", ""]);
  expect(range("昨天 服务器")).toEqual([d(2026, 12, 10), d(2026, 12, 11), "昨天", "服务器"]);
  expect(range("前天")?.[2]).toBe("前天");
  expect(range("本周")).toEqual([d(2026, 12, 7), d(2026, 12, 12), "本周", ""]);
  expect(range("上周")).toEqual([d(2026, 11, 30), d(2026, 12, 7), "上周", ""]);
  expect(range("上个月")).toEqual([d(2026, 11, 1), d(2026, 12, 1), "上个月", ""]);
  expect(range("最近3天")).toEqual([d(2026, 12, 9), d(2026, 12, 12), "最近 3 天", ""]);
  expect(range("三天内")?.[2]).toBe("最近 3 天");
  expect(range("2天前")).toEqual([d(2026, 12, 9), d(2026, 12, 10), "12月9日 周三", ""]);
  expect(range("12月5日")).toEqual([d(2026, 12, 5), d(2026, 12, 6), "12月5日 周六", ""]);
  expect(range("12-5 链接")).toEqual([d(2026, 12, 5), d(2026, 12, 6), "12月5日 周六", "链接"]);
  expect(range("12/25")?.[0]).toBe(d(2025, 12, 25)); // 今年的还没到，是去年的
  expect(range("2026-03-01")).toEqual([d(2026, 3, 1), d(2026, 3, 2), "3月1日", ""]);
  expect(range("11月")).toEqual([d(2026, 11, 1), d(2026, 12, 1), "11月", ""]);
  expect(range("2025-02")).toEqual([d(2025, 2, 1), d(2025, 3, 1), "2025年2月", ""]);
  for (const q of ["服务器", "3.14", "13月", "2月30日", "3天", "v1.2", ""]) expect(parseTimeQuery(q, now)).toBeNull();
});

test("快捷键的写法", () => {
  expect(shortcutLabel("mod+shift+p", "darwin")).toBe("⌘⇧P");
  expect(shortcutLabel("mod+shift+p", "windows")).toBe("Ctrl+Shift+P");
  expect(shortcutLabel("mod+backspace", "windows")).toBe("Ctrl+Backspace");
  expect(shortcutLabel("mod+s", "darwin")).toBe("⌘S");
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

test("图片卡片按比例占几行", () => {
  expect(imageRows(3456, 2114)).toBe(3); // 宽屏截图
  expect(imageRows(1920, 1080)).toBe(3);
  expect(imageRows(800, 800)).toBe(4); // 方图
  expect(imageRows(1170, 2532)).toBe(4); // 手机截图，最多四行
  expect(imageRows(2400, 600)).toBe(2); // 很扁的长图
  expect(imageRows()).toBe(3);
});

test("网格里有占好几行的卡片时，上下键还是走同一列", () => {
  // 三列，一行 73px：中间一列是三行高的图片，左右两列是两行高的卡片。
  const box = (col: number, row: number, span: number) => ({ top: row * 73, bottom: row * 73 + span * 73 - 10, left: col * 220, right: col * 220 + 210 });
  const boxes = [box(0, 0, 2), box(1, 0, 3), box(2, 0, 2), box(0, 2, 2), box(2, 2, 2), box(1, 3, 2)];
  expect(moveInGrid(boxes, 1, "ArrowDown")).toBe(5);
  expect(moveInGrid(boxes, 5, "ArrowUp")).toBe(1);
  expect(moveInGrid(boxes, 0, "ArrowDown")).toBe(3);
  expect(moveInGrid(boxes, 4, "ArrowUp")).toBe(2);
});
