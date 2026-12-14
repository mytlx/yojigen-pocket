import { useState } from "preact/hooks";
import { Archive, CalendarDays, CalendarRange, ChevronDown, ChevronRight, CircleCheck, Grid2x2, Hash, Inbox, Layers, Plus, Search, Settings2, Sun, Trash2, X } from "lucide-preact";
import { pocket } from "../../../sdk/pocket";
import { showMenu, showMenuAt, type MenuEntry } from "../../../../src/shared/menu";
import { COLORS, readState, tagsOf, uid, type Folder, type List, type State } from "../core/model";
import { countIn, type View } from "../core/views";
import { emptyTrash } from "../actions";
import { useEnv } from "../env";
import { store } from "../store";
import { startDrag } from "./drag";
import { openPop } from "./pop";

const SMART: { view: View; name: string; icon: typeof Sun; count?: boolean }[] = [
  { view: "today", name: "今天", icon: Sun, count: true },
  { view: "week", name: "最近 7 天", icon: CalendarRange, count: true },
  { view: "inbox", name: "收集箱", icon: Inbox, count: true },
  { view: "all", name: "全部", icon: Layers, count: true },
  { view: "calendar", name: "日历", icon: CalendarDays },
  { view: "matrix", name: "四象限", icon: Grid2x2 },
];
const ENDS: typeof SMART = [
  { view: "done", name: "已完成", icon: CircleCheck },
  { view: "trash", name: "垃圾桶", icon: Trash2 },
];
export const viewName = (s: State, v: View) =>
  [...SMART, ...ENDS].find((x) => x.view === v)?.name ?? (v.startsWith("tag:") ? `#${v.slice(4)}` : (s.lists.find((l) => `list:${l.id}` === v)?.name ?? "清单"));

/** 名字原地改：回车、失焦确定，Esc 放弃。 */
export function Rename({ value, onDone, placeholder }: { value: string; placeholder?: string; onDone: (name: string | null) => void }) {
  let over = false;
  const end = (v: string | null) => {
    if (over) return;
    over = true;
    onDone(v?.trim() || null);
  };
  return (
    <input
      class="td-rename"
      defaultValue={value}
      placeholder={placeholder}
      ref={(el) => {
        if (el && !el.dataset.seen) {
          el.dataset.seen = "1";
          setTimeout(() => (el.focus(), el.select()), 20);
        }
      }}
      onClick={(e) => e.stopPropagation()}
      onPointerDown={(e) => e.stopPropagation()}
      onBlur={(e) => end(e.currentTarget.value)}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.isComposing) return;
        if (e.key === "Enter") end(e.currentTarget.value);
        if (e.key === "Escape") {
          e.preventDefault();
          end(null);
        }
      }}
    />
  );
}

export function Sidebar({ query, setQuery }: { query: string; setQuery: (q: string) => void }) {
  const env = useEnv();
  const { state, today } = env;
  const [renaming, setRenaming] = useState("");
  const [tagsShut, setTagsShut] = useState(false);
  const [showArchived, setShowArchived] = useState(false);
  const tags = tagsOf(state);
  const archived = state.lists.filter((l) => l.archived);

  const setList = (id: string, p: Partial<List>, label = "改清单") => store.update((s) => ({ ...s, lists: s.lists.map((l) => (l.id === id ? { ...l, ...p } : l)) }), label);
  const setFolder = (id: string, p: Partial<Folder>) => store.update((s) => ({ ...s, folders: s.folders.map((f) => (f.id === id ? { ...f, ...p } : f)) }));
  const newList = (folder = "") => {
    const id = uid();
    store.update((s) => ({ ...s, lists: [...s.lists, { id, name: "新清单", color: COLORS[s.lists.length % COLORS.length]!, folder, sections: [] }] }), "新建清单");
    env.go(`list:${id}`);
    setRenaming(id);
  };
  const newFolder = (withList?: string) => {
    const id = uid();
    store.update((s) => ({ ...s, folders: [...s.folders, { id, name: "新分组" }], lists: s.lists.map((l) => (l.id === withList ? { ...l, folder: id } : l)) }), "新建清单分组");
    setRenaming(id);
  };
  const removeList = (l: List) => {
    const n = state.tasks.filter((t) => t.list === l.id && !t.deleted && !t.done).length;
    // 里面的任务进垃圾桶，还能找回来。
    store.update((s) => ({ ...s, lists: s.lists.filter((x) => x.id !== l.id), tasks: s.tasks.map((t) => (t.list === l.id ? { ...t, list: "", section: "", deleted: t.deleted ?? Date.now() } : t)) }), "删除清单");
    if (env.view === `list:${l.id}`) env.go("inbox");
    env.snack(`已删除清单「${l.name}」${n ? `，里面的 ${n} 个任务在垃圾桶里` : ""}`, true);
  };
  /** 把清单挪到另一个清单前后，或者放进分组。 */
  const dropList = (id: string, to: string, after: boolean) =>
    store.update((s) => {
      const moving = s.lists.find((l) => l.id === id)!;
      const rest = s.lists.filter((l) => l.id !== id);
      if (to.startsWith("folder:")) return { ...s, lists: [...rest, { ...moving, folder: to.slice(7) }] };
      const k = rest.findIndex((l) => l.id === to);
      if (k < 0) return s;
      rest.splice(k + (after ? 1 : 0), 0, { ...moving, folder: rest[k]!.folder });
      return { ...s, lists: rest };
    }, "移动清单");

  const pickColor = (l: List, x: number, y: number) =>
    openPop({ x, y }, () => (
      <div class="td-colors">
        {COLORS.map((c) => <button key={c} type="button" aria-label={c} style={{ background: c }} onClick={(e) => { setList(l.id, { color: c }); e.currentTarget.blur(); }} />)}
      </div>
    ));
  const listMenu = (l: List, x: number, y: number): MenuEntry[] => [
    { label: "重命名", onSelect: () => setRenaming(l.id) },
    { label: "换颜色…", onSelect: () => pickColor(l, x, y) },
    "-",
    ...state.folders.filter((f) => f.id !== l.folder).map((f) => ({ label: `放进「${f.name}」`, onSelect: () => setList(l.id, { folder: f.id }) })),
    ...(l.folder ? [{ label: "移出分组", onSelect: () => setList(l.id, { folder: "" }) }] : []),
    { label: "放进新分组", onSelect: () => newFolder(l.id) },
    "-",
    { label: l.archived ? "取消归档" : "归档", icon: <Archive size={14} />, onSelect: () => setList(l.id, { archived: l.archived ? undefined : true }, "归档") },
    { label: "删除清单", icon: <Trash2 size={14} />, danger: true, confirm: "任务会进垃圾桶，再点一次", onSelect: () => removeList(l) },
  ];
  const folderMenu = (f: Folder): MenuEntry[] => [
    { label: "在这里新建清单", onSelect: () => newList(f.id) },
    { label: "重命名", onSelect: () => setRenaming(f.id) },
    { label: "解散分组", onSelect: () => store.update((s) => ({ ...s, folders: s.folders.filter((x) => x.id !== f.id), lists: s.lists.map((l) => (l.folder === f.id ? { ...l, folder: "" } : l)) }), "解散分组") },
  ];
  const tagMenu = (tag: string): MenuEntry[] => [
    { label: "重命名", onSelect: () => setRenaming(`#${tag}`) },
    { label: "删除标签", danger: true, confirm: "只去掉标签，再点一次", onSelect: () => { store.update((s) => ({ ...s, tasks: s.tasks.map((t) => (t.tags.includes(tag) ? { ...t, tags: t.tags.filter((x) => x !== tag) } : t)) }), "删除标签"); env.view === `tag:${tag}` && env.go("today"); } },
  ];
  const renameTag = (from: string, to: string) => {
    const name = to.replace(/^[#＃]/, "").replace(/\s+/g, "-");
    if (!name || name === from) return;
    store.update((s) => ({ ...s, tasks: s.tasks.map((t) => (t.tags.includes(from) ? { ...t, tags: [...new Set(t.tags.map((x) => (x === from ? name : x)))] } : t)) }), "重命名标签");
    if (env.view === `tag:${from}`) env.go(`tag:${name}`);
  };

  const item = (v: View, name: string, icon: preact.ComponentChildren, count: boolean, extra: Record<string, unknown> = {}) => {
    const n = count ? countIn(state, v, today) : 0;
    return (
      <div key={v} role="button" tabIndex={-1} aria-current={env.view === v && !query ? "page" : undefined} data-view={v} data-drop={`view:${v}`} class={`td-nav${env.view === v && !query ? " is-on" : ""}`} onClick={() => env.go(v)} {...extra}>
        {icon}
        <span class="td-nav-name">{name}</span>
        {n > 0 && <small>{n}</small>}
      </div>
    );
  };
  const listRow = (l: List) =>
    renaming === l.id ? (
      <div key={l.id} class="td-nav is-on"><i class="td-dot" style={{ background: l.color }} /><Rename value={l.name} onDone={(name) => { setRenaming(""); name && setList(l.id, { name }); }} /></div>
    ) : (
      item(`list:${l.id}`, l.name, <i class="td-dot" style={{ background: l.color }} />, !l.archived, {
        "data-list": l.id,
        "data-line": "",
        onDblClick: () => setRenaming(l.id),
        onContextMenu: (e: MouseEvent) => showMenuAt(e, listMenu(l, e.clientX, e.clientY)),
        onPointerDown: (e: PointerEvent) => startDrag(e, l.name, (d) => d.to !== l.id && dropList(l.id, d.to, d.after), "list"),
      })
    );

  const settingsMenu = (): MenuEntry[] => {
    const set = (p: Partial<State["settings"]>) => store.update((s) => ({ ...s, settings: { ...s.settings, ...p } }));
    const st = state.settings;
    return [
      { label: "一周从周日开始", checked: st.firstDay === 7, onSelect: () => set({ firstDay: st.firstDay === 7 ? 1 : 7 }) },
      {
        label: `全天任务 ${st.allDay} 提醒…`,
        onSelect: () =>
          openPop(document.querySelector(".td-side-foot")!, () => (
            <label class="td-when-row">全天任务的提醒时间 <input type="time" class="ui-input" defaultValue={st.allDay} onInput={(e) => e.currentTarget.value && set({ allDay: e.currentTarget.value })} /></label>
          )),
      },
      "-",
      {
        label: "导出备份…",
        onSelect: () => void pocket.fs.saveAs(`待办清单-${today}.json`, JSON.stringify(store.state, null, 1)).then((p) => p && env.snack("已导出备份"), (e: Error) => env.snack(`没有导出：${e.message}`)),
      },
      {
        label: "从备份恢复…",
        onSelect: () =>
          void pocket.fs.pick(["json"]).then((f) => {
            if (!f) return;
            const next = readState(f.text ?? "");
            store.set(next, "从备份恢复");
            env.setSelected([]);
            env.snack(`已恢复成「${f.name}」里的 ${next.tasks.length} 个任务`, true);
          }).catch((e: Error) => env.snack(`没有恢复：${e.message}`)),
      },
      { label: "打开数据文件夹", onSelect: () => void pocket.fs.reveal("") },
    ];
  };

  return (
    <nav class="td-side" aria-label="清单">
      <div class="td-search">
        <Search size={14} />
        <input value={query} data-search="" placeholder="搜索" aria-label="搜索任务" onInput={(e) => setQuery(e.currentTarget.value)} onKeyDown={(e) => { if (e.key === "Escape" && query) { e.preventDefault(); setQuery(""); } }} />
        {query && <button type="button" aria-label="清空" onClick={() => setQuery("")}><X size={12} /></button>}
      </div>
      <div class="td-side-scroll" data-scroll="">
        {SMART.map((x) => item(x.view, x.name, <x.icon size={15} />, !!x.count))}
        <div class="td-side-head" onContextMenu={(e) => showMenuAt(e, [{ label: "新建清单", onSelect: () => newList() }, { label: "新建分组", onSelect: () => newFolder() }])}>
          <span>清单</span>
          <button
            type="button"
            title="新建"
            aria-label="新建清单或分组"
            onClick={(e) => {
              const r = e.currentTarget.getBoundingClientRect();
              showMenu({ x: r.left, y: r.bottom + 2 }, [{ label: "新建清单", onSelect: () => newList() }, { label: "新建分组", onSelect: () => newFolder() }]);
            }}
          >
            <Plus size={14} />
          </button>
        </div>
        {state.lists.length === 0 && <button type="button" class="td-side-empty" onClick={() => newList()}>新建第一个清单</button>}
        {state.lists.filter((l) => !l.archived && !state.folders.some((f) => f.id === l.folder)).map(listRow)}
        {state.folders.map((f) => (
          <div key={f.id} class="td-folder">
            {renaming === f.id ? (
              <div class="td-nav"><Rename value={f.name} onDone={(name) => { setRenaming(""); name && setFolder(f.id, { name }); }} /></div>
            ) : (
              <div role="button" tabIndex={-1} aria-expanded={!f.closed} class="td-nav is-folder" data-list={`folder:${f.id}`} onClick={() => setFolder(f.id, { closed: !f.closed })} onDblClick={() => setRenaming(f.id)} onContextMenu={(e) => showMenuAt(e, folderMenu(f))}>
                {f.closed ? <ChevronRight size={13} /> : <ChevronDown size={13} />}
                <span class="td-nav-name">{f.name}</span>
              </div>
            )}
            {!f.closed && state.lists.filter((l) => l.folder === f.id && !l.archived).map(listRow)}
          </div>
        ))}
        {archived.length > 0 && (
          <>
            <div class="td-nav is-folder" role="button" aria-expanded={showArchived} onClick={() => setShowArchived(!showArchived)}>
              {showArchived ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
              <span class="td-nav-name">已归档</span>
            </div>
            {showArchived && archived.map(listRow)}
          </>
        )}
        {tags.length > 0 && (
          <>
            <div class="td-side-head is-fold" onClick={() => setTagsShut(!tagsShut)}>
              <span>标签</span>
              {tagsShut ? <ChevronRight size={13} /> : <ChevronDown size={13} />}
            </div>
            {!tagsShut &&
              tags.map((t) =>
                renaming === `#${t}` ? (
                  <div key={t} class="td-nav"><Hash size={14} /><Rename value={t} onDone={(name) => { setRenaming(""); name && renameTag(t, name); }} /></div>
                ) : (
                  item(`tag:${t}`, t, <Hash size={14} />, true, { onContextMenu: (e: MouseEvent) => showMenuAt(e, tagMenu(t)) })
                ),
              )}
          </>
        )}
        <div class="td-side-gap" />
        {ENDS.map((x) =>
          item(x.view, x.name, <x.icon size={15} />, false, x.view === "trash" ? { onContextMenu: (e: MouseEvent) => showMenuAt(e, [{ label: "清空垃圾桶", danger: true, confirm: "再点一次清空", disabled: !state.tasks.some((t) => t.deleted), onSelect: () => emptyTrash(env) }]) } : {}),
        )}
      </div>
      <div class="td-side-foot">
        <button
          type="button"
          class="td-icon"
          title="设置与备份"
          aria-label="设置与备份"
          onClick={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            showMenu({ x: r.left, y: r.top - 190 }, settingsMenu());
          }}
        >
          <Settings2 size={15} />
        </button>
      </div>
    </nav>
  );
}
