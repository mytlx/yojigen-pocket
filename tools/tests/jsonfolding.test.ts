import { expect, test } from "bun:test";
import { EditorState } from "@codemirror/state";
import { foldable, foldEffect, foldedRanges } from "@codemirror/language";
import { folding, foldTargets, scanPairs, unfoldEffects } from "../../src/features/json/folding";

const inside = (text: string) => scanPairs(text).map((p) => [text.slice(p.from, p.to), p.depth, p.items, p.multiline]);

test("配对括号：层数、项数、是否跨行", () => {
  expect(inside('{"a":[1,2,3],"b":{}}')).toEqual([
    ['"a":[1,2,3],"b":{}', 0, 2, false],
    ["1,2,3", 1, 3, false],
  ]);
  expect(inside('[\n  {"a": 1}\n]')[0]).toEqual(['\n  {"a": 1}\n', 0, 1, true]);
});

test("字符串里的括号和引号不算", () => {
  expect(inside('{"a":"}]\\"{["}')).toEqual([['"a":"}]\\"{["', 0, 1, false]]);
  expect(inside("{'a':'}'}")).toEqual([["'a':'}'", 0, 1, false]]);
});

test("写错的 JSON 也能配对", () => {
  // 少了结束引号：只影响这一行
  expect(inside('{\n"a": "x,\n"b": [\n1\n]\n}').map((p) => p[1])).toEqual([0, 1]);
  // 多一个右括号、缺一个右括号
  expect(inside("]{\n[1]\n}")).toEqual([["\n[1]\n", 0, 1, true], ["1", 1, 1, false]]);
  expect(inside("{\n[1\n}")).toEqual([["\n[1\n", 0, 1, true]]);
});

test("全部收起时留着最外面一层", () => {
  const pretty = JSON.stringify({ a: { b: { c: 1 } }, d: [1, 2], e: [] }, null, 2);
  expect(foldTargets(scanPairs(pretty)).map((p) => p.depth)).toEqual([1, 2, 1]);
  // 只有一层，就收这一层
  expect(foldTargets(scanPairs('{\n"a":1\n}')).map((p) => p.depth)).toEqual([0]);
  // 一行一个 JSON：每个都收
  expect(foldTargets(scanPairs('{"a":[1]}\n{"a":[2]}')).length).toBe(4);
  // 压成一行：按括号收
  expect(foldTargets(scanPairs('{"a":{"b":1},"c":[1]}')).map((p) => p.depth)).toEqual([1, 1]);
  // 跨行的有，就不动写在一行里的小数组
  expect(foldTargets(scanPairs('{\n"a": [1,2],\n"b": {\n"c": 1\n}\n}')).map((p) => p.items)).toEqual([1]);
});

test("编辑器里能找到每一行可以收的范围，定位时只展开挡住的", () => {
  const doc = JSON.stringify({ a: { b: 1 }, c: { d: 2 } }, null, 2);
  let state = EditorState.create({ doc, extensions: [folding()] });
  const line = state.doc.line(2);
  const a = foldable(state, line.from, line.to)!;
  expect(state.sliceDoc(a.from, a.to)).toBe('\n    "b": 1\n  ');
  expect(foldable(state, state.doc.line(3).from, state.doc.line(3).to)).toBeNull();
  state = state.update({ effects: foldTargets(scanPairs(doc)).map((p) => foldEffect.of({ from: p.from, to: p.to })) }).state;
  expect(foldedRanges(state).size).toBe(2);
  const at = doc.indexOf('"d"');
  state = state.update({ effects: unfoldEffects(state, at, at + 3) }).state;
  const left: number[] = [];
  foldedRanges(state).between(0, doc.length, (from) => void left.push(from));
  expect(left).toEqual([a.from]);
});

test("很大的文件也不卡", () => {
  const doc = JSON.stringify(Array.from({ length: 40_000 }, (_, i) => ({ id: i, tags: ["a", "b"], pos: { x: i, y: 1 } })), null, 2);
  const start = performance.now();
  const pairs = scanPairs(doc);
  expect(pairs.length).toBe(120_001);
  let state = EditorState.create({ doc, extensions: [folding()] });
  state = state.update({ effects: foldTargets(pairs).map((p) => foldEffect.of({ from: p.from, to: p.to })) }).state;
  expect(foldedRanges(state).size).toBe(120_000);
  const ms = performance.now() - start;
  console.log(`${(doc.length / 1e6).toFixed(1)} MB：${Math.round(ms)} 毫秒`);
  expect(ms).toBeLessThan(3000);
});
