import { useEffect, useState } from "preact/hooks";
import { pocket, type SearchDoc } from "../../sdk/pocket";
import { dayOf, weekday } from "./core/dates";
import { alarms, emptyState, merge, purgeTasks, readState, type State } from "./core/model";

const FILE = "todo.json";
const TRASH_DAYS = 30;

/**
 * 全部数据和它的存取。数据在扩展的私有目录里，一个文件；主窗口和独立窗口同时开着时，
 * 一边存了另一边会收到通知，把对方的改动并进来。
 */
class Store {
  state: State = emptyState();
  ready = false;
  error = "";
  private base: State = this.state; // 上一次和文件一致时的状态
  private own: string[] = []; // 自己最近写过的内容，收到自己的通知时认得出来
  private undoStack: { before: State; after: State; label: string }[] = [];
  private listeners = new Set<() => void>();
  private timer: ReturnType<typeof setTimeout> | undefined;
  private writing = false;
  private lastAlarms = "";
  private lastSearch = "";

  private emit() {
    for (const fn of this.listeners) fn();
  }
  subscribe(fn: () => void) {
    this.listeners.add(fn);
    return () => void this.listeners.delete(fn);
  }

  async load() {
    try {
      const tree = await pocket.fs.tree("");
      let loadedText = "";
      if (tree.some((n) => n.path === FILE)) {
        loadedText = await pocket.fs.read("", FILE);
        this.state = readState(loadedText);
      }
      const old = Date.now() - TRASH_DAYS * 86400000;
      this.base = this.state;
      this.ready = true;
      this.error = "";
      // 先完成 this.base 和 this.ready 初始化，再执行每日备份，确保 settings.backup = today 能被 flush() 持久化写盘。
      if (loadedText) await this.backup(loadedText);
      if (this.state.tasks.some((t) => t.deleted && t.deleted < old)) this.set(purgeTasks(this.state, (t) => !!t.deleted && t.deleted < old));
      this.syncAlarms();
      this.syncSearch();
    } catch (e) {
      // 读不懂就停在这里：不能拿一份空的去盖掉它。
      this.error = (e as Error).message || String(e);
    }
    this.emit();
  }

  /** 从最近一份可解析的按周轮换备份（backup-1.json ~ backup-7.json）恢复数据。 */
  async restoreLatestBackup(): Promise<string> {
    const tree = await pocket.fs.tree("");
    const backups = tree
      .filter((n) => !n.isDir && /^backup-[1-7]\.json$/i.test(n.path))
      .sort((a, b) => (b.modified || 0) - (a.modified || 0));
    if (!backups.length) {
      throw new Error("没有找到可用的备份文件");
    }
    let lastErr: unknown;
    for (const b of backups) {
      try {
        const text = await pocket.fs.read("", b.path);
        const parsed = readState(text);
        await pocket.fs.write("", FILE, JSON.stringify(parsed));
        this.state = parsed;
        this.base = parsed;
        this.ready = true;
        this.error = "";
        this.syncAlarms();
        this.syncSearch();
        this.emit();
        return b.path;
      } catch (e) {
        lastErr = e;
      }
    }
    throw new Error(`全部备份均无法解析：${(lastErr as Error)?.message || String(lastErr)}`);
  }

  /** 每天第一次打开时留一份，按星期几轮换，最多七份。 */
  private async backup(text: string) {
    const today = dayOf(new Date());
    if (this.state.settings.backup === today || !this.state.tasks.length) return;
    try {
      await pocket.fs.write("", `backup-${weekday(today)}.json`, text);
      this.state = { ...this.state, settings: { ...this.state.settings, backup: today } };
      this.schedule(0);
    } catch {
      // 备份没写成不影响使用，明天再试。
    }
  }

  /** 换成新的状态。label 有值时可以撤销；slow 用在打字上，停下来再存。 */
  set(next: State, label = "", slow = false) {
    if (next === this.state || !this.ready) return;
    if (label) {
      this.undoStack.push({ before: this.state, after: next, label });
      if (this.undoStack.length > 50) this.undoStack.shift();
    }
    this.state = next;
    this.emit();
    this.schedule(slow ? 400 : 0);
  }

  update(fn: (s: State) => State, label = "", slow = false) {
    this.set(fn(this.state), label, slow);
  }

  /** 撤销上一步，返回它的名字。只退回那一步动过的条目，之后打的字还在。 */
  undo(): string {
    const last = this.undoStack.pop();
    if (!last) return "";
    this.set(merge(last.after, this.state, last.before));
    return last.label;
  }

  private schedule(ms: number) {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.flush(), ms);
  }

  /** 马上存下还没存的改动。 */
  flush = async () => {
    clearTimeout(this.timer);
    if (!this.ready || this.writing || this.state === this.base) return;
    this.writing = true;
    const saving = this.state;
    const text = JSON.stringify(saving);
    this.own = [...this.own.slice(-7), text];
    try {
      await pocket.fs.write("", FILE, text);
      this.base = saving;
      this.syncAlarms();
      this.syncSearch();
    } catch (e) {
      void pocket.ui.toast(`没有存下来：${(e as Error).message}`, true);
      this.schedule(3000);
      return;
    } finally {
      this.writing = false;
    }
    if (this.state !== saving) this.schedule(0);
  };

  /** 别的窗口存了一次。 */
  async pull() {
    if (!this.ready) return;
    try {
      const text = await pocket.fs.read("", FILE);
      if (this.own.includes(text)) return;
      const theirs = readState(text);
      const mine = this.state;
      const next = mine === this.base ? theirs : merge(this.base, mine, theirs);
      this.base = theirs;
      this.state = next;
      this.own = [];
      this.undoStack = []; // 撤销会把对方的改动一起退回去，不如不给
      this.syncSearch();
      this.emit();
      if (next !== theirs) this.schedule(0);
    } catch {
      // 正好写到一半，下一次通知再读。
    }
  }

  /** 把提醒交给宿主：窗口关着、应用重启过也会到点通知。 */
  private syncAlarms() {
    const list = alarms(this.state, new Date());
    const text = JSON.stringify(list);
    if (text === this.lastAlarms || !pocket.reminders) return;
    this.lastAlarms = text;
    pocket.reminders.set(list).catch((e: Error) => {
      this.lastAlarms = "";
      void pocket.ui.toast(`提醒没有设好：${e.message}`, true);
    });
  }

  /** 把待办任务同步到宿主静态搜索索引：页面关着也能在主搜索框里搜到。 */
  private syncSearch() {
    if (!pocket.search) return;
    const listMap = new Map(this.state.lists.map((l) => [l.id, l.name]));
    const priLabel = ["", "低优先级", "中优先级", "高优先级"];
    const active = this.state.tasks.filter((t) => !t.deleted);
    // 未完成的排前面，已完成的放后面
    active.sort((a, b) => {
      const ad = a.done ? 1 : 0;
      const bd = b.done ? 1 : 0;
      if (ad !== bd) return ad - bd;
      return (b.created || 0) - (a.created || 0);
    });
    const docs: SearchDoc[] = active.map((t) => {
      const parts: string[] = [];
      if (t.done) parts.push("已完成");
      const listName = t.list ? listMap.get(t.list) : "";
      if (listName) parts.push(listName);
      if (t.due) parts.push(t.time ? `${t.due} ${t.time}` : t.due);
      if (t.priority) parts.push(priLabel[t.priority] ?? "");
      if (t.tags?.length) parts.push(t.tags.map((g) => `#${g}`).join(" "));
      const keywords = [...(t.tags ?? []), ...(listName ? [listName] : [])];
      const previewLines = [t.done ? `[已完成] ${t.title}` : t.title];
      if (parts.length) previewLines.push(parts.join(" · "));
      if (t.note) previewLines.push("", t.note);
      return {
        id: t.id,
        title: t.done ? `✓ ${t.title}` : t.title,
        subtitle: parts.filter(Boolean).join(" · "),
        keywords,
        body: t.note ?? "",
        icon: "svg:todo",
        tool: "todo",
        args: { task: t.id },
        preview: { type: "text", text: previewLines.join("\n") },
        actions: [
          { type: "openTool", title: "在待办清单中打开", tool: "todo", args: { task: t.id } },
          { type: "copy", title: "复制任务", text: t.note ? `${t.title}\n${t.note}` : t.title },
        ],
        updatedAt: t.created || 0,
      };
    });
    const text = JSON.stringify(docs);
    if (text === this.lastSearch) return;
    this.lastSearch = text;
    pocket.search.replace("todo", docs).catch(() => {
      this.lastSearch = "";
    });
  }
}

export const store = new Store();

export function startStore() {
  pocket.on("fs", (e: { path?: string; root?: string }) => {
    if (!e.root && e.path === FILE) void store.pull();
  });
  // 窗口随时会被收起来，离开前把还没存的存掉。Esc 会直接关掉页面，抢在它前面。
  window.addEventListener("blur", () => void store.flush());
  window.addEventListener("pagehide", () => void store.flush());
  document.addEventListener("visibilitychange", () => void store.flush());
  window.addEventListener("keydown", (e) => e.key === "Escape" && void store.flush(), true);
  return store.load();
}

export function useStore(): State {
  const [, bump] = useState(0);
  useEffect(() => store.subscribe(() => bump((n) => n + 1)), []);
  return store.state;
}

/** 现在的时间，每半分钟更新一次：过了零点“今天”要换，到点的任务要变成过期。 */
export function useNow(): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const tick = () => setNow(new Date());
    const t = setInterval(tick, 30000);
    window.addEventListener("focus", tick);
    return () => {
      clearInterval(t);
      window.removeEventListener("focus", tick);
    };
  }, []);
  return now;
}
