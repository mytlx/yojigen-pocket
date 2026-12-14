import { useMemo, useState } from "preact/hooks";
import {
  BookmarkPlus,
  ChevronDown,
  ChevronUp,
  ChevronsDownUp,
  ChevronsUpDown,
  Columns2,
  Copy,
  Database,
  Minimize2,
} from "lucide-preact";
import { Btn, CopyBtn, Empty, Seg } from "../../../../src/features/ui";
import { useContextMenu } from "../components/ContextMenu";
import { SearchInput } from "../components/Controls";
import {
  CHEAT_CATEGORIES,
  CHEAT_SHEET_ITEMS,
  filterCheatSheet,
  type CheatCategory,
  type CheatSheetItem,
} from "../core/cheatsheet";
import { DIALECTS, getDialectMeta, highlightSQL, type Dialect } from "../core/dialect";
import { minifySql } from "../core/logAndDdl";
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
  const [collapsedIds, setCollapsedIds] = useState<Record<string, boolean>>({});
  const menu = useContextMenu();

  const items = useMemo(
    () => filterCheatSheet(CHEAT_SHEET_ITEMS, { category, query, dialect }),
    [category, query, dialect],
  );

  const activeMeta = getDialectMeta(dialect);
  const allCollapsed = items.length > 0 && items.every((it) => collapsedIds[it.id]);

  const toggleCard = (id: string) =>
    setCollapsedIds((prev) => ({ ...prev, [id]: !prev[id] }));

  const toggleAllCards = () => {
    if (allCollapsed) {
      setCollapsedIds({});
    } else {
      const next: Record<string, boolean> = {};
      for (const it of items) next[it.id] = true;
      setCollapsedIds(next);
    }
  };

  const openCardContextMenu = (e: MouseEvent, item: CheatSheetItem, targetDialect = dialect) => {
    const tMeta = getDialectMeta(targetDialect);
    const tSql = item.sqlByDialect[targetDialect];
    const sel = (typeof window !== "undefined" ? window.getSelection()?.toString() : "")?.trim() ?? "";
    const isCollapsed = Boolean(collapsedIds[item.id]);

    menu.open(e, [
      { kind: "label", text: item.title },
      ...(sel
        ? [
            {
              label: "复制选中片段",
              icon: <Copy size={13} />,
              onClick: () => void ctx.copy(sel, "已复制选中片段"),
            },
          ]
        : []),
      {
        label: `复制 ${tMeta.label} SQL`,
        icon: <Copy size={13} />,
        onClick: () => void ctx.copy(tSql, `已复制 ${tMeta.label} SQL`),
      },
      {
        kind: "sub",
        label: "复制其他方言写法",
        icon: <Database size={13} />,
        items: DIALECTS.map((d) => ({
          label: `复制 ${d.label} 写法`,
          current: d.value === targetDialect,
          onClick: () =>
            void ctx.copy(item.sqlByDialect[d.value], `已复制 ${d.label} SQL`),
        })),
      },
      {
        label: `单行压缩复制 (${tMeta.short})`,
        icon: <Minimize2 size={13} />,
        onClick: () =>
          void ctx.copy(minifySql(tSql), `已复制单行压缩 ${tMeta.label} SQL`),
      },
      {
        label: `将 ${tMeta.short} 写法存入变量收藏夹`,
        icon: <BookmarkPlus size={13} />,
        onClick: () =>
          onSaveFavorite(`${item.title} (${tMeta.short})`, tSql, targetDialect),
      },
      { kind: "sep" },
      {
        label: isCollapsed ? "展开此卡片 SQL" : "折叠此卡片 SQL",
        icon: isCollapsed ? <ChevronDown size={13} /> : <ChevronUp size={13} />,
        onClick: () => toggleCard(item.id),
      },
      {
        label: allCollapsed ? "全部展开显示 SQL" : "全部折叠为目录速览",
        icon: allCollapsed ? <ChevronsUpDown size={13} /> : <ChevronsDownUp size={13} />,
        onClick: toggleAllCards,
      },
      {
        label: compareAll ? "退出四库同屏对比" : "开启四库同屏并排对比",
        icon: <Columns2 size={13} />,
        onClick: () => setCompareAll((v) => !v),
      },
    ]);
  };

  return (
    <div class="sq-panel">
      <div class="sq-bar">
        <Seg<"all" | CheatCategory>
          value={category}
          onChange={setCategory}
          options={CHEAT_CATEGORIES}
        />
        <SearchInput
          value={query}
          onChange={setQuery}
          placeholder="搜索语法或急救场景：虚拟表、NULL 比较、连续日期、锁表、慢查询、表空间、长事务…"
          ctx={ctx}
          className="fx-grow-1 sq-cheat-search"
        />
        <Btn
          small
          ghost
          title={allCollapsed ? "展开全部卡片的 SQL 代码" : "折叠 SQL 代码仅快速浏览标题目录"}
          onClick={toggleAllCards}
        >
          {allCollapsed ? <ChevronsUpDown size={13} /> : <ChevronsDownUp size={13} />}
          {allCollapsed ? "全部展开" : "折叠速览"}
        </Btn>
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
            <Btn
              small
              onClick={() => {
                setQuery("");
                setCategory("all");
              }}
            >
              显示全部卡片
            </Btn>
          </Empty>
        ) : (
          items.map((item, index) => {
            const singleSql = item.sqlByDialect[dialect];
            const isCollapsed = Boolean(collapsedIds[item.id]);
            return (
              <article
                class={`sq-cheat-card${isCollapsed ? " is-collapsed" : ""}`}
                key={item.id}
                style={{ "--i": String(index) }}
                onContextMenu={(e) => openCardContextMenu(e, item, dialect)}
              >
                <div class="sq-cheat-head">
                  <div
                    class="sq-cheat-head-main"
                    onClick={() => toggleCard(item.id)}
                    title={isCollapsed ? "点击展开 SQL" : "点击折叠 SQL"}
                  >
                    <div class="sq-cheat-title">
                      <span
                        class={`sq-pill ${item.category === "ops" ? "is-warn" : "is-accent"}`}
                      >
                        {item.category === "ops" ? "运维急救" : "进阶语法"}
                      </span>
                      <span>{item.title}</span>
                      <ChevronUp size={14} class="fx-hint" />
                    </div>
                    <p class="sq-cheat-desc">{item.summary}</p>
                    {item.tip && <p class="sq-cheat-tip">提示：{item.tip}</p>}
                  </div>
                  <div style={{ display: "flex", gap: "6px", flex: "none", alignItems: "center" }}>
                    {!compareAll && (
                      <>
                        <Btn
                          small
                          ghost
                          title={`将当前 ${activeMeta.label} 写法存入动态变量收藏夹`}
                          onClick={() =>
                            onSaveFavorite(
                              `${item.title} (${activeMeta.short})`,
                              singleSql,
                              dialect,
                            )
                          }
                        >
                          <BookmarkPlus size={13} /> 收藏
                        </Btn>
                        <CopyBtn
                          text={singleSql}
                          copy={(t) => ctx.copy(t, `已复制 ${activeMeta.label} SQL`)}
                          label={`复制 ${activeMeta.short}`}
                        />
                      </>
                    )}
                  </div>
                </div>

                <div class={`sq-cheat-body${isCollapsed ? " is-collapsed" : ""}`} aria-hidden={isCollapsed}>
                  <div>
                  {compareAll ? (
                    <div class="sq-cheat-compare">
                      {DIALECTS.map((d) => {
                        const dSql = item.sqlByDialect[d.value];
                        return (
                          <div
                            class="sq-cheat-cell"
                            key={d.value}
                            onContextMenu={(e) => openCardContextMenu(e, item, d.value)}
                          >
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
                  </div>
                </div>
              </article>
            );
          })
        )}
      </div>
    </div>
  );
}
