import { useState } from "preact/hooks";
import { ArrowUpDown, ChevronDown, ChevronRight, Ellipsis, PanelLeft, Plus, SquareKanban, Trash2 } from "lucide-preact";
import { showMenu, showMenuAt, type MenuEntry } from "../../../../src/shared/menu";
import { Btn, Empty } from "../../../../src/features/ui";
import { patchTasks, uid, type List, type Look, type Sort } from "../core/model";
import { defaultsFor, groupsOf, lookOf, search, sortOf, type Group } from "../core/views";
import { emptyTrash, exportMarkdown, setDay } from "../actions";
import { useEnv, type Env } from "../env";
import { store } from "../store";
import { QuickAdd } from "./quickadd";
import { Row } from "./row";
import { Rename, viewName } from "./sidebar";

const SORTS: { value: Sort; label: string }[] = [
  { value: "custom", label: "自定义（可拖动）" },
  { value: "date", label: "按日期" },
  { value: "priority", label: "按优先级" },
  { value: "title", label: "按标题" },
  { value: "created", label: "按创建时间" },
];

function setLook(env: Env, p: Partial<Look>) {
  const id = env.view.startsWith("list:") ? env.view.slice(5) : "";
  store.update((s) =>
    id ? { ...s, lists: s.lists.map((l) => (l.id === id ? { ...l, ...p } : l)) } : { ...s, settings: { ...s.settings, looks: { ...s.settings.looks, [env.view]: { ...s.settings.looks[env.view], ...p } } } },
  );
}

const under = (e: { currentTarget: EventTarget }, entries: MenuEntry[]) => {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
  showMenu({ x: r.left, y: r.bottom + 4 }, entries);
};

// 清单里的分组（看板的列）。
const editList = (id: string, fn: (l: List) => Partial<List>, label: string) => store.update((s) => ({ ...s, lists: s.lists.map((l) => (l.id === id ? { ...l, ...fn(l) } : l)) }), label);

export function Tasks({ query, incoming, toggleSide }: { query: string; incoming?: { value: string }; toggleSide: () => void }) {
  const env = useEnv();
  const { state, today, view } = env;
  const [folded, setFolded] = useState<Record<string, boolean>>({});
  const [renaming, setRenaming] = useState("");
  const [adding, setAdding] = useState("");
  const list = state.lists.find((l) => `list:${l.id}` === view);
  const look = lookOf(state, view);
  const sort = sortOf(state, view);
  const found = query.trim() ? search(state, query) : null;
  const board = !!list && !!look.board && !found;
  const groups: Group[] = found ? [{ key: "found", title: "", tasks: found.slice(0, 200) }] : groupsOf(board ? { ...state, lists: state.lists.map((l) => (l.id === list.id ? { ...l, sort: l.sort === "date" || l.sort === "priority" ? "custom" : l.sort } : l)) } : state, view, today);
  // 看板里「未分组」那一列空了也要在，不然拖不回去。
  if (board && !groups.some((g) => g.key === "")) groups.unshift({ key: "", title: "未分组", tasks: [], drop: { section: "" } });
  const fixed = view === "done" || view === "trash" || !!found;
  const empty = !board && groups.every((g) => !g.tasks.length) && !list?.sections.length;

  const newSection = () => {
    const id = uid();
    editList(list!.id, (l) => ({ sections: [...l.sections, { id, name: "新分组" }], sort: l.sort === "date" || l.sort === "priority" ? "custom" : l.sort }), "新建分组");
    setRenaming(id);
  };
  const sectionMenu = (id: string): MenuEntry[] => {
    const i = list!.sections.findIndex((x) => x.id === id);
    const shift = (d: number) => editList(list!.id, (l) => {
      const next = [...l.sections];
      const [x] = next.splice(i, 1);
      next.splice(i + d, 0, x!);
      return { sections: next };
    }, "移动分组");
    return [
      { label: "在这里添加任务", onSelect: () => setAdding(id) },
      { label: "重命名", onSelect: () => setRenaming(id) },
      { label: board ? "往左移" : "往上移", disabled: i <= 0, onSelect: () => shift(-1) },
      { label: board ? "往右移" : "往下移", disabled: i >= list!.sections.length - 1, onSelect: () => shift(1) },
      "-",
      {
        label: "删除分组", danger: true, confirm: "任务会留下，再点一次",
        onSelect: () => store.update((s) => ({ ...patchTasks(s, s.tasks.filter((t) => t.section === id).map((t) => t.id), () => ({ section: "" })), lists: s.lists.map((l) => (l.id === list!.id ? { ...l, sections: l.sections.filter((x) => x.id !== id) } : l)) }), "删除分组"),
      },
    ];
  };

  const head = (g: Group) => {
    const section = list?.sections.find((x) => x.id === g.key);
    const shut = folded[g.key] ?? !!g.done;
    if (renaming === g.key && section) {
      return <div class="td-group-head"><Rename value={section.name} onDone={(name) => { setRenaming(""); name && editList(list!.id, (l) => ({ sections: l.sections.map((x) => (x.id === g.key ? { ...x, name } : x)) }), "重命名分组"); }} /></div>;
    }
    return (
      <div class={`td-group-head${g.late ? " is-late" : ""}`} onContextMenu={(e) => section && showMenuAt(e, sectionMenu(g.key))}>
        <button type="button" aria-expanded={board && !g.done ? undefined : !shut} onClick={() => setFolded({ ...folded, [g.key]: !shut })} onDblClick={() => section && setRenaming(g.key)}>
          {(!board || g.done) && (shut ? <ChevronRight size={13} /> : <ChevronDown size={13} />)}
          {g.title}
          <small>{g.tasks.length}</small>
        </button>
        {g.late && <button type="button" class="td-link" onClick={() => setDay(g.tasks.map((t) => t.id), today)}>全部推到今天</button>}
        {(section || (board && !g.done)) && <button type="button" class="td-icon" title="添加任务" aria-label={`在「${g.title || "未分组"}」里添加任务`} onClick={() => setAdding(adding === (g.key || "-") ? "" : g.key || "-")}><Plus size={14} /></button>}
        {section && <button type="button" class="td-icon" title="更多" aria-label={`「${g.title}」的更多操作`} onClick={(e) => under(e, sectionMenu(g.key))}><Ellipsis size={14} /></button>}
      </div>
    );
  };
  const body = (g: Group) => (
    <>
      {adding === (g.key || "-") && <QuickAdd compact auto placeholder={`添加到「${g.title || "未分组"}」`} defaults={{ ...defaultsFor(view, today), section: g.key }} />}
      {((board && !g.done) || !(folded[g.key] ?? !!g.done)) && g.tasks.map((t) => <Row key={t.id} task={t} groups={groups} card={board} />)}
    </>
  );

  return (
    <section class="td-main">
      <header class="td-head">
        <button type="button" class="td-icon" title="收起 / 展开侧栏" aria-label="收起或展开侧栏" onClick={toggleSide}><PanelLeft size={16} /></button>
        <h2>{found ? `搜索「${query.trim()}」` : viewName(state, view)}</h2>
        {found && <small>{found.length > 200 ? `${found.length} 个，显示前 200 个` : `${found.length} 个`}</small>}
        <span class="td-grow" />
        {list && !found && <button type="button" class={`td-icon${board ? " is-on" : ""}`} aria-pressed={board} title={board ? "换成列表" : "换成看板"} aria-label="看板" onClick={() => setLook(env, { board: !board })}><SquareKanban size={16} /></button>}
        {!fixed && view !== "today" && view !== "week" && !board && <button type="button" class="td-icon" title={`排序：${SORTS.find((x) => x.value === sort)!.label}`} aria-label="排序" onClick={(e) => under(e, SORTS.map((x) => ({ label: x.label, checked: x.value === sort, onSelect: () => setLook(env, { sort: x.value }) })))}><ArrowUpDown size={15} /></button>}
        {view === "trash" && !empty && <Btn small danger onClick={() => emptyTrash(env)}><Trash2 size={13} /> 清空</Btn>}
        {!found && view !== "trash" && (
          <button
            type="button"
            class="td-icon"
            title="更多"
            aria-label="更多"
            onClick={(e) =>
              under(e, [
                ...(list ? [{ label: "新建分组", onSelect: newSection }] : []),
                ...(view !== "done" ? [{ label: "显示已完成", checked: !look.hideDone, onSelect: () => setLook(env, { hideDone: !look.hideDone }) }] : []),
                { label: "复制成 Markdown", disabled: empty, onSelect: () => exportMarkdown(env, viewName(state, view)) },
              ])
            }
          >
            <Ellipsis size={16} />
          </button>
        )}
      </header>
      {!fixed && <QuickAdd key={view} text={incoming} defaults={defaultsFor(view, today)} placeholder={`添加任务，例如：明天下午3点开会 !高 #工作`} />}
      {empty ? (
        <Blank view={view} found={!!found} />
      ) : board ? (
        <div class="td-board">
          {groups.map((g) => (
            <div key={g.key} class={`td-col${g.done ? " is-done" : ""}`} data-drop={g.done ? undefined : `group:${g.key}`}>
              {head(g.title ? g : { ...g, title: "未分组" })}
              <div class="td-col-body" data-scroll="">{body(g)}</div>
            </div>
          ))}
          <button type="button" class="td-col-add" onClick={newSection}><Plus size={14} /> 新建分组</button>
        </div>
      ) : (
        <div class="td-list" data-scroll="" role="listbox" aria-multiselectable="true" aria-label={viewName(state, view)} tabIndex={0} onClick={(e) => e.target === e.currentTarget && env.setSelected([])}>
          {groups.map((g) => (
            <div key={g.key} class="td-group" data-drop={g.done || fixed ? undefined : `group:${g.key}`}>
              {g.title && head(g)}
              {body(g)}
            </div>
          ))}
        </div>
      )}
    </section>
  );
}

function Blank({ view, found }: { view: string; found: boolean }) {
  if (found) return <Empty title="没有找到" desc="标题、备注、子任务和 #标签 都会找" />;
  if (view === "done") return <Empty title="还没有完成的任务" />;
  if (view === "trash") return <Empty title="垃圾桶是空的" desc="删除的任务在这里保留 30 天" />;
  if (view === "today") return <Empty title="今天没有任务" desc="在上面写一句话就能添加" />;
  return <Empty title="还没有任务" desc="在上面写一句话就能添加，日期、#标签、!优先级、~清单 会自动认出来" />;
}
