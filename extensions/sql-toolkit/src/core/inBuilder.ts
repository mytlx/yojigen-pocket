import {
  formatIdent,
  formatSqlItem,
  type Dialect,
  type QuoteStrategy,
} from "./dialect";

export type SplitMode = "mixed" | "line";
export type InLayoutMode = "compact" | "multiline";

export interface InBuilderOptions {
  dialect: Dialect;
  quote: QuoteStrategy;
  splitMode: SplitMode;
  stripInputQuotes: boolean;
  dedupe: boolean;
  wrapParens: boolean;
  prefixIn: boolean;
  trailingSemicolon: boolean;
  layout: InLayoutMode;
  itemsPerLine: number;
  chunkEnabled: boolean;
  chunkSize: number;
  columnName: string;
  tableName: string;
  preserveOrder: boolean;
  findMissing: boolean;
}

export const DEFAULT_IN_OPTIONS: InBuilderOptions = {
  dialect: "mysql",
  quote: "smart",
  splitMode: "mixed",
  stripInputQuotes: false,
  dedupe: true,
  wrapParens: true,
  prefixIn: false,
  trailingSemicolon: false,
  layout: "compact",
  itemsPerLine: 5,
  chunkEnabled: true,
  chunkSize: 1000,
  columnName: "id",
  tableName: "target_table",
  preserveOrder: false,
  findMissing: false,
};

export interface DuplicateItemStat {
  value: string;
  /** 该值在输入中累计出现的总次数（>= 2） */
  count: number;
  /** 被去重剔除的多余次数（count - 1） */
  removedCount: number;
}

export interface ParsedListStats {
  rawItems: string[];
  uniqueItems: string[];
  activeItems: string[];
  rawCount: number;
  uniqueCount: number;
  duplicateCount: number;
  duplicateItems: DuplicateItemStat[];
}

function unquoteOuter(s: string): string {
  if (s.length >= 2) {
    if (s.startsWith("'") && s.endsWith("'")) {
      return s.slice(1, -1).replace(/''/g, "'");
    }
    if (s.startsWith('"') && s.endsWith('"')) {
      return s.slice(1, -1).replace(/""/g, '"');
    }
    if (s.startsWith("`") && s.endsWith("`")) {
      return s.slice(1, -1).replace(/``/g, "`");
    }
  }
  return s;
}

/**
 * 清洗输入列表：
 * - mixed 模式：兼容换行、空格、Tab、英文逗号、中文逗号、英文分号、中文分号混杂输入
 * - line 模式：仅按换行与中英文逗号/分号切分（保留词组内部的空格）
 * - 自动 Trim、过滤空项，并统计原项数、去重后项数及每一项重复值的具体频次
 */
export function parseListInput(
  raw: string,
  opts?: { splitMode?: SplitMode; stripInputQuotes?: boolean; dedupe?: boolean },
): ParsedListStats {
  const splitMode = opts?.splitMode ?? "mixed";
  const stripQuotes = opts?.stripInputQuotes ?? false;
  const dedupe = opts?.dedupe ?? true;

  if (!raw || !raw.trim()) {
    return {
      rawItems: [],
      uniqueItems: [],
      activeItems: [],
      rawCount: 0,
      uniqueCount: 0,
      duplicateCount: 0,
      duplicateItems: [],
    };
  }

  const splitter = splitMode === "mixed" ? /[\r\n\t,;，；\s]+/ : /[\r\n,;，；]+/;
  const rawItems: string[] = [];
  for (const piece of raw.split(splitter)) {
    let item = piece.trim();
    if (!item) continue;
    if (stripQuotes) item = unquoteOuter(item).trim();
    if (!item) continue;
    rawItems.push(item);
  }

  const counts = new Map<string, number>();
  const uniqueItems: string[] = [];
  for (const item of rawItems) {
    const prev = counts.get(item) ?? 0;
    if (prev === 0) {
      uniqueItems.push(item);
    }
    counts.set(item, prev + 1);
  }

  const duplicateItems: DuplicateItemStat[] = [];
  for (const item of uniqueItems) {
    const c = counts.get(item) ?? 1;
    if (c > 1) {
      duplicateItems.push({
        value: item,
        count: c,
        removedCount: c - 1,
      });
    }
  }

  return {
    rawItems,
    uniqueItems,
    activeItems: dedupe ? uniqueItems : rawItems,
    rawCount: rawItems.length,
    uniqueCount: uniqueItems.length,
    duplicateCount: rawItems.length - uniqueItems.length,
    duplicateItems,
  };
}

function formatGroupList(
  formattedItems: string[],
  layout: InLayoutMode,
  itemsPerLine: number,
  indent = "  ",
): string {
  if (formattedItems.length === 0) return "";
  if (layout === "compact") {
    return formattedItems.join(", ");
  }
  const step = Math.max(1, Math.min(50, Math.floor(itemsPerLine || 1)));
  const lines: string[] = [];
  for (let i = 0; i < formattedItems.length; i += step) {
    lines.push(indent + formattedItems.slice(i, i + step).join(", "));
  }
  return `\n${lines.join(",\n")}\n`;
}

/**
 * 生成保序 ORDER BY 子句：
 * - MySQL: ORDER BY FIELD(col, v1, v2, ...)
 * - PostgreSQL: ORDER BY ARRAY_POSITION(ARRAY[v1, v2, ...], col)
 * - Oracle / SQLite: ORDER BY CASE col WHEN v1 THEN 1 WHEN v2 THEN 2 ... END
 */
export function buildPreserveOrderClause(
  formattedUniqueItems: string[],
  columnExpr: string,
  dialect: Dialect,
  layout: InLayoutMode,
): string {
  if (formattedUniqueItems.length === 0) return "";
  if (dialect === "mysql") {
    return `ORDER BY FIELD(${columnExpr}, ${formattedUniqueItems.join(", ")})`;
  }
  if (dialect === "postgresql") {
    return `ORDER BY ARRAY_POSITION(ARRAY[${formattedUniqueItems.join(", ")}], ${columnExpr})`;
  }
  if (layout === "multiline") {
    const branches = formattedUniqueItems
      .map((v, i) => `  WHEN ${v} THEN ${i + 1}`)
      .join("\n");
    return `ORDER BY CASE ${columnExpr}\n${branches}\nEND`;
  }
  const branches = formattedUniqueItems.map((v, i) => `WHEN ${v} THEN ${i + 1}`).join(" ");
  return `ORDER BY CASE ${columnExpr} ${branches} END`;
}

/**
 * 生成虚拟临时表 LEFT JOIN 业务表反查缺失项 SQL（适配四大方言）：
 * - MySQL 8.0+: WITH input_list(val) AS (VALUES ROW(...), ROW(...))
 * - PostgreSQL / SQLite: WITH input_list(val) AS (VALUES (...), (...))
 * - Oracle: WITH input_list AS (SELECT ... AS val FROM DUAL UNION ALL ...)
 */
export function buildFindMissingSql(
  formattedItems: string[],
  opts: {
    dialect: Dialect;
    tableName: string;
    columnName: string;
    preserveOrder: boolean;
    trailingSemicolon: boolean;
  },
): string {
  if (formattedItems.length === 0) return "";
  const table = formatIdent(opts.tableName, opts.dialect, "target_table");
  const bareColRaw = opts.columnName.trim().split(".").pop() ?? "id";
  const col = formatIdent(bareColRaw, opts.dialect, "id");
  const withOrder = opts.preserveOrder;

  let cteHeader = "";
  let cteBody = "";

  if (opts.dialect === "mysql") {
    cteHeader = withOrder ? "WITH input_list(ord, val) AS (" : "WITH input_list(val) AS (";
    const rows = formattedItems.map((v, i) => (withOrder ? `  ROW(${i + 1}, ${v})` : `  ROW(${v})`));
    cteBody = `  VALUES\n${rows.join(",\n")}`;
  } else if (opts.dialect === "postgresql" || opts.dialect === "sqlite") {
    cteHeader = withOrder ? "WITH input_list(ord, val) AS (" : "WITH input_list(val) AS (";
    const rows = formattedItems.map((v, i) => (withOrder ? `  (${i + 1}, ${v})` : `  (${v})`));
    cteBody = `  VALUES\n${rows.join(",\n")}`;
  } else {
    // Oracle
    cteHeader = "WITH input_list AS (";
    const selects = formattedItems.map((v, i) =>
      withOrder
        ? `  SELECT ${i + 1} AS ord, ${v} AS val FROM DUAL`
        : `  SELECT ${v} AS val FROM DUAL`,
    );
    cteBody = selects.join("\n  UNION ALL\n");
  }

  const lines = [
    cteHeader,
    cteBody,
    ")",
    "SELECT v.val AS missing_val",
    "FROM input_list v",
    `LEFT JOIN ${table} t ON t.${col} = v.val`,
    `WHERE t.${col} IS NULL`,
  ];
  if (withOrder) {
    lines.push("ORDER BY v.ord");
  }
  let sql = lines.join("\n");
  if (opts.trailingSemicolon) sql += ";";
  return sql;
}

export interface InBuildResult {
  sql: string;
  stats: ParsedListStats;
  chunkCount: number;
}

export function buildInSql(rawInput: string, options: InBuilderOptions): InBuildResult {
  const stats = parseListInput(rawInput, {
    splitMode: options.splitMode,
    stripInputQuotes: options.stripInputQuotes,
    dedupe: options.dedupe,
  });

  if (stats.activeItems.length === 0) {
    return { sql: "", stats, chunkCount: 0 };
  }

  const formattedActive = stats.activeItems.map((item) =>
    formatSqlItem(item, options.quote, options.dialect),
  );
  const formattedUnique = stats.uniqueItems.map((item) =>
    formatSqlItem(item, options.quote, options.dialect),
  );

  // 模式 B：反查缺失项（生成完整虚拟表 LEFT JOIN 语句）
  if (options.findMissing) {
    // 反查缺失项本身用去重或活动列表均可；遵从用户 dedupe 开关
    const sql = buildFindMissingSql(formattedActive, {
      dialect: options.dialect,
      tableName: options.tableName,
      columnName: options.columnName,
      preserveOrder: options.preserveOrder,
      trailingSemicolon: options.trailingSemicolon,
    });
    return { sql, stats, chunkCount: 1 };
  }

  const chunkLimit = options.chunkEnabled ? Math.max(1, Math.floor(options.chunkSize || 1000)) : 0;
  const needsChunking = chunkLimit > 0 && formattedActive.length > chunkLimit;
  const rawCol = options.columnName.trim();
  const col = formatIdent(rawCol, options.dialect, "id");

  let mainExpr = "";
  let chunkCount = 1;

  if (needsChunking) {
    const chunks: string[][] = [];
    for (let i = 0; i < formattedActive.length; i += chunkLimit) {
      chunks.push(formattedActive.slice(i, i + chunkLimit));
    }
    chunkCount = chunks.length;
    const clauses = chunks.map((chunk) => {
      const inner = formatGroupList(
        chunk,
        options.layout,
        options.itemsPerLine,
        "    ",
      );
      return `${col} IN (${inner})`;
    });
    mainExpr =
      options.layout === "multiline"
        ? `(\n  ${clauses.join("\n  OR ")}\n)`
        : `(${clauses.join(" OR ")})`;
  } else {
    const inner = formatGroupList(
      formattedActive,
      options.layout,
      options.itemsPerLine,
      "  ",
    );
    const wrapped = options.wrapParens || options.prefixIn ? `(${inner})` : inner;
    if (options.prefixIn) {
      mainExpr = rawCol ? `${col} IN ${wrapped}` : `IN ${wrapped}`;
    } else {
      mainExpr = wrapped;
    }
  }

  if (options.preserveOrder) {
    const orderClause = buildPreserveOrderClause(
      formattedUnique,
      col,
      options.dialect,
      options.layout,
    );
    if (orderClause) {
      mainExpr += `\n${orderClause}`;
    }
  }

  if (options.trailingSemicolon) {
    mainExpr += ";";
  }

  return {
    sql: mainExpr,
    stats,
    chunkCount,
  };
}
