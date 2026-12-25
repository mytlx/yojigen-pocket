import { describe, expect, it } from "bun:test";
import { resolveBatchSelection } from "../../src/launcher/selection";

describe("resolveBatchSelection", () => {
  it("空列表返回 index 0 和 null", () => {
    expect(resolveBatchSelection({ prevId: "a", list: [], userMoved: false, keepSelection: false })).toEqual({
      index: 0,
      id: null,
    });
  });

  it("用户未手动移动且非刷新时，晚到异步结果顶到第 0 位后选中第 0 项", () => {
    const list = [
      { id: "files:target.md" },
      { id: "other:1" },
      { id: "other:2" },
      { id: "wintools:weak" },
    ];
    expect(
      resolveBatchSelection({
        prevId: "wintools:weak",
        list,
        userMoved: false,
        keepSelection: false,
      }),
    ).toEqual({ index: 0, id: "files:target.md" });
  });

  it("用户手动移动过选择时，晚到批次仍跟随原条目 ID", () => {
    const list = [
      { id: "files:target.md" },
      { id: "other:1" },
      { id: "wintools:weak" },
    ];
    expect(
      resolveBatchSelection({
        prevId: "wintools:weak",
        list,
        userMoved: true,
        keepSelection: false,
      }),
    ).toEqual({ index: 2, id: "wintools:weak" });
  });

  it("原地刷新（keepSelection=true）时跟随原条目 ID", () => {
    const list = [{ id: "a" }, { id: "b" }, { id: "c" }];
    expect(
      resolveBatchSelection({
        prevId: "c",
        list,
        userMoved: false,
        keepSelection: true,
      }),
    ).toEqual({ index: 2, id: "c" });
  });

  it("原地刷新时若原条目只是 fallback 且用户没动过，则切回第 0 项", () => {
    const list = [{ id: "files:target.md" }, { id: "web:google", fallback: true }];
    expect(
      resolveBatchSelection({
        prevId: "web:google",
        list,
        userMoved: false,
        keepSelection: true,
      }),
    ).toEqual({ index: 0, id: "files:target.md" });
  });

  it("原条目消失时退回第 0 项", () => {
    const list = [{ id: "x" }, { id: "y" }];
    expect(
      resolveBatchSelection({
        prevId: "missing",
        list,
        userMoved: true,
        keepSelection: true,
      }),
    ).toEqual({ index: 0, id: "x" });
  });
});
