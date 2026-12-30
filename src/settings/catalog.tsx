import { Fragment } from "preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  ArrowRight,
  ChevronRight,
  ExternalLink,
  Keyboard,
  LayoutGrid,
  List,
  Pencil,
  PictureInPicture2,
  Plus,
  Puzzle,
  Search,
  Settings2,
  Tag,
  TriangleAlert,
  X,
} from "lucide-preact";
import { Catalog, Settings, events, type CatalogItem } from "../mygo";
import { Icon } from "../shared/icons";
import { hotkeyInputOptions, normalizeHotkeyInputMode, supportsHotkeyInput, type HotkeyInputMode } from "../shared/hotkey";
import { formatAccelerator } from "../shared/theme";
import { Hotkey } from "./ui";
import { Toggle } from "../features/ui";
import type { SectionProps } from "./app";

const ALL = "全部";
type ViewMode = "list" | "grid";

/**
 * 各自有独立管理页的分类：默认在「全部道具」里不铺开，彻底告别和左侧菜单套娃重名、以及几十张卡片刷屏。
 * 当用户在搜索框输入词、或开启「只看冲突 / 已停用」筛选时仍会按需浮现，不留盲区。
 */
const DEDICATED_CATEGORIES = new Set(["内置模块", "脚本命令", "网页搜索", "文本片段", "Pocket"]);

/** 功能面板与对应内置搜索模块的配对：在同一行展示前缀并提供直达参数跳转，不再分身成两张重名卡片。 */
const HYBRID_MODULES: Record<string, { moduleID: string; sourceTarget: string }> = {
  "features:calc": { moduleID: "module:calc", sourceTarget: "calc" },
  "features:clipboard": { moduleID: "module:clipboard", sourceTarget: "clipboard" },
  "features:snippets": { moduleID: "module:snippets", sourceTarget: "snippets" },
  "features:find": { moduleID: "module:files", sourceTarget: "files" },
};

const categoryDesc: Record<string, string> = {
  效率工具: "翻译、文字识别、剪贴板、计算器、摸鱼阅读与键鼠工具",
  开发工具: "编码、JSON、正则、哈希、时间戳等，输入关键词加内容可直接出结果",
  游戏: "闲暇时玩一局的离线小游戏",
  内置模块: "搜索框的数据源与专属前缀",
  扩展: "单独安装的扩展功能包",
  脚本命令: "commands 目录里的自定义脚本",
  系统指令: "锁屏、睡眠、音量与系统设置快捷操作",
  网页搜索: "关键词加空格直接打开对应搜索",
  文本片段: "回车粘贴常用文本模板到当前窗口",
  Pocket: "软件本身的控制命令",
};

const categoryHome: Record<string, { section: string; arg?: string; label: string }> = {
  内置模块: { section: "sources", label: "搜索来源设置" },
  扩展: { section: "extensions", label: "管理已装扩展" },
  脚本命令: { section: "scripts", label: "管理脚本" },
  网页搜索: { section: "web", label: "管理网页搜索" },
  文本片段: { section: "snippets", label: "管理文本片段" },
};

function parsePluginArg(arg: string): string {
  return arg.startsWith("plugin:") ? arg.slice("plugin:".length) : "";
}

/**
 * 道具库：纯粹的工具总表（无顶部二级 Tab），默认采用高密度四列对齐列表
 * （工具 | 前缀与关键词 | 直达快捷键 | 操作与开关），点关键词原地改、点快捷键直接录、点 ⚙️ 直达该工具的详细参数。
 */
export function CatalogSection(props: SectionProps) {
  const { info, arg, flash, navigate } = props;
  const platform = info.platform;
  const [viewMode, setViewMode] = useState<ViewMode>(() =>
    localStorage.getItem("pocket.catalog.view") === "grid" ? "grid" : "list",
  );
  const [items, setItems] = useState<CatalogItem[]>([]);
  const [category, setCategory] = useState(ALL);
  const [query, setQuery] = useState("");
  const [plugin, setPlugin] = useState(() => parsePluginArg(arg));
  const [editing, setEditing] = useState<string | null>(null);
  const [editingWords, setEditingWords] = useState<string | null>(null);
  const [onlyConflicts, setOnlyConflicts] = useState(false);
  const [onlyOff, setOnlyOff] = useState(false);
  /** 点过展开 / 收起的功能；没点过的，搜索命中它的命令时自己展开。 */
  const [unfolded, setUnfolded] = useState<Record<string, boolean>>({});
  const search = useRef<HTMLInputElement>(null);

  const refresh = () => void Catalog.items().then((list) => setItems(list ?? []));
  useEffect(() => {
    refresh();
    const offs = [events.resultsChanged.on(refresh), events.configChanged.on(refresh)];
    return () => offs.forEach((off) => off());
  }, []);

  useEffect(() => {
    const nextPlugin = parsePluginArg(arg);
    if (nextPlugin) {
      setPlugin(nextPlugin);
      setCategory(ALL);
      setQuery("");
    }
  }, [arg]);

  const changeViewMode = (m: ViewMode) => {
    setViewMode(m);
    localStorage.setItem("pocket.catalog.view", m);
  };

  const openSourcesTarget = (target: string) => {
    navigate("sources", target);
  };

  const itemByID = useMemo(() => {
    const map = new Map<string, CatalogItem>();
    for (const it of items) map.set(it.id, it);
    return map;
  }, [items]);

  // 顶部胶囊只列纯粹的工具类，不再重复左侧已有的「脚本 / 网页搜索 / 文本片段 / 搜索来源」。
  const toolItems = useMemo(() => items.filter((it) => !DEDICATED_CATEGORIES.has(it.category) && !it.owner), [items]);

  /** 功能下的命令（摸鱼小窗、截图识别……）收在功能那一行下面，不单独占一行。 */
  const commandsOf = useMemo(() => {
    const map = new Map<string, CatalogItem[]>();
    for (const it of items) {
      if (it.owner) map.set(it.owner, [...(map.get(it.owner) ?? []), it]);
    }
    return map;
  }, [items]);

  const categories = useMemo(() => {
    const counts = new Map<string, number>();
    for (const it of toolItems) counts.set(it.category, (counts.get(it.category) ?? 0) + 1);
    return Array.from(counts.entries());
  }, [toolItems]);

  const conflictCount = useMemo(
    () => new Set(items.flatMap((it) => (it.conflicts ?? []).map((c) => c.keyword.toLowerCase()))).size,
    [items],
  );
  const offCount = useMemo(() => items.filter((it) => !it.enabled && !it.locked).length, [items]);

  useEffect(() => {
    if (conflictCount === 0) setOnlyConflicts(false);
  }, [conflictCount]);
  useEffect(() => {
    if (offCount === 0) setOnlyOff(false);
  }, [offCount]);

  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    const showAllTypes = Boolean(q || plugin || onlyConflicts || onlyOff);
    return items.filter((it) => {
      if (!showAllTypes && DEDICATED_CATEGORIES.has(it.category)) return false;
      if (category !== ALL && it.category !== category) return false;
      if (plugin && it.plugin !== plugin) return false;
      if (onlyConflicts && !(it.conflicts ?? []).length) return false;
      if (onlyOff && (it.enabled || it.locked)) return false;
      if (!q) return true;
      const hybrid = HYBRID_MODULES[it.id];
      const modPrefix = hybrid ? itemByID.get(hybrid.moduleID)?.prefix ?? "" : "";
      return [it.title, it.subtitle ?? "", it.prefix ?? "", modPrefix, it.pluginTitle ?? "", ...(it.keywords ?? [])].some((s) =>
        s.toLowerCase().includes(q),
      );
    });
  }, [items, itemByID, category, query, plugin, onlyConflicts, onlyOff]);

  // 命中的是命令时，列出来的是它所属的功能。
  const hits = useMemo(() => new Set(visible.map((it) => it.id)), [visible]);
  const grouped = useMemo(() => {
    const map = new Map<string, CatalogItem[]>();
    for (const it of items) {
      if (it.owner || !(hits.has(it.id) || commandsOf.get(it.id)?.some((c) => hits.has(c.id)))) continue;
      if (!map.has(it.category)) map.set(it.category, []);
      map.get(it.category)!.push(it);
    }
    return Array.from(map.entries());
  }, [items, hits, commandsOf]);

  const filtering = Boolean(query.trim() || onlyOff || onlyConflicts);
  useEffect(() => setUnfolded({}), [query, onlyOff, onlyConflicts]);
  /** 一个功能现在露出来的命令：点开了是全部；没点过时只露出搜索命中的，和有事要用户决定的。 */
  const shownCommands = (id: string): CatalogItem[] => {
    const all = commandsOf.get(id) ?? [];
    if (id in unfolded) return unfolded[id] ? all : [];
    return all.filter((c) => c.oldHotkey || (filtering && hits.has(c.id)));
  };
  const foldLine = (it: CatalogItem) => {
    const all = commandsOf.get(it.id);
    if (!all) return null;
    const shown = shownCommands(it.id).length;
    return (
      <button
        type="button"
        class={`ct-fold${shown ? " is-open" : ""}`}
        aria-expanded={shown > 0}
        title={shown === all.length ? "收起" : "展开，可以单独设快捷键、关键词和开关"}
        onClick={() => setUnfolded((old) => ({ ...old, [it.id]: shown !== all.length }))}
      >
        <ChevronRight size={12} />
        <b>{all.length} 个命令</b>
        {shown < all.length && <span>{all.map((c) => c.title).join(" · ")}</span>}
      </button>
    );
  };

  const pluginTitle = plugin ? items.find((it) => it.plugin === plugin)?.pluginTitle ?? plugin : "";

  const act = (p: Promise<unknown>, ok?: string) =>
    p.then(
      () => ok && flash(ok),
      (e: Error) => flash(e.message, true),
    );

  /** 工具专属的详细参数跳转（解决“在道具库看到功能却找不到在哪配参数/密钥”的断层）。 */
  const configEntryOf = (it: CatalogItem): { label: string; run: () => void } | null => {
    const hybrid = HYBRID_MODULES[it.id];
    if (hybrid) {
      if (hybrid.sourceTarget === "clipboard") {
        return { label: "剪贴板浮窗、保留条数与隐私打码设置", run: () => navigate("clipboard") };
      }
      if (hybrid.sourceTarget === "snippets") {
        return { label: "文本片段浮窗、分组与模板管理", run: () => navigate("snippets") };
      }
      const labels: Record<string, string> = {
        files: "Everything 路径与搜索目录设置",
        calc: "计算器前缀与全局搜索设置",
      };
      return { label: labels[hybrid.sourceTarget] ?? "搜索来源设置", run: () => openSourcesTarget(hybrid.sourceTarget) };
    }
    if (it.id === "features:translate") {
      return { label: "离线词典、翻译服务与 API 密钥设置", run: () => navigate("translate") };
    }
    if (it.id === "features:ocr") {
      return { label: "文字识别引擎与密钥设置", run: () => navigate("ocr") };
    }
    if (it.id === "module:ports") {
      return { label: "端口管理前缀与全局搜索设置", run: () => openSourcesTarget("ports") };
    }
    if (it.id === "features:reader") {
      return { label: "摸鱼阅读老板键与全局翻页设置", run: () => navigate("hotkeys", "reader-boss") };
    }
    return null;
  };

  const toggle = (it: CatalogItem) =>
    !it.locked && (
      <span class="ct-toggle" title={it.ownerOff ? `「${itemByID.get(it.owner!)?.title}」停用了，它的命令也跟着停用` : undefined}>
        <Toggle
          checked={it.enabled}
          disabled={it.ownerOff}
          label={`${it.enabled ? "停用" : "启用"}${it.title}`}
          onChange={(v) => void act(Catalog.setEnabled(it.id, v), enableMessage(it, v, commandsOf.has(it.id)))}
        />
      </span>
    );

  /** 以前这里还能给老板键另绑一个。两个不一样时让用户留一个。 */
  const oldKeyChoice = (it: CatalogItem) => (
    <div class="ct-old-key">
      <TriangleAlert size={13} />
      <span>以前给它绑过两个快捷键，现在只留一个：</span>
      {[it.hotkey!, it.oldHotkey!].map((k) => (
        <button
          key={k}
          type="button"
          class="ui-btn is-small q-press"
          onClick={() =>
            void Catalog.setHotkey(it.id, k, false, "").then(
              (err) => {
                flash(err ? `快捷键没有生效：${err}` : "已保存", !!err);
                refresh();
              },
              (e: Error) => flash(e.message, true),
            )
          }
        >
          留 {formatAccelerator(k, platform).map((x) => <kbd key={x}>{x}</kbd>)}
        </button>
      ))}
    </div>
  );

  /** 卡片里的一个命令：名字、快捷键、关键词、开关排成一行。 */
  const cardCommand = (it: CatalogItem) => {
    const on = it.enabled && !it.ownerOff;
    const saved = (msg: string, err?: boolean) => {
      flash(msg, err);
      refresh();
    };
    return (
      <div key={it.id} class={`ct-cmd${on ? "" : " is-off"}`} data-item={it.id} data-owner={it.owner}>
        <div class="ct-cmd-row">
          <button type="button" class="ct-cmd-name" disabled={!on} title={`执行：${it.subtitle ?? it.title}`} onClick={() => void act(Catalog.open(it.id))}>
            {it.title}
          </button>
          <button
            type="button"
            class={`ct-kbd-btn${it.hotkey ? "" : " is-empty"}${editing === it.id ? " is-on" : ""}`}
            title={it.hotkey ? "修改或清除快捷键" : "设快捷键"}
            aria-label={`${it.title}的快捷键`}
            onClick={() => {
              setEditing(editing === it.id ? null : it.id);
              setEditingWords(null);
            }}
          >
            {it.hotkey ? formatAccelerator(it.hotkey, platform).map((k) => <kbd key={k}>{k}</kbd>) : <Keyboard size={13} />}
          </button>
          <button
            type="button"
            class={`ct-icon-btn${editingWords === it.id ? " is-on" : ""}`}
            title={`关键词：${(it.keywords ?? []).join("、") || "没有"}`}
            aria-label={`${it.title}的关键词`}
            onClick={() => {
              setEditingWords(editingWords === it.id ? null : it.id);
              setEditing(null);
            }}
          >
            <Tag size={13} />
          </button>
          {toggle(it)}
        </div>
        {it.oldHotkey && oldKeyChoice(it)}
        {editing === it.id && <HotkeyEditor item={it} platform={platform} autoRecord={!it.hotkey} onDone={saved} />}
        {editingWords === it.id && <KeywordEditor item={it} onDone={saved} />}
      </div>
    );
  };

  /** 列表里的一行：功能和它下面的命令用同一种，命令往里缩一格。 */
  const row = (it: CatalogItem) => {
    const hybrid = HYBRID_MODULES[it.id];
    const pairedMod = hybrid ? itemByID.get(hybrid.moduleID) : undefined;
    const prefixWords =
      it.kind === "module"
        ? (it.prefix ?? "").split(/[\s,，]+/).filter(Boolean)
        : (pairedMod?.prefix ?? "").split(/[\s,，]+/).filter(Boolean);
    const cfgEntry = it.owner ? null : configEntryOf(it); // 命令的参数就是它所属功能的参数
    const wordsOpen = editingWords === it.id;
    const hotkeyOpen = editing === it.id;
    const on = it.enabled && !it.ownerOff;

    return (
      <div key={it.id} class={`ct-row-wrap ct-item${on ? "" : " is-off"}${it.owner ? " is-sub" : ""}`} data-item={it.id} data-owner={it.owner}>
        <div
          class="ct-row"
          onDblClick={(e) => {
            if (!on) return;
            if ((e.target as HTMLElement | null)?.closest("button, input, select, textarea, label, a")) return;
            void act(Catalog.open(it.id));
          }}
        >
          <div class="ct-col-main">
            <Icon icon={it.icon} size={it.owner ? 22 : 28} />
            <div class="ct-row-text">
              <div class="ct-row-title">
                <b>{it.title}</b>
                {it.pluginOff && (
                  <span class="ct-tag is-off" title={`扩展「${it.pluginTitle}」已停用，打开右侧开关可重新启用`}>
                    扩展已停用
                  </span>
                )}
                {it.plugin && (
                  <button
                    type="button"
                    class="ct-source q-press"
                    title={`来自扩展「${it.pluginTitle}」：点击管理、更新或卸载`}
                    onClick={() => navigate("extensions", it.plugin)}
                  >
                    <Puzzle size={11} /> {it.pluginTitle}
                  </button>
                )}
              </div>
              {it.subtitle && (
                <div class="ct-row-desc" title={it.subtitle}>
                  {it.subtitle}
                </div>
              )}
            </div>
          </div>

          <div class="ct-col-words">
            <div
              class={`ct-tags-inline${it.canKeywords ? " is-editable" : ""}${wordsOpen ? " is-editing" : ""}`}
              title={it.canKeywords ? (it.kind === "module" ? "点击修改专属前缀" : "点击增删触发关键词") : undefined}
              onClick={() => {
                if (!it.canKeywords) return;
                setEditingWords(wordsOpen ? null : it.id);
                setEditing(null);
              }}
            >
              {prefixWords.map((k) => {
                const clash = pairedMod ? conflictOf(pairedMod, k) : conflictOf(it, k);
                return (
                  <span
                    class={`ct-tag is-prefix${clash ? " is-conflict" : ""}`}
                    key={`p:${k}`}
                    title={clash || "专属搜索前缀（在「搜索来源」中调整）"}
                    onClick={(e) => {
                      if (hybrid) {
                        e.stopPropagation();
                        openSourcesTarget(hybrid.sourceTarget);
                      }
                    }}
                  >
                    {clash && <TriangleAlert size={10} />}前缀 {k}
                  </span>
                );
              })}
              {(it.keywords ?? []).slice(0, 4).map((k) => {
                const clash = conflictOf(it, k);
                return (
                  <span class={`ct-tag${clash ? " is-conflict" : ""}`} key={k} title={clash}>
                    {clash && <TriangleAlert size={10} />}
                    {k}
                  </span>
                );
              })}
              {(it.keywords ?? []).length > 4 && (
                <span class="ct-tag is-more" title={(it.keywords ?? []).slice(4).join("、")}>
                  +{(it.keywords ?? []).length - 4}
                </span>
              )}
              {it.canKeywords && (
                <button
                  type="button"
                  class="ct-word-trigger"
                  aria-label="编辑关键词"
                  title={it.kind === "module" ? "修改前缀" : "修改关键词"}
                >
                  <Plus size={11} />
                  {!(it.keywords ?? []).length && !prefixWords.length && <span>添加关键词</span>}
                </button>
              )}
            </div>
          </div>

          <div class="ct-col-hotkey">
            {it.canHotkey ? (
              <button
                type="button"
                class={`ct-kbd-btn${it.hotkey ? "" : " is-empty"}${hotkeyOpen ? " is-on" : ""}`}
                title={it.hotkey ? "点击修改或清除直达快捷键" : "点击绑定全局直达快捷键"}
                onClick={() => {
                  setEditing(hotkeyOpen ? null : it.id);
                  setEditingWords(null);
                }}
              >
                {it.hotkey
                  ? formatAccelerator(it.hotkey, platform).map((k) => <kbd key={k}>{k}</kbd>)
                  : "设快捷键"}
              </button>
            ) : (
              <span class="ct-col-dash">—</span>
            )}
          </div>

          <div class="ct-col-end ct-actions">
            <div class="ct-hover-btns">
              <button
                type="button"
                class="ct-icon-btn"
                disabled={!on}
                title="打开（也可双击整行）"
                onClick={() => void act(Catalog.open(it.id))}
              >
                <ExternalLink size={13} />
              </button>
              {it.canDetach && (
                <button
                  type="button"
                  class="ct-icon-btn"
                  disabled={!on}
                  title="在独立窗口打开"
                  onClick={() => void act(Catalog.detach(it.id))}
                >
                  <PictureInPicture2 size={13} />
                </button>
              )}
              {it.path && !it.plugin && (
                <button
                  type="button"
                  class="ct-icon-btn"
                  title="编辑源文件"
                  onClick={() => void act(Catalog.edit(it.path!))}
                >
                  <Pencil size={13} />
                </button>
              )}
            </div>
            {cfgEntry && (
              <button
                type="button"
                class="ct-icon-btn is-cfg"
                title={cfgEntry.label}
                aria-label={cfgEntry.label}
                onClick={cfgEntry.run}
              >
                <Settings2 size={14} />
              </button>
            )}
            {toggle(it)}
          </div>
        </div>

        {foldLine(it)}
        {it.oldHotkey && <div class="ct-row-drawer">{oldKeyChoice(it)}</div>}
        {hotkeyOpen && (
          <div class="ct-row-drawer">
            <HotkeyEditor
              item={it}
              platform={platform}
              autoRecord={!it.hotkey}
              onDone={(msg, err) => {
                flash(msg, err);
                refresh();
              }}
            />
          </div>
        )}
        {wordsOpen && (
          <div class="ct-row-drawer">
            <KeywordEditor
              item={it}
              onDone={(msg, err) => {
                flash(msg, err);
                refresh();
              }}
            />
          </div>
        )}
      </div>
    );
  };

  let index = 0;
  return (
    <div class="ct-page">
      <header class="ct-page-head">
        <div class="ct-toolbar">
        <div class="ct-toolbar-top">
          <label class="ct-search">
            <Search size={14} />
            <input
              ref={search}
              placeholder="搜工具名、关键词、前缀…"
              value={query}
              onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
              spellcheck={false}
            />
            {query && (
              <button type="button" class="ct-search-clear" aria-label="清空搜索" onClick={() => setQuery("")}>
                <X size={13} />
              </button>
            )}
          </label>
          <div class="ct-view-switch" role="group" aria-label="视图样式">
            <button
              type="button"
              class={viewMode === "list" ? "is-on" : ""}
              title="紧凑对齐列表（一屏看更多，视线对齐）"
              onClick={() => changeViewMode("list")}
            >
              <List size={14} />
            </button>
            <button
              type="button"
              class={viewMode === "grid" ? "is-on" : ""}
              title="卡片网格"
              onClick={() => changeViewMode("grid")}
            >
              <LayoutGrid size={14} />
            </button>
          </div>
        </div>

        <div class="ct-toolbar-sub">
          <div class="ct-chips" role="tablist">
            {[[ALL, toolItems.length] as [string, number], ...categories].map(([name, count]) => (
              <button
                key={name}
                role="tab"
                aria-selected={category === name}
                class={`ct-chip q-press${category === name ? " is-on" : ""}`}
                onClick={() => setCategory(name)}
              >
                <span>{name}</span>
                <em>{count}</em>
              </button>
            ))}
          </div>
          {(plugin || offCount > 0 || conflictCount > 0) && (
            <div class="ct-filters">
              {plugin && (
                <button class="ct-chip is-on is-filter q-press" title="取消按此扩展筛选" onClick={() => setPlugin("")}>
                  <Puzzle size={12} /> 只看扩展「{pluginTitle}」 <X size={12} />
                </button>
              )}
              {conflictCount > 0 && (
                <button
                  class={`ct-chip is-warn-chip q-press${onlyConflicts ? " is-on" : ""}`}
                  onClick={() => setOnlyConflicts((v) => !v)}
                >
                  <TriangleAlert size={12} /> 关键词冲突 <em>{conflictCount}</em>
                </button>
              )}
              {offCount > 0 && (
                <button class={`ct-chip q-press${onlyOff ? " is-on" : ""}`} onClick={() => setOnlyOff((v) => !v)}>
                  已停用 <em>{offCount}</em>
                </button>
              )}
            </div>
          )}
        </div>
        </div>
      </header>

      <div class="ct-page-body">
      {conflictCount > 0 && (
        <div class="ct-conflict-bar">
          <TriangleAlert size={15} />
          <span>有 {conflictCount} 个关键词被不止一项共用：输入它时都会出现，按使用频率排序。点击冲突词可直接修改。</span>
          <button class={`ui-btn is-small q-press${onlyConflicts ? " is-on" : ""}`} onClick={() => setOnlyConflicts((v) => !v)}>
            {onlyConflicts ? "显示全部" : "只看冲突项"}
          </button>
        </div>
      )}

      {grouped.length === 0 && <div class="st-empty">没有找到匹配的工具</div>}

      {grouped.map(([cat, list]) => {
        const home = categoryHome[cat];
        return (
          <section class="ct-section" key={cat}>
            <div class="st-section-head">
              <div>
                <h2>{cat}</h2>
                <p>{categoryDesc[cat]}</p>
              </div>
              {home && (
                <button class="st-pill-link ct-home" onClick={() => navigate(home.section, home.arg ?? "")}>
                  {home.label} <ArrowRight size={12} />
                </button>
              )}
            </div>

            {viewMode === "list" ? (
              <div class="st-card ct-list">
                <div class="ct-list-head">
                  <span>工具</span>
                  <span>前缀与关键词（点击增删）</span>
                  <span>直达快捷键</span>
                  <span class="is-right">操作与开关</span>
                </div>
                {list.map((it) => (
                  <Fragment key={it.id}>
                    {row(it)}
                    {shownCommands(it.id).map(row)}
                  </Fragment>
                ))}
              </div>
            ) : (
              <div class="ct-grid">
                {list.map((it) => {
                  const cfgEntry = configEntryOf(it);
                  const hybrid = HYBRID_MODULES[it.id];
                  const pairedMod = hybrid ? itemByID.get(hybrid.moduleID) : undefined;
                  const prefixWords =
                    it.kind === "module"
                      ? (it.prefix ?? "").split(/[\s,，]+/).filter(Boolean)
                      : (pairedMod?.prefix ?? "").split(/[\s,，]+/).filter(Boolean);
                  return (
                    <article
                      key={it.id}
                      class={`ct-card ct-item${it.enabled ? "" : " is-off"}`}
                      data-item={it.id}
                      style={{ animationDelay: `${Math.min(index++, 24) * 18}ms` }}
                      onDblClick={(e) => {
                        if (!it.enabled) return;
                        if ((e.target as HTMLElement | null)?.closest("button, input, select, textarea, label, a, .ct-actions, .ct-hotkey, .ct-cmd")) return;
                        void act(Catalog.open(it.id));
                      }}
                    >
                      <div class="ct-card-head">
                        <Icon icon={it.icon} size={32} />
                        <div class="ct-card-title">
                          <b>{it.title}</b>
                          {it.subtitle && <span>{it.subtitle}</span>}
                        </div>
                        {toggle(it)}
                      </div>
                      <div class="ct-tags">
                        {it.pluginOff && <span class="ct-tag is-off">扩展已停用</span>}
                        {prefixWords.map((k) => {
                          const clash = pairedMod ? conflictOf(pairedMod, k) : conflictOf(it, k);
                          return (
                            <span
                              class={`ct-tag is-prefix${clash ? " is-conflict" : ""}`}
                              key={`p:${k}`}
                              title={clash || "专属搜索前缀（在「搜索来源」中调整）"}
                              onClick={(e) => {
                                if (hybrid) {
                                  e.stopPropagation();
                                  openSourcesTarget(hybrid.sourceTarget);
                                }
                              }}
                            >
                              {clash && <TriangleAlert size={10} />}前缀 {k}
                            </span>
                          );
                        })}
                        {(it.keywords ?? []).slice(0, 5).map((k) => {
                          const clash = conflictOf(it, k);
                          return (
                            <span class={`ct-tag${clash ? " is-conflict" : ""}`} key={k} title={clash}>
                              {clash && <TriangleAlert size={10} />}
                              {k}
                            </span>
                          );
                        })}
                        {(it.keywords ?? []).length > 5 && (
                          <span class="ct-tag is-more" title={(it.keywords ?? []).slice(5).join("、")}>
                            +{(it.keywords ?? []).length - 5}
                          </span>
                        )}
                        {it.hotkey && (
                          <span class="ct-tag is-hotkey">
                            {formatAccelerator(it.hotkey, platform).map((k) => <kbd key={k}>{k}</kbd>)}
                          </span>
                        )}
                      </div>
                      <div class="ct-actions">
                        <button class="ui-btn is-small q-press" disabled={!it.enabled} onClick={() => void act(Catalog.open(it.id))}>
                          <ExternalLink size={13} /> 打开
                        </button>
                        {it.canDetach && (
                          <button class="ui-btn is-small q-press" disabled={!it.enabled} onClick={() => void act(Catalog.detach(it.id))}>
                            <PictureInPicture2 size={13} /> 独立窗口
                          </button>
                        )}
                        {it.canHotkey && (
                          <button
                            class={`ui-btn is-small q-press${editing === it.id ? " is-on" : ""}`}
                            onClick={() => {
                              setEditing(editing === it.id ? null : it.id);
                              setEditingWords(null);
                            }}
                          >
                            <Keyboard size={13} /> 快捷键
                          </button>
                        )}
                        {it.canKeywords && (
                          <button
                            class={`ui-btn is-small q-press${editingWords === it.id ? " is-on" : ""}`}
                            onClick={() => {
                              setEditingWords(editingWords === it.id ? null : it.id);
                              setEditing(null);
                            }}
                          >
                            <Tag size={13} /> {it.kind === "module" ? "前缀" : "关键词"}
                          </button>
                        )}
                        {cfgEntry && (
                          <button class="ui-btn is-small is-icon q-press" title={cfgEntry.label} onClick={cfgEntry.run}>
                            <Settings2 size={13} />
                          </button>
                        )}
                        {it.plugin && (
                          <button class="ct-source q-press" onClick={() => navigate("extensions", it.plugin)}>
                            <Puzzle size={11} /> {it.pluginTitle}
                          </button>
                        )}
                      </div>
                      {editing === it.id && (
                        <HotkeyEditor item={it} platform={platform} autoRecord={!it.hotkey} onDone={(msg, err) => { flash(msg, err); refresh(); }} />
                      )}
                      {editingWords === it.id && <KeywordEditor item={it} onDone={(msg, err) => { flash(msg, err); refresh(); }} />}
                      {foldLine(it)}
                      {shownCommands(it.id).map(cardCommand)}
                    </article>
                  );
                })}
              </div>
            )}
          </section>
        );
      })}
      </div>
    </div>
  );
}

function enableMessage(it: CatalogItem, on: boolean, hasCommands = false): string {
  if (!on && hasCommands) return "已停用：它和它的命令都搜不到，快捷键也不再响应";
  if (it.pluginOff && on) return `已重新启用扩展「${it.pluginTitle}」`;
  if (!on && it.pluginSingle) return "已停用这个扩展，它的窗口和后台程序都关掉了";
  return on ? "已启用" : "已停用：搜不到它，快捷键也不再响应";
}

function conflictOf(item: CatalogItem, word: string): string | undefined {
  const c = (item.conflicts ?? []).find((x) => x.keyword.toLowerCase() === word.toLowerCase());
  return c ? `和「${c.with.join("」「")}」用了同一个词` : undefined;
}

function KeywordEditor({ item, onDone }: { item: CatalogItem; onDone: (msg: string, error?: boolean) => void }) {
  const isModule = item.kind === "module";
  const words = isModule ? (item.prefix ?? "").split(/[\s,，]+/).filter(Boolean) : (item.keywords ?? []);
  const [draft, setDraft] = useState("");
  const noun = isModule ? "前缀" : "关键词";
  const save = (next: string[], ok: string) =>
    void Catalog.setKeywords(item.id, next).then(
      () => onDone(ok),
      (e: Error) => onDone(e.message, true),
    );
  const add = () => {
    const fresh = draft.split(/[\s,，]+/).filter((w) => w && !words.some((x) => x.toLowerCase() === w.toLowerCase()));
    setDraft("");
    if (fresh.length) save([...words, ...fresh], `已添加${noun}`);
  };
  return (
    <div class="ct-hotkey ct-words">
      <div class="ct-words-list">
        {words.map((w) => {
          const clash = conflictOf(item, w);
          return (
            <span class={`ct-word${clash ? " is-conflict" : ""}`} key={w} title={clash}>
              {w}
              <button type="button" aria-label={`删除${noun} ${w}`} onClick={() => save(words.filter((x) => x !== w), `已删除${noun}`)}>
                <X size={11} />
              </button>
            </span>
          );
        })}
        <input
          class="ct-word-input"
          value={draft}
          spellcheck={false}
          autoFocus
          placeholder={words.length ? `再加一个${noun}，回车确认` : `输入${noun}，回车确认`}
          onInput={(e) => setDraft((e.target as HTMLInputElement).value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" || e.key === " " || e.key === "," || e.key === "，") {
              e.preventDefault();
              add();
            } else if (e.key === "Backspace" && !draft && words.length) {
              save(words.slice(0, -1), `已删除${noun}`);
            }
          }}
          onBlur={add}
        />
      </div>
      {(item.conflicts ?? []).map((c) => (
        <div class="ct-words-warn" key={c.keyword}>
          <TriangleAlert size={12} />
          <span>
            <b>{c.keyword}</b> 和「{c.with.join("」「")}」重复了
          </span>
        </div>
      ))}
      <div class="ct-words-foot">
        <span>{isModule ? "输入前缀加空格（符号前缀不用空格），只在这个模块里搜" : "输入关键词回车打开；后面跟内容就带着内容打开"}</span>
        {item.customKeywords && (
          <button
            class="ui-btn is-small q-press"
            onClick={() => void Catalog.resetKeywords(item.id).then(() => onDone("已恢复默认"), (e: Error) => onDone(e.message, true))}
          >
            恢复默认
          </button>
        )}
      </div>
    </div>
  );
}

function HotkeyEditor({
  item,
  platform,
  autoRecord,
  onDone,
}: {
  item: CatalogItem;
  platform: string;
  autoRecord?: boolean;
  onDone: (msg: string, error?: boolean) => void;
}) {
  const [detach, setDetach] = useState(false);
  const [inputMode, setInputMode] = useState<HotkeyInputMode>("selection");
  useEffect(() => {
    void Settings.get().then((v) => {
      setDetach(!!v.config.detachOnHotkey?.[item.id]);
      setInputMode(normalizeHotkeyInputMode(v.config.hotkeyInput?.[item.id]));
    });
  }, [item.id]);
  const save = (accel: string, d: boolean, m: string, okText: string) =>
    void Catalog.setHotkey(item.id, accel, d, m).then(
      (err) => onDone(err ? `快捷键被占用：${err}` : okText, !!err),
      (e: Error) => onDone(e.message, true),
    );
  return (
    <div class="ct-hotkey">
      <Hotkey
        value={item.hotkey ?? ""}
        platform={platform}
        clearable
        autoRecord={autoRecord}
        onChange={(v) => save(v, detach, inputMode, v ? "已设置快捷键" : "已清除快捷键")}
        placeholder="点击后按下快捷键"
      />
      {item.canDetach && (
        <label class="ct-inline">
          以独立窗口打开{" "}
          <Toggle
            checked={detach}
            onChange={(v) => {
              setDetach(v);
              save(item.hotkey ?? "", v, inputMode, "已保存");
            }}
          />
        </label>
      )}
      {supportsHotkeyInput(item.id) && !item.owner && (
        <label class="ct-inline">
          带入
          <select
            class="ui-select"
            aria-label="按快捷键时带入的内容"
            value={inputMode}
            onChange={(e) => {
              const m = normalizeHotkeyInputMode((e.target as HTMLSelectElement).value);
              setInputMode(m);
              save(item.hotkey ?? "", detach, m, "已保存");
            }}
          >
            {hotkeyInputOptions.map((o) => (
              <option key={o.value} value={o.value}>
                {o.label}
              </option>
            ))}
          </select>
        </label>
      )}
    </div>
  );
}
