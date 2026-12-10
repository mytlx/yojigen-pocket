import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { CalendarDays, Flag, Hash, List as ListIcon, Plus, X } from "lucide-preact";
import { dayLabel } from "../core/dates";
import { PRIORITIES, remindLabel, tagsOf, type Priority, type Task } from "../core/model";
import { parseTask, type Kind } from "../core/parse";
import { repeatLabel } from "../core/repeat";
import { showMenu } from "../../../../src/shared/menu";
import { add } from "../actions";
import { useEnv } from "../env";
import { openPop } from "./pop";
import { WhenPicker, type When } from "./when";

interface Hint {
  label: string;
  insert: string;
  icon?: preact.ComponentChildren;
}

/**
 * 添加任务的输入框：边输入边认出日期、优先级、标签和清单，列在下面，认错了点叉就不认。
 * defaults 是当前位置自带的内容（今天、某个清单、某一天）。
 */
export function QuickAdd({ defaults, placeholder, text: given, auto, compact }: { defaults: Partial<Task>; placeholder: string; text?: { value: string }; auto?: boolean; compact?: boolean }) {
  const env = useEnv();
  const { state, now, today } = env;
  const input = useRef<HTMLInputElement>(null);
  const [text, setText] = useState("");
  const [skip, setSkip] = useState<ReadonlySet<Kind>>(new Set());
  const [when, setWhen] = useState<When | null>(null); // 在日期面板里选的，比认出来的优先
  const [priority, setPriority] = useState<Priority | null>(null);
  const [caret, setCaret] = useState(0);
  const [active, setActive] = useState(0);
  const [shut, setShut] = useState(false); // 用 Esc 关掉了提示
  const lists = state.lists.filter((l) => !l.archived);
  const p = useMemo(() => parseTask(text, now, lists, skip), [text, now, state.lists, skip]);

  // 从搜索框带进来的文字。
  useEffect(() => {
    if (!given?.value) return;
    const value = given.value;
    given.value = ""; // 只填一次：换个视图输入框会重建，不能又冒出来
    setText(value);
    setSkip(new Set());
    setTimeout(() => {
      input.current?.focus();
      input.current?.setSelectionRange(value.length, value.length);
    }, 40);
  }, [given]);
  useEffect(() => {
    if (auto) setTimeout(() => input.current?.focus(), 30);
  }, []);

  // 光标前是 # ~ ! 开头的半个词：给出可选的。
  const token = /(?:^|\s)([#＃~～!！])([^\s#＃~～!！]*)$/.exec(text.slice(0, caret));
  const hints: Hint[] = useMemo(() => {
    if (!token || shut) return [];
    const q = token[2]!.toLowerCase();
    if (/[#＃]/.test(token[1]!)) return tagsOf(state).filter((t) => t.toLowerCase().includes(q) && t !== token[2]).slice(0, 7).map((t) => ({ label: t, insert: `#${t}`, icon: <Hash size={13} /> }));
    if (/[~～]/.test(token[1]!)) return lists.filter((l) => l.name.toLowerCase().includes(q) && l.name !== token[2]).slice(0, 7).map((l) => ({ label: l.name, insert: `~${l.name}`, icon: <i class="td-dot" style={{ background: l.color }} /> }));
    return PRIORITIES.filter((x) => x.value && x.label.startsWith(token[2]!) && x.label[0] !== token[2]).map((x) => ({ label: x.label, insert: `!${x.label[0]}`, icon: <Flag size={13} class={`td-p${x.value}`} /> }));
  }, [token?.[0], state, shut]);
  useEffect(() => setActive(0), [hints.length, token?.[0]]);

  const choose = (h: Hint) => {
    const from = caret - token![2]!.length - 1;
    const next = `${text.slice(0, from)}${h.insert} ${text.slice(caret)}`;
    setText(next);
    const pos = from + h.insert.length + 1;
    setCaret(pos);
    requestAnimationFrame(() => {
      input.current?.focus();
      input.current?.setSelectionRange(pos, pos);
    });
  };

  const build = (line: string): Partial<Task> => {
    const q = line === text ? p : parseTask(line, new Date(), lists, skip);
    const timed: When = when ?? (q.due ? { due: q.due, time: q.time, remind: q.remind ?? [], repeat: q.repeat } : { due: defaults.due, time: undefined, remind: [], repeat: undefined });
    return {
      ...defaults,
      ...timed,
      title: q.title,
      tags: [...new Set([...(defaults.tags ?? []), ...q.tags])],
      priority: priority ?? q.priority ?? defaults.priority ?? 0,
      ...(q.list !== undefined && q.list !== defaults.list ? { list: q.list, section: "" } : {}),
    };
  };
  const reset = () => {
    setText("");
    setSkip(new Set());
    setWhen(null);
    setPriority(null);
  };
  const submit = () => {
    if (!text.trim()) return;
    add(env, [build(text)]);
    reset();
  };

  const chip = (kind: Kind, label: string, icon: preact.ComponentChildren, clear?: () => void) => (
    <span class="td-chip" key={kind + label}>
      {icon}
      {label}
      <button type="button" aria-label={`不要「${label}」`} title="不识别这个" onMouseDown={(e) => e.preventDefault()} onClick={() => (clear ? clear() : setSkip(new Set([...skip, kind])))}><X size={11} /></button>
    </span>
  );
  const w = when ?? (p.due ? { due: p.due, time: p.time, remind: p.remind ?? [], repeat: p.repeat } : null);
  const pr = priority ?? p.priority;
  const chips = text.trim()
    ? [
        w?.due && chip("date", [dayLabel(w.due, today), w.time, w.repeat && repeatLabel(w.repeat), w.remind.some((r) => r > 0) && w.remind.map((r) => remindLabel(r, !w.time)).join("、") + "提醒"].filter(Boolean).join(" "), <CalendarDays size={12} />, when ? () => setWhen(null) : undefined),
        pr && chip("priority", PRIORITIES.find((x) => x.value === pr)!.label, <Flag size={12} class={`td-p${pr}`} />, priority ? () => setPriority(null) : undefined),
        p.list !== undefined && chip("list", state.lists.find((l) => l.id === p.list)!.name, <ListIcon size={12} />),
        ...p.tags.map((t) => chip("tags", t, <Hash size={12} />)),
      ].filter(Boolean)
    : [];

  return (
    <div class={`td-add${compact ? " is-compact" : ""}`}>
      <div class="td-add-line">
        <Plus size={16} />
        <input
          ref={input}
          class="td-add-input"
          data-quick={compact ? undefined : ""}
          value={text}
          placeholder={placeholder}
          aria-label="添加任务"
          onInput={(e) => {
            setText(e.currentTarget.value);
            setCaret(e.currentTarget.selectionStart ?? 0);
            setShut(false);
          }}
          onSelect={(e) => setCaret(e.currentTarget.selectionStart ?? 0)}
          onPaste={(e) => {
            const lines = (e.clipboardData?.getData("text/plain") ?? "").split(/\r?\n/).map((l) => l.replace(/^\s*(?:[-*•]\s+(?:\[[ xX]?\]\s+)?|\d+[.、)]\s*)/, "").trim()).filter(Boolean);
            if (lines.length < 2) return;
            e.preventDefault();
            add(env, lines.slice(0, 300).map(build));
          }}
          onKeyDown={(e) => {
            if (e.isComposing) return;
            if (hints.length) {
              if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault();
                e.stopPropagation();
                return setActive((active + (e.key === "ArrowDown" ? 1 : hints.length - 1)) % hints.length);
              }
              if (e.key === "Enter" || e.key === "Tab") {
                e.preventDefault();
                return choose(hints[active] ?? hints[0]!);
              }
              if (e.key === "Escape") {
                e.preventDefault();
                return setShut(true);
              }
            }
            if (e.key === "Enter") {
              e.preventDefault();
              submit();
            } else if (e.key === "Escape" && text) {
              e.preventDefault();
              reset();
            }
          }}
        />
        <button
          type="button"
          class="td-add-btn"
          title="日期、提醒、重复"
          aria-label="日期、提醒、重复"
          onClick={(e) => openPop(e.currentTarget, () => <WhenPicker value={w ?? { due: defaults.due, remind: [] }} today={today} settings={state.settings} onChange={setWhen} />, () => setTimeout(() => input.current?.focus()))}
        >
          <CalendarDays size={15} class={when?.due ? "is-set" : ""} />
        </button>
        <button
          type="button"
          class="td-add-btn"
          title="优先级"
          aria-label="优先级"
          onClick={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            showMenu({ x: r.left, y: r.bottom + 4 }, PRIORITIES.map((x) => ({ label: x.label, icon: <Flag size={14} class={`td-p${x.value}`} />, checked: (pr ?? 0) === x.value, onSelect: () => { setPriority(x.value); input.current?.focus(); } })));
          }}
        >
          <Flag size={15} class={pr ? `td-p${pr}` : ""} />
        </button>
      </div>
      {chips.length > 0 && <div class="td-chips">{chips}</div>}
      {hints.length > 0 && (
        <div class="td-hints" role="listbox">
          {hints.map((h, i) => (
            <button key={h.insert} type="button" role="option" aria-selected={i === active} class={i === active ? "is-active" : ""} onMouseDown={(e) => e.preventDefault()} onMouseMove={() => setActive(i)} onClick={() => choose(h)}>
              {h.icon}
              {h.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
