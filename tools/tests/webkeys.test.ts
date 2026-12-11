import { describe, expect, test } from "bun:test";
import type { Config } from "../../src/mygo";
import { keywordsOf, setKeywords, splitKeywords } from "../../src/settings/webkeys";

describe("网页搜索的关键词", () => {
  test("拆开：空格、逗号、顿号都算分隔，重复的去掉", () => {
    expect(splitKeywords("g  google，谷歌、G")).toEqual(["g", "google", "谷歌"]);
    expect(splitKeywords("  ")).toEqual([]);
    expect(keywordsOf({ key: "bd", keys: ["baidu"], title: "百度", url: "" })).toEqual(["bd", "baidu"]);
  });

  test("主关键词变了，停用和快捷键跟着改", () => {
    const c = {
      web: [{ key: "bd", title: "百度", url: "https://www.baidu.com/s?wd={q}" }],
      disabled: ["web:entry:bd", "apps:x"],
      hotkeys: { "web:entry:bd": "Alt+B" },
    } as unknown as Config;
    setKeywords(c, 0, ["baidu", "bd"]);
    expect(c.web[0]).toMatchObject({ key: "baidu", keys: ["bd"] });
    expect(c.disabled).toEqual(["web:entry:baidu", "apps:x"]);
    expect(c.hotkeys).toEqual({ "web:entry:baidu": "Alt+B" });
    setKeywords(c, 0, ["baidu"]);
    expect(c.web[0]!.keys).toBeUndefined();
    expect(c.disabled).toEqual(["web:entry:baidu", "apps:x"]);
  });
});
