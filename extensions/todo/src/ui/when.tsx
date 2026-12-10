import { useState } from "preact/hooks";
import { Bell, CalendarArrowUp, CalendarOff, ChevronLeft, ChevronRight, Clock, Repeat as RepeatIcon, Sun, Sunrise, X } from "lucide-preact";
import { addDays, addMonths, dayLabel, monday, monthGrid, parts, weekday, WEEK, type Day } from "../core/dates";
import { remindLabel, withDue, type Settings, type Task } from "../core/model";
import { repeatLabel, type Repeat } from "../core/repeat";
import { showMenu, type MenuEntry } from "../../../../src/shared/menu";
import { closePop } from "./pop";

export type When = Pick<Task, "due" | "time" | "remind" | "repeat">;

const below = (e: Event, entries: MenuEntry[]) => {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
  showMenu({ x: r.left, y: r.bottom + 4 }, entries);
};

/** 选日期、时间、提醒和重复。每改一下就生效，不用再点确定。 */
export function WhenPicker({ value, today, settings, onChange }: { value: When; today: Day; settings: Settings; onChange: (w: When) => void }) {
  const [v, setV] = useState(value);
  const [month, setMonth] = useState(() => (value.due ?? today).slice(0, 7));
  const [custom, setCustom] = useState(false);
  const { y, m } = parts(`${month}-01`);
  const put = (patch: Partial<When>) => {
    const next = { ...v, ...patch };
    setV(next);
    onChange(next);
  };
  const pick = (due: Day | undefined, close = false) => {
    put(withDue(v as Task, due) as When);
    if (due) setMonth(due.slice(0, 7));
    if (close) closePop();
  };
  const turn = (n: number) => setMonth(addMonths(`${month}-01`, n).slice(0, 7));
  const order = settings.firstDay === 7 ? [7, 1, 2, 3, 4, 5, 6] : [1, 2, 3, 4, 5, 6, 7];

  // 没选日期就设时间、提醒、重复时，当作今天。
  const ensure = (): When => (v.due ? v : { ...v, due: today });
  const setTime = (time: string | undefined) => {
    const next = ensure();
    put({ ...withDue(next as Task, next.due, time), due: next.due, time, remind: time ? (next.remind.length ? next.remind : [0]) : next.remind.filter((r) => r % 1440 === 0) });
  };
  const toggleRemind = (r: number) => put({ ...ensure(), remind: v.remind.includes(r) ? v.remind.filter((x) => x !== r) : [...v.remind, r].sort((a, b) => a - b) });
  const setRepeat = (repeat: Repeat | undefined) => put({ ...ensure(), repeat });

  const base = v.due ?? today;
  const { d: dayNum, m: monthNum } = parts(base);
  const remindChoices = v.time ? [0, 5, 10, 30, 60, 1440] : [0, 1440, 2880, 10080];
  const repeatMenu: MenuEntry[] = [
    { label: "不重复", checked: !v.repeat, onSelect: () => setRepeat(undefined) },
    "-",
    { label: "每天", onSelect: () => setRepeat({ unit: "day", every: 1 }) },
    { label: `每周${WEEK[weekday(base)]}`, onSelect: () => setRepeat({ unit: "week", every: 1, days: [weekday(base)] }) },
    { label: "每个工作日", onSelect: () => setRepeat({ unit: "week", every: 1, days: [1, 2, 3, 4, 5] }) },
    { label: `每月 ${dayNum} 日`, onSelect: () => setRepeat({ unit: "month", every: 1, day: dayNum }) },
    { label: `每年 ${monthNum} 月 ${dayNum} 日`, onSelect: () => setRepeat({ unit: "year", every: 1, day: dayNum }) },
    "-",
    {
      label: "自定义…",
      onSelect: () => {
        if (!v.repeat) setRepeat({ unit: "week", every: 1, days: [weekday(base)] });
        setCustom(true);
      },
    },
  ];

  return (
    <div class="td-when">
      <div class="td-when-quick">
        <button type="button" title="今天" onClick={() => pick(today, true)}><Sun size={16} /><span>今天</span></button>
        <button type="button" title="明天" onClick={() => pick(addDays(today, 1), true)}><Sunrise size={16} /><span>明天</span></button>
        <button type="button" title="下周一" onClick={() => pick(addDays(monday(today), 7), true)}><CalendarArrowUp size={16} /><span>下周一</span></button>
        <button type="button" title="去掉日期" onClick={() => pick(undefined, true)}><CalendarOff size={16} /><span>无日期</span></button>
      </div>
      <div class="td-when-head">
        <button type="button" aria-label="上个月" onClick={() => turn(-1)}><ChevronLeft size={15} /></button>
        <button type="button" class="td-when-month" title="回到这个月" onClick={() => setMonth(today.slice(0, 7))}>{y} 年 {m} 月</button>
        <button type="button" aria-label="下个月" onClick={() => turn(1)}><ChevronRight size={15} /></button>
      </div>
      <div class="td-when-grid">
        {order.map((w) => <span key={w} class="td-when-week">{WEEK[w]}</span>)}
        {monthGrid(y, m, settings.firstDay).map((d) => (
          <button
            key={d}
            type="button"
            data-day={d}
            class={`${d.slice(0, 7) !== month ? "is-out " : ""}${d === today ? "is-today " : ""}${d === v.due ? "is-on" : ""}`}
            onClick={() => pick(d)}
            onDblClick={() => pick(d, true)}
          >
            {parts(d).d}
          </button>
        ))}
      </div>
      <div class="td-when-row">
        <Clock size={15} />
        <span>时间</span>
        {v.time ? (
          <input type="time" class="ui-input" value={v.time} onInput={(e) => e.currentTarget.value && setTime(e.currentTarget.value)} />
        ) : (
          // 空的时间框在 WebKit 里会显示一个假的时间，所以没设时不画它。
          <button type="button" class="td-when-val" title="设一个时间" onClick={() => setTime("09:00")}>全天</button>
        )}
        {v.time && <button type="button" aria-label="改成全天" title="改成全天" onClick={() => setTime(undefined)}><X size={13} /></button>}
      </div>
      <div class="td-when-row">
        <Bell size={15} />
        <span>提醒</span>
        <button type="button" class="td-when-val" onClick={(e) => below(e, remindChoices.map((r) => ({ label: `${remindLabel(r, !v.time)}${v.time ? "" : ` ${settings.allDay}`}`, checked: v.remind.includes(r), onSelect: () => toggleRemind(r) })))}>
          {v.remind.length ? v.remind.map((r) => remindLabel(r, !v.time)).join("、") : "不提醒"}
        </button>
        {v.remind.length > 0 && <button type="button" aria-label="不提醒" title="不提醒" onClick={() => put({ remind: [] })}><X size={13} /></button>}
      </div>
      <div class="td-when-row">
        <RepeatIcon size={15} />
        <span>重复</span>
        <button type="button" class="td-when-val" onClick={(e) => below(e, repeatMenu)}>{v.repeat ? repeatLabel(v.repeat) : "不重复"}</button>
        {v.repeat && <button type="button" aria-label="不重复" title="不重复" onClick={() => { setRepeat(undefined); setCustom(false); }}><X size={13} /></button>}
      </div>
      {custom && v.repeat && <RepeatEditor value={v.repeat} base={base} onChange={setRepeat} />}
      <div class="td-when-foot">
        <span>{v.due ? `${dayLabel(v.due, today)}${v.time ? ` ${v.time}` : ""}` : "没有日期"}</span>
        <button type="button" class="ui-btn is-small is-primary" onClick={closePop}>完成</button>
      </div>
    </div>
  );
}

function RepeatEditor({ value: r, base, onChange }: { value: Repeat; base: Day; onChange: (r: Repeat) => void }) {
  const unit = (u: Repeat["unit"]) => {
    const { d } = parts(base);
    onChange({ unit: u, every: r.every, fromDone: r.fromDone, until: r.until, ...(u === "week" ? { days: [weekday(base)] } : u === "day" ? {} : { day: d }) });
  };
  const flip = (w: number) => {
    const days = r.days?.includes(w) ? r.days.filter((x) => x !== w) : [...(r.days ?? []), w].sort((a, b) => a - b);
    if (days.length) onChange({ ...r, days });
  };
  return (
    <div class="td-repeat">
      <div>
        每
        <input type="number" class="ui-input" min={1} max={99} value={r.every} aria-label="间隔" onInput={(e) => onChange({ ...r, every: Math.max(1, Math.min(99, Math.round(Number(e.currentTarget.value)) || 1)) })} />
        <select class="ui-select" value={r.unit} aria-label="单位" onChange={(e) => unit(e.currentTarget.value as Repeat["unit"])}>
          <option value="day">天</option>
          <option value="week">周</option>
          <option value="month">个月</option>
          <option value="year">年</option>
        </select>
      </div>
      {r.unit === "week" && (
        <div class="td-repeat-days">
          {[1, 2, 3, 4, 5, 6, 7].map((w) => <button key={w} type="button" aria-pressed={!!r.days?.includes(w)} class={r.days?.includes(w) ? "is-on" : ""} onClick={() => flip(w)}>{WEEK[w]}</button>)}
        </div>
      )}
      {r.unit === "month" && (
        <label><input type="checkbox" checked={r.day === 31} onChange={(e) => onChange({ ...r, day: e.currentTarget.checked ? 31 : parts(base).d })} /> 每月最后一天</label>
      )}
      <label><input type="checkbox" checked={!!r.fromDone} onChange={(e) => onChange({ ...r, fromDone: e.currentTarget.checked || undefined })} /> 从完成那天开始算</label>
      <div>
        截止
        {r.until ? (
          <>
            <input type="date" class="ui-input" value={r.until} min={base} onInput={(e) => e.currentTarget.value && onChange({ ...r, until: e.currentTarget.value })} />
            <button type="button" class="td-icon" title="一直重复" aria-label="一直重复" onClick={() => onChange({ ...r, until: undefined })}><X size={13} /></button>
          </>
        ) : (
          <button type="button" class="td-when-val" title="设一个截止日期" onClick={() => onChange({ ...r, until: addMonths(base, 1) })}>一直重复</button>
        )}
      </div>
    </div>
  );
}

