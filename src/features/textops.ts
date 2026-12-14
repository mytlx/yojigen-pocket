/** 文本处理的全部操作。都是“进去一段文字，出来一段文字”，可以一个接一个串起来。 */

const words = (s: string) => s.replace(/([a-z0-9])([A-Z])/g, "$1 $2").split(/[\s_\-./]+/).filter(Boolean);
const lines = (s: string) => s.split("\n");
/** 命名风格逐行转换：一次贴进来一列字段名时，每行各转各的。 */
const eachLine = (fn: (w: string[]) => string) => (s: string) => lines(s).map((l) => fn(words(l))).join("\n");
const cap = (w: string) => w[0]!.toUpperCase() + w.slice(1).toLowerCase();

/**
 * 简繁转换用 OpenCC 的词库：先按词组再按字，“头发 / 发财”“皇后 / 后面”这类一对多的字才不会转错。
 * 词库有 1 MB 多，第一次用到时才加载。
 */
export async function convert(s: string, to: "t" | "twp" | "hk" | "cn" | "twp2cn") {
  if (to === "cn" || to === "twp2cn") {
    const { Converter } = await import("opencc-js/t2cn");
    return Converter({ from: to === "cn" ? "t" : "twp", to: "cn" })(s);
  }
  const { Converter } = await import("opencc-js/cn2t");
  return Converter({ from: "cn", to })(s);
}

export interface TextOp {
  label: string;
  title?: string;
  fn: (s: string) => string | Promise<string>;
}

export const opGroups: { name: string; ops: Record<string, TextOp> }[] = [
  {
    name: "中文",
    ops: {
      s2t: { label: "简 → 繁", title: "转成繁体，用词不变", fn: (s) => convert(s, "t") },
      s2tw: { label: "繁（台湾用词）", title: "简体转台湾繁体，词也换成当地说法：软件 → 軟體", fn: (s) => convert(s, "twp") },
      s2hk: { label: "繁（香港）", title: "简体转香港繁体的字形", fn: (s) => convert(s, "hk") },
      t2s: { label: "繁 → 简", title: "转成简体，用词不变", fn: (s) => convert(s, "cn") },
      tw2s: { label: "简（换大陆用词）", title: "台湾繁体转简体，词也换成大陆说法：軟體 → 软件", fn: (s) => convert(s, "twp2cn") },
    },
  },
  {
    name: "大小写",
    ops: {
      upper: { label: "大写", fn: (s) => s.toUpperCase() },
      lower: { label: "小写", fn: (s) => s.toLowerCase() },
      title: { label: "首字母大写", fn: (s) => s.replace(/\b[a-z]/g, (c) => c.toUpperCase()) },
    },
  },
  {
    name: "命名",
    ops: {
      camel: { label: "camelCase", fn: eachLine((w) => w.map((x, i) => (i ? cap(x) : x.toLowerCase())).join("")) },
      pascal: { label: "PascalCase", fn: eachLine((w) => w.map(cap).join("")) },
      snake: { label: "snake_case", fn: eachLine((w) => w.map((x) => x.toLowerCase()).join("_")) },
      kebab: { label: "kebab-case", fn: eachLine((w) => w.map((x) => x.toLowerCase()).join("-")) },
    },
  },
  {
    name: "行",
    ops: {
      dedupe: { label: "去重行", fn: (s) => Array.from(new Set(lines(s))).join("\n") },
      sort: { label: "排序行", fn: (s) => lines(s).sort((a, b) => a.localeCompare(b, "zh")).join("\n") },
      reverse: { label: "倒序行", fn: (s) => lines(s).reverse().join("\n") },
      noblank: { label: "去空行", fn: (s) => lines(s).filter((l) => l.trim()).join("\n") },
      trim: { label: "去首尾空白", fn: (s) => lines(s).map((l) => l.trim()).join("\n") },
      join: { label: "合并为一行", fn: (s) => lines(s).map((l) => l.trim()).filter(Boolean).join(" ") },
    },
  },
];

export const ops: Record<string, TextOp> = Object.assign({}, ...opGroups.map((g) => g.ops));

/** 按顺序做完全部步骤。 */
export async function runSteps(text: string, steps: string[]): Promise<string> {
  let out = text;
  for (const id of steps) if (ops[id]) out = await ops[id]!.fn(out);
  return out;
}

export function textStats(text: string) {
  return {
    chars: Array.from(text).length,
    noSpace: Array.from(text.replace(/\s/g, "")).length,
    han: (text.match(/\p{Script=Han}/gu) ?? []).length,
    words: (text.match(/[A-Za-z0-9]+/g) ?? []).length,
    lines: text ? lines(text).length : 0,
    bytes: new TextEncoder().encode(text).length,
  };
}
