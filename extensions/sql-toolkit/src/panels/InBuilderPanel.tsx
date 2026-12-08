import { useEffect, useMemo } from "preact/hooks";
import {
  ArrowDownWideNarrow,
  ClipboardPaste,
  Eraser,
  FileDown,
  SearchX,
  Sparkles,
} from "lucide-preact";
import { Btn, CopyBtn, Seg, useFocus } from "../../../../src/features/ui";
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
1002; 1005，1008；
ORD-2026-01  ORD-2026-02
O'Reilly`;

export function InBuilderPanel({
  text,
  setText,
  dialect,
  options,
  updateOptions,
  ctx,
}: {
  text: string;
  setText: (v: string) => void;
  dialect: Dialect;
  options: Omit<InBuilderOptions, "dialect">;
  updateOptions: (patch: Partial<Omit<InBuilderOptions, "dialect">>) => void;
  ctx: ToolkitCtx;
}) {
  const inputRef = useFocus<HTMLTextAreaElement>();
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
      ctx.toast(`已粘入并清洗 ${next.stats.rawCount} 项（去重后 ${next.stats.uniqueCount} 项）`);
    }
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

  const needsColInput =
    options.prefixIn ||
    options.chunkEnabled ||
    options.preserveOrder ||
    options.findMissing;

  return (
    <div class="sq-panel">
      {/* 第一行：引号策略（显式四选一，自动持久化） + 快捷剪贴板工作流 */}
      <div class="sq-bar">
        <span class="sq-label">引号</span>
        <Seg<QuoteStrategy>
          value={options.quote}
          onChange={(quote) => updateOptions({ quote })}
          options={QUOTE_OPTIONS.map((q) => ({ value: q.value, label: q.label }))}
        />
        <span class="fx-spacer" />
        <Btn
          small
          title="读取剪贴板内容并立即清洗转换"
          onClick={() => void pasteAndConvert(false)}
        >
          <ClipboardPaste size={13} /> 粘贴转换
        </Btn>
        <Btn
          small
          primary
          title="一键读取剪贴板、完成拼接并直接把生成好的 SQL 复制回剪贴板"
          onClick={() => void pasteAndConvert(true)}
        >
          <Sparkles size={13} /> 粘贴并复制
        </Btn>
      </div>

      {/* 第二行：清洗、格式与超阈值自动分块 */}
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
          title="前面附带 IN 或 col IN"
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
        {options.layout === "multiline" && !options.findMissing && (
          <label class="fx-inline" title="多行模式下每行放置几项">
            每行
            <input
              type="number"
              min={1}
              max={50}
              class="ui-input sq-input-sm sq-w-num"
              value={options.itemsPerLine}
              onInput={(e) =>
                updateOptions({
                  itemsPerLine: Math.max(
                    1,
                    Math.min(50, Number((e.target as HTMLInputElement).value) || 1),
                  ),
                })
              }
            />
          </label>
        )}
        <Btn
          small
          on={options.stripInputQuotes}
          title="开启后先剥离输入项自带的首尾单/双引号，再按所选引号策略重新包裹"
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

      {/* 第三行：分块阈值 + 进阶联动（保序 ORDER BY / 反查缺失项 LEFT JOIN） */}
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
          {options.chunkEnabled && !options.findMissing && (
            <input
              type="number"
              min={1}
              max={50000}
              title="单段 IN 最大项数（如 Oracle 限制 1000）"
              class="ui-input is-mono sq-input-sm sq-w-num"
              value={options.chunkSize}
              onInput={(e) =>
                updateOptions({
                  chunkSize: Math.max(1, Number((e.target as HTMLInputElement).value) || 1000),
                })
              }
            />
          )}
          {needsColInput && (
            <>
              <span class="sq-label">字段</span>
              <input
                class="ui-input is-mono sq-input-sm sq-w-col"
                placeholder="如 user_id"
                value={options.columnName}
                spellcheck={false}
                onInput={(e) =>
                  updateOptions({ columnName: (e.target as HTMLInputElement).value })
                }
              />
            </>
          )}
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
            title={`一键生成虚拟临时表 LEFT JOIN 业务表 WHERE IS NULL 反查库内缺失项（当前方言采用 ${missingStrategyHint}）`}
            onClick={() => updateOptions({ findMissing: !options.findMissing })}
          >
            <SearchX size={13} /> 反查缺失 ({missingStrategyHint})
          </Btn>
          {options.findMissing && (
            <>
              <span class="sq-label">业务表</span>
              <input
                class="ui-input is-mono sq-input-sm sq-w-tbl"
                placeholder="如 t_order"
                value={options.tableName}
                spellcheck={false}
                onInput={(e) =>
                  updateOptions({ tableName: (e.target as HTMLInputElement).value })
                }
              />
            </>
          )}
        </div>
      </div>

      {/* 左右分栏：输入清洗区 & 实时 SQL 预览区 */}
      <div class="sq-split">
        <div class="sq-pane">
          <div class="sq-pane-head">
            <span>原始列表输入</span>
            <span class="fx-spacer" />
            <Btn small ghost onClick={() => setText(SAMPLE_IDS)} title="填入含混杂分隔符与单引号转义的示例">
              示例
            </Btn>
            <Btn small ghost disabled={!text} onClick={() => setText("")} title="清空输入">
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
          />
          <div class="sq-pane-foot">
            <span>
              输入 <b>{result.stats.rawCount}</b> 项，去重后 <b>{result.stats.uniqueCount}</b> 项
            </span>
            {result.stats.duplicateCount > 0 && (
              <span class={`sq-pill ${options.dedupe ? "is-ok" : "is-warn"}`}>
                {options.dedupe
                  ? `已去重 ${result.stats.duplicateCount} 项`
                  : `含重复 ${result.stats.duplicateCount} 项`}
              </span>
            )}
          </div>
        </div>

        <div class="sq-pane">
          <div class="sq-pane-head">
            <span>
              {options.findMissing ? "反查缺失项 SQL" : "拼接输出"}
            </span>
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
            <CopyBtn text={result.sql} copy={(t) => ctx.copy(t, "已复制 SQL")} label="复制结果" />
          </div>
          <pre
            class="sq-code"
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
