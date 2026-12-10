import { addDays, at, dayLabel, dayOf, validDay, validTime, type Day } from "./dates";
import { following, nextDue, type Repeat } from "./repeat";

export type Priority = 0 | 1 | 2 | 3;
export const PRIORITIES: { value: Priority; label: string }[] = [
  { value: 3, label: "高优先级" },
  { value: 2, label: "中优先级" },
  { value: 1, label: "低优先级" },
  { value: 0, label: "无优先级" },
];

export interface Sub {
  id: string;
  title: string;
  done?: boolean;
}

export interface Task {
  id: string;
  title: string;
  note: string;
  /** 所在清单，空是收集箱。 */
  list: string;
  /** 清单里的分组（看板里的一列），空是未分组。 */
  section: string;
  priority: Priority;
  due?: Day;
  time?: string;
  /** 提前几分钟提醒；全天的任务从设置里的时间算起。 */
  remind: number[];
  /** 「稍后提醒」定的时间。 */
  snooze?: number;
  repeat?: Repeat;
  tags: string[];
  subs: Sub[];
  pinned?: boolean;
  /** 完成（或放弃）的时间。 */
  done?: number;
  dropped?: boolean;
  deleted?: number;
  order: number;
  created: number;
}

export type Sort = "custom" | "date" | "priority" | "title" | "created";
export interface Look {
  sort?: Sort;
  board?: boolean;
  hideDone?: boolean;
}
export interface List extends Look {
  id: string;
  name: string;
  color: string;
  folder: string;
  sections: { id: string; name: string }[];
  archived?: boolean;
}
export interface Folder {
  id: string;
  name: string;
  closed?: boolean;
}
export interface Settings {
  /** 一周从周一（1）还是周日（7）开始。 */
  firstDay: 1 | 7;
  /** 全天任务几点提醒。 */
  allDay: string;
  /** 各个智能清单、标签自己的排序方式。 */
  looks: Record<string, Look>;
  /** 哪天备份过。 */
  backup?: Day;
}
export interface State {
  v: 1;
  tasks: Task[];
  lists: List[];
  folders: Folder[];
  settings: Settings;
}

export const COLORS = ["#2f6bff", "#14a3c7", "#1aa36b", "#8aa81c", "#e0a100", "#ee7622", "#e5484d", "#d6409f", "#8e4ec6", "#7a808c"];

let seq = 0;
export const uid = () => Date.now().toString(36) + (seq++ % 1296).toString(36).padStart(2, "0") + Math.floor(Math.random() * 46656).toString(36).padStart(3, "0");

export const emptyState = (): State => ({ v: 1, tasks: [], lists: [], folders: [], settings: { firstDay: 1, allDay: "09:00", looks: {} } });

const str = (x: unknown) => (typeof x === "string" ? x : "");
const arr = <T,>(x: unknown): T[] => (Array.isArray(x) ? (x as T[]) : []);

/** 把读到的内容整理成完整的状态；看不懂时抛错，不能拿一份空的去盖掉它。 */
export function readState(text: string): State {
  const raw = JSON.parse(text) as Partial<State>;
  if (!raw || typeof raw !== "object" || !Array.isArray(raw.tasks)) throw new Error("不是待办清单的数据");
  if ((raw.v ?? 1) > 1) throw new Error("这份数据来自更新版本的待办清单");
  const base = emptyState();
  const lists = arr<List>(raw.lists).filter((l) => l?.id).map((l) => ({ ...l, name: str(l.name) || "清单", color: str(l.color) || COLORS[0]!, folder: str(l.folder), sections: arr<{ id: string; name: string }>(l.sections) }));
  const known = new Set(lists.map((l) => l.id));
  return {
    v: 1,
    lists,
    folders: arr<Folder>(raw.folders).filter((f) => f?.id),
    settings: { ...base.settings, ...raw.settings, looks: { ...raw.settings?.looks } },
    tasks: raw.tasks
      .filter((t) => t?.id)
      .map((t, i) => {
        const due = validDay(t.due) ? t.due : undefined;
        return {
          ...t,
          title: str(t.title), note: str(t.note),
          list: known.has(t.list) ? t.list : "", section: known.has(t.list) ? str(t.section) : "",
          priority: ([0, 1, 2, 3].includes(t.priority) ? t.priority : 0) as Priority,
          due, time: due && validTime(t.time) ? t.time : undefined, repeat: due ? t.repeat : undefined,
          remind: due ? arr<number>(t.remind) : [], tags: arr<string>(t.tags), subs: arr<Sub>(t.subs),
          order: Number.isFinite(t.order) ? t.order : i, created: t.created || Date.now(),
        };
      }),
  };
}

export const open = (t: Task) => !t.done && !t.deleted;
export const overdue = (t: Task, now: Date) => open(t) && !!t.due && (t.due < dayOf(now) || (!!t.time && at(t.due, t.time) <= now));

export function newTask(state: State, fields: Partial<Task>): Task {
  // 新的排在最前面。
  const first = state.tasks.reduce((m, t) => Math.min(m, t.order), 0);
  return { id: uid(), title: "", note: "", list: "", section: "", priority: 0, remind: [], tags: [], subs: [], order: first - 1, created: Date.now(), ...fields };
}

export const patchTasks = (s: State, ids: readonly string[], fn: (t: Task) => Partial<Task>): State => {
  const set = new Set(ids);
  return { ...s, tasks: s.tasks.map((t) => (set.has(t.id) ? { ...t, ...fn(t) } : t)) };
};

/** 改日期。去掉日期时，跟着日期走的时间、提醒、重复一起去掉；换了日期，之前的「稍后提醒」作废。 */
export function withDue(t: Task, due: Day | undefined, time = t.time): Partial<Task> {
  if (!due) return { due: undefined, time: undefined, remind: [], repeat: undefined, snooze: undefined };
  const repeat = t.repeat && due !== t.due ? reanchor(t.repeat, due) : t.repeat;
  return { due, time, repeat, snooze: undefined, remind: time && !t.time && !t.remind.length ? [0] : t.remind };
}

/** 挪了重复任务的日期，规则里的“周几 / 几号”跟着挪，否则下一次又跳回去。 */
export function reanchor(r: Repeat, due: Day): Repeat {
  const day = Number(due.slice(8));
  if (r.unit === "month" || r.unit === "year") return { ...r, day: r.day === 31 && Number(addDays(due, 1).slice(8)) === 1 ? 31 : day };
  if (r.unit === "week" && r.days?.length === 1) return { ...r, days: [at(due).getDay() || 7] };
  return r;
}

/**
 * 完成或取消完成。重复任务完成时，这一次留一条完成记录，任务本身挪到下一次，子任务重新开始。
 */
export function setDone(s: State, ids: readonly string[], done: boolean, now: Date, dropped = false): State {
  const set = new Set(ids);
  const records: Task[] = [];
  const tasks = s.tasks.map((t) => {
    if (!set.has(t.id) || t.deleted) return t;
    if (!done) return { ...t, done: undefined, dropped: undefined };
    if (t.done) return t;
    const next = t.repeat && t.due ? nextDue(t.repeat, t.due, dayOf(now)) : null;
    if (!next) return { ...t, done: now.getTime(), dropped: dropped || undefined, snooze: undefined };
    records.push({ ...t, id: uid(), repeat: undefined, remind: [], snooze: undefined, pinned: undefined, done: now.getTime(), dropped: dropped || undefined });
    return { ...t, due: next, snooze: undefined, subs: t.subs.map((x) => ({ ...x, done: undefined })) };
  });
  return { ...s, tasks: [...tasks, ...records] };
}

export const trashTasks = (s: State, ids: readonly string[], now: number): State => patchTasks(s, ids, () => ({ deleted: now }));
export const restoreTasks = (s: State, ids: readonly string[]): State => patchTasks(s, ids, () => ({ deleted: undefined }));
export const purgeTasks = (s: State, gone: (t: Task) => boolean): State => ({ ...s, tasks: s.tasks.filter((t) => !gone(t)) });

/** 把任务排到 anchor 的前面或后面。sorted 是现在屏幕上的顺序。 */
export function reorder(s: State, ids: readonly string[], sorted: readonly Task[], anchor: string, after: boolean): State {
  const moving = new Set(ids);
  const rest = sorted.filter((t) => !moving.has(t.id));
  let i = rest.findIndex((t) => t.id === anchor);
  if (i < 0) return s;
  if (after) i++;
  const prev = rest[i - 1]?.order;
  const next = rest[i]?.order;
  const n = ids.length;
  const lo = prev ?? (next ?? 0) - n - 1;
  const hi = next ?? (prev ?? 0) + n + 1;
  const gap = (hi - lo) / (n + 1);
  if (gap > 1e-6) {
    const place = new Map(ids.map((id, k) => [id, lo + gap * (k + 1)]));
    return patchTasks(s, ids, (t) => ({ order: place.get(t.id)! }));
  }
  // 中间塞不下了（或者顺序值相同）：把这一组重新编号。
  const order = [...rest.slice(0, i).map((t) => t.id), ...ids, ...rest.slice(i).map((t) => t.id)];
  const base = Math.min(...sorted.map((t) => t.order));
  const place = new Map(order.map((id, k) => [id, base + k]));
  return { ...s, tasks: s.tasks.map((t) => (place.has(t.id) ? { ...t, order: place.get(t.id)! } : t)) };
}

export const tagsOf = (s: State): string[] => {
  const count = new Map<string, number>();
  for (const t of s.tasks) if (!t.deleted) for (const g of t.tags) count.set(g, (count.get(g) ?? 0) + (t.done ? 0 : 1));
  return [...count.keys()].sort((a, b) => a.localeCompare(b, "zh"));
};

/**
 * 两个窗口同时开着时，把另一边存下的内容并进来：自己改过的条目用自己的，没改过的用对方的。
 * base 是上一次两边一致时的状态；没改过的条目和 base 里是同一个对象。
 */
export function merge(base: State, mine: State, theirs: State): State {
  const join = <T extends { id: string }>(b: T[], m: T[], t: T[]): T[] => {
    const was = new Map(b.map((x) => [x.id, x]));
    const my = new Map(m.map((x) => [x.id, x]));
    const out: T[] = [];
    for (const x of t) {
      const mineNow = my.get(x.id);
      if (!mineNow) {
        if (!was.has(x.id)) out.push(x); // 对方新建的；否则是我删掉的
      } else out.push(mineNow === was.get(x.id) ? x : mineNow);
    }
    const seen = new Set(t.map((x) => x.id));
    for (const x of m) if (!seen.has(x.id) && x !== was.get(x.id)) out.push(x); // 我新建的、或对方删了但我改过的
    return out;
  };
  return {
    v: 1,
    tasks: join(base.tasks, mine.tasks, theirs.tasks),
    lists: join(base.lists, mine.lists, theirs.lists),
    folders: join(base.folders, mine.folders, theirs.folders),
    settings: mine.settings === base.settings ? theirs.settings : mine.settings,
  };
}

export interface Alarm {
  id: string;
  at: number;
  title: string;
  body: string;
}

/** 要交给宿主的提醒。重复任务多登记后面几次：这次没理它，下次照样提醒。 */
export function alarms(s: State, now: Date): Alarm[] {
  const out: Alarm[] = [];
  const names = new Map(s.lists.map((l) => [l.id, l]));
  for (const t of s.tasks) {
    if (!open(t) || !t.due || names.get(t.list)?.archived) continue;
    const push = (id: string, when: number, day: Day) => {
      if (when <= now.getTime()) return;
      const label = `${dayLabel(day, dayOf(new Date(when)))}${t.time ? " " + t.time : ""}`;
      out.push({ id, at: when, title: t.title || "待办", body: [label, names.get(t.list)?.name].filter(Boolean).join(" · ") });
    };
    if (t.snooze) push(`${t.id}~s`, t.snooze, t.due);
    let day: Day | null = t.due;
    for (let i = 0; day && i < (t.repeat && !t.repeat.fromDone ? 6 : 1); i++) {
      for (const before of new Set(t.remind)) push(`${t.id}~${day}~${before}`, at(day, t.time ?? s.settings.allDay).getTime() - before * 60000, day);
      day = t.repeat ? following(t.repeat, day) : null;
    }
  }
  return out.sort((a, b) => a.at - b.at).slice(0, 1500);
}

export const remindLabel = (before: number, allDay: boolean): string => {
  if (before === 0) return allDay ? "当天" : "准时";
  if (before % 10080 === 0) return `提前 ${before / 10080} 周`;
  if (before % 1440 === 0) return `提前 ${before / 1440} 天`;
  if (before % 60 === 0) return `提前 ${before / 60} 小时`;
  return `提前 ${before} 分钟`;
};
