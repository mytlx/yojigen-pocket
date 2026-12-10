import {
  Ban, CalendarDays, Check, ClipboardCopy, CopyPlus, Flag, FolderInput, Pencil, Pin, PinOff, RotateCcw, Sun, Sunrise, Tag, Trash2, Undo2,
} from "lucide-preact";
import { pocket } from "../../sdk/pocket";
import type { MenuEntry } from "../../../src/shared/menu";
import { showMenu } from "../../../src/shared/menu";
import { addDays } from "./core/dates";
import { newTask, patchTasks, PRIORITIES, purgeTasks, reorder, restoreTasks, setDone, tagsOf, trashTasks, uid, withDue, type Priority, type State, type Task } from "./core/model";
import { groupsOf, sortOf, toMarkdown, type Group } from "./core/views";
import type { Env } from "./env";
import { store } from "./store";
import { openPop, type Anchor } from "./ui/pop";
import type { Drop } from "./ui/drag";
import { WhenPicker } from "./ui/when";
import { TagEditor } from "./ui/tags";

const named = (s: State, ids: readonly string[]) => (ids.length === 1 ? `「${s.tasks.find((t) => t.id === ids[0])?.title || "无标题"}」` : ` ${ids.length} 个任务`);
export const pick = (s: State, ids: readonly string[]) => ids.map((id) => s.tasks.find((t) => t.id === id)).filter((t): t is Task => !!t);

/** 完成；已经完成的改回没完成。 */
export function toggleDone(env: Env, ids: readonly string[], dropped = false) {
  const tasks = pick(store.state, ids);
  const done = tasks.some((t) => !t.done);
  const repeats = done && tasks.length === 1 && tasks[0]!.repeat;
  store.update((s) => setDone(s, ids, done, new Date(), dropped), done ? "完成" : "取消完成");
  const next = repeats ? store.state.tasks.find((t) => t.id === ids[0]) : undefined;
  env.snack(`${!done ? "改回未完成" : dropped ? "已放弃" : "已完成"}${named(store.state, ids)}${next && !next.done ? `，下一次 ${Number(next.due!.slice(5, 7))}月${Number(next.due!.slice(8))}日` : ""}`, true);
}

export function remove(env: Env, ids: readonly string[]) {
  const name = named(store.state, ids);
  const forever = pick(store.state, ids).every((t) => t.deleted);
  store.update((s) => (forever ? purgeTasks(s, (t) => ids.includes(t.id)) : trashTasks(s, ids, Date.now())), "删除");
  env.setSelected([]);
  env.snack(`${forever ? "彻底删除了" : "已删除"}${name}`, true);
}

export const patch = (ids: readonly string[], fn: (t: Task) => Partial<Task>, label = "修改", slow = false) => store.update((s) => patchTasks(s, ids, fn), label, slow);
export const setPriority = (ids: readonly string[], priority: Priority) => patch(ids, () => ({ priority }));
export const setDay = (ids: readonly string[], due: string | undefined) => patch(ids, (t) => withDue(t, due));

/** 挪到别的清单；分组是清单自己的，换清单就不带了。 */
export function moveTo(env: Env, ids: readonly string[], list: string, section = "") {
  patch(ids, () => ({ list, section }), "移动");
  env.snack(`已移到「${store.state.lists.find((l) => l.id === list)?.name ?? "收集箱"}」`, true);
}

export function add(env: Env, fields: Partial<Task>[]): Task[] {
  const made: Task[] = [];
  store.update((s) => {
    // 一次加几条时，保持给出的顺序。
    let next = s;
    for (const f of [...fields].reverse()) {
      const t = newTask(next, f);
      made.unshift(t);
      next = { ...next, tasks: [...next.tasks, t] };
    }
    return next;
  }, "添加");
  if (fields.length > 1) env.snack(`已添加 ${fields.length} 个任务`, true);
  return made;
}

export function duplicate(env: Env, ids: readonly string[]) {
  const made = pick(store.state, ids).map((t) => ({ ...t, id: uid(), done: undefined, dropped: undefined, created: Date.now(), subs: t.subs.map((x) => ({ ...x, id: uid() })), order: t.order + 1e-3 }));
  store.update((s) => ({ ...s, tasks: [...s.tasks, ...made] }), "创建副本");
  env.setSelected(made.map((t) => t.id));
}

export function undo(env: Env) {
  const label = store.undo();
  env.snack(label ? `已撤销：${label}` : "没有可以撤销的");
}

/** 弹出日期面板，改的是这几个任务。 */
export function openWhen(env: Env, anchor: Anchor, ids: readonly string[]) {
  const first = pick(store.state, ids)[0];
  if (!first) return;
  let touched = false;
  openPop(anchor, () => (
    <WhenPicker
      value={{ due: first.due, time: first.time, remind: first.remind, repeat: first.repeat }}
      today={env.today}
      settings={env.state.settings}
      onChange={(w) => {
        // 一次打开里连着改几下，撤销时一起退回。
        patch(ids, (t) => ({ ...w, snooze: w.due === t.due && w.time === t.time ? t.snooze : undefined }), touched ? "" : "改日期");
        touched = true;
      }}
    />
  ));
}

export function openTags(anchor: Anchor, ids: readonly string[]) {
  openPop(anchor, () => <TagEditor ids={ids} />);
}

const at = (a: Anchor) => {
  if (!(a instanceof Element)) return a;
  const r = a.getBoundingClientRect();
  return { x: r.left, y: r.bottom + 4 };
};

export function listMenu(env: Env, ids: readonly string[]): MenuEntry[] {
  const now = new Set(pick(store.state, ids).map((t) => t.list));
  const only = now.size === 1 ? [...now][0] : undefined;
  return [
    { label: "收集箱", checked: only === "", onSelect: () => moveTo(env, ids, "") },
    ...store.state.lists.filter((l) => !l.archived).map((l) => ({ label: l.name, icon: <i class="td-dot" style={{ background: l.color }} />, checked: only === l.id, onSelect: () => moveTo(env, ids, l.id) })),
  ];
}
export const openMove = (env: Env, anchor: Anchor, ids: readonly string[]) => showMenu(at(anchor), listMenu(env, ids));

export const priorityMenu = (ids: readonly string[], now?: Priority): MenuEntry[] =>
  PRIORITIES.map((p) => ({ label: p.label, icon: <Flag size={14} class={`td-p${p.value}`} />, checked: now === p.value, hint: `Alt ${p.value}`, onSelect: () => setPriority(ids, p.value) }));
export const openPriority = (anchor: Anchor, ids: readonly string[]) => {
  const set = new Set(pick(store.state, ids).map((t) => t.priority));
  showMenu(at(anchor), priorityMenu(ids, set.size === 1 ? [...set][0] : undefined));
};

export function snoozeUntil(env: Env, id: string, ms: number, label: string) {
  patch([id], () => ({ snooze: ms }), "稍后提醒");
  env.snack(`${label}再提醒`, true);
}

/** 任务的右键菜单。几个一起选中时对它们一起生效。 */
export function taskMenu(env: Env, ids: readonly string[], where: Anchor): MenuEntry[] {
  const tasks = pick(store.state, ids);
  const one = tasks.length === 1 ? tasks[0]! : null;
  if (!tasks.length) return [];
  if (tasks.every((t) => t.deleted)) {
    return [
      { label: "还原", icon: <RotateCcw size={14} />, onSelect: () => { store.update((s) => restoreTasks(s, ids), "还原"); env.setSelected([]); env.snack("已还原", true); } },
      { label: "彻底删除", icon: <Trash2 size={14} />, danger: true, confirm: "再点一次彻底删除", onSelect: () => remove(env, ids) },
    ];
  }
  const anchor = where;
  const pinned = tasks.every((t) => t.pinned);
  const done = tasks.every((t) => t.done);
  return [
    ...(one ? [{ label: "编辑", icon: <Pencil size={14} />, hint: "↩", onSelect: () => env.edit(one.id) }] : [{ title: `${tasks.length} 个任务` }]),
    { label: done ? "改回未完成" : "完成", icon: done ? <Undo2 size={14} /> : <Check size={14} />, hint: "空格", onSelect: () => toggleDone(env, ids) },
    ...(done ? [] : [{ label: "放弃", icon: <Ban size={14} />, onSelect: () => toggleDone(env, ids, true) }]),
    "-",
    { label: "今天", icon: <Sun size={14} />, checked: one?.due === env.today || undefined, onSelect: () => setDay(ids, env.today) },
    { label: "明天", icon: <Sunrise size={14} />, checked: one?.due === addDays(env.today, 1) || undefined, onSelect: () => setDay(ids, addDays(env.today, 1)) },
    { label: "日期、提醒、重复…", icon: <CalendarDays size={14} />, onSelect: () => openWhen(env, anchor, ids) },
    "-",
    { label: "优先级…", icon: <Flag size={14} />, onSelect: () => openPriority(anchor, ids) },
    { label: "标签…", icon: <Tag size={14} />, onSelect: () => openTags(anchor, ids) },
    { label: "移到清单…", icon: <FolderInput size={14} />, onSelect: () => openMove(env, anchor, ids) },
    { label: pinned ? "取消置顶" : "置顶", icon: pinned ? <PinOff size={14} /> : <Pin size={14} />, onSelect: () => patch(ids, () => ({ pinned: pinned ? undefined : true }), "置顶") },
    "-",
    { label: "创建副本", icon: <CopyPlus size={14} />, onSelect: () => duplicate(env, ids) },
    { label: "复制内容", icon: <ClipboardCopy size={14} />, onSelect: () => void pocket.ui.copy(tasks.map((t) => (tasks.length > 1 ? `- ${t.title}` : [t.title, t.note].filter(Boolean).join("\n"))).join("\n")) },
    { label: "删除", icon: <Trash2 size={14} />, danger: true, hint: env.mac ? "⌫" : "Del", onSelect: () => remove(env, ids) },
  ];
}

/** 处理任务被拖到某个地方。groups 是现在屏幕上的分组。 */
export function dropTasks(env: Env, ids: readonly string[], d: Drop, groups: Group[] = []) {
  const i = d.to.indexOf(":");
  const kind = d.to.slice(0, i);
  const value = d.to.slice(i + 1);
  if (kind === "day") return setDay(ids, value);
  if (kind === "prio") return setPriority(ids, Number(value) as Priority);
  if (kind === "view") {
    if (value === "today") return setDay(ids, env.today);
    if (value === "inbox") return moveTo(env, ids, "");
    if (value.startsWith("list:")) return moveTo(env, ids, value.slice(5));
    if (value.startsWith("tag:")) return patch(ids, (t) => ({ tags: [...new Set([...t.tags, value.slice(4)])] }), "加标签");
    if (value === "trash") return remove(env, ids);
    return;
  }
  const group = groups.find((g) => (kind === "group" ? g.key === value : g.tasks.some((t) => t.id === value)));
  if (!group || group.done) return;
  store.update((s) => {
    let next = s;
    if (group.drop) next = patchTasks(next, ids, (t) => ("due" in group.drop! ? withDue(t, group.drop.due) : group.drop!));
    if (kind === "task" && !ids.includes(value) && env.view !== "matrix" && sortOf(s, env.view) === "custom") next = reorder(next, ids, group.tasks, value, d.after);
    return next;
  }, "移动");
}
export const canDropOn = (to: string) => !/^view:(week|all|done|calendar|matrix)$/.test(to);

// ---- 清单、分组 ----

export function exportMarkdown(env: Env, title: string) {
  const text = toMarkdown(groupsOf(store.state, env.view, env.today), title);
  void pocket.ui.copy(text, "已复制成 Markdown");
}

export function emptyTrash(env: Env) {
  const n = store.state.tasks.filter((t) => t.deleted).length;
  store.update((s) => purgeTasks(s, (t) => !!t.deleted), "清空垃圾桶");
  env.setSelected([]);
  env.snack(`清掉了 ${n} 个任务`, true);
}

