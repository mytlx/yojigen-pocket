export type Dialect = "mysql" | "postgresql" | "oracle" | "sqlite";

export type QuoteStrategy = "single" | "double" | "backtick" | "none" | "smart";

export interface DialectMeta {
  value: Dialect;
  label: string;
  short: string;
  formatter: "mysql" | "postgresql" | "plsql" | "sqlite";
  defaultChunkSize: number;
}

export const DIALECTS: DialectMeta[] = [
  { value: "mysql", label: "MySQL", short: "MySQL", formatter: "mysql", defaultChunkSize: 1000 },
  { value: "postgresql", label: "PostgreSQL", short: "PG", formatter: "postgresql", defaultChunkSize: 1000 },
  { value: "oracle", label: "Oracle", short: "Oracle", formatter: "plsql", defaultChunkSize: 1000 },
  { value: "sqlite", label: "SQLite", short: "SQLite", formatter: "sqlite", defaultChunkSize: 999 },
];

export const QUOTE_OPTIONS: { value: QuoteStrategy; label: string; hint: string }[] = [
  { value: "single", label: "单引号", hint: "标准 SQL 字符串单引号包裹，内部 ' 自动转义为 ''" },
  { value: "double", label: "双引号", hint: '双引号包裹，内部 " 自动转义为 ""' },
  { value: "backtick", label: "反引号", hint: "反引号包裹，内部 ` 自动转义为 ``（适合批量拼接列名/表名）" },
  { value: "none", label: "无", hint: "不加任何引号，原样输出" },
  { value: "smart", label: "智能识别", hint: "纯数值（不含前导 0 与超长整数）不加引号，其余自动加单引号并转义" },
];

export function getDialectMeta(dialect: Dialect): DialectMeta {
  return DIALECTS.find((d) => d.value === dialect) ?? DIALECTS[0]!;
}

/**
 * 判断一个文本项是否为可安全裸写的 SQL 数值字面量：
 * - 支持正负整数与小数，如 0, 42, -18, 3.14
 * - 排除带前导零的编号（如 00123，避免丢失前导零）
 * - 排除超过 18 位整数（如 19~20 位卡号/流水号，避免超出 BIGINT 或精度丢失）
 */
export function isSafeNumericLiteral(raw: string): boolean {
  const s = raw.trim();
  if (!s) return false;
  if (!/^[+-]?(?:0|[1-9]\d*)(?:\.\d+)?$/.test(s)) return false;
  const digitsOnly = s.replace(/^[+-]/, "").split(".")[0] ?? "";
  return digitsOnly.length <= 18;
}

/** 按指定方言转义单引号字符串字面量。 */
export function escapeSingleQuoted(val: string, dialect: Dialect): string {
  let inner = val;
  if (dialect === "mysql") {
    // MySQL 默认开启反斜杠转义，需先转义反斜杠避免末尾 \ 吞掉闭合引号
    inner = inner.replace(/\\/g, "\\\\");
  }
  inner = inner.replace(/'/g, "''");
  return `'${inner}'`;
}

/** 按指定方言转义双引号包裹项。 */
export function escapeDoubleQuoted(val: string, dialect: Dialect): string {
  let inner = val;
  if (dialect === "mysql") {
    inner = inner.replace(/\\/g, "\\\\");
  }
  inner = inner.replace(/"/g, '""');
  return `"${inner}"`;
}

/** 按反引号转义包裹项（内部 ` 转义为 ``）。 */
export function escapeBacktickQuoted(val: string): string {
  return `\`${val.replace(/`/g, "``")}\``;
}

/** 按引号策略与方言格式化单个列表项。 */
export function formatSqlItem(val: string, strategy: QuoteStrategy, dialect: Dialect): string {
  switch (strategy) {
    case "single":
      return escapeSingleQuoted(val, dialect);
    case "double":
      return escapeDoubleQuoted(val, dialect);
    case "backtick":
      return escapeBacktickQuoted(val);
    case "none":
      return val;
    case "smart":
      return isSafeNumericLiteral(val) ? val.trim() : escapeSingleQuoted(val, dialect);
  }
}

const RESERVED_IDENT_WORDS = new Set([
  "select", "from", "where", "order", "group", "by", "user", "table", "index",
  "key", "value", "values", "desc", "asc", "limit", "offset", "join", "left",
  "right", "inner", "outer", "on", "as", "in", "or", "and", "not", "null",
  "date", "time", "timestamp", "number", "level", "uid", "rownum", "rank",
  "status", "type", "comment", "default", "check", "primary", "foreign",
]);

/**
 * 安全格式化标识符（表名/字段名，支持 t.user_id 形式）：
 * - 已带引号（`...` / "..." / [...]）的原样保留
 * - 常规合法标识符且非高危保留字时保持简洁裸写（避免 Oracle 双引号大小写敏感陷阱）
 * - 含空格/特殊字符或核心语法保留字时按方言加标识符引号
 */
export function formatIdent(raw: string, dialect: Dialect, fallback = "id", quoteReserved = false): string {
  const trimmed = raw.trim() || fallback;
  return trimmed
    .split(".")
    .map((part) => {
      const p = part.trim();
      if (!p) return fallback;
      if (
        (p.startsWith("`") && p.endsWith("`")) ||
        (p.startsWith('"') && p.endsWith('"')) ||
        (p.startsWith("[") && p.endsWith("]"))
      ) {
        return p;
      }
      const simple = /^[A-Za-z_][A-Za-z0-9_$]*$/.test(p);
      const mustQuote = !simple || (quoteReserved && RESERVED_IDENT_WORDS.has(p.toLowerCase()));
      if (!mustQuote) return p;
      if (dialect === "mysql") {
        return `\`${p.replace(/`/g, "``")}\``;
      }
      return `"${p.replace(/"/g, '""')}"`;
    })
    .join(".");
}

const SQL_KEYWORDS = new Set([
  "SELECT", "FROM", "WHERE", "AND", "OR", "NOT", "IN", "IS", "NULL", "AS",
  "WITH", "RECURSIVE", "VALUES", "ROW", "LEFT", "RIGHT", "INNER", "OUTER",
  "FULL", "CROSS", "JOIN", "ON", "ORDER", "BY", "GROUP", "HAVING", "LIMIT",
  "OFFSET", "FETCH", "FIRST", "NEXT", "ROWS", "ONLY", "UNION", "ALL",
  "INTERSECT", "EXCEPT", "MINUS", "CASE", "WHEN", "THEN", "ELSE", "END",
  "INSERT", "INTO", "UPDATE", "SET", "DELETE", "MERGE", "USING", "MATCHED",
  "CREATE", "TABLE", "ALTER", "DROP", "INDEX", "VIEW", "PRIMARY", "KEY",
  "UNIQUE", "DEFAULT", "COMMENT", "DUAL", "EXISTS", "DISTINCT", "FILTER",
  "OVER", "PARTITION", "ROW_NUMBER", "RANK", "DENSE_RANK", "LAG", "LEAD",
  "COUNT", "SUM", "AVG", "MIN", "MAX", "COALESCE", "IFNULL", "NVL", "DECODE",
  "FIELD", "ARRAY_POSITION", "ARRAY", "GROUP_CONCAT", "STRING_AGG", "LISTAGG",
  "WITHIN", "JSON_TABLE", "COLUMNS", "PATH", "CONFLICT", "DO", "NOTHING",
  "DUPLICATE", "RETURNING", "TRUE", "FALSE", "ASC", "DESC", "PRAGMA",
  "EXPLAIN", "ANALYZE", "TIMESTAMP", "DATE", "INTERVAL", "CONNECT", "LEVEL",
]);

function escapeHtml(s: string): string {
  return s.replace(/[&<>]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;" })[c]!);
}

/**
 * 轻量安全的 SQL 语法高亮（先做 HTML 转义，杜绝 XSS），同时高亮 {{动态变量}}。
 */
export function highlightSQL(sql: string): string {
  if (!sql) return "";
  const tokenRe =
    /(--[^\n]*|\/\*[\s\S]*?\*\/)|(\{\{[^{}\n]+\}\})|('(?:''|\\.|[^'\\])*'|"(?:""|\\.|[^"\\])*"|`(?:``|[^`])*`)|\b(\d+(?:\.\d+)?)\b|\b([A-Za-z_][A-Za-z0-9_]*)\b/g;

  let out = "";
  let last = 0;
  let m: RegExpExecArray | null;
  while ((m = tokenRe.exec(sql)) !== null) {
    if (m.index > last) {
      out += escapeHtml(sql.slice(last, m.index));
    }
    const [full, comment, variable, strLit, numLit, word] = m;
    if (comment !== undefined) {
      out += `<span class="sq-hl-comment">${escapeHtml(full)}</span>`;
    } else if (variable !== undefined) {
      out += `<span class="sq-hl-var">${escapeHtml(full)}</span>`;
    } else if (strLit !== undefined) {
      out += `<span class="sq-hl-str">${escapeHtml(full)}</span>`;
    } else if (numLit !== undefined) {
      out += `<span class="sq-hl-num">${escapeHtml(full)}</span>`;
    } else if (word !== undefined && SQL_KEYWORDS.has(word.toUpperCase())) {
      out += `<span class="sq-hl-kw">${escapeHtml(full)}</span>`;
    } else {
      out += escapeHtml(full);
    }
    last = m.index + full.length;
  }
  if (last < sql.length) {
    out += escapeHtml(sql.slice(last));
  }
  return out;
}
