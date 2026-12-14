import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  ArrowDownAZ,
  ArrowDownWideNarrow,
  ChevronDown,
  ChevronUp,
  ClipboardPaste,
  Copy,
  Eraser,
  FileDown,
  FileText,
  Filter,
  ListChecks,
  SearchX,
  Sparkles,
  X,
} from "lucide-preact";
import { Btn, CopyBtn, Seg, useFocus } from "../../../../src/features/ui";
import {
  buildSqlOutputMenu,
  buildTextInputMenu,
  useContextMenu,
} from "../components/ContextMenu";
import { NumInput } from "../components/Controls";
import {
  highlightSQL,
  QUOTE_OPTIONS,
  type Dialect,
  type QuoteStrategy,
} from "../core/dialect";
import {
  buildInSql,
  type InBuilderOptions,
} from "../core/inBuilder";
import type { ToolkitCtx } from "../host";

const SAMPLE_IDS = `1001, 1002, 1003
1002; 1005，1008；1002
ORD-2026-01  ORD-2026-02  ORD-2026-01
O'Reilly`;

export function InBuilderPanel({
  text,
  setText,
  dialect,
  options,
  updateOptions,
  onSaveFavorite,
  ctx,
}: {
  text: string;
  setText: (v: string) => void;
  dialect: Dialect;
  options: Omit<InBuilderOptions, "dialect">;
  updateOptions: (patch: Partial<Omit<InBuilderOptions, "dialect">>) => void;
  onSaveFavorite: (title: string, sql: string) => void;
  ctx: ToolkitCtx;
}) {
  const inputRef = useFocus<HTMLTextAreaElement>();
  const colInputRef = useRef<HTMLInputElement>(null);
  const tblInputRef = useRef<HTMLInputElement>(null);
  const [showDupDetail, setShowDupDetail] = useState(false);
  const menu = useContextMenu();

  useEffect(() => ctx.remember(text), [text, ctx]);

  const fullOptions: InBuilderOptions = useMemo(
    () => ({ ...options, dialect }),
    [options, dialect],
  );

  const result = useMemo(
    () => buildInSql(text, fullOptions),
    [text, fullOptions],
  );

  const highlighted = useMemo(
    () => highlightSQL(result.sql),
    [result.sql],
  );

  const dupItems = result.stats.duplicateItems;
  useEffect(() => {
    if (dupItems.length === 0 && showDupDetail) {
      setShowDupDetail(false);
    }
  }, [dupItems.length, showDupDetail]);

  const pasteAndConvert = async (autoCopy = false) => {
    const clip = await ctx.readClipboard();
    if (!clip.trim()) {
      ctx.toast("剪贴板为空", true);
      return;
    }
    setText(clip);
    const next = buildInSql(clip, fullOptions);
    if (autoCopy && next.sql) {
      await ctx.copy(
        next.sql,
        `已粘贴并复制（${next.stats.rawCount} → ${next.stats.activeItems.length} 项）`,
      );
    } else {
      ctx.toast(`已粘贴 ${next.stats.rawCount} 项（去重后 ${next.stats.uniqueCount} 项）`);
    }
  };

  const dedupeInputInPlace = () => {
    if (!result.stats.uniqueItems.length) return;
    setText(result.stats.uniqueItems.join("\n"));
    ctx.toast(`已原地去重整理为 ${result.stats.uniqueCount} 行`);
  };

  const sortInputInPlace = () => {
    const base = options.dedupe ? result.stats.uniqueItems : result.stats.rawItems;
    if (!base.length) return;
    const sorted = [...base].sort((a, b) =>
      a.localeCompare(b, "zh-CN", { numeric: true }),
    );
    setText(sorted.join("\n"));
    ctx.toast("已按自然序排列输入项");
  };

  const orderStrategyHint =
    dialect === "mysql"
      ? "FIELD"
      : dialect === "postgresql"
        ? "ARRAY_POSITION"
        : "CASE WHEN";

  const missingStrategyHint =
    dialect === "mysql"
      ? "VALUES ROW"
      : dialect === "oracle"
        ? "DUAL UNION ALL"
        : "VALUES CTE";

  const dupPreviewTip = useMemo(() => {
    if (dupItems.length === 0) return "";
    const top = dupItems
      .slice(0, 6)
      .map((d) => `${d.value} (×${d.count})`)
      .join("、");
    return `重复项预览：${top}${dupItems.length > 6 ? "…" : ""}（点击展开全部明细）`;
  }, [dupItems]);

  const openDupMenu = (e: MouseEvent) => {
    menu.open(e, [
      {
        label: showDupDetail ? "收起重复项明细" : "展开查看重复项明细",
        icon: <ListChecks size={13} />,
        disabled: dupItems.length === 0,
        onClick: () => setShowDupDetail((v) => !v),
      },
      {
        label: "仅复制重复的值列表",
        icon: <Copy size={13} />,
        disabled: dupItems.length === 0,
        onClick: () =>
          void ctx.copy(
            dupItems.map((d) => d.value).join("\n"),
            `已复制 ${dupItems.length} 个重复项`,
          ),
      },
      {
        label: "复制重复项及出现次数明细",
        icon: <FileText size={13} />,
        disabled: dupItems.length === 0,
        onClick: () =>
          void ctx.copy(
            dupItems.map((d) => `${d.value}\t×${d.count}`).join("\n"),
            "已复制重复项及频次明细",
          ),
      },
      { kind: "sep" },
      {
        label: "复制去重后的纯净列表",
        icon: <Filter size={13} />,
        disabled: result.stats.uniqueCount === 0,
        onClick: () =>
          void ctx.copy(
            result.stats.uniqueItems.join("\n"),
            `已复制去重后 ${result.stats.uniqueCount} 项列表`,
          ),
      },
    ]);
  };

  return (
    <div class="sq-panel">
      {/* 第一行：五态引号策略 + 常驻且自动记忆的「字段 / 业务表」独立分区 */}
      <div class="sq-bar">
        <span class="sq-label">引号</span>
        <Seg<QuoteStrategy>
          value={options.quote}
          onChange={(quote) => updateOptions({ quote })}
          options={QUOTE_OPTIONS.map((q) => ({ value: q.value, label: q.label }))}
        />
        <span class="fx-spacer" />
        <div
          class="sq-group"
          title="常驻记忆配置：供前缀 IN、超限分块、保序 ORDER BY、反查缺失项按需取用；未开启对应功能时互不影响"
        >
          <span class="sq-label">字段</span>
          <input
            ref={colInputRef}
            class="ui-input is-mono sq-input-sm sq-w-col"
            placeholder="默认 id"
            value={options.columnName}
            spellcheck={false}
            onInput={(e) =>
              updateOptions({ columnName: (e.target as HTMLInputElement).value })
            }
            onContextMenu={(e) => {
              if (colInputRef.current) {
                menu.open(
                  e,
                  buildTextInputMenu({
                    el: colInputRef.current,
                    value: options.columnName,
                    onChange: (v) => updateOptions({ columnName: v }),
                    ctx,
                  }),
                );
              }
            }}
          />
          <span class="sq-label">业务表</span>
          <input
            ref={tblInputRef}
            class="ui-input is-mono sq-input-sm sq-w-tbl"
            placeholder="默认 target_table"
            value={options.tableName}
            spellcheck={false}
            onInput={(e) =>
              updateOptions({ tableName: (e.target as HTMLInputElement).value })
            }
            onContextMenu={(e) => {
              if (tblInputRef.current) {
                menu.open(
                  e,
                  buildTextInputMenu({
                    el: tblInputRef.current,
                    value: options.tableName,
                    onChange: (v) => updateOptions({ tableName: v }),
                    ctx,
                  }),
                );
              }
            }}
          />
        </div>
      </div>

      {/* 第二行：清洗与排版格式开关 */}
      <div class="sq-bar">
        <Btn
          small
          on={options.dedupe}
          title="自动剔除重复项（保留首次出现顺序）"
          onClick={() => updateOptions({ dedupe: !options.dedupe })}
        >
          一键去重
        </Btn>
        <Btn
          small
          on={options.wrapParens}
          disabled={options.findMissing || options.prefixIn}
          title="外层加括号 (...)"
          onClick={() => updateOptions({ wrapParens: !options.wrapParens })}
        >
          外层括号
        </Btn>
        <Btn
          small
          on={options.prefixIn}
          disabled={options.findMissing}
          title="前面附带 col IN (...)（字段留空时仅输出 IN (...)）"
          onClick={() => updateOptions({ prefixIn: !options.prefixIn })}
        >
          前缀 IN
        </Btn>
        <Btn
          small
          on={options.trailingSemicolon}
          title="末尾追加分号 ;"
          onClick={() => updateOptions({ trailingSemicolon: !options.trailingSemicolon })}
        >
          末尾分号
        </Btn>
        <div class="sq-group">
          <Btn
            small
            on={options.layout === "multiline"}
            disabled={options.findMissing}
            title="切换单行紧凑 / 多行换行排版"
            onClick={() =>
              updateOptions({
                layout: options.layout === "compact" ? "multiline" : "compact",
              })
            }
          >
            多行换行
          </Btn>
          <span class="sq-label">每行</span>
          <NumInput
            value={options.itemsPerLine}
            min={1}
            max={50}
            fallback={5}
            disabled={options.layout !== "multiline" || options.findMissing}
            title="多行模式下每行放置几项（可全删后重输）"
            className="sq-w-xs"
            ctx={ctx}
            onChange={(itemsPerLine) => updateOptions({ itemsPerLine })}
          />
        </div>
        <Btn
          small
          on={options.stripInputQuotes}
          title="开启后先剥离输入项自带的首尾单引号/双引号/反引号，再按所选策略包裹"
          onClick={() => updateOptions({ stripInputQuotes: !options.stripInputQuotes })}
        >
          剥离原引号
        </Btn>
        <Btn
          small
          on={options.splitMode === "line"}
          title="开启后仅按换行/逗号/分号切分，保留每项内部的空格（适合含空格的名称）"
          onClick={() =>
            updateOptions({
              splitMode: options.splitMode === "mixed" ? "line" : "mixed",
            })
          }
        >
          保留项内空格
        </Btn>
      </div>

      {/* 第三行：超限分块独立分区 + 进阶联动独立分区 */}
      <div class="sq-bar">
        <div class="sq-group">
          <Btn
            small
            on={options.chunkEnabled}
            disabled={options.findMissing}
            title="超过条数阈值（如 Oracle 1000 条限制）时自动拆分为 (col IN (...) OR col IN (...))"
            onClick={() => updateOptions({ chunkEnabled: !options.chunkEnabled })}
          >
            超限分块
          </Btn>
          <NumInput
            value={options.chunkSize}
            min={1}
            max={50000}
            fallback={1000}
            disabled={!options.chunkEnabled || options.findMissing}
            title="单段 IN 最大项数（可清空重新输入，默认 1000）"
            ctx={ctx}
            onChange={(chunkSize) => updateOptions({ chunkSize })}
          />
        </div>

        <div class="sq-group">
          <Btn
            small
            on={options.preserveOrder}
            title={`按输入顺序附加 ORDER BY（当前方言采用 ${orderStrategyHint}）`}
            onClick={() => updateOptions({ preserveOrder: !options.preserveOrder })}
          >
            <ArrowDownWideNarrow size={13} /> 保序 ({orderStrategyHint})
          </Btn>
          <Btn
            small
            on={options.findMissing}
            title={`使用右上角常驻的「业务表」与「字段」，一键生成虚拟临时表 LEFT JOIN 反查库内缺失项（${missingStrategyHint}）`}
            onClick={() => updateOptions({ findMissing: !options.findMissing })}
          >
            <SearchX size={13} /> 反查缺失 ({missingStrategyHint})
          </Btn>
        </div>
      </div>

      {/* 左右分栏：输入清洗区（带就近粘贴工作流 & 重复项明细抽屉） & 实时 SQL 预览区 */}
      <div class="sq-split">
        <div class="sq-pane">
          <div class="sq-pane-head">
            <span>原始列表输入</span>
            <span class="fx-spacer" />
            <Btn
              small
              title="读取剪贴板内容填入输入框"
              onClick={() => void pasteAndConvert(false)}
            >
              <ClipboardPaste size={13} /> 粘贴
            </Btn>
            <Btn
              small
              primary
              title="一键粘入剪贴板并直接将生成的 SQL 复制回剪贴板"
              onClick={() => void pasteAndConvert(true)}
            >
              <Sparkles size={13} /> 粘贴并复制
            </Btn>
            <Btn
              small
              ghost
              onClick={() => setText(SAMPLE_IDS)}
              title="填入含重复项、混杂分隔符与单引号转义的示例"
            >
              示例
            </Btn>
            <Btn
              small
              ghost
              disabled={!text}
              onClick={() => setText("")}
              title="清空输入"
            >
              <Eraser size={13} /> 清空
            </Btn>
          </div>
          <textarea
            ref={inputRef}
            class="sq-area-clean"
            placeholder={
              "粘贴 ID 或文本列表，支持：\n• 换行 / 空格 / Tab / 英文逗号 , / 中文逗号 ， / 中英文分号 ; ；混杂输入\n• 自动 Trim、过滤空项、处理内部引号转义（如 O'Reilly → 'O''Reilly'）"
            }
            value={text}
            spellcheck={false}
            onInput={(e) => setText((e.target as HTMLTextAreaElement).value)}
            onContextMenu={(e) => {
              if (inputRef.current) {
                menu.open(
                  e,
                  buildTextInputMenu({
                    el: inputRef.current,
                    value: text,
                    onChange: setText,
                    ctx,
                    extra: [
                      {
                        label: "粘贴剪贴板并直接复制 SQL",
                        icon: <Sparkles size={13} />,
                        onClick: () => void pasteAndConvert(true),
                      },
                      {
                        label: "原地去重整理输入列表",
                        icon: <Filter size={13} />,
                        disabled: result.stats.uniqueCount === 0,
                        onClick: dedupeInputInPlace,
                      },
                      {
                        label: "按自然序排列输入项",
                        icon: <ArrowDownAZ size={13} />,
                        disabled: result.stats.rawCount < 2,
                        onClick: sortInputInPlace,
                      },
                      {
                        label: "填入示例数据",
                        icon: <FileText size={13} />,
                        onClick: () => setText(SAMPLE_IDS),
                      },
                    ],
                  }),
                );
              }
            }}
          />

          {/* 可展开的重复项明细抽屉 */}
          {showDupDetail && dupItems.length > 0 && (
            <div class="sq-dup-drawer" onContextMenu={openDupMenu}>
              <div class="sq-dup-head">
                <span>
                  共 <b>{dupItems.length}</b> 种重复值（累计多出{" "}
                  <b>{result.stats.duplicateCount}</b> 次，点击单项可复制）
                </span>
                <span class="fx-spacer" />
                <Btn
                  small
                  ghost
                  onClick={() =>
                    void ctx.copy(
                      dupItems.map((d) => d.value).join("\n"),
                      `已复制 ${dupItems.length} 个重复值`,
                    )
                  }
                >
                  <Copy size={12} /> 复制重复值
                </Btn>
                <Btn
                  small
                  ghost
                  icon
                  title="收起明细"
                  onClick={() => setShowDupDetail(false)}
                >
                  <X size={13} />
                </Btn>
              </div>
              <div class="sq-dup-tags">
                {dupItems.map((d, index) => (
                  <button
                    type="button"
                    key={d.value}
                    style={{ "--i": String(index) }}
                    class="sq-dup-tag"
                    title={`出现 ${d.count} 次（剔除 ${d.removedCount} 次）· 点击复制`}
                    onClick={() => void ctx.copy(d.value, `已复制重复项：${d.value}`)}
                  >
                    <code>{d.value}</code>
                    <em>×{d.count}</em>
                  </button>
                ))}
              </div>
            </div>
          )}

          <div class="sq-pane-foot" onContextMenu={openDupMenu}>
            <span>
              输入 <b>{result.stats.rawCount}</b> 项，去重后{" "}
              <b>{result.stats.uniqueCount}</b> 项
            </span>
            {result.stats.duplicateCount > 0 && (
              <button
                type="button"
                class={`sq-pill sq-pill-btn ${options.dedupe ? "is-ok" : "is-warn"}`}
                title={dupPreviewTip}
                onClick={() => setShowDupDetail((v) => !v)}
              >
                <span>
                  {options.dedupe
                    ? `已去重 ${result.stats.duplicateCount} 项（${dupItems.length} 种）`
                    : `含重复 ${result.stats.duplicateCount} 项（${dupItems.length} 种）`}
                </span>
                {showDupDetail ? <ChevronUp size={12} /> : <ChevronDown size={12} />}
              </button>
            )}
          </div>
        </div>

        <div class="sq-pane">
          <div class="sq-pane-head">
            <span>{options.findMissing ? "反查缺失项 SQL" : "拼接输出"}</span>
            {result.chunkCount > 1 && (
              <span class="sq-pill is-accent">已自动拆为 {result.chunkCount} 段 OR</span>
            )}
            <span class="fx-spacer" />
            <Btn
              small
              ghost
              disabled={!result.sql}
              title="另存为 .sql 文件"
              onClick={() => void ctx.saveAs("in-query.sql", result.sql)}
            >
              <FileDown size={13} />
            </Btn>
            <CopyBtn
              text={result.sql}
              copy={(t) => ctx.copy(t, "已复制 SQL")}
              label="复制结果"
            />
          </div>
          <pre
            class="sq-code"
            onContextMenu={(e) =>
              menu.open(
                e,
                buildSqlOutputMenu({
                  text: result.sql,
                  dialect,
                  ctx,
                  isSql: true,
                  saveFileName: "in-query.sql",
                  onSaveFavorite: (sql) => onSaveFavorite("IN 批量查询片段", sql),
                }),
              )
            }
            dangerouslySetInnerHTML={{
              __html:
                highlighted ||
                '<span class="fx-hint">粘贴或输入列表后，这里实时生成对应数据库方言的 SQL…</span>',
            }}
          />
          <div class="sq-pane-foot">
            <span>
              输出 <b>{result.stats.activeItems.length}</b> 项 · {result.sql.length} 字符
            </span>
            <span class="fx-spacer" />
            <span class="fx-hint">
              {QUOTE_OPTIONS.find((q) => q.value === options.quote)?.hint}
            </span>
          </div>
        </div>
      </div>
    </div>
  );
}
