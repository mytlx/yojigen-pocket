import type { ComponentChildren } from "preact";
import { useEffect, useState } from "preact/hooks";
import { CheckCircle2, ChevronDown, ChevronUp } from "lucide-preact";
import { Dictionary, Launcher, Translator, events, type ServiceStatus, type Status } from "../mygo";
import type { SectionProps } from "./app";
import { Button, Row, Section, Segmented, Text, Toggle } from "./ui";

export const KEY = {
  claude: "translate.claude",
  openai: "translate.openai",
  youdao: "translate.youdao",
  baidu: "translate.baidu",
  study: "translate.study",
} as const;

/** 密钥输入：只写不读。保存到系统的凭据管理器，界面上只显示有没有填。 */
export function SecretField({
  name,
  saved,
  onSaved,
  placeholder,
}: {
  name: string;
  saved: boolean;
  onSaved: () => void;
  placeholder: string;
}) {
  const [value, setValue] = useState("");
  const [state, setState] = useState<"" | "saving" | "saved" | "error">("");
  const save = async () => {
    if (!value.trim()) return;
    setState("saving");
    try {
      await Translator.setKey(name, value);
      setValue("");
      setState("saved");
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
        <Button onClick={() => void Translator.setKey(name, "").then(onSaved)} title="删除保存的密钥">
          清除
        </Button>
      )}
      {state === "error" && <span class="st-row-error">保存失败</span>}
    </span>
  );
}

type ServiceID = "claude" | "openai" | "youdao" | "baidu";

const services: Record<ServiceID, { name: string; hint: string }> = {
  claude: { name: "Claude", hint: "大模型，译文自然，也能用来 AI 精读" },
  openai: { name: "OpenAI 兼容接口", hint: "DeepSeek、通义千问、Kimi、智谱、本地 Ollama，以及翻译专用模型 qwen-mt" },
  youdao: { name: "有道智云", hint: "单词带音标、释义和短语" },
  baidu: { name: "百度翻译", hint: "速度快，适合长句" },
};

const mb = (n: number) => `${(n / 1e6).toFixed(n < 1e7 ? 1 : 0)} MB`;

/** 一个离线词库：没装时可以下载或从文件导入，装好后可以更新和删除。 */
function DictPack({ pack: p }: { pack: Status }) {
  const [error, setError] = useState("");
  const [confirm, setConfirm] = useState(false);
  const act = (fn: () => Promise<unknown>) => {
    setError("");
    setConfirm(false);
    void fn().catch((e: Error) => setError(e.message));
  };
  useEffect(() => {
    if (!confirm) return;
    const t = setTimeout(() => setConfirm(false), 3000);
    return () => clearTimeout(t);
  }, [confirm]);
  const size = p.sources.reduce((n, s) => n + s.size, 0);
  const percent = p.phase === "download" && p.total ? Math.min(100, Math.round(((p.done ?? 0) / p.total) * 100)) : 0;
  const working = p.phase === "wait" ? "排队中…" : p.phase === "download" ? `正在下载 ${percent}%（${mb(p.done ?? 0)} / ${mb(p.total ?? 0)}）` : p.phase ? "下载好了，正在整理…" : "";
  return (
    <div class="st-dict" data-dict={p.id}>
      <Row
        label={<>{p.name}{p.installed && <CheckCircle2 size={14} class="st-ok st-dict-ok" />}</>}
        description={
          <>
            {p.desc}
            <br />
            {working || (p.installed ? `${(p.count ?? 0).toLocaleString()} 条，占用 ${mb(p.bytes ?? 0)}` : `下载 ${mb(size)}`)} · {p.license} ·{" "}
            <button type="button" class="st-link" onClick={() => void Launcher.openExternal(p.home)}>数据来源</button>
          </>
        }
        error={error || p.error || undefined}
      >
        <span class="st-inline">
          {p.phase ? (
            <Button onClick={() => act(() => Dictionary.cancel(p.id))}>取消</Button>
          ) : (
            <>
              <Button title={`选择已经下载好的文件：${p.sources.map((s) => s.name).join("、")}`} onClick={() => act(() => Dictionary.import(p.id))}>从文件导入</Button>
              {p.installed && (
                <Button danger onClick={() => (confirm ? act(() => Dictionary.remove(p.id)) : setConfirm(true))}>{confirm ? "再点一次删除" : "删除"}</Button>
              )}
              <Button primary={!p.installed} onClick={() => act(() => Dictionary.install(p.id))}>{p.installed ? "重新下载" : "下载"}</Button>
            </>
          )}
        </span>
      </Row>
      {p.phase && (
        <div class={`st-progress${p.phase === "download" ? "" : " is-busy"}`}>
          <span style={{ width: p.phase === "download" ? `${percent}%` : undefined }} />
        </div>
      )}
    </div>
  );
}

/** 翻译：离线词典、按优先级排列的翻译服务、AI 精读。 */
export function TranslateSettings({ config, update, navigate }: SectionProps) {
  const t = config.translate;
  const set = (fn: (x: typeof t) => void) => update((c) => fn(c.translate));
  const [keys, setKeys] = useState<Record<string, boolean>>({});
  const [status, setStatus] = useState<ServiceStatus | null>(null);
  const [packs, setPacks] = useState<Status[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const [tests, setTests] = useState<Record<string, { text: string; error?: boolean; busy?: boolean }>>({});
  const refresh = () => {
    void Translator.keyStatus().then(setKeys);
    void Translator.serviceStatus().then(setStatus);
  };

  useEffect(() => {
    refresh();
    void Dictionary.status().then(setPacks);
    const offs = [events.configChanged.on(refresh), events.dictChanged.on(setPacks)];
    return () => offs.forEach((off) => off());
  }, []);

  const ready = (id: string) => !!status?.services.find((s) => s.id === id)?.ready;

  const move = (i: number, by: number) =>
    set((x) => {
      const [item] = x.services.splice(i, 1);
      x.services.splice(i + by, 0, item!);
    });

  const runTest = async (id: string) => {
    setTests((m) => ({ ...m, [id]: { text: "", busy: true } }));
    let res: { text: string; error?: boolean };
    try {
      const out = await Translator.test(id);
      res = { text: id === "study" ? `可以用，模型是 ${out}` : `可以用：Hello, world → ${out}` };
    } catch (e) {
      res = { text: (e as Error).message, error: true };
    }
    setTests((m) => ({ ...m, [id]: res }));
  };

  const study = t.study.provider as "auto" | "claude" | "openai" | "own";
  const autoRun = t.autoRun as "pause" | "paste" | "off";

  const fields: Record<ServiceID, ComponentChildren> = {
    claude: (
      <>
        <Row label="API 密钥" description="在 console.anthropic.com 创建">
          <SecretField name={KEY.claude} saved={!!keys[KEY.claude]} onSaved={refresh} placeholder="sk-ant-…" />
        </Row>
        <Row label="模型" description="默认 claude-opus-5-5；想更快更省可以换成 claude-haiku-5-5">
          <Text value={t.claude.model} width={240} mono onChange={(v) => set((x) => (x.claude.model = v.trim()))} />
        </Row>
        <Row label="接口地址" description="留空使用官方地址；用代理或转发服务时填写">
          <Text value={t.claude.baseUrl ?? ""} width={240} mono placeholder="https://api.anthropic.com" onChange={(v) => set((x) => (x.claude.baseUrl = v.trim()))} />
        </Row>
      </>
    ),
    openai: (
      <>
        <Row label="接口地址" description="填到 /v1 为止。本地 Ollama 是 http://localhost:11434/v1，通义千问是 https://dashscope.aliyuncs.com/compatible-mode/v1">
          <Text value={t.openai.baseUrl ?? ""} width={280} mono placeholder="https://api.openai.com/v1" onChange={(v) => set((x) => (x.openai.baseUrl = v.trim()))} />
        </Row>
        <Row label="模型" description="填服务商给的模型名称。qwen-mt-plus 这类翻译专用模型会自动换成它要求的参数">
          <Text value={t.openai.model} width={240} mono placeholder="例如 deepseek-chat" onChange={(v) => set((x) => (x.openai.model = v.trim()))} />
        </Row>
        <Row label="API 密钥" description="本地或局域网 Ollama 可留空">
          <SecretField name={KEY.openai} saved={!!keys[KEY.openai]} onSaved={refresh} placeholder="sk-…（本地可留空）" />
        </Row>
        <Row label="关闭思考模式" description="对 Qwen3 / Ollama 等支持思考的模型发送 reasoning_effort: none 与 /no_think，大幅加快翻译和精读响应">
          <Toggle label="关闭思考模式" checked={!!t.openai.noThink} onChange={(v) => set((x) => (x.openai.noThink = v))} />
        </Row>
      </>
    ),
    youdao: (
      <>
        <Row label="应用 ID" description="在有道智云 ai.youdao.com 创建「文本翻译」应用">
          <Text value={t.youdaoAppKey ?? ""} width={240} mono onChange={(v) => set((x) => (x.youdaoAppKey = v.trim()))} />
        </Row>
        <Row label="应用密钥">
          <SecretField name={KEY.youdao} saved={!!keys[KEY.youdao]} onSaved={refresh} placeholder="应用密钥" />
        </Row>
      </>
    ),
    baidu: (
      <>
        <Row label="APP ID" description="在百度翻译开放平台 fanyi-api.baidu.com 申请">
          <Text value={t.baiduAppId ?? ""} width={240} mono onChange={(v) => set((x) => (x.baiduAppId = v.trim()))} />
        </Row>
        <Row label="密钥">
          <SecretField name={KEY.baidu} saved={!!keys[KEY.baidu]} onSaved={refresh} placeholder="密钥" />
        </Row>
      </>
    ),
  };

  return (
    <>
      <Section
        title="离线词典"
        description="查单词不联网，边输入边出结果。词库不随应用安装，需要哪个下载哪个；数据都来自公开的词典项目。"
      >
        {packs.map((p) => <DictPack key={p.id} pack={p} />)}
        <Row label="词典查到的词不自动联网" description="关掉后，查词典的同时也请求翻译服务。目标语言不是中文或英语时，词典帮不上忙，照样联网。按回车随时可以联网翻译">
          <Toggle label="词典查到的词不自动联网" checked={t.dictFirst} onChange={(v) => set((x) => (x.dictFirst = v))} />
        </Row>
      </Section>

      <Section
        title="翻译服务"
        description="几个服务可以同时配好，翻译时从上往下用：没填密钥的和关掉的跳过，失败或太久没回应就换下一个。密钥保存在系统的凭据管理器（钥匙串 / Windows 凭据管理器）里，不写进配置文件。"
      >
        {t.services.map((s, i) => {
          const info = services[s.id as ServiceID];
          if (!info) return null;
          const shown = open === s.id;
          const test = tests[s.id];
          return (
            <div class={`st-svc${s.on ? "" : " is-off"}`} key={s.id} data-service={s.id}>
              <div class="st-svc-head">
                <span class="st-svc-order">
                  <button type="button" title="提高优先级" aria-label={`提高${info.name}的优先级`} disabled={i === 0} onClick={() => move(i, -1)}><ChevronUp size={14} /></button>
                  <button type="button" title="降低优先级" aria-label={`降低${info.name}的优先级`} disabled={i === t.services.length - 1} onClick={() => move(i, 1)}><ChevronDown size={14} /></button>
                </span>
                <button type="button" class="st-svc-name" aria-expanded={shown} onClick={() => setOpen(shown ? null : s.id)}>
                  <strong>{info.name}</strong>
                  <span class={`st-svc-state${ready(s.id) && s.on ? " is-ready" : ""}`}>{!ready(s.id) ? "未配置" : s.on ? "已配置" : "已停用"}</span>
                  <span class="st-row-desc">{info.hint}</span>
                </button>
                <Button onClick={() => setOpen(shown ? null : s.id)}>{shown ? "收起" : "配置"}</Button>
                <Toggle label={`启用${info.name}`} checked={s.on} onChange={(v) => set((x) => (x.services[i]!.on = v))} />
              </div>
              {shown && (
                <div class="st-svc-body">
                  {fields[s.id as ServiceID]}
                  <Row label="试一下" description={test && !test.error ? test.text : undefined} error={test?.error ? test.text : undefined}>
                    <Button disabled={test?.busy || !ready(s.id)} title={ready(s.id) ? undefined : "先填好上面几项"} onClick={() => void runTest(s.id)}>
                      {test?.busy ? "正在测试…" : "测试连接"}
                    </Button>
                  </Row>
                </div>
              )}
            </div>
          );
        })}
      </Section>

      <Section title="AI 精读" description="用大模型细讲一个词或一段话：词根词源、搭配、近义词辨析、语法结构。划词浮窗里的「AI 讲解」也用它。只有点了才会调用，不会自动触发。">
        <Row
          label="使用"
          description={
            {
              auto: "用上面填好的 Claude 或 OpenAI 兼容接口，按优先级选。在翻译服务里关掉的也能用；qwen-mt 这类翻译专用模型会跳过",
              claude: "和上面的 Claude 共用接口地址和密钥",
              openai: "和上面的 OpenAI 兼容接口共用接口地址和密钥",
              own: "单独填一套接口，和翻译服务互不影响",
            }[study]
          }
        >
          <Segmented
            value={study}
            options={[
              { value: "auto", label: "自动" },
              { value: "claude", label: "Claude" },
              { value: "openai", label: "OpenAI 兼容" },
              { value: "own", label: "单独配置" },
            ]}
            onChange={(v) => set((x) => (x.study.provider = v))}
          />
        </Row>
        {(study === "claude" || study === "openai") && (
          <Row label="模型" description="留空和翻译用同一个。翻译用小模型、精读用大模型时在这里填">
            <Text
              value={t.study.model ?? ""}
              width={240}
              mono
              placeholder={(study === "claude" ? t.claude.model : t.openai.model) || "和翻译一样"}
              onChange={(v) => set((x) => (x.study.model = v.trim()))}
            />
          </Row>
        )}
        {study === "own" && (
          <>
            <Row label="接口类型">
              <Segmented
                value={t.study.own.kind as "openai" | "claude"}
                options={[
                  { value: "openai", label: "OpenAI 兼容" },
                  { value: "claude", label: "Claude" },
                ]}
                onChange={(v) => set((x) => (x.study.own.kind = v))}
              />
            </Row>
            <Row label="接口地址" description={t.study.own.kind === "claude" ? "留空使用官方地址" : "填到 /v1 为止"}>
              <Text
                value={t.study.own.baseUrl ?? ""}
                width={280}
                mono
                placeholder={t.study.own.kind === "claude" ? "https://api.anthropic.com" : "https://api.openai.com/v1"}
                onChange={(v) => set((x) => (x.study.own.baseUrl = v.trim()))}
              />
            </Row>
            <Row label="模型" description="填对话模型的名称，不能用翻译专用模型">
              <Text value={t.study.own.model} width={240} mono placeholder={t.study.own.kind === "claude" ? "claude-opus-5-5" : "例如 deepseek-chat"} onChange={(v) => set((x) => (x.study.own.model = v.trim()))} />
            </Row>
            <Row label="API 密钥" description="和翻译服务的密钥分开保存；本地或局域网 Ollama 可留空">
              <SecretField name={KEY.study} saved={!!keys[KEY.study]} onSaved={refresh} placeholder="sk-…（本地可留空）" />
            </Row>
            {t.study.own.kind === "openai" && (
              <Row label="关闭思考模式" description="对 Qwen3 / Ollama 等支持思考的模型关闭思考，大幅加快响应">
                <Toggle label="关闭思考模式" checked={!!t.study.own.noThink} onChange={(v) => set((x) => (x.study.own.noThink = v))} />
              </Row>
            )}
          </>
        )}
        <Row
          label="试一下"
          description={tests.study && !tests.study.error ? tests.study.text : status?.study ? `现在用的模型：${status.studyModel}` : undefined}
          error={tests.study?.error ? tests.study.text : status?.studyNote || undefined}
        >
          <Button disabled={tests.study?.busy || !status?.study} onClick={() => void runTest("study")}>{tests.study?.busy ? "正在测试…" : "测试连接"}</Button>
        </Row>
      </Section>

      <Section title="翻译选项">
        <Row
          label="自动翻译"
          description={
            {
              pause: `粘贴句子后马上翻译；自己输入时，停下来不到一秒就翻译。${t.dictFirst ? "词典查得到的词不会自动联网" : "单词也会自动联网"}`,
              paste: "只在粘贴时自动翻译，自己输入的按回车才翻译",
              off: "都按回车才翻译",
            }[autoRun]
          }
        >
          <Segmented
            value={autoRun}
            options={[
              { value: "pause", label: "粘贴和停顿时" },
              { value: "paste", label: "只在粘贴时" },
              { value: "off", label: "关闭" },
            ]}
            onChange={(v) => set((x) => (x.autoRun = v))}
          />
        </Row>
        <Row
          label="翻译完自动朗读译文"
          description={
            <>
              发音引擎与各语言音色独立配置。
              <button type="button" class="st-pill-link" onClick={() => navigate("speech")}>
                语音朗读设置 →
              </button>
            </>
          }
        >
          <Toggle label="自动朗读" checked={t.autoSpeak} onChange={(v) => set((x) => (x.autoSpeak = v))} />
        </Row>
      </Section>
    </>
  );
}
