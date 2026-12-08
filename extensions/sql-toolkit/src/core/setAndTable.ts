import {
  formatIdent,
  formatSqlItem,
  isSafeNumericLiteral,
  escapeSingleQuoted,
  type Dialect,
  type QuoteStrategy,
} from "./dialect";
import { buildInSql, DEFAULT_IN_OPTIONS, parseListInput, type SplitMode } from "./inBuilder";

export type SetResultKind = "intersection" | "onlyLeft" | "onlyRight" | "union";

export interface SetCompareResult {
  leftRawCount: number;
  leftUniqueCount: number;
  rightRawCount: number;
  rightUniqueCount: number;
  intersection: string[];
  onlyLeft: string[];
  onlyRight: string[];
  union: string[];
}

/**
 * 左右双框集合比对：计算交集（A ∩ B）、仅左有（A - B）、仅右有（B - A）、并集（A ∪ B）。
 */
export function compareIdSets(
  leftRaw: string,
  rightRaw: string,
  splitMode: SplitMode = "mixed",
): SetCompareResult {
  const left = parseListInput(leftRaw, { splitMode, dedupe: true });
  const right = parseListInput(rightRaw, { splitMode, dedupe: true });

  const leftSet = new Set(left.uniqueItems);
  const rightSet = new Set(right.uniqueItems);

  const intersection = left.uniqueItems.filter((x) => rightSet.has(x));
  const onlyLeft = left.uniqueItems.filter((x) => !rightSet.has(x));
  const onlyRight = right.uniqueItems.filter((x) => !leftSet.has(x));

  const union = [...left.uniqueItems];
  for (const item of right.uniqueItems) {
    if (!leftSet.has(item)) union.push(item);
  }

  return {
    leftRawCount: left.rawCount,
    leftUniqueCount: left.uniqueCount,
    rightRawCount: right.rawCount,
    rightUniqueCount: right.uniqueCount,
    intersection,
    onlyLeft,
    onlyRight,
    union,
  };
}

/** 将任意比对结果集合一键转换为当前方言的 IN 语句。 */
export function setItemsToInClause(
  items: string[],
  opts: {
    dialect: Dialect;
    quote: QuoteStrategy;
    columnName?: string;
    prefixIn?: boolean;
    chunkSize?: number;
  },
): string {
  if (items.length === 0) return "";
  return buildInSql(items.join("\n"), {
    ...DEFAULT_IN_OPTIONS,
    dialect: opts.dialect,
    quote: opts.quote,
    splitMode: "line",
    dedupe: false,
    prefixIn: opts.prefixIn ?? true,
    columnName: opts.columnName ?? "",
    chunkEnabled: true,
    chunkSize: opts.chunkSize ?? 1000,
  }).sql;
}

// ---------------- 表格多列转换（TSV / CSV / Markdown 表格 → SQL） ----------------

export type TableDelimiter = "auto" | "tab" | "comma" | "pipe";
export type TableSqlMode = "insert" | "update" | "virtual";

export interface ParsedTable {
  headers: string[];
  rows: string[][];
  detectedDelimiter: "tab" | "comma" | "pipe";
}

export interface TableSqlOptions {
  dialect: Dialect;
  mode: TableSqlMode;
  delimiter: TableDelimiter;
  hasHeader: boolean;
  tableName: string;
  keyColumn: string;
  quote: "smart" | "single";
  emptyAsNull: boolean;
}

export const DEFAULT_TABLE_OPTIONS: TableSqlOptions = {
  dialect: "mysql",
  mode: "insert",
  delimiter: "auto",
  hasHeader: true,
  tableName: "target_table",
  keyColumn: "",
  quote: "smart",
  emptyAsNull: true,
};

function parseDelimitedRows(text: string, sep: "\t" | ","): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = "";
  let inQuotes = false;

  for (let i = 0; i < text.length; i++) {
    const ch = text[i]!;
    if (inQuotes) {
      if (ch === '"') {
        if (text[i + 1] === '"') {
          cell += '"';
          i++;
        } else {
          inQuotes = false;
        }
      } else {
        cell += ch;
      }
      continue;
    }

    if (ch === '"' && cell.length === 0) {
      inQuotes = true;
    } else if (ch === sep) {
      row.push(cell.trim());
      cell = "";
    } else if (ch === "\r" || ch === "\n") {
      if (ch === "\r" && text[i + 1] === "\n") i++;
      row.push(cell.trim());
      if (row.some((c) => c !== "")) {
        rows.push(row);
      }
      row = [];
      cell = "";
    } else {
      cell += ch;
    }
  }
  if (cell.length > 0 || row.length > 0) {
    row.push(cell.trim());
    if (row.some((c) => c !== "")) {
      rows.push(row);
    }
  }
  return rows;
}

function parsePipeTable(text: string): string[][] {
  const rows: string[][] = [];
  for (const rawLine of text.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    // 跳过 ASCII 边框行 +---+---+ 或 Markdown 分隔行 |---|---|
    if (/^[|+:\-\s]+$/.test(line) && line.includes("-")) continue;
    let parts = line.split("|").map((c) => c.trim());
    if (line.startsWith("|")) parts = parts.slice(1);
    if (line.endsWith("|")) parts = parts.slice(0, -1);
    if (parts.length > 0 && parts.some((c) => c !== "")) {
      rows.push(parts);
    }
  }
  return rows;
}

function detectDelimiter(text: string): "tab" | "comma" | "pipe" {
  const sampleLines = text
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean)
    .slice(0, 6);
  if (sampleLines.some((l) => l.includes("\t"))) return "tab";
  if (
    sampleLines.length >= 1 &&
    sampleLines.every((l) => l.includes("|") || /^[+:\-\s|]+$/.test(l))
  ) {
    return "pipe";
  }
  return "comma";
}

export function parseTabularData(
  raw: string,
  opts?: { delimiter?: TableDelimiter; hasHeader?: boolean },
): ParsedTable {
  const trimmed = raw.trim();
  const detected =
    opts?.delimiter && opts.delimiter !== "auto" ? opts.delimiter : detectDelimiter(trimmed);
  if (!trimmed) {
    return { headers: [], rows: [], detectedDelimiter: detected };
  }

  const rawRows =
    detected === "pipe"
      ? parsePipeTable(trimmed)
      : parseDelimitedRows(trimmed, detected === "tab" ? "\t" : ",");

  if (rawRows.length === 0) {
    return { headers: [], rows: [], detectedDelimiter: detected };
  }

  const maxCols = rawRows.reduce((m, r) => Math.max(m, r.length), 0);
  const normalized = rawRows.map((r) =>
    Array.from({ length: maxCols }, (_, idx) => r[idx] ?? ""),
  );

  const hasHeader = opts?.hasHeader ?? true;
  if (hasHeader) {
    const headers = normalized[0]!.map((h, i) => h.trim() || `col_${i + 1}`);
    return {
      headers,
      rows: normalized.slice(1),
      detectedDelimiter: detected,
    };
  }

  const headers = Array.from({ length: maxCols }, (_, i) => `col_${i + 1}`);
  return {
    headers,
    rows: normalized,
    detectedDelimiter: detected,
  };
}

const NULL_TOKENS = new Set(["null", "<null>", "(null)", "[null]", "\\n", "nil"]);

function formatCellLiteral(
  raw: string,
  opts: { dialect: Dialect; quote: "smart" | "single"; emptyAsNull: boolean },
): string {
  const s = raw.trim();
  if (s === "") {
    return opts.emptyAsNull ? "NULL" : "''";
  }
  if (NULL_TOKENS.has(s.toLowerCase())) {
    return "NULL";
  }
  if (opts.quote === "smart") {
    if (isSafeNumericLiteral(s)) return s;
    if (/^(true|false)$/i.test(s)) {
      if (opts.dialect === "oracle") return s.toLowerCase() === "true" ? "1" : "0";
      return s.toUpperCase();
    }
  }
  return escapeSingleQuoted(s, opts.dialect);
}

export interface TableSqlBuildResult {
  sql: string;
  parsed: ParsedTable;
  error?: string;
}

/**
 * 将解析后的多列数据转换为：
 * 1) 批量 INSERT（Oracle 自动采用 INSERT ALL ... SELECT 1 FROM DUAL）
 * 2) 单条批量 CASE WHEN UPDATE（含超长 WHERE IN 分块）
 * 3) 四库虚拟表 CTE 查询（VALUES ROW / VALUES / SELECT ... FROM DUAL UNION ALL）
 */
export function buildTableSql(rawInput: string, options: TableSqlOptions): TableSqlBuildResult {
  const parsed = parseTabularData(rawInput, {
    delimiter: options.delimiter,
    hasHeader: options.hasHeader,
  });

  if (parsed.headers.length === 0) {
    return { sql: "", parsed };
  }
  if (parsed.rows.length === 0) {
    return {
      sql: "",
      parsed,
      error: options.hasHeader
        ? "当前仅检测到表头行，请继续粘贴至少一行数据（或关闭「首行为列名」）"
        : "未检测到有效数据行",
    };
  }

  const table = formatIdent(options.tableName, options.dialect, "target_table");
  const cols = parsed.headers.map((h, i) => formatIdent(h, options.dialect, `col_${i + 1}`, true));
  const literalRows = parsed.rows.map((r) =>
    r.map((cell) =>
      formatCellLiteral(cell, {
        dialect: options.dialect,
        quote: options.quote,
        emptyAsNull: options.emptyAsNull,
      }),
    ),
  );

  if (options.mode === "insert") {
    if (options.dialect === "oracle") {
      const intoLines = literalRows.map(
        (vals) => `  INTO ${table} (${cols.join(", ")}) VALUES (${vals.join(", ")})`,
      );
      return {
        sql: `INSERT ALL\n${intoLines.join("\n")}\nSELECT 1 FROM DUAL;`,
        parsed,
      };
    }
    const tupleLines = literalRows.map((vals) => `  (${vals.join(", ")})`);
    return {
      sql: `INSERT INTO ${table} (${cols.join(", ")})\nVALUES\n${tupleLines.join(",\n")};`,
      parsed,
    };
  }

  if (options.mode === "virtual") {
    if (options.dialect === "mysql") {
      const rows = literalRows.map((vals) => `    ROW(${vals.join(", ")})`);
      return {
        sql: `WITH temp_data(${cols.join(", ")}) AS (\n  VALUES\n${rows.join(",\n")}\n)\nSELECT *\nFROM temp_data;`,
        parsed,
      };
    }
    if (options.dialect === "postgresql" || options.dialect === "sqlite") {
      const rows = literalRows.map((vals) => `    (${vals.join(", ")})`);
      return {
        sql: `WITH temp_data(${cols.join(", ")}) AS (\n  VALUES\n${rows.join(",\n")}\n)\nSELECT *\nFROM temp_data;`,
        parsed,
      };
    }
    // Oracle
    const selects = literalRows.map((vals) => {
      const aliased = vals.map((v, idx) => `${v} AS ${cols[idx]!}`).join(", ");
      return `  SELECT ${aliased} FROM DUAL`;
    });
    return {
      sql: `WITH temp_data AS (\n${selects.join("\n  UNION ALL\n")}\n)\nSELECT *\nFROM temp_data;`,
      parsed,
    };
  }

  // mode === "update": 单条批量 CASE WHEN UPDATE
  if (cols.length < 2) {
    return {
      sql: "",
      parsed,
      error: "生成批量 CASE WHEN UPDATE 至少需要 2 列（1 列作为主键/条件列，其余作为更新列）",
    };
  }

  let keyIdx = parsed.headers.findIndex(
    (h) => h.toLowerCase() === options.keyColumn.trim().toLowerCase(),
  );
  if (keyIdx < 0) keyIdx = 0;

  const keyCol = cols[keyIdx]!;
  const updateColIndices = cols.map((_, idx) => idx).filter((idx) => idx !== keyIdx);

  const validRows = literalRows.filter((r) => r[keyIdx] !== "NULL");
  if (validRows.length === 0) {
    return {
      sql: "",
      parsed,
      error: `条件列「${parsed.headers[keyIdx]}」没有非 NULL 值，无法生成 WHERE IN 更新条件`,
    };
  }

  const setClauses = updateColIndices.map((cIdx) => {
    const targetCol = cols[cIdx]!;
    const whenLines = validRows.map(
      (r) => `      WHEN ${r[keyIdx]!} THEN ${r[cIdx]!}`,
    );
    return `  ${targetCol} = CASE ${keyCol}\n${whenLines.join("\n")}\n      ELSE ${targetCol}\n    END`;
  });

  const keyValues: string[] = [];
  const seenKeys = new Set<string>();
  for (const r of validRows) {
    const k = r[keyIdx]!;
    if (!seenKeys.has(k)) {
      seenKeys.add(k);
      keyValues.push(k);
    }
  }

  let whereExpr = "";
  const chunkLimit = options.dialect === "oracle" ? 1000 : 2000;
  if (keyValues.length > chunkLimit) {
    const parts: string[] = [];
    for (let i = 0; i < keyValues.length; i += chunkLimit) {
      parts.push(`${keyCol} IN (${keyValues.slice(i, i + chunkLimit).join(", ")})`);
    }
    whereExpr = `(${parts.join(" OR ")})`;
  } else {
    whereExpr = `${keyCol} IN (${keyValues.join(", ")})`;
  }

  return {
    sql: `UPDATE ${table}\nSET\n${setClauses.join(",\n")}\nWHERE ${whereExpr};`,
    parsed,
  };
}

/** 用于粘贴前的示例多列数据 */
export const SAMPLE_TABLE_TSV = `id\tusername\tstatus\tbalance
1001\talice\tACTIVE\t128.50
1002\tbob\tLOCKED\t0
1003\tcharlie\tACTIVE\t3600.00`;
