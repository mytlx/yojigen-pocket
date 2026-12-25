import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { Undo2 } from "lucide-preact";
import { pocket, type PocketContext } from "../../sdk/pocket";
import { closeMenu, menuOpen, showMenu } from "../../../src/shared/menu";
import { Btn, Empty } from "../../../src/features/ui";
import { dayOf } from "./core/dates";
import type { Priority } from "./core/model";
import type { View } from "./core/views";
import { remove, setPriority, taskMenu, toggleDone, undo } from "./actions";
import { EnvContext, visibleTasks, type Env } from "./env";
import { store, useNow, useStore } from "./store";
import { Calendar } from "./ui/calendar";
import { Detail } from "./ui/detail";
import { Matrix } from "./ui/matrix";
import { popOpen } from "./ui/pop";
import { Sidebar } from "./ui/sidebar";
import { Tasks } from "./ui/tasks";

/** 界面上的偏好，和任务数据分开存。 */
interface Layout {
  view: View;
  side: boolean;
  sideW: number;
  detailW: number;
}
const LAYOUT: Layout = { view: "today", side: true, sideW: 190, detailW: 310 };

/** 两栏之间的拖动条：双击恢复默认宽度。 */
function Grip({ width, min, max, sign, onChange, reset, label, class: cls = "" }: { class?: string; width: number; min: number; max: number; sign: 1 | -1; onChange: (w: number) => void; reset: () => void; label: string }) {
  const start = useRef<{ x: number; w: number } | null>(null);
  return (
    <div
      class={`td-grip ${cls}`}
      role="separator"
      aria-orientation="vertical"
      aria-label={label}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        start.current = { x: e.clientX, w: width };
        e.currentTarget.setPointerCapture(e.pointerId);
      }}
      onPointerMove={(e) => start.current && onChange(Math.max(min, Math.min(max, start.current.w + sign * (e.clientX - start.current.x))))}
      onLostPointerCapture={() => (start.current = null)}
      onDblClick={reset}
    />
  );
}

const typing = () => !!document.activeElement?.closest("input, textarea, select");

export function App({ ctx }: { ctx: PocketContext }) {
  const state = useStore();
  const now = useNow();
  const today = dayOf(now);
  const [layout, setLayout] = useState<Layout | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [query, setQuery] = useState("");
  const [incoming, setIncoming] = useState<{ value: string }>();
  const [snack, setSnack] = useState<{ text: string; undo: boolean } | null>(null);
  const snackTimer = useRef<ReturnType<typeof setTimeout>>();
  const mac = ctx.platform === "darwin";

  useEffect(() => {
    void pocket.storage.get<Layout>("layout").then((l) => setLayout({ ...LAYOUT, ...l }), () => setLayout(LAYOUT));
  }, []);
  const change = (p: Partial<Layout>) =>
    setLayout((l) => {
      const next = { ...(l ?? LAYOUT), ...p };
      void pocket.storage.set("layout", next);
      return next;
    });

  const view = layout?.view.startsWith("list:") && !state.lists.some((l) => `list:${l.id}` === layout.view) ? "inbox" : (layout?.view ?? "today");
  const focusTitle = () =>
    setTimeout(() => {
      const el = document.querySelector<HTMLTextAreaElement>("[data-field=title]");
      el?.focus();
      el?.setSelectionRange(el.value.length, el.value.length);
    }, 30);

  const env: Env = {
    state, now, today, mac, view, selected, setSelected,
    go(v) {
      change({ view: v });
      setQuery("");
      setSelected([]);
    },
    select(id, how = "one") {
      if (how === "toggle") return setSelected((s) => (s.includes(id) ? s.filter((x) => x !== id) : [...s, id]));
      const last = selected[selected.length - 1];
      if (how === "range" && last) {
        const all = visibleTasks();
        const [a, b] = [all.indexOf(last), all.indexOf(id)];
        if (a >= 0 && b >= 0) {
          const span = all.slice(Math.min(a, b), Math.max(a, b) + 1);
          // 起点留在最后，再按一次 Shift 还是从它算起。
          return setSelected([...new Set([...span.filter((x) => x !== last), last])]);
        }
      }
      setSelected([id]);
    },
    edit(id) {
      setSelected([id]);
      focusTitle();
    },
    snack(text, canUndo = false) {
      clearTimeout(snackTimer.current);
      setSnack({ text, undo: canUndo });
      snackTimer.current = setTimeout(() => setSnack(null), canUndo ? 5000 : 2500);
    },
  };
  const envRef = useRef(env);
  envRef.current = env;

  // 从搜索框带着文字进来：填进添加框。从提醒通知或主搜索结果点进来：打开那个任务。
  const ready = store.ready && !!layout;
  useEffect(() => {
    if (!ready) return;
    const reminderId = ctx.args.reminder?.split("~")[0];
    const taskId = ctx.args.task;
    if (ctx.args.reminder !== undefined) {
      const t = store.state.tasks.find((x) => x.id === reminderId && !x.deleted);
      env.go(t && !(t.due && t.due <= today) ? (t.list ? `list:${t.list}` : "inbox") : "today");
      if (t) setSelected([t.id]);
    } else if (taskId) {
      const t = store.state.tasks.find((x) => x.id === taskId && !x.deleted);
      if (t) {
        env.go(t.done ? "done" : t.due && t.due <= today ? "today" : t.list ? `list:${t.list}` : "inbox");
        setSelected([t.id]);
      }
    } else if (ctx.input.trim()) {
      if (["done", "trash", "calendar", "matrix"].includes(view)) env.go("inbox");
      setQuery("");
      setIncoming({ value: ctx.input.trim().replace(/\s*\n\s*/g, " ").slice(0, 500) });
    } else setTimeout(() => document.querySelector<HTMLElement>("[data-quick]")?.focus(), 40);
  }, [ready, ctx]);

  // 键盘：焦点在输入框里时都让给输入框。
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const env = envRef.current;
      if (e.isComposing || e.defaultPrevented || menuOpen() || popOpen()) return;
      const mod = mac ? e.metaKey : e.ctrlKey;
      const hit = () => e.preventDefault();
      const key = e.key.toLowerCase();
      const focus = (sel: string) => {
        const el = document.querySelector<HTMLInputElement>(sel);
        el?.focus();
        el?.select();
        return !!el;
      };
      if (mod && key === "f") return hit(), void focus("[data-search]");
      if (mod && key === "n") {
        hit();
        if (!focus("[data-quick]")) {
          env.go("inbox");
          setTimeout(() => focus("[data-quick]"), 60);
        }
        return;
      }
      if (typing()) {
        if (e.key === "Escape") {
          // 刚打开、光标在空的添加框里：Esc 直接返回，不用按两次。
          if (document.activeElement?.matches("[data-quick]") && !env.selected.length) return;
          hit();
          (document.activeElement as HTMLElement).blur();
          document.querySelector<HTMLElement>(".td-list")?.focus();
        } else if (e.key === "ArrowDown" && document.activeElement?.matches("[data-quick], [data-search]")) {
          const first = visibleTasks()[0];
          if (!first) return;
          hit();
          (document.activeElement as HTMLElement).blur();
          env.select(env.selected.length ? env.selected[env.selected.length - 1]! : first);
        }
        return;
      }
      const ids = env.selected;
      if (mod && key === "z" && !e.shiftKey) return hit(), undo(env);
      if (mod && key === "a") return hit(), env.setSelected(visibleTasks());
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        const all = visibleTasks();
        if (!all.length) return;
        hit();
        const i = all.indexOf(ids[ids.length - 1] ?? "");
        const next = all[i < 0 ? 0 : Math.max(0, Math.min(all.length - 1, i + (e.key === "ArrowDown" ? 1 : -1)))]!;
        if (e.shiftKey && i >= 0) env.setSelected([...ids.filter((x) => x !== next), next]);
        else env.select(next);
        requestAnimationFrame(() => document.querySelector(`[data-row="${next}"]`)?.scrollIntoView({ block: "nearest" }));
        return;
      }
      if (e.key === "Escape" && ids.length) return hit(), env.setSelected([]);
      if (!ids.length) return;
      // 数字认物理键：Mac 上按着 Option 时 e.key 是别的符号。
      const digit = /^Digit([0-3])$/.exec(e.code);
      if (e.altKey && digit) return hit(), setPriority(ids, Number(digit[1]) as Priority);
      if (e.key === " " && !(document.activeElement as HTMLElement | null)?.closest("button")) return hit(), toggleDone(env, ids);
      if (e.key === "Enter" && ids.length === 1 && !document.activeElement?.closest("button")) return hit(), env.edit(ids[0]!);
      if (e.key === "Delete" || e.key === "Backspace") return hit(), remove(env, ids);
      if (e.key === "ContextMenu" || (mod && key === "k")) {
        hit();
        const r = document.querySelector(`[data-row="${ids[ids.length - 1]}"]`)?.getBoundingClientRect();
        if (r) showMenu({ x: r.left + 40, y: r.bottom }, taskMenu(env, ids, { x: r.left + 40, y: r.bottom }), { keyboard: true });
      }
    };
    // 挂在 document 上：宿主的脚本在 window 上等着没人处理的 Esc，要赶在它前面。
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
      closeMenu();
    };
  }, []);

  // 选中的任务被别处删掉了，就不再算选中。
  const alive = useMemo(() => new Set(state.tasks.map((t) => t.id)), [state.tasks]);
  useEffect(() => {
    if (selected.some((id) => !alive.has(id))) setSelected(selected.filter((id) => alive.has(id)));
  }, [alive]);

  if (store.error) {
    return (
      <Empty title="数据没有读出来" desc={`${store.error}。为了不盖掉原来的内容，先停在这里；文件夹里有最近几天的备份（backup-1 到 backup-7）。`}>
        <Btn
          primary
          onClick={() =>
            void store.restoreLatestBackup().then(
              (name) => void pocket.ui.toast(`已从备份 ${name} 恢复`),
              (e: Error) => void pocket.ui.toast(e.message || "恢复备份失败", true),
            )
          }
        >
          从最近备份恢复
        </Btn>
        <Btn onClick={() => void pocket.fs.reveal("")}>打开数据文件夹</Btn>
        <Btn onClick={() => void store.load()}>再试一次</Btn>
      </Empty>
    );
  }
  if (!ready || !layout) return null;
  const toggleSide = () => change({ side: !layout.side });
  return (
    <EnvContext.Provider value={env}>
      <div class={`td-app${layout.side ? "" : " no-side"}${selected.length ? " has-detail" : ""}`} style={{ "--side-w": `${layout.sideW}px`, "--detail-w": `${layout.detailW}px` }}>
        {layout.side && (
          <>
            <Sidebar query={query} setQuery={(q) => { setQuery(q); setSelected([]); }} />
            <Grip label="调整侧栏宽度" width={layout.sideW} min={150} max={320} sign={1} onChange={(sideW) => change({ sideW })} reset={() => change({ sideW: LAYOUT.sideW })} />
          </>
        )}
        {!query && view === "calendar" ? <Calendar toggleSide={toggleSide} /> : !query && view === "matrix" ? <Matrix toggleSide={toggleSide} /> : <Tasks query={query} incoming={incoming} toggleSide={toggleSide} />}
        {(selected.length > 0 || (view !== "calendar" && view !== "matrix")) && (
          <>
            <Grip class="td-detail-grip" label="调整详情宽度" width={layout.detailW} min={240} max={480} sign={-1} onChange={(detailW) => change({ detailW })} reset={() => change({ detailW: LAYOUT.detailW })} />
            <Detail onClose={() => setSelected([])} />
          </>
        )}
        {snack && (
          <div class="td-snack" role="status">
            <span>{snack.text}</span>
            {snack.undo && <button type="button" onClick={() => { setSnack(null); undo(env); }}><Undo2 size={13} /> 撤销</button>}
          </div>
        )}
      </div>
    </EnvContext.Provider>
  );
}
