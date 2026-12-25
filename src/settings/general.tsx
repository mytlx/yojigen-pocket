import { useEffect, useState } from "preact/hooks";
import { Settings, type ProxyConfig } from "../mygo";
import type { SectionProps } from "./app";
import { EditorPath } from "./pathcombo";
import { HotkeysOffRow } from "./hotkeys";
import { Button, Hotkey, Row, Section, Segmented, Slider, Toggle } from "./ui";

function parseProxyPaste(raw: string): { scheme?: string; host: string; port?: number } | null {
  const s = raw.trim();
  if (!s.includes("://")) return null;
  try {
    const u = new URL(s);
    if (!u.hostname) return null;
    const sc = u.protocol.replace(":", "").toLowerCase();
    const scheme = sc === "socks5h" || sc === "socks5" ? "socks5" : sc === "http" ? "http" : undefined;
    const port = u.port ? Number(u.port) : undefined;
    return { scheme, host: u.hostname, port: port && port >= 1 && port <= 65535 ? port : undefined };
  } catch {
    return null;
  }
}

function ProxySection({ config, update }: Pick<SectionProps, "config" | "update">) {
  const proxy: ProxyConfig = config.proxy ?? { mode: "system", scheme: "http" };
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);

  const patch = (fn: (p: ProxyConfig) => void) => {
    setResult(null);
    update((c) => {
      if (!c.proxy) c.proxy = { mode: "system", scheme: "http" };
      fn(c.proxy);
    });
  };

  const runTest = async () => {
    setTesting(true);
    setResult(null);
    try {
      const ms = await Settings.testProxy(proxy);
      setResult({ ok: true, text: `连接成功（${ms} ms）` });
    } catch (e) {
      setResult({ ok: false, text: e instanceof Error ? e.message : String(e) });
    } finally {
      setTesting(false);
    }
  };

  return (
    <Section title="网络代理" description="影响翻译、大模型、语音朗读、词典、更新检查与扩展下载；本机服务与局域网直传不受影响。">
      <Row label="代理模式">
        <Segmented
          value={proxy.mode || "system"}
          options={[
            { value: "off", label: "关闭代理" },
            { value: "system", label: "使用系统代理" },
            { value: "manual", label: "自定义代理" },
          ]}
          onChange={(v) => patch((p) => { p.mode = v; })}
        />
      </Row>
      {proxy.mode === "manual" && (
        <div class="st-proxy-form">
          <div class="st-proxy-row">
            <span class="st-proxy-label">协议</span>
            <Segmented
              value={proxy.scheme === "socks5" ? "socks5" : "http"}
              options={[
                { value: "http", label: "HTTP" },
                { value: "socks5", label: "SOCKS5" },
              ]}
              onChange={(v) => patch((p) => { p.scheme = v; })}
            />
          </div>
          <div class="st-proxy-grid">
            <label class="st-proxy-field is-host">
              <span>服务器地址</span>
              <input
                class="st-input"
                value={proxy.host ?? ""}
                placeholder="127.0.0.1（也可直接粘贴完整地址）"
                spellcheck={false}
                autocomplete="off"
                onInput={(e) => {
                  const val = (e.target as HTMLInputElement).value;
                  const parsed = parseProxyPaste(val);
                  patch((p) => {
                    if (parsed) {
                      if (parsed.scheme) p.scheme = parsed.scheme;
                      p.host = parsed.host;
                      if (parsed.port) p.port = parsed.port;
                    } else {
                      p.host = val;
                    }
                  });
                }}
              />
            </label>
            <label class="st-proxy-field is-port">
              <span>端口</span>
              <input
                class="st-input"
                type="number"
                min={1}
                max={65535}
                value={proxy.port ? String(proxy.port) : ""}
                placeholder="7890"
                onInput={(e) => {
                  const n = parseInt((e.target as HTMLInputElement).value, 10);
                  patch((p) => { p.port = Number.isFinite(n) ? n : 0; });
                }}
              />
            </label>
          </div>
          <div class="st-proxy-grid">
            <label class="st-proxy-field">
              <span>用户名（可选）</span>
              <input
                class="st-input"
                value={proxy.username ?? ""}
                placeholder="无认证可留空"
                spellcheck={false}
                autocomplete="off"
                onInput={(e) => patch((p) => { p.username = (e.target as HTMLInputElement).value; })}
              />
            </label>
            <label class="st-proxy-field">
              <span>密码（可选）</span>
              <input
                class="st-input"
                type="password"
                value={proxy.password ?? ""}
                placeholder="无认证可留空"
                autocomplete="off"
                onInput={(e) => patch((p) => { p.password = (e.target as HTMLInputElement).value; })}
              />
            </label>
          </div>
        </div>
      )}
      <Row label="连通性测试" description={result ? <span class={result.ok ? "st-proxy-ok" : "st-row-error"}>{result.text}</span> : "保存或切换后立即生效，无需重启"}>
        <Button onClick={() => void runTest()} disabled={testing}>
          {testing ? "测试中…" : "测试连接"}
        </Button>
      </Row>
    </Section>
  );
}

export function General({ view, info, config, update, flash, navigate }: SectionProps) {
  const [openAtLogin, setOpenAtLogin] = useState(view.openAtLogin);
  const [loginError, setLoginError] = useState("");
  useEffect(() => setOpenAtLogin(view.openAtLogin), [view.openAtLogin]);
  const [trusted, setTrusted] = useState(true);
  const [reset, setReset] = useState(false);
  useEffect(() => {
    void Settings.permissions().then((p) => setTrusted(!!p.accessibility));
  }, []);
  const mac = info.platform === "darwin";
  const selectionModes: { value: string; label: string }[] = [
    { value: "off", label: "关闭" },
    { value: "accessibility", label: "只读取" },
    { value: "auto", label: "读取 + 模拟复制" },
  ];

  return (
    <>
      <Section>
        <Row
          label="唤出快捷键"
          description={
            <>
              在任何地方按下它，打开或隐藏主窗口。
              <button type="button" class="st-pill-link" onClick={() => navigate("hotkeys")}>
                管理全部直达快捷键 →
              </button>
            </>
          }
          error={view.hotkeyErrors?.main}
        >
          <Hotkey
            value={config.hotkey}
            platform={info.platform}
            onChange={(v) =>
              void Settings.setHotkey("main", v).then(
                (msg) => flash(msg || "已保存", !!msg),
                (e: Error) => flash(e.message, true),
              )
            }
          />
        </Row>
        <HotkeysOffRow config={config} update={update} />
        <Row label="开机时启动" description="登录系统后在后台运行" error={loginError}>
          <Toggle
            label="开机时启动"
            checked={openAtLogin}
            onChange={(v) => {
              setOpenAtLogin(v);
              Settings.setOpenAtLogin(v).then(
                () => setLoginError(""),
                (err: Error) => {
                  setOpenAtLogin(!v);
                  setLoginError(err.message);
                },
              );
            }}
          />
        </Row>
        <Row label="失去焦点时隐藏" description="点到别的窗口，主窗口自动收起">
          <Toggle label="失去焦点时隐藏" checked={config.hideOnBlur} onChange={(v) => update((c) => (c.hideOnBlur = v))} />
        </Row>
      </Section>

      <Section title="窗口位置" description="按住搜索框的空白处、标题栏或底栏，可以把窗口拖到任何地方。">
        <Row label="主窗口出现的位置">
          <Segmented
            value={config.panelPosition}
            options={[
              { value: "remember", label: "记住拖动后的位置" },
              { value: "center", label: "每次居中" },
            ]}
            onChange={(v) => update((c) => (c.panelPosition = v))}
          />
        </Row>
        <Row label="回到屏幕中间" description="忘掉拖动过的位置">
          <Button
            onClick={() => {
              void Settings.resetPanelPosition();
              setReset(true);
            }}
          >
            {reset ? "已复位" : "复位"}
          </Button>
        </Row>
      </Section>

      <Section title="带入内容" description="带进来的文字、图片会变成搜索框里的一个块：直接回车照常搜索，在块后面输入功能名（翻译、md5、识别……）就用那个功能处理它，按退格键把块变回文字继续编辑。">
        <Row
          label="带入选中的文字"
          description={
            mac
              ? "唤出主窗口、或按功能的快捷键时，把当前选中的文字带进来。「只读取」通过辅助功能读，不碰剪贴板，但部分应用读不到；「读取 + 模拟复制」在读不到时替你按一次 ⌘C，读完把剪贴板恢复原样"
              : "唤出主窗口、或按功能的快捷键时，把当前选中的文字带进来。「只读取」通过 UI 自动化接口读，不按键也不碰剪贴板，但部分应用读不到；「读取 + 模拟复制」在读不到时替你按一次复制键，读完把剪贴板恢复原样。终端里从不按键，免得 Ctrl+C 中断正在运行的程序"
          }
          error={
            mac && !trusted && config.selection.mode !== "off" ? (
              <>
                需要辅助功能权限才能读取。
                <button type="button" class="st-pill-link" onClick={() => navigate("about")}>
                  去环境检查授权 →
                </button>
              </>
            ) : undefined
          }
        >
          <Segmented value={config.selection.mode} options={selectionModes} onChange={(v) => update((c) => (c.selection.mode = v))} />
        </Row>
        <Row label="带入刚复制的内容" description="唤出时把这段时间内复制的文字、图片或文件带进来，每次复制只带一次；0 为关闭">
          <Slider value={config.autoFillSeconds} min={0} max={30} unit=" 秒" onChange={(v) => update((c) => (c.autoFillSeconds = v))} />
        </Row>
      </Section>

      <Section title="输入">
        <Row label="保留上次输入" description="隐藏后这段时间内再次唤出，输入框内容还在">
          <Slider value={config.rememberSeconds} min={0} max={60} unit=" 秒" onChange={(v) => update((c) => (c.rememberSeconds = v))} />
        </Row>
      </Section>

      <ProxySection config={config} update={update} />

      <Section title="编辑器">
        <Row label="默认外部编辑器" description="编辑脚本命令、自定义主题样式与配置文件时使用。可以从找到的编辑器里选、浏览选一个程序，也可以写命令（例如 code -n）；留空用系统默认">
          <EditorPath config={config} update={update} />
        </Row>
      </Section>
    </>
  );
}
