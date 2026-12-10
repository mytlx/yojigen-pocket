/** 日期一律用 "YYYY-MM-DD" 的本地日期、时间用 "HH:MM"：待办说的是“那一天”，不随时区移动。 */
export type Day = string;

const pad = (n: number) => String(n).padStart(2, "0");
export const dayOf = (d: Date): Day => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
export const timeOf = (d: Date) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;
export const makeDay = (y: number, m: number, d: number): Day => dayOf(new Date(y, m - 1, d));
export const parts = (day: Day) => {
  const [y = 0, m = 1, d = 1] = day.split("-").map(Number);
  return { y, m, d };
};
/** 这一天（某个时刻）的 Date。 */
export function at(day: Day, time = "00:00"): Date {
  const { y, m, d } = parts(day);
  const [h = 0, min = 0] = time.split(":").map(Number);
  return new Date(y, m - 1, d, h, min);
}
export const addDays = (day: Day, n: number): Day => {
  const { y, m, d } = parts(day);
  return makeDay(y, m, d + n);
};
export const daysIn = (y: number, m: number) => new Date(y, m, 0).getDate();
/** 加几个月；那个月没有这一天时落在月底。day 是想要的几号。 */
export function addMonths(day: Day, n: number, want = parts(day).d): Day {
  const { y, m } = parts(day);
  const first = new Date(y, m - 1 + n, 1);
  return makeDay(first.getFullYear(), first.getMonth() + 1, Math.min(want, daysIn(first.getFullYear(), first.getMonth() + 1)));
}
/** b 比 a 晚几天。 */
export const diff = (a: Day, b: Day) => Math.round((Date.UTC(parts(b).y, parts(b).m - 1, parts(b).d) - Date.UTC(parts(a).y, parts(a).m - 1, parts(a).d)) / 86400000);
/** 周一是 1，周日是 7。 */
export const weekday = (day: Day) => at(day).getDay() || 7;
export const monday = (day: Day) => addDays(day, 1 - weekday(day));
export const validDay = (s: unknown): s is Day => typeof s === "string" && /^\d{4}-\d{2}-\d{2}$/.test(s) && makeDay(parts(s).y, parts(s).m, parts(s).d) === s;
export const validTime = (s: unknown): s is string => typeof s === "string" && /^([01]\d|2[0-3]):[0-5]\d$/.test(s);

export const WEEK = ["", "一", "二", "三", "四", "五", "六", "日"];

/** 今天、明天、周五、12月25日、2028年1月3日。 */
export function dayLabel(day: Day, today: Day): string {
  const n = diff(today, day);
  const near: Record<number, string> = { [-2]: "前天", [-1]: "昨天", 0: "今天", 1: "明天", 2: "后天" };
  if (near[n]) return near[n];
  if (n > 2 && n < 7) return `周${WEEK[weekday(day)]}`;
  const { y, m, d } = parts(day);
  return y === parts(today).y ? `${m}月${d}日` : `${y}年${m}月${d}日`;
}

/** 月历的格子：从 first（1 是周一，7 是周日）开始的整周，盖住这个月。 */
export function monthGrid(y: number, m: number, first: 1 | 7): Day[] {
  const start = makeDay(y, m, 1);
  const lead = (weekday(start) - first + 7) % 7;
  const weeks = Math.ceil((lead + daysIn(y, m)) / 7);
  return Array.from({ length: weeks * 7 }, (_, i) => addDays(start, i - lead));
}
