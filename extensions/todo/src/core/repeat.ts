import { addDays, addMonths, daysIn, makeDay, monday, parts, weekday, WEEK, type Day } from "./dates";

export interface Repeat {
  unit: "day" | "week" | "month" | "year";
  every: number;
  /** 每周的周几（1 到 7）。 */
  days?: number[];
  /** 每月、每年的几号；31 就是月底。记着它，从 2 月 28 日过完还能回到 31 日。 */
  day?: number;
  /** 从完成那天开始算，而不是从原来的日期。 */
  fromDone?: boolean;
  /** 到这一天为止（含）。 */
  until?: Day;
}

function step(r: Repeat, day: Day): Day {
  const n = Math.max(1, r.every);
  if (r.unit === "day") return addDays(day, n);
  if (r.unit === "month") return addMonths(day, n, r.day);
  if (r.unit === "year") return addMonths(day, n * 12, r.day);
  const days = r.days?.length ? [...r.days].sort((a, b) => a - b) : [weekday(day)];
  const later = days.find((d) => d > weekday(day));
  if (later) return addDays(day, later - weekday(day));
  return addDays(monday(day), n * 7 + days[0]! - 1);
}

/** 这一次之后的下一次；超过截止日期时没有下一次。 */
export function following(r: Repeat, day: Day): Day | null {
  const next = step(r, day);
  return r.until && next > r.until ? null : next;
}

/** 在 doneDay 完成了日期是 due 的这一次，下一次是哪天。拖了很久才完成时，跳过已经过去的那些。 */
export function nextDue(r: Repeat, due: Day, doneDay: Day): Day | null {
  if (r.fromDone) return following(r, doneDay);
  let day = due;
  for (let i = 0; i < 5000; i++) {
    const next = following(r, day);
    if (!next || next >= doneDay) return next;
    day = next;
  }
  return null;
}

/** 从 from 开始（含）第一个符合规则的日子，新建重复任务时用。 */
export function firstDue(r: Repeat, from: Day): Day {
  if (r.unit === "week" && r.days?.length) {
    for (let i = 0; i < 7; i++) if (r.days.includes(weekday(addDays(from, i)))) return addDays(from, i);
  }
  if (r.unit === "month" && r.day) {
    const { y, m } = parts(from);
    const here = makeDay(y, m, Math.min(r.day, daysIn(y, m)));
    return here >= from ? here : addMonths(here, 1, r.day);
  }
  return from;
}

export function repeatLabel(r: Repeat): string {
  const n = r.every > 1 ? ` ${r.every} ` : "";
  let text: string;
  if (r.unit === "day") text = n ? `每${n}天` : "每天";
  else if (r.unit === "week") {
    const d = [...(r.days ?? [])].sort((a, b) => a - b).join("");
    if (!n && d === "12345") text = "每个工作日";
    else if (!n && d === "67") text = "每个周末";
    else text = (n ? `每${n}周的周` : "每周") + [...d].map((x) => WEEK[Number(x)]).join("、");
  } else if (r.unit === "month") text = (n ? `每${n}个月` : "每月") + (r.day ? (r.day === 31 ? "月底" : ` ${r.day} 日`) : "");
  else text = n ? `每${n}年` : "每年";
  if (r.fromDone) text += "（完成后算起）";
  if (r.until) text += `，到 ${parts(r.until).y} 年 ${parts(r.until).m} 月 ${parts(r.until).d} 日`;
  return text;
}

/** 日历上要画出来的以后几次。 */
export function occurrences(r: Repeat, due: Day, from: Day, to: Day): Day[] {
  if (r.fromDone) return [];
  const out: Day[] = [];
  let day: Day | null = due;
  for (let i = 0; i < 2000 && (day = following(r, day)) && day <= to; i++) if (day >= from) out.push(day);
  return out;
}

