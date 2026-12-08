import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  BookmarkPlus,
  ClipboardPaste,
  Code2,
  Eraser,
  FileDown,
  FileText,
  Minimize2,
  Sparkles,
  Undo2,
  Wand2,
} from "lucide-preact";
import { Btn, CopyBtn, Seg } from "../../../../src/features/ui";
import {
  buildSqlOutputMenu,
  buildTextInputMenu,
  useContextMenu,
} from "../components/ContextMenu";
import { highlightSQL, type Dialect } from "../core/dialect";
import {
  DEFAULT_DDL_OPTIONS,
  formatSqlSafe,
  generateFromDdl,
  minifySql,
  parseCreateTableDdl,
  restoreOrmLogs,
  SAMPLE_CREATE_TABLE_DDL,
  SAMPLE_MYBATIS_LOG,
  transformSqlCodeOrXml,
  type DdlGenerateOptions,
  type DdlOutputTarget,
  type EscapeTransformMode,
} from "../core/logAndDdl";
import type { ToolkitCtx } from "../host";

export type LogDdlSubTab = "log" | "format" | "ddl";

export function LogAndDdlPanel({
  dialect,
  initialSubTab,
  initialText,
  onSaveFavorite,
  ctx,
}: {
  dialect: Dialect;
  initialSubTab?: LogDdlSubTab;
  initialText?: string;
  onSaveFavorite: (title: string, sql: string) => void;
  ctx: ToolkitCtx;
}) {
  const [subTab, setSubTab] = useState<LogDdlSubTab>(initialSubTab ?? "log");
  const menu = useContextMenu();

  const logAreaRef = useRef<HTMLTextAreaElement>(null);
  const fmtAreaRef = useRef<HTMLTextAreaElement>(null);
  const ddlAreaRef = useRef<HTMLTextAreaElement>(null);
  const aliasInputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (initialSubTab) setSubTab(initialSubTab);
  }, [initialSubTab]);

  // --- 4A: MyBatis 日志还原状态 ---
  const [logInput, setLogInput] = useState(
    initialSubTab === "log" && initialText ? initialText : "",
  );
  const [logPrettify, setLogPrettify] = useState(true);

  // --- 4B: SQL 格式化与转义反转义状态（带多步撤销栈） ---
  const [fmtText, setFmtText] = useState(
    initialSubTab === "format" && initialText ? initialText : "",
  );
  const [fmtHistory, setFmtHistory] = useState<string[]>([]);

  // --- 4C: CREATE TABLE DDL 解析状态 ---
  const [ddlInput, setDdlInput] = useState(
    initialSubTab === "ddl" && initialText ? initialText : "",
  );
  const [ddlOpts, setDdlOpts] = useState<Omit<DdlGenerateOptions, "dialect">>(() => {
    const { dialect: _, ...rest } = DEFAULT_DDL_OPTIONS;
    return rest;
  });

  useEffect(() => {
    if (!initialText) return;
    if (initialSubTab === "ddl") setDdlInput(initialText);
    else if (initialSubTab === "format") setFmtText(initialText);
    else setLogInput(initialText);
  }, [initialText, initialSubTab]);

  useEffect(() => {
    ctx.remember(subTab === "log" ? logInput : subTab === "format" ? fmtText : ddlInput);
  }, [subTab, logInput, fmtText, ddlInput, ctx]);

  const logResult = useMemo(
    () => restoreOrmLogs(logInput, { dialect, prettify: logPrettify }),
    [logInput, dialect, logPrettify],
  );

  const applyFmtOp = (fn: (s: string) => string, toastLabel?: string) => {
    if (!fmtText.trim()) return;
    const next = fn(fmtText);
    if (next === fmtText) {
      if (toastLabel) ctx.toast(`${toastLabel}（内容无变化）`);
      return;
    }
    setFmtHistory((h) => [...h.slice(-25), fmtText]);
    setFmtText(next);
    if (toastLabel) ctx.toast(toastLabel);
  };

  const fmtActions: { label: string; title: string; run: () => void }[] = [
    {
      label: "SQL 美化 (大写)",
      title: "按当前所选数据库方言格式化 SQL，关键字转大写",
      run: () => applyFmtOp((s) => formatSqlSafe(s, dialect, "upper"), "已格式化 SQL"),
    },
    {
      label: "SQL 美化 (小写)",
      title: "按当前所选数据库方言格式化 SQL，关键字转小写",
      run: () => applyFmtOp((s) => formatSqlSafe(s, dialect, "lower"), "已格式化 SQL（小写）"),
    },
    {
      label: "单行压缩",
      title: "剥离注释并折叠多余换行与空白（自动保留 /*+ Hint */）",
      run: () => applyFmtOp(minifySql, "已压缩为单行 SQL"),
    },
    {
      label: "XML 清理反转义",
      title: "清理 MyBatis Mapper 中的 <![CDATA[...]]>、&lt;、&gt; 与包裹标签，还原纯 SQL",
      run: () =>
        applyFmtOp((s) => transformSqlCodeOrXml(s, "xml-unescape"), "已清理 MyBatis XML 转义"),
    },
    {
      label: "转 XML 安全实体",
      title: "将 SQL 中的 <、<=、<> 转为 &lt; &gt;（自动保留 <if>、<where>、<foreach> 等标签）",
      run: () =>
        applyFmtOp((s) => transformSqlCodeOrXml(s, "xml-escape" as EscapeTransformMode), "已转为 MyBatis XML 实体"),
    },
    {
      label: "包裹 CDATA",
      title: "使用 <![CDATA[ ... ]]> 包裹 SQL 片段",
      run: () => applyFmtOp((s) => transformSqlCodeOrXml(s, "xml-cdata"), "已包裹 CDATA"),
    },
    {
      label: "转 Java 字符串",
      title: "转为 Java 多行 + 拼接字符串字面量",
      run: () => applyFmtOp((s) => transformSqlCodeOrXml(s, "java-encode"), "已转为 Java 字符串"),
    },
    {
      label: "转 Go 字符串",
      title: "转为 Go 反引号原生字符串字面量",
      run: () => applyFmtOp((s) => transformSqlCodeOrXml(s, "go-encode"), "已转为 Go 字符串"),
    },
    {
      label: "代码字符串反转义",
      title: "从 Java / Go / JS 拼接字符串或 Text Block 中提取纯 SQL",
      run: () =>
        applyFmtOp((s) => transformSqlCodeOrXml(s, "code-unescape"), "已从代码字符串提取纯 SQL"),
    },
  ];

  const parsedDdl = useMemo(() => parseCreateTableDdl(ddlInput), [ddlInput]);
  const ddlOutput = useMemo(() => {
    if (!parsedDdl) return "";
    return generateFromDdl(parsedDdl, { ...ddlOpts, dialect });
  }, [parsedDdl, ddlOpts, dialect]);

  const updateDdl = (patch: Partial<Omit<DdlGenerateOptions, "dialect">>) =>
    setDdlOpts((prev) => ({ ...prev, ...patch }));

  const ddlExt = { select: "sql", typescript: "ts", java: "java", go: "go" }[ddlOpts.target];
  const ddlFileName = `${parsedDdl?.tableName || "model"}.${ddlExt}`;

  return (
    <div class="sq-panel">
      <div class="sq-bar">
        <Seg<LogDdlSubTab>
          value={subTab}
          onChange={setSubTab}
          options={[
            { value: "log", label: "MyBatis / ORM 日志还原" },
            { value: "format", label: "格式化 & 代码/XML 转义" },
            { value: "ddl", label: "DDL 解析转 SELECT / 实体" },
          ]}
        />
        <span class="fx-spacer" />

        {subTab === "log" && (
          <>
            <Btn
              small
              on={logPrettify}
              title="还原参数后自动调用对应方言美化排版"
              onClick={() => setLogPrettify(!logPrettify)}
            >
              <Wand2 size={13} /> 自动美化
            </Btn>
            <Btn
              small
              onClick={() =>
                void ctx.readClipboard().then((t) => {
                  if (!t.trim()) ctx.toast("剪贴板为空", true);
                  else setLogInput(t);
                })
              }
            >
              <ClipboardPaste size={13} /> 粘贴日志
            </Btn>
            <Btn small ghost onClick={() => setLogInput(SAMPLE_MYBATIS_LOG)}>
              示例
            </Btn>
            <Btn small ghost disabled={!logInput} onClick={() => setLogInput("")}>
              <Eraser size={13} /> 清空
            </Btn>
          </>
        )}

        {subTab === "format" && (
          <>
            <Btn
              small
              onClick={() =>
                void ctx.readClipboard().then((t) => {
                  if (!t.trim()) ctx.toast("剪贴板为空", true);
                  else {
                    setFmtHistory((h) => (fmtText ? [...h.slice(-25), fmtText] : h));
                    setFmtText(t);
                  }
                })
              }
            >
              <ClipboardPaste size={13} /> 粘贴
            </Btn>
            <Btn
              small
              ghost
              disabled={fmtHistory.length === 0}
              title="撤销上一步转换"
              onClick={() => {
                setFmtText(fmtHistory[fmtHistory.length - 1] ?? fmtText);
                setFmtHistory((h) => h.slice(0, -1));
              }}
            >
              <Undo2 size={13} /> 撤销
            </Btn>
            <Btn
              small
              ghost
              disabled={!fmtText}
              onClick={() => {
                setFmtHistory((h) => [...h.slice(-25), fmtText]);
                setFmtText("");
              }}
            >
              <Eraser size={13} /> 清空
            </Btn>
          </>
        )}

        {subTab === "ddl" && (
          <>
            <Btn
              small
              onClick={() =>
                void ctx.readClipboard().then((t) => {
                  if (!t.trim()) ctx.toast("剪贴板为空", true);
                  else setDdlInput(t);
                })
              }
            >
              <ClipboardPaste size={13} /> 粘贴 DDL
            </Btn>
            <Btn small ghost onClick={() => setDdlInput(SAMPLE_CREATE_TABLE_DDL)}>
              示例
            </Btn>
            <Btn small ghost disabled={!ddlInput} onClick={() => setDdlInput("")}>
              <Eraser size={13} /> 清空
            </Btn>
          </>
        )}
      </div>

      {/* 子工具 1：MyBatis / ORM 日志还原 */}
      {subTab === "log" && (
        <div class="sq-split">
          <div class="sq-pane">
            <div class="sq-pane-head">
              <span>ORM 控制台日志（含 Preparing 与 Parameters）</span>
            </div>
            <textarea
              ref={logAreaRef}
              class="sq-area-clean"
              placeholder={
                "粘贴包含 Preparing: 与 Parameters: 的日志片段（支持一次粘贴多条 SQL 日志连续还原）：\n==>  Preparing: SELECT * FROM user WHERE id = ? AND name = ?\n==> Parameters: 101(Long), 张三(String)"
              }
              value={logInput}
              spellcheck={false}
              onInput={(e) => setLogInput((e.target as HTMLTextAreaElement).value)}
              onContextMenu={(e) => {
                if (logAreaRef.current) {
                  menu.open(
                    e,
                    buildTextInputMenu({
                      el: logAreaRef.current,
                      value: logInput,
                      onChange: setLogInput,
                      ctx,
                      extra: [
                        {
                          label: "粘贴日志并直接复制还原后 SQL",
                          icon: <Sparkles size={13} />,
                          onClick: () =>
                            void ctx.readClipboard().then((clip) => {
                              if (!clip.trim()) {
                                ctx.toast("剪贴板为空", true);
                                return;
                              }
                              setLogInput(clip);
                              const r = restoreOrmLogs(clip, { dialect, prettify: logPrettify });
                              if (r.sql) void ctx.copy(r.sql, "已粘入日志并复制还原后的 SQL");
                            }),
                        },
                        {
                          label: "填入 MyBatis 日志示例",
                          icon: <FileText size={13} />,
                          onClick: () => setLogInput(SAMPLE_MYBATIS_LOG),
                        },
                      ],
                    }),
                  );
                }
              }}
            />
            <div class="sq-pane-foot">
              <span class="fx-hint">
                自动识别类型后缀（String/Long/Timestamp/Boolean/null）并安全处理字符串内逗号与引号
              </span>
            </div>
          </div>

          <div class="sq-pane">
            <div class="sq-pane-head">
              <span>还原后可执行 SQL</span>
              {logResult.blocks.length > 0 && (
                <span class="sq-pill is-ok">
                  还原 {logResult.blocks.length} 条 · 共{" "}
                  {logResult.blocks.reduce((s, b) => s + b.paramCount, 0)} 个参数
                </span>
              )}
              <span class="fx-spacer" />
              <Btn
                small
                ghost
                disabled={!logResult.sql}
                title="存入 SQL 收藏夹"
                onClick={() => onSaveFavorite("日志还原 SQL", logResult.sql)}
              >
                <BookmarkPlus size={13} /> 收藏
              </Btn>
              <CopyBtn
                text={logResult.sql}
                copy={(t) => ctx.copy(t, "已复制还原后的可执行 SQL")}
                label="复制 SQL"
              />
            </div>
            {logResult.error ? (
              <div class="fx-pad fx-error-text">{logResult.error}</div>
            ) : (
              <pre
                class="sq-code"
                onContextMenu={(e) =>
                  menu.open(
                    e,
                    buildSqlOutputMenu({
                      text: logResult.sql,
                      dialect,
                      ctx,
                      isSql: true,
                      saveFileName: "restored.sql",
                      onSaveFavorite: (sql) => onSaveFavorite("日志还原 SQL", sql),
                    }),
                  )
                }
                dangerouslySetInnerHTML={{
                  __html:
                    highlightSQL(logResult.sql) ||
                    '<span class="fx-hint">粘贴日志后立即拼合还原完整可执行 SQL…</span>',
                }}
              />
            )}
            {logResult.blocks.some((b) => b.warning) && (
              <div class="sq-pane-foot">
                <span class="sq-pill is-warn">
                  {logResult.blocks.find((b) => b.warning)?.warning}
                </span>
              </div>
            )}
          </div>
        </div>
      )}

      {/* 子工具 2：SQL 格式化、压缩与代码/XML 转义反转义 */}
      {subTab === "format" && (
        <>
          <div class="fx-chips">
            {fmtActions.map((act) => (
              <button
                type="button"
                class="fx-chip"
                key={act.label}
                disabled={!fmtText.trim()}
                title={act.title}
                onClick={act.run}
              >
                {act.label}
              </button>
            ))}
          </div>
          <div class="sq-split">
            <div class="sq-pane">
              <div class="sq-pane-head">
                <span>编辑区（点击上方胶囊或右键一键转换，支持多步撤销）</span>
              </div>
              <textarea
                ref={fmtAreaRef}
                class="sq-area-clean"
                placeholder={
                  "粘贴 SQL、MyBatis XML 片段（含 &lt; &gt; 或 <![CDATA[...]]>）、或 Java / Go 拼接字符串…"
                }
                value={fmtText}
                spellcheck={false}
                onInput={(e) => setFmtText((e.target as HTMLTextAreaElement).value)}
                onContextMenu={(e) => {
                  if (fmtAreaRef.current) {
                    menu.open(
                      e,
                      buildTextInputMenu({
                        el: fmtAreaRef.current,
                        value: fmtText,
                        onChange: (next) => {
                          if (fmtText) setFmtHistory((h) => [...h.slice(-25), fmtText]);
                          setFmtText(next);
                        },
                        ctx,
                        extra: [
                          {
                            label: "SQL 美化格式化（大写关键字）",
                            icon: <Wand2 size={13} />,
                            disabled: !fmtText.trim(),
                            onClick: () =>
                              applyFmtOp((s) => formatSqlSafe(s, dialect, "upper"), "已格式化 SQL"),
                          },
                          {
                            label: "单行压缩 SQL",
                            icon: <Minimize2 size={13} />,
                            disabled: !fmtText.trim(),
                            onClick: () => applyFmtOp(minifySql, "已压缩为单行 SQL"),
                          },
                          {
                            label: "清理 MyBatis XML 转义与 CDATA",
                            icon: <Code2 size={13} />,
                            disabled: !fmtText.trim(),
                            onClick: () =>
                              applyFmtOp(
                                (s) => transformSqlCodeOrXml(s, "xml-unescape"),
                                "已清理 MyBatis XML 转义",
                              ),
                          },
                          {
                            label: "从代码字符串反转义提取纯 SQL",
                            icon: <Code2 size={13} />,
                            disabled: !fmtText.trim(),
                            onClick: () =>
                              applyFmtOp(
                                (s) => transformSqlCodeOrXml(s, "code-unescape"),
                                "已提取纯 SQL",
                              ),
                          },
                          {
                            label: "撤销上一步转换",
                            icon: <Undo2 size={13} />,
                            disabled: fmtHistory.length === 0,
                            onClick: () => {
                              setFmtText(fmtHistory[fmtHistory.length - 1] ?? fmtText);
                              setFmtHistory((h) => h.slice(0, -1));
                            },
                          },
                        ],
                      }),
                    );
                  }
                }}
              />
              <div class="sq-pane-foot">
                <span>
                  {fmtText.length} 字符 · {fmtText ? fmtText.split("\n").length : 0} 行
                </span>
                <span class="fx-spacer" />
                <Btn
                  small
                  ghost
                  disabled={!fmtText.trim()}
                  onClick={() => onSaveFavorite("格式化 SQL 片段", fmtText)}
                >
                  <BookmarkPlus size={13} /> 存入收藏夹
                </Btn>
              </div>
            </div>

            <div class="sq-pane">
              <div class="sq-pane-head">
                <span>语法高亮预览</span>
                <span class="fx-spacer" />
                <CopyBtn
                  text={fmtText}
                  copy={(t) => ctx.copy(t, "已复制结果")}
                  label="复制内容"
                />
              </div>
              <pre
                class="sq-code"
                onContextMenu={(e) =>
                  menu.open(
                    e,
                    buildSqlOutputMenu({
                      text: fmtText,
                      dialect,
                      ctx,
                      isSql: true,
                      saveFileName: "formatted.sql",
                      onSaveFavorite: (sql) => onSaveFavorite("格式化 SQL 片段", sql),
                    }),
                  )
                }
                dangerouslySetInnerHTML={{
                  __html:
                    highlightSQL(fmtText) ||
                    '<span class="fx-hint">右侧实时高亮显示当前结果…</span>',
                }}
              />
            </div>
          </div>
        </>
      )}

      {/* 子工具 3：CREATE TABLE DDL 解析 */}
      {subTab === "ddl" && (
        <>
          <div class="sq-bar">
            <Seg<DdlOutputTarget>
              value={ddlOpts.target}
              onChange={(target) => updateDdl({ target })}
              options={[
                { value: "select", label: "全字段 SELECT" },
                { value: "typescript", label: "TypeScript interface" },
                { value: "java", label: "Java Entity" },
                { value: "go", label: "Go Struct" },
              ]}
            />
            {ddlOpts.target === "select" && (
              <>
                <label class="fx-inline">
                  表别名
                  <input
                    ref={aliasInputRef}
                    class="ui-input is-mono sq-input-sm sq-w-num"
                    placeholder="如 t"
                    value={ddlOpts.tableAlias}
                    spellcheck={false}
                    onInput={(e) =>
                      updateDdl({ tableAlias: (e.target as HTMLInputElement).value })
                    }
                    onContextMenu={(e) => {
                      if (aliasInputRef.current) {
                        menu.open(
                          e,
                          buildTextInputMenu({
                            el: aliasInputRef.current,
                            value: ddlOpts.tableAlias,
                            onChange: (v) => updateDdl({ tableAlias: v }),
                            ctx,
                          }),
                        );
                      }
                    }}
                  />
                </label>
                <Btn
                  small
                  on={ddlOpts.selectCamelAlias}
                  onClick={() => updateDdl({ selectCamelAlias: !ddlOpts.selectCamelAlias })}
                >
                  AS camelCase 别名
                </Btn>
              </>
            )}
            {ddlOpts.target === "typescript" && (
              <>
                <Btn
                  small
                  on={ddlOpts.tsCamelCase}
                  onClick={() => updateDdl({ tsCamelCase: !ddlOpts.tsCamelCase })}
                >
                  转 camelCase 属性
                </Btn>
                <Btn
                  small
                  on={ddlOpts.tsBigIntAsString}
                  title="避免 JS Number 超过 53 位安全整数导致雪花 ID 精度丢失"
                  onClick={() => updateDdl({ tsBigIntAsString: !ddlOpts.tsBigIntAsString })}
                >
                  BIGINT 转 string
                </Btn>
              </>
            )}
            {ddlOpts.target === "java" && (
              <Btn
                small
                on={ddlOpts.javaLombok}
                onClick={() => updateDdl({ javaLombok: !ddlOpts.javaLombok })}
              >
                Lombok @Data
              </Btn>
            )}
            {ddlOpts.target === "go" && (
              <>
                <Btn
                  small
                  on={ddlOpts.goGormTag}
                  onClick={() => updateDdl({ goGormTag: !ddlOpts.goGormTag })}
                >
                  附带 gorm 标签
                </Btn>
                <Btn
                  small
                  on={ddlOpts.goNullablePointer}
                  onClick={() =>
                    updateDdl({ goNullablePointer: !ddlOpts.goNullablePointer })
                  }
                >
                  可空列用指针 *T
                </Btn>
              </>
            )}
          </div>

          <div class="sq-split">
            <div class="sq-pane">
              <div class="sq-pane-head">
                <span>CREATE TABLE 建表语句（支持四库 DDL 及 COMMENT ON COLUMN）</span>
              </div>
              <textarea
                ref={ddlAreaRef}
                class="sq-area-clean"
                placeholder="粘贴 CREATE TABLE ... 建表 DDL 语句"
                value={ddlInput}
                spellcheck={false}
                onInput={(e) => setDdlInput((e.target as HTMLTextAreaElement).value)}
                onContextMenu={(e) => {
                  if (ddlAreaRef.current) {
                    menu.open(
                      e,
                      buildTextInputMenu({
                        el: ddlAreaRef.current,
                        value: ddlInput,
                        onChange: setDdlInput,
                        ctx,
                        extra: [
                          {
                            label: "填入 CREATE TABLE 示例",
                            icon: <FileText size={13} />,
                            onClick: () => setDdlInput(SAMPLE_CREATE_TABLE_DDL),
                          },
                        ],
                      }),
                    );
                  }
                }}
              />
              <div class="sq-pane-foot">
                {parsedDdl ? (
                  <>
                    <span class="sq-pill is-ok">表 {parsedDdl.tableName}</span>
                    <span>共 {parsedDdl.columns.length} 个字段</span>
                    {parsedDdl.tableComment && (
                      <span class="fx-hint">· {parsedDdl.tableComment}</span>
                    )}
                  </>
                ) : (
                  <span class="fx-hint">
                    {ddlInput.trim()
                      ? "未能识别合法的 CREATE TABLE (...) 结构"
                      : "粘贴建表 DDL，一键提取全字段查询与多语言模型定义"}
                  </span>
                )}
              </div>
            </div>

            <div class="sq-pane">
              <div class="sq-pane-head">
                <span>
                  {
                    {
                      select: "全字段 SELECT 查询",
                      typescript: "TypeScript 类型定义",
                      java: "Java Entity 实体类",
                      go: "Go Struct 结构体",
                    }[ddlOpts.target]
                  }
                </span>
                <span class="fx-spacer" />
                <Btn
                  small
                  ghost
                  disabled={!ddlOutput}
                  title="另存为文件"
                  onClick={() => void ctx.saveAs(ddlFileName, ddlOutput)}
                >
                  <FileDown size={13} />
                </Btn>
                <CopyBtn
                  text={ddlOutput}
                  copy={(t) => ctx.copy(t, "已复制生成代码")}
                  label="复制代码"
                />
              </div>
              <pre
                class="sq-code"
                onContextMenu={(e) =>
                  menu.open(
                    e,
                    buildSqlOutputMenu({
                      text: ddlOutput,
                      dialect,
                      ctx,
                      isSql: ddlOpts.target === "select",
                      saveFileName: ddlFileName,
                      onSaveFavorite:
                        ddlOpts.target === "select"
                          ? (sql) =>
                              onSaveFavorite(
                                `查询 ${parsedDdl?.tableName || "表"} 全字段`,
                                sql,
                              )
                          : undefined,
                    }),
                  )
                }
                dangerouslySetInnerHTML={{
                  __html:
                    ddlOpts.target === "select"
                      ? highlightSQL(ddlOutput) ||
                        '<span class="fx-hint">等待解析 DDL…</span>'
                      : ddlOutput
                        ? ddlOutput.replace(/[&<>]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;" })[c]!)
                        : '<span class="fx-hint">等待解析 DDL…</span>',
                }}
              />
            </div>
          </div>
        </>
      )}
    </div>
  );
}
