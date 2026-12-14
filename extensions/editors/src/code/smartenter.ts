import { indentUnit } from "@codemirror/language";
import type { EditorView } from "@codemirror/view";

/**
 * IDEA 的两个换行快捷键：
 *   Ctrl+Alt+Enter    在当前行上面另起一行
 *   Ctrl+Shift+Enter  补全当前语句：缺的括号、引号、分号、冒号、大括号补上；已经完整就到下一行
 *
 * 只按行和关键字判断，不做完整的语法分析：草稿里的代码常常是不完整的，分析器在这种时候反而靠不住。
 */

/** 用大括号分块的语言；其中 semi 里的语句以分号结尾。 */
const BRACES = new Set(["javascript", "typescript", "java", "c", "cpp", "csharp", "php", "go", "rust", "swift", "kotlin", "css", "powershell", "perl", "r"]);
const SEMI = new Set(["javascript", "typescript", "java", "c", "cpp", "csharp", "php", "rust", "perl", "sql", "css"]);
/** 条件要写在圆括号里的语言。 */
const PARENS = new Set(["javascript", "typescript", "java", "c", "cpp", "csharp", "php", "powershell", "perl", "r"]);
const HASH_COMMENT = new Set(["python", "shell", "ruby", "perl", "r", "yaml", "toml", "powershell", "php"]);
const DASH_COMMENT = new Set(["sql", "lua"]);

export interface StatementPlan {
  /** 插到代码末尾（行尾注释之前）的文字。 */
  append: string;
  /** 代码末尾在这一行里的位置。 */
  at: number;
  /** 需要另起一块：光标放进块里，close 是收尾的那一行（空串表示不用收尾，例如 Python）。 */
  block?: { close: string };
  /** 光标要停在补出来的空圆括号里（相对这一行的位置）。 */
  caret?: number;
}

const closerOf: Record<string, string> = { "(": ")", "[": "]", "{": "}" };

interface Scan {
  stack: string[];
  quote: string;
  end: number;
}

/** 扫一段代码：还没闭合的括号和引号，以及去掉行尾注释后代码到哪里为止。 */
function scan(text: string, lang: string, start: Scan = { stack: [], quote: "", end: 0 }, stopWhenEmpty = false): Scan {
  const stack = [...start.stack];
  let quote = start.quote;
  let end = 0;
  for (let i = 0; i < text.length; i++) {
    const c = text[i]!;
    if (c === "\n") {
      if (quote && quote !== "`") quote = "";
      continue;
    }
    if (quote) {
      end = i + 1;
      if (c === "\\") i++;
      else if (c === quote) quote = "";
      continue;
    }
    const two = text.slice(i, i + 2);
    const comment = (two === "//" && BRACES.has(lang) && lang !== "css") || (two === "--" && DASH_COMMENT.has(lang)) || (c === "#" && HASH_COMMENT.has(lang) && (i === 0 || /\s/.test(text[i - 1]!)));
    if (comment) {
      const nl = text.indexOf("\n", i);
      if (nl < 0) break;
      i = nl - 1;
      continue;
    }
    if (two === "/*") {
      const close = text.indexOf("*/", i + 2);
      if (close < 0) break;
      i = close + 1;
      continue;
    }
    if (/\s/.test(c)) continue;
    end = i + 1;
    // 单引号在 Rust 里还是生命周期（'a），不当引号看。
    if (c === '"' || c === "`" || (c === "'" && !(lang === "rust" && !/^'(\\.|[^\\])'/.test(text.slice(i, i + 4))))) quote = c;
    else if (c === "(" || c === "[" || c === "{") stack.push(c);
    else if ((c === ")" || c === "]" || c === "}") && stack.length && closerOf[stack[stack.length - 1]!] === c) {
      stack.pop();
      if (stopWhenEmpty && stack.length === 0) return { stack, quote, end };
    }
  }
  return { stack, quote, end };
}

const NOT_DECL = /^(return|throw|new|else|await|yield|goto|typeof|delete|case|echo|print|co_return|co_await|go|defer|import|package|using|export\s+default\s+\w+\s*\()\b/;

/** 这一行是不是一个块的开头（if、for、函数、类……）。 */
function isHeader(code: string, lang: string): boolean {
  if (lang === "css") return !code.includes(":") || /^(@media|@supports|@container|@layer|@keyframes|&|:|\.|#|\[)/.test(code);
  if (/^(}\s*)?(if|for|foreach|while|switch|catch|synchronized|lock|unless|until|else|try|finally|do|guard|match|loop|unsafe|select|when|elseif)\b/i.test(code)) {
    // do-while 的结尾 “} while (x)” 是语句，不是块。
    return !/^}\s*while\b/.test(code);
  }
  if (/=>$/.test(code)) return true;
  if (NOT_DECL.test(code)) return false;
  if (/^(?:[\w@]+(?:\([^)]*\))?\s+)*(class|interface|enum|struct|trait|impl|namespace|record|protocol|extension|union|object|mod)\b\s*[\w<]/.test(code) && !/[=;]/.test(code)) return !(lang === "rust" && /\)$/.test(code));
  if (/^type\s+\w+.*\b(struct|interface)$/.test(code)) return true;
  if (/^(?:[\w]+(?:\(\w+\))?\s+)*(function\*?|fn|func|fun|sub)\b/.test(code) && (code.includes("(") || lang === "perl" || lang === "powershell")) return true;
  // 没有关键字的方法和函数定义：int main(void)、public String name(int a) throws X
  if (/^(java|c|cpp|csharp|php)$/.test(lang) && !code.includes("=") && /^[\w<>[\],.?&*:\s]+[\s*&]~?[\w:]+\s*\([^;]*\)\s*(const|noexcept|override|throws\s+[\w.,\s]+)*$/.test(code)) return true;
  return false;
}

/** 算出当前行要补什么。rest 是后面的代码，用来判断括号是不是在下面才闭合。 */
export function planStatement(line: string, rest: string, lang: string): StatementPlan {
  const s = scan(line, lang);
  const at = s.end;
  const code = line.slice(0, at).trim();
  const none: StatementPlan = { append: "", at };
  if (!code) return none;

  let append = "";
  if (s.quote) append += s.quote;
  const open = [...s.stack];
  const trailingBrace = open.length > 0 && /\{$/.test(code) ? open.pop() : undefined;
  // 在后面几行才闭合的括号（参数分行写）不用补。
  const closedLater = (stack: string[]) => stack.length > 0 && !s.quote && scan(rest, lang, { stack, quote: "", end: 0 }, true).stack.length === 0;
  if (open.length && !closedLater([...open, ...(trailingBrace ? ["{"] : [])])) {
    if (!trailingBrace) append += open.reverse().map((c) => closerOf[c]).join("");
  } else if (open.length) return { ...none, append };
  const full = code + append;

  // 已经写了 “{”：后面没有对应的 “}” 就补上。
  if (trailingBrace && BRACES.has(lang)) return closedLater(["{"]) ? { ...none, block: { close: "" } } : { append, at, block: { close: "}" } };

  if (BRACES.has(lang)) {
    if (isHeader(full, lang) && !/[;{}]$/.test(full)) {
      // 下一行已经是单独的 “{”（大括号换行写的风格）。
      if (/^\s*\{/.test(rest)) return { append, at };
      if (PARENS.has(lang)) {
        const bare = /^(?:}\s*)?(?:else\s+)?(if|for|foreach|while|switch|catch)\s*(\(\s*\))?$/.exec(full);
        if (bare) {
          const add = bare[2] ? append : `${append} ()`;
          return { append: `${add} {`, at, block: { close: "}" }, caret: bare[2] ? at + append.length - 1 : at + add.length - 1 };
        }
      }
      return { append: `${append} {`, at, block: { close: /=>$/.test(full) && SEMI.has(lang) && /=[^=>]/.test(full) ? "};" : "}" } };
    }
  }
  if (lang === "python") {
    if (/^(if|elif|else|for|while|def|class|with|try|except|finally|match|case|async\s+(def|for|with))\b/.test(full) || /:$/.test(full)) {
      const body = !/^(else|try|finally)\b/.test(full) && /^def\s+\w+$/.test(full) ? "()" : "";
      return { append: append + body + (/:$/.test(full) ? "" : ":"), at, block: { close: "" } };
    }
  }
  if (lang === "shell") {
    if (/^(if|elif)\b/.test(full)) return { append: append + (/\bthen$/.test(full) ? "" : /;$/.test(full) ? " then" : "; then"), at, block: { close: /^if/.test(full) ? "fi" : "" } };
    if (/^(for|while|until)\b/.test(full)) return { append: append + (/\bdo$/.test(full) ? "" : /;$/.test(full) ? " do" : "; do"), at, block: { close: "done" } };
    if (/^case\b/.test(full)) return { append: append + (/\bin$/.test(full) ? "" : " in"), at, block: { close: "esac" } };
    if (/^(function\s+[\w-]+(\s*\(\s*\))?|[\w-]+\s*\(\s*\))$/.test(full)) return { append: `${append} {`, at, block: { close: "}" } };
    if (/\{$/.test(full)) return { append, at, block: { close: "}" } };
    if (/^else$/.test(full)) return { append, at, block: { close: "" } };
  }
  if (lang === "ruby" && (/^(def|class|module|if|unless|while|until|case|begin|for)\b/.test(full) || /\bdo(\s*\|[^|]*\|)?$/.test(full))) return { append, at, block: { close: "end" } };
  if (lang === "lua") {
    if (/^(if|elseif)\b/.test(full)) return { append: append + (/\bthen$/.test(full) ? "" : " then"), at, block: { close: /^if/.test(full) ? "end" : "" } };
    if (/^(for|while)\b/.test(full)) return { append: append + (/\bdo$/.test(full) ? "" : " do"), at, block: { close: "end" } };
    if (/^(local\s+)?function\b|=\s*function\s*\([^)]*\)$/.test(full)) return { append, at, block: { close: "end" } };
  }

  if (SEMI.has(lang)) {
    const skip =
      /[;,{:(\[&|+\-*/=<>.?\\]$/.test(full) && !/(\+\+|--)$/.test(full) // 还没写完，或者本来就不用分号
      || (/}$/.test(full) && !/=|^(return|throw)\b/.test(full)) // 块的结尾
      || /^(#|@|<\?)/.test(full); // 预处理、注解
    // SQL 一条语句常写成好几行，只有后面没有接着写的内容时才补分号。
    if (!skip && (lang !== "sql" || /^\s*(\n|$)/.test(rest))) append += ";";
  }
  return { append, at };
}

function leading(text: string) {
  return /^\s*/.exec(text)![0];
}

/** 在当前行上面另起一行，光标在同样的缩进处。 */
export function newLineAbove(view: EditorView): boolean {
  const { state } = view;
  if (state.readOnly) return false;
  const line = state.doc.lineAt(state.selection.main.head);
  // 停在 “}” 这一行时，上面一行在块里面，要多缩进一级。
  const inner = /^\s*([}\])]|end\b|fi\b|done\b|esac\b)/.test(line.text) ? state.facet(indentUnit) : "";
  const indent = leading(line.text) + inner;
  view.dispatch({ changes: { from: line.from, insert: `${indent}\n` }, selection: { anchor: line.from + indent.length }, scrollIntoView: true, userEvent: "input" });
  return true;
}

/** 补全当前语句。补了东西光标停在语句末尾（再按一次到下一行）；本来就完整的直接到下一行。 */
export function completeStatement(view: EditorView, lang: string): boolean {
  const { state } = view;
  if (state.readOnly) return false;
  const line = state.doc.lineAt(state.selection.main.head);
  const rest = line.number < state.doc.lines ? state.doc.sliceString(line.to + 1, Math.min(state.doc.length, line.to + 20000)) : "";
  const plan = planStatement(line.text, rest, lang);
  const indent = leading(line.text);
  const at = line.from + plan.at;
  const send = (changes: { from: number; insert: string }[], anchor: number) => view.dispatch({ changes, selection: { anchor }, scrollIntoView: true, userEvent: "input" });

  if (plan.block) {
    const body = indent + state.facet(indentUnit);
    // 下面已经有更深一级的内容或收尾的那一行，说明块是写好的，只进去另起一行。
    const next = /^(?:[ \t]*\n)*([ \t]*)(\S+)/.exec(rest);
    const exists = !plan.append && !!next && (next[1]!.length > indent.length || (next[1] === indent && next[2]!.startsWith(plan.block.close || "\0")));
    const tail = plan.block.close && !exists ? `\n${indent}${plan.block.close}` : "";
    const changes = [
      ...(plan.append ? [{ from: at, insert: plan.append }] : []),
      { from: line.to, insert: `\n${body}${tail}` },
    ];
    send(changes, plan.caret !== undefined ? line.from + plan.caret : line.to + plan.append.length + 1 + body.length);
    return true;
  }
  if (plan.append) {
    send([{ from: at, insert: plan.append }], at + plan.append.length);
    return true;
  }
  send([{ from: line.to, insert: `\n${indent}` }], line.to + 1 + indent.length);
  return true;
}
