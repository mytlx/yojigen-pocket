import { useEffect, useState } from "preact/hooks";
import { CheckCircle2, Copy, Eye, RefreshCw, Trash2 } from "lucide-preact";
import { AI, events, type AIProvider } from "../mygo";
import type { SectionProps } from "./app";
import { Button, Row, Section, Segmented, Text, Toggle } from "./ui";

export const aiKindLabel: Record<string, string> = {
  openai: "OpenAI",
  claude: "Claude",
  gemini: "Gemini",
};

export function isLocalOpenAIURL(raw?: string): boolean {
  if (!raw) return false;
  try {
    const u = new URL(raw.trim());
    const host = u.hostname.toLowerCase();
    if (host === "localhost" || host.endsWith(".local")) return true;
    if (/^(127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(host) || host === "::1") return true;
    return u.protocol === "http:" && !host.includes(".");
  } catch {
    return false;
  }
}

export function isAIReady(p: AIProvider, keys: Record<string, boolean>): boolean {
  if (!p.model?.trim()) return false;
  if (p.kind === "openai") {
    if (!p.baseUrl?.trim()) return false;
    return isLocalOpenAIURL(p.baseUrl) || !!keys[p.id];
  }
  return !!keys[p.id];
}

export function aiReadyLabel(p: AIProvider, keys: Record<string, boolean>): { text: string; ready: boolean } {
  if (!p.model?.trim()) return { text: "未填模型", ready: false };
  if (p.kind === "openai" && !p.baseUrl?.trim()) return { text: "未填地址", ready: false };
  if (p.kind === "openai" && isLocalOpenAIURL(p.baseUrl)) return { text: "已就绪", ready: true };
  if (!keys[p.id]) return { text: "需填密钥", ready: false };
  return { text: "已就绪", ready: true };
}

interface Preset {
  label: string;
  hint: string;
  name: string;
  kind: "openai" | "claude" | "gemini";
  baseUrl: string;
  model: string;
  vision?: boolean;
  noThink?: boolean;
}

const presets: Preset[] = [
  { label: "本地 Ollama", hint: "OpenAI 兼容 · 免密钥", name: "本地 Ollama", kind: "openai", baseUrl: "http://localhost:11434/v1", model: "qwen3:1.7b", noThink: true },
  { label: "DeepSeek", hint: "deepseek-chat", name: "DeepSeek", kind: "openai", baseUrl: "https://api.deepseek.com/v1", model: "deepseek-chat" },
  { label: "通义千问", hint: "qwen-plus", name: "通义千问", kind: "openai", baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1", model: "qwen-plus" },
  { label: "OpenAI", hint: "gpt-4o-mini · 视觉", name: "OpenAI", kind: "openai", baseUrl: "https://api.openai.com/v1", model: "gpt-4o-mini", vision: true },
  { label: "Claude", hint: "claude-opus-5-5 · 视觉", name: "Claude", kind: "claude", baseUrl: "", model: "claude-opus-5-5", vision: true },
  { label: "Gemini", hint: "gemini-2.5-flash · 视觉", name: "Gemini", kind: "gemini", baseUrl: "", model: "gemini-2.5-flash", vision: true, noThink: true },
  { label: "自定义接口", hint: "任意 OpenAI 兼容地址", name: "自定义模型", kind: "openai", baseUrl: "", model: "" },
];

function newProviderID(): string {
  return `ai-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
}

/** AI 模型的密钥输入框：只写不读，保存到系统凭据管理器。 */
function AISecretField({
  id,
  saved,
  onSaved,
  placeholder,
}: {
  id: string;
  saved: boolean;
  onSaved: () => void;
  placeholder: string;
}) {
  const [value, setValue] = useState("");
  const [state, setState] = useState<"" | "saving" | "error">("");
  const save = async () => {
    if (!value.trim()) return;
    setState("saving");
    try {
      await AI.setKey(id, value);
      setValue("");
      setState("");
      onSaved();
    } catch {
      setState("error");
    }
  };
  return (
    <span class="st-inline">
      <input
        class="st-input is-mono"
        style={{ width: "240px" }}
        type="password"
        value={value}
        placeholder={saved ? "已保存，输入新的可替换" : placeholder}
        autocomplete="off"
        onInput={(e) => setValue((e.target as HTMLInputElement).value)}
        onKeyDown={(e) => e.key === "Enter" && void save()}
        onBlur={() => void save()}
      />
      {saved && state !== "error" ? <CheckCircle2 size={16} class="st-ok" /> : null}
      {saved && (
        <Button onClick={() => void AI.setKey(id, "").then(onSaved)} title="清除已保存的密钥">
          清除
        </Button>
      )}
      {state === "error" && <span class="st-row-error">保存失败</span>}
    </span>
  );
}

/** AI 模型池：扁平管理所有可用 AI 模型（OpenAI 兼容 / Claude / Gemini），翻译、精读、识图统一从这里选用。 */
export function AIModelSettings({ config, update, flash }: SectionProps) {
  const providers = config.ai?.providers ?? [];
  const [keys, setKeys] = useState<Record<string, boolean>>({});
  const [openID, setOpenID] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const [confirmDel, setConfirmDel] = useState<string | null>(null);
  const [tests, setTests] = useState<Record<string, { text: string; error?: boolean; busy?: boolean }>>({});
  const [modelsByID, setModelsByID] = useState<Record<string, { list: string[]; busy?: boolean; note?: string; error?: boolean }>>({});

  const refreshKeys = () => void AI.keyStatus().then(setKeys);

  useEffect(() => {
    refreshKeys();
    return events.configChanged.on(refreshKeys);
  }, []);

  useEffect(() => {
    if (!confirmDel) return;
    const t = setTimeout(() => setConfirmDel(null), 3000);
    return () => clearTimeout(t);
  }, [confirmDel]);

  const addFromPreset = (preset: Preset) => {
    const id = newProviderID();
    const item: AIProvider = {
      id,
      name: preset.name,
      kind: preset.kind,
      baseUrl: preset.baseUrl || undefined,
      model: preset.model,
      vision: preset.vision || undefined,
      noThink: preset.noThink || undefined,
    };
    update((c) => {
      c.ai.providers = [...(c.ai.providers ?? []), item];
    });
    setAdding(false);
    setOpenID(id);
  };

  const patchProvider = (id: string, fn: (p: AIProvider) => void) => {
    update((c) => {
      const target = c.ai.providers.find((x) => x.id === id);
      if (target) fn(target);
    });
  };

  const duplicateProvider = async (src: AIProvider) => {
    const id = newProviderID();
    const copy: AIProvider = { ...src, id, name: `${src.name} 副本` };
    update((c) => {
      const idx = c.ai.providers.findIndex((x) => x.id === src.id);
      const next = [...c.ai.providers];
      next.splice(idx >= 0 ? idx + 1 : next.length, 0, copy);
      c.ai.providers = next;
    });
    try {
      await AI.copyKey(src.id, id);
      refreshKeys();
    } catch {
      flash("副本已创建，但密钥复制失败，请手动填写", true);
    }
    setOpenID(id);
  };

  const deleteProvider = async (id: string) => {
    setConfirmDel(null);
    if (openID === id) setOpenID(null);
    update((c) => {
      c.ai.providers = c.ai.providers.filter((x) => x.id !== id);
      c.translate.services = c.translate.services.filter((s) => s.id !== id);
      if (c.translate.study.providers?.length) {
        c.translate.study.providers = c.translate.study.providers.filter((x) => x !== id);
      }
      if (c.ocr.engines?.length) {
        const rest = c.ocr.engines.filter((x) => x !== id);
        c.ocr.engines = rest.length ? rest : ["system"];
      }
    });
    try {
      await AI.deleteKey(id);
    } catch {
      // ignore missing key
    }
    refreshKeys();
  };

  const runTest = async (id: string) => {
    setTests((m) => ({ ...m, [id]: { text: "", busy: true } }));
    try {
      const msg = await AI.test(id);
      setTests((m) => ({ ...m, [id]: { text: msg } }));
    } catch (e) {
      setTests((m) => ({ ...m, [id]: { text: e instanceof Error ? e.message : String(e), error: true } }));
    }
  };

  const fetchModels = async (id: string) => {
    setModelsByID((m) => ({ ...m, [id]: { list: m[id]?.list ?? [], busy: true } }));
    try {
      const list = await AI.fetchModels(id);
      setModelsByID((m) => ({ ...m, [id]: { list: list ?? [], busy: false, note: `已获取 ${(list ?? []).length} 个模型` } }));
    } catch (e) {
      setModelsByID((m) => ({
        ...m,
        [id]: { list: m[id]?.list ?? [], busy: false, note: e instanceof Error ? e.message : String(e), error: true },
      }));
    }
  };

  return (
    <Section
      title="AI 模型"
      description="统一管理所有 API 密钥与模型，翻译、精读、识图可按需选用和排序"
      help="扁平结构：每条记录就是一个可直接调用的模型。同一家服务商想配多个模型时，点卡片上的「复制」会自动带过去密钥。"
      actions={
        providers.length > 0 && (
          <Button primary={!adding} onClick={() => setAdding(!adding)}>
            {adding ? "收起" : "添加模型"}
          </Button>
        )
      }
      before={
        (adding || providers.length === 0) && (
          <div class="st-card st-ai-presets">
            <div class="st-row-desc">{providers.length === 0 ? "选择模板添加第一个 AI 模型：" : "选择模板新建条目："}</div>
            <div class="st-ai-preset-grid">
              {presets.map((p) => (
                <button key={p.label} type="button" class="st-ai-preset-card" onClick={() => addFromPreset(p)}>
                  <strong>{p.label}</strong>
                  <span>{p.hint}</span>
                </button>
              ))}
            </div>
          </div>
        )
      }
    >
      {providers.length > 0 && providers.map((p) => {
        const shown = openID === p.id;
        const status = aiReadyLabel(p, keys);
        const test = tests[p.id];
        const fetched = modelsByID[p.id];
        const keyPlaceholder = p.kind === "claude" ? "sk-ant-…" : p.kind === "gemini" ? "AIza…" : "sk-…";
        const basePlaceholder =
          p.kind === "claude"
            ? "https://api.anthropic.com"
            : p.kind === "gemini"
              ? "https://generativelanguage.googleapis.com"
              : "https://api.openai.com/v1";
        return (
          <div class="st-svc" key={p.id} data-ai={p.id}>
            <div class="st-svc-head">
              <button type="button" class="st-svc-name" aria-expanded={shown} onClick={() => setOpenID(shown ? null : p.id)}>
                <strong>{p.name}</strong>
                <span class="st-tag">{aiKindLabel[p.kind] ?? p.kind}</span>
                {p.vision && (
                  <span class="st-tag st-ai-vision">
                    <Eye size={10} /> 视觉
                  </span>
                )}
                <span class={`st-svc-state${status.ready ? " is-ready" : ""}`}>{status.text}</span>
                <span class="st-row-desc st-ai-model-sub">{p.model || "未设置模型"}</span>
              </button>
              <Button title="复制一条（自动继承密钥）" onClick={() => void duplicateProvider(p)}>
                <Copy size={13} /> 复制
              </Button>
              <Button onClick={() => setOpenID(shown ? null : p.id)}>{shown ? "收起" : "配置"}</Button>
              <Button
                danger={confirmDel === p.id}
                title={confirmDel === p.id ? "再点一次确认删除" : "删除该模型条目"}
                onClick={() => (confirmDel === p.id ? void deleteProvider(p.id) : setConfirmDel(p.id))}
              >
                {confirmDel === p.id ? "确认删除" : <Trash2 size={13} />}
              </Button>
            </div>
            {shown && (
              <div class="st-svc-body">
                <Row label="名称" description="方便在翻译、精读、识图列表中区分">
                  <Text value={p.name} width={240} placeholder="如：Fedora Qwen3" onChange={(v) => patchProvider(p.id, (x) => (x.name = v))} />
                </Row>
                <Row label="接口类型">
                  <Segmented
                    value={p.kind as "openai" | "claude" | "gemini"}
                    options={[
                      { value: "openai", label: "OpenAI 兼容" },
                      { value: "claude", label: "Claude" },
                      { value: "gemini", label: "Gemini" },
                    ]}
                    onChange={(v) => patchProvider(p.id, (x) => (x.kind = v))}
                  />
                </Row>
                <Row
                  label="接口地址"
                  description={p.kind === "openai" ? "填到 /v1 为止" : "留空使用官方地址"}
                  help={
                    p.kind === "openai"
                      ? "本地 Ollama：http://localhost:11434/v1\nDeepSeek：https://api.deepseek.com/v1\n通义千问：https://dashscope.aliyuncs.com/compatible-mode/v1"
                      : undefined
                  }
                >
                  <Text
                    value={p.baseUrl ?? ""}
                    width={280}
                    mono
                    placeholder={basePlaceholder}
                    onChange={(v) => patchProvider(p.id, (x) => (x.baseUrl = v.trim()))}
                  />
                </Row>
                <Row label="API 密钥" description={p.kind === "openai" ? "本地或局域网服务可留空" : "保存在系统凭据管理器"}>
                  <AISecretField id={p.id} saved={!!keys[p.id]} onSaved={refreshKeys} placeholder={keyPlaceholder} />
                </Row>
                <Row
                  label="模型名称"
                  description={fetched?.note && !fetched.error ? fetched.note : "可手填或点右侧拉取"}
                  error={fetched?.error ? fetched.note : undefined}
                >
                  <span class="st-inline">
                    <input
                      class="st-input is-mono"
                      style={{ width: "220px" }}
                      list={`ai-models-${p.id}`}
                      value={p.model}
                      placeholder={p.kind === "gemini" ? "gemini-2.5-flash" : p.kind === "claude" ? "claude-opus-5-5" : "如 deepseek-chat"}
                      spellcheck={false}
                      autocomplete="off"
                      onInput={(e) => patchProvider(p.id, (x) => (x.model = (e.target as HTMLInputElement).value.trim()))}
                    />
                    <datalist id={`ai-models-${p.id}`}>
                      {(fetched?.list ?? []).map((m) => (
                        <option key={m} value={m} />
                      ))}
                    </datalist>
                    <Button disabled={fetched?.busy} onClick={() => void fetchModels(p.id)}>
                      <RefreshCw size={13} /> {fetched?.busy ? "拉取中…" : "拉取列表"}
                    </Button>
                  </span>
                </Row>
                <Row label="支持视觉（看图）" description="勾选后会在文字识别引擎列表中优先展示">
                  <Toggle label="支持视觉" checked={!!p.vision} onChange={(v) => patchProvider(p.id, (x) => (x.vision = v))} />
                </Row>
                {(p.kind === "openai" || p.kind === "gemini") && (
                  <Row
                    label="关闭思考模式"
                    description={p.kind === "gemini" ? "发送 thinkingBudget: 0 加快响应" : "对 Qwen3 / Ollama 等模型关闭思考，加快响应"}
                  >
                    <Toggle label="关闭思考模式" checked={!!p.noThink} onChange={(v) => patchProvider(p.id, (x) => (x.noThink = v))} />
                  </Row>
                )}
                <Row
                  label="连通性测试"
                  description={test && !test.error ? test.text : undefined}
                  error={test?.error ? test.text : undefined}
                >
                  <Button disabled={test?.busy || !status.ready} onClick={() => void runTest(p.id)}>
                    {test?.busy ? "测试中…" : "测试连接"}
                  </Button>
                </Row>
              </div>
            )}
          </div>
        );
      })}
    </Section>
  );
}
