import type { Dialect } from "./dialect";

export type CheatCategory = "syntax" | "ops";

export interface CheatSheetItem {
  id: string;
  title: string;
  category: CheatCategory;
  tags: string[];
  summary: string;
  tip?: string;
  sqlByDialect: Record<Dialect, string>;
}

export const CHEAT_CATEGORIES: { value: "all" | CheatCategory; label: string }[] = [
  { value: "all", label: "全部" },
  { value: "syntax", label: "进阶语法" },
  { value: "ops", label: "运维急救" },
];

export const CHEAT_SHEET_ITEMS: CheatSheetItem[] = [
  {
    id: "virtual-table-reconcile",
    title: "虚拟表对账（免建临时表核对线上缺失/差异项）",
    category: "syntax",
    tags: ["虚拟表", "对账", "VALUES", "DUAL", "LEFT JOIN", "缺失排查"],
    summary: "把外部 Excel/接口给的一批单号直接构造成内存虚拟表，与业务表 LEFT JOIN 找出库里缺失或金额不一致的记录。",
    tip: "无需 CREATE TEMPORARY TABLE 写权限，只读账号即可直接对账。",
    sqlByDialect: {
      mysql: `WITH expected(order_no, expect_amt) AS (
  VALUES
    ROW('ORD-1001', 199.00),
    ROW('ORD-1002', 350.50),
    ROW('ORD-1003', 88.00)
)
SELECT
  e.order_no,
  e.expect_amt,
  o.total_amount AS actual_amt,
  CASE
    WHEN o.order_no IS NULL THEN '库内缺失'
    WHEN NOT (o.total_amount <=> e.expect_amt) THEN '金额不符'
    ELSE '一致'
  END AS diff_status
FROM expected e
LEFT JOIN t_order o ON o.order_no = e.order_no
WHERE o.order_no IS NULL OR NOT (o.total_amount <=> e.expect_amt);`,
      postgresql: `WITH expected(order_no, expect_amt) AS (
  VALUES
    ('ORD-1001', 199.00),
    ('ORD-1002', 350.50),
    ('ORD-1003', 88.00)
)
SELECT
  e.order_no,
  e.expect_amt,
  o.total_amount AS actual_amt,
  CASE
    WHEN o.order_no IS NULL THEN '库内缺失'
    WHEN o.total_amount IS DISTINCT FROM e.expect_amt THEN '金额不符'
    ELSE '一致'
  END AS diff_status
FROM expected e
LEFT JOIN t_order o ON o.order_no = e.order_no
WHERE o.order_no IS NULL OR o.total_amount IS DISTINCT FROM e.expect_amt;`,
      oracle: `WITH expected AS (
  SELECT 'ORD-1001' AS order_no, 199.00 AS expect_amt FROM DUAL
  UNION ALL
  SELECT 'ORD-1002' AS order_no, 350.50 AS expect_amt FROM DUAL
  UNION ALL
  SELECT 'ORD-1003' AS order_no, 88.00 AS expect_amt FROM DUAL
)
SELECT
  e.order_no,
  e.expect_amt,
  o.total_amount AS actual_amt,
  CASE
    WHEN o.order_no IS NULL THEN '库内缺失'
    WHEN DECODE(o.total_amount, e.expect_amt, 1, 0) = 0 THEN '金额不符'
    ELSE '一致'
  END AS diff_status
FROM expected e
LEFT JOIN t_order o ON o.order_no = e.order_no
WHERE o.order_no IS NULL OR DECODE(o.total_amount, e.expect_amt, 1, 0) = 0;`,
      sqlite: `WITH expected(order_no, expect_amt) AS (
  VALUES
    ('ORD-1001', 199.00),
    ('ORD-1002', 350.50),
    ('ORD-1003', 88.00)
)
SELECT
  e.order_no,
  e.expect_amt,
  o.total_amount AS actual_amt,
  CASE
    WHEN o.order_no IS NULL THEN '库内缺失'
    WHEN o.total_amount IS NOT e.expect_amt THEN '金额不符'
    ELSE '一致'
  END AS diff_status
FROM expected e
LEFT JOIN t_order o ON o.order_no = e.order_no
WHERE o.order_no IS NULL OR o.total_amount IS NOT e.expect_amt;`,
    },
  },
  {
    id: "null-safe-comparison",
    title: "NULL 安全相等与不等比较（<=> / IS DISTINCT FROM）",
    category: "syntax",
    tags: ["NULL", "<=>", "IS DISTINCT FROM", "DECODE", "LNNVL", "防漏行"],
    summary: "普通 `a <> b` 在任一侧为 NULL 时结果为 UNKNOWN 会把 NULL 行悄悄过滤掉！使用 NULL 安全比较符确保两侧都为 NULL 视为相等、单侧为 NULL 视为不等。",
    sqlByDialect: {
      mysql: `-- MySQL 专有太空船操作符 <=>：两侧均为 NULL 返回 1，单侧为 NULL 返回 0
SELECT *
FROM t_user
WHERE
  -- NULL 安全相等（等价于 a = b OR (a IS NULL AND b IS NULL)）
  dept_id <=> 10
  -- NULL 安全不等（把 NULL 值也安全找出来，不会像 status <> 'VIP' 那样漏掉 NULL 行！）
  AND NOT (level_code <=> 'VIP');`,
      postgresql: `-- PostgreSQL 标准语法：IS NOT DISTINCT FROM（相等）/ IS DISTINCT FROM（不等）
SELECT *
FROM t_user
WHERE
  dept_id IS NOT DISTINCT FROM 10
  AND level_code IS DISTINCT FROM 'VIP';`,
      oracle: `-- Oracle：DECODE 默认将两个 NULL 视为相等；或用 LNNVL(条件) 捕获条件为 FALSE 或 UNKNOWN 的行
SELECT *
FROM t_user
WHERE
  DECODE(dept_id, 10, 1, 0) = 1
  -- LNNVL(level_code = 'VIP') 等价于 level_code <> 'VIP' OR level_code IS NULL
  AND LNNVL(level_code = 'VIP');`,
      sqlite: `-- SQLite：IS 与 IS NOT 天然支持任意表达式之间的 NULL 安全比较
SELECT *
FROM t_user
WHERE
  dept_id IS 10
  AND level_code IS NOT 'VIP';`,
    },
  },
  {
    id: "recursive-cte-date-series",
    title: "递归 CTE 补全连续日期序列（折线图/日报表零值补齐）",
    category: "syntax",
    tags: ["WITH RECURSIVE", "递归CTE", "连续日期", "generate_series", "CONNECT BY", "补0"],
    summary: "某天没有订单时 GROUP BY 会缺行导致前端图表断轴。先生成连续日历序列再 LEFT JOIN 聚合结果并用 COALESCE 补 0。",
    sqlByDialect: {
      mysql: `WITH RECURSIVE date_seq(dt) AS (
  SELECT DATE('2026-12-01')
  UNION ALL
  SELECT DATE_ADD(dt, INTERVAL 1 DAY)
  FROM date_seq
  WHERE dt < DATE('2026-12-14')
)
SELECT
  d.dt,
  COALESCE(COUNT(o.id), 0) AS order_cnt,
  COALESCE(SUM(o.pay_amount), 0) AS total_amt
FROM date_seq d
LEFT JOIN t_order o
  ON o.created_at >= d.dt
 AND o.created_at < DATE_ADD(d.dt, INTERVAL 1 DAY)
GROUP BY d.dt
ORDER BY d.dt;`,
      postgresql: `-- PostgreSQL 原生支持 generate_series（也可使用 WITH RECURSIVE）
WITH date_seq AS (
  SELECT gs::date AS dt
  FROM generate_series('2026-12-01'::date, '2026-12-14'::date, INTERVAL '1 day') AS gs
)
SELECT
  d.dt,
  COUNT(o.id) AS order_cnt,
  COALESCE(SUM(o.pay_amount), 0) AS total_amt
FROM date_seq d
LEFT JOIN t_order o
  ON o.created_at >= d.dt
 AND o.created_at < d.dt + INTERVAL '1 day'
GROUP BY d.dt
ORDER BY d.dt;`,
      oracle: `-- Oracle 经典 CONNECT BY LEVEL 生成连续日期（或使用递归 CTE）
WITH date_seq AS (
  SELECT DATE '2026-12-01' + LEVEL - 1 AS dt
  FROM DUAL
  CONNECT BY LEVEL <= (DATE '2026-12-14' - DATE '2026-12-01' + 1)
)
SELECT
  TO_CHAR(d.dt, 'YYYY-MM-DD') AS dt,
  COUNT(o.id) AS order_cnt,
  NVL(SUM(o.pay_amount), 0) AS total_amt
FROM date_seq d
LEFT JOIN t_order o
  ON o.created_at >= d.dt
 AND o.created_at < d.dt + 1
GROUP BY d.dt
ORDER BY d.dt;`,
      sqlite: `WITH RECURSIVE date_seq(dt) AS (
  VALUES ('2026-12-01')
  UNION ALL
  SELECT date(dt, '+1 day')
  FROM date_seq
  WHERE dt < '2026-12-14'
)
SELECT
  d.dt,
  COUNT(o.id) AS order_cnt,
  COALESCE(SUM(o.pay_amount), 0) AS total_amt
FROM date_seq d
LEFT JOIN t_order o
  ON date(o.created_at) = d.dt
GROUP BY d.dt
ORDER BY d.dt;`,
    },
  },
  {
    id: "conditional-aggregation",
    title: "条件聚合（FILTER / CASE 单次扫表输出多状态指标）",
    category: "syntax",
    tags: ["FILTER", "CASE WHEN", "条件聚合", "透视表", "报表统计"],
    summary: "一次全表/索引扫描同时计算总单量、已支付单量、退款金额与支付转化率，避免多次子查询反复扫表。",
    sqlByDialect: {
      mysql: `SELECT
  DATE(created_at) AS biz_date,
  COUNT(*) AS total_orders,
  SUM(CASE WHEN status = 'PAID' THEN 1 ELSE 0 END) AS paid_orders,
  SUM(CASE WHEN status = 'PAID' THEN pay_amount ELSE 0 END) AS paid_gmv,
  ROUND(
    100.0 * SUM(CASE WHEN status = 'PAID' THEN 1 ELSE 0 END) / NULLIF(COUNT(*), 0),
    2
  ) AS paid_rate_pct
FROM t_order
GROUP BY DATE(created_at)
ORDER BY biz_date DESC;`,
      postgresql: `-- PostgreSQL 原生支持 SQL:2003 FILTER (WHERE ...)，比 CASE WHEN 更直观清晰
SELECT
  created_at::date AS biz_date,
  COUNT(*) AS total_orders,
  COUNT(*) FILTER (WHERE status = 'PAID') AS paid_orders,
  COALESCE(SUM(pay_amount) FILTER (WHERE status = 'PAID'), 0) AS paid_gmv,
  ROUND(
    100.0 * (COUNT(*) FILTER (WHERE status = 'PAID')) / NULLIF(COUNT(*), 0),
    2
  ) AS paid_rate_pct
FROM t_order
GROUP BY created_at::date
ORDER BY biz_date DESC;`,
      oracle: `SELECT
  TRUNC(created_at) AS biz_date,
  COUNT(*) AS total_orders,
  COUNT(CASE WHEN status = 'PAID' THEN 1 END) AS paid_orders,
  NVL(SUM(CASE WHEN status = 'PAID' THEN pay_amount END), 0) AS paid_gmv,
  ROUND(
    100 * COUNT(CASE WHEN status = 'PAID' THEN 1 END) / NULLIF(COUNT(*), 0),
    2
  ) AS paid_rate_pct
FROM t_order
GROUP BY TRUNC(created_at)
ORDER BY biz_date DESC;`,
      sqlite: `-- SQLite 3.30+ 原生支持聚合函数 FILTER (WHERE ...) 子句
SELECT
  date(created_at) AS biz_date,
  COUNT(*) AS total_orders,
  COUNT(*) FILTER (WHERE status = 'PAID') AS paid_orders,
  COALESCE(SUM(pay_amount) FILTER (WHERE status = 'PAID'), 0) AS paid_gmv,
  ROUND(
    100.0 * (COUNT(*) FILTER (WHERE status = 'PAID')) / NULLIF(COUNT(*), 0),
    2
  ) AS paid_rate_pct
FROM t_order
GROUP BY date(created_at)
ORDER BY biz_date DESC;`,
    },
  },
  {
    id: "window-functions-topn-lag",
    title: "窗口函数：分组取最新一条（ROW_NUMBER）与前后环比（LAG / LEAD）",
    category: "syntax",
    tags: ["窗口函数", "ROW_NUMBER", "LAG", "LEAD", "OVER", "PARTITION BY", "TopN", "去重取最新"],
    summary: "彻底告别低效易错的自连接！用 ROW_NUMBER 按用户分组取最新一笔流水，并用 LAG / LEAD 获取上一笔/下一笔做差值分析。",
    sqlByDialect: {
      mysql: `WITH ranked AS (
  SELECT
    id,
    user_id,
    pay_amount,
    created_at,
    ROW_NUMBER() OVER (PARTITION BY user_id ORDER BY created_at DESC, id DESC) AS rn,
    LAG(pay_amount, 1, 0) OVER (PARTITION BY user_id ORDER BY created_at ASC, id ASC) AS prev_amt,
    LEAD(pay_amount, 1) OVER (PARTITION BY user_id ORDER BY created_at ASC, id ASC) AS next_amt
  FROM t_order
)
SELECT
  id, user_id, pay_amount, prev_amt,
  (pay_amount - prev_amt) AS diff_from_prev,
  next_amt, created_at
FROM ranked
WHERE rn = 1;`,
      postgresql: `WITH ranked AS (
  SELECT
    id,
    user_id,
    pay_amount,
    created_at,
    ROW_NUMBER() OVER (PARTITION BY user_id ORDER BY created_at DESC, id DESC) AS rn,
    LAG(pay_amount, 1, 0) OVER (PARTITION BY user_id ORDER BY created_at ASC, id ASC) AS prev_amt,
    LEAD(pay_amount, 1) OVER (PARTITION BY user_id ORDER BY created_at ASC, id ASC) AS next_amt
  FROM t_order
)
SELECT
  id, user_id, pay_amount, prev_amt,
  (pay_amount - prev_amt) AS diff_from_prev,
  next_amt, created_at
FROM ranked
WHERE rn = 1;`,
      oracle: `WITH ranked AS (
  SELECT
    id,
    user_id,
    pay_amount,
    created_at,
    ROW_NUMBER() OVER (PARTITION BY user_id ORDER BY created_at DESC, id DESC) AS rn,
    LAG(pay_amount, 1, 0) OVER (PARTITION BY user_id ORDER BY created_at ASC, id ASC) AS prev_amt,
    LEAD(pay_amount, 1) OVER (PARTITION BY user_id ORDER BY created_at ASC, id ASC) AS next_amt
  FROM t_order
)
SELECT
  id, user_id, pay_amount, prev_amt,
  (pay_amount - prev_amt) AS diff_from_prev,
  next_amt, created_at
FROM ranked
WHERE rn = 1;`,
      sqlite: `WITH ranked AS (
  SELECT
    id,
    user_id,
    pay_amount,
    created_at,
    ROW_NUMBER() OVER (PARTITION BY user_id ORDER BY created_at DESC, id DESC) AS rn,
    LAG(pay_amount, 1, 0) OVER (PARTITION BY user_id ORDER BY created_at ASC, id ASC) AS prev_amt,
    LEAD(pay_amount, 1) OVER (PARTITION BY user_id ORDER BY created_at ASC, id ASC) AS next_amt
  FROM t_order
)
SELECT
  id, user_id, pay_amount, prev_amt,
  (pay_amount - prev_amt) AS diff_from_prev,
  next_amt, created_at
FROM ranked
WHERE rn = 1;`,
    },
  },
  {
    id: "string-aggregation",
    title: "分组字符串拼接（GROUP_CONCAT / STRING_AGG / LISTAGG）",
    category: "syntax",
    tags: ["GROUP_CONCAT", "STRING_AGG", "LISTAGG", "行转列拼接", "标签合并"],
    summary: "将一对多子表的多行字段（如用户的多个角色名、订单的多个 SKU）按指定排序与分隔符拼成单个字符串。",
    tip: "MySQL 注意 group_concat_max_len 默认仅 1024 字节，长列表前先 SET SESSION group_concat_max_len = 1048576;",
    sqlByDialect: {
      mysql: `-- 若拼接结果可能超过 1024 字节，建议先调大会话上限：
-- SET SESSION group_concat_max_len = 1048576;
SELECT
  user_id,
  GROUP_CONCAT(DISTINCT role_code ORDER BY role_code ASC SEPARATOR ', ') AS roles
FROM t_user_role
GROUP BY user_id;`,
      postgresql: `SELECT
  user_id,
  STRING_AGG(DISTINCT role_code, ', ' ORDER BY role_code ASC) AS roles
FROM t_user_role
GROUP BY user_id;`,
      oracle: `-- Oracle 19c+ 支持 LISTAGG(DISTINCT ...) 以及超 4000 字节防报错 ON OVERFLOW TRUNCATE
SELECT
  user_id,
  LISTAGG(DISTINCT role_code, ', ' ON OVERFLOW TRUNCATE '...')
    WITHIN GROUP (ORDER BY role_code ASC) AS roles
FROM t_user_role
GROUP BY user_id;`,
      sqlite: `-- SQLite：带 ORDER BY 建议先在子查询排好序，再在外部做 GROUP_CONCAT
SELECT
  user_id,
  GROUP_CONCAT(role_code, ', ') AS roles
FROM (
  SELECT DISTINCT user_id, role_code
  FROM t_user_role
  ORDER BY user_id, role_code ASC
)
GROUP BY user_id;`,
    },
  },
  {
    id: "json-array-unnest",
    title: "JSON 数组展开为关系表行（JSON_TABLE / jsonb_array_elements / json_each）",
    category: "syntax",
    tags: ["JSON", "JSON_TABLE", "jsonb_array_elements", "json_each", "数组展开"],
    summary: "将字段中存储的 JSON 对象数组（如 `[{\"sku\":\"A1\",\"qty\":2}]`）原地拆平为多行多列参与 JOIN 与聚合统计。",
    sqlByDialect: {
      mysql: `-- MySQL 8.0+ 标准 JSON_TABLE
SELECT
  o.id AS order_id,
  jt.row_ord,
  jt.sku_code,
  jt.qty
FROM t_order o
CROSS JOIN JSON_TABLE(
  o.items_json,
  '$[*]' COLUMNS (
    row_ord FOR ORDINALITY,
    sku_code VARCHAR(64) PATH '$.sku',
    qty INT PATH '$.qty' DEFAULT '0' ON EMPTY
  )
) AS jt;`,
      postgresql: `-- PostgreSQL LATERAL + jsonb_array_elements（或 jsonb_to_recordset）
SELECT
  o.id AS order_id,
  elem.ord AS row_ord,
  elem.item ->> 'sku' AS sku_code,
  COALESCE((elem.item ->> 'qty')::int, 0) AS qty
FROM t_order o
CROSS JOIN LATERAL jsonb_array_elements(o.items_json::jsonb) WITH ORDINALITY AS elem(item, ord);`,
      oracle: `-- Oracle 12cR2+ / 19c+ JSON_TABLE
SELECT
  o.id AS order_id,
  jt.row_ord,
  jt.sku_code,
  jt.qty
FROM t_order o
CROSS JOIN JSON_TABLE(
  o.items_json,
  '$[*]' COLUMNS (
    row_ord FOR ORDINALITY,
    sku_code VARCHAR2(64) PATH '$.sku',
    qty NUMBER PATH '$.qty'
  )
) jt;`,
      sqlite: `-- SQLite JSON1 扩展（内置启用）：json_each + json_extract / ->>
SELECT
  o.id AS order_id,
  je.key + 1 AS row_ord,
  json_extract(je.value, '$.sku') AS sku_code,
  CAST(COALESCE(json_extract(je.value, '$.qty'), 0) AS INTEGER) AS qty
FROM t_order o,
json_each(o.items_json) AS je;`,
    },
  },
  {
    id: "upsert-conflict-update",
    title: "幂等写入 UPSERT（唯一键冲突则更新，否则插入）",
    category: "syntax",
    tags: ["UPSERT", "ON DUPLICATE KEY", "ON CONFLICT", "MERGE INTO", "幂等"],
    summary: "并发同步或重试任务中，一条原子 SQL 实现“不存在即插入、已存在即增量更新指定字段”。",
    sqlByDialect: {
      mysql: `-- MySQL 8.0.20+ 推荐使用行别名 AS new 替代已弃用的 VALUES(col)
INSERT INTO t_daily_stat (stat_date, app_id, pv, updated_at)
VALUES ('2026-12-08', 'pocket', 1, NOW()) AS new
ON DUPLICATE KEY UPDATE
  pv = t_daily_stat.pv + new.pv,
  updated_at = new.updated_at;`,
      postgresql: `INSERT INTO t_daily_stat (stat_date, app_id, pv, updated_at)
VALUES ('2026-12-08', 'pocket', 1, NOW())
ON CONFLICT (stat_date, app_id) DO UPDATE SET
  pv = t_daily_stat.pv + EXCLUDED.pv,
  updated_at = EXCLUDED.updated_at;`,
      oracle: `MERGE INTO t_daily_stat dst
USING (
  SELECT DATE '2026-12-08' AS stat_date, 'pocket' AS app_id, 1 AS pv FROM DUAL
) src
ON (dst.stat_date = src.stat_date AND dst.app_id = src.app_id)
WHEN MATCHED THEN
  UPDATE SET dst.pv = dst.pv + src.pv, dst.updated_at = SYSTIMESTAMP
WHEN NOT MATCHED THEN
  INSERT (stat_date, app_id, pv, updated_at)
  VALUES (src.stat_date, src.app_id, src.pv, SYSTIMESTAMP);`,
      sqlite: `INSERT INTO t_daily_stat (stat_date, app_id, pv, updated_at)
VALUES ('2026-12-08', 'pocket', 1, datetime('now'))
ON CONFLICT (stat_date, app_id) DO UPDATE SET
  pv = t_daily_stat.pv + excluded.pv,
  updated_at = excluded.updated_at;`,
    },
  },
  {
    id: "ops-lock-blocking",
    title: "运维急救：查锁表、行锁等待与阻塞源头（Blocking Session）",
    category: "ops",
    tags: ["锁表", "死锁", "阻塞", "KILL", "data_lock_waits", "pg_locks", "v$locked_object"],
    summary: "线上接口卡死或报 Lock wait timeout 时，快速定位“谁被卡住”以及“罪魁祸首源头会话 PID/SID 与正在执行的 SQL”。",
    sqlByDialect: {
      mysql: `-- MySQL 8.0+ 查询当前锁等待链路（含阻塞源线程连接 ID，可 KILL blocking_pid）
SELECT
  r.trx_id AS waiting_trx_id,
  r.trx_mysql_thread_id AS waiting_pid,
  r.trx_query AS waiting_sql,
  b.trx_id AS blocking_trx_id,
  b.trx_mysql_thread_id AS blocking_pid,
  b.trx_query AS blocking_current_sql,
  p.HOST AS blocking_host,
  p.TIME AS blocking_idle_sec,
  CONCAT('KILL ', b.trx_mysql_thread_id, ';') AS kill_cmd
FROM performance_schema.data_lock_waits w
JOIN information_schema.innodb_trx b ON b.trx_id = w.BLOCKING_ENGINE_TRANSACTION_ID
JOIN information_schema.innodb_trx r ON r.trx_id = w.REQUESTING_ENGINE_TRANSACTION_ID
LEFT JOIN information_schema.PROCESSLIST p ON p.ID = b.trx_mysql_thread_id;`,
      postgresql: `-- PostgreSQL 9.6+ 使用 pg_blocking_pids 直接揪出阻塞源进程
SELECT
  blocked.pid AS waiting_pid,
  blocked.usename AS waiting_user,
  NOW() - blocked.query_start AS waiting_duration,
  blocked.query AS waiting_sql,
  blocker.pid AS blocking_pid,
  blocker.state AS blocking_state,
  NOW() - blocker.xact_start AS blocker_tx_age,
  blocker.query AS blocking_last_sql,
  FORMAT('SELECT pg_terminate_backend(%s);', blocker.pid) AS kill_cmd
FROM pg_stat_activity blocked
JOIN LATERAL unnest(pg_blocking_pids(blocked.pid)) AS b_pid ON TRUE
JOIN pg_stat_activity blocker ON blocker.pid = b_pid
ORDER BY waiting_duration DESC;`,
      oracle: `-- Oracle 查询被锁对象与阻塞会话链路（含一键杀会话命令）
SELECT
  w.sid AS waiting_sid,
  w.event AS wait_event,
  w.seconds_in_wait,
  b.sid AS blocking_sid,
  b.serial# AS blocking_serial,
  b.username AS blocking_user,
  b.machine AS blocking_host,
  o.object_name AS locked_table,
  'ALTER SYSTEM KILL SESSION ''' || b.sid || ',' || b.serial# || ''' IMMEDIATE;' AS kill_cmd
FROM v$session w
JOIN v$session b ON b.sid = w.blocking_session
LEFT JOIN v$locked_object lo ON lo.session_id = b.sid
LEFT JOIN dba_objects o ON o.object_id = lo.object_id
WHERE w.blocking_session IS NOT NULL
ORDER BY w.seconds_in_wait DESC;`,
      sqlite: `-- SQLite 为单写多读文件级/WAL 锁，排查与缓解 database is locked：
-- 1. 查看当前日志模式（生产并发读写务必开启 WAL）：
PRAGMA journal_mode;
-- 2. 开启 WAL 模式并设置锁等待重试超时（毫秒）：
PRAGMA journal_mode = WAL;
PRAGMA busy_timeout = 5000;
-- 3. 非阻塞检查 WAL 帧积压与 Checkpoint 状态（busy > 0 表示存在未关闭的读写句柄）：
PRAGMA wal_checkpoint(PASSIVE);`,
    },
  },
  {
    id: "ops-slow-active-queries",
    title: "运维急救：查当前正在执行的慢 SQL 与历史耗时 Top SQL",
    category: "ops",
    tags: ["慢查询", "活跃会话", "CPU飙高", "PROCESSLIST", "pg_stat_statements", "v$sql"],
    summary: "数据库 CPU 飙满或连接池耗尽时，第一时间列出按执行耗时倒序的当前活跃查询与高频慢 SQL 指纹。",
    sqlByDialect: {
      mysql: `-- 1) 当前正在运行超过 3 秒的活跃 SQL
SELECT ID, USER, HOST, DB, COMMAND, TIME AS exec_sec, STATE, INFO AS sql_text
FROM information_schema.PROCESSLIST
WHERE COMMAND <> 'Sleep' AND TIME >= 3
ORDER BY TIME DESC;

-- 2) 历史累计/平均耗时 Top 15 SQL 指纹（performance_schema）
SELECT
  SCHEMA_NAME,
  COUNT_STAR AS exec_count,
  ROUND(SUM_TIMER_WAIT / 1e12, 2) AS total_sec,
  ROUND(AVG_TIMER_WAIT / 1e9, 2) AS avg_ms,
  SUM_ROWS_EXAMINED AS rows_examined,
  DIGEST_TEXT
FROM performance_schema.events_statements_summary_by_digest
WHERE SCHEMA_NAME IS NOT NULL
ORDER BY SUM_TIMER_WAIT DESC
LIMIT 15;`,
      postgresql: `-- 1) 当前运行超过 3 秒的活跃查询
SELECT
  pid,
  usename,
  client_addr,
  state,
  wait_event_type,
  wait_event,
  NOW() - query_start AS duration,
  query
FROM pg_stat_activity
WHERE state = 'active'
  AND pid <> pg_backend_pid()
  AND NOW() - query_start > INTERVAL '3 seconds'
ORDER BY duration DESC;

-- 2) 历史平均耗时最高 Top 15（需已启用 pg_stat_statements 扩展）
SELECT
  calls,
  ROUND(total_exec_time::numeric, 2) AS total_ms,
  ROUND(mean_exec_time::numeric, 2) AS avg_ms,
  rows,
  query
FROM pg_stat_statements
ORDER BY total_exec_time DESC
LIMIT 15;`,
      oracle: `-- 1) 当前活跃会话正在执行的 SQL 与已耗时
SELECT
  s.sid,
  s.serial#,
  s.username,
  s.status,
  s.last_call_et AS active_sec,
  s.event,
  q.sql_id,
  q.sql_text
FROM v$session s
JOIN v$sql q ON q.sql_id = s.sql_id AND q.child_number = s.sql_child_number
WHERE s.type = 'USER' AND s.status = 'ACTIVE'
ORDER BY s.last_call_et DESC;

-- 2) 共享池累计耗时 Top 15 慢 SQL
SELECT *
FROM (
  SELECT
    sql_id,
    executions,
    ROUND(elapsed_time / 1e6, 2) AS total_sec,
    ROUND(elapsed_time / DECODE(executions, 0, 1, executions) / 1e3, 2) AS avg_ms,
    buffer_gets,
    SUBSTR(sql_text, 1, 200) AS sql_snippet
  FROM v$sql
  ORDER BY elapsed_time DESC
)
WHERE ROWNUM <= 15;`,
      sqlite: `-- SQLite 无服务端会话池；定位慢 SQL 请使用 EXPLAIN QUERY PLAN 检查是否全表扫描（SCAN vs SEARCH USING INDEX）：
EXPLAIN QUERY PLAN
SELECT *
FROM t_order
WHERE tenant_id = 1001 AND status = 'PAID'
ORDER BY created_at DESC
LIMIT 20;

-- 更新统计信息辅助 SQLite 查询优化器选对索引：
ANALYZE;`,
    },
  },
  {
    id: "ops-table-space-size",
    title: "运维急救：查表空间、单表数据量与索引磁盘占用排行",
    category: "ops",
    tags: ["表空间", "磁盘满", "表大小", "索引大小", "碎片率", "pg_total_relation_size", "dba_segments"],
    summary: "磁盘告警时按总空间占用倒序查看最大的前 20 张表，同时区分数据体积、索引体积与可回收碎片空间。",
    sqlByDialect: {
      mysql: `SELECT
  TABLE_SCHEMA AS db_name,
  TABLE_NAME AS table_name,
  TABLE_ROWS AS est_rows,
  ROUND((DATA_LENGTH + INDEX_LENGTH) / 1024 / 1024, 2) AS total_mb,
  ROUND(DATA_LENGTH / 1024 / 1024, 2) AS data_mb,
  ROUND(INDEX_LENGTH / 1024 / 1024, 2) AS index_mb,
  ROUND(DATA_FREE / 1024 / 1024, 2) AS free_frag_mb
FROM information_schema.TABLES
WHERE TABLE_SCHEMA NOT IN ('information_schema', 'performance_schema', 'mysql', 'sys')
ORDER BY (DATA_LENGTH + INDEX_LENGTH) DESC
LIMIT 20;`,
      postgresql: `SELECT
  n.nspname AS schema_name,
  c.relname AS table_name,
  c.reltuples::bigint AS est_rows,
  pg_size_pretty(pg_total_relation_size(c.oid)) AS total_size,
  pg_size_pretty(pg_table_size(c.oid)) AS data_size,
  pg_size_pretty(pg_indexes_size(c.oid)) AS index_size
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p')
  AND n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
ORDER BY pg_total_relation_size(c.oid) DESC
LIMIT 20;`,
      oracle: `-- 1) 当前用户下占用空间最大的前 20 个段（表 / 索引 / LOB）
SELECT *
FROM (
  SELECT
    segment_name,
    segment_type,
    tablespace_name,
    ROUND(bytes / 1024 / 1024, 2) AS size_mb
  FROM user_segments
  ORDER BY bytes DESC
)
WHERE ROWNUM <= 20;

-- 2) 表空间整体使用率检查（需 DBA 权限）
SELECT
  df.tablespace_name,
  ROUND(df.total_mb, 2) AS total_mb,
  ROUND(df.total_mb - NVL(fs.free_mb, 0), 2) AS used_mb,
  ROUND((df.total_mb - NVL(fs.free_mb, 0)) * 100 / df.total_mb, 2) AS used_pct
FROM (SELECT tablespace_name, SUM(bytes) / 1048576 AS total_mb FROM dba_data_files GROUP BY tablespace_name) df
LEFT JOIN (SELECT tablespace_name, SUM(bytes) / 1048576 AS free_mb FROM dba_free_space GROUP BY tablespace_name) fs
  ON fs.tablespace_name = df.tablespace_name
ORDER BY used_pct DESC;`,
      sqlite: `-- 1) 数据库总页数、空闲页与物理大小（MB）
SELECT
  ROUND(page_count * page_size / 1048576.0, 2) AS total_mb,
  ROUND(freelist_count * page_size / 1048576.0, 2) AS free_frag_mb
FROM pragma_page_count(), pragma_page_size(), pragma_freelist_count();

-- 2) 按表与索引统计各自占用空间（需编译启用 SQLITE_ENABLE_DBSTAT_VTAB，主流发行版默认内置）
SELECT
  name,
  ROUND(SUM(pgsize) / 1048576.0, 2) AS size_mb,
  COUNT(*) AS pages
FROM dbstat
GROUP BY name
ORDER BY SUM(pgsize) DESC
LIMIT 20;`,
    },
  },
  {
    id: "ops-long-transactions",
    title: "运维急救：查长事务与未提交悬挂事务（防 Undo/MVCC 膨胀）",
    category: "ops",
    tags: ["长事务", "未提交", "innodb_trx", "idle in transaction", "v$transaction", "MVCC膨胀"],
    summary: "应用代码漏提交事务（比如在事务内调慢 RPC）会导致连接悬挂、MVCC 旧版本无法回收及元数据锁（MDL）雪崩。",
    sqlByDialect: {
      mysql: `SELECT
  t.trx_id,
  t.trx_state,
  t.trx_started,
  TIMESTAMPDIFF(SECOND, t.trx_started, NOW()) AS duration_sec,
  t.trx_mysql_thread_id AS thread_id,
  t.trx_rows_locked,
  t.trx_rows_modified,
  p.USER,
  p.HOST,
  p.COMMAND,
  COALESCE(t.trx_query, p.INFO) AS current_sql
FROM information_schema.innodb_trx t
LEFT JOIN information_schema.PROCESSLIST p ON p.ID = t.trx_mysql_thread_id
ORDER BY t.trx_started ASC;`,
      postgresql: `-- 重点关注 state = 'idle in transaction'（已开启事务却闲置未提交，极易阻塞 VACUUM 与 DDL）
SELECT
  pid,
  usename,
  application_name,
  client_addr,
  state,
  xact_start,
  NOW() - xact_start AS tx_age,
  NOW() - state_change AS state_idle_age,
  query AS last_sql
FROM pg_stat_activity
WHERE xact_start IS NOT NULL
  AND pid <> pg_backend_pid()
  AND NOW() - xact_start > INTERVAL '10 seconds'
ORDER BY xact_start ASC;`,
      oracle: `SELECT
  s.sid,
  s.serial#,
  s.username,
  s.machine,
  s.program,
  s.status AS session_status,
  t.start_time AS tx_start_time,
  ROUND((SYSDATE - TO_DATE(t.start_time, 'MM/DD/YY HH24:MI:SS')) * 86400) AS tx_age_sec,
  t.used_ublk AS undo_blocks,
  t.used_urec AS undo_records,
  q.sql_text AS current_or_prev_sql
FROM v$transaction t
JOIN v$session s ON s.taddr = t.addr
LEFT JOIN v$sql q ON q.sql_id = COALESCE(s.sql_id, s.prev_sql_id) AND q.child_number = 0
ORDER BY tx_age_sec DESC;`,
      sqlite: `-- SQLite 检查是否存在长期未归并的 WAL 事务日志，并在无活跃读事务时截断回收 WAL 文件：
PRAGMA wal_checkpoint(TRUNCATE);

-- 检查数据库完整性（异常断电或进程崩溃后快速自检）：
PRAGMA quick_check;`,
    },
  },
];

export function filterCheatSheet(
  items: CheatSheetItem[],
  opts: { category: "all" | CheatCategory; query: string; dialect: Dialect },
): CheatSheetItem[] {
  const q = opts.query.trim().toLowerCase();
  return items.filter((it) => {
    if (opts.category !== "all" && it.category !== opts.category) return false;
    if (!q) return true;
    const sql = it.sqlByDialect[opts.dialect] ?? "";
    return (
      it.title.toLowerCase().includes(q) ||
      it.summary.toLowerCase().includes(q) ||
      (it.tip ?? "").toLowerCase().includes(q) ||
      it.tags.some((t) => t.toLowerCase().includes(q)) ||
      sql.toLowerCase().includes(q)
    );
  });
}
