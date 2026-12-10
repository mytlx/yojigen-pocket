import { describe, expect, test } from "bun:test";
import { addMonths, dayLabel, dayOf, monthGrid } from "../../extensions/todo/src/core/dates";
import { following, nextDue, occurrences, repeatLabel } from "../../extensions/todo/src/core/repeat";
import { parseTask, type Parsed } from "../../extensions/todo/src/core/parse";
import { alarms, emptyState, merge, newTask, patchTasks, readState, reorder, setDone, withDue, type State, type Task } from "../../extensions/todo/src/core/model";
import { countIn, groupsOf, search, tasksIn } from "../../extensions/todo/src/core/views";

// 2026-12-09 是周三。
const now = new Date(2026, 11, 9, 10, 0);
const today = "2026-12-09";

describe("日期", () => {
  test("月底、标签、月历", () => {
    expect(addMonths("2027-01-31", 1)).toBe("2027-02-28");
    expect(addMonths("2027-02-28", 1, 31)).toBe("2027-03-31");
    expect([today, "2026-12-10", "2026-12-12", "2026-12-20", "2027-01-03", "2026-12-08"].map((d) => dayLabel(d, today))).toEqual(["今天", "明天", "周六", "12月20日", "2027年1月3日", "昨天"]);
    const grid = monthGrid(2026, 12, 1);
    expect([grid[0], grid.at(-1), grid.length % 7]).toEqual(["2026-11-30", "2027-01-03", 0]);
    expect(monthGrid(2026, 12, 7)[0]).toBe("2026-11-29");
  });
});

describe("识别一句话", () => {
  const show = (p: Parsed) => [p.title, [p.due, p.time].filter(Boolean).join(" "), p.repeat ? repeatLabel(p.repeat) : ""].filter(Boolean).join(" | ");
  const cases: [string, string][] = [
    ["明天下午3点开会", "开会 | 2026-12-10 15:00"],
    ["明天上午九点半交周报", "交周报 | 2026-12-10 09:30"],
    ["后天 取快递", "取快递 | 2026-12-11"],
    ["今晚看电影", "看电影 | 2026-12-09 20:00"],
    ["今晚8点看电影", "看电影 | 2026-12-09 20:00"],
    ["明早跑步", "跑步 | 2026-12-10 09:00"],
    ["明天上课", "上课 | 2026-12-10"],
    ["今天上线新版本", "上线新版本 | 2026-12-09"],
    ["周五交房租", "交房租 | 2026-12-11"],
    ["周三例会", "例会 | 2026-12-09"],
    ["下周三例会", "例会 | 2026-12-16"],
    ["下周整理照片", "整理照片 | 2026-12-14"],
    ["这周末大扫除", "大扫除 | 2026-12-12"],
    ["12月25日圣诞聚会", "圣诞聚会 | 2026-12-25"],
    ["1月3号体检", "体检 | 2027-01-03"],
    ["2027-02-01 续费域名", "续费域名 | 2027-02-01"],
    ["12/20 买票", "买票 | 2026-12-20"],
    ["5号还信用卡", "还信用卡 | 2027-01-05"],
    ["月底对账", "对账 | 2026-12-31"],
    ["下个月10号交物业费", "交物业费 | 2027-01-10"],
    ["三天后复诊", "复诊 | 2026-12-12"],
    ["两周后复查", "复查 | 2026-12-23"],
    ["半小时后关火", "关火 | 2026-12-09 10:30"],
    ["一个半小时后出门", "出门 | 2026-12-09 11:30"],
    ["20分钟后喝水", "喝水 | 2026-12-09 10:20"],
    ["3点开会", "开会 | 2026-12-09 15:00"],
    ["9:30 站会", "站会 | 2026-12-10 09:30"],
    ["18:30接孩子", "接孩子 | 2026-12-09 18:30"],
    ["每天早上8点吃药", "吃药 | 2026-12-10 08:00 | 每天"],
    ["每周一、三、五健身", "健身 | 2026-12-09 | 每周一、三、五"],
    ["每个工作日9:00打卡", "打卡 | 2026-12-10 09:00 | 每个工作日"],
    ["每两周周五", "每两周周五 | 2026-12-11 | 每 2 周的周五"],
    ["每月15号还房贷", "还房贷 | 2026-12-15 | 每月 15 日"],
    ["每月底对账", "对账 | 2026-12-31 | 每月月底"],
    ["每年3月8日买花", "买花 | 2027-03-08 | 每年"],
    ["每隔一天浇花", "浇花 | 2026-12-09 | 每 2 天"],
    ["tomorrow 3pm call Bob", "call Bob | 2026-12-10 15:00"],
    // 这些不是日期
    ["写三点建议", "写三点建议"],
    ["快一点写完", "快一点写完"],
    ["买一点水果", "买一点水果"],
    ["坐2号线去公司", "坐2号线去公司"],
    ["学日语第3课", "学日语第3课"],
    ["1/2 杯牛奶的配方里", "1/2 杯牛奶的配方里"],
    ["升级到 1.2.3", "升级到 1.2.3"],
  ];
  for (const [text, want] of cases) test(text, () => expect(show(parseTask(text, now))).toBe(want));

  test("优先级、标签、清单、提醒", () => {
    const lists = [{ id: "a", name: "工作" }, { id: "b", name: "工作日志" }];
    const p = parseTask("明天10点 交方案 !高 #项目A #急 ~工作日志 提前半小时提醒", now, lists);
    expect(p).toMatchObject({ title: "交方案", due: "2026-12-10", time: "10:00", priority: 3, tags: ["项目A", "急"], list: "b", remind: [30] });
    expect(parseTask("~工作交方案", now, lists)).toMatchObject({ title: "交方案", list: "a" });
    expect(parseTask("约 ~没有的清单", now, lists)).toEqual({ title: "约 ~没有的清单", tags: [] });
    expect(parseTask("太好了！！", now).priority).toBeUndefined();
    expect(parseTask("交方案 !!!", now).priority).toBe(3);
    expect(parseTask("C# 入门 issue#12", now)).toMatchObject({ title: "C# 入门 issue#12", tags: [] });
  });
  test("可以不认某一类；全是日期时标题保留原文", () => {
    expect(parseTask("明天 #a", now, [], new Set(["date" as const]))).toEqual({ title: "明天", tags: ["a"] });
    expect(parseTask("明天", now)).toMatchObject({ title: "明天", due: "2026-12-10" });
  });
});

describe("重复", () => {
  test("下一次", () => {
    expect(following({ unit: "week", every: 1, days: [1, 3, 5] }, today)).toBe("2026-12-11");
    expect(following({ unit: "week", every: 2, days: [1, 3] }, today)).toBe("2026-12-21");
    expect(following({ unit: "month", every: 1, day: 31 }, "2027-02-28")).toBe("2027-03-31");
    expect(following({ unit: "year", every: 1, day: 29 }, "2028-02-29")).toBe("2029-02-28");
    expect(following({ unit: "day", every: 1, until: today }, today)).toBeNull();
  });
  test("拖久了才完成，跳过已经过去的", () => {
    expect(nextDue({ unit: "day", every: 1 }, "2026-12-01", today)).toBe(today);
    expect(nextDue({ unit: "week", every: 1, days: [1] }, "2026-11-30", today)).toBe("2026-12-14");
    expect(nextDue({ unit: "day", every: 1 }, today, today)).toBe("2026-12-10");
    expect(nextDue({ unit: "day", every: 3, fromDone: true }, "2026-12-01", today)).toBe("2026-12-12");
  });
  test("日历上的以后几次", () => {
    expect(occurrences({ unit: "week", every: 1, days: [3] }, today, "2026-12-01", "2026-12-31")).toEqual(["2026-12-16", "2026-12-23", "2026-12-30"]);
  });
});

const make = (...list: Partial<Task>[]): State => {
  const s = emptyState();
  s.tasks = list.map((f, i) => newTask(s, { id: `t${i}`, title: `任务${i}`, order: i, created: i + 1, ...f }));
  return s;
};

describe("任务", () => {
  test("完成重复任务：留一条记录，本身挪到下一次，子任务重来", () => {
    const s = setDone(make({ due: today, repeat: { unit: "day", every: 1 }, subs: [{ id: "x", title: "a", done: true }] }), ["t0"], true, now);
    expect(s.tasks).toHaveLength(2);
    expect(s.tasks[0]).toMatchObject({ due: "2026-12-10", subs: [{ id: "x", title: "a" }] });
    expect([s.tasks[0]!.done, s.tasks[0]!.subs[0]!.done]).toEqual([undefined, undefined]);
    expect(s.tasks[1]).toMatchObject({ due: today, done: now.getTime(), repeat: undefined });
    expect(s.tasks[1]!.subs[0]!.done).toBe(true);
  });
  test("重复到头了就真的完成", () => {
    const s = setDone(make({ due: today, repeat: { unit: "day", every: 1, until: today } }), ["t0"], true, now);
    expect(s.tasks).toHaveLength(1);
    expect(s.tasks[0]!.done).toBe(now.getTime());
  });
  test("改日期", () => {
    const t = make({ due: today, repeat: { unit: "week", every: 1, days: [3] } }).tasks[0]!;
    expect(withDue(t, "2026-12-11").repeat?.days).toEqual([5]);
    expect(withDue(t, undefined)).toMatchObject({ due: undefined, repeat: undefined, remind: [] });
    expect(withDue(t, today, "10:00").remind).toEqual([0]);
  });
  test("拖动排序", () => {
    const s = make({}, {}, {}, {});
    const names = (x: State) => groupsOf(x, "inbox", today)[0]!.tasks.map((t) => t.id).join();
    expect(names(reorder(s, ["t3"], s.tasks, "t0", false))).toBe("t3,t0,t1,t2");
    expect(names(reorder(s, ["t0", "t1"], s.tasks, "t2", true))).toBe("t2,t0,t1,t3");
    const same = make({ order: 1 }, { order: 1 }, { order: 1 });
    expect(names(reorder(same, ["t2"], same.tasks, "t0", true))).toBe("t0,t2,t1");
  });
  test("提醒", () => {
    const s = make(
      { due: today, time: "15:00", remind: [0, 30] },
      { due: "2026-12-10", remind: [0] },
      { due: today, time: "09:00", remind: [0] },
      { due: today, time: "11:00", remind: [0], done: 1 },
      { due: today, time: "08:00", remind: [0], repeat: { unit: "day", every: 1 } },
    );
    const a = alarms(s, now);
    expect(a.slice(0, 2).map((x) => [x.id, x.body])).toEqual([[`t0~${today}~30`, "今天 15:00"], [`t0~${today}~0`, "今天 15:00"]]);
    expect(a.filter((x) => x.id.startsWith("t1")).map((x) => [new Date(x.at).getHours(), x.body])).toEqual([[9, "今天"]]);
    expect(a.filter((x) => x.id.startsWith("t2") || x.id.startsWith("t3"))).toEqual([]);
    expect(a.filter((x) => x.id.startsWith("t4"))).toHaveLength(5);
    const z = alarms(patchTasks(s, ["t2"], () => ({ snooze: now.getTime() + 600000 })), now);
    expect(z[0]!.id).toBe("t2~s");
  });
});

describe("视图", () => {
  const s = make({ due: "2026-12-08" }, { due: today, priority: 3 }, { due: "2026-12-12", tags: ["急"] }, { list: "L", section: "s1" }, { done: now.getTime() }, { deleted: 1, due: today });
  s.lists = [{ id: "L", name: "工作", color: "#000", folder: "", sections: [{ id: "s1", name: "进行中" }, { id: "s2", name: "待测" }] }];
  const shape = (v: string, x = s) => groupsOf(x, v, today).map((g) => `${g.title}:${g.tasks.map((t) => t.id).join()}`);
  test("今天、最近七天、清单分组、已完成、垃圾桶", () => {
    expect(shape("today")).toEqual(["已过期:t0", "今天:t1", "已完成:t4"]);
    expect(shape("week").map((x) => x.split(":")[1])).toEqual(["t0", "t1", "t2"]);
    expect(shape("list:L")).toEqual(["进行中:t3", "待测:"]);
    expect(shape("tag:急")).toEqual([":t2"]);
    expect(shape("trash")).toEqual([":t5"]);
    expect(tasksIn(s, "done", today).map((t) => t.id)).toEqual(["t4"]);
    expect(countIn(s, "today", today)).toBe(2);
  });
  test("归档的清单只在自己里面看得到", () => {
    const x = { ...s, lists: [{ ...s.lists[0]!, archived: true }] };
    expect(tasksIn(x, "all", today).some((t) => t.id === "t3")).toBe(false);
    expect(tasksIn(x, "list:L", today)).toHaveLength(1);
  });
  test("搜索", () => {
    expect(search(s, "任务 #急").map((t) => t.id)).toEqual(["t2"]);
    expect(search(s, "任务5")).toEqual([]);
  });
});

describe("存取", () => {
  test("缺的字段补上，坏的数据报错而不是当成空的", () => {
    const s = readState('{"tasks":[{"id":"a","title":"x","due":"2026-13-40","list":"没有了"}]}');
    expect(s.tasks[0]).toMatchObject({ due: undefined, list: "", tags: [], subs: [], priority: 0 });
    expect(() => readState("{}")).toThrow();
    expect(() => readState("")).toThrow();
    expect(() => readState('{"v":9,"tasks":[]}')).toThrow();
  });
  test("两个窗口各改各的，合并后都在", () => {
    const base = make({}, {}, {});
    const mine = patchTasks(base, ["t0"], () => ({ title: "我改的" }));
    const mine2 = { ...mine, tasks: [...mine.tasks.filter((t) => t.id !== "t2"), newTask(mine, { id: "new", title: "我加的" })] };
    const theirs = readState(JSON.stringify({ ...patchTasks(base, ["t1"], () => ({ title: "对方改的" })), tasks: [...patchTasks(base, ["t1"], () => ({ title: "对方改的" })).tasks, newTask(base, { id: "b", title: "对方加的" })] }));
    const m = merge(base, mine2, theirs);
    expect(m.tasks.map((t) => t.title).sort()).toEqual(["我加的", "我改的", "对方加的", "对方改的"].sort());
  });
  test("日期按本地时间", () => expect(dayOf(new Date(2026, 0, 1, 0, 5))).toBe("2026-01-01"));
});
