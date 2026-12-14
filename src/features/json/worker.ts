import {
  DocumentIndex,
  Fault,
  lineColumn,
  pageSize,
  validateUnescape,
  type CopyFormat,
  type Diagnostic,
  type Match,
  type Options,
  type Result,
} from "./document";
import { normalizeEscapes } from "./escapes";
import { correctionOf, planRepair, repairJson } from "./repair";

/** 边打字边诊断时，多大的文档还值得找“最好的改法”（在后台线程里，每次最多一两百毫秒）。 */
const SMART_LIMIT = 400_000;
/** “修复全部”按钮上的数字要先把整篇修一遍才知道，太大的文档不预先算。 */
const COUNT_LIMIT = 120_000;

let index: DocumentIndex | undefined,
  raw = "",
  text = "",
  diagSource = "",
  relaxed = false,
  map = (p: number) => p;
let output = "",
  lastFormat = "",
  fault: Diagnostic | undefined;

function textMatches(q: string, page: number) {
  const matches: Match[] = [];
  let hits = 0;
  for (let at = raw.indexOf(q); at >= 0; at = raw.indexOf(q, at + q.length)) {
    if (Math.floor(hits++ / pageSize) === page) {
      const sliceFrom = Math.max(0, at - 20);
      const sliceTo = Math.min(raw.length, at + q.length + 40);
      const snippet = raw.slice(sliceFrom, sliceTo).replace(/\s+/g, " ").trim();
      matches.push({
        label:
          (sliceFrom > 0 ? "…" : "") +
          snippet +
          (sliceTo < raw.length ? "…" : ""),
        start: at,
        end: at + q.length,
        context: "",
      });
    }
  }
  return { matches, hits };
}

function buildDiagnostic(e: Fault, diagText: string, diagMap: (p: number) => number): Diagnostic {
  // 解析器发现错误的地方常常不是真正少了符号的地方：找出最好的一步改法，用它的位置和说法。
  const plan = diagText.length <= SMART_LIMIT ? planRepair(diagText, e, { budgetMs: 160 }) : undefined;
  let offset: number, end: number, message: string, hint: string | undefined, fix: Diagnostic["fix"];
  if (plan && !plan.own) {
    offset = diagMap(plan.edit.from);
    end = diagMap(plan.edit.to);
    message = plan.message;
    hint = plan.hint;
    fix = correctionOf(plan);
  } else {
    offset = diagMap(e.offset);
    end = diagMap(e.end ?? e.offset);
    message = e.message;
    hint = e.hint;
    fix = plan ? correctionOf(plan) : e.fix;
  }
  const loc = lineColumn(raw, offset);
  let repairAllCount: number | undefined;
  if (fix && !plan?.complete && diagText.length <= COUNT_LIMIT) {
    const rep = repairJson(diagText, { budgetMs: 300 });
    if (rep.fixes > 1) repairAllCount = rep.fixes;
  }
  return {
    offset,
    end: Math.max(offset, end),
    line: loc.line,
    column: loc.column,
    message,
    hint,
    fix: fix && { ...fix, from: diagMap(fix.from), to: diagMap(fix.to) },
    repairAllCount,
    // 不预先算数字的大文档：只要还有可修的，就给出“修复全部”。
    repairAll: !!fix && !plan?.complete,
  };
}

function ensureJsonParsed(useAutoEscape: boolean) {
  if (index || fault) return;
  if (useAutoEscape) {
    const normalized = normalizeEscapes(raw);
    try {
      index = new DocumentIndex(normalized.text);
      text = normalized.text;
      diagSource = normalized.text;
      map = normalized.original;
      return;
    } catch (e) {
      if (!(e instanceof Fault)) throw e;
      // If auto-escape turned an unclosed string's newline into \\n, diagnose on newline-preserved text instead.
      const diagNorm = normalized.hadMarkdownEscapes
        ? normalizeEscapes(raw, { keepNewlines: true })
        : undefined;
      const diagText = diagNorm?.text ?? raw;
      const diagMap = diagNorm?.original ?? ((p: number) => p);
      diagSource = diagText;
      try {
        index = new DocumentIndex(diagText);
        text = diagText;
        map = diagMap;
        return;
      } catch (diagErr) {
        if (!(diagErr instanceof Fault)) throw diagErr;
        fault = buildDiagnostic(diagErr, diagText, diagMap);
        return;
      }
    }
  }
  text = raw;
  diagSource = raw;
  map = (p) => p;
  try {
    index = new DocumentIndex(raw);
  } catch (e) {
    if (!(e instanceof Fault)) throw e;
    fault = buildDiagnostic(e, raw, (p) => p);
  }
}

interface WorkerRequest {
  id: number;
  source?: string;
  options: Options;
  full?: boolean;
  copyNode?: { nodeId: number; format: CopyFormat };
  repairAll?: boolean;
  expandAll?: boolean;
}

self.onmessage = ({ data }: { data: WorkerRequest }) => {
  const { options: o, id } = data;
  let r: Result = { rows: [], hits: 0, count: 0, preview: "", size: 0 };
  try {
    if (data.source !== undefined || relaxed !== !!o.autoEscape) {
      raw = data.source ?? raw;
      relaxed = !!o.autoEscape;
      text = raw;
      diagSource = raw;
      map = (p) => p;
      index = undefined;
      fault = undefined;
      lastFormat = "";
      output = "";
    }

    if (data.repairAll) {
      if (!raw.trim()) {
        return self.postMessage({ id, repaired: raw, fixes: 0, complete: true });
      }
      ensureJsonParsed(!!o.autoEscape);
      const rep = repairJson(diagSource || raw);
      return self.postMessage({
        id,
        repaired: rep.text,
        fixes: rep.fixes,
        complete: rep.complete,
      });
    }

    if (data.copyNode) {
      if (!raw.trim()) {
        return self.postMessage({ id, copied: "", format: data.copyNode.format });
      }
      ensureJsonParsed(!!o.autoEscape);
      if (!index) {
        return self.postMessage({
          id,
          copiedError: fault?.message ?? "请先修正源码中的 JSON 错误",
        });
      }
      return self.postMessage({
        id,
        copied: index.extract(data.copyNode.nodeId, data.copyNode.format),
        format: data.copyNode.format,
      });
    }

    if (data.expandAll) {
      if (!raw.trim()) return self.postMessage({ id, expandedIds: [0] });
      ensureJsonParsed(!!o.autoEscape);
      return self.postMessage({
        id,
        expandedIds: index ? index.expandableIds(500) : [0],
      });
    }

    if (!raw.trim()) return self.postMessage({ id, result: r });

    if (o.mode !== "escape" && o.mode !== "unescape") {
      ensureJsonParsed(!!o.autoEscape);
    }

    if (fault && o.mode !== "escape" && o.mode !== "unescape") {
      r.error = fault;
    } else if (o.mode === "tree") {
      if (data.full) return self.postMessage({ id, full: text });
      r = index!.view(o);
      for (const item of [
        ...r.rows,
        ...(r.entries ?? []),
        ...(r.matches ?? []),
        ...(r.detail ? [r.detail] : []),
      ]) {
        item.start = map(item.start);
        item.end = map(item.end);
      }
    } else {
      const format = o.mode;
      if (lastFormat !== format) {
        const s = raw.trim();
        output =
          o.mode === "escape"
            ? JSON.stringify(s)
            : o.mode === "unescape"
              ? validateUnescape(raw)
              : index!.convert(o.mode);
        lastFormat = format;
      }
      if (data.full) return self.postMessage({ id, full: output });
      r.preview = output;
      r.size = output.length;
      if (index) {
        r.count = index.nodes.length;
        r.rootCount = index.nodes[0]?.children?.length ?? 0;
        r.rootKind = index.nodes[0]?.kind;
      }
    }
  } catch (e) {
    if (e instanceof Fault) {
      const loc = lineColumn(raw, e.offset);
      r.error = {
        offset: e.offset,
        end: e.end ?? e.offset,
        line: loc.line,
        column: loc.column,
        message: e.message,
        hint: e.hint,
        fix: e.fix,
      };
    } else {
      r.error = {
        offset: 0,
        end: 0,
        line: 1,
        column: 1,
        message: e instanceof Error ? e.message : String(e),
      };
    }
  }
  if (o.scope === "text" && o.query)
    Object.assign(r, textMatches(o.query, o.page));
  self.postMessage({ id, result: r });
};
