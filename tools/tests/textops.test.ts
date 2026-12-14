import { expect, test } from "bun:test";
import { ops, runSteps } from "../../src/features/textops";

test("步骤按顺序做，原文不变", async () => {
  const src = "b\na\nb\n";
  expect(await runSteps(src, ["dedupe", "noblank", "sort"])).toBe("a\nb");
  expect(await runSteps(src, [])).toBe(src);
  expect(await runSteps("x", ["没有这一步", "upper"])).toBe("X");
});

test("命名风格逐行转换", async () => {
  expect(await runSteps("user name\nCreatedAt", ["snake"])).toBe("user_name\ncreated_at");
  expect(await runSteps("user_name\n\norder-id", ["camel"])).toBe("userName\n\norderId");
});

test("简繁转换：一对多的字按词区分", async () => {
  expect(await ops.s2t!.fn("头发发财，皇后在后面，干燥的树干")).toBe("頭髮發財，皇后在後面，乾燥的樹幹");
  expect(await ops.t2s!.fn("頭髮發財，皇后在後面")).toBe("头发发财，皇后在后面");
  expect(await ops.s2tw!.fn("软件里的鼠标和打印机")).toBe("軟體裡的滑鼠和印表機");
  expect(await ops.tw2s!.fn("軟體")).toBe("软件");
  expect(await ops.s2hk!.fn("里面")).toBe("裏面");
});
