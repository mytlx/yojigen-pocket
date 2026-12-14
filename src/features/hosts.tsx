import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { Archive, Check, ChevronDown, Ellipsis, FileCog, Globe, Network, Plus, RefreshCw, ShieldCheck } from "lucide-preact";
import { Hosts, events, type Backup, type Group, type HostsPreview, type Scheme, type State } from "../mygo";
import { Btn, CopyBtn, Empty, Seg, Toggle, formatBytes } from "./ui";
import type { FeatureProps } from "./types";
import { menuOpen, showMenu, showMenuAt, type MenuEntry } from "../shared/menu";
import { parseHostsLine, toggleComments } from "./hosts/text";
import "./hosts/style.css";

/** 超过这个长度不着色：订阅来的屏蔽列表动辄几万行，逐行着色会卡。 */
const MAX_HIGHLIGHT = 200_000;

/** hosts 编辑框：IP、域名、注释分开着色，写错的行标出来；点行号或按 ⌘/ 注释一行。 */
function Editor({ value, onChange, readOnly, label }: { value: string; onChange?: (v: string) => void; readOnly?: boolean; label: string }) {
  const area = useRef<HTMLTextAreaElement>(null);
  const plain = value.length > MAX_HIGHLIGHT;
  const lines = useMemo(() => (plain ? [] : value.split("\n").map((text) => ({ text, ...parseHostsLine(text) }))), [value, plain]);

  const toggle = (from: number, to: number) => {
    const el = area.current;
    if (!el || readOnly) return;
    const edit = toggleComments(value, from, to);
    el.focus();
    el.setSelectionRange(edit.from, edit.to);
    // 用编辑命令插入，撤销记录才不会断。
    if (!document.execCommand("insertText", false, edit.text)) onChange?.(value.slice(0, edit.from) + edit.text + value.slice(edit.to));
    el.setSelectionRange(edit.from, edit.from + edit.text.length);
  };
  const lineStart = (i: number) => lines.slice(0, i).reduce((n, l) => n + l.text.length + 1, 0);

  return (
    <div class={`hs-editor${plain ? " is-plain" : ""}`}>
      {!plain && (
        <div class="hs-gutter">
          {lines.map((l, i) => (
            <button type="button" key={i} tabIndex={-1} class={l.error ? "is-bad" : ""} title={l.error ?? (readOnly ? undefined : "注释 / 取消注释这一行")} onClick={() => toggle(lineStart(i), lineStart(i))}>
              {i + 1}
            </button>
          ))}
        </div>
      )}
      <div class="hs-code">
        {!plain && (
          <pre aria-hidden="true">
            {lines.map((l, i) => (
              <div key={i} class={l.error ? "is-bad" : ""}>
                {l.error ? l.body : <><span class="hs-ip">{l.ip}</span>{l.rest}</>}
                <span class="hs-comment">{l.comment}</span>
                {"​"}
              </div>
            ))}
          </pre>
        )}
        <textarea
          ref={area}
          aria-label={label}
          value={value}
          readOnly={readOnly}
          spellcheck={false}
          autocomplete="off"
          wrap="off"
          placeholder={readOnly ? "" : "10.0.0.1  api.example.com\n\n每行一个 IP，后面跟一个或几个域名；# 后面是注释"}
          onInput={(e) => onChange?.((e.target as HTMLTextAreaElement).value)}
          onKeyDown={(e) => {
            if (e.key === "/" && (e.metaKey || e.ctrlKey)) {
              e.preventDefault();
              toggle(e.currentTarget.selectionStart, e.currentTarget.selectionEnd);
            }
          }}
        />
      </div>
    </div>
  );
}

/** 在一个按钮（或列表项）下面弹出菜单。 */
function menuBelow(selector: string, entries: (MenuEntry | false)[], keyboard = false) {
  const r = document.querySelector(selector)?.getBoundingClientRect();
  if (r) showMenu({ x: r.left, y: r.bottom + 4 }, entries, { keyboard });
}

type View = { kind: "scheme"; id: string } | { kind: "system" } | { kind: "preview" } | { kind: "backups" };

const when = (ms: number) => new Date(ms).toLocaleString("zh-CN", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" });

/** Hosts 切换：左边是分组的方案，勾选几个就一起生效；右边编辑内容。 */
export function HostsTool({ ctx }: FeatureProps) {
  const [state, setState] = useState<State | null>(null);
  const [view, setView] = useState<View>({ kind: "system" });
  const [draft, setDraft] = useState("");
  const [systemDraft, setSystemDraft] = useState<string | null>(null);
  const [renaming, setRenaming] = useState(""); // 方案或分组的 ID
  const [urlDraft, setUrlDraft] = useState<string | null>(null);
  const [busy, setBusy] = useState("");
  const [granting, setGranting] = useState(false);
  const [preview, setPreview] = useState<HostsPreview | null>(null);
  const [side, setSide] = useState<"next" | "current">("next");
  const [backups, setBackups] = useState<Backup[]>([]);
  const [backup, setBackup] = useState<{ name: string; text: string } | null>(null);
  const [drop, setDrop] = useState<{ group: string; before: string } | null>(null);
  const latest = useRef<State | null>(null);
  const pending = useRef<{ id: string; timer: ReturnType<typeof setTimeout>; text: string } | null>(null);
  const started = useRef(false);

  const mac = ctx.platform === "darwin";
  const cmd = (k: string) => (mac ? `⌘${k}` : `Ctrl+${k}`);
  const fail = (e: Error) => ctx.toast(e.message, true);
  const current = view.kind === "scheme" ? state?.schemes.find((s) => s.id === view.id) : undefined;

  const accept = (s: State) => {
    latest.current = s;
    setState(s);
  };

  useEffect(() => {
    void Hosts.state().then((s) => {
      accept(s);
      const first = s.schemes.find((x) => x.on) ?? s.schemes[0];
      if (!started.current && first) setView({ kind: "scheme", id: first.id });
      started.current = true;
    }, fail);
    const off = events.hostsChanged.on(accept);
    // 别的程序也会改 hosts；切回来时重新看一眼。
    const refresh = () => void Hosts.state().then(accept, () => undefined);
    window.addEventListener("focus", refresh);
    return () => {
      off();
      window.removeEventListener("focus", refresh);
      void flush();
    };
  }, []);

  // 换到另一套方案，或者内容在别处变了（更新、另一个窗口），编辑框跟着换；正在输入的不覆盖。
  useEffect(() => {
    if (current && pending.current?.id !== current.id) setDraft(current.content);
  }, [current?.id, current?.content]);
  useEffect(() => {
    setUrlDraft(null);
  }, [view]);
  useEffect(() => {
    if (view.kind === "preview") void Hosts.preview().then(setPreview, fail);
    if (view.kind === "backups") void Hosts.backups().then(setBackups, fail);
  }, [view, state]);

  /** 有写权限时，改动立即写进文件；没有时先攒着，等用户点「应用」，免得每勾一个就要输一次密码。 */
  const settle = async () => {
    const s = await Hosts.state();
    accept(s);
    if (s.writable && s.dirty) await Hosts.apply();
  };
  const act = (fn: () => Promise<unknown>) => void (async () => { await flush(); await fn(); await settle(); })().catch(fail);

  async function flush() {
    const p = pending.current;
    if (!p) return;
    clearTimeout(p.timer);
    pending.current = null;
    const s = latest.current?.schemes.find((x) => x.id === p.id);
    if (s && s.content !== p.text) await Hosts.saveScheme({ ...s, content: p.text });
  }
  const edit = (text: string) => {
    if (!current) return;
    setDraft(text);
    if (pending.current) clearTimeout(pending.current.timer);
    pending.current = { id: current.id, text, timer: setTimeout(() => void flush().then(settle).catch(fail), 700) };
  };

  const authorize = async (what: string, fn: () => Promise<unknown>, done: string) => {
    setBusy(what);
    try {
      await flush();
      await fn();
      ctx.toast(done);
    } catch (e) {
      ctx.toast((e as Error).message, true);
    } finally {
      setBusy("");
      accept(await Hosts.state());
    }
  };
  const apply = () => void authorize("apply", () => Hosts.apply(), "已写入 hosts，立即生效");
  const saveSystem = () => {
    if (systemDraft === null) return;
    const text = systemDraft;
    void authorize("system", async () => { await Hosts.saveSystem(text); setSystemDraft(null); }, "已保存");
  };

  const unique = (base: string) => {
    const names = new Set(state?.schemes.map((s) => s.name));
    let name = base;
    for (let i = 2; names.has(name); i++) name = `${base} ${i}`;
    return name;
  };
  const create = (init: Partial<Scheme> = {}, remote = false) =>
    void (async () => {
      await flush();
      const id = await Hosts.saveScheme({ id: "", on: false, content: "", ...init, name: unique(init.name ?? (remote ? "远程方案" : "新方案")) });
      accept(await Hosts.state());
      setView({ kind: "scheme", id });
      if (remote) setTimeout(() => setUrlDraft(""), 0);
      else setRenaming(id);
    })().catch(fail);
  const createGroup = () =>
    void Hosts.saveGroup({ id: "", name: "新分组", single: false }).then((id) => setRenaming(id), fail);
  const createEnvs = () =>
    void (async () => {
      const group = await Hosts.saveGroup({ id: "", name: "环境", single: true });
      let first = "";
      for (const name of ["开发", "测试", "生产"]) {
        const id = await Hosts.saveScheme({ id: "", name, group, content: "", on: false });
        first ||= id;
      }
      accept(await Hosts.state());
      setView({ kind: "scheme", id: first });
    })().catch(fail);

  const rename = (id: string, name: string) => {
    setRenaming("");
    const s = latest.current;
    const scheme = s?.schemes.find((x) => x.id === id);
    const group = s?.groups.find((x) => x.id === id);
    if (!name.trim() || name.trim() === (scheme ?? group)?.name) return;
    if (scheme) act(() => Hosts.saveScheme({ ...scheme, name }));
    else if (group) act(() => Hosts.saveGroup({ ...group, name }));
  };

  const saveURL = () => {
    if (!current || urlDraft === null) return;
    const url = urlDraft.trim();
    act(async () => {
      await Hosts.saveScheme({ ...current, url });
      setUrlDraft(null);
      if (url) await fetchNow(current.id);
    });
  };
  const fetchNow = async (id: string) => {
    setBusy("fetch");
    try {
      await Hosts.fetch(id);
      ctx.toast("已更新");
    } finally {
      setBusy("");
    }
  };

  // --- 菜单 ---

  const newMenu = (group = ""): MenuEntry[] => [
    { label: "新建方案", onSelect: () => create({ group }) },
    { label: "从网址获取的方案…", onSelect: () => create({ group }, true) },
  ];
  const schemeMenu = (s: Scheme): (MenuEntry | false)[] => [
    { label: s.on ? "关闭" : "启用", onSelect: () => act(() => Hosts.toggle(s.id, !s.on)) },
    "-",
    { label: "重命名", hint: "F2", onSelect: () => setRenaming(s.id) },
    { label: "创建副本", onSelect: () => create({ name: s.name, group: s.group, content: s.content }) },
    { label: "复制内容", onSelect: () => void ctx.copy(s.content) },
    s.url
      ? { label: "从网址更新", onSelect: () => act(() => fetchNow(s.id)) }
      : { label: "改成从网址获取…", onSelect: () => { setView({ kind: "scheme", id: s.id }); setTimeout(() => setUrlDraft(""), 0); } },
    !!state?.groups.length && "-",
    !!state?.groups.length && { title: "移到" },
    ...(state?.groups.length ? [{ id: "", name: "不分组", single: false }, ...state.groups] : []).map((g) => ({
      label: g.name, checked: (s.group ?? "") === g.id, onSelect: () => act(() => Hosts.moveScheme(s.id, g.id, "")),
    })),
    "-",
    { label: "删除", hint: "Del", danger: true, confirm: "再点一次删除", onSelect: () => remove(s) },
  ];
  const remove = (s: Scheme) =>
    act(async () => {
      await Hosts.removeScheme(s.id);
      const rest = (latest.current?.schemes ?? []).filter((x) => x.id !== s.id);
      setView((v) => (v.kind === "scheme" && v.id === s.id ? (rest[0] ? { kind: "scheme", id: rest[0].id } : { kind: "system" }) : v));
    });
  const groupMenu = (g: Group, i: number): MenuEntry[] => [
    ...newMenu(g.id),
    "-",
    { label: "同时只能启用一个", checked: g.single, onSelect: () => act(() => Hosts.saveGroup({ ...g, single: !g.single })) },
    { label: "全部关闭", disabled: !state?.schemes.some((s) => s.group === g.id && s.on), onSelect: () => act(async () => { for (const s of state?.schemes ?? []) if (s.group === g.id && s.on) await Hosts.toggle(s.id, false); }) },
    "-",
    { label: "重命名", hint: "F2", onSelect: () => setRenaming(g.id) },
    { label: "上移", disabled: i === 0, onSelect: () => act(() => Hosts.moveGroup(g.id, -1)) },
    { label: "下移", disabled: i === (state?.groups.length ?? 0) - 1, onSelect: () => act(() => Hosts.moveGroup(g.id, 1)) },
    { label: "删除分组，保留里面的方案", danger: true, onSelect: () => act(() => Hosts.removeGroup(g.id)) },
  ];
  const moreMenu = (): MenuEntry[] => [
    { label: "查看应用之后的文件", onSelect: () => setView({ kind: "preview" }) },
    { label: "备份与还原", onSelect: () => setView({ kind: "backups" }) },
    "-",
    { label: "切换时不再要求授权", checked: !!state?.writable, onSelect: () => (state?.writable ? void authorize("grant", () => Hosts.grant(false), "已收回，以后切换要授权") : setGranting(true)) },
    { label: "全部关闭", disabled: !state?.schemes.some((s) => s.on), onSelect: () => act(async () => { for (const s of state?.schemes ?? []) if (s.on) await Hosts.toggle(s.id, false); }) },
  ];

  // --- 拖动排序 ---

  const drag = (e: PointerEvent, s: Scheme) => {
    if (e.button !== 0 || (e.target as HTMLElement).closest("button,input")) return;
    const start = { x: e.clientX, y: e.clientY };
    let moved = false;
    let target: { group: string; before: string } | null = null;
    const move = (ev: PointerEvent) => {
      if (!moved && Math.hypot(ev.clientX - start.x, ev.clientY - start.y) < 5) return;
      moved = true;
      const el = document.elementFromPoint(ev.clientX, ev.clientY)?.closest<HTMLElement>("[data-scheme],[data-group]");
      if (el?.dataset.scheme) {
        const list = latest.current!.schemes;
        const over = list.find((x) => x.id === el.dataset.scheme)!;
        const r = el.getBoundingClientRect();
        const same = list.filter((x) => (x.group ?? "") === (over.group ?? ""));
        const before = ev.clientY < r.top + r.height / 2 ? over.id : (same[same.indexOf(over) + 1]?.id ?? "");
        target = { group: over.group ?? "", before };
      } else if (el?.dataset.group !== undefined) {
        target = { group: el.dataset.group, before: "" };
      } else target = null;
      setDrop(target);
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", up);
      setDrop(null);
      const to = target;
      if (to && to.before !== s.id) act(() => Hosts.moveScheme(s.id, to.group, to.before));
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", up);
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (menuOpen() || e.isComposing) return;
    const typing = (e.target as HTMLElement).matches("input,textarea");
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
      e.preventDefault();
      if (view.kind === "system" && systemDraft !== null) saveSystem();
      else apply();
    } else if (e.key === "F2" && current) {
      e.preventDefault();
      setRenaming(current.id);
    } else if (!typing && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
      e.preventDefault();
      const list = state?.schemes ?? [];
      const i = list.findIndex((s) => s.id === current?.id) + (e.key === "ArrowDown" ? 1 : -1);
      if (list[i]) setView({ kind: "scheme", id: list[i]!.id });
      else if (i < 0) setView({ kind: "system" });
    } else if (!typing && e.key === " " && current && !(e.target as HTMLElement).closest("button")) {
      e.preventDefault();
      act(() => Hosts.toggle(current.id, !current.on));
    }
  };

  if (!state) return <div class="fx-page" />;
  const nameOf = (id: string) => state.schemes.find((s) => s.id === id)?.name ?? "";
  const conflictText = state.conflicts.map((c) =>
    c.from ? `${c.host} 在「${nameOf(c.scheme)}」和「${nameOf(c.from)}」里指向不同，用的是「${nameOf(c.scheme)}」的 ${c.ip}` : `${c.host} 在系统原有内容里还指向 ${c.other}，可能和「${nameOf(c.scheme)}」的 ${c.ip} 打架`,
  );
  const on = state.schemes.filter((s) => s.on);

  const renameBox = (id: string, name: string) => (
    <input
      class="hs-rename"
      aria-label="名称"
      value={name}
      ref={(el) => {
        if (el && document.activeElement !== el && !el.dataset.ready) {
          el.dataset.ready = "1";
          el.focus();
          el.select();
        }
      }}
      onClick={(e) => e.stopPropagation()}
      onBlur={(e) => renaming === id && rename(id, e.currentTarget.value)}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.isComposing) return;
        if (e.key === "Enter") rename(id, e.currentTarget.value);
        if (e.key === "Escape") {
          e.preventDefault();
          setRenaming("");
        }
      }}
    />
  );
  const row = (s: Scheme) => (
    <div
      key={s.id}
      data-scheme={s.id}
      class={`hs-item${current?.id === s.id ? " is-active" : ""}${s.on ? " is-on" : ""}${drop?.before === s.id ? " is-drop" : ""}`}
      onPointerDown={(e) => drag(e, s)}
      onClick={() => setView({ kind: "scheme", id: s.id })}
      onContextMenu={(e) => {
        setView({ kind: "scheme", id: s.id });
        showMenuAt(e, schemeMenu(s));
      }}
    >
      {renaming === s.id ? renameBox(s.id, s.name) : <span class="hs-name" title={s.name} onDblClick={() => setRenaming(s.id)}>{s.name}</span>}
      {s.url && <Globe size={12} class="hs-remote" />}
      <Toggle checked={s.on} label={`启用 ${s.name}`} onChange={(v) => act(() => Hosts.toggle(s.id, v))} />
    </div>
  );

  return (
    <div class="fx-page hs" onKeyDown={onKeyDown}>
      <div class="hs-main fx-grow-1">
        <div
          class="fx-out hs-side"
          tabIndex={0}
          aria-label="方案"
          onKeyDown={(e) => {
            if ((e.key === "Delete" || (mac && e.key === "Backspace" && e.metaKey)) && current && !(e.target as HTMLElement).matches("input")) {
              e.preventDefault();
              menuBelow(".hs-item.is-active", [{ label: `删除「${current.name}」`, danger: true, onSelect: () => remove(current) }], true);
            }
          }}
          onContextMenu={(e) => showMenuAt(e, [...newMenu(), { label: "新建分组", onSelect: createGroup }])}
        >
          <div class="hs-list">
            <div class={`hs-item${view.kind === "system" ? " is-active" : ""}`} onClick={() => setView({ kind: "system" })} onContextMenu={(e) => { e.preventDefault(); e.stopPropagation(); }}>
              <FileCog size={14} />
              <span class="hs-name">系统原有内容</span>
            </div>
            <div data-group="" class={drop && drop.group === "" && !drop.before ? "is-drop-end" : ""}>
              {state.schemes.filter((s) => !s.group).map(row)}
            </div>
            {state.groups.map((g, i) => (
              <div key={g.id} data-group={g.id} class={`hs-group${drop?.group === g.id && !drop.before ? " is-drop-end" : ""}`}>
                <div class="hs-group-head" onContextMenu={(e) => showMenuAt(e, groupMenu(g, i))}>
                  {renaming === g.id ? renameBox(g.id, g.name) : <span class="hs-name" onDblClick={() => setRenaming(g.id)}>{g.name}</span>}
                  {g.single && <span class="hs-tag" title="同一时间只能启用一个">单选</span>}
                  <Btn small ghost icon title="分组操作" onClick={() => menuBelow(`[data-group="${g.id}"] .hs-group-head .ui-btn`, groupMenu(g, i))}><Ellipsis size={14} /></Btn>
                </div>
                {state.schemes.filter((s) => s.group === g.id).map(row)}
              </div>
            ))}
          </div>
          <div class="fx-out-bar">
            <Btn small onClick={() => menuBelow(".hs-new", [...newMenu(current?.group), { label: "新建分组", onSelect: createGroup }])}>
              <span class="hs-new"><Plus size={14} /> 新建 <ChevronDown size={12} /></span>
            </Btn>
            <span class="fx-spacer" />
            <Btn small ghost icon title="更多" onClick={() => menuBelow(".hs-more", moreMenu())}><span class="hs-more"><Ellipsis size={15} /></span></Btn>
          </div>
        </div>

        <div class="fx-out hs-pane">
          {view.kind === "scheme" && current && (
            <>
              <div class="hs-head">
                <strong>{current.name}</strong>
                {urlDraft !== null || current.url ? (
                  <>
                    <input
                      class="ui-input hs-url"
                      aria-label="网址"
                      placeholder="https://example.com/hosts.txt"
                      value={urlDraft ?? current.url}
                      onInput={(e) => setUrlDraft(e.currentTarget.value)}
                      onKeyDown={(e) => e.key === "Enter" && !e.isComposing && saveURL()}
                    />
                    {urlDraft !== null ? (
                      <Btn small primary onClick={saveURL}>{urlDraft.trim() ? "保存并获取" : "改成本地方案"}</Btn>
                    ) : (
                      <Btn small disabled={busy === "fetch"} title={current.fetched ? `上次更新：${when(current.fetched)}` : "还没有更新过"} onClick={() => act(() => fetchNow(current.id))}>
                        {busy === "fetch" ? <span class="ui-spinner" /> : <RefreshCw size={13} />} 更新
                      </Btn>
                    )}
                  </>
                ) : (
                  <span class="fx-spacer" />
                )}
                <CopyBtn text={draft} copy={ctx.copy} />
              </div>
              <Editor key={current.id} label={`${current.name} 的内容`} value={draft} onChange={edit} readOnly={!!current.url} />
            </>
          )}
          {view.kind === "system" && (
            <>
              <div class="hs-head">
                <strong>系统原有内容</strong>
                <span class="fx-meta hs-path" title={state.path}>{state.path}，切换方案不会动这里</span>
                <span class="fx-spacer" />
                {systemDraft !== null && systemDraft !== state.system && (
                  <>
                    <Btn small ghost onClick={() => setSystemDraft(null)}>放弃</Btn>
                    <Btn small primary disabled={!!busy} onClick={saveSystem}>保存</Btn>
                  </>
                )}
              </div>
              {state.schemes.length === 0 && (
                <div class="hs-start">
                  <Network size={20} />
                  <div>
                    <strong>还没有方案</strong>
                    <p>每套方案是一组 IP 和域名，可以同时启用几套；环境这类互斥的放进单选分组，切换时自动关掉上一个。</p>
                  </div>
                  <Btn small onClick={() => create()}>新建方案</Btn>
                  <Btn small primary onClick={createEnvs}>建开发、测试、生产</Btn>
                </div>
              )}
              <Editor label="系统原有内容" value={systemDraft ?? state.system} onChange={setSystemDraft} />
            </>
          )}
          {view.kind === "preview" && (
            <>
              <div class="hs-head">
                <Seg value={side} options={[{ value: "next", label: "应用之后" }, { value: "current", label: "现在的文件" }]} onChange={setSide} />
                <span class="fx-spacer" />
                <CopyBtn text={preview?.[side] ?? ""} copy={ctx.copy} />
              </div>
              <Editor label="hosts 文件" value={preview?.[side] ?? ""} readOnly />
            </>
          )}
          {view.kind === "backups" && (
            <>
              <div class="hs-head">
                <strong>备份</strong>
                <span class="fx-meta">每次写入之前自动留一份，最多 30 份</span>
                <span class="fx-spacer" />
                {backup && <Btn small primary disabled={!!busy} onClick={() => void authorize("restore", () => Hosts.restore(backup.name), "已还原")}>还原成这一份</Btn>}
              </div>
              {backups.length === 0 ? (
                <Empty icon={<Archive size={26} />} title="还没有备份" desc="第一次写入 hosts 之前会先存下原来的样子" />
              ) : (
                <div class="hs-backups">
                  <div>
                    {backups.map((b) => (
                      <button type="button" key={b.name} class={backup?.name === b.name ? "is-active" : ""} onClick={() => void Hosts.backupText(b.name).then((text) => setBackup({ name: b.name, text }), fail)}>
                        {b.original ? "最初的样子" : when(b.time)}<span class="fx-meta">{formatBytes(b.size)}</span>
                      </button>
                    ))}
                  </div>
                  <Editor label="备份的内容" value={backup?.text ?? ""} readOnly />
                </div>
              )}
            </>
          )}
        </div>
      </div>

      {granting ? (
        <div class="hs-bar is-grant">
          <ShieldCheck size={18} />
          <p>
            <strong>以后切换不再要求授权</strong>
            这次授权后，你的账号可以直接修改 hosts 这一个文件，切换立即生效。代价是你运行的其他程序也能改它；随时可以在「更多」里收回。
          </p>
          <Btn small onClick={() => setGranting(false)}>取消</Btn>
          <Btn small primary disabled={!!busy} onClick={() => { setGranting(false); void authorize("grant", async () => { await Hosts.grant(true); await settle(); }, "好了，以后切换立即生效"); }}>授权</Btn>
        </div>
      ) : (
        <div class={`hs-bar${state.dirty ? " is-dirty" : ""}`}>
          <div class="hs-status">
            {state.error ? (
              <span class="fx-error-text">{state.error}</span>
            ) : state.dirty ? (
              <span>有改动还没写入 hosts{!state.writable && <>，应用时系统会要求授权。<button type="button" class="dv-link" onClick={() => setGranting(true)}>不想每次都授权？</button></>}</span>
            ) : (
              <span class="hs-ok"><Check size={14} /> {on.length ? `已生效：${on.map((s) => s.name).join("、")}` : "没有启用任何方案"}</span>
            )}
            {conflictText.length > 0 && <span class="hs-conflict" title={conflictText.join("\n")}>{conflictText[0]}{conflictText.length > 1 && `（共 ${conflictText.length} 处）`}</span>}
          </div>
          <Btn primary small disabled={!state.dirty || !!busy} title={`写入 hosts（${cmd("S")}）`} onClick={apply}>
            {busy === "apply" ? <><span class="ui-spinner" /> 等待授权…</> : "应用"}
          </Btn>
        </div>
      )}
    </div>
  );
}
