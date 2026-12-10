import { expect, test } from "bun:test";
import { dictCovers, guessLang, langsFor, pickWord, placePopover, sentenceAt, swapLangs, wantsOnline } from "../../src/features/translateflow";

const auto = { from: "auto", to: "auto", dictFirst: true };
const hit = { found: true };

test("词典查到的词不联网；目标语言不是中英时照样联网", () => {
  expect(wantsOnline("bank", hit, auto)).toBe(false);
  expect(wantsOnline("bank", hit, { ...auto, to: "zh-TW" })).toBe(false);
  expect(wantsOnline("bank", hit, { ...auto, to: "ja" })).toBe(true);
  expect(wantsOnline("bank", hit, { ...auto, from: "fr" })).toBe(true);
  expect(wantsOnline("bank", hit, { ...auto, dictFirst: false })).toBe(true);
  expect(dictCovers("auto", "ko")).toBe(false);
});

test("句子和查不到的词联网；还没打完的词不联网", () => {
  expect(wantsOnline("The bank is closed today.", null, { ...auto, typed: true })).toBe(true);
  expect(wantsOnline("第一行\n第二行", null, auto)).toBe(true);
  expect(wantsOnline("percei", { found: false, suggest: [{}] }, { ...auto, typed: true })).toBe(false);
  expect(wantsOnline("percei", { found: false, suggest: [{}] }, auto)).toBe(true);
  expect(wantsOnline("x", null, { ...auto, typed: true })).toBe(false);
  expect(wantsOnline("12 + 34", null, auto)).toBe(false);
  expect(wantsOnline("  \n", null, auto)).toBe(false);
});

test("交换语言", () => {
  expect(swapLangs("auto", "auto", "en", "zh", true)).toEqual({ from: "auto", to: "auto" });
  expect(swapLangs("auto", "auto", "en", "zh", false)).toEqual({ from: "zh", to: "en" });
  expect(swapLangs("auto", "ja", "zh", "ja", true)).toEqual({ from: "ja", to: "zh" });
  expect(swapLangs("auto", "auto", "ja", "zh", true)).toEqual({ from: "zh", to: "ja" });
  expect(swapLangs("fr", "auto", "fr", "zh", false)).toEqual({ from: "zh", to: "fr" });
});

test("选中的内容：去掉两头的标点，整段文字不算", () => {
  expect(pickWord(" “perceive,” ")).toBe("perceive");
  expect(pickWord("look  up to")).toBe("look up to");
  expect(pickWord("don't")).toBe("don't");
  expect(pickWord("画蛇添足。")).toBe("画蛇添足");
  for (const s of ["", " … ", "123", "one\ntwo", "Stop! Now", "a b c d e f g", "这一整段话选下来是为了复制不是为了查词"]) expect(pickWord(s)).toBe("");
});

test("选中的词所在的句子", () => {
  const text = "It rained. Mr. Smith paid $3.50 at the bank (again). He left!\nNext line.";
  const at = (word: string) => sentenceAt(text, text.indexOf(word), text.indexOf(word) + word.length);
  expect(at("bank")).toBe("Mr. Smith paid $3.50 at the bank (again).");
  expect(at("rained")).toBe("It rained.");
  expect(at("left")).toBe("He left!");
  expect(at("Next")).toBe("Next line.");
  const quoted = "他说：“银行关门了。”然后走了。";
  expect(sentenceAt(quoted, 4, 6)).toBe("他说：“银行关门了。”");
  expect(sentenceAt(quoted, 12, 13)).toBe("然后走了。");
  const long = "word ".repeat(500);
  expect(sentenceAt(long, 1000, 1004).length).toBeLessThanOrEqual(610);
});

test("浮窗里的语言方向", () => {
  const zhEn = { from: "auto", to: "auto", src: "zh", dst: "en" };
  expect(langsFor("src", "银行", zhEn)).toEqual({ from: "auto", to: "auto" });
  expect(langsFor("dst", "bank", zhEn)).toEqual({ from: "en", to: "zh" });
  expect(langsFor("other", "bank", { ...zhEn, to: "ja" })).toEqual({ from: "auto", to: "zh" });
  expect(langsFor("other", "银行", { ...zhEn, to: "ja" })).toEqual({ from: "auto", to: "ja" });
  expect(langsFor("other", "bank", { ...zhEn, to: "zh-TW" })).toEqual({ from: "auto", to: "zh-TW" });
  expect(guessLang("これはペンです")).toBe("ja");
});

test("浮窗不超出窗口", () => {
  const view = { width: 800, height: 560 };
  const point = (x: number, y: number) => ({ left: x, right: x + 40, top: y, bottom: y + 18 });
  for (const size of [view, { width: 300, height: 200 }, { width: 1400, height: 900 }]) {
    for (let x = -20; x < size.width; x += 60) {
      for (let y = -10; y < size.height; y += 40) {
        const p = placePopover(point(x, y), size);
        expect(p.left).toBeGreaterThanOrEqual(8);
        expect(p.left + p.width).toBeLessThanOrEqual(size.width - 8);
        const offset = p.top ?? p.bottom!;
        expect(offset).toBeGreaterThanOrEqual(8);
        expect(offset + p.maxHeight).toBeLessThanOrEqual(size.height - 8 + 0.01);
      }
    }
  }
  expect(placePopover(point(300, 100), view).top).toBe(126);
  expect(placePopover(point(300, 480), view).bottom).toBe(88);
});
