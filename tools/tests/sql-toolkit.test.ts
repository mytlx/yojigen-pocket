import { describe, expect, test } from "bun:test";
import {
  formatSqlItem,
  highlightSQL,
  isSafeNumericLiteral,
} from "../../extensions/sql-toolkit/src/core/dialect";
import {
  buildInSql,
  DEFAULT_IN_OPTIONS,
  parseListInput,
} from "../../extensions/sql-toolkit/src/core/inBuilder";
import {
  buildTableSql,
  compareIdSets,
  DEFAULT_TABLE_OPTIONS,
  setItemsToInClause,
} from "../../extensions/sql-toolkit/src/core/setAndTable";
import {
  DEFAULT_DDL_OPTIONS,
  formatSqlSafe,
  generateFromDdl,
  minifySql,
  parseCreateTableDdl,
  parseMyBatisParameters,
  restoreOrmLogs,
  transformSqlCodeOrXml,
} from "../../extensions/sql-toolkit/src/core/logAndDdl";
import {
  extractSqlVariables,
  renderFavoriteSql,
} from "../../extensions/sql-toolkit/src/core/favorites";
import {
  CHEAT_SHEET_ITEMS,
  filterCheatSheet,
} from "../../extensions/sql-toolkit/src/core/cheatsheet";

describe("SQL Toolkit - dialect quoting & escaping", () => {
  test("smart numeric detection preserves leading-zero codes and >18-digit numbers as strings", () => {
    expect(isSafeNumericLiteral("0")).toBe(true);
    expect(isSafeNumericLiteral("10086")).toBe(true);
    expect(isSafeNumericLiteral("-3.14")).toBe(true);
    expect(isSafeNumericLiteral("00123")).toBe(false);
    expect(isSafeNumericLiteral("1234567890123456789")).toBe(false);
    expect(formatSqlItem("00123", "smart", "mysql")).toBe("'00123'");
    expect(formatSqlItem("42", "smart", "mysql")).toBe("42");
  });

  test("escapes internal single/double/backtick quotes and MySQL trailing backslashes safely", () => {
    expect(formatSqlItem("O'Reilly", "single", "postgresql")).toBe("'O''Reilly'");
    expect(formatSqlItem("C:\\temp\\", "single", "mysql")).toBe("'C:\\\\temp\\\\'");
    expect(formatSqlItem("C:\\temp\\", "single", "oracle")).toBe("'C:\\temp\\'");
    expect(formatSqlItem('a"b', "double", "sqlite")).toBe('"a""b"');
    expect(formatSqlItem("user_id", "backtick", "mysql")).toBe("`user_id`");
    expect(formatSqlItem("a`b", "backtick", "mysql")).toBe("`a``b`");
  });

  test("highlightSQL escapes HTML tags to prevent XSS while highlighting keywords and {{vars}}", () => {
    const html = highlightSQL("SELECT * FROM t WHERE a < 10 AND id = {{user_id}}");
    expect(html).toContain("&lt;");
    expect(html).toContain("sq-hl-kw");
    expect(html).toContain("sq-hl-var");
    expect(html).not.toContain("<script>");
  });
});

describe("SQL Toolkit - IN & Batch List Builder", () => {
  test("cleans mixed delimiters, trims, filters empty items, and deduplicates with accurate counts & duplicate details", () => {
    const mixed = " 101, 102，103;\n102；\t104   105 \n 102, 104 \n ";
    const stats = parseListInput(mixed, { dedupe: true });
    expect(stats.rawCount).toBe(8);
    expect(stats.uniqueCount).toBe(5);
    expect(stats.duplicateCount).toBe(3);
    expect(stats.activeItems).toEqual(["101", "102", "103", "104", "105"]);
    expect(stats.duplicateItems).toEqual([
      { value: "102", count: 3, removedCount: 2 },
      { value: "104", count: 2, removedCount: 1 },
    ]);
  });

  test("auto-splits chunks beyond threshold into (col IN (...) OR col IN (...))", () => {
    const res = buildInSql("1 2 3 4 5", {
      ...DEFAULT_IN_OPTIONS,
      dialect: "oracle",
      quote: "none",
      chunkEnabled: true,
      chunkSize: 2,
      columnName: "user_id",
    });
    expect(res.chunkCount).toBe(3);
    expect(res.sql).toBe("(user_id IN (1, 2) OR user_id IN (3, 4) OR user_id IN (5))");
  });

  test("generates dialect-specific preserve-order ORDER BY clauses (FIELD / ARRAY_POSITION / CASE WHEN)", () => {
    const mysqlRes = buildInSql("B A C", {
      ...DEFAULT_IN_OPTIONS,
      dialect: "mysql",
      quote: "single",
      prefixIn: true,
      columnName: "code",
      preserveOrder: true,
    });
    expect(mysqlRes.sql).toBe(
      "code IN ('B', 'A', 'C')\nORDER BY FIELD(code, 'B', 'A', 'C')",
    );

    const pgRes = buildInSql("B A", {
      ...DEFAULT_IN_OPTIONS,
      dialect: "postgresql",
      quote: "single",
      prefixIn: true,
      columnName: "code",
      preserveOrder: true,
    });
    expect(pgRes.sql).toContain("ORDER BY ARRAY_POSITION(ARRAY['B', 'A'], code)");

    const oracleRes = buildInSql("B A", {
      ...DEFAULT_IN_OPTIONS,
      dialect: "oracle",
      quote: "single",
      prefixIn: true,
      columnName: "code",
      preserveOrder: true,
    });
    expect(oracleRes.sql).toContain("ORDER BY CASE code WHEN 'B' THEN 1 WHEN 'A' THEN 2 END");
  });

  test("generates 4-dialect virtual temporary table LEFT JOIN missing-item queries", () => {
    const mysqlMissing = buildInSql("A1 A2", {
      ...DEFAULT_IN_OPTIONS,
      dialect: "mysql",
      quote: "single",
      findMissing: true,
      tableName: "t_order",
      columnName: "order_no",
    }).sql;
    expect(mysqlMissing).toContain("WITH input_list(val) AS (");
    expect(mysqlMissing).toContain("ROW('A1')");
    expect(mysqlMissing).toContain("LEFT JOIN t_order t ON t.order_no = v.val");
    expect(mysqlMissing).toContain("WHERE t.order_no IS NULL");

    const pgMissing = buildInSql("A1 A2", {
      ...DEFAULT_IN_OPTIONS,
      dialect: "postgresql",
      quote: "single",
      findMissing: true,
      tableName: "t_order",
      columnName: "order_no",
    }).sql;
    expect(pgMissing).toContain("VALUES\n  ('A1'),\n  ('A2')");

    const oracleMissing = buildInSql("A1 A2", {
      ...DEFAULT_IN_OPTIONS,
      dialect: "oracle",
      quote: "single",
      findMissing: true,
      tableName: "t_order",
      columnName: "order_no",
    }).sql;
    expect(oracleMissing).toContain("SELECT 'A1' AS val FROM DUAL\n  UNION ALL\n  SELECT 'A2' AS val FROM DUAL");
  });
});

describe("SQL Toolkit - Set Comparison & Multi-column Table to SQL", () => {
  test("computes intersection, A-B, B-A, union and converts to IN clause", () => {
    const cmp = compareIdSets("1, 2, 3, 2", "2, 3, 4");
    expect(cmp.intersection).toEqual(["2", "3"]);
    expect(cmp.onlyLeft).toEqual(["1"]);
    expect(cmp.onlyRight).toEqual(["4"]);
    expect(cmp.union).toEqual(["1", "2", "3", "4"]);
    expect(
      setItemsToInClause(cmp.onlyLeft, { dialect: "mysql", quote: "single", columnName: "id" }),
    ).toBe("id IN ('1')");
  });

  test("converts TSV/CSV table data into batch INSERT, CASE WHEN UPDATE, and virtual table SQL", () => {
    const tsv = "id\tname\tscore\n1\tAlice\t95\n2\tBob\tNULL";

    const mysqlInsert = buildTableSql(tsv, {
      ...DEFAULT_TABLE_OPTIONS,
      dialect: "mysql",
      mode: "insert",
      tableName: "users",
    });
    expect(mysqlInsert.sql).toBe(
      "INSERT INTO users (id, name, score)\nVALUES\n  (1, 'Alice', 95),\n  (2, 'Bob', NULL);",
    );

    const oracleInsert = buildTableSql(tsv, {
      ...DEFAULT_TABLE_OPTIONS,
      dialect: "oracle",
      mode: "insert",
      tableName: "users",
    });
    expect(oracleInsert.sql).toContain("INSERT ALL");
    expect(oracleInsert.sql).toContain("SELECT 1 FROM DUAL;");

    const batchUpdate = buildTableSql(tsv, {
      ...DEFAULT_TABLE_OPTIONS,
      dialect: "postgresql",
      mode: "update",
      tableName: "users",
      keyColumn: "id",
    });
    expect(batchUpdate.sql).toContain("UPDATE users");
    expect(batchUpdate.sql).toContain("name = CASE id");
    expect(batchUpdate.sql).toContain("WHEN 1 THEN 'Alice'");
    expect(batchUpdate.sql).toContain("WHERE id IN (1, 2);");

    const virtualQuery = buildTableSql(tsv, {
      ...DEFAULT_TABLE_OPTIONS,
      dialect: "sqlite",
      mode: "virtual",
    });
    expect(virtualQuery.sql).toContain("WITH temp_data(id, name, score) AS (");
    expect(virtualQuery.sql).toContain("SELECT *\nFROM temp_data;");
  });
});

describe("SQL Toolkit - MyBatis Log Restorer, Escape/Format & DDL Parser", () => {
  test("restores MyBatis Preparing + Parameters accurately with commas/parens inside strings and skips literal ?", () => {
    const params = parseMyBatisParameters(
      "1001(Long), Hello, world (v2)(String), null, 2026-12-08 10:20:30.0(Timestamp), true(Boolean)",
    );
    expect(params).toHaveLength(5);
    expect(params[1]?.value).toBe("Hello, world (v2)");
    expect(params[2]?.value).toBeNull();

    const log = `Preparing: SELECT * FROM t WHERE tag = 'why?' AND id = ? AND note = ? AND deleted_at IS ? AND ts >= ? AND ok = ?
Parameters: 1001(Long), a, b(String), null, 2026-12-08 10:20:30.0(Timestamp), true(Boolean)`;

    const restoredMysql = restoreOrmLogs(log, { dialect: "mysql", prettify: false });
    expect(restoredMysql.sql).toBe(
      "SELECT * FROM t WHERE tag = 'why?' AND id = 1001 AND note = 'a, b' AND deleted_at IS NULL AND ts >= '2026-12-08 10:20:30' AND ok = TRUE;",
    );

    const restoredOracle = restoreOrmLogs(log, { dialect: "oracle", prettify: false });
    expect(restoredOracle.sql).toContain("TIMESTAMP '2026-12-08 10:20:30'");
    expect(restoredOracle.sql).toContain("ok = 1;");
  });

  test("formats SQL preserving {{variables}}, minifies preserving /*+ hints */, and transforms XML/code strings", () => {
    const formatted = formatSqlSafe("select id, name from {{table_name}} where a = #{id}", "mysql");
    expect(formatted).toContain("{{table_name}}");
    expect(formatted).toContain("#{id}");

    const minified = minifySql("SELECT /*+ INDEX(t idx_a) */ /* normal comment */ a,\n  b -- line comment\nFROM t");
    expect(minified).toBe("SELECT /*+ INDEX(t idx_a) */ a, b FROM t");

    const xmlClean = transformSqlCodeOrXml(
      "<select id=\"q\"><![CDATA[SELECT * FROM t WHERE a <= 10]]></select>",
      "xml-unescape",
    );
    expect(xmlClean).toBe("SELECT * FROM t WHERE a <= 10");

    const xmlEsc = transformSqlCodeOrXml(
      "SELECT * FROM t <where><if test=\"a != null\">AND a<=10 AND b<>0</if></where>",
      "xml-escape",
    );
    expect(xmlEsc).toContain("<where><if test=\"a != null\">");
    expect(xmlEsc).toContain("a&lt;=10 AND b&lt;&gt;0");

    const javaCode = transformSqlCodeOrXml("SELECT 1\nFROM dual", "java-encode");
    expect(transformSqlCodeOrXml(javaCode, "code-unescape")).toBe("SELECT 1\nFROM dual");
  });

  test("parses CREATE TABLE DDL and generates SELECT, TypeScript interface, Java Entity, and Go Struct", () => {
    const ddl = `
      CREATE TABLE public.user_wallet (
        user_id BIGINT NOT NULL,
        wallet_balance NUMERIC(18, 2) NOT NULL DEFAULT 0,
        remark VARCHAR(128),
        created_at TIMESTAMP NOT NULL,
        CONSTRAINT pk_user_wallet PRIMARY KEY (user_id)
      );
      COMMENT ON TABLE public.user_wallet IS '用户钱包表';
      COMMENT ON COLUMN public.user_wallet.user_id IS '用户 ID';
      COMMENT ON COLUMN public.user_wallet.wallet_balance IS '可用余额';
    `;
    const parsed = parseCreateTableDdl(ddl);
    expect(parsed).not.toBeNull();
    expect(parsed!.tableName).toBe("user_wallet");
    expect(parsed!.tableComment).toBe("用户钱包表");
    expect(parsed!.columns).toHaveLength(4);
    expect(parsed!.columns[0]!.isPrimaryKey).toBe(true);
    expect(parsed!.columns[0]!.nullable).toBe(false);
    expect(parsed!.columns[0]!.comment).toBe("用户 ID");

    const selectSql = generateFromDdl(parsed!, {
      ...DEFAULT_DDL_OPTIONS,
      dialect: "postgresql",
      target: "select",
      selectCamelAlias: true,
    });
    expect(selectSql).toContain("t.user_id AS userId");
    expect(selectSql).toContain("FROM user_wallet t;");

    const tsCode = generateFromDdl(parsed!, { ...DEFAULT_DDL_OPTIONS, target: "typescript" });
    expect(tsCode).toContain("export interface UserWallet");
    expect(tsCode).toContain("userId: string;");
    expect(tsCode).toContain("remark: string | null;");

    const javaCode = generateFromDdl(parsed!, { ...DEFAULT_DDL_OPTIONS, target: "java" });
    expect(javaCode).toContain("public class UserWallet");
    expect(javaCode).toContain("private Long userId;");
    expect(javaCode).toContain("private BigDecimal walletBalance;");

    const goCode = generateFromDdl(parsed!, { ...DEFAULT_DDL_OPTIONS, target: "go" });
    expect(goCode).toContain("type UserWallet struct");
    expect(goCode).toContain("UserID");
    expect(goCode).toContain('gorm:"column:user_id;primaryKey"');
  });
});

describe("SQL Toolkit - Dynamic Variable Favorites & 4-Dialect Cheat Sheet", () => {
  test("extracts and renders {{var}} and {{var:default}} placeholders", () => {
    const tpl = "SELECT * FROM {{table:t_user}} WHERE dept = '{{dept}}' AND limit_n = {{limit:20}}";
    const vars = extractSqlVariables(tpl);
    expect(vars).toEqual([
      { name: "table", defaultValue: "t_user" },
      { name: "dept", defaultValue: "" },
      { name: "limit", defaultValue: "20" },
    ]);

    expect(renderFavoriteSql(tpl, { dept: "RD" })).toBe(
      "SELECT * FROM t_user WHERE dept = 'RD' AND limit_n = 20",
    );
    expect(renderFavoriteSql(tpl, { table: "t_staff", dept: "", limit: "50" })).toBe(
      "SELECT * FROM t_staff WHERE dept = '{{dept}}' AND limit_n = 50",
    );
  });

  test("cheat sheet provides non-empty SQL across all 4 dialects for every syntax and ops card", () => {
    expect(CHEAT_SHEET_ITEMS.length).toBeGreaterThanOrEqual(11);
    for (const item of CHEAT_SHEET_ITEMS) {
      expect(item.sqlByDialect.mysql.trim().length).toBeGreaterThan(10);
      expect(item.sqlByDialect.postgresql.trim().length).toBeGreaterThan(10);
      expect(item.sqlByDialect.oracle.trim().length).toBeGreaterThan(10);
      expect(item.sqlByDialect.sqlite.trim().length).toBeGreaterThan(10);
    }
    const lockHits = filterCheatSheet(CHEAT_SHEET_ITEMS, {
      category: "ops",
      query: "锁表",
      dialect: "mysql",
    });
    expect(lockHits.length).toBeGreaterThanOrEqual(1);
  });
});
