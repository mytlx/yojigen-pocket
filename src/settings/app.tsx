import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  ArrowLeft,
  ClipboardList,
  Globe,
  Info as InfoIcon,
  Keyboard,
  Languages,
  LayoutGrid,
  ListFilter,
  Network,
  Palette,
  Puzzle,
  ScanText,
  ScrollText,
  Search,
  SlidersHorizontal,
  Sparkles,
  SquareTerminal,
  TextQuote,
  Volume2,
  X,
} from "lucide-preact";
import { onFileDrop } from "mygo-runtime";
import { Extensions, Launcher, Settings, Updater, events, type AppInfo, type Config, type ConfigView } from "../mygo";
import { applyAppearance, applyUserStyles } from "../shared/theme";
import { About } from "./about";
import { AIModelSettings } from "./ai";
import { Appearance } from "./appearance";
import { CatalogSection } from "./catalog";
import { ClipboardSettings } from "./clipboard";
import { ExtensionsSection, queueZips, zipsOf } from "./extensions";
import { General } from "./general";
import { Hotkeys } from "./hotkeys";
import { Logs } from "./logs";
import { OcrSettings } from "./ocr";
import { ProxySettings } from "./proxy";
import { Scripts } from "./scripts";
import { highlightSettingTarget, searchSettings, type SettingSearchEntry } from "./search";
import { Snippets } from "./snippets";
import { Sources } from "./sources";
import { SpeechSettings } from "./speech";
import { TranslateSettings } from "./translate";
import { WebSearch } from "./web";

export interface SectionProps {
  view: ConfigView;
  info: AppInfo;
  config: Config;
  update: (fn: (c: Config) => void) => void;
  arg: string;
  /** 在窗口左下角显示一句提示；出错的提示一直留着，直到下一句。 */
  flash: (text: string, error?: boolean) => void;
  /** 切到另一个分区，arg 是给它的参数（比如要定位的那一项）。 */
  navigate: (section: string, arg?: string) => void;
}

/** 侧栏 4 组扁平直达目录：每一项只管一件事，仅「扩展」内部保留「已安装 | 商店」Tab。 */
const groups = [
  {
    title: "",
    sections: [
      { id: "general", title: "通用", icon: SlidersHorizontal, render: General },
      { id: "appearance", title: "外观", icon: Palette, render: Appearance },
      { id: "hotkeys", title: "快捷键", icon: Keyboard, render: Hotkeys },
    ],
  },
  {
    title: "道具与扩展",
    sections: [
      { id: "catalog", title: "道具库", icon: LayoutGrid, render: CatalogSection },
      { id: "extensions", title: "扩展", icon: Puzzle, render: ExtensionsSection },
    ],
  },
  {
    title: "搜索与自定义",
    sections: [
      { id: "sources", title: "搜索来源", icon: ListFilter, render: Sources },
      { id: "clipboard", title: "剪贴板历史", icon: ClipboardList, render: ClipboardSettings },
      { id: "snippets", title: "文本片段", icon: TextQuote, render: Snippets },
      { id: "web", title: "网页搜索", icon: Globe, render: WebSearch },
      { id: "scripts", title: "脚本命令", icon: SquareTerminal, render: Scripts },
    ],
  },
  {
    title: "服务与诊断",
    sections: [
      { id: "ai", title: "AI 模型", icon: Sparkles, render: AIModelSettings },
      { id: "translate", title: "翻译", icon: Languages, render: TranslateSettings },
      { id: "ocr", title: "文字识别", icon: ScanText, render: OcrSettings },
      { id: "speech", title: "语音朗读", icon: Volume2, render: SpeechSettings },
      { id: "proxy", title: "网络代理", icon: Network, render: ProxySettings },
      { id: "logs", title: "日志", icon: ScrollText, render: Logs },
      { id: "about", title: "关于", icon: InfoIcon, render: About },
    ],
  },
];
const sections = groups.flatMap((g) => g.sections);

/**
 * 兼容旧分区名与深链跳转：
 * - modules → 搜索来源
 * - commands → 带目标 ID 时去快捷键页，否则去脚本命令
 * - custom → 按子参数落到网页搜索 / 文本片段 / 脚本命令
 * - translate:ocr / translate:speech → 独立的文字识别 / 语音朗读分区
 * - about:logs → 独立的日志分区
 * - catalog:sources → 独立的搜索来源分区
 * - sources:clipboard → 独立的剪贴板历史分区
 */
function resolveTarget(section: string, arg: string): [string, string] {
  switch (section) {
    case "modules":
      return arg === "clipboard" ? ["clipboard", ""] : ["sources", arg];
    case "sources":
      return arg === "clipboard" ? ["clipboard", ""] : ["sources", arg];
    case "commands":
      return arg && arg !== "new" ? ["hotkeys", arg] : ["scripts", arg];
    case "custom":
      if (arg === "web") return ["web", ""];
      if (arg === "snippets") return ["snippets", ""];
      return ["scripts", arg === "new" || arg === "scripts:new" ? "new" : ""];
    case "translate":
      if (arg === "ocr") return ["ocr", ""];
      if (arg === "speech") return ["speech", ""];
      return ["translate", arg];
    case "about":
      if (arg === "logs") return ["logs", ""];
      return ["about", arg === "about" ? "" : arg];
    case "catalog":
      if (arg === "sources") return ["sources", ""];
      if (arg === "sources:clipboard") return ["clipboard", ""];
      if (arg.startsWith("sources:")) return ["sources", arg.slice("sources:".length)];
      return ["catalog", arg];
    default:
      return [section, arg];
  }
}

export function App() {
  const params = new URLSearchParams(location.search);
  const [info, setInfo] = useState<AppInfo | null>(null);
  const [view, setView] = useState<ConfigView | null>(null);
  const initial = resolveTarget(params.get("section") || "general", params.get("arg") || "");
  const [section, setSection] = useState(initial[0]);
  const [arg, setArg] = useState(initial[1]);
  const [status, setStatus] = useState<{ text: string; error?: boolean } | null>(null);
  const [updates, setUpdates] = useState(0); // 可以更新的扩展有几个（侧栏「扩展」上的角标）
  const [appUpdateBadge, setAppUpdateBadge] = useState(false); // 主程序有可用更新或已就绪待重启（侧栏「关于」上的角标）
  // 从外面（托盘、搜索框里的命令）再跳一次：哪怕分区和参数都没变，也让它重新定位，比如又切回「商店」。
  const [visit, setVisit] = useState(0);
  const [searchQuery, setSearchQuery] = useState("");
  const [selectedHit, setSelectedHit] = useState(0);
  const [activeHitID, setActiveHitID] = useState("");
  const searchInputRef = useRef<HTMLInputElement>(null);
  const sectionRef = useRef(section);
  sectionRef.current = section;

  const saveTimer = useRef<ReturnType<typeof setTimeout>>();
  const statusTimer = useRef<ReturnType<typeof setTimeout>>();
  const pending = useRef<Config | null>(null);
  const viewRef = useRef<ConfigView | null>(null);
  viewRef.current = view;
  const infoRef = useRef<AppInfo | null>(null);
  infoRef.current = info;

  const flash = useCallback((text: string, error = false) => {
    setStatus({ text, error });
    clearTimeout(statusTimer.current);
    if (!error) statusTimer.current = setTimeout(() => setStatus(null), 1500);
  }, []);

  useEffect(() => {
    void (async () => {
      const [i, v, assets] = await Promise.all([Settings.info(), Settings.get(), Launcher.assets()]);
      setInfo(i);
      setView(v);
      applyAppearance(v, i);
      applyUserStyles(assets);
    })();
    const offs = [
      events.configChanged.on((v) => {
        // 正在编辑还没保存时，不要用外部的值盖掉界面。
        if (pending.current) return;
        setView(v);
        if (infoRef.current) applyAppearance(v, infoRef.current);
      }),
      events.assetsChanged.on(applyUserStyles),
      events.settingsNavigate.on((t) => {
        const [to, toArg] = resolveTarget(t.section, t.arg ?? "");
        setSearchQuery("");
        setActiveHitID("");
        setSection(to);
        setArg(toArg);
        setVisit((n) => n + 1);
      }),
      events.resultsChanged.on(() => void Extensions.updateCount().then(setUpdates)),
      events.updateChanged.on((s) => setAppUpdateBadge(!!s?.hasBadge)),
      // 扩展包拖进设置窗口的任何地方都能装：不在扩展分区时先切过去，由它接着装。
      onFileDrop(({ paths }) => {
        if (sectionRef.current === "extensions") return; // 扩展分区自己处理
        const zips = zipsOf(paths);
        if (!zips.length) return;
        queueZips(zips);
        setSearchQuery("");
        setSection("extensions");
        setArg("");
      }),
    ];
    void Extensions.updateCount().then(setUpdates);
    void Updater.state().then((s) => setAppUpdateBadge(!!s?.hasBadge));
    return () => offs.forEach((off) => off());
  }, []);

  // Ctrl+F / ⌘F 快捷聚焦左上角设置搜索（若当前在道具库/扩展页且焦点已在右侧内容区，则优先聚焦页内搜索框）。
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "f") {
        const inPageSearch = document.querySelector<HTMLInputElement>(".st-main .ct-search input");
        const focusInMain = document.activeElement && document.querySelector(".st-main")?.contains(document.activeElement);
        if (inPageSearch && focusInMain) {
          e.preventDefault();
          inPageSearch.focus();
          inPageSearch.select();
          return;
        }
        if (searchInputRef.current) {
          e.preventDefault();
          searchInputRef.current.focus();
          searchInputRef.current.select();
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  /** 改动立刻反映在界面上，停手 300 ms 后保存。不需要保存按钮。 */
  const update = useCallback(
    (fn: (c: Config) => void) => {
      const current = pending.current ?? viewRef.current?.config;
      if (!current) return;
      const next: Config = structuredClone(current);
      fn(next);
      pending.current = next;
      setView((v) => {
        if (!v) return v;
        const merged = { ...v, config: next };
        if (infoRef.current) applyAppearance(merged, infoRef.current);
        return merged;
      });
      clearTimeout(saveTimer.current);
      saveTimer.current = setTimeout(async () => {
        const toSave = pending.current;
        if (!toSave) return;
        try {
          const saved = await Settings.save(toSave);
          if (pending.current === toSave) {
            pending.current = null;
            setView(saved);
          }
          const errors = Object.values(saved.hotkeyErrors ?? {});
          flash(errors.length ? errors[0]! : "已保存", errors.length > 0);
        } catch (err) {
          pending.current = null;
          flash(err instanceof Error ? err.message : String(err), true);
        }
      }, 300);
    },
    [flash],
  );

  const searchHits = useMemo(
    () => (info ? searchSettings(searchQuery, info.platform) : []),
    [searchQuery, info?.platform],
  );

  const jumpToHit = useCallback((hit: SettingSearchEntry) => {
    const [s2, a2] = resolveTarget(hit.section, hit.arg ?? "");
    setActiveHitID(hit.id);
    setSection(s2);
    setArg(a2);
    setVisit((n) => n + 1);
    highlightSettingTarget(hit.focusText, hit.selector);
  }, []);

  const clearSearch = useCallback(() => {
    setSearchQuery("");
    setSelectedHit(0);
    setActiveHitID("");
  }, []);

  const nav = useRef<HTMLElement>(null);
  const cursor = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (searchQuery.trim()) return;
    const btn = nav.current?.querySelector<HTMLElement>(".st-nav.is-active");
    if (btn && cursor.current) {
      cursor.current.style.transform = `translateY(${btn.offsetTop}px)`;
      cursor.current.style.height = `${btn.offsetHeight}px`;
    }
  }, [section, info, view === null, searchQuery]);

  const navigate = useCallback((to: string, toArg = "") => {
    const [s2, a2] = resolveTarget(to, toArg);
    setSearchQuery("");
    setActiveHitID("");
    setSection(s2);
    setArg(a2);
    setVisit((n) => n + 1);
  }, []);

  if (!info || !view) return <div class="st-loading" />;
  const active = sections.find((s) => s.id === section) ?? sections[0]!;
  const Body = active.render;
  const isSearching = searchQuery.trim().length > 0;

  return (
    <div class="st-window">
      <aside class="st-sidebar">
        <div class="st-titlebar" style={{ "--app-region": "drag" } as never} />
        <div class="st-sidebar-search-wrap">
          <label class="st-sidebar-search">
            <Search size={13.5} />
            <input
              ref={searchInputRef}
              placeholder="搜索设置…"
              value={searchQuery}
              spellcheck={false}
              autocomplete="off"
              onInput={(e) => {
                setSearchQuery((e.target as HTMLInputElement).value);
                setSelectedHit(0);
              }}
              onKeyDown={(e) => {
                if (e.isComposing) return;
                if (e.key === "Escape") {
                  e.preventDefault();
                  clearSearch();
                  searchInputRef.current?.blur();
                } else if (e.key === "ArrowDown" && searchHits.length > 0) {
                  e.preventDefault();
                  const next = (selectedHit + 1) % searchHits.length;
                  setSelectedHit(next);
                  jumpToHit(searchHits[next]!);
                } else if (e.key === "ArrowUp" && searchHits.length > 0) {
                  e.preventDefault();
                  const next = (selectedHit - 1 + searchHits.length) % searchHits.length;
                  setSelectedHit(next);
                  jumpToHit(searchHits[next]!);
                } else if (e.key === "Enter" && searchHits[selectedHit]) {
                  e.preventDefault();
                  jumpToHit(searchHits[selectedHit]!);
                }
              }}
            />
            {isSearching && (
              <button type="button" class="st-sidebar-search-clear" aria-label="清空设置搜索" onClick={clearSearch}>
                <X size={13} />
              </button>
            )}
          </label>
        </div>

        {isSearching ? (
          <div class="st-search-list" role="listbox" aria-label="设置搜索结果">
            <button type="button" class="st-search-back" onClick={clearSearch}>
              <ArrowLeft size={12.5} /> 返回全部目录
            </button>
            {searchHits.length === 0 ? (
              <div class="st-search-empty">没有匹配的设置项</div>
            ) : (
              searchHits.map((hit, idx) => (
                <button
                  key={hit.id}
                  type="button"
                  role="option"
                  aria-selected={idx === selectedHit}
                  class={`st-search-hit-item${idx === selectedHit || activeHitID === hit.id ? " is-active" : ""}`}
                  onClick={() => {
                    setSelectedHit(idx);
                    jumpToHit(hit);
                  }}
                >
                  <span class="st-search-hit-title">{hit.title}</span>
                  <span class="st-search-hit-sec">{hit.sectionTitle}</span>
                </button>
              ))
            )}
          </div>
        ) : (
          <nav ref={nav} class="st-nav-list">
            <div class="st-nav-cursor" ref={cursor} />
            {groups.map((g) => [
              g.title && <div class="st-nav-group" key={`g:${g.title}`}>{g.title}</div>,
              ...g.sections.map((s) => (
                <button
                  key={s.id}
                  class={`st-nav${s.id === active.id ? " is-active" : ""}`}
                  onClick={() => {
                    setSection(s.id);
                    setArg("");
                  }}
                >
                  <s.icon size={15.5} strokeWidth={1.9} />
                  <span>{s.title}</span>
                  {s.id === "extensions" && updates > 0 && (
                    <em class="st-nav-badge" title={`${updates} 个扩展可以更新`}>{updates}</em>
                  )}
                  {s.id === "about" && appUpdateBadge && (
                    <em class="st-nav-badge" title="有新版本可用">新</em>
                  )}
                </button>
              )),
            ])}
          </nav>
        )}
        <div class={`st-status${status?.error ? " is-error" : ""}`} key={status?.text ?? ""}>{status?.text}</div>
      </aside>
      <main class="st-main">
        <div class="st-main-titlebar" style={{ "--app-region": "drag" } as never}>
          <h1>{active.title}</h1>
        </div>
        <div class="st-content" key={`${active.id}#${visit}`}>
          {view.loadError && <div class="st-banner">配置文件有误，正在使用上一份有效配置：{view.loadError}</div>}
          <Body view={view} info={info} config={view.config} update={update} arg={arg} flash={flash} navigate={navigate} />
        </div>
      </main>
    </div>
  );
}
