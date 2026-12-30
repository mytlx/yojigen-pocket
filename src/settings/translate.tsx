import { useEffect, useState } from "preact/hooks";
import { CheckCircle2, ChevronDown, ChevronUp, Trash2 } from "lucide-preact";
import { AI, Dictionary, Launcher, Translator, events, type AIProvider, type ServiceStatus, type Status } from "../mygo";
import { aiKindLabel, aiReadyLabel } from "./ai";
import type { SectionProps } from "./app";
import { Button, Row, Section, Segmented, Text, Toggle } from "./ui";

export const KEY = {
  youdao: "translate.youdao",
  baidu: "translate.baidu",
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

const traditionalMeta: Record<string, { name: string; hint: string }> = {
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

/** 翻译：离线词典、统一服务优先级（AI 模型池 + 有道/百度）、AI 精读顺序。 */
export function TranslateSettings({ config, update, navigate }: SectionProps) {
  const t = config.translate;
  const aiProviders = config.ai?.providers ?? [];
  const aiByID = new Map<string, AIProvider>(aiProviders.map((p) => [p.id, p]));
  const set = (fn: (x: typeof t) => void) => update((c) => fn(c.translate));
  const [keys, setKeys] = useState<Record<string, boolean>>({});
  const [aiKeys, setAIKeys] = useState<Record<string, boolean>>({});
  const [status, setStatus] = useState<ServiceStatus | null>(null);
  const [packs, setPacks] = useState<Status[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const [pickingSvc, setPickingSvc] = useState(false);
  const [pickingStudy, setPickingStudy] = useState(false);
  const [tests, setTests] = useState<Record<string, { text: string; error?: boolean; busy?: boolean }>>({});

  const refresh = () => {
    void Translator.keyStatus().then(setKeys);
    void AI.keyStatus().then(setAIKeys);
    void Translator.serviceStatus().then(setStatus);
  };

  useEffect(() => {
    refresh();
    void Dictionary.status().then(setPacks);
    const offs = [events.configChanged.on(refresh), events.dictChanged.on(setPacks)];
    return () => offs.forEach((off) => off());
  }, []);

  const ready = (id: string) => !!status?.services.find((s) => s.id === id)?.ready;

  const moveService = (i: number, by: number) =>
    set((x) => {
      const [item] = x.services.splice(i, 1);
      x.services.splice(i + by, 0, item!);
    });

  const addServiceAI = (id: string) => {
    set((x) => {
      if (x.services.some((s) => s.id === id)) return;
      // 新增的 AI 模型插在传统服务前面，更符合直觉
      const firstTrad = x.services.findIndex((s) => s.id === "youdao" || s.id === "baidu");
      const entry = { id, on: true };
      if (firstTrad >= 0) x.services.splice(firstTrad, 0, entry);
      else x.services.push(entry);
    });
    setPickingSvc(false);
  };

  const removeServiceAI = (id: string) => {
    set((x) => {
      x.services = x.services.filter((s) => s.id !== id);
    });
  };

  const studyList = t.study.providers ?? [];
  const moveStudy = (i: number, by: number) =>
    set((x) => {
      const list = [...(x.study.providers ?? [])];
      const [item] = list.splice(i, 1);
      list.splice(i + by, 0, item!);
      x.study.providers = list;
    });
  const addStudyAI = (id: string) => {
    set((x) => {
      const list = [...(x.study.providers ?? [])];
      if (!list.includes(id)) list.push(id);
      x.study.providers = list;
    });
    setPickingStudy(false);
  };
  const removeStudyAI = (id: string) => {
    set((x) => {
      x.study.providers = (x.study.providers ?? []).filter((v) => v !== id);
    });
  };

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

  const autoRun = t.autoRun as "pause" | "paste" | "off";
  const unusedSvcAI = aiProviders.filter((p) => !t.services.some((s) => s.id === p.id));
  const unusedStudyAI = aiProviders.filter((p) => !studyList.includes(p.id));

  return (
    <>
      <Section title="离线词典" description="查单词不联网，边输入边出结果，词库按需下载">
        {packs.map((p) => <DictPack key={p.id} pack={p} />)}
        <Row label="词典查到的词不自动联网" description="关闭后同时请求在线翻译，按回车随时可联网">
          <Toggle label="词典查到的词不自动联网" checked={t.dictFirst} onChange={(v) => set((x) => (x.dictFirst = v))} />
        </Row>
      </Section>

      <Section
        title="翻译服务"
        description="按从上到下优先级调用，失败自动切换下一个"
        help="AI 模型在「设置 → AI 模型」中统一管理密钥与地址；有道与百度为传统翻译接口，在此处配置。"
        actions={
          <span class="st-inline">
            <Button onClick={() => navigate("ai")}>管理 AI 模型</Button>
            <Button primary={!pickingSvc} disabled={unusedSvcAI.length === 0} onClick={() => setPickingSvc(!pickingSvc)}>
              {pickingSvc ? "收起" : "添加模型"}
            </Button>
          </span>
        }
        before={
          pickingSvc && unusedSvcAI.length > 0 && (
            <div class="st-card st-picker-card">
              <span class="st-row-desc">从 AI 模型池添加：</span>
              {unusedSvcAI.map((p) => (
                <button key={p.id} type="button" class="st-picker-item" onClick={() => addServiceAI(p.id)}>
                  <span>{p.name}</span>
                  <span class="st-tag">{aiKindLabel[p.kind] ?? p.kind}</span>
                </button>
              ))}
            </div>
          )
        }
      >
        {aiProviders.length === 0 && (
          <div class="st-notice">
            <span>
              还没有添加 AI 模型。
              <button type="button" class="st-pill-link" onClick={() => navigate("ai")}>去「AI 模型」添加 →</button>
            </span>
          </div>
        )}
        {t.services.map((s, i) => {
          const trad = traditionalMeta[s.id];
          const ai = aiByID.get(s.id);
          if (!trad && !ai) return null;
          const isTrad = !!trad;
          const name = ai ? ai.name : trad!.name;
          const hint = ai ? ai.model : trad!.hint;
          const shown = open === s.id;
          const test = tests[s.id];
          const isReady = ready(s.id);
          return (
            <div class={`st-svc${s.on ? "" : " is-off"}`} key={s.id} data-service={s.id}>
              <div class="st-svc-head">
                <span class="st-svc-order">
                  <button type="button" title="提高优先级" aria-label={`提高${name}的优先级`} disabled={i === 0} onClick={() => moveService(i, -1)}><ChevronUp size={14} /></button>
                  <button type="button" title="降低优先级" aria-label={`降低${name}的优先级`} disabled={i === t.services.length - 1} onClick={() => moveService(i, 1)}><ChevronDown size={14} /></button>
                </span>
                <div class="st-svc-name" onClick={() => isTrad && setOpen(shown ? null : s.id)}>
                  <strong>{name}</strong>
                  {ai && <span class="st-tag">{aiKindLabel[ai.kind] ?? ai.kind}</span>}
                  <span class={`st-svc-state${isReady && s.on ? " is-ready" : ""}`}>{!isReady ? "未配置" : s.on ? "已就绪" : "已停用"}</span>
                  <span class={`st-row-desc${ai ? " st-ai-model-sub" : ""}`}>{hint}</span>
                </div>
                <Button disabled={test?.busy || !isReady} onClick={() => void runTest(s.id)}>
                  {test?.busy ? "测试中…" : "测试"}
                </Button>
                {isTrad ? (
                  <Button onClick={() => setOpen(shown ? null : s.id)}>{shown ? "收起" : "配置"}</Button>
                ) : (
                  <Button title="从翻译列表中移除（不会删除 AI 模型）" onClick={() => removeServiceAI(s.id)}>
                    <Trash2 size={13} />
                  </Button>
                )}
                <Toggle label={`启用${name}`} checked={s.on} onChange={(v) => set((x) => (x.services[i]!.on = v))} />
              </div>
              {test && !test.busy && (
                <div class={test.error ? "st-test-error" : "st-test-ok"} style={{ padding: "0 14px 8px 46px" }}>
                  {test.text}
                </div>
              )}
              {isTrad && shown && (
                <div class="st-svc-body">
                  {s.id === "youdao" ? (
                    <>
                      <Row label="应用 ID" description="在有道智云创建「文本翻译」应用">
                        <Text value={t.youdaoAppKey ?? ""} width={240} mono onChange={(v) => set((x) => (x.youdaoAppKey = v.trim()))} />
                      </Row>
                      <Row label="应用密钥">
                        <SecretField name={KEY.youdao} saved={!!keys[KEY.youdao]} onSaved={refresh} placeholder="应用密钥" />
                      </Row>
                    </>
                  ) : (
                    <>
                      <Row label="APP ID" description="在百度翻译开放平台申请">
                        <Text value={t.baiduAppId ?? ""} width={240} mono onChange={(v) => set((x) => (x.baiduAppId = v.trim()))} />
                      </Row>
                      <Row label="密钥">
                        <SecretField name={KEY.baidu} saved={!!keys[KEY.baidu]} onSaved={refresh} placeholder="密钥" />
                      </Row>
                    </>
                  )}
                </div>
              )}
            </div>
          );
        })}
      </Section>

      <Section
        title="AI 精读"
        description="用大模型细讲词源、搭配与语法，仅手动点击时调用"
        actions={
          <span class="st-inline">
            <Button onClick={() => navigate("ai")}>管理 AI 模型</Button>
            <Button primary={!pickingStudy} disabled={unusedStudyAI.length === 0} onClick={() => setPickingStudy(!pickingStudy)}>
              {pickingStudy ? "收起" : "添加模型"}
            </Button>
          </span>
        }
        before={
          pickingStudy && unusedStudyAI.length > 0 && (
            <div class="st-card st-picker-card">
              <span class="st-row-desc">选择要用于精读的模型：</span>
              {unusedStudyAI.map((p) => (
                <button key={p.id} type="button" class="st-picker-item" onClick={() => addStudyAI(p.id)}>
                  <span>{p.name}</span>
                  <span class="st-tag">{aiKindLabel[p.kind] ?? p.kind}</span>
                </button>
              ))}
            </div>
          )
        }
      >
        {studyList.length === 0 ? (
          <Row
            label="自动模式"
            description={
              status?.study
                ? `按 AI 模型池顺序自动选用（当前首选：${status.studyModel}）`
                : "按 AI 模型池顺序自动选用已就绪的对话模型"
            }
          />
        ) : (
          studyList.map((id, i) => {
            const p = aiByID.get(id);
            if (!p) return null;
            const st = aiReadyLabel(p, aiKeys);
            return (
              <div class="st-svc" key={id}>
                <div class="st-svc-head">
                  <span class="st-svc-order">
                    <button type="button" title="提高优先级" disabled={i === 0} onClick={() => moveStudy(i, -1)}><ChevronUp size={14} /></button>
                    <button type="button" title="降低优先级" disabled={i === studyList.length - 1} onClick={() => moveStudy(i, 1)}><ChevronDown size={14} /></button>
                  </span>
                  <div class="st-svc-name">
                    <strong>{p.name}</strong>
                    <span class="st-tag">{aiKindLabel[p.kind] ?? p.kind}</span>
                    <span class={`st-svc-state${st.ready ? " is-ready" : ""}`}>{st.text}</span>
                    <span class="st-row-desc st-ai-model-sub">{p.model}</span>
                  </div>
                  <Button title="移除后自动按列表顺序或模型池回退" onClick={() => removeStudyAI(id)}>
                    <Trash2 size={13} />
                  </Button>
                </div>
              </div>
            );
          })
        )}
        <Row
          label="试一下"
          description={tests.study && !tests.study.error ? tests.study.text : status?.study ? `现在用的模型：${status.studyModel}` : undefined}
          error={tests.study?.error ? tests.study.text : status?.studyNote || undefined}
        >
          <Button disabled={tests.study?.busy || !status?.study} onClick={() => void runTest("study")}>
            {tests.study?.busy ? "正在测试…" : "测试连接"}
          </Button>
        </Row>
      </Section>

      <Section title="翻译选项">
        <Row
          label="自动翻译"
          description={
            {
              pause: `粘贴立即翻译，输入停顿后自动翻译${t.dictFirst ? "（查词典不联网）" : ""}`,
              paste: "仅粘贴时自动翻译，手动输入需按回车",
              off: "均需按回车触发翻译",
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
            <button type="button" class="st-pill-link" style={{ marginLeft: 0 }} onClick={() => navigate("speech")}>
              语音朗读设置 →
            </button>
          }
        >
          <Toggle label="自动朗读" checked={t.autoSpeak} onChange={(v) => set((x) => (x.autoSpeak = v))} />
        </Row>
      </Section>
    </>
  );
}
