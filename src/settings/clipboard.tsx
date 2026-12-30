import { Settings } from "../mygo";
import type { SectionProps } from "./app";
import { Button, NumberInput, Row, Section, Segmented, Text, Toggle } from "./ui";

const maskRuleOptions = [
  { id: "api_key", label: "密钥 / Token" },
  { id: "jwt", label: "JWT 令牌" },
  { id: "otp", label: "验证码" },
  { id: "bank_card", label: "银行卡 / IBAN" },
  { id: "id_card", label: "身份证 / 证件" },
  { id: "phone", label: "手机号" },
];

/** 剪贴板历史设置：独立成页，分为窗口与交互、记录与存储、隐私与脱敏三组。 */
export function ClipboardSettings({ config, update, navigate, flash }: SectionProps) {
  const c = config.clipboard;
  const mod = config.modules.clipboard;

  return (
    <>
      {mod && !mod.enabled && (
        <div class="st-source-bar">
          <span class="st-warn-text">「剪贴板历史」已在搜索来源中停用，当前不会记录新复制的内容。</span>
          <span class="st-inline">
            <Button onClick={() => update((x) => (x.modules.clipboard!.enabled = true))}>启用</Button>
            <button type="button" class="st-pill-link" onClick={() => navigate("sources", "clipboard")}>
              搜索来源设置 →
            </button>
          </span>
        </div>
      )}

      <Section title="窗口与交互" description="控制剪贴板历史的唤出形态与粘贴手感">
        <Row label="打开方式" description="贴边抽屉和光标附近以独立浮窗唤出，不顶掉主窗口">
          <Segmented
            value={c.windowMode || "panel"}
            options={[
              { value: "panel", label: "主窗口" },
              { value: "drawer-right", label: "右侧贴边" },
              { value: "drawer-left", label: "左侧贴边" },
              { value: "caret", label: "光标附近" },
            ]}
            onChange={(v) => update((x) => (x.clipboard.windowMode = v))}
          />
        </Row>
        <Row label="点击条目" description="鼠标点击剪贴板卡片时的行为">
          <Segmented
            value={c.clickAction || "double"}
            options={[
              { value: "double", label: "双击粘贴" },
              { value: "single", label: "单击粘贴" },
            ]}
            onChange={(v) => update((x) => (x.clipboard.clickAction = v))}
          />
        </Row>
        <Row label="粘贴后自动隐藏" description="关闭后浮窗粘贴完保持显示，也可点图钉临时钉住">
          <Toggle
            label="粘贴后自动隐藏"
            checked={c.hideAfterPaste}
            onChange={(v) => update((x) => (x.clipboard.hideAfterPaste = v))}
          />
        </Row>
        <Row label="直达快捷键" description="在快捷键设置中绑定或修改唤出热键">
          <Button onClick={() => navigate("hotkeys", "features:clipboard")}>去设置 →</Button>
        </Row>
      </Section>

      <Section title="记录与存储" description="仅保存在本机，密码管理器等私密内容不会入库">
        <Row label="暂停记录" description="开启后不再记录新复制的内容">
          <Toggle label="暂停记录" checked={!!c.paused} onChange={(v) => update((x) => (x.clipboard.paused = v))} />
        </Row>
        <Row label="记录图片">
          <Toggle label="记录图片" checked={c.images} onChange={(v) => update((x) => (x.clipboard.images = v))} />
        </Row>
        <Row label="最多保留">
          <span class="st-inline">
            <NumberInput
              value={c.maxItems}
              min={10}
              max={10000}
              onChange={(v) => update((x) => (x.clipboard.maxItems = v))}
            />{" "}
            条
          </span>
        </Row>
        <Row label="保留时间">
          <span class="st-inline">
            <NumberInput
              value={c.maxDays}
              min={1}
              max={3650}
              onChange={(v) => update((x) => (x.clipboard.maxDays = v))}
            />{" "}
            天
          </span>
        </Row>
        <Row label="清空历史" description="收藏的内容会保留">
          <Button
            danger
            onClick={() =>
              void Settings.clearClipboard().then(
                () => flash("已清空剪贴板历史"),
                (e: Error) => flash(e.message, true),
              )
            }
          >
            清空
          </Button>
        </Row>
      </Section>

      <Section title="隐私与脱敏">
        <Row
          label="敏感内容自动打码"
          description="仅脱敏显示，粘贴或复制仍为原文"
          help="单条记录也可在右键菜单中单独开关打码。"
        >
          <Toggle
            label="敏感内容自动打码"
            checked={c.maskSensitive}
            onChange={(v) => update((x) => (x.clipboard.maskSensitive = v))}
          />
        </Row>
        {c.maskSensitive && (
          <Row label="自动打码类型">
            <span class="st-inline" style={{ flexWrap: "wrap", gap: "6px", justifyContent: "flex-end", maxWidth: "360px" }}>
              {maskRuleOptions.map((r) => {
                const on = (c.maskRules ?? []).includes(r.id);
                return (
                  <button
                    key={r.id}
                    type="button"
                    class={`st-pill-link${on ? " is-on" : ""}`}
                    style={
                      on
                        ? {
                            background: "rgba(var(--accent-rgb), 0.16)",
                            color: "var(--accent)",
                            borderColor: "rgba(var(--accent-rgb), 0.4)",
                          }
                        : { opacity: 0.6 }
                    }
                    onClick={() =>
                      update((x) => {
                        const set = new Set(x.clipboard.maskRules ?? []);
                        if (set.has(r.id)) set.delete(r.id);
                        else set.add(r.id);
                        x.clipboard.maskRules = [...set];
                      })
                    }
                  >
                    {r.label}
                  </button>
                );
              })}
            </span>
          </Row>
        )}
        <Row label="不记录这些应用" description="逗号分隔，填应用名称">
          <Text
            width={280}
            value={c.ignoreApps.join(", ")}
            onChange={(v) =>
              update((x) => (x.clipboard.ignoreApps = v.split(/[,，]/).map((s) => s.trim()).filter(Boolean)))
            }
          />
        </Row>
      </Section>
    </>
  );
}
