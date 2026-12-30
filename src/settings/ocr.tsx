import { useEffect, useState } from "preact/hooks";
import { CheckCircle2 } from "lucide-preact";
import { OCR, Settings, Translator } from "../mygo";
import type { SectionProps } from "./app";
import { KEY, SecretField } from "./translate";
import { Button, Row, Section, Segmented, Text, Toggle } from "./ui";

/**
 * 文字识别：截图与剪贴板图片文字识别（OCR）独立设置。
 * 选择 Claude / OpenAI 兼容识别时直接在当页展示接口与密钥配置（与翻译共用底层系统凭据），
 * 即使翻译平时用百度或有道也能直接配好大模型识别。
 */
export function OcrSettings({ info, config, update }: SectionProps) {
  const [keys, setKeys] = useState<Record<string, boolean>>({});
  const [screenOK, setScreenOK] = useState(true);
  const refreshKeys = () => void Translator.keyStatus().then(setKeys);

  useEffect(() => {
    refreshKeys();
    void OCR.permission().then(setScreenOK);
  }, []);

  const engine = config.ocr.engine as "system" | "claude" | "openai";
  const builtin = config.ocr.capture !== "system";
  const t = config.translate;
  const setTranslate = (fn: (x: typeof t) => void) => update((c) => fn(c.translate));

  return (
    <>
      <Section
        title="截图识别文字"
        description="系统离线识别免费快速；大模型对复杂排版与小字更准"
      >
        <Row label="识别引擎">
          <Segmented
            value={engine}
            options={[
              { value: "system", label: "系统离线" },
              { value: "claude", label: "Claude" },
              { value: "openai", label: "OpenAI 兼容" },
            ]}
            onChange={(v) => update((c) => (c.ocr.engine = v))}
          />
        </Row>

        {engine === "system" && (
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

        {info.platform === "windows" && engine === "system" && (
          <Row
            label="离线语言包"
            description="Windows 离线识别需在系统语言设置中安装「光学字符识别」"
          />
        )}
      </Section>

      {engine === "claude" && (
        <Section
          title="Claude 视觉接口"
          description="与「翻译」共用同一份配置与密钥"
        >
          <Row label="API 密钥" description="在 console.anthropic.com 创建">
            <SecretField name={KEY.claude} saved={!!keys[KEY.claude]} onSaved={refreshKeys} placeholder="sk-ant-…" />
          </Row>
          <Row label="模型" description="需支持图片输入（如 claude-opus-5-5）">
            <Text value={t.claude.model} width={240} mono onChange={(v) => setTranslate((x) => (x.claude.model = v.trim()))} />
          </Row>
          <Row label="接口地址" description="留空使用官方地址">
            <Text
              value={t.claude.baseUrl ?? ""}
              width={240}
              mono
              placeholder="https://api.anthropic.com"
              onChange={(v) => setTranslate((x) => (x.claude.baseUrl = v.trim()))}
            />
          </Row>
        </Section>
      )}

      {engine === "openai" && (
        <Section
          title="OpenAI 兼容视觉接口"
          description="与「翻译」共用同一份配置与密钥"
        >
          <Row label="接口地址" description="兼容 OpenAI 的多模态接口地址（含 Ollama）">
            <Text
              value={t.openai.baseUrl ?? ""}
              width={280}
              mono
              placeholder="https://api.openai.com/v1"
              onChange={(v) => setTranslate((x) => (x.openai.baseUrl = v.trim()))}
            />
          </Row>
          <Row label="模型" description="填写支持视觉的模型名（如 gpt-4o、qwen-vl-max）">
            <Text
              value={t.openai.model}
              width={240}
              mono
              placeholder="例如 gpt-4o"
              onChange={(v) => setTranslate((x) => (x.openai.model = v.trim()))}
            />
          </Row>
          <Row label="API 密钥" description="本地可留空">
            <SecretField name={KEY.openai} saved={!!keys[KEY.openai]} onSaved={refreshKeys} placeholder="sk-…" />
          </Row>
        </Section>
      )}
    </>
  );
}
