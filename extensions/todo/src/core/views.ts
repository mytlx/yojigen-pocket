import { addDays, dayLabel, dayOf, diff, WEEK, weekday, parts, type Day } from "./dates";
import { open, PRIORITIES, type Look, type Sort, type State, type Task } from "./model";

/** 现在看的是什么："today" "week" "inbox" "all" "done" "trash" "calendar" "matrix"、"list:<id>"、"tag:<名字>"。 */
export type View = string;

export interface Group {
  key: string;
  title: string;
  tasks: Task[];
  /** 拖进这一组时要改的内容。 */
  drop?: Partial<Pick<Task, "due" | "priority" | "section">>;
  /** 已完成的那一组，默认收起。 */
  done?: boolean;
  late?: boolean;
}

const listOf = (v: View) => (v.startsWith("list:") ? v.slice(5) : v === "inbox" ? "" : null);
const tagOf = (v: View) => (v.startsWith("tag:") ? v.slice(4) : null);

/** 归档的清单里的任务，只在打开那个清单时看得到。 */
const shelved = (s: State) => new Set(s.lists.filter((l) => l.archived).map((l) => l.id));

export function tasksIn(s: State, v: View, today: Day): Task[] {
  const list = listOf(v);
  if (v === "trash") return s.tasks.filter((t) => t.deleted);
  const live = s.tasks.filter((t) => !t.deleted);
  if (list !== null) return live.filter((t) => t.list === list);
  const hidden = shelved(s);
  const seen = live.filter((t) => !hidden.has(t.list));
  const tag = tagOf(v);
  if (tag !== null) return seen.filter((t) => t.tags.includes(tag));
  if (v === "done") return seen.filter((t) => t.done);
  if (v === "today") return seen.filter((t) => (t.done ? dayOf(new Date(t.done)) === today : t.due && t.due <= today));
  if (v === "week") return seen.filter((t) => !t.done && t.due && t.due <= addDays(today, 6));
  return seen;
}

/** 侧栏上的数字：没完成的有几个。 */
export const countIn = (s: State, v: View, today: Day) => tasksIn(s, v, today).filter((t) => v === "trash" || !t.done).length;

export function lookOf(s: State, v: View): Look {
  const id = v.startsWith("list:") ? v.slice(5) : null;
  return (id !== null && s.lists.find((l) => l.id === id)) || s.settings.looks[v] || {};
}
export const sortOf = (s: State, v: View): Sort => lookOf(s, v).sort ?? (v === "today" || v === "week" || v === "all" ? "date" : "custom");

const byOrder = (a: Task, b: Task) => a.order - b.order || a.created - b.created;
const when = (t: Task) => (t.due ? t.due + (t.time ? `T${t.time}` : "T24") : "9999");
const byDate = (a: Task, b: Task) => (when(a) < when(b) ? -1 : when(a) > when(b) ? 1 : b.priority - a.priority || byOrder(a, b));
const compare: Record<Sort, (a: Task, b: Task) => number> = {
  custom: byOrder,
  date: byDate,
  priority: (a, b) => b.priority - a.priority || byDate(a, b),
  title: (a, b) => a.title.localeCompare(b.title, "zh") || byOrder(a, b),
  created: (a, b) => b.created - a.created,
};
export const sortTasks = (tasks: Task[], sort: Sort) => [...tasks].sort((a, b) => Number(!!b.pinned) - Number(!!a.pinned) || compare[sort](a, b));

/** 把一个视图里的任务分好组、排好序。 */
export function groupsOf(s: State, v: View, today: Day): Group[] {
  const tasks = tasksIn(s, v, today);
  const look = lookOf(s, v);
  const sort = sortOf(s, v);
  const out: Group[] = [];
  const add = (key: string, title: string, list: Task[], rest: Partial<Group> = {}) => list.length && out.push({ key, title, tasks: list, ...rest });

  if (v === "trash") {
    add("trash", "", [...tasks].sort((a, b) => b.deleted! - a.deleted!));
    return out;
  }
  if (v === "done") {
    const days = new Map<Day, Task[]>();
    for (const t of [...tasks].sort((a, b) => b.done! - a.done!)) {
      const d = dayOf(new Date(t.done!));
      days.set(d, [...(days.get(d) ?? []), t]);
    }
    for (const [d, list] of days) add(d, dayTitle(d, today), list);
    return out;
  }

  const todo = sortTasks(tasks.filter(open), sort);
  const done = look.hideDone ? [] : tasks.filter((t) => t.done).sort((a, b) => b.done! - a.done!);
  const late = todo.filter((t) => t.due && t.due < today);
  if (v === "today" || v === "week") {
    add("late", "已过期", late, { late: true });
    if (v === "today") add("today", "今天", todo.filter((t) => t.due === today), { drop: { due: today } });
    else for (let i = 0; i < 7; i++) add(addDays(today, i), dayTitle(addDays(today, i), today), todo.filter((t) => t.due === addDays(today, i)), { drop: { due: addDays(today, i) } });
  } else if (sort === "date") {
    const within = (a: number, b: number) => todo.filter((t) => t.due && diff(today, t.due) >= a && diff(today, t.due) <= b);
    add("late", "已过期", late, { late: true });
    add("d0", "今天", within(0, 0), { drop: { due: today } });
    add("d1", "明天", within(1, 1), { drop: { due: addDays(today, 1) } });
    add("d7", "最近 7 天", within(2, 6));
    add("later", "以后", within(7, 1e9));
    add("none", "没有日期", todo.filter((t) => !t.due), { drop: { due: undefined } });
  } else if (sort === "priority") {
    for (const p of PRIORITIES) add(`p${p.value}`, p.label, todo.filter((t) => t.priority === p.value), { drop: { priority: p.value } });
  } else {
    const list = s.lists.find((l) => `list:${l.id}` === v);
    const ids = new Set(list?.sections.map((x) => x.id));
    add("", list?.sections.length ? "未分组" : "", todo.filter((t) => !ids.has(t.section)), list ? { drop: { section: "" } } : {});
    // 空的分组也要画出来，不然没法往里放东西。
    for (const x of list?.sections ?? []) out.push({ key: x.id, title: x.name, tasks: todo.filter((t) => t.section === x.id), drop: { section: x.id } });
  }
  add("done", "已完成", done, { done: true });
  return out;
}

export const dayTitle = (d: Day, today: Day) => {
  const label = dayLabel(d, today);
  const { m, d: n } = parts(d);
  const week = `周${WEEK[weekday(d)]}`;
  return label.startsWith("周") ? `${label} · ${m}月${n}日` : /月/.test(label) ? `${label} · ${week}` : `${label} · ${m}月${n}日 ${week}`;
};

/** 搜索：空格隔开的几个词都要出现（标题、备注、子任务、标签）。没完成的排前面。 */
export function search(s: State, query: string): Task[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return [];
  const hit = s.tasks.filter((t) => {
    if (t.deleted) return false;
    const text = [t.title, t.note, ...t.subs.map((x) => x.title), ...t.tags.map((x) => `#${x}`)].join("\n").toLowerCase();
    return words.every((w) => text.includes(w));
  });
  return [...sortTasks(hit.filter(open), "date"), ...hit.filter((t) => t.done).sort((a, b) => b.done! - a.done!)];
}

/** 在某个视图里新建任务时默认带上的内容。 */
export function defaultsFor(v: View, today: Day): Partial<Task> {
  const list = listOf(v);
  const tag = tagOf(v);
  if (list) return { list };
  if (tag !== null) return { tags: [tag] };
  if (v === "today" || v === "week") return { due: today };
  return {};
}

/** 导出成 Markdown，方便贴到别处。 */
export function toMarkdown(groups: Group[], title: string): string {
  const line = (t: Task) => {
    const bits = [t.title];
    if (t.due) bits.push(`（${t.due}${t.time ? " " + t.time : ""}）`);
    bits.push(...t.tags.map((x) => ` #${x}`));
    return [`- [${t.done ? "x" : " "}] ${bits.join("")}`, ...t.note.split("\n").filter(Boolean).map((l) => `  ${l}`), ...t.subs.map((x) => `  - [${x.done ? "x" : " "}] ${x.title}`)].join("\n");
  };
  return [`# ${title}`, ...groups.filter((g) => g.tasks.length).map((g) => (g.title ? `\n## ${g.title}\n\n` : "\n") + g.tasks.map(line).join("\n"))].join("\n") + "\n";
}
