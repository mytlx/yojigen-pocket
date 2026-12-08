import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  ArrowLeftRight,
  ArrowRight,
  ClipboardPaste,
  Copy,
  Eraser,
  FileDown,
  FileText,
  List,
  Table,
} from "lucide-preact";
import { Btn, CopyBtn, Seg } from "../../../../src/features/ui";
import {
  buildSqlOutputMenu,
  buildTextInputMenu,
  useContextMenu,
} from "../components/ContextMenu";
import {
  highlightSQL,
  QUOTE_OPTIONS,
  type Dialect,
  type QuoteStrategy,
} from "../core/dialect";
import { parseListInput } from "../core/inBuilder";
import {
  buildTableSql,
  compareIdSets,
  SAMPLE_TABLE_TSV,
  setItemsToInClause,
  type SetResultKind,
  type TableDelimiter,
  type TableSqlMode,
  type TableSqlOptions,
} from "../core/setAndTable";
import type { ToolkitCtx } from "../host";

const SAMPLE_LEFT = `1001\n1002\n1003\n1004\n1005`;
const SAMPLE_RIGHT = `1003, 1004, 1006, 1007`;

const SET_CARDS: { key: SetResultKind; title: string; sub: string }[] = [
  { key: "intersection", title: "交集", sub: "A ∩ B（两边共有）" },
  { key: "onlyLeft", title: "仅左有", sub: "A − B（左多右缺）" },
  { key: "onlyRight", title: "仅右有", sub: "B − A（右多左缺）" },
  { key: "union", title: "并集", sub: "A ∪ B（合并去重）" },
];

export function SetAndTablePanel({
  dialect,
  quote,
  onChangeQuote,
  tableOptions,
  updateTableOptions,
  onSendToInBuilder,
  onSaveFavorite,
  initialTableText,
  ctx,
}: {
  dialect: Dialect;
  quote: QuoteStrategy;
  onChangeQuote: (q: QuoteStrategy) => void;
  tableOptions: Omit<TableSqlOptions, "dialect">;
  updateTableOptions: (patch: Partial<Omit<TableSqlOptions, "dialect">>) => void;
  onSendToInBuilder: (itemsText: string) => void;
  onSaveFavorite: (title: string, sql: string) => void;
  initialTableText?: string;
  ctx: ToolkitCtx;
}) {
  const [subTab, setSubTab] = useState<"set" | "table">(
    initialTableText ? "table" : "set",
  );
  const menu = useContextMenu();

  // --- 集合比对状态 ---
  const [leftText, setLeftText] = useState("");
  const [rightText, setRightText] = useState("");
  const [selectedSet, setSelectedSet] = useState<SetResultKind>("onlyLeft");
  const [outFormat, setOutFormat] = useState<"in" | "lines">("in");
  const [setColName, setSetColName] = useState("");
  const [keepSpaces, setKeepSpaces] = useState(false);

  const leftRef = useRef<HTMLTextAreaElement>(null);
  const rightRef = useRef<HTMLTextAreaElement>(null);
  const setColRef = useRef<HTMLInputElement>(null);
  const tableAreaRef = useRef<HTMLTextAreaElement>(null);
  const tblNameRef = useRef<HTMLInputElement>(null);

  const splitMode = keepSpaces ? "line" : "mixed";

  const cmp = useMemo(
    () => compareIdSets(leftText, rightText, splitMode),
    [leftText, rightText, splitMode],
  );

  const activeItems = cmp[selectedSet];

  const toInForItems = (items: string[]) =>
    setItemsToInClause(items, {
      dialect,
      quote,
      columnName: setColName,
      prefixIn: Boolean(setColName.trim()),
      chunkSize: dialect === "oracle" ? 1000 : 2000,
    });

  const setOutputText = useMemo(() => {
    if (activeItems.length === 0) return "";
    if (outFormat === "lines") return activeItems.join("\n");
    return toInForItems(activeItems);
  }, [activeItems, outFormat, dialect, quote, setColName]);

  // --- 多列表格转换状态 ---
  const [tableText, setTableText] = useState(initialTableText ?? "");
  useEffect(() => {
    if (initialTableText !== undefined) {
      setTableText(initialTableText);
      setSubTab("table");
    }
  }, [initialTableText]);
  useEffect(() => {
    ctx.remember(subTab === "table" ? tableText : leftText);
  }, [subTab, tableText, leftText, ctx]);

  const fullTableOpts: TableSqlOptions = useMemo(
    () => ({ ...tableOptions, dialect }),
    [tableOptions, dialect],
  );

  const tableRes = useMemo(
    () => buildTableSql(tableText, fullTableOpts),
    [tableText, fullTableOpts],
  );

  const effectiveKeyCol = useMemo(() => {
    const headers = tableRes.parsed.headers;
    if (headers.length === 0) return "";
    const hit = headers.find(
      (h) => h.toLowerCase() === tableOptions.keyColumn.trim().toLowerCase(),
    );
    return hit ?? headers[0]!;
  }, [tableRes.parsed.headers, tableOptions.keyColumn]);

  const swapSides = () => {
    setLeftText(rightText);
    setRightText(leftText);
  };

  const copySideAsIn = (raw: string, sideLabel: string) => {
    const parsed = parseListInput(raw, { splitMode, dedupe: true });
    if (parsed.uniqueItems.length === 0) return;
    const sql = toInForItems(parsed.uniqueItems);
    void ctx.copy(sql, `已将${sideLabel}转为 IN 语句并复制`);
  };

  return (
    <div class="sq-panel">
      <div class="sq-bar">
        <Seg<"set" | "table">
          value={subTab}
          onChange={setSubTab}
          options={[
            { value: "set", label: "ID 集合双框比对" },
            { value: "table", label: "多列表格转批量 SQL" },
          ]}
        />
        <span class="fx-spacer" />
        {subTab === "set" ? (
          <>
            <Btn
              small
              on={keepSpaces}
              title="仅按换行/逗号/分号拆分，保留项内空格"
              onClick={() => setKeepSpaces(!keepSpaces)}
            >
              保留项内空格
            </Btn>
            <Btn
              small
              ghost
              onClick={() => {
                setLeftText(SAMPLE_LEFT);
                setRightText(SAMPLE_RIGHT);
              }}
            >
              示例
            </Btn>
            <Btn
              small
              ghost
              disabled={!leftText && !rightText}
              onClick={() => {
                setLeftText("");
                setRightText("");
              }}
            >
              <Eraser size={13} /> 清空
            </Btn>
          </>
        ) : (
          <>
            <Btn
              small
              onClick={() =>
                void ctx.readClipboard().then((t) => {
                  if (!t.trim()) ctx.toast("剪贴板为空", true);
                  else setTableText(t);
                })
              }
            >
              <ClipboardPaste size={13} /> 粘贴表格
            </Btn>
            <Btn small ghost onClick={() => setTableText(SAMPLE_TABLE_TSV)}>
              示例
            </Btn>
            <Btn small ghost disabled={!tableText} onClick={() => setTableText("")}>
              <Eraser size={13} /> 清空
            </Btn>
          </>
        )}
      </div>

      {subTab === "set" ? (
        <>
          {/* 左右双框输入 */}
          <div class="sq-set-inputs">
            <div class="sq-pane">
              <div class="sq-pane-head">
                <span>集合 A（左 · 去重后 {cmp.leftUniqueCount} 项）</span>
                <span class="fx-spacer" />
                <Btn
                  small
                  ghost
                  title="从剪贴板粘贴到集合 A"
                  onClick={() => void ctx.readClipboard().then((t) => t && setLeftText(t))}
                >
                  <ClipboardPaste size={13} /> 粘贴
                </Btn>
              </div>
              <textarea
                ref={leftRef}
                class="sq-area-clean"
                placeholder="粘贴第一组 ID（例如：上游文件 / 期望单号）"
                value={leftText}
                spellcheck={false}
                onInput={(e) => setLeftText((e.target as HTMLTextAreaElement).value)}
                onContextMenu={(e) => {
                  if (leftRef.current) {
                    menu.open(
                      e,
                      buildTextInputMenu({
                        el: leftRef.current,
                        value: leftText,
                        onChange: setLeftText,
                        ctx,
                        extra: [
                          {
                            label: "与右侧集合 B 交换 (A ⇄ B)",
                            icon: <ArrowLeftRight size={13} />,
                            disabled: !leftText && !rightText,
                            onClick: swapSides,
                          },
                          {
                            label: "将集合 A 直接复制为 IN 语句",
                            icon: <Copy size={13} />,
                            disabled: cmp.leftUniqueCount === 0,
                            onClick: () => copySideAsIn(leftText, "集合 A"),
                          },
                          {
                            label: "填入双侧对比示例",
                            icon: <FileText size={13} />,
                            onClick: () => {
                              setLeftText(SAMPLE_LEFT);
                              setRightText(SAMPLE_RIGHT);
                            },
                          },
                        ],
                      }),
                    );
                  }
                }}
              />
            </div>

            <div class="sq-set-mid">
              <Btn
                small
                icon
                title="交换左右两组集合（A ⇄ B）"
                onClick={swapSides}
              >
                <ArrowLeftRight size={14} />
              </Btn>
            </div>

            <div class="sq-pane">
              <div class="sq-pane-head">
                <span>集合 B（右 · 去重后 {cmp.rightUniqueCount} 项）</span>
                <span class="fx-spacer" />
                <Btn
                  small
                  ghost
                  title="从剪贴板粘贴到集合 B"
                  onClick={() => void ctx.readClipboard().then((t) => t && setRightText(t))}
                >
                  <ClipboardPaste size={13} /> 粘贴
                </Btn>
              </div>
              <textarea
                ref={rightRef}
                class="sq-area-clean"
                placeholder="粘贴第二组 ID（例如：数据库查询结果 / 实际落库单号）"
                value={rightText}
                spellcheck={false}
                onInput={(e) => setRightText((e.target as HTMLTextAreaElement).value)}
                onContextMenu={(e) => {
                  if (rightRef.current) {
                    menu.open(
                      e,
                      buildTextInputMenu({
                        el: rightRef.current,
                        value: rightText,
                        onChange: setRightText,
                        ctx,
                        extra: [
                          {
                            label: "与左侧集合 A 交换 (A ⇄ B)",
                            icon: <ArrowLeftRight size={13} />,
                            disabled: !leftText && !rightText,
                            onClick: swapSides,
                          },
                          {
                            label: "将集合 B 直接复制为 IN 语句",
                            icon: <Copy size={13} />,
                            disabled: cmp.rightUniqueCount === 0,
                            onClick: () => copySideAsIn(rightText, "集合 B"),
                          },
                          {
                            label: "填入双侧对比示例",
                            icon: <FileText size={13} />,
                            onClick: () => {
                              setLeftText(SAMPLE_LEFT);
                              setRightText(SAMPLE_RIGHT);
                            },
                          },
                        ],
                      }),
                    );
                  }
                }}
              />
            </div>
          </div>

          {/* 四个结果集卡片切换（支持右键直接对目标集合执行动作） */}
          <div class="sq-set-cards">
            {SET_CARDS.map((c) => {
              const cardItems = cmp[c.key];
              const count = cardItems.length;
              return (
                <button
                  type="button"
                  key={c.key}
                  class={`sq-set-card${selectedSet === c.key ? " is-on" : ""}`}
                  onClick={() => setSelectedSet(c.key)}
                  onContextMenu={(e) =>
                    menu.open(e, [
                      { kind: "label", text: `${c.title}（${count} 项）` },
                      {
                        label: `复制「${c.title}」为 IN 语句`,
                        icon: <Copy size={13} />,
                        disabled: count === 0,
                        onClick: () =>
                          void ctx.copy(
                            toInForItems(cardItems),
                            `已复制${c.title} IN 语句（${count} 项）`,
                          ),
                      },
                      {
                        label: `复制「${c.title}」为纯文本列表`,
                        icon: <List size={13} />,
                        disabled: count === 0,
                        onClick: () =>
                          void ctx.copy(
                            cardItems.join("\n"),
                            `已复制${c.title}列表（${count} 项）`,
                          ),
                      },
                      { kind: "sep" },
                      {
                        label: `将「${c.title}」送入 IN 拼接器`,
                        icon: <ArrowRight size={13} />,
                        disabled: count === 0,
                        onClick: () => onSendToInBuilder(cardItems.join("\n")),
                      },
                      {
                        label: `将「${c.title}」设为左侧集合 A`,
                        icon: <ArrowLeftRight size={13} />,
                        disabled: count === 0,
                        onClick: () => {
                          setLeftText(cardItems.join("\n"));
                          ctx.toast(`已将${c.title}填入左侧集合 A`);
                        },
                      },
                    ])
                  }
                >
                  <div>
                    <div class="sq-set-card-title">{c.title}</div>
                    <div class="sq-set-card-sub">{c.sub}</div>
                  </div>
                  <span class="sq-set-card-num">{count}</span>
                </button>
              );
            })}
          </div>

          {/* 结果集预览与一键转 IN */}
          <div class="sq-pane sq-set-out">
            <div class="sq-pane-head">
              <Seg<"in" | "lines">
                value={outFormat}
                onChange={setOutFormat}
                options={[
                  { value: "in", label: "一键转为 IN 语句" },
                  { value: "lines", label: "纯文本列表" },
                ]}
              />
              {outFormat === "in" && (
                <>
                  <select
                    class="ui-select sq-input-sm"
                    value={quote}
                    onChange={(e) =>
                      onChangeQuote((e.target as HTMLSelectElement).value as QuoteStrategy)
                    }
                  >
                    {QUOTE_OPTIONS.map((q) => (
                      <option key={q.value} value={q.value}>
                        {q.label}
                      </option>
                    ))}
                  </select>
                  <input
                    ref={setColRef}
                    class="ui-input is-mono sq-input-sm sq-w-col"
                    placeholder="字段名(可选)"
                    value={setColName}
                    spellcheck={false}
                    onInput={(e) => setSetColName((e.target as HTMLInputElement).value)}
                    onContextMenu={(e) => {
                      if (setColRef.current) {
                        menu.open(
                          e,
                          buildTextInputMenu({
                            el: setColRef.current,
                            value: setColName,
                            onChange: setSetColName,
                            ctx,
                          }),
                        );
                      }
                    }}
                  />
                </>
              )}
              <span class="fx-spacer" />
              <Btn
                small
                disabled={activeItems.length === 0}
                title="把当前结果集合发送到「IN 拼接」页继续做保序或反查缺失项"
                onClick={() => onSendToInBuilder(activeItems.join("\n"))}
              >
                送入 IN 拼接 <ArrowRight size={13} />
              </Btn>
              <CopyBtn
                text={setOutputText}
                copy={(t) =>
                  ctx.copy(
                    t,
                    outFormat === "in"
                      ? `已复制 ${activeItems.length} 项 IN 语句`
                      : `已复制 ${activeItems.length} 项列表`,
                  )
                }
                label={outFormat === "in" ? "复制 IN" : "复制列表"}
              />
            </div>
            <pre
              class="sq-code"
              onContextMenu={(e) =>
                menu.open(
                  e,
                  buildSqlOutputMenu({
                    text: setOutputText,
                    dialect,
                    ctx,
                    isSql: outFormat === "in",
                    saveFileName: outFormat === "in" ? "set-diff.sql" : "set-diff.txt",
                    extra: [
                      {
                        label: "将当前结果集送入 IN 拼接器",
                        icon: <ArrowRight size={13} />,
                        disabled: activeItems.length === 0,
                        onClick: () => onSendToInBuilder(activeItems.join("\n")),
                      },
                    ],
                  }),
                )
              }
              dangerouslySetInnerHTML={{
                __html:
                  outFormat === "in"
                    ? highlightSQL(setOutputText) ||
                      '<span class="fx-hint">当前集合为空</span>'
                    : setOutputText
                      ? setOutputText.replace(/[&<>]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;" })[c]!)
                      : '<span class="fx-hint">当前集合为空</span>',
              }}
            />
          </div>
        </>
      ) : (
        <>
          {/* 表格多列转换工具栏 */}
          <div class="sq-bar">
            <Seg<TableSqlMode>
              value={tableOptions.mode}
              onChange={(mode) => updateTableOptions({ mode })}
              options={[
                { value: "insert", label: "批量 INSERT" },
                { value: "update", label: "单条 CASE WHEN UPDATE" },
                { value: "virtual", label: "虚拟表查询" },
              ]}
            />
            {tableOptions.mode !== "virtual" && (
              <label class="fx-inline">
                表名
                <input
                  ref={tblNameRef}
                  class="ui-input is-mono sq-input-sm sq-w-tbl"
                  placeholder="target_table"
                  value={tableOptions.tableName}
                  spellcheck={false}
                  onInput={(e) =>
                    updateTableOptions({ tableName: (e.target as HTMLInputElement).value })
                  }
                  onContextMenu={(e) => {
                    if (tblNameRef.current) {
                      menu.open(
                        e,
                        buildTextInputMenu({
                          el: tblNameRef.current,
                          value: tableOptions.tableName,
                          onChange: (v) => updateTableOptions({ tableName: v }),
                          ctx,
                        }),
                      );
                    }
                  }}
                />
              </label>
            )}
            {tableOptions.mode === "update" && tableRes.parsed.headers.length > 0 && (
              <label class="fx-inline">
                WHERE 主键列
                <select
                  class="ui-select sq-input-sm"
                  value={effectiveKeyCol}
                  onChange={(e) =>
                    updateTableOptions({ keyColumn: (e.target as HTMLSelectElement).value })
                  }
                >
                  {tableRes.parsed.headers.map((h) => (
                    <option key={h} value={h}>
                      {h}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <select
              class="ui-select sq-input-sm"
              title="列分隔符"
              value={tableOptions.delimiter}
              onChange={(e) =>
                updateTableOptions({
                  delimiter: (e.target as HTMLSelectElement).value as TableDelimiter,
                })
              }
            >
              <option value="auto">自动识别 (Tab/CSV/|)</option>
              <option value="tab">Tab 制表符 (Excel/DB客户端)</option>
              <option value="comma">逗号 CSV</option>
              <option value="pipe">竖线表格 (Markdown/CLI)</option>
            </select>
            <Btn
              small
              on={tableOptions.hasHeader}
              onClick={() => updateTableOptions({ hasHeader: !tableOptions.hasHeader })}
            >
              首行为列名
            </Btn>
            <Btn
              small
              on={tableOptions.emptyAsNull}
              title="空单元格转为 SQL NULL（关闭则转为空字符串 ''）"
              onClick={() => updateTableOptions({ emptyAsNull: !tableOptions.emptyAsNull })}
            >
              空值转 NULL
            </Btn>
            <Btn
              small
              on={tableOptions.quote === "single"}
              title="开启后所有非 NULL 值统一加单引号（避免数字编号被去掉引号）"
              onClick={() =>
                updateTableOptions({
                  quote: tableOptions.quote === "smart" ? "single" : "smart",
                })
              }
            >
              全加单引号
            </Btn>
          </div>

          <div class="sq-split">
            <div class="sq-pane">
              <div class="sq-pane-head">
                <span>Excel / 查询结果多列数据（Tab / CSV / Markdown）</span>
              </div>
              <textarea
                ref={tableAreaRef}
                class="sq-area-clean"
                placeholder={
                  "直接从 Excel、DataGrip、DBeaver、Navicat 或 CSV 复制多行多列粘贴到这里：\nid\tusername\tstatus\n1001\talice\tACTIVE\n1002\tbob\tLOCKED"
                }
                value={tableText}
                spellcheck={false}
                onInput={(e) => setTableText((e.target as HTMLTextAreaElement).value)}
                onContextMenu={(e) => {
                  if (tableAreaRef.current) {
                    menu.open(
                      e,
                      buildTextInputMenu({
                        el: tableAreaRef.current,
                        value: tableText,
                        onChange: setTableText,
                        ctx,
                        extra: [
                          {
                            label: tableOptions.hasHeader
                              ? "切换：首行作为数据（自动生成列名）"
                              : "切换：首行作为列名",
                            icon: <Table size={13} />,
                            onClick: () =>
                              updateTableOptions({ hasHeader: !tableOptions.hasHeader }),
                          },
                          {
                            label: "填入多列示例表格",
                            icon: <FileText size={13} />,
                            onClick: () => setTableText(SAMPLE_TABLE_TSV),
                          },
                        ],
                      }),
                    );
                  }
                }}
              />
              <div class="sq-pane-foot">
                {tableRes.parsed.headers.length > 0 ? (
                  <>
                    <span class="sq-pill is-accent">
                      {tableRes.parsed.rows.length} 行 × {tableRes.parsed.headers.length} 列
                    </span>
                    <span class="fx-hint">
                      列：{tableRes.parsed.headers.slice(0, 6).join(", ")}
                      {tableRes.parsed.headers.length > 6 ? "…" : ""}
                    </span>
                  </>
                ) : (
                  <span class="fx-hint">支持 RFC-4180 引号转义 CSV、Excel Tab 与 CLI 竖线表格</span>
                )}
              </div>
            </div>

            <div class="sq-pane">
              <div class="sq-pane-head">
                <span>
                  {tableOptions.mode === "insert"
                    ? "批量 INSERT 语句"
                    : tableOptions.mode === "update"
                      ? "单条批量 CASE WHEN UPDATE"
                      : "四库虚拟表 CTE 查询"}
                </span>
                <span class="fx-spacer" />
                <Btn
                  small
                  ghost
                  disabled={!tableRes.sql}
                  title="另存为 .sql 文件"
                  onClick={() => void ctx.saveAs(`batch-${tableOptions.mode}.sql`, tableRes.sql)}
                >
                  <FileDown size={13} />
                </Btn>
                <CopyBtn
                  text={tableRes.sql}
                  copy={(t) => ctx.copy(t, "已复制批量 SQL")}
                  label="复制 SQL"
                />
              </div>
              {tableRes.error ? (
                <div class="fx-pad fx-error-text">{tableRes.error}</div>
              ) : (
                <pre
                  class="sq-code"
                  onContextMenu={(e) =>
                    menu.open(
                      e,
                      buildSqlOutputMenu({
                        text: tableRes.sql,
                        dialect,
                        ctx,
                        isSql: true,
                        saveFileName: `batch-${tableOptions.mode}.sql`,
                        onSaveFavorite: (sql) =>
                          onSaveFavorite(`多列批量 ${tableOptions.mode.toUpperCase()}`, sql),
                      }),
                    )
                  }
                  dangerouslySetInnerHTML={{
                    __html:
                      highlightSQL(tableRes.sql) ||
                      '<span class="fx-hint">粘贴多列数据后实时生成 SQL…</span>',
                  }}
                />
              )}
            </div>
          </div>
        </>
      )}
    </div>
  );
}
