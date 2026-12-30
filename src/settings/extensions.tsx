import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { onFileDrop } from "mygo-runtime";
import { ArrowUpCircle, Check, ChevronDown, ChevronUp, Download, ExternalLink, FilePlus2, FolderOpen, PackagePlus, PictureInPicture2, RefreshCw, Search, SlidersHorizontal, Tag, Trash2, TriangleAlert, X } from "lucide-preact";
import {
  Catalog,
  Extensions,
  events,
  type BatchInstallResult,
  type Permissions,
  type PluginInfo,
  type StoreExtension,
  type StoreResult,
} from "../mygo";
import { HelpTip } from "../shared/helptip";
import { Icon } from "../shared/icons";
import { formatLocalTime } from "../shared/time";
import { Toggle } from "../features/ui";
import type { SectionProps } from "./app";

/** 在设置的别的分区里拖进来的扩展包：先切到扩展分区，由它接着装。 */
let pendingZips: string[] = [];

/** 从拖进窗口的文件里挑出扩展包（.zip）。 */
export function zipsOf(paths: string[] | undefined): string[] {
  return Array.from(new Set((paths ?? []).filter((p) => p.toLowerCase().endsWith(".zip"))));
}

/** 设置窗口的别的分区收到拖入的扩展包时调用：记下来，扩展分区打开后接着装。 */
export function queueZips(zips: string[]) {
  pendingZips = zips;
}

/** 把清单里声明的权限说成人话。 */
function permissionText(perm?: Permissions): string[] {
  const out: string[] = [];
  if (!perm) return out;
  if (perm.dirs?.length) out.push(`读写用户目录里的 ${perm.dirs.join("、")} 文件夹`);
  if (perm.fetch?.length) out.push(perm.fetch.includes("*") ? "访问任意网站" : `访问 ${perm.fetch.join("、")}`);
  if (perm.runner) out.push("运行和格式化代码");
  if (perm.peer) out.push("点对点直传：监听端口与 UDP 打洞，发送所选文件并接收对方文件");
  if (perm.reminders) out.push("到点弹出提醒，工具没开着时也会");
  if (perm.search) out.push("在主搜索框中提供搜索结果");
  if (perm.clipboard) out.push("读取系统剪贴板或自动粘贴内容");
  if (perm.files) out.push("打开、另存你选择的文件");
  return out;
}

function formatSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return "";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function matchesQuery(query: string, fields: Array<string | string[] | undefined>): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  return fields.some((f) =>
    Array.isArray(f) ? f.some((x) => x.toLowerCase().includes(q)) : (f ?? "").toLowerCase().includes(q),
  );
}

function summarizeBatch(res: BatchInstallResult | null | undefined, action: string, flash: (text: string, error?: boolean) => void) {
  if (!res) return;
  const ok = res.installed ?? [];
  const failed = res.failed ?? [];
  if (ok.length === 0 && failed.length === 0) return;

  const okNames = ok.map((p) => `${p.title}${p.version ? ` ${p.version}` : ""}`).join("、");
  if (failed.length === 0) {
    if (ok.length === 1) {
      const first = ok[0]!;
      flash(`已${action}「${first.title}」${first.version ? ` ${first.version}` : ""}`);
    } else {
      flash(`已${action} ${ok.length} 个扩展：${okNames}`);
    }
    return;
  }

  const failSummary = failed.map((f) => `${f.name || f.source}：${f.error}`).join("；");
  if (ok.length > 0) {
    flash(`已${action} ${ok.length} 个扩展；${failed.length} 个失败（${failSummary}）`, true);
  } else {
    flash(`${action}失败：${failSummary}`, true);
  }
}

/**
 * 扩展：「已安装」管启用停用、更新、卸载、新建，「商店」在线获取官方扩展。
 * 停用或卸载会关掉它的窗口和后台程序；把 .zip 扩展包拖进设置窗口的任何地方都会装上。
 */
export function ExtensionsSection({ flash, arg, navigate }: SectionProps) {
  const [tab, setTab] = useState<"installed" | "store">(arg === "store" || arg === "source" ? "store" : "installed");
  const [focusID, setFocusID] = useState(arg && arg !== "store" && arg !== "source" ? arg : "");
  const [query, setQuery] = useState("");
  const [list, setList] = useState<PluginInfo[]>([]);
  const [store, setStore] = useState<StoreResult | null>(null);
  const [loadingStore, setLoadingStore] = useState(false);
  const [confirm, setConfirm] = useState<string | null>(null);
  const [keepData, setKeepData] = useState(true);
  const [busy, setBusy] = useState(false);
  const [activeRemoteID, setActiveRemoteID] = useState<string | null>(null);
  const [expandedLogs, setExpandedLogs] = useState<Record<string, boolean>>({});
  const [showSource, setShowSource] = useState(arg === "source");
  const [registryInput, setRegistryInput] = useState("");
  const [mirrorInput, setMirrorInput] = useState("");
  const [savingSource, setSavingSource] = useState(false);
  const [scaffolding, setScaffolding] = useState(false);
  const [newID, setNewID] = useState("");
  const [newName, setNewName] = useState("");
  const mounted = useRef(true);

  const loadSourceInputs = () => {
    if (store) {
      setRegistryInput(store.registryUrl ?? "");
      setMirrorInput(store.mirrorUrl ?? "");
    } else {
      void Extensions.storeConfig().then((cfg) => {
        if (!mounted.current) return;
        setRegistryInput(cfg.registryUrl ?? "");
        setMirrorInput(cfg.mirrorUrl ?? "");
      });
    }
  };

  // 从道具库卡片上的扩展名点过来（arg 是扩展 ID），或者从「扩展商店 / 下载源」入口进来（arg 是 store / source）。
  useEffect(() => {
    if (arg === "store") {
      setTab("store");
      setScaffolding(false);
    } else if (arg === "source") {
      setTab("store");
      setScaffolding(false);
      loadSourceInputs();
      setShowSource(true);
    } else if (arg) {
      setTab("installed");
      setShowSource(false);
      setFocusID(arg);
      setQuery("");
    }
  }, [arg]);
  useEffect(() => {
    if (!focusID) return;
    const t = setTimeout(() => document.querySelector(`[data-ext="${focusID}"]`)?.scrollIntoView({ block: "center", behavior: "smooth" }), 80);
    return () => clearTimeout(t);
  }, [focusID, list.length]);

  const refreshInstalled = () => void Extensions.list().then((l) => mounted.current && setList(l ?? []));

  const loadStore = async (refresh: boolean, silent = false) => {
    setLoadingStore(true);
    try {
      const res = await Extensions.store(refresh);
      if (!mounted.current) return null;
      setStore(res);
      if (!silent && res.error && (!res.items || res.items.length === 0)) {
        flash(`检查更新失败：${res.error}`, true);
      }
      return res;
    } catch (e) {
      if (!silent && mounted.current) flash((e as Error).message, true);
      return null;
    } finally {
      if (mounted.current) setLoadingStore(false);
    }
  };

  const runBatchInstall = (work: Promise<BatchInstallResult | null>, verb = "安装") => {
    setBusy(true);
    work
      .then(
        (res) => summarizeBatch(res, verb, flash),
        (e: Error) => flash(e.message, true),
      )
      .finally(() => {
        if (!mounted.current) return;
        setBusy(false);
        refreshInstalled();
        void loadStore(false, true);
      });
  };

  useEffect(() => {
    mounted.current = true;
    refreshInstalled();
    void loadStore(false, true).then((res) => {
      if (mounted.current && res?.fromCache) {
        void loadStore(true, true);
      }
    });

    if (pendingZips.length) {
      const zips = pendingZips;
      pendingZips = [];
      setTab("installed");
      runBatchInstall(Extensions.installMany(zips));
    }
    const offs = [
      events.resultsChanged.on(refreshInstalled),
      onFileDrop(({ paths }) => {
        if (!paths?.length) return;
        const zips = zipsOf(paths);
        if (zips.length === 0) {
          flash("请拖入 .zip 格式的扩展包", true);
          return;
        }
        setTab("installed");
        runBatchInstall(Extensions.installMany(zips));
      }),
    ];
    return () => {
      mounted.current = false;
      offs.forEach((off) => off());
    };
  }, []);

  const storeByID = useMemo(() => {
    const map = new Map<string, StoreExtension>();
    for (const it of store?.items ?? []) map.set(it.id, it);
    return map;
  }, [store]);

  const updatable = useMemo(
    () => (store?.items ?? []).filter((it) => it.status === "update_available"),
    [store],
  );

  const visibleInstalled = useMemo(
    () => list.filter((p) => matchesQuery(query, [p.title, p.id, p.description, p.tools])),
    [list, query],
  );

  const installedByID = useMemo(() => new Map(list.map((p) => [p.id, p])), [list]);

  const storeItems = useMemo(() => {
    const filtered = (store?.items ?? []).filter((it) =>
      matchesQuery(query, [it.name, it.id, it.description, it.tools]),
    );
    // 未安装和可更新的排在前面，已安装且是最新版的排在后面，商店页不再因为装齐了变成空白页。
    return filtered.sort((a, b) => {
      const rank = (x: StoreExtension) => {
        if (!installedByID.has(x.id)) return 0;
        if (x.status === "update_available") return 1;
        return 2;
      };
      return rank(a) - rank(b);
    });
  }, [store, installedByID, query]);

  const openTool = (id: string) => void Catalog.open(id).catch((e: Error) => flash(e.message, true));
  const detachTool = (id: string) => void Catalog.detach(id).catch((e: Error) => flash(e.message, true));

  const toggleLog = (key: string) => setExpandedLogs((prev) => ({ ...prev, [key]: !prev[key] }));

  const installRemoteOne = (item: StoreExtension, verb: "安装" | "更新") => {
    setActiveRemoteID(item.id);
    Extensions.installRemote(item.id)
      .then(
        (p) => p && flash(`已${verb}「${p.title}」${p.version ? ` ${p.version}` : ""}`),
        (e: Error) => flash(e.message, true),
      )
      .finally(() => {
        if (!mounted.current) return;
        setActiveRemoteID(null);
        refreshInstalled();
        void loadStore(false, true);
      });
  };

  const updateAllRemote = () => {
    setActiveRemoteID("__all__");
    Extensions.updateAll()
      .then(
        (res) => summarizeBatch(res, "更新", flash),
        (e: Error) => flash(e.message, true),
      )
      .finally(() => {
        if (!mounted.current) return;
        setActiveRemoteID(null);
        refreshInstalled();
        void loadStore(false, true);
      });
  };

  const saveSourceConfig = () => {
    setSavingSource(true);
    Extensions.saveStoreConfig({ registryUrl: registryInput, mirrorUrl: mirrorInput })
      .then(
        (saved) => {
          setRegistryInput(saved.registryUrl);
          setMirrorInput(saved.mirrorUrl);
          flash("扩展源设置已保存");
          return loadStore(true);
        },
        (e: Error) => flash(e.message, true),
      )
      .finally(() => {
        if (mounted.current) setSavingSource(false);
      });
  };

  const toggleSourcePanel = () => {
    if (!showSource) {
      loadSourceInputs();
    }
    setShowSource((v) => !v);
  };

  const remoteBusy = activeRemoteID !== null;

  /** 按模板生成一个扩展，然后打开它的文件夹，接着就可以改了。 */
  const scaffold = () =>
    void Extensions.scaffold(newID, newName).then(
      (p) => {
        if (!p) return;
        flash(`已新建「${p.title}」：输入 ${p.id} 就能打开，改它文件夹里的 index.html`);
        setScaffolding(false);
        setNewID("");
        setNewName("");
        refreshInstalled();
        void Extensions.reveal(p.id);
      },
      (e: Error) => flash(e.message, true),
    );

  return (
    <div class="ct-page">
      <header class="ct-page-head">
        <div class="ct-toolbar ct-ext-toolbar">
          <div class="st-segmented" role="tablist">
            <button
              role="tab"
              aria-selected={tab === "installed"}
              class={tab === "installed" ? "is-on" : ""}
              onClick={() => {
                setTab("installed");
                setShowSource(false);
              }}
            >
              已安装 <em class="ct-count">{list.length}</em>
              {updatable.length > 0 && <em class="ct-count is-badge" title={`${updatable.length} 个扩展可以更新`}>{updatable.length}</em>}
            </button>
            <button
              role="tab"
              aria-selected={tab === "store"}
              class={tab === "store" ? "is-on" : ""}
              onClick={() => {
                setTab("store");
                setScaffolding(false);
              }}
            >
              商店
            </button>
          </div>
          <label class="ct-search">
            <Search size={14} />
            <input
              placeholder={tab === "store" ? "搜商店扩展…" : "搜已安装扩展…"}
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
          <div class="ct-ext-actions">
            <button class="ui-btn is-small q-press" disabled={loadingStore || remoteBusy} onClick={() => void loadStore(true)}>
              <RefreshCw size={13} class={loadingStore ? "ct-spin" : ""} /> {loadingStore ? "检查中…" : tab === "store" ? "刷新索引" : "检查更新"}
            </button>
            {tab === "store" ? (
              <button class={`ui-btn is-small q-press${showSource ? " is-on" : ""}`} onClick={toggleSourcePanel}>
                <SlidersHorizontal size={13} /> 下载源
              </button>
            ) : (
              <>
                <button class="ui-btn is-small q-press" onClick={() => void Extensions.reveal("")}>
                  <FolderOpen size={13} /> 扩展目录
                </button>
                <button class={`ui-btn is-small q-press${scaffolding ? " is-on" : ""}`} title="按模板生成一个最小的扩展，自己改成想要的功能" onClick={() => setScaffolding((v) => !v)}>
                  <FilePlus2 size={13} /> 新建扩展…
                </button>
                <button class="ui-btn is-small is-primary q-press" disabled={busy || remoteBusy} onClick={() => runBatchInstall(Extensions.installDialogMany())}>
                  <PackagePlus size={13} /> {busy ? "正在安装…" : "安装扩展…"}
                </button>
              </>
            )}
          </div>
        </div>

        {tab === "installed" && scaffolding && (
          <div class="ct-ext-source ct-ext-scaffold">
            <div class="ct-ext-source-row">
              <label>ID</label>
              <input
                class="ui-input is-mono"
                placeholder="如 my-tool"
                value={newID}
                onInput={(e) => setNewID((e.target as HTMLInputElement).value.toLowerCase())}
                spellcheck={false}
                autoFocus
              />
            </div>
            <div class="ct-ext-source-row">
              <label>名字</label>
              <input class="ui-input" placeholder="显示名称（可留空）" value={newName} onInput={(e) => setNewName((e.target as HTMLInputElement).value)} />
            </div>
            <div class="ct-ext-source-foot">
              <span>
                将生成 plugins/{newID || "<ID>"}/
                <HelpTip text="ID 作为文件夹名和默认关键词，仅限小写字母、数字和连字符。模板包含 plugin.json 与 index.html，演示 window.pocket 用法。" />
              </span>
              <button class="ui-btn is-small is-primary q-press" disabled={!newID.trim()} onClick={scaffold}>
                生成并打开文件夹
              </button>
            </div>
          </div>
        )}

        {tab === "store" && showSource && (
          <div class="ct-ext-source">
            <div class="ct-ext-source-row">
              <label>加速镜像</label>
              <input
                class="ui-input is-mono"
                placeholder="https://gh-proxy.com/（可选）"
                value={mirrorInput}
                onInput={(e) => setMirrorInput((e.target as HTMLInputElement).value)}
                spellcheck={false}
              />
              {mirrorInput && (
                <button class="ui-btn is-small q-press" onClick={() => setMirrorInput("")}>清空</button>
              )}
            </div>
            <div class="ct-ext-source-row">
              <label>扩展源索引</label>
              <input
                class="ui-input is-mono"
                placeholder={store?.defaultUrl || "默认官方扩展索引地址"}
                value={registryInput}
                onInput={(e) => setRegistryInput((e.target as HTMLInputElement).value)}
                spellcheck={false}
              />
              {registryInput && (
                <button class="ui-btn is-small q-press" onClick={() => setRegistryInput("")}>恢复默认</button>
              )}
            </div>
            <div class="ct-ext-source-foot">
              <span>
                留空直连 GitHub，失败自动回退直连
                <HelpTip text="该镜像用于扩展商店、离线词库与软件更新。软件更新带发布者签名，镜像无法篡改；扩展索引和安装包未强制签名，请仅使用可信镜像。" />
              </span>
              <button class="ui-btn is-small is-primary q-press" disabled={savingSource} onClick={saveSourceConfig}>
                {savingSource ? "保存中…" : "保存并刷新"}
              </button>
            </div>
          </div>
        )}
      </header>

      <div class="ct-page-body">
      <section class="ct-section">
        <p class="ct-ext-intro">
          {tab === "store"
            ? `官方扩展在线安装与更新，下载时自动校验 SHA-256${store?.updatedAt ? ` · 索引更新于 ${formatLocalTime(store.updatedAt)}` : ""}`
            : "停用或卸载会关掉它的窗口和后台程序；可以多选安装，也可把一个或多个 .zip 扩展包直接拖进这个窗口。"}
        </p>

        {updatable.length > 0 && (
          <div class="ct-ext-update-bar">
            <ArrowUpCircle size={15} />
            <span>
              发现 {updatable.length} 个扩展可更新：{updatable.map((u) => `${u.name} (${u.installedVersion || "?"} → ${u.installableVersion})`).join("、")}
            </span>
            <button class="ui-btn is-small is-primary q-press" disabled={busy || remoteBusy} onClick={updateAllRemote}>
              <Download size={13} /> {activeRemoteID === "__all__" ? "正在更新…" : "全部更新"}
            </button>
          </div>
        )}

        {tab === "installed" && list.length === 0 && !query.trim() && (
          <div class="st-empty">还没有安装扩展。可以在「商店」里点安装，或者点右上角「安装扩展…」，也可以把 .zip 扩展包直接拖进这个窗口。</div>
        )}
        {tab === "installed" && list.length > 0 && visibleInstalled.length === 0 && (
          <div class="st-empty">已安装扩展中没有匹配“{query}”的结果</div>
        )}

        {tab === "installed" && (
        <div class="ct-ext-list">
          {visibleInstalled.map((p) => {
            const perms = permissionText(p.permissions);
            const remote = storeByID.get(p.id);
            const hasUpdate = remote?.status === "update_available";
            const isUpdating = activeRemoteID === p.id || (activeRemoteID === "__all__" && hasUpdate);
            const logOpen = !!expandedLogs[`inst:${p.id}`];
            const tools = p.toolItems ?? [];
            const single = tools.length === 1 ? tools[0]! : null;

            return (
              <article key={p.id} data-ext={p.id} class={`ct-ext${p.enabled ? "" : " is-off"}${focusID === p.id ? " is-focus" : ""}`}>
                <div class="ct-card-head">
                  <Icon icon={p.icon} size={36} />
                  <div class="ct-card-title">
                    <b>
                      {p.title} {p.version && <em class="ct-ext-version">{p.version}</em>}
                      {store && !store.error && !remote && (
                        <em class="ct-ext-badge is-local" title="不是从官方商店装的：自己写的、或者用 .zip 装的。商店里没有它，也不会提示更新">本地</em>
                      )}
                      {hasUpdate && (
                        <em class="ct-ext-badge is-update">
                          可更新至 {remote.installableVersion}{remote.size ? ` · ${formatSize(remote.size)}` : ""}
                        </em>
                      )}
                      {remote?.requiresAppUpdate && (
                        <button
                          type="button"
                          class="ct-ext-badge is-warn"
                          style={{ border: 0, cursor: "pointer" }}
                          title="点击检查并更新 Yojigen Pocket"
                          onClick={() => navigate("about", "check")}
                        >
                          有新版 {remote.latestVersion}（需升级主程序）
                        </button>
                      )}
                    </b>
                    <span>{p.problem || p.description || p.id}</span>
                  </div>
                  <Toggle
                    checked={p.enabled}
                    label={`${p.enabled ? "停用" : "启用"}${p.title}`}
                    onChange={(v) =>
                      void Extensions.setEnabled(p.id, v).then(
                        () => {
                          flash(v ? "已启用" : "已停用，它的窗口和后台程序都关掉了");
                          refreshInstalled();
                        },
                        (e: Error) => flash(e.message, true),
                      )
                    }
                  />
                </div>
                <div class="ct-ext-meta">
                  {tools.length > 1 && (
                    <span class="ct-ext-tools">
                      包含（点击直接打开）：
                      {tools.map((t) => (
                        <button
                          key={t.id}
                          type="button"
                          class="ct-source q-press"
                          disabled={!p.enabled}
                          title={p.enabled ? `打开「${t.title}」` : "扩展已停用，请先打开右侧开关"}
                          onClick={() => openTool(t.id)}
                        >
                          <ExternalLink size={10.5} /> {t.title}
                        </button>
                      ))}
                    </span>
                  )}
                  {perms.length > 0 && <span>可以：{perms.join("；")}</span>}
                  {remote?.publishedAt && (
                    <span title={remote.publishedAt}>
                      {hasUpdate ? "最新版本发布于：" : "商店最新发布："}
                      {formatLocalTime(remote.publishedAt)}
                    </span>
                  )}
                  {p.backend && <span class="ct-ext-warn">带有本地程序：它能做的事和你安装的任何程序一样，不受上面权限的限制。只安装信得过的来源。</span>}
                  {p.problem && <span class="ct-ext-warn">{p.problem}</span>}
                </div>
                {hasUpdate && remote.changelog && logOpen && (
                  <pre class="ct-ext-changelog">{remote.changelog}</pre>
                )}
                <div class="ct-actions">
                  {single && (
                    <button
                      class="ui-btn is-small q-press"
                      disabled={!p.enabled}
                      title={p.enabled ? `打开「${single.title}」` : "扩展已停用，请先打开右侧开关"}
                      onClick={() => openTool(single.id)}
                    >
                      <ExternalLink size={13} /> 打开
                    </button>
                  )}
                  {single?.canDetach && (
                    <button
                      class="ui-btn is-small q-press"
                      disabled={!p.enabled}
                      title={p.enabled ? `在独立窗口打开「${single.title}」` : "扩展已停用，请先打开右侧开关"}
                      onClick={() => detachTool(single.id)}
                    >
                      <PictureInPicture2 size={13} /> 独立窗口
                    </button>
                  )}
                  {hasUpdate && (
                    <button class="ui-btn is-small is-primary q-press" disabled={busy || remoteBusy} onClick={() => installRemoteOne(remote, "更新")}>
                      <Download size={13} /> {isUpdating ? "更新中…" : `更新到 ${remote.installableVersion}`}
                    </button>
                  )}
                  {hasUpdate && remote.changelog && (
                    <button class="ui-btn is-small q-press" onClick={() => toggleLog(`inst:${p.id}`)}>
                      {logOpen ? <ChevronUp size={13} /> : <ChevronDown size={13} />} 更新日志
                    </button>
                  )}
                  {tools.length > 0 && (
                    <button
                      class="ui-btn is-small q-press ct-ext-catalog-btn"
                      title="在道具库里配置触发关键词、直达快捷键或单独停用某个工具"
                      onClick={() => navigate("catalog", `plugin:${p.id}`)}
                    >
                      <Tag size={13} /> 关键词与快捷键
                    </button>
                  )}
                  <button class="ui-btn is-small q-press" onClick={() => void Extensions.reveal(p.id)}>
                    <FolderOpen size={13} /> 文件夹
                  </button>
                  {confirm === p.id ? (
                    <>
                      <label class="ct-inline">
                        <input type="checkbox" checked={keepData} onChange={(e) => setKeepData((e.target as HTMLInputElement).checked)} /> 保留它存的设置
                      </label>
                      <button
                        class="ui-btn is-small is-danger q-press"
                        onClick={() =>
                          void Extensions.uninstall(p.id, !keepData).then(
                            () => {
                              setConfirm(null);
                              flash(`已卸载「${p.title}」`);
                              refreshInstalled();
                              void loadStore(false, true);
                            },
                            (e: Error) => flash(e.message, true),
                          )
                        }
                      >
                        确定卸载
                      </button>
                      <button class="ui-btn is-small is-ghost" onClick={() => setConfirm(null)}>
                        取消
                      </button>
                    </>
                  ) : (
                    <button class="ui-btn is-small q-press" disabled={isUpdating} onClick={() => { setKeepData(true); setConfirm(p.id); }}>
                      <Trash2 size={13} /> 卸载
                    </button>
                  )}
                </div>
              </article>
            );
          })}
        </div>
        )}

        {tab === "store" && (
        <>
        {store?.error && (
          <div class="ct-conflict-bar">
            <TriangleAlert size={15} />
            <span>{store.items?.length ? `刷新在线索引失败（当前显示本地缓存）：${store.error}` : `获取官方扩展清单失败：${store.error}`}</span>
            <button class="ui-btn is-small q-press" disabled={loadingStore} onClick={() => void loadStore(true)}>重试</button>
          </div>
        )}

        {!store && loadingStore && <div class="st-empty">正在获取官方扩展商店…</div>}

        {store && !store.error && storeItems.length === 0 && (
          <div class="st-empty">
            {query.trim() ? `商店里没有匹配“${query}”的扩展` : "暂时没有获取到官方扩展清单"}
          </div>
        )}

        <div class="ct-ext-list">
          {storeItems.map((item) => {
            const perms = permissionText(item.permissions);
            const versionLabel = item.installableVersion || item.latestVersion;
            const incompatible = item.status === "incompatible";
            const inst = installedByID.get(item.id);
            const isInstalled = !!inst;
            const instTools = inst?.toolItems ?? [];
            const instSingle = instTools.length === 1 ? instTools[0]! : null;
            const hasUpdate = item.status === "update_available";
            const isInstalling = activeRemoteID === item.id || (activeRemoteID === "__all__" && hasUpdate);
            const logOpen = !!expandedLogs[`store:${item.id}`];

            return (
              <article key={item.id} class="ct-ext">
                <div class="ct-card-head">
                  <Icon icon={item.icon} size={36} />
                  <div class="ct-card-title">
                    <b>
                      {item.name} {versionLabel && <em class="ct-ext-version">{versionLabel}</em>}
                      {item.size ? <em class="ct-ext-version"> · {formatSize(item.size)}</em> : null}
                      {isInstalled && !hasUpdate && (
                        <em class="ct-ext-badge is-local">已安装</em>
                      )}
                      {hasUpdate && (
                        <em class="ct-ext-badge is-update">已装 {item.installedVersion || "旧版"}</em>
                      )}
                      {incompatible && (
                        <em class="ct-ext-badge is-warn">需要接口 API v{item.latestApi}（当前 v{store?.hostApi ?? 2}）</em>
                      )}
                    </b>
                    <span>{item.description || item.id}</span>
                  </div>
                  {isInstalled && !hasUpdate ? (
                    <span class="ct-inline">
                      {instSingle && inst.enabled && (
                        <button
                          class="ui-btn is-small q-press"
                          title={`直接打开「${instSingle.title}」`}
                          onClick={() => openTool(instSingle.id)}
                        >
                          <ExternalLink size={13} /> 打开
                        </button>
                      )}
                      <button
                        class="ui-btn is-small q-press"
                        title="在已安装列表里管理此扩展"
                        onClick={() => {
                          setTab("installed");
                          setFocusID(item.id);
                        }}
                      >
                        <Check size={13} /> 管理
                      </button>
                    </span>
                  ) : (
                    <button
                      class={`ui-btn is-small${incompatible ? "" : " is-primary"} q-press`}
                      disabled={incompatible ? false : busy || remoteBusy}
                      title={incompatible ? "点击检查并更新 Yojigen Pocket" : undefined}
                      onClick={() => (incompatible ? navigate("about", "check") : installRemoteOne(item, hasUpdate ? "更新" : "安装"))}
                    >
                      {incompatible ? <ArrowUpCircle size={13} /> : <Download size={13} />} {incompatible ? "升级应用" : isInstalling ? (hasUpdate ? "更新中…" : "安装中…") : hasUpdate ? `更新到 ${versionLabel}` : "安装"}
                    </button>
                  )}
                </div>
                <div class="ct-ext-meta">
                  {inst && inst.enabled && instTools.length > 1 ? (
                    <span class="ct-ext-tools">
                      包含（点击直接打开）：
                      {instTools.map((t) => (
                        <button key={t.id} type="button" class="ct-source q-press" title={`打开「${t.title}」`} onClick={() => openTool(t.id)}>
                          <ExternalLink size={10.5} /> {t.title}
                        </button>
                      ))}
                    </span>
                  ) : (
                    (item.tools ?? []).length > 0 && <span>包含：{item.tools!.join("、")}</span>
                  )}
                  {perms.length > 0 && <span>需要权限：{perms.join("；")}</span>}
                  {item.publishedAt && (
                    <span title={item.publishedAt}>发布时间：{formatLocalTime(item.publishedAt)}</span>
                  )}
                  {item.backend && <span class="ct-ext-warn">带有本地程序：它能做的事和你安装的任何程序一样，不受上面权限的限制。</span>}
                </div>
                {item.changelog && logOpen && (
                  <pre class="ct-ext-changelog">{item.changelog}</pre>
                )}
                {item.changelog && (
                  <div class="ct-actions">
                    <button class="ui-btn is-small q-press" onClick={() => toggleLog(`store:${item.id}`)}>
                      {logOpen ? <ChevronUp size={13} /> : <ChevronDown size={13} />} 更新日志
                    </button>
                  </div>
                )}
              </article>
            );
          })}
        </div>
        </>
        )}
      </section>
      </div>
    </div>
  );
}
