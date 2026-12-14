import type { Config, WebEntry } from "../mygo";

/** 一条网页搜索在停用列表和道具库里的编号，和后端的 store.WebEntryID 一致。 */
export const webEntryID = (key: string) => `web:entry:${key}`;

/** 关键词输入框里的字拆成一个个关键词：空格、逗号、顿号都算分隔，重复的去掉。 */
export function splitKeywords(text: string): string[] {
  const out: string[] = [];
  for (const w of text.split(/[\s,，、;；]+/)) {
    if (w && !out.some((x) => x.toLowerCase() === w.toLowerCase())) out.push(w);
  }
  return out;
}

export function keywordsOf(e: WebEntry): string[] {
  return splitKeywords([e.key, ...(e.keys ?? [])].join(" "));
}

/**
 * 改关键词。第一个是主关键词，也是这一条的编号：它变了，停用列表和快捷键里记着的旧编号跟着改，
 * 不然停用的会悄悄打开、设好的快捷键会失效。
 */
export function setKeywords(c: Config, i: number, words: string[]) {
  const e = c.web[i]!;
  const before = webEntryID(e.key);
  e.key = words[0] ?? "";
  e.keys = words.length > 1 ? words.slice(1) : undefined;
  const after = webEntryID(e.key);
  if (before === after) return;
  c.disabled = c.disabled.map((id) => (id === before ? after : id));
  if (c.hotkeys[before] !== undefined) {
    c.hotkeys[after] = c.hotkeys[before]!;
    delete c.hotkeys[before];
  }
}
