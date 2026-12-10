/**
 * 源码编辑区按括号收起。
 *
 * 编辑器自带的折叠靠语法树，大文件只解析前面一段，有语法错误的地方也折不了。
 * 这里自己配对括号：整篇扫一遍，很快，写错的 JSON 也能收。
 */
import { Compartment, type EditorState, type Extension, type StateEffect, type Text } from "@codemirror/state";
import { EditorView, keymap } from "@codemirror/view";
import { codeFolding, foldCode, foldEffect, foldGutter, foldedRanges, foldService, unfoldCode, unfoldEffect } from "@codemirror/language";

/** 一对括号。from 到 to 是括号里面的内容，不含括号本身。 */
export interface Pair {
  from: number;
  to: number;
  /** 外面还套着几层 */
  depth: number;
  /** 里面有几项 */
  items: number;
  /** 跨了行 */
  multiline: boolean;
}

/** 配对括号，按左括号的位置排好。字符串里的不算；多出来的、缺一半的跳过。 */
export function scanPairs(text: string): Pair[] {
  const pairs: Pair[] = [];
  const open: { close: number; from: number; line: number; commas: number; filled: boolean }[] = [];
  let line = 0;
  for (let i = 0; i < text.length; i++) {
    const c = text.charCodeAt(i);
    if (c === 10) {
      line++;
      continue;
    }
    if (c <= 32) continue;
    const top = open[open.length - 1];
    if (c === 34 || c === 39) {
      if (top) top.filled = true;
      // 缺了结束引号时最多错到这一行为止。
      for (i++; i < text.length; i++) {
        const s = text.charCodeAt(i);
        if (s === c) break;
        if (s === 10) {
          i--;
          break;
        }
        if (s === 92 && text.charCodeAt(i + 1) !== 10) i++;
      }
    } else if (c === 123 || c === 91) {
      if (top) top.filled = true;
      open.push({ close: c + 2, from: i + 1, line, commas: 0, filled: false });
    } else if (c === 125 || c === 93) {
      let at = open.length - 1;
      while (at >= 0 && open[at]!.close !== c) at--;
      if (at < 0) continue;
      const p = open[at]!;
      open.length = at;
      if (p.filled) pairs.push({ from: p.from, to: i, depth: at, items: p.commas + 1, multiline: line > p.line });
    } else if (top) {
      if (c === 44) top.commas++;
      else top.filled = true;
    }
  }
  return pairs.sort((a, b) => a.from - b.from);
}

const cache = new WeakMap<Text, Pair[]>();
function pairsOf(state: EditorState) {
  let pairs = cache.get(state.doc);
  if (!pairs) cache.set(state.doc, (pairs = scanPairs(state.doc.toString())));
  return pairs;
}

/** 第一个左括号不早于 pos 的下标。 */
function indexFrom(pairs: Pair[], pos: number) {
  let lo = 0;
  let hi = pairs.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (pairs[mid]!.from < pos) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}

/**
 * 全部收起时收哪些：最外面那层留着，能看到第一层的键名；里面每一层都收，展开一个时它的下一层还是收着的。
 * 并排着好几个最外层（一行一个 JSON）时，它们也收。整篇压成一行时没有跨行的括号，就按括号收。
 */
export function foldTargets(all: Pair[]) {
  const multiline = all.filter((p) => p.multiline);
  const pairs = multiline.length ? multiline : all;
  const inner = pairs.filter((p) => p.depth > 0);
  return inner.length && pairs.length - inner.length <= 1 ? inner : pairs;
}

/** 收起全部。没有可以收的返回 false。 */
export function foldEverything(view: EditorView) {
  const targets = foldTargets(pairsOf(view.state));
  if (!targets.length) return false;
  // 光标不能留在收起来的地方，不然接着打的字看不见。
  const head = view.state.selection.main.head;
  const around = targets.filter((p) => p.from < head && p.to > head).sort((a, b) => a.from - b.from)[0];
  view.dispatch({
    effects: targets.map((p) => foldEffect.of({ from: p.from, to: p.to })),
    selection: around ? { anchor: around.from } : undefined,
  });
  return true;
}

/** 展开和 from 到 to 有重叠的；不给范围就是全部。 */
export function unfoldEffects(state: EditorState, from = 0, to = state.doc.length) {
  const effects: StateEffect<{ from: number; to: number }>[] = [];
  foldedRanges(state).between(from, to, (a, b) => {
    if (a <= to && b >= from) effects.push(unfoldEffect.of({ from: a, to: b }));
  });
  return effects;
}

/** 折叠的全部配置放在一个隔间里，去掉再装回来就是全部展开。 */
const slot = new Compartment();

export function unfoldEverything(view: EditorView) {
  const count = foldedRanges(view.state).size;
  if (count > 2000) {
    // 一处一处展开，十几万处要一秒多。
    view.dispatch({ effects: slot.reconfigure([]) });
    view.dispatch({ effects: slot.reconfigure(parts()) });
  } else if (count) {
    view.dispatch({ effects: unfoldEffects(view.state) });
  }
  return count > 0;
}

export const folding = (): Extension => slot.of(parts());

function parts(): Extension {
  return [
    foldService.of((state, start, end) => {
      const pairs = pairsOf(state);
      for (let i = indexFrom(pairs, start); i < pairs.length && pairs[i]!.from <= end; i++) {
        const p = pairs[i]!;
        if (p.multiline && p.to > end) return { from: p.from, to: p.to };
      }
      return null;
    }),
    codeFolding({
      preparePlaceholder: (state, range) => {
        const pairs = pairsOf(state);
        const p = pairs[indexFrom(pairs, range.from)];
        return p?.from === range.from ? p.items : 0;
      },
      placeholderDOM: (view, _onclick, items: number) => {
        const el = document.createElement("button");
        el.type = "button";
        el.className = "jx-fold-chip";
        el.textContent = items ? `${items.toLocaleString()} 项` : "…";
        el.title = "点击展开";
        // 一行里可能收着好几处，按位置找到点的这一处。
        el.onclick = (e) => {
          e.preventDefault();
          const pos = view.posAtDOM(el);
          const effects: StateEffect<{ from: number; to: number }>[] = [];
          foldedRanges(view.state).between(pos, pos, (from, to) => {
            if (from === pos) effects.push(unfoldEffect.of({ from, to }));
          });
          view.dispatch({ effects });
        };
        return el;
      },
    }),
    foldGutter({
      markerDOM: (open) => {
        const el = document.createElement("span");
        el.className = "jx-fold-mark" + (open ? " is-open" : "");
        el.title = open ? "收起" : "展开";
        return el;
      },
    }),
    keymap.of([
      { key: "Ctrl-Shift-[", mac: "Cmd-Alt-[", run: foldCode },
      { key: "Ctrl-Shift-]", mac: "Cmd-Alt-]", run: unfoldCode },
      { key: "Ctrl-Alt-[", run: foldEverything },
      { key: "Ctrl-Alt-]", run: unfoldEverything },
    ]),
  ];
}
