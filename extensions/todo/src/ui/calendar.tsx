import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { ChevronLeft, ChevronRight, PanelLeft, Repeat } from "lucide-preact";
import { Btn } from "../../../../src/features/ui";
import { addMonths, dayOf, monthGrid, parts, WEEK, type Day } from "../core/dates";
import type { State, Task } from "../core/model";
import { occurrences } from "../core/repeat";
import { dayTitle, sortTasks, tasksIn } from "../core/views";
import { EnvContext, useEnv, type Env } from "../env";
import { useStore } from "../store";
import { closePop, openPop, type Anchor } from "./pop";
import { QuickAdd } from "./quickadd";
import { taskHandlers } from "./row";

interface Cell {
  task: Task;
  /** 重复任务以后的某一次。 */
  ghost?: boolean;
}

function cellsOf(state: State, today: Day, from: Day, to: Day): Map<Day, Cell[]> {
  const cells = new Map<Day, Cell[]>();
  const put = (d: Day, task: Task, ghost?: boolean) => {
    if (d >= from && d <= to) cells.set(d, [...(cells.get(d) ?? []), { task, ghost }]);
  };
  const all = tasksIn(state, "all", today);
  for (const t of sortTasks(all.filter((x) => !x.done), "date")) if (t.due) put(t.due, t);
  for (const t of all) if (!t.done && t.repeat && t.due) for (const d of occurrences(t.repeat, t.due, from, to)) put(d, t, true);
  for (const t of all) if (t.done) put(t.due ?? dayOf(new Date(t.done)), t);
  return cells;
}

/** 日历上的一条。重复任务以后的几次还没轮到，画成虚的，不能拖。 */
function Item({ task: t, ghost, onPick }: Cell & { onPick?: () => void }) {
  const env = useEnv();
  const list = env.state.lists.find((l) => l.id === t.list);
  const h = taskHandlers(env, t, []);
  return (
    <div
      class={`td-ev td-p${t.priority}${t.done ? " is-done" : ""}${ghost ? " is-ghost" : ""}${env.selected.includes(t.id) ? " is-on" : ""}`}
      style={list && { "--ev": list.color }}
      {...h}
      {...(ghost ? { onPointerDown: undefined, "data-row": undefined } : {})}
      onClick={(e) => {
        e.stopPropagation();
        h.onClick(e);
        onPick?.();
      }}
    >
      {ghost && <Repeat size={10} />}
      {t.time && <small>{t.time}</small>}
      <span>{t.title || "无标题"}</span>
    </div>
  );
}

/** 点开某一天：添加任务，看全部。 */
function DayPop({ env, day }: { env: Env; day: Day }) {
  const state = useStore();
  return (
    <EnvContext.Provider value={{ ...env, state }}>
      <div class="td-dayadd">
        <strong>{dayTitle(day, env.today)}</strong>
        <QuickAdd compact auto placeholder="添加任务" defaults={{ due: day }} />
        <div class="td-dayadd-list">{(cellsOf(state, env.today, day, day).get(day) ?? []).map((x) => <Item key={x.task.id} {...x} onPick={closePop} />)}</div>
      </div>
    </EnvContext.Provider>
  );
}

/** 月历：任务放在它的日期上，拖到别的日子就是改期，点空白处添加。 */
export function Calendar({ toggleSide }: { toggleSide: () => void }) {
  const env = useEnv();
  const { state, today } = env;
  const [month, setMonth] = useState(today.slice(0, 7));
  const grid = useRef<HTMLDivElement>(null);
  const [fit, setFit] = useState(3);
  const { y, m } = parts(`${month}-01`);
  const days = monthGrid(y, m, state.settings.firstDay);
  const weeks = days.length / 7;
  useLayoutEffect(() => {
    const el = grid.current!;
    const measure = () => setFit(Math.max(1, Math.floor((el.clientHeight / weeks - 27) / 20)));
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [weeks]);

  const cells = cellsOf(state, today, days[0]!, days[days.length - 1]!);

  const turn = (n: number) => setMonth(addMonths(`${month}-01`, n).slice(0, 7));
  const order = state.settings.firstDay === 7 ? [7, 1, 2, 3, 4, 5, 6] : [1, 2, 3, 4, 5, 6, 7];
  const openDay = (anchor: Anchor, d: Day) => openPop(anchor, () => <DayPop env={env} day={d} />);

  return (
    <section class="td-main">
      <header class="td-head">
        <button type="button" class="td-icon" title="收起 / 展开侧栏" aria-label="收起或展开侧栏" onClick={toggleSide}><PanelLeft size={16} /></button>
        <h2>{y} 年 {m} 月</h2>
        <span class="td-grow" />
        <button type="button" class="td-icon" title="上个月" aria-label="上个月" onClick={() => turn(-1)}><ChevronLeft size={16} /></button>
        <Btn small onClick={() => setMonth(today.slice(0, 7))}>今天</Btn>
        <button type="button" class="td-icon" title="下个月" aria-label="下个月" onClick={() => turn(1)}><ChevronRight size={16} /></button>
      </header>
      <div class="td-cal-week">{order.map((w) => <span key={w}>周{WEEK[w]}</span>)}</div>
      <div class="td-cal" ref={grid} style={{ gridTemplateRows: `repeat(${weeks}, minmax(0, 1fr))` }}>
        {days.map((d) => {
          const list = cells.get(d) ?? [];
          const shown = list.length > fit ? list.slice(0, Math.max(0, fit - 1)) : list;
          return (
            <div key={d} data-drop={`day:${d}`} data-cell={d} class={`td-cell${d.slice(0, 7) !== month ? " is-out" : ""}${d === today ? " is-today" : ""}`} onClick={(e) => openDay(e.currentTarget, d)}>
              <b>{parts(d).d === 1 ? `${parts(d).m}月1日` : parts(d).d}</b>
              {shown.map((x) => <Item key={x.task.id + (x.ghost ? "g" : "")} {...x} />)}
              {shown.length < list.length && <div class="td-more">还有 {list.length - shown.length} 个</div>}
            </div>
          );
        })}
      </div>
    </section>
  );
}
