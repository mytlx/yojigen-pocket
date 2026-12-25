import { render } from "preact";
import { FileUp } from "lucide-preact";
import { useCallback, useEffect, useMemo, useRef, useState } from "preact/hooks";
import { pocket, type PocketContext, type SearchDoc } from "../../sdk/pocket";
import "../../../src/shared/tokens.css";
import "../../../src/shared/motion.css";
import "../../../src/shared/controls.css";
import "../../../src/features/features.css";
import "./style.css";

import { Seg } from "../../../src/features/ui";
import { installTooltips } from "../../../src/shared/tooltip";
import { installZoom } from "../../../src/shared/zoom";
import { ContextMenuProvider } from "./components/ContextMenu";
import { DIALECTS, QUOTE_OPTIONS, type Dialect, type QuoteStrategy } from "./core/dialect";
import { DEFAULT_IN_OPTIONS, type InBuilderOptions } from "./core/inBuilder";
import { DEFAULT_TABLE_OPTIONS, type TableSqlOptions } from "./core/setAndTable";
import {
  createFavoriteId,
  DEFAULT_FAVORITES,
  extractSqlVariables,
  type SqlFavorite,
} from "./core/favorites";
import { makeCtx, onHostEnter, storage } from "./host";
import { InBuilderPanel } from "./panels/InBuilderPanel";
import { SetAndTablePanel } from "./panels/SetAndTablePanel";
import { LogAndDdlPanel, type LogDdlSubTab } from "./panels/LogAndDdlPanel";
import { FavoritesPanel } from "./panels/FavoritesPanel";
import { CheatSheetPanel } from "./panels/CheatSheetPanel";

installTooltips();
installZoom();

type MainTab = "in" | "settable" | "logddl" | "favorites" | "cheatsheet";

const TABS: { value: MainTab; label: string }[] = [
  { value: "in", label: "IN 拼接" },
  { value: "settable", label: "集合 & 多列" },
  { value: "logddl", label: "日志 & DDL" },
  { value: "favorites", label: "变量收藏夹" },
  { value: "cheatsheet", label: "语法速查" },
];
const TAB_VALUES = TABS.map((t) => t.value);

interface StoredPrefs {
  dialect: Dialect;
  inOptions: Omit<InBuilderOptions, "dialect">;
  tableOptions: Omit<TableSqlOptions, "dialect">;
  /** 上次停留的页签：没有带入内容时，再打开回到这里 */
  tab?: MainTab;
}

/** 能当文本读进来的文件（拖进窗口时）。 */
const TEXT_FILE = /\.(sql|txt|log|csv|tsv|xml|json|md|ddl|out)$/i;
const MAX_DROP_BYTES = 8 << 20;

const PREFS_KEY = "sql.prefs.v1";
const FAVORITES_KEY = "sql.favorites.v1";

const VALID_QUOTES = new Set<string>(QUOTE_OPTIONS.map((q) => q.value));

const DEFAULT_PREFS: StoredPrefs = (() => {
  const { dialect: _d1, ...inRest } = DEFAULT_IN_OPTIONS;
  const { dialect: _d2, ...tblRest } = DEFAULT_TABLE_OPTIONS;
  return {
    dialect: "mysql",
    inOptions: inRest,
    tableOptions: tblRest,
  };
})();

function detectIncomingRoute(raw: string): {
  tab: MainTab;
  logSub?: LogDdlSubTab;
  isTable?: boolean;
} {
  const s = raw.trim();
  if (!s) return { tab: "in" };
  if (/(?:Preparing|SQL)\s*[:：]/i.test(s) && /(?:Parameters|Params|Binding)\s*[:：]/i.test(s)) {
    return { tab: "logddl", logSub: "log" };
  }
  if (/\bCREATE\s+(?:GLOBAL\s+TEMPORARY\s+|TEMPORARY\s+|TEMP\s+|UNLOGGED\s+)?TABLE\b/i.test(s)) {
    return { tab: "logddl", logSub: "ddl" };
  }
  if (
    /<!\[CDATA\[|&lt;|&gt;/i.test(s) ||
    /^\s*(?:SELECT|INSERT|UPDATE|DELETE|WITH|MERGE|ALTER|EXPLAIN)\b[\s\S]{12,}/i.test(s)
  ) {
    return { tab: "logddl", logSub: "format" };
  }
  const lines = s.split(/\r?\n/).filter((l) => l.trim());
  if (lines.length >= 2 && lines.slice(0, 2).every((l) => l.includes("\t"))) {
    return { tab: "settable", isTable: true };
  }
  return { tab: "in" };
}

function App() {
  const [hostCtx, setHostCtx] = useState<PocketContext | null>(null);
  const [tab, setTabState] = useState<MainTab>("in");
  // 切页签的方向：往右切从右边滑进来，往左切从左边滑进来。
  const [dir, setDir] = useState(0);
  const tabRef = useRef<MainTab>("in");
  const setTab = useCallback((next: MainTab) => {
    const from = TAB_VALUES.indexOf(tabRef.current);
    const to = TAB_VALUES.indexOf(next);
    if (next === tabRef.current) return;
    setDir(Math.sign(to - from));
    tabRef.current = next;
    setTabState(next);
  }, []);
  // 宿主带了内容或指定了页签时，不再用上次记住的页签覆盖。
  const routedByHost = useRef(false);
  const [dragging, setDragging] = useState(false);
  const dragDepth = useRef(0);
  const shellRef = useRef<HTMLDivElement>(null);
  const [prefs, setPrefs] = useState<StoredPrefs>(DEFAULT_PREFS);
  const [prefsLoaded, setPrefsLoaded] = useState(false);

  const [inText, setInText] = useState("");
  const [incomingTable, setIncomingTable] = useState<string | undefined>(undefined);
  const [incomingLogDdl, setIncomingLogDdl] = useState<{
    sub: LogDdlSubTab;
    text: string;
  } | null>(null);

  const [favorites, setFavorites] = useState<SqlFavorite[]>(DEFAULT_FAVORITES);
  const [selectedFavId, setSelectedFavId] = useState<string>(DEFAULT_FAVORITES[0]?.id ?? "");
  const prefsSaveTimer = useRef<ReturnType<typeof setTimeout>>();
  const favSaveTimer = useRef<ReturnType<typeof setTimeout>>();
  const pendingFavs = useRef<SqlFavorite[] | null>(null);
  const lastSearchSync = useRef("");

  const syncFavoriteSearch = useCallback((list: SqlFavorite[]) => {
    if (!pocket.search) return;
    const docs: SearchDoc[] = list.map((f) => {
      const subParts = [f.category, f.dialect !== "all" ? f.dialect.toUpperCase() : "", ...f.tags].filter(Boolean);
      return {
        id: f.id,
        title: f.title,
        subtitle: subParts.join(" · "),
        keywords: [f.category, f.dialect, ...f.tags].filter(Boolean),
        body: f.sql,
        icon: "svg:database",
        tool: "sql-toolkit",
        args: { tab: "favorites", favorite: f.id },
        preview: { type: "code", text: f.sql },
        actions: [
          { type: "openTool", title: "在 SQL 助手中打开", tool: "sql-toolkit", args: { tab: "favorites", favorite: f.id } },
          { type: "copy", title: "复制 SQL", text: f.sql },
        ],
        updatedAt: f.updatedAt || 0,
      };
    });
    const sig = JSON.stringify(docs);
    if (sig === lastSearchSync.current) return;
    lastSearchSync.current = sig;
    void pocket.search.replace("favorites", docs).catch(() => {
      lastSearchSync.current = "";
    });
  }, []);

  const ctx = useMemo(() => makeCtx(hostCtx), [hostCtx]);
  const mod = ctx.platform === "darwin" ? "⌘" : "Ctrl+";

  // 初次加载持久化的用户偏好（含常驻字段名、业务表名、引号策略等）与 SQL 收藏夹
  useEffect(() => {
    void storage.get<StoredPrefs>(PREFS_KEY).then((saved) => {
      if (saved && typeof saved === "object") {
        const mergedIn = { ...DEFAULT_PREFS.inOptions, ...(saved.inOptions ?? {}) };
        if (!VALID_QUOTES.has(mergedIn.quote)) {
          mergedIn.quote = DEFAULT_PREFS.inOptions.quote;
        }
        setPrefs({
          dialect: saved.dialect ?? DEFAULT_PREFS.dialect,
          inOptions: mergedIn,
          tableOptions: { ...DEFAULT_PREFS.tableOptions, ...(saved.tableOptions ?? {}) },
          tab: saved.tab,
        });
        if (saved.tab && TAB_VALUES.includes(saved.tab) && !routedByHost.current) {
          tabRef.current = saved.tab;
          setTabState(saved.tab);
        }
      }
      setPrefsLoaded(true);
    });

    void storage.get<SqlFavorite[]>(FAVORITES_KEY).then((savedFavs) => {
      if (Array.isArray(savedFavs)) {
        setFavorites(savedFavs);
        setSelectedFavId(savedFavs[0]?.id ?? "");
        syncFavoriteSearch(savedFavs);
      } else {
        syncFavoriteSearch(DEFAULT_FAVORITES);
      }
    });
  }, [syncFavoriteSearch]);

  useEffect(() => {
    const t = setTimeout(() => syncFavoriteSearch(favorites), 300);
    return () => clearTimeout(t);
  }, [favorites, syncFavoriteSearch]);

  // 偏好变化后防抖写入 pocket.storage
  useEffect(() => {
    if (!prefsLoaded) return;
    clearTimeout(prefsSaveTimer.current);
    prefsSaveTimer.current = setTimeout(() => {
      void storage.set(PREFS_KEY, prefs);
    }, 150);
    return () => clearTimeout(prefsSaveTimer.current);
  }, [prefs, prefsLoaded]);

  /** 把带进来的文字（宿主带入、拖进来的文件或文字）按内容送到合适的页签。返回去了哪个页签。 */
  const routeIncoming = useCallback(
    (input: string, forceTab?: MainTab) => {
      const route = detectIncomingRoute(input);
      setTab(forceTab ?? route.tab);
      if (route.tab === "logddl" && route.logSub) {
        setIncomingLogDdl({ sub: route.logSub, text: input });
      } else if (route.tab === "settable" && route.isTable) {
        setIncomingTable(input);
      } else {
        setInText(input);
      }
      return forceTab ?? route.tab;
    },
    [setTab],
  );

  // 响应宿主打开或再次带入文字
  useEffect(() => {
    return onHostEnter((c) => {
      setHostCtx({ ...c });
      const argTab = c.args?.tab as MainTab | undefined;
      const validArg = argTab && TAB_VALUES.includes(argTab) ? argTab : undefined;
      if (validArg) {
        routedByHost.current = true;
        setTab(validArg);
      }
      if (c.args?.favorite) {
        routedByHost.current = true;
        setTab("favorites");
        setSelectedFavId(c.args.favorite);
      }
      if (c.input && c.input.trim()) {
        routedByHost.current = true;
        routeIncoming(c.input, validArg);
      }
    });
  }, [routeIncoming, setTab]);

  // 快捷键：⌘/Ctrl+1…5 切页签；⌘/Ctrl+Enter 复制当前页签的结果。
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey) || e.altKey) return;
      if (/^Digit[1-5]$/.test(e.code) && !e.shiftKey) {
        e.preventDefault();
        setTab(TAB_VALUES[Number(e.code.slice(5)) - 1]!);
        return;
      }
      if (e.key === "Enter" && !e.shiftKey) {
        const out = [...document.querySelectorAll<HTMLElement>(".sq-panel .sq-code")].find(
          (el) => el.offsetParent !== null && !el.querySelector(".fx-hint") && el.textContent?.trim(),
        );
        if (!out) return;
        e.preventDefault();
        void ctx.copy(out.textContent ?? "", "已复制结果");
        out.classList.remove("is-copied");
        void out.offsetWidth;
        out.classList.add("is-copied");
      }
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [ctx, setTab]);

  // 卸载前冲刷尚未落盘的收藏夹修改，避免丢失最后一次输入。
  useEffect(() => {
    const flush = () => {
      if (pendingFavs.current) {
        clearTimeout(favSaveTimer.current);
        const data = pendingFavs.current;
        pendingFavs.current = null;
        void storage.set(FAVORITES_KEY, data);
      }
    };
    window.addEventListener("pagehide", flush);
    return () => {
      window.removeEventListener("pagehide", flush);
      flush();
    };
  }, []);

  // 拖进来的文件（.sql / .txt / .log / .csv …）或文字，按内容送到对应页签。
  const dropHandlers = {
    onDragEnter: (e: DragEvent) => {
      if (!e.dataTransfer?.types.some((t) => t === "Files" || t === "text/plain")) return;
      e.preventDefault();
      dragDepth.current++;
      setDragging(true);
    },
    onDragOver: (e: DragEvent) => {
      if (!dragging) return;
      e.preventDefault();
      if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
    },
    onDragLeave: () => {
      dragDepth.current = Math.max(0, dragDepth.current - 1);
      if (dragDepth.current === 0) setDragging(false);
    },
    onDrop: (e: DragEvent) => {
      if (!dragging) return;
      e.preventDefault();
      dragDepth.current = 0;
      setDragging(false);
      const file = e.dataTransfer?.files?.[0];
      const plain = e.dataTransfer?.getData("text/plain") ?? "";
      if (file) {
        if (!TEXT_FILE.test(file.name) && file.type && !file.type.startsWith("text/")) {
          ctx.toast(`「${file.name}」不是文本文件`, true);
          return;
        }
        if (file.size > MAX_DROP_BYTES) {
          ctx.toast(`「${file.name}」超过 8 MB，太大了`, true);
          return;
        }
        void file.text().then((text) => {
          if (!text.trim()) {
            ctx.toast(`「${file.name}」是空的`, true);
            return;
          }
          const to = routeIncoming(text);
          ctx.toast(`已导入「${file.name}」（${text.split(/\r?\n/).length} 行）→ ${TABS.find((t) => t.value === to)?.label}`);
        });
      } else if (plain.trim()) {
        const to = routeIncoming(plain);
        ctx.toast(`已带入拖进来的文字 → ${TABS.find((t) => t.value === to)?.label}`);
      }
    },
  };

  useEffect(() => {
    setPrefs((p) => (p.tab === tab ? p : { ...p, tab }));
  }, [tab]);

  const setDialect = useCallback((dialect: Dialect) => {
    setPrefs((p) => ({ ...p, dialect }));
  }, []);

  const updateInOptions = useCallback(
    (patch: Partial<Omit<InBuilderOptions, "dialect">>) => {
      setPrefs((p) => ({ ...p, inOptions: { ...p.inOptions, ...patch } }));
    },
    [],
  );

  const updateTableOptions = useCallback(
    (patch: Partial<Omit<TableSqlOptions, "dialect">>) => {
      setPrefs((p) => ({ ...p, tableOptions: { ...p.tableOptions, ...patch } }));
    },
    [],
  );

  const setQuoteStrategy = useCallback((quote: QuoteStrategy) => {
    setPrefs((p) => ({ ...p, inOptions: { ...p.inOptions, quote } }));
  }, []);

  const saveFavorites = useCallback((next: SqlFavorite[]) => {
    setFavorites(next);
    pendingFavs.current = next;
    clearTimeout(favSaveTimer.current);
    favSaveTimer.current = setTimeout(() => {
      const data = pendingFavs.current;
      pendingFavs.current = null;
      if (data) void storage.set(FAVORITES_KEY, data);
    }, 300);
  }, []);

  const quickAddToFavorites = useCallback(
    (title: string, sql: string, favDialect: Dialect | "all" = prefs.dialect) => {
      const id = createFavoriteId();
      const vars = extractSqlVariables(sql);
      const values: Record<string, string> = {};
      for (const v of vars) {
        if (v.defaultValue) values[v.name] = v.defaultValue;
      }
      const item: SqlFavorite = {
        id,
        title,
        category: "快捷收藏",
        tags: [],
        dialect: favDialect,
        sql,
        values,
        pinned: false,
        updatedAt: Date.now(),
      };
      const next = [item, ...favorites];
      saveFavorites(next);
      setSelectedFavId(id);
      setTab("favorites");
      ctx.toast(`已存入收藏夹「${title}」`);
    },
    [favorites, prefs.dialect, saveFavorites, ctx],
  );

  return (
    <ContextMenuProvider>
      <div
        ref={shellRef}
        class={`sq-shell${dragging ? " is-dragging" : ""}`}
        style={{ "--sq-dir": String(dir) }}
        onContextMenu={(e) => {
          // 全局拦截浏览器默认网页右键菜单，各子面板按区域展示定制菜单
          e.preventDefault();
        }}
        {...dropHandlers}
      >
        <header class="sq-header">
          <span
            class="sq-tabs"
            title={`${mod}1…5 切换页签，${mod}Enter 复制当前结果；也可以把 .sql / .txt / .log 文件拖进来`}
          >
            <Seg<MainTab> value={tab} onChange={setTab} options={TABS} />
          </span>
          <span class="fx-spacer" />
          <div class="sq-dialect-bar">
            <span class="sq-dialect-tag">方言</span>
            <Seg<Dialect>
              value={prefs.dialect}
              onChange={setDialect}
              options={DIALECTS.map((d) => ({ value: d.value, label: d.short }))}
            />
          </div>
        </header>

        {tab === "in" && (
          <InBuilderPanel
            text={inText}
            setText={setInText}
            dialect={prefs.dialect}
            options={prefs.inOptions}
            updateOptions={updateInOptions}
            onSaveFavorite={(title, sql) => quickAddToFavorites(title, sql, prefs.dialect)}
            ctx={ctx}
          />
        )}

        {tab === "settable" && (
          <SetAndTablePanel
            dialect={prefs.dialect}
            quote={prefs.inOptions.quote}
            onChangeQuote={setQuoteStrategy}
            tableOptions={prefs.tableOptions}
            updateTableOptions={updateTableOptions}
            initialTableText={incomingTable}
            onSendToInBuilder={(itemsText) => {
              setInText(itemsText);
              setTab("in");
              ctx.toast("已将比对结果带入 IN 拼接器");
            }}
            onSaveFavorite={(title, sql) => quickAddToFavorites(title, sql, prefs.dialect)}
            ctx={ctx}
          />
        )}

        {tab === "logddl" && (
          <LogAndDdlPanel
            dialect={prefs.dialect}
            initialSubTab={incomingLogDdl?.sub}
            initialText={incomingLogDdl?.text}
            onSaveFavorite={(title, sql) => quickAddToFavorites(title, sql, prefs.dialect)}
            ctx={ctx}
          />
        )}

        {tab === "favorites" && (
          <FavoritesPanel
            favorites={favorites}
            onSaveList={saveFavorites}
            selectedId={selectedFavId}
            onSelectId={setSelectedFavId}
            globalDialect={prefs.dialect}
            ctx={ctx}
          />
        )}

        {tab === "cheatsheet" && (
          <CheatSheetPanel
            dialect={prefs.dialect}
            onSaveFavorite={(title, sql, d) => quickAddToFavorites(title, sql, d)}
            ctx={ctx}
          />
        )}

        <div class="sq-drop" aria-hidden={!dragging}>
          <div class="sq-drop-card">
            <FileUp size={26} strokeWidth={1.7} />
            <b>松开导入</b>
            <span>.sql / .txt / .log / .csv 等文本文件，或拖进来的文字；按内容自动送到对应页签</span>
          </div>
        </div>
      </div>
    </ContextMenuProvider>
  );
}

render(<App />, document.getElementById("app")!);
