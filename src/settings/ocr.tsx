import { useEffect, useState } from "preact/hooks";
import { CheckCircle2, ChevronDown, ChevronUp, Eye, Plus, Trash2 } from "lucide-preact";
import { AI, OCR, Settings, events, type AIProvider } from "../mygo";
import { aiKindLabel, aiReadyLabel } from "./ai";
import type { SectionProps } from "./app";
import { Button, Row, Section, Segmented, Toggle } from "./ui";

/** 文字识别：统一从 AI 模型池或系统离线引擎中选择并排序。 */
export function OcrSettings({ info, config, update, navigate }: SectionProps) {
  const aiProviders = config.ai?.providers ?? [];
  const aiByID = new Map<string, AIProvider>(aiProviders.map((p) => [p.id, p]));
  const [aiKeys, setAIKeys] = useState<Record<string, boolean>>({});
  const [screenOK, setScreenOK] = useState(true);
  const [picking, setPicking] = useState(false);

  const refreshKeys = () => void AI.keyStatus().then(setAIKeys);
  useEffect(() => {
    refreshKeys();
    void OCR.permission().then(setScreenOK);
    return events.configChanged.on(refreshKeys);
  }, []);

  const rawEngines = config.ocr.engines?.length ? config.ocr.engines : ["system"];
  const engines = rawEngines.filter((id) => id === "system" || aiByID.has(id));
  const activeEngines = engines.length ? engines : ["system"];
  const hasSystem = activeEngines.includes("system");
  const builtin = config.ocr.capture !== "system";

  const setEngines = (next: string[]) => {
    update((c) => {
      c.ocr.engines = next.length ? next : ["system"];
    });
  };
  const move = (i: number, by: number) => {
    const next = [...activeEngines];
    const [item] = next.splice(i, 1);
    next.splice(i + by, 0, item!);
    setEngines(next);
  };
  const addEngine = (id: string) => {
    if (!activeEngines.includes(id)) setEngines([...activeEngines, id]);
    setPicking(false);
  };
  const removeEngine = (id: string) => {
    if (activeEngines.length <= 1) return;
    setEngines(activeEngines.filter((x) => x !== id));
  };

  // 选择器中标记了「视觉」的模型排在前面。
  const unusedAI = [...aiProviders]
    .filter((p) => !activeEngines.includes(p.id))
    .sort((a, b) => Number(!!b.vision) - Number(!!a.vision));
  const canAddSystem = !hasSystem;

  return (
    <>
      <Section
        title="截图识别文字"
        description="系统离线识别免费快速；大模型对复杂排版与小字更准"
      >
        <Row
          label="识别引擎"
          description="按从上到下顺序识别，前一个失败时自动切换下一个"
        >
          <span class="st-inline">
            <Button onClick={() => navigate("ai")}>管理 AI 模型</Button>
            <Button
              primary={picking}
              disabled={!canAddSystem && unusedAI.length === 0}
              onClick={() => setPicking(!picking)}
            >
              <Plus size={14} /> 添加引擎
            </Button>
          </span>
        </Row>

        {picking && (canAddSystem || unusedAI.length > 0) && (
          <div class="st-picker-bar">
            <span class="st-row-desc">选择要加入的引擎：</span>
            {canAddSystem && (
              <button type="button" class="st-pill-link st-picker-item" onClick={() => addEngine("system")}>
                + 系统离线
              </button>
            )}
            {unusedAI.map((p) => (
              <button key={p.id} type="button" class="st-pill-link st-picker-item" onClick={() => addEngine(p.id)}>
                + {p.name}
                {p.vision && (
                  <span class="st-tag st-ai-vision">
                    <Eye size={10} /> 视觉
                  </span>
                )}
                <span class="st-tag">{aiKindLabel[p.kind] ?? p.kind}</span>
              </button>
            ))}
          </div>
        )}

        {activeEngines.map((id, i) => {
          const isSystem = id === "system";
          const p = isSystem ? undefined : aiByID.get(id);
          const st = p ? aiReadyLabel(p, aiKeys) : { text: "已就绪", ready: true };
          return (
            <div class="st-svc" key={id}>
              <div class="st-svc-head">
                <span class="st-svc-order">
                  <button type="button" title="提高优先级" disabled={i === 0} onClick={() => move(i, -1)}><ChevronUp size={14} /></button>
                  <button type="button" title="降低优先级" disabled={i === activeEngines.length - 1} onClick={() => move(i, 1)}><ChevronDown size={14} /></button>
                </span>
                <div class="st-svc-name">
                  <strong>{isSystem ? "系统离线" : p!.name}</strong>
                  {p && <span class="st-tag">{aiKindLabel[p.kind] ?? p.kind}</span>}
                  {p?.vision && (
                    <span class="st-tag st-ai-vision">
                      <Eye size={10} /> 视觉
                    </span>
                  )}
                  <span class={`st-svc-state${st.ready ? " is-ready" : ""}`}>{st.text}</span>
                  <span class={`st-row-desc${p ? " st-ai-model-sub" : ""}`}>
                    {isSystem ? "本机离线识别，免费且无需联网" : p!.model}
                  </span>
                </div>
                <Button disabled={activeEngines.length <= 1} title={activeEngines.length <= 1 ? "至少保留一个引擎" : "移除该引擎"} onClick={() => removeEngine(id)}>
                  <Trash2 size={13} />
                </Button>
              </div>
            </div>
          );
        })}

        {hasSystem && (
          <Row label="识别的语言" description="仅用于系统离线识别，中文模式含英文和数字">
            <Segmented
              value={config.ocr.language as "zh" | "en" | "ja" | "ko"}
              options={[
                { value: "zh", label: "中文 + 英文" },
                { value: "en", label: "英文" },
                { value: "ja", label: "日文" },
                { value: "ko", label: "韩文" },
              ]}
              onChange={(v) => update((c) => (c.ocr.language = v))}
            />
          </Row>
        )}

        <Row
          label="截图方式"
          description={
            builtin
              ? "Snipaste 风格：标注、取色、贴图、OCR 与翻译"
              : info.platform === "windows"
                ? "调用 Windows 自带截图工具"
                : "调用 macOS 自带框选截图"
          }
        >
          <Segmented
            value={builtin ? "builtin" : "system"}
            options={[
              { value: "builtin", label: "自带的" },
              { value: "system", label: "系统的" },
            ]}
            onChange={(v) => update((c) => (c.ocr.capture = v))}
          />
        </Row>
        {builtin && (
          <Row label="松开鼠标就完成" description="框选后直接识别，不显示工具条">
            <Toggle checked={!!config.ocr.captureInstant} onChange={(v) => update((c) => (c.ocr.captureInstant = v))} />
          </Row>
        )}

        {info.platform === "darwin" && (
          <Row
            label="屏幕录制权限"
            description={screenOK ? "已授权" : "未授权，授权后需重启"}
            help="截图识别需要屏幕录制权限；识别剪贴板图片不需要。"
          >
            {screenOK ? (
              <CheckCircle2 size={18} class="st-ok" />
            ) : (
              <span class="st-inline">
                <Button onClick={() => void OCR.requestPermission()}>去授权</Button>
                <Button onClick={() => void Settings.relaunch()}>重启应用</Button>
              </span>
            )}
          </Row>
        )}

        {info.platform === "windows" && hasSystem && (
          <Row
            label="离线语言包"
            description="Windows 离线识别需在系统语言设置中安装「光学字符识别」"
          />
        )}
      </Section>
    </>
  );
}
