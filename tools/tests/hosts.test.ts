import { describe, expect, test } from "bun:test";
import { isIP, parseHostsLine, toggleComments } from "../../src/features/hosts/text";

describe("hosts 文字", () => {
  test("IP", () => {
    for (const ip of ["127.0.0.1", "0.0.0.0", "::1", "fe80::1%lo0", "2001:db8::2"]) expect(isIP(ip)).toBe(true);
    for (const ip of ["256.1.1.1", "1.2.3", "01.2.3.4", "a.com", "1::2::3"]) expect(isIP(ip)).toBe(false);
  });
  test("写错的行", () => {
    expect(parseHostsLine("10.0.0.1 a.com b.com # 说明").error).toBeUndefined();
    expect(parseHostsLine("  # 只有注释").error).toBeUndefined();
    expect(parseHostsLine("").error).toBeUndefined();
    expect(parseHostsLine("a.com 10.0.0.1").error).toContain("IP");
    expect(parseHostsLine("10.0.0.1").error).toContain("域名");
    expect(parseHostsLine("10.0.0.1 *.a.com").error).toContain("通配符");
    const l = parseHostsLine("\t10.0.0.1\ta.com # x");
    expect(l.ip + l.rest + l.comment).toBe("\t10.0.0.1\ta.com # x");
  });
  test("注释和取消注释", () => {
    const apply = (t: string, a: number, b: number) => {
      const e = toggleComments(t, a, b);
      return t.slice(0, e.from) + e.text + t.slice(e.to);
    };
    expect(apply("1.1.1.1 a\n2.2.2.2 b", 3, 3)).toBe("# 1.1.1.1 a\n2.2.2.2 b");
    expect(apply("# 1.1.1.1 a\n2.2.2.2 b", 0, 0)).toBe("1.1.1.1 a\n2.2.2.2 b");
    expect(apply("1.1.1.1 a\n\n2.2.2.2 b", 0, 15)).toBe("# 1.1.1.1 a\n\n# 2.2.2.2 b");
    // 选到下一行开头为止时，不动下一行
    expect(apply("1.1.1.1 a\n2.2.2.2 b", 0, 10)).toBe("# 1.1.1.1 a\n2.2.2.2 b");
    expect(apply("#a\n# b", 0, 6)).toBe("a\nb");
  });
});
