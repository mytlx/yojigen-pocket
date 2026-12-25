import { useEffect, useRef, useState } from "preact/hooks";
import { X } from "lucide-preact";
import { Catalog, Settings, events, type AppBlockRule, type CommandTarget, type HotkeyRow, type RunningApp } from "../mygo";
import { hotkeyInputOptions, normalizeHotkeyInputMode, supportsHotkeyInput } from "../shared/hotkey";
import { Icon } from "../shared/icons";
import { formatAccelerator } from "../shared/theme";
import type { SectionProps } from "./app";
import { Button, Hotkey, Row, Section, Text, Toggle } from "./ui";

/**
 * 快捷键：所有全局快捷键都在这一页。唤出、给各项绑的直达快捷键（含脚本自带的、摸鱼阅读已绑定的，
 * 连点器和键盘宏的只读）、以及只在 Pocket 窗口里有用的按键。道具库卡片上的「快捷键」改的是同一份。
 */
/** 「禁用全部快捷键」：通用页和快捷键页都放一行，和托盘菜单里那一项是同一个设置。 */
export function HotkeysOffRow({ config, update }: Pick<SectionProps, "config" | "update">) {
  return (
    <Row
      label="禁用全部快捷键"
      description="打开后不响应任何全局快捷键，包括唤出、直达快捷键和老板键。玩游戏、用别的软件的快捷键时用；要用 Pocket 就点托盘图标，托盘菜单里也能切换。"
    >
      <Toggle label="禁用全部快捷键" checked={!!config.hotkeysOff} onChange={(v) => update((c) => (c.hotkeysOff = v))} />
    </Row>
  );
}

interface HotkeyChoice {
  id: string;
  title: string;
  accel: string;
}

/**
 * 屏蔽的程序：按程序配置快捷键屏蔽规则。
 * 支持「屏蔽全部快捷键」「仅屏蔽选中的快捷键」「仅保留选中的快捷键」，
 * 例如玩游戏时只屏蔽 Alt+Q 翻译，同时保留鼠标连点器 / 宏。
 */
function BlockApps({ config, update, info, choices }: Pick<SectionProps, "config" | "update" | "info"> & { choices: HotkeyChoice[] }) {
  const [picking, setPicking] = useState(false);
  const [running, setRunning] = useState<RunningApp[]>([]);
  const [name, setName] = useState("");
  const rules: AppBlockRule[] = config.blockRules ?? [];
  const has = (n: string) => rules.some((x) => x.app.toLowerCase() === n.trim().toLowerCase());
  const add = (n: string) => {
    n = n.trim();
    if (n && !has(n)) {
      update((c) => {
        c.blockRules = [...(c.blockRules ?? []), { app: n, mode: "all" }];
      });
    }
  };
  const remove = (app: string) =>
    update((c) => {
      c.blockRules = (c.blockRules ?? []).filter((x) => x.app !== app);
    });
  const setMode = (app: string, mode: string) =>
    update((c) => {
      c.blockRules = (c.blockRules ?? []).map((x) => (x.app === app ? { ...x, mode, hotkeys: mode === "all" ? undefined : (x.hotkeys ?? []) } : x));
    });
  const toggleHotkey = (app: string, id: string) =>
    update((c) => {
      c.blockRules = (c.blockRules ?? []).map((x) => {
        if (x.app !== app) return x;
        const cur = x.hotkeys ?? [];
        const next = cur.includes(id) ? cur.filter((k) => k !== id) : [...cur, id];
        return { ...x, hotkeys: next };
      });
    });

  const choiceMap = new Map(choices.map((c) => [c.id, c]));
  const win = info.platform === "windows";
  return (
    <Section
      title="屏蔽的程序"
      description="这些程序在前台时按规则处理全局快捷键：可全部屏蔽，也可只屏蔽冲突的键（如 Alt+Q），或只保留鼠标宏/连点器等指定快捷键。"
      actions={
        <Button
          primary={picking}
          onClick={() => {
            if (!picking) void Settings.runningApps().then((r) => setRunning(r ?? []));
            setPicking(!picking);
          }}
        >
          {picking ? "收起" : "从正在运行的程序里选"}
        </Button>
      }
    >
      {picking && (
        <div class="st-add st-block-pick">
          {running.length === 0 && <div class="st-empty">没有读到正在运行的程序，可以在下面直接写名字。</div>}
          {running.map((a) => (
            <button class="st-found" key={a.path} disabled={has(a.name)} onClick={() => add(a.name)}>
              <img src={a.icon} width={20} height={20} alt="" />
              <span>{a.name}</span>
              <em>{has(a.name) ? "已加入" : a.path}</em>
            </button>
          ))}
        </div>
      )}
      {rules.length > 0 && (
        <div class="st-block-rules">
          {rules.map((r) => {
            const mode = r.mode === "only" || r.mode === "except" ? r.mode : "all";
            const selected = r.hotkeys ?? [];
            const extraIDs = selected.filter((id) => !choiceMap.has(id));
            return (
              <div class="st-block-rule" key={r.app}>
                <div class="st-block-rule-head">
                  <span class="st-block-app">{r.app}</span>
                  <span class="st-spacer" />
                  <select
                    class="st-select"
                    aria-label={`${r.app} 的屏蔽方式`}
                    value={mode}
                    onChange={(e) => setMode(r.app, (e.target as HTMLSelectElement).value)}
                  >
                    <option value="all">屏蔽全部快捷键</option>
                    <option value="only">仅屏蔽选中的快捷键</option>
                    <option value="except">仅保留选中的快捷键</option>
                  </select>
                  <button type="button" class="st-block-del" aria-label={`不再屏蔽${r.app}`} title="移除" onClick={() => remove(r.app)}>
                    <X size={13} strokeWidth={2.2} />
                  </button>
                </div>
                {mode !== "all" && (
                  <div class="st-block-rule-body">
                    <div class="st-row-desc">
                      {mode === "only"
                        ? "勾选的快捷键在该程序前台时会注销，其余快捷键照常生效："
                        : "勾选的快捷键在该程序前台时保持生效，其余快捷键全部注销："}
                    </div>
                    <div class="st-block-chips">
                      {choices.map((ch) => {
                        const active = selected.includes(ch.id);
                        return (
                          <button
                            type="button"
                            key={ch.id}
                            class={`st-block-chip${active ? " is-on" : ""}`}
                            aria-pressed={active}
                            onClick={() => toggleHotkey(r.app, ch.id)}
                          >
                            <span>{ch.title}</span>
                            {ch.accel && (
                              <span class="st-block-chip-keys">
                                {formatAccelerator(ch.accel, info.platform).map((k) => (
                                  <kbd key={k}>{k}</kbd>
                                ))}
                              </span>
                            )}
                          </button>
                        );
                      })}
                      {extraIDs.map((id) => (
                        <button
                          type="button"
                          key={id}
                          class="st-block-chip is-on"
                          aria-pressed={true}
                          title="该快捷键当前未配置或已移除，点击取消勾选"
                          onClick={() => toggleHotkey(r.app, id)}
                        >
                          <span>{id}</span>
                        </button>
                      ))}
                      {choices.length === 0 && extraIDs.length === 0 && (
                        <span class="st-row-desc">暂无可选的全局快捷键</span>
                      )}
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
      <div class="st-block-list">
        <input
          class="st-input"
          value={name}
          placeholder={win ? "进程名，例如 game.exe" : "程序名，例如 Steam"}
          spellcheck={false}
          autocomplete="off"
          onInput={(e) => setName((e.target as HTMLInputElement).value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.isComposing) {
              add(name);
              setName("");
            }
          }}
        />
        <Button
          onClick={() => {
            add(name);
            setName("");
          }}
          disabled={!name.trim() || has(name)}
        >
          添加
        </Button>
      </div>
    </Section>
  );
}

export function Hotkeys({ view, info, config, update, arg, flash }: SectionProps) {
  const [rows, setRows] = useState<HotkeyRow[]>([]);
  const [pending, setPending] = useState<CommandTarget[]>([]); // 选好了还没按组合键的
  const [adding, setAdding] = useState(false);
  const [search, setSearch] = useState("");
  const [found, setFound] = useState<CommandTarget[]>([]);
  const [focusID, setFocusID] = useState("");
  const [recordID, setRecordID] = useState("");
  const list = useRef<HTMLDivElement>(null);

  const refresh = () => void Settings.hotkeys().then((r) => setRows(r ?? []));
  // 配置一变（包括别处改的、注册失败的提示）就重新取一遍。
  useEffect(refresh, [view]);
  useEffect(() => events.resultsChanged.on(refresh), []);

  // 从动作面板的「设置快捷键…」、脚本列表或阅读器点过来：定位到那一行（没有就先加上）并直接开始录键。
  useEffect(() => {
    if (!arg) return;
    setFocusID(arg);
    setRecordID(arg);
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

  const setOptions = async (id: string, detach: boolean, mode: string) => {
    try {
      await Settings.setHotkeyOptions(id, detach, mode);
      flash("已保存");
    } catch (e) {
      flash(e instanceof Error ? e.message : String(e), true);
    }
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
          void setOptions(id, !!config.detachOnHotkey[id], mode);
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
        onChange={(v) => void setOptions(id, v, normalizeHotkeyInputMode(config.hotkeyInput?.[id]))}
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
          {r.old && (
            <div class="st-row-desc st-warn-text st-old-key">
              以前给它绑过两个快捷键，现在只留一个：
              {[r.accel, r.old].map((k) => (
                <button type="button" key={k} class="st-kbd-link" title="留这一个" onClick={() => void set(r.id, k)}>
                  {formatAccelerator(k, info.platform).map((x) => <kbd key={x}>{x}</kbd>)}
                </button>
              ))}
            </div>
          )}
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
            autoRecord={recordID === r.id}
            onRecordEnd={() => setRecordID((cur) => (cur === r.id ? "" : cur))}
            onChange={(v) => void set(r.id, v)}
          />
        )}
      </div>
    );
  };

  const known = new Set(rows.map((r) => r.id));
  const waiting = pending.filter((p) => !known.has(p.id));
  const choices: HotkeyChoice[] = [
    { id: "main", title: "唤出主窗口", accel: config.hotkey },
    ...rows.filter((r) => r.accel && !r.missing).map((r) => ({ id: r.id, title: r.title, accel: r.accel })),
  ];

  return (
    <>
      <Section title="唤出">
        <HotkeysOffRow config={config} update={update} />
        <Row label="唤出 Yojigen Pocket" description="在任何地方按下它，打开或隐藏主窗口" error={view.hotkeyErrors?.main}>
          <Hotkey value={config.hotkey} platform={info.platform} onChange={(v) => void set("main", v)} />
        </Row>
      </Section>

      <Section
        title="直达快捷键"
        description="给功能、内置模块、扩展工具、脚本、摸鱼阅读（老板键与全局翻页）绑全局快捷键，跳过搜索直接执行。未设置按键的项不会占着列表，点「添加」即可搜出绑定。"
        actions={<Button primary={adding} onClick={() => setAdding(!adding)}>{adding ? "收起" : "添加"}</Button>}
      >
        {adding && (
          <div class="st-add">
            <Text value={search} width={340} placeholder="搜索功能、模块、应用、命令或摸鱼翻页…" onChange={setSearch} />
            {found.map((t) => (
              <button
                class="st-found"
                key={t.id}
                onClick={() => {
                  if (!known.has(t.id)) setPending((old) => (old.some((p) => p.id === t.id) ? old : [...old, t]));
                  setFocusID(t.id);
                  setRecordID(t.id);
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
          {waiting.map((t) => rowView({ id: t.id, title: t.title, subtitle: t.subtitle, icon: t.icon, accel: "", kind: t.source === "reader" ? "reader" : "item" }))}
        </div>
        {rows.length === 0 && waiting.length === 0 && !adding && (
          <div class="st-empty">还没有绑定直达快捷键。点右上角「添加」，或在主窗口选中一项后按动作面板里的「设置快捷键…」。</div>
        )}
      </Section>

      <BlockApps config={config} update={update} info={info} choices={choices} />

      <Section title="窗口内按键" description="只在 Pocket 自己的窗口里有用，不占全局快捷键。">
        <Row label="分离成独立窗口" description="在功能页里按下，把它拆成一个独立窗口（会出现在任务栏 / 程序坞里）">
          <Hotkey value={config.keys.detach} platform={info.platform} onChange={(v) => void set("window:detach", v)} />
        </Row>
      </Section>
    </>
  );
}
