import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { ScrollText, Blocks, Globe, Info as InfoIcon, Keyboard, Languages, LayoutGrid, Palette, Puzzle, SlidersHorizontal, TextQuote, Volume2 } from "lucide-preact";
import { onFileDrop } from "mygo-runtime";
import { Extensions, Settings, events, type AppInfo, type Config, type ConfigView } from "../mygo";
import { applyAppearance, applyUserStyles } from "../shared/theme";
import { Launcher } from "../mygo";
import { General } from "./general";
import { Appearance } from "./appearance";
import { Modules } from "./modules";
import { Commands } from "./commands";
import { WebSearch } from "./web";
import { Snippets } from "./snippets";
import { Logs } from "./logs";
import { About } from "./about";
import { TranslateSettings } from "./translate";
import { SpeechSettings } from "./speech";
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

const sections = [
  { id: "general", title: "通用", icon: SlidersHorizontal, render: General },
  { id: "appearance", title: "外观", icon: Palette, render: Appearance },
  { id: "modules", title: "功能模块", icon: Blocks, render: Modules },
  { id: "commands", title: "指令与插件", icon: Keyboard, render: Commands },
  { id: "catalog", title: "道具库", icon: LayoutGrid, render: CatalogSection },
  { id: "extensions", title: "扩展", icon: Puzzle, render: ExtensionsSection },
  { id: "translate", title: "翻译与识别", icon: Languages, render: TranslateSettings },
  { id: "speech", title: "发音", icon: Volume2, render: SpeechSettings },
  { id: "web", title: "网页搜索", icon: Globe, render: WebSearch },
  { id: "snippets", title: "文本片段", icon: TextQuote, render: Snippets },
  { id: "logs", title: "日志", icon: ScrollText, render: Logs },
  { id: "about", title: "关于", icon: InfoIcon, render: About },
] as const;

export function App() {
  const params = new URLSearchParams(location.search);
  const [info, setInfo] = useState<AppInfo | null>(null);
  const [view, setView] = useState<ConfigView | null>(null);
  const [section, setSection] = useState(params.get("section") || "general");
  const [arg, setArg] = useState(params.get("arg") || "");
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
        setSection(t.section);
        setArg(t.arg ?? "");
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
    setSection(to);
    setArg(toArg);
  }, []);

  if (!info || !view) return <div class="st-loading" />;
  const active = sections.find((s) => s.id === section) ?? sections[0];
  const Body = active.render;

  return (
    <div class="st-window">
      <aside class="st-sidebar">
        <div class="st-titlebar" style={{ "--app-region": "drag" } as never} />
        <nav ref={nav} class="st-nav-list">
          <div class="st-nav-cursor" ref={cursor} />
          {sections.map((s) => (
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
          ))}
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
