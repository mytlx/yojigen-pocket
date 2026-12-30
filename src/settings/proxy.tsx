import { useState } from "preact/hooks";
import { Settings, type ProxyConfig } from "../mygo";
import type { SectionProps } from "./app";
import { Button, Row, Section, Segmented } from "./ui";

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

function proxySummary(proxy: ProxyConfig): string {
  switch (proxy.mode) {
    case "off":
      return "当前：直连，不使用代理";
    case "manual": {
      const host = proxy.host?.trim();
      const port = proxy.port || 0;
      const scheme = proxy.scheme === "socks5" ? "SOCKS5" : "HTTP";
      if (!host || port < 1 || port > 65535) {
        return "当前：自定义代理（请补全服务器地址与端口）";
      }
      return `当前：${scheme} ${host}:${port}`;
    }
    default:
      return "当前：自动跟随系统代理设置";
  }
}

export function ProxySettings({ config, update }: SectionProps) {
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
    <>
      <Section title="网络代理" description={proxySummary(proxy)}>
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
                  placeholder="127.0.0.1"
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
        <Row
          label="连通性测试"
          description={result ? <span class={result.ok ? "st-proxy-ok" : "st-row-error"}>{result.text}</span> : undefined}
          help="向 Cloudflare 探针发起请求，检测当前代理是否可用。"
        >
          <Button onClick={() => void runTest()} disabled={testing}>
            {testing ? "测试中…" : "测试连接"}
          </Button>
        </Row>
      </Section>

      <Section
        title="作用范围"
        help="走代理：翻译、大模型对话与精读、语音朗读（Edge / OpenAI）、词典下载、主程序更新、扩展商店与扩展联网请求。\n始终直连：localhost / 127.0.0.1 / ::1、本地语音引擎（Kokoro）与局域网直传。"
      >
        <Row label="走代理" description="翻译、AI、更新、扩展联网等" />
        <Row label="始终直连" description="本机回环、Kokoro 与局域网直传" />
      </Section>
    </>
  );
}
