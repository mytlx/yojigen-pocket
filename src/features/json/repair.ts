/**
 * JSON 修复：找出“改哪一个符号就能接着往下解析”。
 *
 * 解析器发现错误的位置，常常在真正出错的位置后面：少了结束引号，要读到下一个引号才发现；
 * 少了一个 "}"，要到文件末尾才发现。只按解析器当场给的修法改，经常越改越乱。
 *
 * 这里的做法：在出错位置附近（往前若干个记号、字符串内部、缩进回退的行尾）列出所有
 * “补一个符号 / 删一个符号”的候选改法，逐个试：
 *   1. 改完整篇就合法的，直接选它（多个都合法时，看哪个和缩进对得上）；
 *   2. 都不能一步改好时，选能让解析走得最远的那个，下一步再接着修。
 * 报错的位置也用这个改法的位置——那才是真正少了（或多了）符号的地方。
 */
import { DocumentIndex, Fault, Reached, lineColumn, type Correction } from "./document";

export interface Edit {
  from: number;
  to: number;
  insert: string;
}

export interface RepairPlan {
  edit: Edit;
  /** 就是解析器自己给的修法。 */
  own: boolean;
  /** 这一步改完整篇就合法了。 */
  complete: boolean;
  message: string;
  hint?: string;
  label: string;
}

export interface PlanOptions {
  /** 最多花多少毫秒。超时就用到目前为止最好的。 */
  budgetMs?: number;
}

interface Token {
  start: number;
  end: number;
  kind: "str" | "punct" | "word";
  closed?: boolean;
}

interface Candidate extends Edit {
  own?: boolean;
  /** 越小越优先。 */
  rank: number;
}

const OPEN_CLOSE: Record<string, string> = { "{": "}", "[": "]" };
const LOOKAHEAD = 4096;

/** 粗略分词：字符串、结构符号、其他连续字符。字符串遇到换行就算结束（JSON 字符串不能跨行）。 */
function tokenize(source: string, to: number): Token[] {
  const out: Token[] = [];
  let i = 0;
  const end = Math.min(source.length, to);
  while (i < end) {
    const c = source[i]!;
    if (c === " " || c === "\t" || c === "\n" || c === "\r") {
      i++;
      continue;
    }
    if (c === '"') {
      const start = i++;
      let closed = false;
      while (i < source.length) {
        const ch = source[i]!;
        if (ch === "\\") {
          i += 2;
          continue;
        }
        if (ch === "\n" || ch === "\r") break;
        i++;
        if (ch === '"') {
          closed = true;
          break;
        }
      }
      out.push({ start, end: Math.min(i, source.length), kind: "str", closed });
      continue;
    }
    if ("{}[],:".includes(c)) {
      out.push({ start: i, end: i + 1, kind: "punct" });
      i++;
      continue;
    }
    const start = i;
    while (i < source.length && !' \t\n\r{}[],:"'.includes(source[i]!)) i++;
    out.push({ start, end: i, kind: "word" });
  }
  return out;
}

function lineStart(source: string, pos: number) {
  let i = pos;
  while (i > 0 && source[i - 1] !== "\n" && source[i - 1] !== "\r") i--;
  return i;
}

function indentAt(source: string, start: number) {
  let i = start;
  while (source[i] === " " || source[i] === "\t") i++;
  return i - start;
}

function apply(source: string, e: Edit) {
  return source.slice(0, e.from) + e.insert + source.slice(e.to);
}

function valid(text: string) {
  try {
    JSON.parse(text);
    return true;
  } catch {
    return false;
  }
}

/**
 * 缩进有多“对得上”，用来在几个都能改好的方案里挑一个：
 *   - 独占一行开头的 "}"、"]"，和配对的开括号所在行缩进一样，加分，否则减分；
 *   - 独占一行开头的成员（键或数组元素），和同一个容器里第一个成员缩进一样，加分，否则减分。
 * 压缩成一行的 JSON 全是 0 分，不影响别的排序。
 */
function indentScore(text: string): number {
  const stack: { open: number; member: number }[] = [];
  let score = 0;
  let inStr = false;
  let lineBegin = 0;
  let firstOnLine = true;
  let last = ""; // 上一个有意义的字符
  for (let i = 0; i < text.length; i++) {
    const c = text[i]!;
    if (inStr) {
      if (c === "\\") i++;
      else if (c === '"' || c === "\n") inStr = false;
      continue;
    }
    if (c === "\n") {
      lineBegin = i + 1;
      firstOnLine = true;
      continue;
    }
    if (c === " " || c === "\t" || c === "\r") continue;
    const col = i - lineBegin;
    if (c === "}" || c === "]") {
      const top = stack.pop();
      if (firstOnLine && top) score += top.open === col ? 1 : -1;
    } else {
      // 成员的开头：紧跟在开括号或逗号后面。
      const top = stack[stack.length - 1];
      if (top && firstOnLine && (last === "{" || last === "[" || last === ",")) {
        if (top.member < 0) top.member = col;
        else score += top.member === col ? 1 : -1;
      }
      if (c === '"') inStr = true;
      else if (c === "{" || c === "[") stack.push({ open: indentAt(text, lineBegin), member: -1 });
    }
    last = c;
    firstOnLine = false;
  }
  return score;
}

/** 找出和 pos 处的闭括号配对的开括号在第几行。 */
function openerLine(text: string, pos: number): { line: number; ch: string } | undefined {
  const stack: number[] = [];
  let inStr = false;
  for (let i = 0; i <= pos && i < text.length; i++) {
    const c = text[i]!;
    if (inStr) {
      if (c === "\\") i++;
      else if (c === '"' || c === "\n") inStr = false;
      continue;
    }
    if (c === '"') inStr = true;
    else if (c === "{" || c === "[") stack.push(i);
    else if (c === "}" || c === "]") {
      const open = stack.pop();
      if (i === pos) return open === undefined ? undefined : { line: lineColumn(text, open).line, ch: text[open]! };
    }
  }
  return undefined;
}

/** 列出出错位置附近值得一试的改法。 */
function candidates(source: string, fault: Fault): Candidate[] {
  const frontier = Math.min(source.length, Math.max(fault.frontier, fault.offset));
  const tokens = tokenize(source, frontier + 200);
  let at = tokens.findIndex((t) => t.end > frontier);
  if (at < 0) at = tokens.length;
  const big = source.length > 300_000;
  const back = big ? 5 : 9;
  const window = tokens.slice(Math.max(0, at - back), at + 2);

  const out: Candidate[] = [];
  const seen = new Set<string>();
  const add = (from: number, to: number, insert: string, rank: number, own = false) => {
    if (from < 0 || to > source.length || from > to) return;
    const key = `${from}:${to}:${insert}`;
    if (seen.has(key)) return;
    seen.add(key);
    out.push({ from, to, insert, rank, own });
  };

  if (fault.fix) add(fault.fix.from, fault.fix.to, fault.fix.insert, 0, true);

  // 记号的边界：补一个符号。
  const inserts = ['"', ",", ":", "}", "]", "{", "["];
  const bounds = new Set<number>([frontier, fault.offset]);
  for (const t of window) {
    bounds.add(t.start);
    bounds.add(t.end);
  }
  for (const pos of bounds) {
    if (pos < 0 || pos > source.length) continue;
    const dist = Math.abs(frontier - pos);
    inserts.forEach((ch, i) => add(pos, pos, ch, 10 + dist / 1000 + i / 100));
  }

  // 记号本身：删掉一个多余的符号（结构符号、字符串两端的引号）。
  for (const t of window) {
    const dist = Math.abs(frontier - t.start) / 1000;
    if (t.kind === "punct") add(t.start, t.end, "", 12 + dist);
    if (t.kind === "str") {
      add(t.start, t.start + 1, "", 13 + dist);
      if (t.closed && t.end - t.start >= 2) add(t.end - 1, t.end, "", 13 + dist);
    }
  }

  // 少了开括号：多半该补在前面那个完整的值（成对括号）的开头，比如一串对象前面少了 "["。
  const tokensBefore = tokens.slice(0, Math.min(at, tokens.length));
  for (let k = tokensBefore.length - 1, seenClosers = 0; k >= 0 && k >= tokensBefore.length - back - 2 && seenClosers < 3; k--) {
    const t = tokensBefore[k]!;
    const ch = source[t.start];
    if (t.kind !== "punct" || (ch !== "}" && ch !== "]")) continue;
    seenClosers++;
    let depth = 0;
    for (let m = k; m >= 0; m--) {
      const u = tokensBefore[m]!;
      if (u.kind !== "punct") continue;
      const uc = source[u.start];
      if (uc === "}" || uc === "]") depth++;
      else if (uc === "{" || uc === "[") {
        if (--depth === 0) {
          const dist = Math.abs(frontier - u.start) / 1000;
          add(u.start, u.start, "[", 14 + dist);
          add(u.start, u.start, "{", 14 + dist + 0.001);
          break;
        }
      }
    }
  }

  // 长得像的符号：中文标点、单引号、弯引号、全角括号，换成对应的 JSON 符号。
  const lookalike: Record<string, string> = {
    "'": '"', "‘": '"', "’": '"', "“": '"', "”": '"', "`": '"', "＂": '"',
    "，": ",", "、": ",", "；": ",", ";": ",", "：": ":",
    "｛": "{", "｝": "}", "【": "[", "】": "]", "［": "[", "］": "]",
  };
  const scanFrom = window.length ? window[0]!.start : Math.max(0, frontier - 200);
  for (let q = scanFrom; q < Math.min(source.length, frontier + 80); q++) {
    const to = lookalike[source[q]!];
    if (to) add(q, q + 1, to, 9.5 + Math.abs(frontier - q) / 1000);
  }

  // 字符串内部：少了结束引号时，引号应该补在逗号、冒号、括号或空格前面。
  for (const t of window) {
    if (t.kind !== "str" || t.end - t.start < 3) continue;
    const spots: number[] = [];
    for (let q = t.start + 1; q < t.end; q++) {
      const c = source[q]!;
      const prev = source[q - 1]!;
      if (",:}]".includes(c) || ((c === " " || c === "\t") && prev !== " " && prev !== "\t")) spots.push(q);
    }
    if (t.closed) spots.push(t.end - 1);
    else spots.push(t.end);
    for (const q of spots.slice(-16)) add(q, q, '"', 11 + Math.abs(frontier - q) / 1000);
  }

  // 少了闭括号：多半该补在缩进往回退的那一行末尾（逗号前面）。少了闭括号时报什么错都有可能，所以总是看一看。
  {
    let spots = 0;
    let lines = 0;
    let i = lineStart(source, Math.min(frontier, source.length));
    while (i > 0 && spots < 30 && lines++ < 4000) {
      const prevEnd = i - 1; // 上一行的换行符
      const prevStart = lineStart(source, prevEnd);
      const line = source.slice(prevStart, prevEnd).replace(/\r$/, "");
      const content = line.trimEnd();
      // 空行、或者以逗号 / 闭括号开头的行：闭括号原本多半就在这一行的缩进处。
      const ownIndent = indentAt(source, prevStart);
      const rest = content.slice(ownIndent);
      if (rest === "" || /^[,\]}]/.test(rest)) {
        const pos = prevStart + Math.min(ownIndent, line.length);
        add(pos, pos, "}", 13.5 + spots / 100);
        add(pos, pos, "]", 13.5 + spots / 100 + 0.001);
        if (rest === "") {
          // 空出来的一行也可能原本是个开括号。
          add(pos, pos, "{", 13.6 + spots / 100);
          add(pos, pos, "[", 13.6 + spots / 100 + 0.001);
        }
        spots++;
      }
      // 行尾留着空格（"key": ⎵）：开括号多半原本在那里。
      if (rest !== "" && line.length > content.length && /[:,[{]$/.test(content)) {
        const pos = prevStart + content.length + 1;
        add(pos, pos, "[", 9.9);
        add(pos, pos, "{", 9.91);
      }
      if (content.trim()) {
        const nextIndent = indentAt(source, i);
        if (nextIndent < indentAt(source, prevStart)) {
          let pos = prevStart + content.length;
          if (source[pos - 1] === ",") pos--;
          add(pos, pos, "}", 14 + spots / 100);
          add(pos, pos, "]", 14 + spots / 100 + 0.001);
          spots++;
        }
      }
      i = prevStart;
    }
  }

  // 少了值：补上 null。
  if (fault.message.startsWith("缺少 JSON 值")) add(fault.offset, fault.offset, "null", 15);

  return out;
}

/**
 * 解析能走到哪：改完以后在原文里的位置。停在原地、但报的是另一种错，算前进了半步
 * （比如补上逗号以后，同一个位置变成“键名缺少引号”——这一处已经过去了）。
 */
function reach(source: string, c: Candidate, fault: Fault, frontier: number): number {
  const text = apply(source, c);
  try {
    new DocumentIndex(text, { limit: frontier + LOOKAHEAD + c.insert.length });
    return Infinity;
  } catch (e) {
    let pos: number;
    if (e instanceof Reached) pos = e.pos;
    else if (e instanceof Fault) pos = e.frontier;
    else return -Infinity;
    const delta = c.insert.length - (c.to - c.from);
    const mapped = pos > c.from ? pos - delta : pos;
    if (mapped === frontier && e instanceof Fault && e.message !== fault.message) return frontier + 0.5;
    return mapped;
  }
}

/** 一步就能改成合法 JSON 的改法（多个时挑和缩进最对得上的）。 */
function completing(source: string, list: Candidate[], deadline: number): Candidate | undefined {
  const done: Candidate[] = [];
  const results = new Set<string>();
  for (const c of list) {
    const text = apply(source, c);
    if (results.has(text)) continue;
    results.add(text);
    if (valid(text)) done.push(c);
    if (performance.now() > deadline && done.length) break;
  }
  if (!done.length) return undefined;
  let best = done[0]!;
  if (done.length > 1) {
    const scored = done.map((c) => ({ c, s: indentScore(apply(source, c)) }));
    scored.sort((a, b) => b.s - a.s || (a.c.own === b.c.own ? 0 : a.c.own ? -1 : 1) || a.c.rank - b.c.rank);
    best = scored[0]!.c;
  }
  // 极深的嵌套原生解析认、我们不认：再确认一遍。
  try {
    new DocumentIndex(apply(source, best));
    return best;
  } catch {
    return undefined;
  }
}

function faultOf(text: string): Fault | null | undefined {
  try {
    new DocumentIndex(text);
    return null;
  } catch (e) {
    return e instanceof Fault ? e : undefined;
  }
}

/**
 * 这一步改动是不是把结构吞进了字符串：补的引号开了一个新字符串（或者删掉的是结束引号），
 * 而被它包进字符串里的那一段带着冒号、括号，或者一直到行尾都没有结束引号。
 * 这种改法看上去“走得很远”，其实是把一整段结构当成了文字。
 */
function swallows(source: string, c: Candidate): boolean {
  const adds = c.insert.includes('"');
  const removes = source.slice(c.from, c.to).includes('"');
  if (!adds && !removes) return false;
  const text = apply(source, c);
  // c.from 处在不在字符串里（从行首数引号；JSON 字符串不跨行）。
  let inside = false;
  for (let k = lineStart(text, c.from); k < c.from; k++) {
    const ch = text[k]!;
    if (ch === "\\" && inside) k++;
    else if (ch === '"') inside = !inside;
  }
  let from: number;
  if (adds) {
    if (inside) return false; // 补的是结束引号
    from = c.from + 1;
  } else {
    if (!inside) return false; // 删的是开头的引号
    from = c.from;
  }
  let end = from;
  while (end < text.length) {
    const ch = text[end]!;
    if (ch === "\\") {
      end += 2;
      continue;
    }
    if (ch === '"' || ch === "\n" || ch === "\r") break;
    end++;
  }
  if (text[end] !== '"') return true; // 一直到行尾都没结束
  return /[:{}[\]]/.test(text.slice(from, end));
}

/** 给出修这个错误最好的一步。不知道怎么改时返回 undefined。 */
export function planRepair(source: string, fault: Fault, opts: PlanOptions = {}): RepairPlan | undefined {
  const deadline = performance.now() + (opts.budgetMs ?? 400);
  const list = candidates(source, fault).sort((a, b) => a.rank - b.rank);
  const frontier = Math.max(fault.frontier, fault.offset);

  // 第一轮：一步就能改好的。
  const one = completing(source, list, deadline);
  if (one) return describe(source, one, fault, true);

  // 第二轮：改完能往下走的。把结构吞进字符串的改法放到最后，别的都不行才考虑。
  const moving: { c: Candidate; r: number }[] = [];
  const swallowing: { c: Candidate; r: number }[] = [];
  for (const c of list) {
    if (performance.now() > deadline && moving.length) break;
    const r = reach(source, c, fault, frontier);
    if (r > frontier) (swallows(source, c) ? swallowing : moving).push({ c, r });
  }
  if (!moving.length) moving.push(...swallowing);
  if (!moving.length) return undefined;
  const own = moving.find((m) => m.c.own);
  // 只看“走得最远”会上当：补一个引号把整行吞进字符串里，看上去也走得很远。
  // 所以再往前看一步：哪个改完以后再改一处就能整篇合法，就选哪个。
  const top = [...moving].sort((a, b) => b.r - a.r || a.c.rank - b.c.rank).slice(0, 4);
  if (own && !top.includes(own)) top.unshift(own);
  else if (own) top.sort((a, b) => (a === own ? -1 : b === own ? 1 : 0));
  const further: { m: { c: Candidate; r: number }; r2: number }[] = [];
  for (const m of top) {
    if (performance.now() > deadline) break;
    const next = apply(source, m.c);
    const f = faultOf(next);
    if (f === null) return describe(source, m.c, fault, true);
    if (!f) continue;
    const nextList = candidates(next, f).sort((a, b) => a.rank - b.rank);
    if (completing(next, nextList, deadline)) return describe(source, m.c, fault, false);
    // 再走一步能走多远（换回原文的位置）。
    const nextFrontier = Math.max(f.frontier, f.offset);
    let r2 = nextFrontier;
    for (const c of nextList) {
      if (performance.now() > deadline) break;
      r2 = Math.max(r2, reach(next, c, f, nextFrontier));
    }
    const delta = m.c.insert.length - (m.c.to - m.c.from);
    further.push({ m, r2: r2 > m.c.from ? r2 - delta : r2 });
  }
  // 两步之内都改不好：比两步以后谁走得远。差不多远时信解析器自己的修法（它认得中文标点、单引号、注释这些）。
  if (further.length) {
    const bestR2 = Math.max(...further.map((x) => x.r2));
    const ownF = further.find((x) => x.m === own);
    if (ownF && ownF.r2 >= bestR2 - 2) return describe(source, ownF.m.c, fault, false);
    const pick = further.find((x) => x.r2 === bestR2)!;
    return describe(source, pick.m.c, fault, false);
  }
  return describe(source, (own ?? top[0]!).c, fault, false);
}

/** 把一步改法说成人话。 */
function describe(source: string, c: Candidate, fault: Fault, complete: boolean): RepairPlan {
  const edit = { from: c.from, to: c.to, insert: c.insert };
  if (c.own && fault.fix) {
    return { edit, own: true, complete, message: fault.message, hint: fault.hint, label: fault.fix.label };
  }
  const plan = (message: string, label: string, hint?: string): RepairPlan => {
    const found = lineColumn(source, fault.frontier);
    const here = lineColumn(source, c.from);
    if (found.line !== here.line) {
      const where = `读到第 ${found.line} 行时才发现`;
      hint = hint ? `${hint}；${where}` : where;
    }
    return { edit, own: false, complete, message, hint, label };
  };

  if (c.to - c.from === 1 && c.insert.length === 1 && c.insert !== source[c.from]) {
    const was = source[c.from]!;
    const name: Record<string, string> = { '"': "英文双引号", ",": "英文逗号", ":": "英文冒号", "{": "{", "}": "}", "[": "[", "]": "]" };
    return plan(`应该用${name[c.insert] ?? c.insert} "${c.insert}"，而不是 "${was}"`, `改为 ${c.insert}`);
  }
  if (c.insert === "") {
    const ch = source.slice(c.from, c.to);
    if (ch === ",") return plan("多余的逗号", "删除逗号");
    if (ch === '"') return plan("多余的引号", "删除引号");
    if (ch === ":") return plan('多余的冒号 ":"', "删除冒号");
    return plan(`多余的 "${ch}"`, `删除 ${ch}`);
  }
  switch (c.insert) {
    case '"': {
      const tokens = tokenize(source, c.from + 1);
      const inside = tokens.find((t) => t.kind === "str" && t.start < c.from && c.from <= t.end && (!t.closed || c.from < t.end));
      if (inside) {
        const open = lineColumn(source, inside.start);
        return plan("字符串缺少结束引号", "补上引号", `从第 ${open.line} 行第 ${open.column} 列开始的引号没有闭合`);
      }
      const next = source[c.from];
      if (next !== undefined && !' \t\r\n{}[],:"'.includes(next)) return plan("缺少开头的引号", "补上引号", '字符串和键名都要用英文双引号 "..." 包起来');
      return plan('缺少引号 "', "补上引号");
    }
    case ",":
      return plan('缺少逗号 ","', "补上逗号", "对象或数组的元素之间要用英文逗号分隔");
    case ":":
      return plan('键名后缺少冒号 ":"', "补上冒号");
    case "}":
    case "]": {
      const pair = openerLine(apply(source, c), c.from);
      const what = c.insert === "}" ? "对象" : "数组";
      return plan(`${what}缺少结束括号 "${c.insert}"`, `补上 ${c.insert}`, pair ? `与第 ${pair.line} 行的 "${pair.ch}" 配对` : undefined);
    }
    case "{":
    case "[":
      return plan(`缺少开始括号 "${c.insert}"`, `补上 ${c.insert}`, `和后面的 "${OPEN_CLOSE[c.insert]}" 配对`);
    case "null":
      return plan("这里缺少值", "补上 null", "可以补上 null，或者填入实际的值");
  }
  return plan("这里少了符号", `补上 ${c.insert}`);
}

/** 把修法转成界面上用的“一键修复”。 */
export function correctionOf(plan: RepairPlan): Correction {
  return { ...plan.edit, label: plan.label };
}

/** 修复全部：一步一步修，直到合法、没法再修，或者超时。 */
export function repairJson(
  source: string,
  opts: { maxSteps?: number; budgetMs?: number } = {},
): { text: string; fixes: number; complete: boolean } {
  const deadline = performance.now() + (opts.budgetMs ?? 2500);
  let current = source;
  let fixes = 0;
  const seen = new Set<string>([source]);
  for (let step = 0; step < (opts.maxSteps ?? 200); step++) {
    if (!current.trim()) return { text: current, fixes, complete: false };
    let fault: Fault;
    try {
      new DocumentIndex(current);
      return { text: current, fixes, complete: true };
    } catch (e) {
      if (!(e instanceof Fault)) return { text: current, fixes, complete: false };
      fault = e;
    }
    const left = deadline - performance.now();
    if (left <= 0) return { text: current, fixes, complete: false };
    const plan = planRepair(current, fault, { budgetMs: Math.min(left, 600) });
    if (!plan) return { text: current, fixes, complete: false };
    const next = apply(current, plan.edit);
    if (seen.has(next)) return { text: current, fixes, complete: false }; // 改回去了：别兜圈子
    seen.add(next);
    current = next;
    fixes++;
  }
  return { text: current, fixes, complete: valid(current) };
}
