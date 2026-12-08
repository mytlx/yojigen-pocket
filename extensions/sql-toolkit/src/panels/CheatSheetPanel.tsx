import { useMemo, useState } from "preact/hooks";
import { BookmarkPlus, Columns2, Search } from "lucide-preact";
import { Btn, CopyBtn, Empty, Seg } from "../../../../src/features/ui";
import {
  CHEAT_CATEGORIES,
  CHEAT_SHEET_ITEMS,
  filterCheatSheet,
  type CheatCategory,
} from "../core/cheatsheet";
import { DIALECTS, getDialectMeta, highlightSQL, type Dialect } from "../core/dialect";
import type { ToolkitCtx } from "../host";

const QUICK_TAGS = [
  "虚拟表",
  "NULL",
  "递归CTE",
  "FILTER",
  "窗口函数",
  "字符串拼接",
  "JSON",
  "UPSERT",
  "锁表",
  "慢查询",
  "表空间",
  "长事务",
];

export function CheatSheetPanel({
  dialect,
  onSaveFavorite,
  ctx,
}: {
  dialect: Dialect;
  onSaveFavorite: (title: string, sql: string, dialect: Dialect) => void;
  ctx: ToolkitCtx;
}) {
  const [category, setCategory] = useState<"all" | CheatCategory>("all");
  const [query, setQuery] = useState("");
  const [compareAll, setCompareAll] = useState(false);

  const items = useMemo(
    () => filterCheatSheet(CHEAT_SHEET_ITEMS, { category, query, dialect }),
    [category, query, dialect],
  );

  const activeMeta = getDialectMeta(dialect);

  return (
    <div class="sq-panel">
      <div class="sq-bar">
        <Seg<"all" | CheatCategory>
          value={category}
          onChange={setCategory}
          options={CHEAT_CATEGORIES}
        />
        <div style={{ position: "relative", flex: 1, minWidth: "180px", display: "flex" }}>
          <Search
            size={13}
            style={{
              position: "absolute",
              left: "9px",
              top: "7px",
              color: "var(--text-3)",
              pointerEvents: "none",
            }}
          />
          <input
            class="ui-input sq-input-sm fx-grow-1"
            style={{ paddingLeft: "28px !important", width: "100%" }}
            placeholder="搜索语法或急救场景：虚拟表、NULL 比较、连续日期、锁表、慢查询、表空间、长事务…"
            value={query}
            onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
          />
        </div>
        <Btn
          small
          on={compareAll}
          title="同屏并排对比 MySQL / PostgreSQL / Oracle / SQLite 四库写法"
          onClick={() => setCompareAll(!compareAll)}
        >
          <Columns2 size={13} /> 四库同屏对比
        </Btn>
      </div>

      <div class="fx-chips">
        {QUICK_TAGS.map((tag) => {
          const active = query.trim().toLowerCase() === tag.toLowerCase();
          return (
            <button
              type="button"
              key={tag}
              class={`fx-chip${active ? " sq-chip-on" : ""}`}
              onClick={() => setQuery(active ? "" : tag)}
            >
              {tag}
            </button>
          );
        })}
      </div>

      <div class="sq-cheat-list">
        {items.length === 0 ? (
          <Empty
            title="未找到匹配的速查卡片"
            desc="换个关键词试试，或清空搜索查看全部进阶语法与运维排查 SQL"
          >
            <Btn small onClick={() => { setQuery(""); setCategory("all"); }}>
              显示全部卡片
            </Btn>
          </Empty>
        ) : (
          items.map((item) => {
            const singleSql = item.sqlByDialect[dialect];
            return (
              <article class="sq-cheat-card" key={item.id}>
                <div class="sq-cheat-head">
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <div class="sq-cheat-title">
                      <span
                        class={`sq-pill ${item.category === "ops" ? "is-warn" : "is-accent"}`}
                      >
                        {item.category === "ops" ? "运维急救" : "进阶语法"}
                      </span>
                      <span>{item.title}</span>
                    </div>
                    <p class="sq-cheat-desc">{item.summary}</p>
                    {item.tip && <p class="sq-cheat-tip">提示：{item.tip}</p>}
                  </div>
                  {!compareAll && (
                    <div style={{ display: "flex", gap: "6px", flex: "none" }}>
                      <Btn
                        small
                        ghost
                        title={`将当前 ${activeMeta.label} 写法存入动态变量收藏夹`}
                        onClick={() =>
                          onSaveFavorite(`${item.title} (${activeMeta.short})`, singleSql, dialect)
                        }
                      >
                        <BookmarkPlus size={13} /> 收藏
                      </Btn>
                      <CopyBtn
                        text={singleSql}
                        copy={(t) => ctx.copy(t, `已复制 ${activeMeta.label} SQL`)}
                        label={`复制 ${activeMeta.short}`}
                      />
                    </div>
                  )}
                </div>

                {compareAll ? (
                  <div class="sq-cheat-compare">
                    {DIALECTS.map((d) => {
                      const dSql = item.sqlByDialect[d.value];
                      return (
                        <div class="sq-cheat-cell" key={d.value}>
                          <div class="sq-cheat-cell-bar">
                            <span>{d.label}</span>
                            <CopyBtn
                              text={dSql}
                              copy={(t) => ctx.copy(t, `已复制 ${d.label} SQL`)}
                            />
                          </div>
                          <pre
                            class="sq-cheat-code"
                            style={{ borderTop: 0, flex: 1 }}
                            dangerouslySetInnerHTML={{ __html: highlightSQL(dSql) }}
                          />
                        </div>
                      );
                    })}
                  </div>
                ) : (
                  <pre
                    class="sq-cheat-code"
                    dangerouslySetInnerHTML={{ __html: highlightSQL(singleSql) }}
                  />
                )}
              </article>
            );
          })
        )}
      </div>
    </div>
  );
}
