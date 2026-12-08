import { format as sqlFormat } from "sql-formatter";
import {
  escapeSingleQuoted,
  formatIdent,
  getDialectMeta,
  isSafeNumericLiteral,
  type Dialect,
} from "./dialect";

// ============================================================================
// 4A. MyBatis / ORM 日志还原（Preparing + Parameters → 可执行 SQL）
// ============================================================================

export interface ParsedLogParam {
  raw: string;
  value: string | null;
  type: string;
}

export interface RestoredSqlBlock {
  sql: string;
  paramCount: number;
  placeholderCount: number;
  warning?: string;
}

export interface LogRestoreResult {
  sql: string;
  blocks: RestoredSqlBlock[];
  error?: string;
}

const NUMERIC_PARAM_TYPES = new Set([
  "byte", "short", "int", "integer", "long", "float", "double",
  "bigdecimal", "biginteger", "number", "decimal", "numeric",
]);

const BOOLEAN_PARAM_TYPES = new Set(["boolean", "bool"]);

const TEMPORAL_PARAM_TYPES = new Set([
  "date", "time", "timestamp", "localdate", "localtime",
  "localdatetime", "offsetdatetime", "zoneddatetime", "instant", "sql.time",
]);

/**
 * 解析 MyBatis Parameters 行（兼容含逗号、括号、JSON 的字符串参数，如 `Hello, world (v2)(String), null, 12(Long)`）。
 */
export function parseMyBatisParameters(paramLine: string): ParsedLogParam[] {
  const line = paramLine.trim();
  if (!line) return [];

  // 若整体被 [...] 包裹（如 Hibernate / JDBC 日志：[101, 'abc', null]）且不含 (Type) 后缀
  if (
    line.startsWith("[") &&
    line.endsWith("]") &&
    !/\([A-Z][A-Za-z0-9_$\[\]]*\)\s*(?:,|$)/.test(line)
  ) {
    return parseUntypedParams(line.slice(1, -1));
  }

  // 检查是否包含标准的 MyBatis (Type) 后缀或独立 null
  const hasTypedToken =
    /\([A-Za-z][A-Za-z0-9_$\[\]]*\)(?=$|,\s)/.test(line) || /^(?:null)(?=$|,\s)/.test(line);
  if (!hasTypedToken) {
    return parseUntypedParams(line);
  }

  const out: ParsedLogParam[] = [];
  let cursor = 0;
  const len = line.length;

  while (cursor < len) {
    while (cursor < len && line[cursor] === " ") cursor++;
    if (cursor >= len) break;

    // 1) null 参数：紧跟行尾或 `, `
    const rest = line.slice(cursor);
    const nullMatch = /^(null)(?=$|,\s)/i.exec(rest);
    if (nullMatch) {
      out.push({ raw: nullMatch[1]!, value: null, type: "null" });
      cursor += nullMatch[1]!.length;
      if (line[cursor] === ",") cursor++;
      if (line[cursor] === " ") cursor++;
      continue;
    }

    // 2) 扫描下一个紧邻行尾或 `, ` 的 `(TypeName)` 后缀
    const typeEndRe = /\(([A-Za-z][A-Za-z0-9_.$\[\]]*)\)(?=$|,\s)/g;
    typeEndRe.lastIndex = cursor;
    const m = typeEndRe.exec(line);
    if (m) {
      const valuePart = line.slice(cursor, m.index);
      const typeName = m[1]!;
      out.push({
        raw: line.slice(cursor, m.index + m[0].length),
        value: valuePart,
        type: typeName,
      });
      cursor = m.index + m[0].length;
      if (line[cursor] === ",") cursor++;
      if (line[cursor] === " ") cursor++;
    } else {
      // 兜底：剩余内容作为最后一个参数
      const tail = line.slice(cursor).trim();
      if (tail) {
        out.push({
          raw: tail,
          value: /^null$/i.test(tail) ? null : tail,
          type: /^null$/i.test(tail) ? "null" : "Auto",
        });
      }
      break;
    }
  }

  return out;
}

function parseUntypedParams(raw: string): ParsedLogParam[] {
  const out: ParsedLogParam[] = [];
  let cell = "";
  let quote: "'" | '"' | null = null;
  let depth = 0;

  const pushCell = (s: string) => {
    const t = s.trim();
    if (!t && out.length === 0 && !raw.trim()) return;
    if (/^null$/i.test(t)) {
      out.push({ raw: t, value: null, type: "null" });
      return;
    }
    if (
      (t.startsWith("'") && t.endsWith("'") && t.length >= 2) ||
      (t.startsWith('"') && t.endsWith('"') && t.length >= 2)
    ) {
      out.push({ raw: t, value: t.slice(1, -1), type: "String" });
      return;
    }
    out.push({ raw: t, value: t, type: "Auto" });
  };

  for (let i = 0; i < raw.length; i++) {
    const ch = raw[i]!;
    if (quote) {
      if (ch === quote && raw[i - 1] !== "\\") quote = null;
      cell += ch;
      continue;
    }
    if (ch === "'" || ch === '"') {
      quote = ch;
      cell += ch;
    } else if (ch === "{" || ch === "[" || ch === "(") {
      depth++;
      cell += ch;
    } else if (ch === "}" || ch === "]" || ch === ")") {
      depth = Math.max(0, depth - 1);
      cell += ch;
    } else if (ch === "," && depth === 0) {
      pushCell(cell);
      cell = "";
    } else {
      cell += ch;
    }
  }
  if (cell.trim() || raw.endsWith(",")) {
    pushCell(cell);
  }
  return out;
}

function formatLogParamLiteral(param: ParsedLogParam, dialect: Dialect): string {
  if (param.value === null) return "NULL";
  const t = param.type.toLowerCase().split(".").pop() ?? "";
  const val = param.value;

  if (NUMERIC_PARAM_TYPES.has(t) && /^[+-]?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?$/.test(val.trim())) {
    return val.trim();
  }
  if (BOOLEAN_PARAM_TYPES.has(t)) {
    const isTrue = /^(true|1|yes)$/i.test(val.trim());
    if (dialect === "oracle") return isTrue ? "1" : "0";
    return isTrue ? "TRUE" : "FALSE";
  }
  if (TEMPORAL_PARAM_TYPES.has(t)) {
    const clean = val.trim().replace(/\.0$/, "");
    if (dialect === "oracle") {
      if (/^\d{4}-\d{2}-\d{2}$/.test(clean)) {
        return `DATE '${clean}'`;
      }
      if (/^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}:\d{2}(?:\.\d+)?$/.test(clean)) {
        return `TIMESTAMP '${clean.replace("T", " ")}'`;
      }
    }
    return escapeSingleQuoted(clean, dialect);
  }
  if (t === "auto") {
    if (isSafeNumericLiteral(val)) return val.trim();
    if (/^(true|false)$/i.test(val.trim())) {
      const isTrue = val.trim().toLowerCase() === "true";
      return dialect === "oracle" ? (isTrue ? "1" : "0") : isTrue ? "TRUE" : "FALSE";
    }
  }
  return escapeSingleQuoted(val, dialect);
}

/**
 * 单遍词法扫描替换 SQL 模板中的 ? 占位符（跳过字符串常量、标识符引号与注释内的 ?）。
 */
export function fillSqlPlaceholders(
  sqlTemplate: string,
  params: ParsedLogParam[],
  dialect: Dialect,
): RestoredSqlBlock {
  let out = "";
  let i = 0;
  let pIdx = 0;
  let placeholderCount = 0;
  const n = sqlTemplate.length;

  while (i < n) {
    const ch = sqlTemplate[i]!;

    // 单行注释 --
    if (ch === "-" && sqlTemplate[i + 1] === "-") {
      const end = sqlTemplate.indexOf("\n", i);
      if (end < 0) {
        out += sqlTemplate.slice(i);
        break;
      }
      out += sqlTemplate.slice(i, end + 1);
      i = end + 1;
      continue;
    }

    // 块注释 /* ... */
    if (ch === "/" && sqlTemplate[i + 1] === "*") {
      const end = sqlTemplate.indexOf("*/", i + 2);
      if (end < 0) {
        out += sqlTemplate.slice(i);
        break;
      }
      out += sqlTemplate.slice(i, end + 2);
      i = end + 2;
      continue;
    }

    // 单引号/双引号/反引号字面量
    if (ch === "'" || ch === '"' || ch === "`") {
      const quote = ch;
      out += ch;
      i++;
      while (i < n) {
        const c = sqlTemplate[i]!;
        out += c;
        i++;
        if (c === "\\" && dialect === "mysql" && quote !== "`" && i < n) {
          out += sqlTemplate[i]!;
          i++;
          continue;
        }
        if (c === quote) {
          if (sqlTemplate[i] === quote) {
            out += sqlTemplate[i]!;
            i++;
            continue;
          }
          break;
        }
      }
      continue;
    }

    if (ch === "?") {
      placeholderCount++;
      if (pIdx < params.length) {
        out += formatLogParamLiteral(params[pIdx]!, dialect);
        pIdx++;
      } else {
        out += "?";
      }
      i++;
      continue;
    }

    out += ch;
    i++;
  }

  let warning: string | undefined;
  if (placeholderCount !== params.length) {
    warning = `占位符数量（${placeholderCount}）与参数数量（${params.length}）不一致`;
  }

  let finalSql = out.trim();
  if (finalSql && !finalSql.endsWith(";")) {
    finalSql += ";";
  }

  return {
    sql: finalSql,
    paramCount: params.length,
    placeholderCount,
    warning,
  };
}

/**
 * 从日志文本中提取 Preparing + Parameters 并还原完整可执行 SQL（支持多段连续日志批量还原）。
 */
export function restoreOrmLogs(
  rawLog: string,
  opts: { dialect: Dialect; prettify?: boolean },
): LogRestoreResult {
  const text = rawLog.trim();
  if (!text) return { sql: "", blocks: [] };

  const lines = text.split(/\r?\n/);
  const pairs: { preparing: string; parameters: string }[] = [];
  let pendingPreparing: string | null = null;

  const prepRe = /(?:Preparing|SQL)\s*[:：]\s*(.+)$/i;
  const paramRe = /(?:Parameters|Params|Binding)\s*[:：]\s*(.*)$/i;

  for (const line of lines) {
    const pm = prepRe.exec(line);
    if (pm) {
      if (pendingPreparing !== null) {
        pairs.push({ preparing: pendingPreparing, parameters: "" });
      }
      pendingPreparing = pm[1]!.trim();
      continue;
    }
    const prm = paramRe.exec(line);
    if (prm && pendingPreparing !== null) {
      pairs.push({ preparing: pendingPreparing, parameters: prm[1]!.trim() });
      pendingPreparing = null;
      continue;
    }
  }
  if (pendingPreparing !== null) {
    pairs.push({ preparing: pendingPreparing, parameters: "" });
  }

  // 兼容：用户直接第一行粘带 ? 的 SQL，第二行粘 Parameters（不带 Preparing: 前缀）
  if (pairs.length === 0 && text.includes("?")) {
    const nonEmpty = lines.map((l) => l.trim()).filter(Boolean);
    if (nonEmpty.length >= 2) {
      const lastLine = nonEmpty[nonEmpty.length - 1]!;
      const pm = paramRe.exec(lastLine);
      const paramStr = pm ? pm[1]! : lastLine;
      const sqlPart = nonEmpty.slice(0, -1).join(" ");
      pairs.push({ preparing: sqlPart, parameters: paramStr });
    } else if (nonEmpty.length === 1) {
      pairs.push({ preparing: nonEmpty[0]!, parameters: "" });
    }
  }

  if (pairs.length === 0) {
    return {
      sql: "",
      blocks: [],
      error: "未识别到 Preparing: 与 Parameters: 日志行（也可上方粘贴含 ? 的 SQL，最后一行粘贴参数列表）",
    };
  }

  const blocks = pairs.map((p) => {
    const parsedParams = parseMyBatisParameters(p.parameters);
    const block = fillSqlPlaceholders(p.preparing, parsedParams, opts.dialect);
    if (opts.prettify && block.sql) {
      block.sql = formatSqlSafe(block.sql, opts.dialect);
    }
    return block;
  });

  return {
    sql: blocks.map((b) => b.sql).join("\n\n"),
    blocks,
  };
}

// ============================================================================
// 4B. SQL 格式化美化、单行压缩、代码字符串 & MyBatis XML 转义/反转义
// ============================================================================

export function formatSqlSafe(
  rawSql: string,
  dialect: Dialect,
  keywordCase: "upper" | "lower" = "upper",
): string {
  const trimmed = rawSql.trim();
  if (!trimmed) return "";

  // 保护 {{var}}、#{param}、${param} 占位符不被 sql-formatter 拆散
  const masks: string[] = [];
  const masked = trimmed.replace(/\{\{[^{}\n]+\}\}|[#$]\{[^{}\n]+\}/g, (match) => {
    const token = `__POCKET_SQL_TPL_${masks.length}__`;
    masks.push(match);
    return token;
  });

  try {
    const meta = getDialectMeta(dialect);
    const formatted = sqlFormat(masked, {
      language: meta.formatter,
      keywordCase,
      tabWidth: 2,
      linesBetweenQueries: 2,
    });
    return formatted.replace(/__POCKET_SQL_TPL_(\d+)__/g, (_, idx) => masks[Number(idx)] ?? "");
  } catch {
    return trimmed;
  }
}

/**
 * 单行压缩 SQL：移除普通注释（保留 Oracle/MySQL Hint 注释 `/*+ ...` 与 `/*! ...`），折叠字符串外的空白。
 */
export function minifySql(rawSql: string): string {
  const s = rawSql.trim();
  if (!s) return "";

  let out = "";
  let i = 0;
  let pendingSpace = false;
  const n = s.length;

  while (i < n) {
    const ch = s[i]!;

    if (ch === "-" && s[i + 1] === "-") {
      const end = s.indexOf("\n", i + 2);
      if (end < 0) break;
      pendingSpace = true;
      i = end + 1;
      continue;
    }

    if (ch === "/" && s[i + 1] === "*") {
      const isHint = s[i + 2] === "+" || s[i + 2] === "!";
      const end = s.indexOf("*/", i + 2);
      if (end < 0) {
        if (isHint) out += s.slice(i);
        break;
      }
      if (isHint) {
        if (pendingSpace && out.length > 0) out += " ";
        pendingSpace = false;
        out += s.slice(i, end + 2);
      }
      pendingSpace = true;
      i = end + 2;
      continue;
    }

    if (ch === "'" || ch === '"' || ch === "`") {
      if (pendingSpace && out.length > 0 && !/[(\[.,]/.test(out[out.length - 1]!)) {
        out += " ";
      }
      pendingSpace = false;
      const q = ch;
      out += ch;
      i++;
      while (i < n) {
        const c = s[i]!;
        out += c;
        i++;
        if (c === "\\" && q !== "`" && i < n) {
          out += s[i]!;
          i++;
          continue;
        }
        if (c === q) {
          if (s[i] === q) {
            out += s[i]!;
            i++;
            continue;
          }
          break;
        }
      }
      continue;
    }

    if (/\s/.test(ch)) {
      pendingSpace = true;
      i++;
      continue;
    }

    if (pendingSpace && out.length > 0) {
      const prev = out[out.length - 1]!;
      const noSpaceBefore = /^[),.;\]}]$/.test(ch);
      const noSpaceAfter = /^[(\[{.]$/.test(prev);
      if (!noSpaceBefore && !noSpaceAfter) {
        out += " ";
      }
    }
    pendingSpace = false;
    out += ch;
    i++;
  }

  return out.trim();
}

export type EscapeTransformMode =
  | "xml-unescape"
  | "xml-escape"
  | "xml-cdata"
  | "java-encode"
  | "go-encode"
  | "code-unescape";

export function transformSqlCodeOrXml(input: string, mode: EscapeTransformMode): string {
  const s = input.trim();
  if (!s) return "";

  switch (mode) {
    case "xml-unescape": {
      let out = s;
      // 去掉外层 <select ...> ... </select> 等 Mapper SQL 包裹标签
      out = out.replace(/^<(?:select|insert|update|delete|sql)\b[^>]*>([\s\S]*?)<\/(?:select|insert|update|delete|sql)>$/i, "$1");
      // 展开 <![CDATA[ ... ]]>
      out = out.replace(/<!\[CDATA\[([\s\S]*?)\]\]>/g, "$1");
      // 还原 XML 实体
      out = out
        .replace(/&lt;/gi, "<")
        .replace(/&gt;/gi, ">")
        .replace(/&quot;/gi, '"')
        .replace(/&apos;/gi, "'")
        .replace(/&#39;/g, "'")
        .replace(/&#34;/g, '"')
        .replace(/&amp;/gi, "&");
      return out.trim();
    }

    case "xml-escape": {
      // 保留 MyBatis 动态标签（如 <if>、<where>、<foreach> 等），仅将 SQL 中的 <、>、& 转义为 XML 实体
      const mybatisTagRe =
        /<\/?(?:if|where|foreach|set|choose|when|otherwise|trim|bind|include|select|insert|update|delete|sql)\b[^>]*>/gi;
      const tags: string[] = [];
      const masked = s.replace(mybatisTagRe, (m) => {
        const token = `__MB_TAG_${tags.length}__`;
        tags.push(m);
        return token;
      });
      const escaped = masked
        .replace(/&(?!(?:lt|gt|amp|quot|apos|#\d+);)/gi, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;");
      return escaped.replace(/__MB_TAG_(\d+)__/g, (_, idx) => tags[Number(idx)] ?? "");
    }

    case "xml-cdata": {
      const clean = transformSqlCodeOrXml(s, "xml-unescape");
      return `<![CDATA[\n${clean}\n]]>`;
    }

    case "java-encode": {
      const lines = s.split(/\r?\n/);
      const encoded = lines.map((line, idx) => {
        const esc = line.replace(/\\/g, "\\\\").replace(/"/g, '\\"');
        const isLast = idx === lines.length - 1;
        return isLast ? `"${esc}"` : `"${esc}\\n" +`;
      });
      return `String sql =\n  ${encoded.join("\n  ")};`;
    }

    case "go-encode": {
      if (!s.includes("`")) {
        return "sql := `" + s + "`";
      }
      // 含反引号时自动采用 `...` + "`" + `...` 安全拼接
      const parts = s.split("`").map((p) => "`" + p + "`");
      return `sql := ${parts.join(' + "`" + ')}`;
    }

    case "code-unescape": {
      let body = s;
      // 剥离 Go raw string: sql := `...`
      const goRaw = /^(?:(?:var\s+)?\w+\s*(?::=|=)\s*)?`([\s\S]*)`;?$/.exec(body);
      if (goRaw && !goRaw[1]!.includes("`")) {
        return goRaw[1]!.trim();
      }
      // 剥离 Java 15+ Text Block """ ... """
      const textBlock = /^(?:[\w<>]+\s+\w+\s*=\s*)?"""\s*\r?\n?([\s\S]*?)""";?$/.exec(body);
      if (textBlock) {
        return textBlock[1]!.trim();
      }

      // 提取每行的 "..." 字符串片段（支持 String sql = "..." + "..." 以及 sb.append("...")）
      const strLiterals: string[] = [];
      const litRe = /"((?:\\.|[^"\\])*)"/g;
      let m: RegExpExecArray | null;
      while ((m = litRe.exec(body)) !== null) {
        const unescaped = m[1]!
          .replace(/\\n/g, "\n")
          .replace(/\\r/g, "\r")
          .replace(/\\t/g, "\t")
          .replace(/\\"/g, '"')
          .replace(/\\'/g, "'")
          .replace(/\\\\/g, "\\");
        strLiterals.push(unescaped);
      }
      if (strLiterals.length > 0) {
        const joined = strLiterals.some((x) => x.includes("\n"))
          ? strLiterals.join("")
          : strLiterals.join("\n");
        return joined.trim();
      }
      return body;
    }
  }
}

// ============================================================================
// 4C. CREATE TABLE DDL 解析 → 全字段 SELECT / TypeScript / Java / Go
// ============================================================================

export interface DdlColumn {
  name: string;
  rawType: string;
  baseType: string;
  length?: number;
  scale?: number;
  unsigned: boolean;
  nullable: boolean;
  isPrimaryKey: boolean;
  defaultValue?: string;
  comment?: string;
}

export interface ParsedDdlTable {
  tableName: string;
  tableComment?: string;
  columns: DdlColumn[];
}

export type DdlOutputTarget = "select" | "typescript" | "java" | "go";

export interface DdlGenerateOptions {
  dialect: Dialect;
  target: DdlOutputTarget;
  tableAlias: string;
  selectCamelAlias: boolean;
  tsCamelCase: boolean;
  tsBigIntAsString: boolean;
  javaLombok: boolean;
  goGormTag: boolean;
  goNullablePointer: boolean;
}

export const DEFAULT_DDL_OPTIONS: DdlGenerateOptions = {
  dialect: "mysql",
  target: "select",
  tableAlias: "t",
  selectCamelAlias: false,
  tsCamelCase: true,
  tsBigIntAsString: true,
  javaLombok: true,
  goGormTag: true,
  goNullablePointer: false,
};

function stripIdentQuotes(s: string): string {
  const t = s.trim();
  if (
    (t.startsWith("`") && t.endsWith("`")) ||
    (t.startsWith('"') && t.endsWith('"')) ||
    (t.startsWith("[") && t.endsWith("]"))
  ) {
    return t.slice(1, -1);
  }
  return t;
}

/** 按顶层逗号切分括号内部的列与约束定义（忽略括号与字符串内部的逗号）。 */
function splitTopLevelCommas(body: string): string[] {
  const parts: string[] = [];
  let cur = "";
  let depth = 0;
  let quote: "'" | '"' | "`" | null = null;

  for (let i = 0; i < body.length; i++) {
    const ch = body[i]!;
    if (quote) {
      cur += ch;
      if (ch === "\\" && quote !== "`" && i + 1 < body.length) {
        cur += body[i + 1]!;
        i++;
        continue;
      }
      if (ch === quote) {
        if (body[i + 1] === quote) {
          cur += body[i + 1]!;
          i++;
          continue;
        }
        quote = null;
      }
      continue;
    }

    if (ch === "'" || ch === '"' || ch === "`") {
      quote = ch;
      cur += ch;
    } else if (ch === "(") {
      depth++;
      cur += ch;
    } else if (ch === ")") {
      depth = Math.max(0, depth - 1);
      cur += ch;
    } else if (ch === "," && depth === 0) {
      if (cur.trim()) parts.push(cur.trim());
      cur = "";
    } else {
      cur += ch;
    }
  }
  if (cur.trim()) parts.push(cur.trim());
  return parts;
}

function unescapeSqlString(lit: string): string {
  const s = lit.trim();
  if (s.startsWith("'") && s.endsWith("'") && s.length >= 2) {
    return s
      .slice(1, -1)
      .replace(/''/g, "'")
      .replace(/\\'/g, "'")
      .replace(/\\n/g, " ")
      .replace(/\\\\/g, "\\");
  }
  return s;
}

export function parseCreateTableDdl(rawDdl: string): ParsedDdlTable | null {
  if (!rawDdl.trim()) return null;

  // 移除单行注释与块注释（避免干扰括号匹配）
  const cleaned = rawDdl
    .replace(/--[^\n]*/g, "")
    .replace(/\/\*[\s\S]*?\*\//g, "");

  const headRe =
    /CREATE\s+(?:GLOBAL\s+TEMPORARY\s+|TEMPORARY\s+|TEMP\s+|UNLOGGED\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?((?:[`"\[][^`"\]]+[`"\]]|[A-Za-z_][A-Za-z0-9_$]*)(?:\s*\.\s*(?:[`"\[][^`"\]]+[`"\]]|[A-Za-z_][A-Za-z0-9_$]*))?)\s*\(/i;
  const hm = headRe.exec(cleaned);
  if (!hm) return null;

  const fullTableRef = hm[1]!;
  const rawTableSeg = fullTableRef.split(".").pop() ?? fullTableRef;
  const tableName = stripIdentQuotes(rawTableSeg);

  // 找到与 CREATE TABLE 左括号配对的右括号
  const openIdx = hm.index + hm[0].length - 1;
  let depth = 0;
  let closeIdx = -1;
  let quote: "'" | '"' | "`" | null = null;

  for (let i = openIdx; i < cleaned.length; i++) {
    const ch = cleaned[i]!;
    if (quote) {
      if (ch === "\\" && quote !== "`" && i + 1 < cleaned.length) {
        i++;
        continue;
      }
      if (ch === quote) {
        if (cleaned[i + 1] === quote) {
          i++;
          continue;
        }
        quote = null;
      }
      continue;
    }
    if (ch === "'" || ch === '"' || ch === "`") {
      quote = ch;
    } else if (ch === "(") {
      depth++;
    } else if (ch === ")") {
      depth--;
      if (depth === 0) {
        closeIdx = i;
        break;
      }
    }
  }

  if (closeIdx < 0) return null;

  const innerBody = cleaned.slice(openIdx + 1, closeIdx);
  const afterClose = cleaned.slice(closeIdx + 1);

  // 提取表级注释（MySQL: COMMENT='...' / PG & Oracle: COMMENT ON TABLE ... IS '...'）
  let tableComment: string | undefined;
  const mysqlTblComment = /\bCOMMENT\s*=?\s*('(?:''|\\.|[^'\\])*')/i.exec(
    afterClose.split(";")[0] ?? "",
  );
  if (mysqlTblComment) {
    tableComment = unescapeSqlString(mysqlTblComment[1]!);
  }
  const ansiTblComment = /COMMENT\s+ON\s+TABLE\s+[^\s]+\s+IS\s+('(?:''|\\.|[^'\\])*')/i.exec(
    afterClose,
  );
  if (ansiTblComment) {
    tableComment = unescapeSqlString(ansiTblComment[1]!);
  }

  // 提取 PG / Oracle 独立的 COMMENT ON COLUMN table.col IS '...'
  const externalColComments = new Map<string, string>();
  const colCommentRe =
    /COMMENT\s+ON\s+COLUMN\s+([^\s]+)\s+IS\s+('(?:''|\\.|[^'\\])*')/gi;
  let cm: RegExpExecArray | null;
  while ((cm = colCommentRe.exec(afterClose)) !== null) {
    const colSeg = stripIdentQuotes(cm[1]!.split(".").pop() ?? "");
    if (colSeg) {
      externalColComments.set(colSeg.toLowerCase(), unescapeSqlString(cm[2]!));
    }
  }

  const entries = splitTopLevelCommas(innerBody);
  const pkSet = new Set<string>();
  const columns: DdlColumn[] = [];

  const constraintHeadRe =
    /^(?:CONSTRAINT\s+(?:[`"\[][^`"\]]+[`"\]]|\S+)\s+)?(?:PRIMARY\s+KEY|UNIQUE(?:\s+KEY|\s+INDEX)?|KEY\b|INDEX\b|FOREIGN\s+KEY|CHECK\s*\(|FULLTEXT\b|SPATIAL\b|PERIOD\s+FOR|SUPPLEMENTAL\s+LOG)/i;

  for (const entry of entries) {
    if (constraintHeadRe.test(entry)) {
      const pkm = /PRIMARY\s+KEY\s*\(([^)]+)\)/i.exec(entry);
      if (pkm) {
        for (const k of pkm[1]!.split(",")) {
          const colKey = stripIdentQuotes(k.trim().split(/\s+/)[0] ?? "");
          if (colKey) pkSet.add(colKey.toLowerCase());
        }
      }
      continue;
    }

    // 解析列名 + 类型 + 修饰符
    const colMatch =
      /^([`"\[][^`"\]]+[`"\]]|[A-Za-z_][A-Za-z0-9_$]*)\s+([\s\S]+)$/.exec(entry);
    if (!colMatch) continue;

    const colName = stripIdentQuotes(colMatch[1]!);
    const rest = colMatch[2]!.trim();

    // 提取数据类型（包含如 DOUBLE PRECISION、CHARACTER VARYING(64)、TIMESTAMP(3) WITH TIME ZONE、DECIMAL(10, 2)、INT UNSIGNED）
    const typeMatch =
      /^([A-Za-z_][A-Za-z0-9_]*(?:\s+(?:PRECISION|VARYING|WITHOUT\s+TIME\s+ZONE|WITH\s+TIME\s+ZONE))?(?:\s*\([^)]*\))?(?:\s+(?:WITHOUT\s+TIME\s+ZONE|WITH\s+TIME\s+ZONE))?(?:\[\])?)/i.exec(
        rest,
      );
    const rawType = (typeMatch ? typeMatch[1]! : rest.split(/\s+/)[0] ?? "VARCHAR").trim();
    const modifiers = rest.slice(rawType.length);

    const baseMatch = /^([A-Za-z_]+(?:\s+(?:PRECISION|VARYING))?)(?:\s*\(\s*(\d+)(?:\s*,\s*(\d+))?[^)]*\))?/i.exec(
      rawType,
    );
    const baseType = (baseMatch?.[1] ?? rawType).toUpperCase().replace(/\s+/g, " ");
    const length = baseMatch?.[2] ? Number(baseMatch[2]) : undefined;
    const scale = baseMatch?.[3] ? Number(baseMatch[3]) : undefined;

    const unsigned = /\bUNSIGNED\b/i.test(modifiers) || /\bUNSIGNED\b/i.test(rawType);
    const inlinePk = /\bPRIMARY\s+KEY\b/i.test(modifiers);
    const notNull = inlinePk || /\bNOT\s+NULL\b/i.test(modifiers);
    if (inlinePk) pkSet.add(colName.toLowerCase());

    let comment: string | undefined;
    const commentMatch = /\bCOMMENT\s+('(?:''|\\.|[^'\\])*')/i.exec(modifiers);
    if (commentMatch) {
      comment = unescapeSqlString(commentMatch[1]!);
    } else if (externalColComments.has(colName.toLowerCase())) {
      comment = externalColComments.get(colName.toLowerCase());
    }

    let defaultValue: string | undefined;
    const defMatch =
      /\bDEFAULT\s+('(?:''|\\.|[^'\\])*'|\([^)]+\)|[^\s,]+)/i.exec(modifiers);
    if (defMatch) {
      defaultValue = defMatch[1]!.trim();
    }

    columns.push({
      name: colName,
      rawType,
      baseType,
      length,
      scale,
      unsigned,
      nullable: !notNull,
      isPrimaryKey: inlinePk,
      defaultValue,
      comment,
    });
  }

  for (const col of columns) {
    if (pkSet.has(col.name.toLowerCase())) {
      col.isPrimaryKey = true;
      col.nullable = false;
    }
  }

  if (columns.length === 0) return null;

  return {
    tableName,
    tableComment,
    columns,
  };
}

function splitWords(name: string): string[] {
  return name
    .replace(/([a-z0-9])([A-Z])/g, "$1_$2")
    .split(/[^A-Za-z0-9]+/)
    .filter(Boolean);
}

export function toCamelCase(name: string): string {
  const w = splitWords(name);
  if (w.length === 0) return name;
  return w
    .map((part, i) =>
      i === 0 ? part.toLowerCase() : part[0]!.toUpperCase() + part.slice(1).toLowerCase(),
    )
    .join("");
}

export function toPascalCase(name: string): string {
  const w = splitWords(name);
  if (w.length === 0) return "Entity";
  return w.map((part) => part[0]!.toUpperCase() + part.slice(1).toLowerCase()).join("");
}

const GO_INITIALISMS = new Set([
  "ID", "UUID", "URL", "URI", "IP", "API", "SQL", "JSON", "XML", "HTML", "HTTP", "HTTPS", "CPU", "RAM", "TLS", "TCP", "UDP",
]);

function toGoFieldName(name: string): string {
  const w = splitWords(name);
  if (w.length === 0) return "Field";
  return w
    .map((part) => {
      const upper = part.toUpperCase();
      if (GO_INITIALISMS.has(upper)) return upper;
      return part[0]!.toUpperCase() + part.slice(1).toLowerCase();
    })
    .join("");
}

type CanonicalKind =
  | "bool"
  | "int32"
  | "int64"
  | "decimal"
  | "float"
  | "string"
  | "datetime"
  | "date"
  | "json"
  | "bytes";

function classifySqlColumn(col: DdlColumn): CanonicalKind {
  const b = col.baseType.toUpperCase();
  if (b === "BOOLEAN" || b === "BOOL" || b === "BIT" || (b === "TINYINT" && col.length === 1)) {
    return "bool";
  }
  if (b === "BIGINT" || b === "BIGSERIAL" || b === "INT8") {
    return "int64";
  }
  if (
    b === "TINYINT" ||
    b === "SMALLINT" ||
    b === "MEDIUMINT" ||
    b === "INT" ||
    b === "INTEGER" ||
    b === "SERIAL" ||
    b === "INT2" ||
    b === "INT4"
  ) {
    return "int32";
  }
  if (b === "NUMBER" || b === "DECIMAL" || b === "NUMERIC" || b === "DEC" || b === "MONEY") {
    if (col.scale !== undefined && col.scale > 0) return "decimal";
    if (b === "NUMBER" && col.scale === 0 && col.length !== undefined) {
      return col.length <= 9 ? "int32" : col.length <= 18 ? "int64" : "decimal";
    }
    if (b === "NUMBER" && col.length !== undefined && col.scale === undefined) {
      return col.length <= 9 ? "int32" : col.length <= 18 ? "int64" : "decimal";
    }
    return "decimal";
  }
  if (
    b === "FLOAT" ||
    b === "DOUBLE" ||
    b === "DOUBLE PRECISION" ||
    b === "REAL" ||
    b === "FLOAT4" ||
    b === "FLOAT8" ||
    b === "BINARY_FLOAT" ||
    b === "BINARY_DOUBLE"
  ) {
    return "float";
  }
  if (b === "DATE") {
    return "date";
  }
  if (
    b.startsWith("TIMESTAMP") ||
    b === "DATETIME" ||
    b === "TIME" ||
    b === "YEAR" ||
    b === "TIMESTAMPTZ"
  ) {
    return "datetime";
  }
  if (b === "JSON" || b === "JSONB") {
    return "json";
  }
  if (
    b.includes("BLOB") ||
    b.includes("BINARY") ||
    b === "BYTEA" ||
    b === "RAW"
  ) {
    return "bytes";
  }
  return "string";
}

export function generateFromDdl(table: ParsedDdlTable, opts: DdlGenerateOptions): string {
  if (opts.target === "select") {
    const alias = opts.tableAlias.trim();
    const prefix = alias ? `${alias}.` : "";
    const selectCols = table.columns.map((c) => {
      const colExpr = `${prefix}${formatIdent(c.name, opts.dialect, c.name, true)}`;
      if (opts.selectCamelAlias) {
        const camel = toCamelCase(c.name);
        if (camel !== c.name) {
          return `  ${colExpr} AS ${formatIdent(camel, opts.dialect, camel, true)}`;
        }
      }
      return `  ${colExpr}`;
    });
    const tblExpr = formatIdent(table.tableName, opts.dialect, table.tableName, true);
    const fromClause = alias ? `FROM ${tblExpr} ${alias}` : `FROM ${tblExpr}`;
    return `SELECT\n${selectCols.join(",\n")}\n${fromClause};`;
  }

  if (opts.target === "typescript") {
    const ifaceName = toPascalCase(table.tableName);
    const lines: string[] = [];
    if (table.tableComment) {
      lines.push(`/** ${table.tableComment} */`);
    }
    lines.push(`export interface ${ifaceName} {`);
    for (const col of table.columns) {
      const kind = classifySqlColumn(col);
      let tsType = "string";
      switch (kind) {
        case "bool":
          tsType = "boolean";
          break;
        case "int32":
        case "float":
        case "decimal":
          tsType = "number";
          break;
        case "int64":
          tsType = opts.tsBigIntAsString ? "string" : "number";
          break;
        case "json":
          tsType = "Record<string, unknown>";
          break;
        case "bytes":
          tsType = "Uint8Array";
          break;
        default:
          tsType = "string";
      }
      if (col.nullable) tsType += " | null";
      const prop = opts.tsCamelCase ? toCamelCase(col.name) : col.name;
      if (col.comment) {
        lines.push(`  /** ${col.comment} */`);
      }
      lines.push(`  ${prop}: ${tsType};`);
    }
    lines.push("}");
    return lines.join("\n");
  }

  if (opts.target === "java") {
    const className = toPascalCase(table.tableName);
    const imports = new Set<string>();
    if (opts.javaLombok) imports.add("import lombok.Data;");

    const fieldBlocks: string[] = [];
    for (const col of table.columns) {
      const kind = classifySqlColumn(col);
      let javaType = "String";
      switch (kind) {
        case "bool":
          javaType = "Boolean";
          break;
        case "int32":
          javaType = "Integer";
          break;
        case "int64":
          javaType = "Long";
          break;
        case "decimal":
          javaType = "BigDecimal";
          imports.add("import java.math.BigDecimal;");
          break;
        case "float":
          javaType = "Double";
          break;
        case "date":
          javaType = "LocalDate";
          imports.add("import java.time.LocalDate;");
          break;
        case "datetime":
          javaType = "LocalDateTime";
          imports.add("import java.time.LocalDateTime;");
          break;
        case "bytes":
          javaType = "byte[]";
          break;
        default:
          javaType = "String";
      }
      const fieldName = toCamelCase(col.name);
      const block: string[] = [];
      if (col.comment) {
        block.push(`    /** ${col.comment} */`);
      }
      block.push(`    private ${javaType} ${fieldName};`);
      fieldBlocks.push(block.join("\n"));
    }

    const lines: string[] = [];
    const sortedImports = [...imports].sort();
    if (sortedImports.length > 0) {
      lines.push(sortedImports.join("\n"), "");
    }
    if (table.tableComment) {
      lines.push(`/** ${table.tableComment} */`);
    }
    if (opts.javaLombok) {
      lines.push("@Data");
    }
    lines.push(`public class ${className} {`, "", fieldBlocks.join("\n\n"), "}");
    return lines.join("\n");
  }

  // target === "go"
  const structName = toPascalCase(table.tableName);
  let needsTime = false;
  const goRows: { field: string; goType: string; tag: string; comment?: string }[] = [];

  for (const col of table.columns) {
    const kind = classifySqlColumn(col);
    let goType = "string";
    switch (kind) {
      case "bool":
        goType = "bool";
        break;
      case "int32":
        goType = col.unsigned ? "uint32" : "int32";
        break;
      case "int64":
        goType = col.unsigned ? "uint64" : "int64";
        break;
      case "decimal":
      case "float":
        goType = "float64";
        break;
      case "date":
      case "datetime":
        goType = "time.Time";
        needsTime = true;
        break;
      case "bytes":
        goType = "[]byte";
        break;
      default:
        goType = "string";
    }
    if (col.nullable && opts.goNullablePointer && goType !== "[]byte") {
      goType = `*${goType}`;
    }

    const field = toGoFieldName(col.name);
    const jsonKey = toCamelCase(col.name);
    const gormPart = opts.goGormTag
      ? ` gorm:"column:${col.name}${col.isPrimaryKey ? ";primaryKey" : ""}"`
      : "";
    const tag = `\`json:"${jsonKey}" db:"${col.name}"${gormPart}\``;
    goRows.push({ field, goType, tag, comment: col.comment });
  }

  const maxFieldLen = goRows.reduce((m, r) => Math.max(m, r.field.length), 0);
  const maxTypeLen = goRows.reduce((m, r) => Math.max(m, r.goType.length), 0);

  const lines: string[] = [];
  if (needsTime) {
    lines.push('import "time"', "");
  }
  if (table.tableComment) {
    lines.push(`// ${structName} ${table.tableComment}`);
  }
  lines.push(`type ${structName} struct {`);
  for (const r of goRows) {
    const paddedField = r.field.padEnd(maxFieldLen, " ");
    const paddedType = r.goType.padEnd(maxTypeLen, " ");
    const commentSuffix = r.comment ? ` // ${r.comment}` : "";
    lines.push(`\t${paddedField} ${paddedType} ${r.tag}${commentSuffix}`);
  }
  lines.push("}");
  return lines.join("\n");
}

export const SAMPLE_MYBATIS_LOG = `2026-12-08 11:20:01.123 DEBUG [http-nio-8080-exec-3] c.e.m.OrderMapper.selectOrders - ==>  Preparing: SELECT id, order_no, customer_name, total_amount, created_at FROM t_order WHERE tenant_id = ? AND status IN (?, ?) AND remark LIKE ? AND deleted_at IS ? AND created_at >= ? ORDER BY id DESC LIMIT ?
2026-12-08 11:20:01.124 DEBUG [http-nio-8080-exec-3] c.e.m.OrderMapper.selectOrders - ==> Parameters: 8801(Long), PAID(String), SHIPPED(String), %加急, 顺丰%(String), null, 2026-12-01 00:00:00.0(Timestamp), 20(Integer)`;

export const SAMPLE_CREATE_TABLE_DDL = `CREATE TABLE \`t_order_item\` (
  \`id\` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
  \`order_id\` BIGINT NOT NULL COMMENT '关联订单 ID',
  \`sku_code\` VARCHAR(64) NOT NULL COMMENT '商品 SKU 编码',
  \`product_title\` VARCHAR(255) NOT NULL COMMENT '商品名称快照',
  \`unit_price\` DECIMAL(12, 2) NOT NULL DEFAULT 0.00 COMMENT '成交单价',
  \`quantity\` INT NOT NULL DEFAULT 1 COMMENT '购买数量',
  \`is_gift\` TINYINT(1) NOT NULL DEFAULT 0 COMMENT '是否赠品',
  \`ext_json\` JSON DEFAULT NULL COMMENT '扩展属性 JSON',
  \`created_at\` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  PRIMARY KEY (\`id\`),
  KEY \`idx_order_id\` (\`order_id\`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='订单明细表';`;
