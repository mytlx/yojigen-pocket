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
        help="支持框选屏幕、粘贴或拖入图片。系统离线识别免费快速；大模型识别对复杂排版、小字和艺术字更准。"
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
          <Row label="识别的语言" help="仅用于系统离线识别；中文模式同时识别英文和数字。">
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
          help={
            builtin
              ? "自带（Snipaste 风格）：冻结画面、窗口吸附、9 倍放大镜取色、标注工具、一键贴图/复制/保存/OCR/翻译。"
              : info.platform === "windows"
                ? "系统：调用 Windows 截图工具，完成后自动返回识别。"
                : "系统：调用 macOS 框选截图（按空格选窗口），松开即完成。"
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
          <Row label="松开鼠标就完成" help="框选后直接识别，不显示工具条。">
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
            help="离线识别需在 Windows「时间和语言 → 语言」中为中文安装「光学字符识别」组件。"
          />
        )}
      </Section>

      {engine === "claude" && (
        <Section
          title="Claude 视觉接口"
          help="与「翻译」共用同一份 Claude 接口配置和钥匙串密钥。"
        >
          <Row label="API 密钥" help="在 console.anthropic.com 创建。">
            <SecretField name={KEY.claude} saved={!!keys[KEY.claude]} onSaved={refreshKeys} placeholder="sk-ant-…" />
          </Row>
          <Row label="模型" help="需支持图片输入（如 claude-opus-5-5 或 claude-haiku-5-5）。">
            <Text value={t.claude.model} width={240} mono onChange={(v) => setTranslate((x) => (x.claude.model = v.trim()))} />
          </Row>
          <Row label="接口地址" help="留空使用官方地址；使用代理或转发服务时填写。">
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
          help="需选择支持视觉（Vision）的模型（如 gpt-4o、qwen-vl-max）；与「翻译」共用同一份配置与密钥。"
        >
          <Row label="接口地址" help="兼容 OpenAI 的多模态接口地址（含本地 Ollama 等）。">
            <Text
              value={t.openai.baseUrl ?? ""}
              width={280}
              mono
              placeholder="https://api.openai.com/v1"
              onChange={(v) => setTranslate((x) => (x.openai.baseUrl = v.trim()))}
            />
          </Row>
          <Row label="模型" help="填支持视觉的模型名称，例如 gpt-4o 或 qwen-vl-plus。">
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
