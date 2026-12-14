import { addDays, addMonths, at, dayOf, daysIn, makeDay, monday, parts, timeOf, validDay, weekday, type Day } from "./dates";
import { firstDue, type Repeat } from "./repeat";

/** 从一句话里认出来的东西。 */
export interface Parsed {
  title: string;
  due?: Day;
  time?: string;
  repeat?: Repeat;
  /** 提前几分钟提醒。 */
  remind?: number[];
  priority?: 1 | 2 | 3;
  tags: string[];
  list?: string;
}

/** 认出来的几类，用户可以在输入时逐个取消。 */
export type Kind = "date" | "priority" | "list" | "tags";

const NUM = "(?:\\d{1,3}|[一二两三四五六七八九十]{1,3})";
const digit: Record<string, number> = { 一: 1, 二: 2, 两: 2, 三: 3, 四: 4, 五: 5, 六: 6, 七: 7, 八: 8, 九: 9 };

export function num(s: string): number {
  if (/^\d+$/.test(s)) return Number(s);
  const [a, b] = s.split("十");
  if (b === undefined) return digit[s] ?? NaN;
  return (a ? (digit[a] ?? NaN) : 1) * 10 + (b ? (digit[b] ?? NaN) : 0);
}
const weekNum = (s: string) => (s === "日" || s === "天" || s === "7" ? 7 : num(s));

// 只说了大概的时段时用的时间。
const PERIOD: Record<string, string> = { 凌晨: "06:00", 早上: "09:00", 早晨: "09:00", 早: "09:00", 上午: "10:00", 中午: "12:00", 下午: "15:00", 傍晚: "18:00", 晚上: "20:00", 晚: "20:00", 夜里: "22:00" };
const PERIODS = "凌晨|早上|早晨|上午|中午|下午|傍晚|晚上|夜里";
// “三点建议”“一点水果”里的“点”不是时间。
const NOT_TIME = "(?!建议|意见|要求|想法|内容|注意|原因|总结|心得|体会|好处|说明|问题|钱|水|东西|五|零|\\d)";

class Scan {
  spans: [number, number][] = [];
  constructor(readonly text: string) {}
  /** 找到第一个没被占用的匹配并占下来；accept 返回 false 表示不算。 */
  take(re: RegExp, accept: (m: RegExpMatchArray) => boolean | void): boolean {
    for (const m of this.text.matchAll(new RegExp(re.source, re.flags.includes("g") ? re.flags : re.flags + "g"))) {
      const from = m.index!;
      const to = from + m[0].length;
      if (!m[0] || this.spans.some(([a, b]) => from < b && to > a) || accept(m) === false) continue;
      this.spans.push([from, to]);
      return true;
    }
    return false;
  }
  rest(): string {
    let out = "";
    let i = 0;
    for (const [a, b] of [...this.spans].sort((x, y) => x[0] - y[0])) {
      out += this.text.slice(i, a) + " ";
      i = b;
    }
    return (out + this.text.slice(i))
      .replace(/\s+/g, " ")
      .replace(/(\p{Script=Han}) (?=\p{Script=Han})/gu, "$1")
      .replace(/^[\s,，、。;；:：的]+|[\s,，、;；:：]+$/g, "")
      .trim();
  }
}

const hhmm = (h: number, m: number) => `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}`;

function scanDate(s: Scan, now: Date, out: Parsed) {
  const today = dayOf(now);
  let due: Day | undefined;
  let time: string | undefined;
  let vague: string | undefined; // “明早”“今晚”：没说几点时用的时段
  let repeat: Repeat | undefined;

  s.take(new RegExp(`提前(半|${NUM})\\s*(?:个)?(分钟|小时|天)(?:提醒(?:我)?)?`), (m) => {
    const n = m[1] === "半" ? 0.5 : num(m[1]!);
    out.remind = [Math.round(n * { 分钟: 1, 小时: 60, 天: 1440 }[m[2] as "天"]!)];
  });

  // 重复
  const n1 = (x?: string) => (x ? num(x) : 1);
  s.take(/每(?:个)?工作日/, () => void (repeat = { unit: "week", every: 1, days: [1, 2, 3, 4, 5] })) ||
    s.take(/每(?:个)?周末/, () => void (repeat = { unit: "week", every: 1, days: [6, 7] })) ||
    s.take(new RegExp(`每隔(${NUM})(?:天|日)`), (m) => void (repeat = { unit: "day", every: num(m[1]!) + 1 })) ||
    s.take(new RegExp(`每(${NUM})?(?:天|日)`), (m) => void (repeat = { unit: "day", every: n1(m[1]) })) ||
    s.take(new RegExp(`每(${NUM})?(?:个)?(?:周|星期|礼拜)(?:的)?(?:(?:周|星期)?([一二三四五六日天](?:[、,，和]?(?:周|星期)?[一二三四五六日天])*))?(?!期|末)`), (m) => {
      const days = [...(m[2] ?? "").replace(/星期|[^一二三四五六日天]/g, "")].map(weekNum);
      repeat = { unit: "week", every: n1(m[1]), days: days.length ? [...new Set(days)].sort((a, b) => a - b) : [weekday(today)] };
    }) ||
    s.take(new RegExp(`每(${NUM})?(?:个)?月(?:的)?(月底|底|最后一天|(${NUM})(?:号|日))?`), (m) => {
      const day = m[3] ? num(m[3]) : m[2] ? 31 : parts(today).d;
      if (day < 1 || day > 31) return false;
      repeat = { unit: "month", every: n1(m[1]), day };
    }) ||
    s.take(new RegExp(`每(${NUM})?年(?:的)?(?:(${NUM})月(${NUM})(?:号|日)?)?`), (m) => {
      let day = parts(today).d;
      if (m[2]) {
        const [mo, d] = [num(m[2]), num(m[3]!)];
        const y = parts(today).y;
        if (mo < 1 || mo > 12 || d < 1 || d > daysIn(2028, mo)) return false;
        const here = makeDay(y, mo, Math.min(d, daysIn(y, mo)));
        due = here >= today ? here : addMonths(here, 12, d);
        day = d;
      }
      repeat = { unit: "year", every: n1(m[1]), day };
    });

  // 多久以后
  if (!repeat) {
    s.take(new RegExp(`(?:(${NUM})(?:个)?(半)?(?:小时|钟头)|(半)(?:个)?(?:小时|钟头)|(${NUM})分钟)(?:以后|之后|后)`), (m) => {
      const min = m[4] ? num(m[4]) : m[3] ? 30 : num(m[1]!) * 60 + (m[2] ? 30 : 0);
      const t = new Date(now.getTime() + min * 60000);
      due = dayOf(t);
      time = timeOf(t);
    }) ||
      s.take(new RegExp(`(${NUM})(天|(?:个)?(?:周|星期|礼拜)|个月)(?:以后|之后|后)`), (m) => {
        const n = num(m[1]!);
        due = m[2] === "天" ? addDays(today, n) : m[2] === "个月" ? addMonths(today, n) : addDays(today, n * 7);
      });
  }

  // 哪一天
  if (!due && !repeat) {
    const { y, m: mo, d: td } = parts(today);
    const REL: Record<string, number> = { 今: 0, 明: 1, 后: 2 };
    s.take(/大后天/, () => void (due = addDays(today, 3))) ||
      s.take(/(今|明|后)(天|日(?!本)|早|晚)(上)?/, (m) => {
        if (m[1] === "后" && m[2] !== "天") return false;
        due = addDays(today, REL[m[1]!]!);
        if (m[2] === "早" || m[2] === "晚") vague = m[2];
        else if (m[3]) return false; // “今天上…”里的“上”属于后面
      }) ||
      s.take(/(今|明|后)天(?=上)/, (m) => void (due = addDays(today, REL[m[1]!]!))) ||
      s.take(/\b(today|tomorrow|tmr)\b/i, (m) => void (due = addDays(today, m[1]!.toLowerCase() === "today" ? 0 : 1))) ||
      s.take(/(\d{4})\s*[-/.年]\s*(\d{1,2})\s*[-/.月]\s*(\d{1,2})(?:日|号)?/, (m) => {
        const day = `${m[1]}-${m[2]!.padStart(2, "0")}-${m[3]!.padStart(2, "0")}`;
        if (!validDay(day)) return false;
        due = day;
      }) ||
      s.take(new RegExp(`(明年|今年)?(${NUM})月(${NUM})(?:日|号)?`), (m) => {
        const [mm, dd] = [num(m[2]!), num(m[3]!)];
        if (!(mm >= 1 && mm <= 12 && dd >= 1 && dd <= 31)) return false;
        for (const yy of m[1] === "明年" ? [y + 1] : m[1] ? [y] : [y, y + 1, y + 2, y + 3, y + 4]) {
          if (dd <= daysIn(yy, mm) && (m[1] || makeDay(yy, mm, dd) >= today)) {
            due = makeDay(yy, mm, dd);
            return;
          }
        }
        return false;
      }) ||
      s.take(/(?<![\d/.])(\d{1,2})\/(\d{1,2})(?![\d/])(?=\s|$)(?!\s*[杯勺匙碗份个斤克的])/, (m) => {
        const [mm, dd] = [Number(m[1]), Number(m[2])];
        if (mm < 1 || mm > 12 || dd < 1 || dd > daysIn(y, mm)) return false;
        const here = makeDay(y, mm, dd);
        due = here >= today ? here : makeDay(y + 1, mm, dd);
      }) ||
      s.take(/(下下|下|这|本)(?:个)?(?:周|星期|礼拜)(末|[一二三四五六日天])/, (m) => {
        const w = { 下下: 14, 下: 7, 这: 0, 本: 0 }[m[1] as "下"]!;
        due = addDays(monday(today), w + (m[2] === "末" ? 6 : weekNum(m[2]!)) - 1);
      }) ||
      s.take(/(?:周|星期|礼拜)(末|[一二三四五六日天])(?![年岁])/, (m) => {
        const want = m[1] === "末" ? 6 : weekNum(m[1]!);
        due = addDays(today, (want - weekday(today) + 7) % 7);
      }) ||
      s.take(/(下下|下)(?:个)?(?:周|星期|礼拜)/, (m) => void (due = addDays(monday(today), m[1] === "下" ? 7 : 14))) ||
      s.take(new RegExp(`(下|这|本)(?:个)?月(?:(${NUM})(?:号|日)|(底))`), (m) => {
        const first = addMonths(makeDay(y, mo, 1), m[1] === "下" ? 1 : 0);
        const last = daysIn(parts(first).y, parts(first).m);
        const d = m[3] ? last : num(m[2]!);
        if (d < 1 || d > last) return false;
        due = addDays(first, d - 1);
      }) ||
      s.take(/月底/, () => void (due = makeDay(y, mo, daysIn(y, mo)))) ||
      s.take(/下(?:个)?月(?!初|中|份)/, () => void (due = addMonths(makeDay(y, mo, 1), 1))) ||
      s.take(new RegExp(`(?<![第\\d一二三四五六七八九十])(${NUM})(?:号|日)(?!线|楼|门|机|店|本|常)`), (m) => {
        const d = num(m[1]!);
        if (!(d >= 1 && d <= 31)) return false;
        for (let k = d >= td ? 0 : 1; k < 4; k++) {
          const first = addMonths(makeDay(y, mo, 1), k);
          if (d <= daysIn(parts(first).y, parts(first).m)) {
            due = addDays(first, d - 1);
            return;
          }
        }
        return false;
      });
  }

  // 几点
  if (!time) {
    const dated = !!(due || repeat);
    const settle = (h: number, min: number, period?: string) => {
      if (h > 24 || min > 59) return false;
      if (h === 24) h = 0;
      if (period && /下午|傍晚|晚|夜/.test(period) && h < 12) h = h === 0 ? 0 : h + 12;
      else if (period === "中午" && h < 4) h += 12;
      else if (!period && h >= 1 && h < 12) {
        if (dated && due !== today) h = h < 7 ? h + 12 : h;
        else if (hhmm(h, min) <= timeOf(now)) h = h + 12 > 23 || hhmm(h + 12, min) <= timeOf(now) ? h : h + 12;
      }
      time = hhmm(h, min);
    };
    s.take(/(凌晨|早上|早晨|上午|中午|下午|傍晚|晚上|夜里)?\s*(?<!\d)([01]?\d|2[0-3])[:：]([0-5]\d)(?!\d)/, (m) => {
      const h = Number(m[2]);
      time = hhmm(m[1] && /下午|傍晚|晚|夜/.test(m[1]) && h < 12 ? h + 12 : h, Number(m[3]));
    }) ||
      s.take(/\b(\d{1,2})(?::([0-5]\d))?\s*(am|pm)\b/i, (m) => {
        const h = Number(m[1]) % 12;
        if (Number(m[1]) > 12) return false;
        time = hhmm(m[3]!.toLowerCase() === "pm" ? h + 12 : h, Number(m[2] ?? 0));
      }) ||
      s.take(new RegExp(`(${PERIODS})?\\s*(?<![\\d一二两三四五六七八九十第几])(${NUM})(?:点钟|点整|点|时(?=${NUM}分))(?:(半)|(一刻)|(三刻)|(${NUM})分?)?${NOT_TIME}`), (m) => {
        const h = num(m[2]!);
        const min = m[3] ? 30 : m[4] ? 15 : m[5] ? 45 : m[6] ? num(m[6]) : 0;
        const period = m[1] ?? vague;
        // 光秃秃的“一点”多半不是时间：快一点、买一点水果。
        if (!period && !dated && m[2] === "一" && !/点[钟整半]/.test(m[0])) return false;
        return settle(h, min, period);
      }) ||
      (dated && s.take(new RegExp(`(${PERIODS})`), (m) => void (time = PERIOD[m[1]!])));
    if (!time && vague) time = PERIOD[vague];
  }

  if (repeat && !due) {
    due = firstDue(repeat, today);
    if (due === today && time && time <= timeOf(now)) due = firstDue(repeat, addDays(today, 1));
  }
  // 只说了几点：已经过了就是明天。
  if (time && !due) due = at(today, time) > now ? today : addDays(today, 1);
  if (!due) return;
  out.due = due;
  out.time = time;
  out.repeat = repeat;
  if (time && !out.remind) out.remind = [0];
}

/**
 * 认出一句话里的日期、时间、重复、优先级（!高）、标签（#工作）和清单（~买菜）。
 * skip 里的几类不认，原样留在标题里。
 */
export function parseTask(text: string, now: Date, lists: { id: string; name: string }[] = [], skip: ReadonlySet<Kind> = new Set()): Parsed {
  const out: Parsed = { title: "", tags: [] };
  const s = new Scan(text);
  if (!skip.has("tags")) {
    while (
      s.take(/(?<=^|\s|\p{Script=Han})[#＃]([^\s#＃!！~～]{1,30})/u, (m) => {
        if (!out.tags.includes(m[1]!)) out.tags.push(m[1]!);
      })
    );
  }
  if (!skip.has("list")) {
    const byLength = lists.filter((l) => l.name).sort((a, b) => b.name.length - a.name.length);
    s.take(/[~～](\S+)/, (m) => {
      const hit = byLength.find((l) => m[1]!.startsWith(l.name));
      if (!hit) return false;
      out.list = hit.id;
      m[0] = m[0].slice(0, 1 + hit.name.length);
    });
    if (out.list !== undefined) {
      // 只占下清单的名字，后面紧跟着的字还是标题。
      const last = s.spans[s.spans.length - 1]!;
      last[1] = last[0] + 1 + byLength.find((l) => l.id === out.list)!.name.length;
    }
  }
  if (!skip.has("priority")) {
    s.take(/[!！]\s?(高|中|低)(?:优先级)?/, (m) => void (out.priority = { 高: 3, 中: 2, 低: 1 }[m[1] as "高"] as 1)) ||
      s.take(/(?<=^|\s)[!！]{1,3}(?=\s|$)/, (m) => void (out.priority = m[0].length as 1)) ||
      s.take(/(?<=^|\s)[!！]([123])(?=\s|$)/, (m) => void (out.priority = (4 - Number(m[1])) as 1));
  }
  if (!skip.has("date")) scanDate(s, now, out);
  out.title = s.rest() || text.trim();
  return out;
}
