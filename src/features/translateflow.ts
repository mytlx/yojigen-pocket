/** 翻译页的判断：语言、要不要联网、选中了什么、浮窗放哪里。不碰界面，单元测试在 tools/tests/translateflow.test.ts。 */

export function guessLang(text: string) {
  const han = (text.match(/\p{Script=Han}/gu) ?? []).length;
  const kana = (text.match(/[぀-ヿ]/g) ?? []).length;
  const hangul = (text.match(/[가-힯]/g) ?? []).length;
  if (kana > 0) return "ja";
  if (hangul > 0) return "ko";
  return han / Math.max(text.replace(/\s/g, "").length, 1) > 0.2 ? "zh" : "en";
}

const isChinese = (lang: string) => lang === "zh" || lang === "zh-TW";

/** 离线词典只有中英对照：明确选了别的语言时，词典查到了也还要联网。 */
export function dictCovers(from: string, to: string) {
  const ok = (l: string) => l === "auto" || l === "en" || isChinese(l);
  return ok(from) && ok(to);
}

/** 查完词典之后，要不要接着自动联网翻译。 */
export function wantsOnline(
  text: string,
  dict: { found: boolean; suggest?: unknown[] } | null,
  o: { from: string; to: string; dictFirst: boolean; /** 一个字一个字输入的，不是粘贴或带进来的 */ typed?: boolean },
) {
  const t = text.trim();
  if (!/\p{L}/u.test(t)) return false;
  if (dict?.found) return !o.dictFirst || !dictCovers(o.from, o.to);
  // 词典给出了相近的词：多半还没打完，或者打错了，等用户自己决定。
  if (o.typed && (dict?.suggest?.length || t.length < 2)) return false;
  return true;
}

/**
 * 交换语言。withText 表示译文会换到原文框里。
 * 中英互译本来就是自动判断方向，文字换过去之后不用改成固定的语言，接着输入别的也能用。
 */
export function swapLangs(from: string, to: string, src: string, dst: string, withText: boolean) {
  const pair = [src, dst].sort().join();
  if (withText && from === "auto" && to === "auto" && pair === "en,zh") return { from, to };
  return { from: dst, to: src };
}

/** 选中的内容是不是一个词或短语；是的话去掉两头的标点和空格，不是返回空。 */
export function pickWord(raw: string) {
  const t = raw.trim();
  if (t.includes("\n")) return "";
  const word = t.replace(/^[^\p{L}\p{N}]+|[^\p{L}\p{N}]+$/gu, "").replace(/\s+/g, " ");
  if (!/\p{L}/u.test(word) || /[。！？；!?;]/.test(word)) return "";
  if (/[\p{Script=Han}぀-ヿ가-힯]/u.test(word)) return word.length <= 12 ? word : "";
  return word.length <= 60 && word.split(" ").length <= 6 ? word : "";
}

const abbreviations = new Set(["mr", "mrs", "ms", "dr", "st", "prof", "vs", "etc", "no", "fig", "e.g", "i.e", "inc", "ltd", "jr", "sr"]);

/** text[i] 是不是一句话的最后一个标点。 */
function endsSentence(text: string, i: number) {
  const c = text[i]!;
  if ("。！？!?\n".includes(c)) return true;
  if (c !== ".") return false;
  if (!/^["'”’)\]]*(\s|$)/.test(text.slice(i + 1, i + 6))) return false; // 3.14、example.com
  const before = /[A-Za-z.]+$/.exec(text.slice(Math.max(0, i - 12), i))?.[0] ?? "";
  return !abbreviations.has(before.toLowerCase()) && !/^[A-Z]$/.test(before);
}

/** 选中的内容（start 到 end）所在的句子。太长时只留选中的前后一段。 */
export function sentenceAt(text: string, start: number, end: number, limit = 600) {
  const closing = /["'”’)\]」』]/; // 紧跟在句号后面的引号和括号，属于前一句
  let a = start;
  while (a > 0 && !endsSentence(text, a - 1)) a--;
  while (a > 0 && a < start && closing.test(text[a]!)) a++;
  let b = Math.max(end, start + 1);
  while (b < text.length && !endsSentence(text, b - 1)) b++;
  while (b < text.length && closing.test(text[b]!)) b++;
  if (b - a > limit) {
    a = Math.max(a, start - limit / 2);
    b = Math.min(b, end + limit / 2);
  }
  return text.slice(a, b).trim();
}

export type Area = "src" | "dst" | "other";

/** 在浮窗里翻译或讲解选中的词时，从哪种语言到哪种语言。 */
export function langsFor(area: Area, word: string, o: { from: string; to: string; src: string; dst: string }) {
  if (area === "src") return { from: o.from, to: o.to };
  // 译文里的词是目标语言的，反过来解释。
  if (area === "dst") return { from: o.dst, to: o.src };
  // 词典和精读里中文外文混着：中文译成目标语言，外文译成中文。
  if (guessLang(word) === "zh") return { from: "auto", to: isChinese(o.to) ? "auto" : o.to };
  return { from: "auto", to: o.to === "zh-TW" ? "zh-TW" : "zh" };
}

export interface Box {
  left: number;
  right: number;
  top: number;
  bottom: number;
}

/** 浮窗放在选中内容的下面；下面不够高又不如上面宽敞时放上面。四边都不超出窗口。 */
export function placePopover(at: Box, view: { width: number; height: number }, width = 340, height = 400) {
  const edge = 8;
  const gap = 8;
  const w = Math.min(width, view.width - edge * 2);
  const left = Math.max(edge, Math.min((at.left + at.right) / 2 - w / 2, view.width - w - edge));
  const below = view.height - at.bottom - gap - edge;
  const above = at.top - gap - edge;
  if (Math.max(below, above) < 150) return { left, width: w, top: edge, maxHeight: Math.max(view.height - edge * 2, 0) }; // 窗口太矮，只能盖住一部分
  if (below >= 280 || below >= above) return { left, width: w, top: Math.max(at.bottom + gap, edge), maxHeight: Math.min(height, below) };
  return { left, width: w, bottom: Math.max(view.height - at.top + gap, edge), maxHeight: Math.min(height, above) };
}
