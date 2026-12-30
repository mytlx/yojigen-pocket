import { useCallback, useEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  ArrowLeft,
  ClipboardPaste,
  Copy,
  CornerDownLeft,
  Pencil,
  Pin,
  Plus,
  Search,
  Settings2,
  TextQuote,
  Trash2,
  X,
} from "lucide-preact";
import { Launcher, Snippets, events, type Field, type Snippet } from "../mygo";
import { showMenuAt } from "../shared/menu";
import { Btn, Empty } from "./ui";
import type { FeatureProps } from "./types";

const quickVars = [
  { token: "{date}", label: "{date}" },
  { token: "{time}", label: "{time}" },
  { token: "{datetime}", label: "{datetime}" },
  { token: "{clipboard}", label: "{clipboard}" },
  { token: "{uuid}", label: "{uuid}" },
  { token: "{input:字段=默认}", label: "{input:…}" },
  { token: "{cursor}", label: "{cursor}" },
];

type Mode = "list" | "form" | "edit";

/**
 * 文本片段工具页：既可在主窗口 / 独立窗口中双栏挑选与预览，也可作为贴边抽屉 / 光标附近快捷浮窗随手唤出。
 * 支持子目录分组筛选、标题与正文搜索、动态参数 {input:...} 原地表单与原地新建/编辑。
 */
export function SnippetsTool({ input, args, ctx }: FeatureProps) {
  const isOverlay = args?.mode === "overlay";
  const [overlayMode, setOverlayMode] = useState(args?.om || "drawer-right");
  const [overlayPinned, setOverlayPinned] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const isCaret = isOverlay && overlayMode === "caret";
  const isDrawer = isOverlay && !isCaret;
  const mac = ctx.platform === "darwin";

  const [query, setQuery] = useState(input);
  const [group, setGroup] = useState("");
  const [groups, setGroups] = useState<string[]>([]);
  const [items, setItems] = useState<Snippet[]>([]);
  const [selectedID, setSelectedID] = useState("");
  const [clickAction, setClickAction] = useState<"double" | "single">("double");
  const [mode, setMode] = useState<Mode>("list");
  const [confirmDel, setConfirmDel] = useState(false);

  // 动态参数表单状态
  const [formTarget, setFormTarget] = useState<Snippet | null>(null);
  const [formFields, setFormFields] = useState<Field[]>([]);
  const [formValues, setFormValues] = useState<Record<string, string>>({});
  const [formCopyOnly, setFormCopyOnly] = useState(false);

  // 原地新建 / 编辑状态
  const [editOldID, setEditOldID] = useState("");
  const [editGroup, setEditGroup] = useState("");
  const [editName, setEditName] = useState("");
  const [editBody, setEditBody] = useState("");
  const [editErr, setEditErr] = useState("");
  const [saving, setSaving] = useState(false);

  const searchRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const bodyRef = useRef<HTMLTextAreaElement>(null);
  const firstFieldRef = useRef<HTMLInputElement>(null);
  const lastIndex = useRef(0);
  const queryRef = useRef(query);
  const groupRef = useRef(group);
  queryRef.current = query;
  groupRef.current = group;

  const load = useCallback(async (q = queryRef.current, g = groupRef.current) => {
    const [nextGroups, nextItems] = await Promise.all([Snippets.groups(), Snippets.list(q, g)]);
    const gs = nextGroups ?? [];
    setGroups(gs);
    if (g && !gs.includes(g)) {
      setGroup("");
      const fallback = await Snippets.list(q, "");
      if (q === queryRef.current) setItems(fallback ?? []);
      return;
    }
    if (q === queryRef.current && g === groupRef.current) {
      setItems(nextItems ?? []);
    }
  }, []);

  useEffect(() => {
    if (args?.om) setOverlayMode(args.om);
  }, [args?.om]);

  useEffect(() => {
    if (isOverlay) void Snippets.overlayPinned().then(setOverlayPinned);
    void Launcher.config().then((c) => {
      setClickAction(c.config.snippets?.clickAction === "single" ? "single" : "double");
    });
    const offRes = events.resultsChanged.on(() => void load());
    const offCfg = events.configChanged.on((c) => {
      setClickAction(c.config.snippets?.clickAction === "single" ? "single" : "double");
    });
    const offOverlay = isOverlay
      ? events.overlayShown.on((e) => {
          setOverlayMode(e.mode || "drawer-right");
          setOverlayPinned(e.pinned);
          setMode("list");
          setConfirmDel(false);
          setSearchOpen(false);
          setQuery("");
          lastIndex.current = 0;
          setSelectedID("");
          void load("", groupRef.current);
          if (listRef.current) listRef.current.scrollTop = 0;
          requestAnimationFrame(() => searchRef.current?.focus());
        })
      : () => {};
    return () => {
      offRes();
      offCfg();
      offOverlay();
    };
  }, [isOverlay, load]);

  useEffect(() => {
    void load(query, group);
  }, [query, group, load]);

  useEffect(() => {
    ctx.remember(query);
  }, [query]);

  useEffect(() => {
    if (mode === "list" && (!isCaret || searchOpen)) {
      requestAnimationFrame(() => searchRef.current?.focus());
    } else if (mode === "form") {
      requestAnimationFrame(() => firstFieldRef.current?.focus());
    }
  }, [mode, isCaret, searchOpen]);

  const index = useMemo(() => {
    if (items.length === 0) return -1;
    const found = items.findIndex((it) => it.id === selectedID);
    if (found >= 0) {
      lastIndex.current = found;
      return found;
    }
    const clamped = Math.min(Math.max(lastIndex.current, 0), items.length - 1);
    lastIndex.current = clamped;
    return clamped;
  }, [items, selectedID]);

  const current = index >= 0 ? items[index] : undefined;

  useEffect(() => {
    if (!current || !listRef.current) return;
    const el = listRef.current.querySelector(`[data-sn-id="${CSS.escape(current.id)}"]`) as HTMLElement | null;
    el?.scrollIntoView({ block: "nearest" });
  }, [current?.id]);

  const runDirect = useCallback(
    async (s: Snippet, copyOnly: boolean, values: Record<string, string> = {}) => {
      try {
        if (copyOnly) {
          await Snippets.copy(s.id, values);
          ctx.toast(`已复制「${s.name}」`);
          return;
        }
        const pasted = await Snippets.paste(s.id, values);
        if (!pasted) ctx.toast(`已复制「${s.name}」`);
      } catch (e) {
        ctx.toast(e instanceof Error ? e.message : String(e), true);
      }
    },
    [ctx],
  );

  const pick = useCallback(
    async (s: Snippet, copyOnly = false) => {
      if (s.hasFields) {
        const fields = (await Snippets.fields(s.id)) ?? [];
        if (fields.length > 0) {
          const defaults: Record<string, string> = {};
          for (const f of fields) defaults[f.name] = f.default ?? "";
          setFormTarget(s);
          setFormFields(fields);
          setFormValues(defaults);
          setFormCopyOnly(copyOnly);
          setMode("form");
          return;
        }
      }
      await runDirect(s, copyOnly);
    },
    [runDirect],
  );

  const submitForm = async () => {
    if (!formTarget) return;
    const target = formTarget;
    const copyOnly = formCopyOnly;
    const vals = { ...formValues };
    setMode("list");
    setFormTarget(null);
    await runDirect(target, copyOnly, vals);
  };

  const openNew = () => {
    setEditOldID("");
    setEditGroup(group);
    setEditName("");
    setEditBody("");
    setEditErr("");
    setConfirmDel(false);
    setMode("edit");
  };

  const openEdit = (s: Snippet) => {
    setEditOldID(s.id);
    setEditGroup(s.group ?? "");
    setEditName(s.name);
    setEditBody(s.body);
    setEditErr("");
    setConfirmDel(false);
    setMode("edit");
  };

  const saveEdit = async () => {
    if (saving) return;
    setSaving(true);
    try {
      const nextID = await Snippets.save(editOldID, editGroup, editName, editBody);
      setEditErr("");
      setMode("list");
      setSelectedID(nextID);
      await load(queryRef.current, groupRef.current);
      ctx.toast(editOldID ? "已保存片段" : "已新建片段");
    } catch (e) {
      setEditErr(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  const deleteSnippet = async (s: Snippet) => {
    try {
      await Snippets.delete(s.id);
      setConfirmDel(false);
      if (mode === "edit") setMode("list");
      await load(queryRef.current, groupRef.current);
      ctx.toast(`已删除「${s.name}」`);
    } catch (e) {
      ctx.toast(e instanceof Error ? e.message : String(e), true);
    }
  };

  const insertVar = (token: string) => {
    const el = bodyRef.current;
    if (!el) {
      setEditBody((prev) => prev + token);
      return;
    }
    const start = el.selectionStart ?? editBody.length;
    const end = el.selectionEnd ?? editBody.length;
    const next = editBody.slice(0, start) + token + editBody.slice(end);
    setEditBody(next);
    requestAnimationFrame(() => {
      el.focus();
      const pos = start + token.length;
      el.setSelectionRange(pos, pos);
    });
  };

  const toggleOverlayPin = () => {
    const next = !overlayPinned;
    setOverlayPinned(next);
    void Snippets.setOverlayPinned(next);
  };

  const openContext = (e: MouseEvent, s: Snippet) => {
    setSelectedID(s.id);
    showMenuAt(e, [
      { label: s.hasFields ? "填写参数并粘贴…" : "粘贴到当前窗口", icon: <ClipboardPaste size={14} />, onSelect: () => void pick(s, false) },
      { label: s.hasFields ? "填写参数并复制…" : "仅复制", icon: <Copy size={14} />, onSelect: () => void pick(s, true) },
      "-",
      { label: "编辑片段", icon: <Pencil size={14} />, onSelect: () => openEdit(s) },
      { label: "删除", icon: <Trash2 size={14} />, danger: true, onSelect: () => void deleteSnippet(s) },
    ]);
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return;
      const mod = mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;

      if (e.key === "Escape") {
        if (mode !== "list") {
          e.preventDefault();
          setMode("list");
          setConfirmDel(false);
          return;
        }
        if (query || searchOpen) {
          e.preventDefault();
          setQuery("");
          setSearchOpen(false);
          return;
        }
        e.preventDefault();
        ctx.close();
        return;
      }

      if (mode === "list") {
        if (mod && e.key.toLowerCase() === "n") {
          e.preventDefault();
          openNew();
          return;
        }
        if (mod && e.key.toLowerCase() === "f") {
          e.preventDefault();
          setSearchOpen(true);
          requestAnimationFrame(() => searchRef.current?.focus());
          return;
        }
        if (e.key === "ArrowDown" && items.length > 0) {
          e.preventDefault();
          const next = (index + 1) % items.length;
          lastIndex.current = next;
          setSelectedID(items[next]!.id);
          return;
        }
        if (e.key === "ArrowUp" && items.length > 0) {
          e.preventDefault();
          const next = (index - 1 + items.length) % items.length;
          lastIndex.current = next;
          setSelectedID(items[next]!.id);
          return;
        }
        if (e.key === "Enter" && current) {
          e.preventDefault();
          void pick(current, mod);
          return;
        }
        // 光标浮窗未展开搜索时，直接打字即进入搜索
        if (isCaret && !searchOpen && e.key.length === 1 && !mod && !e.altKey && !e.metaKey && !e.ctrlKey) {
          const target = e.target as HTMLElement | null;
          if (!target || (target.tagName !== "INPUT" && target.tagName !== "TEXTAREA")) {
            setSearchOpen(true);
            setQuery((prev) => prev + e.key);
            e.preventDefault();
            requestAnimationFrame(() => searchRef.current?.focus());
          }
        }
      } else if (mode === "edit" && mod && e.key === "Enter") {
        e.preventDefault();
        void saveEdit();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [mode, mac, query, searchOpen, items, index, current, isCaret, ctx, pick, editOldID, editGroup, editName, editBody, saving]);

  const caretSearching = isCaret && (searchOpen || !!query);

  const searchInput = (
    <input
      ref={searchRef}
      class="sn-search-input"
      value={query}
      placeholder="搜索名称、分组或正文…"
      spellcheck={false}
      onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
    />
  );

  const renderGroupTabs = (cls: string) =>
    groups.length > 0 && (
      <div class={cls} role="tablist" style={{ "--app-region": "no-drag" } as Record<string, string>}>
        <button
          type="button"
          role="tab"
          aria-selected={group === ""}
          class={`sn-tab${group === "" ? " is-on" : ""}`}
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => setGroup("")}
        >
          全部
        </button>
        {groups.map((g) => (
          <button
            key={g}
            type="button"
            role="tab"
            aria-selected={group === g}
            class={`sn-tab${group === g ? " is-on" : ""}`}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => setGroup(g)}
          >
            {g}
          </button>
        ))}
      </div>
    );

  const renderCard = (s: Snippet, compact = false) => {
    const active = current?.id === s.id;
    const summary = s.body.trim().replace(/\s+/g, " ") || "（空内容）";
    return (
      <button
        key={s.id}
        type="button"
        data-sn-id={s.id}
        class={`sn-card${compact ? " is-compact" : ""}${active ? " is-active" : ""}`}
        onClick={() => {
          setSelectedID(s.id);
          if (isOverlay && clickAction === "single") {
            void pick(s, false);
          }
        }}
        onDblClick={() => {
          if (!isOverlay || clickAction === "double") {
            void pick(s, false);
          }
        }}
        onContextMenu={(e) => openContext(e, s)}
      >
        <div class="sn-card-head">
          <strong class="sn-card-title">{s.name}</strong>
          {!group && s.group && <span class="sn-badge">{s.group}</span>}
          {s.hasFields && <span class="sn-badge is-accent">参数</span>}
          {s.hasCursor && <span class="sn-badge">光标</span>}
        </div>
        <div class="sn-card-body">{summary}</div>
      </button>
    );
  };

  // --- 动态参数原地填写表单 ---
  const renderFormView = () => (
    <form
      class="sn-subview"
      onSubmit={(e) => {
        e.preventDefault();
        void submitForm();
      }}
    >
      <div class="sn-sub-head" style={isCaret ? ({ "--app-region": "drag" } as Record<string, string>) : undefined}>
        <Btn small ghost icon title="返回列表（Esc）" onClick={() => setMode("list")}>
          <ArrowLeft size={14} />
        </Btn>
        <strong>{formTarget?.name}</strong>
        <span class="fx-spacer" />
        <span class="sn-hint">{formCopyOnly ? "填写后复制" : "填写后粘贴"}</span>
      </div>
      <div class="sn-form-fields">
        {formFields.map((f, i) => (
          <label class="sn-field" key={f.name}>
            <span>{f.label}</span>
            <input
              ref={i === 0 ? firstFieldRef : undefined}
              class="ui-input"
              value={formValues[f.name] ?? ""}
              placeholder={f.default || `输入${f.label}`}
              onInput={(e) => {
                const v = (e.target as HTMLInputElement).value;
                setFormValues((prev) => ({ ...prev, [f.name]: v }));
              }}
            />
          </label>
        ))}
      </div>
      <div class="sn-sub-foot">
        <Btn small ghost onClick={() => setMode("list")}>
          取消
        </Btn>
        <span class="fx-spacer" />
        <button type="submit" class="ui-btn is-small is-primary q-press">
          <CornerDownLeft size={13} />
          {formCopyOnly ? "复制" : "粘贴到当前窗口"}
        </button>
      </div>
    </form>
  );

  // --- 原地新建 / 编辑 ---
  const renderEditView = () => (
    <div class="sn-subview">
      <div class="sn-sub-head" style={isCaret ? ({ "--app-region": "drag" } as Record<string, string>) : undefined}>
        <Btn small ghost icon title="返回列表（Esc）" onClick={() => setMode("list")}>
          <ArrowLeft size={14} />
        </Btn>
        <strong>{editOldID ? "编辑文本片段" : "新建文本片段"}</strong>
        <span class="fx-spacer" />
        {editOldID &&
          (confirmDel ? (
            <span class="fx-inline">
              <Btn
                small
                danger
                onClick={() => {
                  const s = items.find((x) => x.id === editOldID);
                  if (s) void deleteSnippet(s);
                }}
              >
                确认删除
              </Btn>
              <Btn small ghost onClick={() => setConfirmDel(false)}>
                取消
              </Btn>
            </span>
          ) : (
            <Btn small ghost icon title="删除该片段" onClick={() => setConfirmDel(true)}>
              <Trash2 size={14} />
            </Btn>
          ))}
      </div>
      <div class="sn-edit-meta">
        <input
          class="ui-input"
          value={editName}
          placeholder="片段名称"
          spellcheck={false}
          autoFocus
          onInput={(e) => {
            setEditName((e.target as HTMLInputElement).value);
            setEditErr("");
          }}
        />
        <input
          class="ui-input"
          list="sn-group-options"
          value={editGroup}
          placeholder="分组（可选）"
          spellcheck={false}
          onInput={(e) => {
            setEditGroup((e.target as HTMLInputElement).value);
            setEditErr("");
          }}
        />
        <datalist id="sn-group-options">
          {groups.map((g) => (
            <option key={g} value={g} />
          ))}
        </datalist>
      </div>
      <textarea
        ref={bodyRef}
        class="ui-textarea sn-edit-body"
        value={editBody}
        placeholder="输入片段内容，支持下方变量快捷插入…"
        spellcheck={false}
        onInput={(e) => setEditBody((e.target as HTMLTextAreaElement).value)}
      />
      <div class="sn-vars">
        {quickVars.map((v) => (
          <button key={v.token} type="button" class="sn-var" title={`插入 ${v.token}`} onClick={() => insertVar(v.token)}>
            {v.label}
          </button>
        ))}
      </div>
      <div class="sn-sub-foot">
        <span class={editErr ? "sn-err" : "sn-hint"}>{editErr || `${mac ? "⌘" : "Ctrl+"}Enter 保存`}</span>
        <span class="fx-inline">
          <Btn small ghost onClick={() => setMode("list")}>
            取消
          </Btn>
          <Btn small primary disabled={saving} onClick={() => void saveEdit()}>
            {saving ? "保存中…" : "保存"}
          </Btn>
        </span>
      </div>
    </div>
  );

  // --- 顶栏 ---
  const renderTopbar = () => {
    if (isCaret) {
      return (
        <div class="sn-ov-bar is-caret" style={{ "--app-region": "drag" } as Record<string, string>}>
          {caretSearching ? (
            <label
              class="sn-ov-search-wrap is-active"
              style={{ "--app-region": "no-drag" } as Record<string, string>}
            >
              <Search size={13} />
              {searchInput}
              <button
                type="button"
                class="sn-ov-btn"
                title="清空搜索"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  setQuery("");
                  setSearchOpen(false);
                }}
              >
                <X size={12} />
              </button>
            </label>
          ) : (
            <>
              {groups.length > 0 ? (
                renderGroupTabs("sn-tabs is-caret")
              ) : (
                <span class="sn-ov-title">
                  <TextQuote size={13} />
                  文本片段
                </span>
              )}
              <span class="fx-spacer" />
            </>
          )}
          <div class="sn-ov-actions" style={{ "--app-region": "no-drag" } as Record<string, string>}>
            {!caretSearching && (
              <button
                type="button"
                class="sn-ov-btn"
                title="搜索"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  setSearchOpen(true);
                  requestAnimationFrame(() => searchRef.current?.focus());
                }}
              >
                <Search size={13} />
              </button>
            )}
            <button type="button" class="sn-ov-btn" title="新建片段" onMouseDown={(e) => e.preventDefault()} onClick={openNew}>
              <Plus size={14} />
            </button>
            <button
              type="button"
              class={`sn-ov-btn${overlayPinned ? " is-on" : ""}`}
              title={overlayPinned ? "取消钉住" : "临时钉住（失焦与粘贴后保持显示）"}
              onMouseDown={(e) => e.preventDefault()}
              onClick={toggleOverlayPin}
            >
              <Pin size={13} />
            </button>
            <button type="button" class="sn-ov-btn" title="文本片段设置" onMouseDown={(e) => e.preventDefault()} onClick={() => ctx.openSettings("snippets")}>
              <Settings2 size={13} />
            </button>
            <button type="button" class="sn-ov-btn" title="关闭（Esc）" onMouseDown={(e) => e.preventDefault()} onClick={() => void Snippets.hideOverlay()}>
              <X size={13} />
            </button>
          </div>
        </div>
      );
    }

    if (isDrawer) {
      return (
        <div class="sn-ov-bar is-drawer">
          <div class="sn-ov-top">
            <label class="fx-search sn-ov-search">
              <Search size={13} />
              {searchInput}
            </label>
            <div class="sn-ov-actions">
              <button type="button" class="sn-ov-btn" title="新建片段" onMouseDown={(e) => e.preventDefault()} onClick={openNew}>
                <Plus size={14} />
              </button>
              <button
                type="button"
                class={`sn-ov-btn${overlayPinned ? " is-on" : ""}`}
                title={overlayPinned ? "取消钉住" : "临时钉住（失焦与粘贴后保持显示）"}
                onMouseDown={(e) => e.preventDefault()}
                onClick={toggleOverlayPin}
              >
                <Pin size={13} />
              </button>
              <button type="button" class="sn-ov-btn" title="文本片段设置" onMouseDown={(e) => e.preventDefault()} onClick={() => ctx.openSettings("snippets")}>
                <Settings2 size={13} />
              </button>
              <button type="button" class="sn-ov-btn" title="关闭（Esc）" onMouseDown={(e) => e.preventDefault()} onClick={() => void Snippets.hideOverlay()}>
                <X size={13} />
              </button>
            </div>
          </div>
          {renderGroupTabs("sn-tabs is-drawer")}
        </div>
      );
    }

    return (
      <div class="fx-toolbar">
        <label class="fx-search">
          <Search size={15} />
          {searchInput}
        </label>
        {renderGroupTabs("sn-tabs")}
        <Btn small primary onClick={openNew}>
          <Plus size={14} />
          新建
        </Btn>
        <Btn small ghost icon title="文本片段设置" onClick={() => ctx.openSettings("snippets")}>
          <Settings2 size={14} />
        </Btn>
      </div>
    );
  };

  return (
    <div class={`pk-feature sn${isOverlay ? " is-overlay" : ""}${isCaret ? " is-caret" : ""}${isDrawer ? " is-drawer" : ""}`}>
      {mode === "list" && renderTopbar()}
      {mode === "form" && renderFormView()}
      {mode === "edit" && renderEditView()}
      {mode === "list" &&
        (isOverlay ? (
          <div class="sn-list" ref={listRef}>
            {items.length === 0 ? (
              <Empty
                title={query ? "没有匹配的片段" : "还没有文本片段"}
                desc={query ? "换个关键词试试" : "点右上角「+」新建第一条"}
              />
            ) : (
              items.map((s) => renderCard(s, false))
            )}
          </div>
        ) : (
          <div class="sn-split">
            <div class="sn-list sn-pane-list" ref={listRef}>
              {items.length === 0 ? (
                <Empty
                  title={query ? "没有匹配的片段" : "还没有文本片段"}
                  desc={query ? "换个关键词试试" : "点上方「新建」创建第一条"}
                />
              ) : (
                items.map((s) => renderCard(s, true))
              )}
            </div>
            <div class="sn-preview">
              {current ? (
                <>
                  <div class="sn-preview-head">
                    <div class="sn-preview-title">
                      <strong>{current.name}</strong>
                      {current.group && <span class="sn-badge">{current.group}</span>}
                      {current.hasFields && <span class="sn-badge is-accent">动态参数</span>}
                      {current.hasCursor && <span class="sn-badge">光标定位</span>}
                    </div>
                    <span class="fx-inline">
                      <Btn small primary onClick={() => void pick(current, false)}>
                        <ClipboardPaste size={13} />
                        粘贴
                      </Btn>
                      <Btn small ghost onClick={() => void pick(current, true)}>
                        <Copy size={13} />
                        复制
                      </Btn>
                      <Btn small ghost icon title="编辑" onClick={() => openEdit(current)}>
                        <Pencil size={13} />
                      </Btn>
                      <Btn small ghost icon title="删除" onClick={() => void deleteSnippet(current)}>
                        <Trash2 size={13} />
                      </Btn>
                    </span>
                  </div>
                  <pre class="sn-preview-body">{current.body || "（空内容）"}</pre>
                </>
              ) : (
                <Empty title="未选中片段" desc="从左侧选择一条，或点「新建」创建模板" />
              )}
            </div>
          </div>
        ))}
    </div>
  );
}
