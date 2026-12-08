import { render } from "preact";
import { useCallback, useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { PocketContext } from "../../sdk/pocket";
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

interface StoredPrefs {
  dialect: Dialect;
  inOptions: Omit<InBuilderOptions, "dialect">;
  tableOptions: Omit<TableSqlOptions, "dialect">;
}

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
  const [tab, setTab] = useState<MainTab>("in");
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

  const ctx = useMemo(() => makeCtx(hostCtx), [hostCtx]);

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
        });
      }
      setPrefsLoaded(true);
    });

    void storage.get<SqlFavorite[]>(FAVORITES_KEY).then((savedFavs) => {
      if (Array.isArray(savedFavs)) {
        setFavorites(savedFavs);
        setSelectedFavId(savedFavs[0]?.id ?? "");
      } else {
        void storage.set(FAVORITES_KEY, DEFAULT_FAVORITES);
      }
    });
  }, []);

  // 偏好变化后防抖写入 pocket.storage
  useEffect(() => {
    if (!prefsLoaded) return;
    clearTimeout(prefsSaveTimer.current);
    prefsSaveTimer.current = setTimeout(() => {
      void storage.set(PREFS_KEY, prefs);
    }, 150);
    return () => clearTimeout(prefsSaveTimer.current);
  }, [prefs, prefsLoaded]);

  // 响应宿主打开或再次带入文字
  useEffect(() => {
    return onHostEnter((c) => {
      setHostCtx({ ...c });
      const argTab = c.args?.tab as MainTab | undefined;
      if (argTab && ["in", "settable", "logddl", "favorites", "cheatsheet"].includes(argTab)) {
        setTab(argTab);
      }
      if (c.input && c.input.trim()) {
        const route = detectIncomingRoute(c.input);
        if (!argTab) setTab(route.tab);
        if (route.tab === "logddl" && route.logSub) {
          setIncomingLogDdl({ sub: route.logSub, text: c.input });
        } else if (route.tab === "settable" && route.isTable) {
          setIncomingTable(c.input);
        } else {
          setInText(c.input);
        }
      }
    });
  }, []);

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
    void storage.set(FAVORITES_KEY, next);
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
        class="sq-shell"
        onContextMenu={(e) => {
          // 全局拦截浏览器默认网页右键菜单，各子面板按区域展示定制菜单
          e.preventDefault();
        }}
      >
        <header class="sq-header">
          <Seg<MainTab>
            value={tab}
            onChange={setTab}
            options={[
              { value: "in", label: "IN 拼接" },
              { value: "settable", label: "集合 & 多列" },
              { value: "logddl", label: "日志 & DDL" },
              { value: "favorites", label: "变量收藏夹" },
              { value: "cheatsheet", label: "语法速查" },
            ]}
          />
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
      </div>
    </ContextMenuProvider>
  );
}

render(<App />, document.getElementById("app")!);
