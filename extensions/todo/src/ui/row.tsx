import { AlignLeft, Ban, Bell, Check, ListChecks, Pin, Repeat } from "lucide-preact";
import { showMenuAt } from "../../../../src/shared/menu";
import { dayLabel } from "../core/dates";
import { overdue, type Task } from "../core/model";
import type { Group } from "../core/views";
import { canDropOn, dropTasks, taskMenu, toggleDone } from "../actions";
import { useEnv, type Env } from "../env";
import { startDrag } from "./drag";

/** 勾选框：颜色就是优先级。 */
export function Box({ task, onToggle }: { task: Task; onToggle: () => void }) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={!!task.done}
      aria-label={task.done ? "改回未完成" : "完成"}
      tabIndex={-1}
      disabled={!!task.deleted}
      class={`td-box td-p${task.priority}${task.done ? " is-done" : ""}`}
      onPointerDown={(e) => e.stopPropagation()}
      onClick={(e) => {
        e.stopPropagation();
        onToggle();
      }}
    >
      {task.done && (task.dropped ? <Ban size={11} strokeWidth={3} /> : <Check size={12} strokeWidth={3.2} />)}
    </button>
  );
}

/** 一行（或一张卡片）共用的行为：点选、连选、右键、拖动。 */
export function taskHandlers(env: Env, t: Task, groups: Group[]) {
  const ids = () => (env.selected.includes(t.id) ? env.selected : [t.id]);
  return {
    "data-row": t.id,
    onClick: (e: MouseEvent) => env.select(t.id, e.metaKey || e.ctrlKey ? "toggle" : e.shiftKey ? "range" : "one"),
    onDblClick: () => env.edit(t.id),
    onContextMenu: (e: MouseEvent) => {
      const list = ids();
      if (!env.selected.includes(t.id)) env.select(t.id);
      showMenuAt(e, taskMenu(env, list, { x: e.clientX, y: e.clientY }));
    },
    onPointerDown: (e: PointerEvent) => {
      if (t.deleted) return;
      const list = ids();
      startDrag(e, list.length > 1 ? `${list.length} 个任务` : t.title || "无标题", (d) => dropTasks(env, list, d, groups), "drop", canDropOn);
    },
  };
}

export function DueLabel({ task: t }: { task: Task }) {
  const { today, now } = useEnv();
  if (!t.due) return null;
  return <span class={`td-due${overdue(t, now) ? " is-late" : t.due === today && !t.done ? " is-today" : ""}`}>{dayLabel(t.due, today)}{t.time && ` ${t.time}`}</span>;
}

export function Row({ task: t, groups, card }: { task: Task; groups: Group[]; card?: boolean }) {
  const env = useEnv();
  const list = env.state.lists.find((l) => l.id === t.list);
  const inList = env.view === `list:${t.list}`;
  const on = env.selected.includes(t.id);
  const done = t.subs.filter((x) => x.done).length;
  const note = t.note.trim().split("\n")[0];
  return (
    <div
      role="option"
      aria-selected={on}
      data-drop={`task:${t.id}`}
      data-line=""
      class={`td-row${card ? " is-card" : ""}${on ? " is-on" : ""}${t.done ? " is-done" : ""}`}
      {...taskHandlers(env, t, groups)}
    >
      <Box task={t} onToggle={() => toggleDone(env, [t.id])} />
      <div class="td-row-main">
        <div class="td-row-title">{t.title || <em>无标题</em>}</div>
        {(note || t.tags.length > 0 || t.subs.length > 0) && (
          <div class="td-row-sub">
            {t.subs.length > 0 && <span><ListChecks size={12} /> {done}/{t.subs.length}</span>}
            {t.tags.map((x) => <span key={x} class="td-tag">#{x}</span>)}
            {note && <span class="td-row-note"><AlignLeft size={12} /> {note}</span>}
          </div>
        )}
      </div>
      <div class="td-row-end">
        {t.pinned && <Pin size={12} />}
        {t.repeat && <Repeat size={12} />}
        {(t.remind.length > 0 || t.snooze) && !t.done && <Bell size={12} />}
        <DueLabel task={t} />
        {list && !inList && !card && <span class="td-row-list"><i class="td-dot" style={{ background: list.color }} />{list.name}</span>}
      </div>
    </div>
  );
}
