import { useEffect, useLayoutEffect, useRef } from "preact/hooks";
import { AlarmClock, Bell, CalendarDays, Check, Ellipsis, Flag, FolderInput, GripVertical, ListPlus, Repeat, Tag, Trash2, X } from "lucide-preact";
import { showMenu } from "../../../../src/shared/menu";
import { Btn } from "../../../../src/features/ui";
import { addDays, at, dayLabel } from "../core/dates";
import { overdue, remindLabel, uid, type Sub, type Task } from "../core/model";
import { repeatLabel } from "../core/repeat";
import { openMove, openPriority, openTags, openWhen, patch, pick, remove, snoozeUntil, taskMenu, toggleDone } from "../actions";
import { useEnv } from "../env";
import { store } from "../store";
import { startDrag } from "./drag";
import { Box } from "./row";

/** 跟着内容长高的输入框。打字时先显示，停下来再存；输入法没上屏时不存。 */
function Text({ value, onChange, class: cls, placeholder, onKeyDown, single, name }: { value: string; onChange: (v: string) => void; class: string; placeholder: string; onKeyDown?: (e: KeyboardEvent & { currentTarget: HTMLTextAreaElement }) => void; single?: boolean; name?: string }) {
  const el = useRef<HTMLTextAreaElement>(null);
  const fit = () => {
    if (!el.current) return;
    el.current.style.height = "0";
    el.current.style.height = `${el.current.scrollHeight}px`;
  };
  useLayoutEffect(fit, [value]);
  useEffect(() => {
    const ro = new ResizeObserver(fit);
    ro.observe(el.current!.parentElement!);
    return () => ro.disconnect();
  }, []);
  return (
    <textarea
      ref={el}
      rows={1}
      class={cls}
      data-field={name}
      value={value}
      placeholder={placeholder}
      spellcheck={false}
      onInput={(e) => onChange(single ? e.currentTarget.value.replace(/\n/g, " ") : e.currentTarget.value)}
      onBlur={() => void store.flush()}
      onKeyDown={onKeyDown}
    />
  );
}

export function Detail({ onClose }: { onClose: () => void }) {
  const env = useEnv();
  const tasks = pick(env.state, env.selected);
  if (tasks.length > 1) return <Batch tasks={tasks} />;
  if (!tasks[0]) return <div class="td-detail is-empty"><p>选一个任务看详情</p></div>;
  return <One key={tasks[0].id} task={tasks[0]} onClose={onClose} />;
}

function Batch({ tasks }: { tasks: Task[] }) {
  const env = useEnv();
  const ids = tasks.map((t) => t.id);
  const el = (sel: string) => document.querySelector(sel)!;
  const gone = tasks.every((t) => t.deleted);
  return (
    <div class="td-detail is-batch">
      <h3>选中了 {tasks.length} 个任务</h3>
      {!gone && (
        <>
          <Btn onClick={() => toggleDone(env, ids)}><Check size={15} /> {tasks.every((t) => t.done) ? "改回未完成" : "完成"}</Btn>
          <span data-b="when"><Btn onClick={() => openWhen(env, el("[data-b=when]"), ids)}><CalendarDays size={15} /> 日期</Btn></span>
          <span data-b="prio"><Btn onClick={() => openPriority(el("[data-b=prio]"), ids)}><Flag size={15} /> 优先级</Btn></span>
          <span data-b="tag"><Btn onClick={() => openTags(el("[data-b=tag]"), ids)}><Tag size={15} /> 标签</Btn></span>
          <span data-b="move"><Btn onClick={() => openMove(env, el("[data-b=move]"), ids)}><FolderInput size={15} /> 移到清单</Btn></span>
        </>
      )}
      <Btn danger onClick={() => remove(env, ids)}><Trash2 size={15} /> {gone ? "彻底删除" : "删除"}</Btn>
      <Btn ghost onClick={() => env.setSelected([])}>取消选择</Btn>
    </div>
  );
}

function One({ task: t, onClose }: { task: Task; onClose: () => void }) {
  const env = useEnv();
  const { today, now } = env;
  const ids = [t.id];
  const list = env.state.lists.find((l) => l.id === t.list);
  const section = list?.sections.find((x) => x.id === t.section);
  const setSubs = (subs: Sub[], label = "改子任务", slow = false) => patch(ids, () => ({ subs }), label, slow);
  const focusSub = (i: number, end = true) =>
    requestAnimationFrame(() => {
      const el = document.querySelectorAll<HTMLTextAreaElement>(".td-sub textarea")[i];
      el?.focus();
      const n = end ? (el?.value.length ?? 0) : 0;
      el?.setSelectionRange(n, n);
    });
  const insertSub = (i: number, titles = [""]) => {
    setSubs([...t.subs.slice(0, i), ...titles.map((title) => ({ id: uid(), title })), ...t.subs.slice(i)], "加子任务");
    focusSub(i + titles.length - 1);
  };
  // 到点了（或者刚从通知点进来）：给几个“稍后”。
  const ring = !t.done && !t.deleted && !!t.due && t.remind.length > 0 && overdue(t, now) && !(t.snooze && t.snooze > now.getTime());
  const later = (min: number, label: string) => snoozeUntil(env, t.id, Date.now() + min * 60000, label);
  const late = overdue(t, now);

  return (
    <div class="td-detail">
      <header>
        <Box task={t} onToggle={() => toggleDone(env, ids)} />
        <button type="button" class={`td-meta${late ? " is-late" : t.due ? " is-set" : ""}`} disabled={!!t.deleted} onClick={(e) => openWhen(env, e.currentTarget, ids)}>
          <CalendarDays size={14} />
          {t.due ? `${dayLabel(t.due, today)}${t.time ? ` ${t.time}` : ""}` : "日期与提醒"}
          {t.repeat && <Repeat size={12} />}
          {t.remind.length > 0 && <Bell size={12} />}
        </button>
        <span class="td-grow" />
        <button type="button" class="td-icon" title="优先级" aria-label="优先级" disabled={!!t.deleted} onClick={(e) => openPriority(e.currentTarget, ids)}><Flag size={15} class={`td-p${t.priority}`} /></button>
        <button
          type="button"
          class="td-icon"
          title="更多"
          aria-label="更多"
          onClick={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            showMenu({ x: r.left, y: r.bottom + 4 }, taskMenu(env, ids, { x: r.left - 180, y: r.bottom }));
          }}
        >
          <Ellipsis size={16} />
        </button>
        <button type="button" class="td-icon td-close" title="关闭详情" aria-label="关闭详情" onClick={onClose}><X size={15} /></button>
      </header>
      {ring && (
        <div class="td-ring">
          <AlarmClock size={14} />
          <span>稍后提醒</span>
          <button type="button" onClick={() => later(10, "10 分钟后")}>10 分钟</button>
          <button type="button" onClick={() => later(60, "1 小时后")}>1 小时</button>
          <button type="button" onClick={() => snoozeUntil(env, t.id, at(addDays(today, 1), t.time ?? env.state.settings.allDay).getTime(), "明天")}>明天</button>
        </div>
      )}
      <div class="td-detail-body" data-scroll="">
        <Text
          single
          name="title"
          class={`td-title${t.done ? " is-done" : ""}`}
          placeholder="要做什么"
          value={t.title}
          onChange={(title) => patch(ids, () => ({ title }), "", true)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.isComposing) {
              e.preventDefault();
              document.querySelector<HTMLElement>("[data-field=note]")?.focus();
            }
          }}
        />
        <Text name="note" class="td-note" placeholder="备注" value={t.note} onChange={(note) => patch(ids, () => ({ note }), "", true)} />
        <div class="td-subs">
          {t.subs.map((x, i) => (
            <div key={x.id} class={`td-sub${x.done ? " is-done" : ""}`} data-sub={x.id} data-line="">
              <span
                class="td-sub-grip"
                title="拖动排序"
                onPointerDown={(e) =>
                  startDrag(e, x.title || "子任务", (d) => {
                    const rest = t.subs.filter((s) => s.id !== x.id);
                    const k = rest.findIndex((s) => s.id === d.to);
                    if (k >= 0) setSubs([...rest.slice(0, k + (d.after ? 1 : 0)), x, ...rest.slice(k + (d.after ? 1 : 0))]);
                  }, "sub")
                }
              >
                <GripVertical size={12} />
              </span>
              <button type="button" role="checkbox" aria-checked={!!x.done} aria-label={x.title || "子任务"} class={`td-box is-small${x.done ? " is-done" : ""}`} onClick={() => setSubs(t.subs.map((s) => (s.id === x.id ? { ...s, done: !s.done || undefined } : s)))}>
                {x.done && <Check size={10} strokeWidth={3.4} />}
              </button>
              <Text
                class="td-sub-text"
                placeholder="子任务"
                value={x.title}
                onChange={(v) => {
                  // 粘贴进来的几行拆成几条。
                  const [first = "", ...more] = v.split("\n");
                  if (more.length) {
                    setSubs([...t.subs.slice(0, i), { ...x, title: first }, ...more.filter((m) => m.trim()).map((title) => ({ id: uid(), title })), ...t.subs.slice(i + 1)], "加子任务");
                  } else setSubs(t.subs.map((s) => (s.id === x.id ? { ...s, title: v } : s)), "", true);
                }}
                onKeyDown={(e) => {
                  if (e.isComposing) return;
                  if (e.key === "Enter") {
                    e.preventDefault();
                    insertSub(i + 1);
                  } else if (e.key === "Backspace" && !x.title) {
                    e.preventDefault();
                    setSubs(t.subs.filter((s) => s.id !== x.id), "删子任务");
                    focusSub(Math.max(0, i - 1));
                  } else if ((e.key === "ArrowUp" && i > 0) || (e.key === "ArrowDown" && i < t.subs.length - 1)) {
                    e.preventDefault();
                    focusSub(i + (e.key === "ArrowUp" ? -1 : 1));
                  }
                }}
              />
              <button type="button" class="td-icon td-sub-x" title="删除" aria-label={`删除子任务 ${x.title}`} onClick={() => setSubs(t.subs.filter((s) => s.id !== x.id), "删子任务")}><X size={12} /></button>
            </div>
          ))}
          {!t.deleted && <button type="button" class="td-sub-add" onClick={() => insertSub(t.subs.length)}><ListPlus size={14} /> 添加子任务</button>}
        </div>
      </div>
      <footer>
        <button type="button" class="td-meta" disabled={!!t.deleted} onClick={(e) => openMove(env, e.currentTarget, ids)}>
          {list ? <i class="td-dot" style={{ background: list.color }} /> : <FolderInput size={13} />}
          {list?.name ?? "收集箱"}{section && ` / ${section.name}`}
        </button>
        <button type="button" class="td-meta" disabled={!!t.deleted} onClick={(e) => openTags(e.currentTarget, ids)}>
          <Tag size={13} />
          {t.tags.length ? t.tags.map((x) => `#${x}`).join(" ") : "标签"}
        </button>
        {(t.repeat || t.remind.length > 0 || (t.snooze && t.snooze > now.getTime())) && (
          <p>{[t.repeat && repeatLabel(t.repeat), t.remind.length > 0 && `${t.remind.map((r) => remindLabel(r, !t.time)).join("、")}${t.time ? "" : ` ${env.state.settings.allDay}`}提醒`, t.snooze && t.snooze > now.getTime() && `${new Date(t.snooze).toLocaleString("zh-CN", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" })} 再提醒`].filter(Boolean).join(" · ")}</p>
        )}
      </footer>
    </div>
  );
}

