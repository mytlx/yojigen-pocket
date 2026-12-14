import type { Dialect } from "./dialect";

export interface SqlVariableDef {
  name: string;
  defaultValue: string;
}

export interface SqlFavorite {
  id: string;
  title: string;
  category: string;
  tags: string[];
  dialect: Dialect | "all";
  sql: string;
  values: Record<string, string>;
  pinned?: boolean;
  updatedAt: number;
}

/**
 * 提取 SQL 模板中的 {{变量名}} 或 {{变量名:默认值}} 占位符（按首次出现顺序去重）。
 */
export function extractSqlVariables(sql: string): SqlVariableDef[] {
  const vars: SqlVariableDef[] = [];
  const seen = new Set<string>();
  const re = /\{\{\s*([^{}:]+?)(?:\s*:\s*([^{}]*?))?\s*\}\}/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(sql)) !== null) {
    const name = m[1]!.trim();
    if (!name || seen.has(name)) continue;
    seen.add(name);
    vars.push({
      name,
      defaultValue: (m[2] ?? "").trim(),
    });
  }
  return vars;
}

/**
 * 实时将变量表单值代入 SQL 模板：
 * - 优先使用用户当前填写的值
 * - 未填写但模板定义了 `{{变量:默认值}}` 时使用默认值
 * - 均为空时保留 `{{变量名}}` 以便直观看到未填项
 */
export function renderFavoriteSql(
  sql: string,
  values: Record<string, string>,
): string {
  return sql.replace(
    /\{\{\s*([^{}:]+?)(?:\s*:\s*([^{}]*?))?\s*\}\}/g,
    (_, rawName: string, rawDef?: string) => {
      const name = rawName.trim();
      const userVal = values[name];
      if (userVal !== undefined && userVal !== "") {
        return userVal;
      }
      const defVal = (rawDef ?? "").trim();
      if (defVal !== "") {
        return defVal;
      }
      return `{{${name}}}`;
    },
  );
}

export function createFavoriteId(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  return `fav-${Date.now()}-${Math.random().toString(36).slice(2, 9)}`;
}

export const DEFAULT_FAVORITES: SqlFavorite[] = [
  {
    id: "seed-order-audit",
    title: "按时间窗口与状态检索业务单据",
    category: "日常排查",
    tags: ["订单", "时间范围", "分页"],
    dialect: "all",
    pinned: true,
    updatedAt: 1733625600000,
    values: {
      table_name: "t_order",
      tenant_id: "1001",
      status: "'PAID', 'SHIPPED'",
      start_time: "2026-12-01 00:00:00",
      end_time: "2026-12-31 23:59:59",
      limit: "100",
    },
    sql: `SELECT *
FROM {{table_name:t_order}}
WHERE tenant_id = {{tenant_id:1001}}
  AND status IN ({{status:'PAID', 'SHIPPED'}})
  AND created_at >= '{{start_time:2026-12-01 00:00:00}}'
  AND created_at <= '{{end_time:2026-12-31 23:59:59}}'
ORDER BY created_at DESC
LIMIT {{limit:100}};`,
  },
  {
    id: "seed-safe-fix-backup",
    title: "生产数据订正前快照备份 + 影响行数校验",
    category: "数据订正",
    tags: ["备份", "安全变更", "运维"],
    dialect: "all",
    pinned: true,
    updatedAt: 1733625500000,
    values: {
      backup_table: "bak_order_fix_20261208",
      target_table: "t_order",
      where_clause: "order_no IN ('ORD20261208001')",
      target_col: "status",
      new_val: "'COMPLETED'",
    },
    sql: `-- Step 1: 备份待变更目标行
CREATE TABLE {{backup_table:bak_order_fix_20261208}} AS
SELECT *
FROM {{target_table:t_order}}
WHERE {{where_clause}};

-- Step 2: 核对影响行数无误后执行订正
UPDATE {{target_table:t_order}}
SET {{target_col:status}} = {{new_val:'COMPLETED'}}
WHERE {{where_clause}};`,
  },
  {
    id: "seed-duplicate-check",
    title: "唯一键建索引前：排查重复脏数据明细",
    category: "数据核对",
    tags: ["去重", "脏数据", "GROUP BY"],
    dialect: "all",
    pinned: false,
    updatedAt: 1733625400000,
    values: {
      table_name: "t_user_account",
      biz_key: "mobile",
      min_count: "2",
    },
    sql: `SELECT
  {{biz_key:mobile}},
  COUNT(*) AS dup_cnt,
  MIN(id) AS keep_min_id,
  MAX(id) AS latest_id
FROM {{table_name:t_user_account}}
GROUP BY {{biz_key:mobile}}
HAVING COUNT(*) >= {{min_count:2}}
ORDER BY dup_cnt DESC;`,
  },
  {
    id: "seed-keyset-pagination",
    title: "大表游标深分页（避免大 OFFSET 扫表）",
    category: "性能优化",
    tags: ["深分页", "游标", "索引"],
    dialect: "mysql",
    pinned: false,
    updatedAt: 1733625300000,
    values: {
      table_name: "t_event_log",
      last_id: "5000000",
      page_size: "500",
    },
    sql: `SELECT id, biz_type, payload, created_at
FROM {{table_name:t_event_log}}
WHERE id > {{last_id:5000000}}
ORDER BY id ASC
LIMIT {{page_size:500}};`,
  },
];
