import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import type { ComponentChildren } from "preact";
import { ArrowDown, ArrowDownToLine, ChevronRight, Copy, Download, FolderOpen, ScrollText, Search, Trash2, X } from "lucide-preact";
import { Launcher, Settings, type LogEntry, type LogFeed } from "../mygo";
import type { SectionProps } from "./app";
import { Row, Section, Toggle } from "./ui";
import "./logs.css";

type Level = "" | "error" | "warn" | "info" | "debug";

const levels: { value: Level; label: string }[] = [
  { value: "", label: "全部" },
  { value: "error", label: "错误" },
  { value: "warn", label: "警告" },
  { value: "info", label: "信息" },
  { value: "debug", label: "调试" },
];
const levelName: Record<string, string> = { error: "错误", warn: "警告", info: "信息", debug: "调试" };

const pad = (n: number, w = 2) => String(n).padStart(w, "0");
const clock = (t: number) => {
  const d = new Date(t);
  return { hms: `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`, ms: pad(d.getMilliseconds(), 3) };
};
const dayKey = (t: number) => (t ? new Date(t).toDateString() : "");
function dayLabel(t: number) {
  const d = new Date(t);
  const today = new Date();
  const yesterday = new Date(Date.now() - 864e5);
  const md = `${d.getMonth() + 1} 月 ${d.getDate()} 日`;
  if (d.toDateString() === today.toDateString()) return `今天 · ${md}`;
  if (d.toDateString() === yesterday.toDateString()) return `昨天 · ${md}`;
  return d.getFullYear() === today.getFullYear() ? md : `${d.getFullYear()} 年 ${md}`;
}
function fileSize(n: number) {
  if (n < 1024) return `${n} B`;
  if (n < 1 << 20) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1 << 20)).toFixed(1)} MB`;
}
function asText(e: LogEntry) {
  const d = e.time ? new Date(e.time) : null;
  const stamp = d ? `${d.getFullYear()}/${pad(d.getMonth() + 1)}/${pad(d.getDate())} ${clock(e.time).hms}.${clock(e.time).ms} ` : "";
  return `${stamp}[${e.level.toUpperCase()}] ${e.source ? `[${e.source}] ` : ""}${e.message}`;
}

/** 把查询词在文字里标出来。 */
function marked(text: string, query: string): ComponentChildren {
  if (!query) return text;
  const lower = text.toLowerCase();
  const out: ComponentChildren[] = [];
  let from = 0;
  for (let i = lower.indexOf(query); i >= 0; i = lower.indexOf(query, from)) {
    if (i > from) out.push(text.slice(from, i));
    out.push(<mark key={i}>{text.slice(i, i + query.length)}</mark>);
    from = i + query.length;
  }
  out.push(text.slice(from));
  return out;
}

const limitHint = 4000;

export function Logs({ config, update }: SectionProps) {
  const [entries, setEntries] = useState<LogEntry[]>([]);
  const [meta, setMeta] = useState<Omit<LogFeed, "entries" | "reset" | "epoch"> | null>(null);
  const [loading, setLoading] = useState(true);
  const [readError, setReadError] = useState("");
  const [level, setLevel] = useState<Level>("");
  const [source, setSource] = useState("");
  const [query, setQuery] = useState("");
  const [follow, setFollow] = useState(true);
  const [unseen, setUnseen] = useState(0);
  const [open, setOpen] = useState<Set<number>>(new Set());
  const [confirmClear, setConfirmClear] = useState(false);
  const [busy, setBusy] = useState(false);
  const [toast, setToast] = useState<{ text: string; error?: boolean; id: number } | null>(null);
  const [revision, setRevision] = useState(0);
  // 第一次读到的最后一条；之后新来的才有进场动画。
  const baseline = useRef(Number.MAX_SAFE_INTEGER);
  const viewport = useRef<HTMLDivElement>(null);
  // 停止跟随时看到的最后一条；之后列表里多出来的就是「新日志」。
  const seenSeq = useRef(0);

  const say = (text: string, error = false) => setToast({ text, error, id: Date.now() });
  useEffect(() => {
    if (!toast) return;
    const t = setTimeout(() => setToast(null), 2600);
    return () => clearTimeout(t);
  }, [toast]);

  // 轮询新日志：只在窗口看得见时读。
  useEffect(() => {
    let disposed = false;
    let epoch = "";
    let after = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function poll() {
      clearTimeout(timer);
      if (disposed || document.hidden) return;
      try {
        const feed = await Settings.logFeed(epoch, after);
        if (disposed) return;
        const { entries: fresh, reset, epoch: nextEpoch, ...rest } = feed;
        setMeta(rest);
        if (reset) {
          setEntries(fresh);
          setOpen(new Set());
          baseline.current = fresh.at(-1)?.seq ?? 0;
        } else if (fresh.length) {
          setEntries((old) => {
            const merged = old.concat(fresh);
            return merged.length > limitHint + 500 ? merged.slice(-limitHint) : merged;
          });
        }
        epoch = nextEpoch;
        after = fresh.at(-1)?.seq ?? after;
        setReadError("");
      } catch (e) {
        if (!disposed) setReadError(String(e));
      } finally {
        if (!disposed) {
          setLoading(false);
          timer = setTimeout(poll, 700);
        }
      }
    }
    const onVisible = () => !document.hidden && void poll();
    document.addEventListener("visibilitychange", onVisible);
    void poll();
    return () => {
      disposed = true;
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [revision]);

  const q = query.trim().toLowerCase();
  const sources = useMemo(() => {
    const counts = new Map<string, number>();
    for (const e of entries) counts.set(e.source, (counts.get(e.source) ?? 0) + 1);
    return [...counts.entries()].sort((a, b) => b[1] - a[1]);
  }, [entries]);
  // 级别按钮上的数字跟着来源和搜索走，点之前就知道有几条。
  const narrowed = useMemo(
    () => entries.filter((e) => (!source || e.source === source) && (!q || e.message.toLowerCase().includes(q) || e.source.toLowerCase().includes(q))),
    [entries, source, q],
  );
  const counts = useMemo(() => {
    const c: Record<string, number> = { "": narrowed.length, error: 0, warn: 0, info: 0, debug: 0 };
    for (const e of narrowed) c[e.level] = (c[e.level] ?? 0) + 1;
    return c;
  }, [narrowed]);
  const visible = useMemo(() => (level ? narrowed.filter((e) => e.level === level) : narrowed), [narrowed, level]);
  const filtered = !!(level || source || q);

  useLayoutEffect(() => {
    const el = viewport.current;
    if (el && follow) el.scrollTop = el.scrollHeight;
  }, [visible, follow]);

  useEffect(() => {
    if (follow) {
      seenSeq.current = visible.at(-1)?.seq ?? 0;
      setUnseen(0);
      return;
    }
    let n = 0;
    for (let i = visible.length - 1; i >= 0 && visible[i]!.seq > seenSeq.current; i--) n++;
    setUnseen(n);
  }, [visible, follow]);

  function jumpToLatest() {
    setFollow(true);
    const el = viewport.current;
    el?.scrollTo({ top: el.scrollHeight, behavior: "smooth" });
  }

  function toggleOpen(seq: number) {
    setOpen((old) => {
      const next = new Set(old);
      if (next.has(seq)) next.delete(seq);
      else next.add(seq);
      return next;
    });
  }

  async function copy(list: LogEntry[], what: string) {
    if (!list.length) return;
    await Launcher.copyText(list.map(asText).join("\n"));
    say(`已复制${what}`);
  }

  async function exportLog() {
    setBusy(true);
    try {
      if (await Settings.exportLog({ level, source, query })) say(filtered ? `已导出筛选出的 ${visible.length} 条` : "日志已导出");
    } catch (e) {
      say("导出失败 · " + String(e), true);
    } finally {
      setBusy(false);
    }
  }

  async function clear() {
    setBusy(true);
    try {
      await Settings.clearLogs();
      setEntries([]);
      setConfirmClear(false);
      setFollow(true);
      setRevision((v) => v + 1);
      say("日志已清空");
    } catch (e) {
      say("清空失败 · " + String(e), true);
    } finally {
      setBusy(false);
    }
  }

  // 列表：按天分段；之前运行留下的记录和这次之间画一条分隔。
  const rows: ComponentChildren[] = [];
  let lastDay = "";
  let lastPrior: boolean | undefined;
  for (const e of visible) {
    const prior = !!e.prior;
    if (lastPrior && !prior) {
      rows.push(
        <div class="lg-divider is-run" key={`run-${e.seq}`}>
          <span>本次运行</span>
        </div>,
      );
      lastDay = "";
    }
    lastPrior = prior;
    const day = dayKey(e.time);
    if (day && day !== lastDay) {
      rows.push(
        <div class="lg-divider" key={`day-${e.seq}`}>
          <span>{dayLabel(e.time)}</span>
        </div>,
      );
      lastDay = day;
    }
    const [first = "", ...more] = e.message.split("\n");
    const isOpen = open.has(e.seq);
    const t = e.time ? clock(e.time) : null;
    rows.push(
      <div key={e.seq} class={`lg-row lv-${e.level}${prior ? " is-prior" : ""}${e.seq > baseline.current ? " is-new" : ""}${isOpen ? " is-open" : ""}`}>
        <time class="lg-time" title={e.time ? new Date(e.time).toLocaleString() : "时间未知"}>
          {t ? (
            <>
              {t.hms}
              <small>.{t.ms}</small>
            </>
          ) : (
            "--:--:--"
          )}
        </time>
        <span class="lg-level">{levelName[e.level] ?? e.level}</span>
        {e.source ? (
          <button class={`lg-src${source === e.source ? " is-on" : ""}`} title={source === e.source ? "显示全部来源" : `只看「${e.source}」`} onClick={() => setSource(source === e.source ? "" : e.source)}>
            {marked(e.source, q)}
          </button>
        ) : (
          <span class="lg-src is-none" />
        )}
        <div class="lg-msg">
          <div class="lg-first">
            {marked(first, q)}
            {more.length > 0 && (
              <button class="lg-more" onClick={() => toggleOpen(e.seq)} aria-expanded={isOpen}>
                <ChevronRight size={12} strokeWidth={2.4} />
                {isOpen ? "收起" : `还有 ${more.length} 行`}
              </button>
            )}
          </div>
          {more.length > 0 && (
            <div class="lg-detail">
              <div>{marked(more.join("\n"), q)}</div>
            </div>
          )}
        </div>
        <button class="lg-copy" title="复制这一条" onClick={() => void copy([e], "这一条")}>
          <Copy size={13} />
        </button>
      </div>,
    );
  }

  const emptyText = loading
    ? "正在读取日志…"
    : entries.length === 0
      ? "还没有日志"
      : filtered
        ? "没有符合筛选条件的日志"
        : "还没有日志";

  return (
    <>
      <Section title="记录">
        <Row
          label="保存到日志文件"
          description="把日志写进本机的日志文件，重启后还能看到。单个文件满 2 MB 自动轮转，最多保留约 6 MB。关闭时，下面的列表只显示本次运行的日志"
        >
          <Toggle label="保存到日志文件" checked={config.diagnosticLogging} onChange={(v) => update((c) => (c.diagnosticLogging = v))} />
        </Row>
        <Row label="详细日志" description="额外记录调试信息：读取选中文字用了哪种方式、执行了哪个动作、快捷键注册了几个。排查问题时打开，平时关着就好；不会记录你选中或输入的内容">
          <Toggle label="详细日志" checked={config.debugLogging} onChange={(v) => update((c) => (c.debugLogging = v))} />
        </Row>
      </Section>

      <section class="lg-console" aria-label="日志">
        <header class="lg-toolbar">
          <label class="lg-search">
            <Search size={14} />
            <input
              value={query}
              placeholder="搜索消息或来源"
              spellcheck={false}
              autocomplete="off"
              onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
              onKeyDown={(e) => e.key === "Escape" && query && (e.stopPropagation(), setQuery(""))}
            />
            {query && (
              <button class="lg-search-clear" title="清除搜索" onClick={() => setQuery("")}>
                <X size={12} strokeWidth={2.6} />
              </button>
            )}
          </label>
          <select class="lg-source" value={source} onChange={(e) => setSource((e.target as HTMLSelectElement).value)} title="按来源筛选">
            <option value="">全部来源</option>
            {sources.map(([s, n]) => (
              <option key={s} value={s}>
                {s || "（未标注）"} · {n}
              </option>
            ))}
            {source && !sources.some(([s]) => s === source) && <option value={source}>{source} · 0</option>}
          </select>
          <div class="lg-actions">
            <button class="lg-icon" title={filtered ? "复制筛选出的日志" : "复制全部日志"} disabled={!visible.length} onClick={() => void copy(visible, filtered ? `筛选出的 ${visible.length} 条` : `全部 ${visible.length} 条`)}>
              <Copy size={15} />
            </button>
            <button class="lg-icon" title={filtered ? "把筛选出的日志导出成文件" : "导出日志"} disabled={busy || !visible.length} onClick={() => void exportLog()}>
              <Download size={15} />
            </button>
            <button class="lg-icon" title="打开日志文件夹" onClick={() => void Settings.openFolder("logs").catch((e) => say(String(e), true))}>
              <FolderOpen size={15} />
            </button>
            <button class={`lg-icon is-danger${confirmClear ? " is-on" : ""}`} title="清空日志" disabled={busy} onClick={() => setConfirmClear(!confirmClear)}>
              <Trash2 size={15} />
            </button>
          </div>
        </header>
        <div class="lg-levels" role="radiogroup" aria-label="按级别筛选">
          {levels.map((l) => (
            <button key={l.value} role="radio" aria-checked={level === l.value} class={`lg-chip lv-${l.value || "all"}${level === l.value ? " is-on" : ""}`} onClick={() => setLevel(l.value)}>
              <span class="lg-dot" />
              {l.label}
              <b key={counts[l.value]}>{counts[l.value] ?? 0}</b>
            </button>
          ))}
          {filtered && (
            <button
              class="lg-reset"
              onClick={() => {
                setLevel("");
                setSource("");
                setQuery("");
              }}
            >
              清除筛选
            </button>
          )}
        </div>
        <div class={`lg-confirm${confirmClear ? " is-shown" : ""}`} aria-hidden={!confirmClear}>
          <div>
            <span>清空列表和全部日志文件（包括轮转出的旧文件）？清空后无法恢复。</span>
            <button class="st-button" tabIndex={confirmClear ? 0 : -1} disabled={busy} onClick={() => setConfirmClear(false)}>
              取消
            </button>
            <button class="st-button is-danger" tabIndex={confirmClear ? 0 : -1} disabled={busy} onClick={() => void clear()}>
              清空
            </button>
          </div>
        </div>
        {readError && (
          <div class="st-banner" role="alert">
            {readError}
          </div>
        )}
        <div class="lg-body">
          <div
            ref={viewport}
            class="lg-list"
            tabIndex={0}
            aria-label="日志内容"
            onScroll={(e) => {
              const el = e.currentTarget;
              const atBottom = el.scrollHeight - el.clientHeight - el.scrollTop < 12;
              if (atBottom !== follow) setFollow(atBottom);
            }}
          >
            {rows.length ? (
              rows
            ) : (
              <div class="lg-empty">
                <ScrollText size={30} strokeWidth={1.5} />
                <span>{emptyText}</span>
                {!loading && filtered && entries.length > 0 && <small>换个关键词，或点上面的「清除筛选」</small>}
              </div>
            )}
          </div>
          <button class={`lg-jump${!follow && unseen > 0 ? " is-shown" : ""}`} tabIndex={!follow && unseen > 0 ? 0 : -1} onClick={jumpToLatest}>
            <ArrowDown size={13} strokeWidth={2.4} />
            {unseen} 条新日志
          </button>
        </div>
        <footer class="lg-footer">
          <span class={`lg-status${meta?.recording ? " is-live" : ""}`}>
            <i />
            {meta?.recording ? "正在保存到文件" : "只在本次运行里"}
            {meta?.debug ? " · 详细" : ""}
          </span>
          <span>
            {filtered ? `${visible.length} / ${entries.length} 条` : `${entries.length} 条`}
            {meta && meta.fileSize > 0 ? ` · 文件 ${fileSize(meta.fileSize)}` : ""}
          </span>
          <button class={`lg-follow${follow ? " is-on" : ""}`} aria-pressed={follow} onClick={() => (follow ? setFollow(false) : jumpToLatest())}>
            <ArrowDownToLine size={13} />
            {follow ? "跟随最新" : "已暂停跟随"}
          </button>
        </footer>
        {toast && (
          <div key={toast.id} class={`lg-toast${toast.error ? " is-error" : ""}`} role="status">
            {toast.text}
          </div>
        )}
      </section>
    </>
  );
}
