import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  Check,
  CopyPlus,
  Edit3,
  Pin,
  Plus,
  RotateCcw,
  Search,
  Trash2,
  X,
} from "lucide-preact";
import { Btn, CopyBtn, Empty } from "../../../../src/features/ui";
import { DIALECTS, highlightSQL, type Dialect } from "../core/dialect";
import {
  createFavoriteId,
  extractSqlVariables,
  renderFavoriteSql,
  type SqlFavorite,
} from "../core/favorites";
import type { ToolkitCtx } from "../host";

interface DraftFavorite {
  id?: string;
  title: string;
  category: string;
  tagsText: string;
  dialect: Dialect | "all";
  sql: string;
}

export function FavoritesPanel({
  favorites,
  onSaveList,
  selectedId,
  onSelectId,
  ctx,
}: {
  favorites: SqlFavorite[];
  onSaveList: (next: SqlFavorite[]) => void;
  selectedId: string;
  onSelectId: (id: string) => void;
  ctx: ToolkitCtx;
}) {
  const [query, setQuery] = useState("");
  const [catFilter, setCatFilter] = useState("全部");
  const [editing, setEditing] = useState<DraftFavorite | null>(null);
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null);
  const [showRawTpl, setShowRawTpl] = useState(false);
  const sqlEditorRef = useRef<HTMLTextAreaElement>(null);

  const categories = useMemo(() => {
    const set = new Set<string>();
    for (const f of favorites) {
      if (f.category.trim()) set.add(f.category.trim());
    }
    return ["全部", ...Array.from(set)];
  }, [favorites]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return [...favorites]
      .sort((a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)) || b.updatedAt - a.updatedAt)
      .filter((f) => {
        if (catFilter !== "全部" && f.category !== catFilter) return false;
        if (!q) return true;
        return (
          f.title.toLowerCase().includes(q) ||
          f.category.toLowerCase().includes(q) ||
          f.sql.toLowerCase().includes(q) ||
          f.tags.some((t) => t.toLowerCase().includes(q))
        );
      });
  }, [favorites, catFilter, query]);

  const active = useMemo(
    () =>
      favorites.find((f) => f.id === selectedId) ??
      filtered[0] ??
      favorites[0] ??
      null,
    [favorites, filtered, selectedId],
  );

  useEffect(() => {
    if (active && active.id !== selectedId) {
      onSelectId(active.id);
    }
  }, [active, selectedId, onSelectId]);

  const variables = useMemo(
    () => (active ? extractSqlVariables(active.sql) : []),
    [active],
  );

  const renderedSql = useMemo(
    () => (active ? renderFavoriteSql(active.sql, active.values ?? {}) : ""),
    [active],
  );

  const updateVarValue = (varName: string, val: string) => {
    if (!active) return;
    const next = favorites.map((f) =>
      f.id === active.id
        ? { ...f, values: { ...f.values, [varName]: val } }
        : f,
    );
    onSaveList(next);
  };

  const resetVariables = () => {
    if (!active) return;
    const defaults: Record<string, string> = {};
    for (const v of variables) {
      if (v.defaultValue) defaults[v.name] = v.defaultValue;
    }
    const next = favorites.map((f) =>
      f.id === active.id ? { ...f, values: defaults } : f,
    );
    onSaveList(next);
    ctx.toast("已恢复默认变量值");
  };

  const startCreate = () => {
    setEditing({
      title: "",
      category: catFilter !== "全部" ? catFilter : "日常排查",
      tagsText: "",
      dialect: "all",
      sql: "SELECT *\nFROM {{table_name:t_order}}\nWHERE id = {{id:1001}};",
    });
  };

  const startEdit = (f: SqlFavorite) => {
    setEditing({
      id: f.id,
      title: f.title,
      category: f.category,
      tagsText: f.tags.join(", "),
      dialect: f.dialect,
      sql: f.sql,
    });
  };

  const commitEdit = () => {
    if (!editing) return;
    const title = editing.title.trim() || "未命名 SQL 模板";
    const sql = editing.sql.trim();
    if (!sql) {
      ctx.toast("SQL 模板内容不能为空", true);
      return;
    }
    const category = editing.category.trim() || "未分类";
    const tags = editing.tagsText
      .split(/[,，\s]+/)
      .map((t) => t.trim())
      .filter(Boolean);
    const extracted = extractSqlVariables(sql);

    if (editing.id) {
      const next = favorites.map((f) => {
        if (f.id !== editing.id) return f;
        const mergedValues = { ...f.values };
        for (const v of extracted) {
          if (mergedValues[v.name] === undefined && v.defaultValue) {
            mergedValues[v.name] = v.defaultValue;
          }
        }
        return {
          ...f,
          title,
          category,
          tags,
          dialect: editing.dialect,
          sql,
          values: mergedValues,
          updatedAt: Date.now(),
        };
      });
      onSaveList(next);
      onSelectId(editing.id);
      ctx.toast("已更新 SQL 收藏");
    } else {
      const id = createFavoriteId();
      const initialValues: Record<string, string> = {};
      for (const v of extracted) {
        if (v.defaultValue) initialValues[v.name] = v.defaultValue;
      }
      const created: SqlFavorite = {
        id,
        title,
        category,
        tags,
        dialect: editing.dialect,
        sql,
        values: initialValues,
        pinned: false,
        updatedAt: Date.now(),
      };
      onSaveList([created, ...favorites]);
      onSelectId(id);
      ctx.toast("已新增 SQL 收藏");
    }
    setEditing(null);
  };

  const togglePin = (f: SqlFavorite) => {
    onSaveList(
      favorites.map((x) => (x.id === f.id ? { ...x, pinned: !x.pinned } : x)),
    );
  };

  const duplicateFav = (f: SqlFavorite) => {
    const copy: SqlFavorite = {
      ...f,
      id: createFavoriteId(),
      title: `${f.title} (副本)`,
      pinned: false,
      updatedAt: Date.now(),
    };
    onSaveList([copy, ...favorites]);
    onSelectId(copy.id);
    ctx.toast("已创建副本");
  };

  const removeFav = (id: string) => {
    const rest = favorites.filter((x) => x.id !== id);
    onSaveList(rest);
    setConfirmDelete(null);
    if (selectedId === id && rest[0]) {
      onSelectId(rest[0].id);
    }
    ctx.toast("已删除收藏项");
  };

  const insertPlaceholder = () => {
    if (!editing) return;
    const el = sqlEditorRef.current;
    const snippet = "{{var_name:default}}";
    if (!el) {
      setEditing({ ...editing, sql: editing.sql + snippet });
      return;
    }
    const start = el.selectionStart;
    const end = el.selectionEnd;
    const nextSql = editing.sql.slice(0, start) + snippet + editing.sql.slice(end);
    setEditing({ ...editing, sql: nextSql });
    requestAnimationFrame(() => {
      el.focus();
      el.setSelectionRange(start + 2, start + 10);
    });
  };

  return (
    <div class="sq-panel">
      <div class="sq-fav-layout">
        {/* 左侧列表与搜索筛选栏 */}
        <div class="sq-fav-side">
          <div class="sq-bar">
            <div style={{ position: "relative", flex: 1, display: "flex" }}>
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
                style={{ paddingLeft: "27px !important", width: "100%" }}
                placeholder="搜索收藏标题 / 标签 / SQL…"
                value={query}
                onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
              />
            </div>
            <Btn small primary onClick={startCreate} title="新建动态变量 SQL 模板">
              <Plus size={13} /> 新建
            </Btn>
          </div>

          <div class="fx-chips">
            {categories.map((cat) => (
              <button
                type="button"
                key={cat}
                class={`fx-chip${catFilter === cat ? " sq-chip-on" : ""}`}
                onClick={() => setCatFilter(cat)}
              >
                {cat}
              </button>
            ))}
          </div>

          <div class="sq-fav-list">
            {filtered.length === 0 ? (
              <div class="fx-pad fx-meta" style={{ textAlign: "center" }}>
                没有匹配的 SQL 收藏
              </div>
            ) : (
              filtered.map((f) => {
                const vCount = extractSqlVariables(f.sql).length;
                return (
                  <button
                    type="button"
                    key={f.id}
                    class={`sq-fav-item${active?.id === f.id && !editing ? " is-on" : ""}`}
                    onClick={() => {
                      setEditing(null);
                      setConfirmDelete(null);
                      onSelectId(f.id);
                    }}
                  >
                    <div class="sq-fav-item-top">
                      {f.pinned && <Pin size={12} style={{ color: "var(--accent)", flex: "none" }} />}
                      <span class="sq-fav-item-title">{f.title}</span>
                    </div>
                    <div class="sq-fav-item-meta">
                      <span class="sq-pill">{f.category}</span>
                      {f.dialect !== "all" && (
                        <span class="sq-pill is-accent">
                          {DIALECTS.find((d) => d.value === f.dialect)?.short ?? f.dialect}
                        </span>
                      )}
                      {vCount > 0 && <span class="sq-pill is-ok">{`{{${vCount}}}`}</span>}
                    </div>
                  </button>
                );
              })
            )}
          </div>
        </div>

        {/* 右侧：编辑表单 或 动态变量实时渲染预览 */}
        <div class="sq-pane">
          {editing ? (
            <>
              <div class="sq-pane-head">
                <span>{editing.id ? "编辑 SQL 收藏模板" : "新建 SQL 收藏模板"}</span>
                <span class="fx-spacer" />
                <Btn small onClick={insertPlaceholder} title="在光标处插入 {{变量名:默认值}} 占位符">
                  + 插入 {"{{变量}}"}
                </Btn>
                <Btn small ghost onClick={() => setEditing(null)}>
                  <X size={13} /> 取消
                </Btn>
                <Btn small primary onClick={commitEdit}>
                  <Check size={13} /> 保存
                </Btn>
              </div>
              <div class="fx-pad" style={{ display: "flex", flexDirection: "column", gap: "8px", flex: 1, minHeight: 0 }}>
                <div class="sq-form-grid">
                  <input
                    class="ui-input sq-input-sm"
                    placeholder="模板标题（如：按租户与日期排查异常订单）"
                    value={editing.title}
                    onInput={(e) =>
                      setEditing({ ...editing, title: (e.target as HTMLInputElement).value })
                    }
                  />
                  <input
                    class="ui-input sq-input-sm"
                    placeholder="分类（如：日常排查）"
                    value={editing.category}
                    onInput={(e) =>
                      setEditing({ ...editing, category: (e.target as HTMLInputElement).value })
                    }
                  />
                  <select
                    class="ui-select sq-input-sm"
                    value={editing.dialect}
                    onChange={(e) =>
                      setEditing({
                        ...editing,
                        dialect: (e.target as HTMLSelectElement).value as Dialect | "all",
                      })
                    }
                  >
                    <option value="all">通用方言</option>
                    {DIALECTS.map((d) => (
                      <option key={d.value} value={d.value}>
                        {d.label}
                      </option>
                    ))}
                  </select>
                </div>
                <input
                  class="ui-input sq-input-sm"
                  placeholder="标签（多个标签用逗号或空格分隔，如：订单, 分页, 线上排查）"
                  value={editing.tagsText}
                  onInput={(e) =>
                    setEditing({ ...editing, tagsText: (e.target as HTMLInputElement).value })
                  }
                />
                <textarea
                  ref={sqlEditorRef}
                  class="ui-area is-mono fx-grow-1"
                  placeholder={
                    "编写 SQL 模板，使用 {{变量名}} 或 {{变量名:默认值}} 声明动态参数：\nSELECT * FROM {{table:t_order}} WHERE status = '{{status:PAID}}' LIMIT {{limit:50}};"
                  }
                  value={editing.sql}
                  spellcheck={false}
                  onInput={(e) =>
                    setEditing({ ...editing, sql: (e.target as HTMLTextAreaElement).value })
                  }
                />
                <div class="fx-meta">
                  已识别动态变量：
                  {extractSqlVariables(editing.sql).length > 0
                    ? extractSqlVariables(editing.sql)
                        .map((v) => ` {{${v.name}}}`)
                        .join(" ·")
                    : " 暂无（在 SQL 中写入 {{变量名}} 即可自动生成参数表单）"}
                </div>
              </div>
            </>
          ) : active ? (
            <>
              <div class="sq-pane-head">
                <span style={{ fontWeight: 700, color: "var(--text)" }}>{active.title}</span>
                <span class="sq-pill">{active.category}</span>
                {active.tags.map((t) => (
                  <span class="sq-pill" key={t}>
                    #{t}
                  </span>
                ))}
                <span class="fx-spacer" />
                <Btn
                  small
                  ghost
                  on={Boolean(active.pinned)}
                  title={active.pinned ? "取消置顶" : "置顶该模板"}
                  onClick={() => togglePin(active)}
                >
                  <Pin size={13} />
                </Btn>
                <Btn small ghost title="编辑模板" onClick={() => startEdit(active)}>
                  <Edit3 size={13} />
                </Btn>
                <Btn small ghost title="复制一份模板副本" onClick={() => duplicateFav(active)}>
                  <CopyPlus size={13} />
                </Btn>
                {confirmDelete === active.id ? (
                  <>
                    <Btn small danger onClick={() => removeFav(active.id)}>
                      确认删除
                    </Btn>
                    <Btn small ghost onClick={() => setConfirmDelete(null)}>
                      取消
                    </Btn>
                  </>
                ) : (
                  <Btn
                    small
                    ghost
                    title="删除模板"
                    onClick={() => setConfirmDelete(active.id)}
                  >
                    <Trash2 size={13} />
                  </Btn>
                )}
              </div>

              {/* 动态变量自动生成的输入表单 */}
              {variables.length > 0 && (
                <div class="sq-vars-box">
                  <div class="sq-bar">
                    <span class="sq-label" style={{ fontWeight: 600 }}>
                      动态参数（实时替换预览，自动记忆上次输入）
                    </span>
                    <span class="fx-spacer" />
                    <Btn small ghost onClick={resetVariables} title="重置为模板默认值">
                      <RotateCcw size={12} /> 重置参数
                    </Btn>
                  </div>
                  <div class="sq-vars-grid">
                    {variables.map((v) => (
                      <label class="sq-var-field" key={v.name}>
                        <span>{`{{${v.name}}}`}</span>
                        <input
                          class="ui-input is-mono sq-input-sm"
                          placeholder={v.defaultValue || `输入 ${v.name}`}
                          value={active.values?.[v.name] ?? ""}
                          spellcheck={false}
                          onInput={(e) =>
                            updateVarValue(v.name, (e.target as HTMLInputElement).value)
                          }
                        />
                      </label>
                    ))}
                  </div>
                </div>
              )}

              <pre
                class="sq-code"
                dangerouslySetInnerHTML={{
                  __html: highlightSQL(showRawTpl ? active.sql : renderedSql),
                }}
              />

              <div class="sq-pane-foot">
                <Btn
                  small
                  on={showRawTpl}
                  onClick={() => setShowRawTpl(!showRawTpl)}
                  title="切换查看替换后 SQL 或原始 {{变量}} 模板"
                >
                  {showRawTpl ? "查看替换结果" : "查看原始模板"}
                </Btn>
                <span class="fx-spacer" />
                <CopyBtn
                  text={active.sql}
                  copy={(t) => ctx.copy(t, "已复制原始 SQL 模板")}
                  label="复制模板"
                />
                <CopyBtn
                  text={renderedSql}
                  copy={(t) => ctx.copy(t, "已复制替换后的可执行 SQL")}
                  label="复制可执行 SQL"
                />
              </div>
            </>
          ) : (
            <Empty
              title="还没有 SQL 收藏模板"
              desc="将常用的排查、订正、统计 SQL 存下来，用 {{变量名}} 占位即可随时填参一键复制"
            >
              <Btn small primary onClick={startCreate}>
                <Plus size={14} /> 新建第一条 SQL 模板
              </Btn>
            </Empty>
          )}
        </div>
      </div>
    </div>
  );
}
