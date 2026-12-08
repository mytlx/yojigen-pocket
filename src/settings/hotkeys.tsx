import { useEffect, useRef, useState } from "preact/hooks";
import { Catalog, Settings, events, type CommandTarget, type HotkeyRow } from "../mygo";
import { applyHotkeyInputMode, hotkeyInputOptions, normalizeHotkeyInputMode, supportsHotkeyInput } from "../shared/hotkey";
import { Icon } from "../shared/icons";
import { formatAccelerator } from "../shared/theme";
import type { SectionProps } from "./app";
import { Button, Hotkey, Row, Section, Text, Toggle } from "./ui";

/**
 * 快捷键：所有全局快捷键都在这一页。唤出、给各项绑的直达快捷键（含脚本自带的、摸鱼阅读的，
 * 连点器和键盘宏的只读）、以及只在 Pocket 窗口里有用的按键。道具库卡片上的「快捷键」改的是同一份。
 */
export function Hotkeys({ view, info, config, update, arg, flash }: SectionProps) {
  const [rows, setRows] = useState<HotkeyRow[]>([]);
  const [pending, setPending] = useState<CommandTarget[]>([]); // 选好了还没按组合键的
  const [adding, setAdding] = useState(false);
  const [search, setSearch] = useState("");
  const [found, setFound] = useState<CommandTarget[]>([]);
  const [focusID, setFocusID] = useState("");
  const list = useRef<HTMLDivElement>(null);

  const refresh = () => void Settings.hotkeys().then((r) => setRows(r ?? []));
  // 配置一变（包括别处改的、注册失败的提示）就重新取一遍。
  useEffect(refresh, [view]);
  useEffect(() => events.resultsChanged.on(refresh), []);

  // 从动作面板的「设置快捷键…」、脚本列表上的快捷键点过来：定位到那一行，没有就先加上。
  useEffect(() => {
    if (!arg) return;
    setFocusID(arg);
    void Settings.hotkeys().then((r) => {
      setRows(r ?? []);
      if (!(r ?? []).some((x) => x.id === arg)) {
        void Settings.resolveCommands([arg]).then((t) => setPending((old) => (old.some((p) => p.id === arg) ? old : [...old, ...t])));
      }
    });
  }, [arg]);
  useEffect(() => {
    if (!focusID) return;
    const t = setTimeout(() => list.current?.querySelector(`[data-id="${CSS.escape(focusID)}"]`)?.scrollIntoView({ block: "center" }), 60);
    return () => clearTimeout(t);
  }, [focusID, rows.length, pending.length]);

  useEffect(() => {
    if (!adding) return;
    let alive = true;
    const q = search.trim();
    if (!q) {
      setFound([]);
      return;
    }
    void Settings.searchCommands(q).then((r) => {
      if (alive) setFound(r.slice(0, 6));
    });
    return () => {
      alive = false;
    };
  }, [search, adding]);

  const set = async (id: string, accel: string) => {
    try {
      const msg = await Settings.setHotkey(id, accel);
      if (msg) flash(msg, true);
      else flash(accel ? "已保存" : "已去掉");
      if (!msg || !msg.includes("同一个快捷键")) setPending((old) => old.filter((p) => p.id !== id));
    } catch (e) {
      flash(e instanceof Error ? e.message : String(e), true);
    }
    refresh();
  };

  const move = async (from: string, to: string) => {
    try {
      await Settings.moveHotkey(from, to);
      flash("已改绑");
      setFocusID(to);
    } catch (e) {
      flash(e instanceof Error ? e.message : String(e), true);
    }
    refresh();
  };

  const inputSelect = (id: string) => (
    <label class="st-inline st-detach-toggle" title="按快捷键时自动带入的内容">
      带入
      <select
        class="st-select"
        aria-label="按快捷键时带入的内容"
        value={normalizeHotkeyInputMode(config.hotkeyInput?.[id])}
        onChange={(e) => {
          const mode = (e.target as HTMLSelectElement).value;
          update((c) => {
            c.hotkeyInput ??= {};
            applyHotkeyInputMode(c.hotkeyInput, id, mode);
          });
        }}
      >
        {hotkeyInputOptions.map((o) => (
          <option key={o.value} value={o.value}>{o.label}</option>
        ))}
      </select>
    </label>
  );

  const detachToggle = (id: string) => (
    <label class="st-inline st-detach-toggle" title="按快捷键时直接以独立窗口打开">
      独立窗口
      <Toggle
        label="以独立窗口打开"
        checked={!!config.detachOnHotkey[id]}
        onChange={(v) =>
          update((c) => {
            if (v) c.detachOnHotkey[id] = true;
            else delete c.detachOnHotkey[id];
          })
        }
      />
    </label>
  );

  const rowView = (r: HotkeyRow) => {
    const item = r.kind === "item" || r.kind === "script";
    const overridden = r.kind === "script" && r.id in config.hotkeys;
    return (
      <div class={`st-item st-hotkey-row${r.off || r.missing ? " is-off" : ""}${focusID === r.id ? " is-focus" : ""}`} key={r.id} data-id={r.id}>
        <Icon icon={r.icon} size={28} />
        <div class="st-item-text">
          <div class="st-row-label">
            {r.title}
            {r.kind === "script" && <span class="st-tag">{overridden ? "脚本 · 已改" : "脚本自带"}</span>}
          </div>
          <div class="st-row-desc">{r.subtitle}</div>
          {r.off && <div class="st-row-desc st-warn-text">这一项停用了，快捷键暂时不生效。在道具库里打开它就恢复</div>}
          {r.error && <div class="st-row-error">{r.error}</div>}
          {(r.tools ?? []).length > 0 && (
            <select class="st-select st-hotkey-move" aria-label="改绑到其中一个工具" value="" onChange={(e) => void move(r.id, (e.target as HTMLSelectElement).value)}>
              <option value="" disabled>选一个工具改绑过去…</option>
              {r.tools!.map((t) => (
                <option key={t.id} value={t.id}>{t.title}</option>
              ))}
            </select>
          )}
        </div>
        {item && !r.missing && !(r.tools ?? []).length && (r.id.startsWith("features:") || r.id.startsWith("plugins:")) && detachToggle(r.id)}
        {item && !r.missing && !(r.tools ?? []).length && supportsHotkeyInput(r.id) && inputSelect(r.id)}
        {r.kind === "auto" ? (
          <span class="st-inline">
            <span class="st-kbd-link is-static">{formatAccelerator(r.accel, info.platform).map((k) => <kbd key={k}>{k}</kbd>)}</span>
            <Button onClick={() => void Catalog.open(`features:${r.feature}`).catch((e: Error) => flash(e.message, true))}>去改</Button>
          </span>
        ) : (
          <Hotkey
            value={r.accel}
            platform={info.platform}
            clearable={r.kind !== "script" || overridden}
            placeholder={r.kind === "reader" ? "未设置" : "快捷键"}
            onChange={(v) => void set(r.id, v)}
          />
        )}
      </div>
    );
  };

  const known = new Set(rows.map((r) => r.id));
  const waiting = pending.filter((p) => !known.has(p.id));

  return (
    <>
      <Section title="唤出">
        <Row label="唤出 Yojigen Pocket" description="在任何地方按下它，打开或隐藏主窗口" error={view.hotkeyErrors?.main}>
          <Hotkey value={config.hotkey} platform={info.platform} onChange={(v) => update((c) => (c.hotkey = v))} />
        </Row>
      </Section>

      <Section
        title="直达快捷键"
        description="给功能、内置模块、扩展的工具、脚本、系统指令绑一个全局快捷键，跳过搜索直接打开。道具库卡片上的「快捷键」改的是同一份。"
        actions={<Button onClick={() => setAdding(!adding)}>添加</Button>}
      >
        {adding && (
          <div class="st-add">
            <Text value={search} width={320} placeholder="搜索功能、模块、应用或命令…" onChange={setSearch} />
            {found.map((t) => (
              <button
                class="st-found"
                key={t.id}
                onClick={() => {
                  if (!known.has(t.id)) setPending((old) => (old.some((p) => p.id === t.id) ? old : [...old, t]));
                  setFocusID(t.id);
                  setAdding(false);
                  setSearch("");
                }}
              >
                <Icon icon={t.icon} size={22} />
                <span>{t.title}</span>
                <em>{t.subtitle}</em>
              </button>
            ))}
          </div>
        )}
        <div ref={list}>
          {rows.map(rowView)}
          {waiting.map((t) => rowView({ id: t.id, title: t.title, subtitle: t.subtitle, icon: t.icon, accel: "", kind: "item" }))}
        </div>
        {rows.length === 0 && waiting.length === 0 && !adding && (
          <div class="st-empty">还没有绑定。点「添加」，或者在主窗口选中一项后按动作面板里的「设置快捷键…」。</div>
        )}
      </Section>

      <Section title="窗口内按键" description="只在 Pocket 自己的窗口里有用，不占全局快捷键。">
        <Row label="分离成独立窗口" description="在功能页里按下，把它拆成一个独立窗口（会出现在任务栏 / 程序坞里）">
          <Hotkey value={config.keys.detach} platform={info.platform} onChange={(v) => update((c) => (c.keys.detach = v))} />
        </Row>
      </Section>
    </>
  );
}
