import { useEffect, useRef, useState } from "preact/hooks";
import { Ban, Check, ChevronDown, ChevronRight, Search, TriangleAlert, X } from "lucide-preact";
import { Catalog, Settings, events, type AppBlockRule, type CommandTarget, type HotkeyRow, type RunningApp } from "../mygo";
import { hotkeyInputOptions, normalizeHotkeyInputMode, supportsHotkeyInput } from "../shared/hotkey";
import { Icon } from "../shared/icons";
import { formatAccelerator } from "../shared/theme";
import type { SectionProps } from "./app";
import { Button, Hotkey, Row, Section, Segmented, Text, Toggle } from "./ui";

/** 「禁用全部快捷键」：通用页和快捷键页都放一行，和托盘菜单里那一项是同一个设置。 */
export function HotkeysOffRow({ config, update }: Pick<SectionProps, "config" | "update">) {
  return (
    <Row
      label="禁用全部快捷键"
      description="暂停所有全局快捷键（含唤出与直达），托盘菜单也可切换"
      help="玩游戏或避免按键冲突时开启；禁用期间可点击系统托盘图标打开 Pocket。"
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

function blockedAppsFor(id: string, rules: AppBlockRule[]): string[] {
  const out: string[] = [];
  for (const r of rules) {
    const hks = r.hotkeys ?? [];
    const blocked = r.mode === "only" ? hks.includes(id) : r.mode === "except" ? !hks.includes(id) : true;
    if (blocked) out.push(r.app);
  }
  return out;
}

function ruleSummary(rule: AppBlockRule, choiceMap: Map<string, HotkeyChoice>): { text: string; tone: "neutral" | "block" | "keep" | "warn" } {
  const mode = rule.mode === "only" || rule.mode === "except" ? rule.mode : "all";
  const selected = rule.hotkeys ?? [];
  if (mode === "all") return { text: "全部屏蔽", tone: "neutral" };
  if (mode === "only") {
    if (selected.length === 0) return { text: "未选快捷键", tone: "warn" };
    if (selected.length === 1) return { text: `仅屏蔽 · ${choiceMap.get(selected[0]!)?.title ?? selected[0]}`, tone: "block" };
    return { text: `仅屏蔽 ${selected.length} 项`, tone: "block" };
  }
  if (selected.length === 0) return { text: "未选保留项（等同全屏蔽）", tone: "warn" };
  if (selected.length === 1) return { text: `仅保留 · ${choiceMap.get(selected[0]!)?.title ?? selected[0]}`, tone: "keep" };
  return { text: `仅保留 ${selected.length} 项`, tone: "keep" };
}

/**
 * 屏蔽的程序：顶部统一添加栏（手输进程名 / 从带搜索的运行中程序列表点选），
 * 下方默认折叠的紧凑卡片展示语义化摘要，展开后用 3 档分段按钮 + 红/绿语义芯片精细配置。
 */
function BlockApps({
  config,
  update,
  info,
  choices,
  expandedApp,
  setExpandedApp,
  sectionRef,
}: Pick<SectionProps, "config" | "update" | "info"> & {
  choices: HotkeyChoice[];
  expandedApp: string;
  setExpandedApp: (app: string) => void;
  sectionRef: preact.RefObject<HTMLDivElement>;
}) {
  const [picking, setPicking] = useState(false);
  const [running, setRunning] = useState<RunningApp[]>([]);
  const [filter, setFilter] = useState("");
  const [name, setName] = useState("");
  const rules: AppBlockRule[] = config.blockRules ?? [];
  const has = (n: string) => rules.some((x) => x.app.toLowerCase() === n.trim().toLowerCase());
  const add = (n: string) => {
    const app = n.trim();
    if (!app) return;
    if (!has(app)) {
      update((c) => {
        c.blockRules = [...(c.blockRules ?? []), { app, mode: "all" }];
      });
    }
    setExpandedApp(app);
    setPicking(false);
    setFilter("");
  };
  const remove = (app: string) => {
    update((c) => {
      c.blockRules = (c.blockRules ?? []).filter((x) => x.app !== app);
    });
    if (expandedApp.toLowerCase() === app.toLowerCase()) setExpandedApp("");
  };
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
  const q = filter.trim().toLowerCase();
  const filteredRunning = q
    ? running.filter((a) => a.name.toLowerCase().includes(q) || a.path.toLowerCase().includes(q))
    : running;
  const win = info.platform === "windows";

  return (
    <div ref={sectionRef}>
      <Section
        title="屏蔽的程序"
        description="这些程序在前台时按规则处理全局快捷键：可全部屏蔽，也可仅屏蔽冲突键（如游戏里只禁 Alt+Q），或仅保留鼠标宏/连点器。"
      >
        <div class="st-block-toolbar">
          <input
            class="st-input"
            value={name}
            placeholder={win ? "输入进程名，例如 game.exe" : "输入程序名，例如 Steam"}
            spellcheck={false}
            autocomplete="off"
            onInput={(e) => setName((e.target as HTMLInputElement).value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.isComposing && name.trim()) {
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
          <span class="st-spacer" />
          <Button
            primary={picking}
            onClick={() => {
              if (!picking) {
                setFilter("");
                void Settings.runningApps().then((r) => setRunning(r ?? []));
              }
              setPicking(!picking);
            }}
          >
            {picking ? "收起" : "从运行中程序选择"}
          </Button>
        </div>

        {picking && (
          <div class="st-block-picker">
            <label class="st-block-filter">
              <Search size={13} />
              <input
                value={filter}
                placeholder="筛选程序名或路径…"
                spellcheck={false}
                autocomplete="off"
                autoFocus
                onInput={(e) => setFilter((e.target as HTMLInputElement).value)}
              />
            </label>
            <div class="st-block-pick-list">
              {filteredRunning.length === 0 && (
                <div class="st-empty">{running.length === 0 ? "没有读到正在运行的程序，可在上方直接输入名称。" : "没有匹配的运行中程序。"}</div>
              )}
              {filteredRunning.map((a) => (
                <button class="st-found" key={a.path} disabled={has(a.name)} onClick={() => add(a.name)}>
                  <img src={a.icon} width={20} height={20} alt="" />
                  <span>{a.name}</span>
                  <em>{has(a.name) ? "已加入" : a.path}</em>
                </button>
              ))}
            </div>
          </div>
        )}

        {rules.length === 0 ? (
          <div class="st-empty">尚未添加屏蔽程序。在上方输入进程名或从正在运行的程序里选择。</div>
        ) : (
          <div class="st-block-rules">
            {rules.map((r) => {
              const mode = r.mode === "only" || r.mode === "except" ? r.mode : "all";
              const open = expandedApp.toLowerCase() === r.app.toLowerCase();
              const selected = r.hotkeys ?? [];
              const extraIDs = selected.filter((id) => !choiceMap.has(id));
              const summary = ruleSummary(r, choiceMap);
              return (
                <div class={`st-block-rule${open ? " is-open" : ""}`} key={r.app} data-app={r.app}>
                  <div
                    class="st-block-rule-head"
                    role="button"
                    tabIndex={0}
                    aria-expanded={open}
                    onClick={() => setExpandedApp(open ? "" : r.app)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        setExpandedApp(open ? "" : r.app);
                      }
                    }}
                  >
                    <span class="st-block-arrow">{open ? <ChevronDown size={14} /> : <ChevronRight size={14} />}</span>
                    <span class="st-block-app">{r.app}</span>
                    <span class={`st-block-badge is-${summary.tone}`}>{summary.text}</span>
                    <span class="st-spacer" />
                    <button
                      type="button"
                      class="st-block-del"
                      aria-label={`不再屏蔽${r.app}`}
                      title="移除"
                      onClick={(e) => {
                        e.stopPropagation();
                        remove(r.app);
                      }}
                    >
                      <X size={13} strokeWidth={2.2} />
                    </button>
                  </div>
                  {open && (
                    <div class="st-block-rule-body">
                      <div class="st-block-mode-row">
                        <Segmented
                          value={mode}
                          options={[
                            { value: "all", label: "全部屏蔽" },
                            { value: "only", label: "仅屏蔽指定" },
                            { value: "except", label: "仅保留指定" },
                          ]}
                          onChange={(v) => setMode(r.app, v)}
                        />
                      </div>
                      {mode !== "all" && (
                        <>
                          <div class={`st-row-desc${selected.length === 0 ? " st-block-hint-warn" : ""}`}>
                            {mode === "only"
                              ? selected.length === 0
                                ? "尚未勾选任何快捷键——请点选需要在该程序中禁用的按键。"
                                : "红色勾选的快捷键在该程序前台时会注销，其余照常生效："
                              : selected.length === 0
                                ? "尚未勾选保留项——当前等同于屏蔽全部快捷键，请点选需要放行的按键。"
                                : "绿色勾选的快捷键在该程序前台时保持生效，其余全部注销："}
                          </div>
                          <div class="st-block-chips">
                            {choices.map((ch) => {
                              const active = selected.includes(ch.id);
                              const cls = active ? (mode === "only" ? " is-block" : " is-keep") : "";
                              return (
                                <button
                                  type="button"
                                  key={ch.id}
                                  class={`st-block-chip${cls}`}
                                  aria-pressed={active}
                                  onClick={() => toggleHotkey(r.app, ch.id)}
                                >
                                  {active && (mode === "only" ? <Ban size={12} strokeWidth={2.2} /> : <Check size={12} strokeWidth={2.5} />)}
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
                                class={`st-block-chip${mode === "only" ? " is-block" : " is-keep"}`}
                                aria-pressed={true}
                                title="该快捷键当前未配置或已移除，点击取消勾选"
                                onClick={() => toggleHotkey(r.app, id)}
                              >
                                {mode === "only" ? <Ban size={12} strokeWidth={2.2} /> : <Check size={12} strokeWidth={2.5} />}
                                <span>{id}</span>
                              </button>
                            ))}
                            {choices.length === 0 && extraIDs.length === 0 && (
                              <span class="st-row-desc">暂无可选的全局快捷键</span>
                            )}
                          </div>
                        </>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </Section>
    </div>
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
  const [expandedApp, setExpandedApp] = useState("");
  const list = useRef<HTMLDivElement>(null);
  const blockSectionRef = useRef<HTMLDivElement>(null);

  const rules = config.blockRules ?? [];
  const jumpToApp = (app: string) => {
    setExpandedApp(app);
    setTimeout(() => {
      const target = blockSectionRef.current?.querySelector(`[data-app="${CSS.escape(app)}"]`) ?? blockSectionRef.current;
      target?.scrollIntoView({ behavior: "smooth", block: "center" });
    }, 30);
  };

  const blockedHint = (id: string) => {
    const apps = blockedAppsFor(id, rules);
    if (apps.length === 0) return null;
    const label = apps.length === 1 ? `在 ${apps[0]} 中已屏蔽` : `在 ${apps[0]} 等 ${apps.length} 个程序中已屏蔽`;
    return (
      <button type="button" class="st-hotkey-blocked" onClick={() => jumpToApp(apps[0]!)} title="点击查看并调整屏蔽规则">
        <Ban size={11} strokeWidth={2.2} />
        {label}
      </button>
    );
  };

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
      const listRows = r ?? [];
      setRows(listRows);
      if (listRows.some((x) => x.id === arg && x.kind === "auto")) {
        setRecordID((cur) => (cur === arg ? "" : cur));
      }
      if (!listRows.some((x) => x.id === arg)) {
        void Settings.resolveCommands([arg]).then((t) => setPending((old) => (old.some((p) => p.id === arg) ? old : [...old, ...t])));
      }
    });
  }, [arg]);
  useEffect(() => {
    if (!focusID) return;
    const t = setTimeout(() => list.current?.querySelector(`[data-id="${CSS.escape(focusID)}"]`)?.scrollIntoView({ block: "center" }), 60);
    return () => clearTimeout(t);
  }, [focusID, rows.length, pending.length]);
  // 录完快捷键（或从别处跳转定位且无需录键）后短暂停留即自动淡出蓝色高亮框，避免一直挂在界面上。
  useEffect(() => {
    if (!focusID || recordID === focusID) return;
    const t = setTimeout(() => setFocusID(""), 1200);
    return () => clearTimeout(t);
  }, [focusID, recordID]);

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
      setRecordID((cur) => (cur === id ? "" : cur));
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
          {!r.off && !r.missing && r.accel && blockedHint(r.id)}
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
        {info.platform === "windows" && (
          <Row
            label={
              <>
                低级键盘钩子（Win 键增强）
                <span class="st-risk-badge">
                  <TriangleAlert size={11} strokeWidth={2.2} />
                  反作弊慎用
                </span>
              </>
            }
            description={
              <>
                接管 Win+V 等系统热键，支持录制 Win 组合键；
                <span class="st-risk-text">玩带内核反作弊的网游前请关闭</span>
              </>
            }
            help="默认关闭，可在此处或托盘热切换；开启后按键测试也可回显 Win / PrtSc。"
          >
            <Toggle label="低级键盘钩子" checked={!!config.winKeyHook} onChange={(v) => update((c) => (c.winKeyHook = v))} />
          </Row>
        )}
        <Row
          label="唤出 Yojigen Pocket"
          description={
            <>
              在任何地方按下以打开或隐藏主窗口
              {config.hotkey && blockedHint("main")}
            </>
          }
          error={view.hotkeyErrors?.main}
        >
          <Hotkey value={config.hotkey} platform={info.platform} onChange={(v) => void set("main", v)} />
        </Row>
      </Section>

      <Section title="窗口内按键" description="仅在 Pocket 窗口内生效，不占全局快捷键">
        <Row label="分离成独立窗口" description="在功能页内按下，拆分为独立窗口">
          <Hotkey value={config.keys.detach} platform={info.platform} onChange={(v) => void set("window:detach", v)} />
        </Row>
      </Section>

      <Section
        title="直达快捷键"
        description="绑定全局快捷键，跳过搜索直接执行功能或命令"
        actions={<Button primary={!adding} onClick={() => setAdding(!adding)}>{adding ? "收起" : "添加"}</Button>}
      >
        {adding && (
          <div class="st-add">
            <Text value={search} width={340} placeholder="搜索快捷键…" onChange={setSearch} />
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

      <BlockApps
        config={config}
        update={update}
        info={info}
        choices={choices}
        expandedApp={expandedApp}
        setExpandedApp={setExpandedApp}
        sectionRef={blockSectionRef}
      />
    </>
  );
}
