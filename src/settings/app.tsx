import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { ScrollText, Globe, Info as InfoIcon, Keyboard, Languages, LayoutGrid, ListFilter, Palette, Puzzle, SlidersHorizontal, SquareTerminal, TextQuote } from "lucide-preact";
import { onFileDrop } from "mygo-runtime";
import { Extensions, Settings, events, type AppInfo, type Config, type ConfigView } from "../mygo";
import { applyAppearance, applyUserStyles } from "../shared/theme";
import { Launcher } from "../mygo";
import { General } from "./general";
import { Appearance } from "./appearance";
import { Hotkeys } from "./hotkeys";
import { Sources } from "./sources";
import { Scripts } from "./scripts";
import { WebSearch } from "./web";
import { Snippets } from "./snippets";
import { Logs } from "./logs";
import { About } from "./about";
import { TranslateSettings } from "./translate";
import { CatalogSection } from "./catalog";
import { ExtensionsSection, queueZips, zipsOf } from "./extensions";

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

/** 侧栏按用途分成四组；第一组不写组名。 */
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
      { id: "web", title: "网页搜索", icon: Globe, render: WebSearch },
      { id: "snippets", title: "文本片段", icon: TextQuote, render: Snippets },
      { id: "scripts", title: "脚本命令", icon: SquareTerminal, render: Scripts },
    ],
  },
  {
    title: "服务与诊断",
    sections: [
      { id: "translate", title: "翻译与识别", icon: Languages, render: TranslateSettings },
      { id: "logs", title: "日志", icon: ScrollText, render: Logs },
      { id: "about", title: "关于", icon: InfoIcon, render: About },
    ],
  },
];
const sections = groups.flatMap((g) => g.sections);

/**
 * 旧的分区名：托盘、功能页、老版本的扩展可能还按这些名字跳过来。
 * 「指令与插件」拆成了「快捷键」和「脚本命令」：带着某一项的 ID 跳过来是要给它设快捷键。
 */
function resolveTarget(section: string, arg: string): [string, string] {
  switch (section) {
    case "modules":
      return ["sources", arg];
    case "speech":
      return ["translate", "speech"];
    case "commands":
      return arg && arg !== "new" ? ["hotkeys", arg] : ["scripts", arg];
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
  // 从外面（托盘、搜索框里的命令）再跳一次：哪怕分区和参数都没变，也让它重新定位，比如又切回「商店」。
  const [visit, setVisit] = useState(0);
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
        setSection(to);
        setArg(toArg);
        setVisit((n) => n + 1);
      }),
      events.resultsChanged.on(() => void Extensions.updateCount().then(setUpdates)),
      // 扩展包拖进设置窗口的任何地方都能装：不在扩展分区时先切过去，由它接着装。
      onFileDrop(({ paths }) => {
        if (sectionRef.current === "extensions") return; // 扩展分区自己处理
        const zips = zipsOf(paths);
        if (!zips.length) return;
        queueZips(zips);
        setSection("extensions");
        setArg("");
      }),
    ];
    void Extensions.updateCount().then(setUpdates);
    return () => offs.forEach((off) => off());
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

  const nav = useRef<HTMLElement>(null);
  const cursor = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const btn = nav.current?.querySelector<HTMLElement>(".st-nav.is-active");
    if (btn && cursor.current) {
      cursor.current.style.transform = `translateY(${btn.offsetTop}px)`;
      cursor.current.style.height = `${btn.offsetHeight}px`;
    }
  }, [section, info, view === null]);

  const navigate = useCallback((to: string, toArg = "") => {
    const [s2, a2] = resolveTarget(to, toArg);
    setSection(s2);
    setArg(a2);
  }, []);

  if (!info || !view) return <div class="st-loading" />;
  const active = sections.find((s) => s.id === section) ?? sections[0]!;
  const Body = active.render;

  return (
    <div class="st-window">
      <aside class="st-sidebar">
        <div class="st-titlebar" style={{ "--app-region": "drag" } as never} />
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
                <s.icon size={16} strokeWidth={1.9} />
                <span>{s.title}</span>
                {s.id === "extensions" && updates > 0 && (
                  <em class="st-nav-badge" title={`${updates} 个扩展可以更新`}>{updates}</em>
                )}
              </button>
            )),
          ])}
        </nav>
        <div class={`st-status${status?.error ? " is-error" : ""}`} key={status?.text ?? ""}>{status?.text}</div>
      </aside>
      <main class="st-main">
        <div class="st-main-titlebar" style={{ "--app-region": "drag" } as never}>
          <h1>{active.title}</h1>
        </div>
        <div class={active.id === "logs" ? "st-content st-log-content" : "st-content"} key={`${active.id}#${visit}`}>
          {view.loadError && <div class="st-banner">配置文件有误，正在使用上一份有效配置：{view.loadError}</div>}
          <Body view={view} info={info} config={view.config} update={update} arg={arg} flash={flash} navigate={navigate} />
        </div>
      </main>
    </div>
  );
}
