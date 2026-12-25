import { render } from "preact";
import { useEffect, useMemo, useState } from "preact/hooks";
import { pocket } from "../../sdk/pocket";
import "./style.css";

interface PortEntry {
  port: number;
  addr: string;
  pid: number;
  process: string;
}

interface SSHHost {
  alias: string;
  hostName: string;
  user: string;
  port: string;
}

interface RepoEntry {
  name: string;
  path: string;
}

interface Overview {
  ports: PortEntry[] | null;
  ssh: SSHHost[] | null;
  repos: RepoEntry[] | null;
  repoRoots: string[] | null;
}

type Tab = "ports" | "ssh" | "repos";

function App() {
  const [tab, setTab] = useState<Tab>("ports");
  const [query, setQuery] = useState("");
  const [data, setData] = useState<Overview>({ ports: [], ssh: [], repos: [], repoRoots: [] });
  const [rootsDraft, setRootsDraft] = useState("");
  const [editingRoots, setEditingRoots] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const load = async () => {
    setLoading(true);
    setError("");
    try {
      const res = await pocket.backend.call<Overview>("overview");
      setData({
        ports: res.ports ?? [],
        ssh: res.ssh ?? [],
        repos: res.repos ?? [],
        repoRoots: res.repoRoots ?? [],
      });
      setRootsDraft((res.repoRoots ?? []).join("\n"));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void pocket.ready.then(() => load());
  }, []);

  const q = query.trim().toLowerCase();
  const ports = useMemo(
    () =>
      (data.ports ?? []).filter(
        (p) => !q || String(p.port).includes(q) || String(p.pid).includes(q) || (p.process ?? "").toLowerCase().includes(q),
      ),
    [data.ports, q],
  );
  const ssh = useMemo(
    () =>
      (data.ssh ?? []).filter(
        (h) => !q || h.alias.toLowerCase().includes(q) || h.hostName.toLowerCase().includes(q) || h.user.toLowerCase().includes(q),
      ),
    [data.ssh, q],
  );
  const repos = useMemo(
    () => (data.repos ?? []).filter((r) => !q || r.name.toLowerCase().includes(q) || r.path.toLowerCase().includes(q)),
    [data.repos, q],
  );

  const runAction = async (kind: string, target: number | string, label: string) => {
    try {
      const res = await pocket.backend.call<{ toast?: string; refresh?: boolean }>("action", kind, target);
      if (res?.toast) void pocket.ui.toast(res.toast);
      if (res?.refresh) await load();
    } catch (e) {
      void pocket.ui.toast(`${label}失败：${e instanceof Error ? e.message : String(e)}`, true);
    }
  };

  const saveRoots = async () => {
    const repoRoots = rootsDraft
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);
    try {
      await pocket.backend.call("setConfig", { repoRoots });
      setEditingRoots(false);
      await load();
      void pocket.ui.toast("已更新项目扫描目录");
    } catch (e) {
      void pocket.ui.toast(e instanceof Error ? e.message : String(e), true);
    }
  };

  return (
    <div class="dr-app">
      <header class="dr-head">
        <div class="dr-tabs">
          <button class={`dr-tab${tab === "ports" ? " is-active" : ""}`} onClick={() => setTab("ports")}>
            监听端口 <span>{data.ports?.length ?? 0}</span>
          </button>
          <button class={`dr-tab${tab === "ssh" ? " is-active" : ""}`} onClick={() => setTab("ssh")}>
            SSH 主机 <span>{data.ssh?.length ?? 0}</span>
          </button>
          <button class={`dr-tab${tab === "repos" ? " is-active" : ""}`} onClick={() => setTab("repos")}>
            本地项目 <span>{data.repos?.length ?? 0}</span>
          </button>
        </div>
        <div class="dr-tools">
          <input
            class="dr-search"
            placeholder={tab === "ports" ? "筛选端口 / 进程 / PID…" : tab === "ssh" ? "筛选 SSH 主机…" : "筛选项目名称或路径…"}
            value={query}
            onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
          />
          {tab === "repos" && (
            <button class="dr-btn" onClick={() => setEditingRoots((v) => !v)}>
              扫描目录
            </button>
          )}
          <button class="dr-btn" onClick={() => void load()} disabled={loading}>
            {loading ? "刷新中…" : "刷新"}
          </button>
        </div>
      </header>

      <div class="dr-hint">主搜索框直达前缀：<code>port 3000</code> · <code>ssh </code> · <code>repo </code></div>

      {error && <div class="dr-error">{error}</div>}

      {tab === "repos" && editingRoots && (
        <div class="dr-config">
          <div class="dr-config-title">每行一个扫描根目录（最多向下扫描 3 层）：</div>
          <textarea class="dr-textarea" value={rootsDraft} onInput={(e) => setRootsDraft((e.target as HTMLTextAreaElement).value)} />
          <div class="dr-config-actions">
            <button class="dr-btn" onClick={() => setEditingRoots(false)}>取消</button>
            <button class="dr-btn is-primary" onClick={() => void saveRoots()}>保存并重扫</button>
          </div>
        </div>
      )}

      <main class="dr-list">
        {tab === "ports" &&
          (ports.length === 0 ? (
            <div class="dr-empty">{loading ? "正在扫描端口…" : "没有匹配的监听端口"}</div>
          ) : (
            ports.map((p) => (
              <div class="dr-row" key={`${p.port}-${p.pid}`}>
                <div class="dr-main">
                  <div class="dr-title">
                    <span class="dr-port">:{p.port}</span>
                    <strong>{p.process || "未知进程"}</strong>
                  </div>
                  <div class="dr-sub">PID {p.pid} · {p.addr}</div>
                </div>
                <div class="dr-actions">
                  <button class="dr-btn" onClick={() => void pocket.ui.copy(String(p.port), "已复制端口")}>复制端口</button>
                  <button class="dr-btn is-danger" onClick={() => void runAction("kill", p.pid, "结束进程")}>结束</button>
                  <button class="dr-btn is-danger" onClick={() => void runAction("killForce", p.pid, "强杀进程")}>强杀</button>
                </div>
              </div>
            ))
          ))}

        {tab === "ssh" &&
          (ssh.length === 0 ? (
            <div class="dr-empty">未在 ~/.ssh/config 中找到主机</div>
          ) : (
            ssh.map((h) => (
              <div class="dr-row" key={h.alias}>
                <div class="dr-main">
                  <div class="dr-title"><strong>{h.alias}</strong></div>
                  <div class="dr-sub">{h.user ? `${h.user}@` : ""}{h.hostName}{h.port && h.port !== "22" ? `:${h.port}` : ""}</div>
                </div>
                <div class="dr-actions">
                  <button class="dr-btn" onClick={() => void pocket.ui.copy(`ssh ${h.alias}`, "已复制 ssh 命令")}>复制命令</button>
                  <button class="dr-btn is-primary" onClick={() => void runAction("openSSH", h.alias, "连接 SSH")}>终端连接</button>
                </div>
              </div>
            ))
          ))}

        {tab === "repos" &&
          (repos.length === 0 ? (
            <div class="dr-empty">{loading ? "正在扫描仓库…" : "没有找到 Git 仓库，可点击右上角“扫描目录”配置路径"}</div>
          ) : (
            repos.map((r) => (
              <div class="dr-row" key={r.path}>
                <div class="dr-main">
                  <div class="dr-title"><strong>{r.name}</strong></div>
                  <div class="dr-sub">{r.path}</div>
                </div>
                <div class="dr-actions">
                  <button class="dr-btn" onClick={() => void pocket.ui.copy(r.path, "已复制路径")}>复制路径</button>
                  <button class="dr-btn is-primary" onClick={() => void runAction("openRepo", r.path, "打开项目")}>打开</button>
                </div>
              </div>
            ))
          ))}
      </main>
    </div>
  );
}

render(<App />, document.getElementById("app")!);
