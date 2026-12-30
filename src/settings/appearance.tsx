import { useEffect, useState } from "preact/hooks";
import { Settings } from "../mygo";
import type { SectionProps } from "./app";
import { Button, Row, Section, Segmented, Slider, Toggle } from "./ui";
import { Check, Pipette } from "lucide-preact";
import { rainbowAccents } from "../shared/theme";

const accents = ["#2f6bff", "#6d5cff", "#e5484d", "#f76b15", "#16a34a", "#0ea5a4", "#d6409f", "#475569"];
const rainbows = [
  { value: "rainbow", label: "彩虹：按钮、开关和选中行铺一道光谱渐变" },
  { value: "aurora", label: "流光：彩虹渐变缓缓流动（系统开了减弱动态效果时静止）" },
  { value: "prism", label: "幻彩：搜索框、结果列表和窗口底色整片铺成彩虹，选中行是白色磨砂" },
];

export function Appearance({ view, info, config, update }: SectionProps) {
  const a = config.appearance;
  const set = (fn: (x: typeof a) => void) => update((c) => fn(c.appearance));
  const glass = info.glassSupported;
  const [previewing, setPreviewing] = useState(false);
  const custom = !accents.includes(a.accent) && a.accent !== "system" && !rainbowAccents[a.accent];
  useEffect(() => () => void Settings.previewPanel(false), []);

  return (
    <>
      <Section>
        <Row label="主题">
          <Segmented
            value={a.theme as "system" | "light" | "dark"}
            options={[
              { value: "system", label: "跟随系统" },
              { value: "light", label: "浅色" },
              { value: "dark", label: "深色" },
            ]}
            onChange={(v) => set((x) => (x.theme = v))}
          />
        </Row>
        <Row label="强调色" help="选中行、高亮文字和按钮的颜色。最后三个为彩虹主题：彩虹（静态渐变）、流光（动态流动）、幻彩（全窗彩虹底色）。">
          <div class="st-swatches">
            {accents.map((color) => (
              <button
                key={color}
                class="st-swatch"
                style={{ background: color }}
                aria-label={color}
                aria-pressed={a.accent === color}
                onClick={() => set((x) => (x.accent = color))}
              >
                {a.accent === color && <Check size={13} strokeWidth={3} color="#fff" />}
              </button>
            ))}
            <span class="st-swatch-sep" aria-hidden="true" />
            {rainbows.map((r) => (
              <button
                key={r.value}
                class={`st-swatch st-swatch-${r.value}`}
                title={r.label}
                aria-label={r.label}
                aria-pressed={a.accent === r.value}
                onClick={() => set((x) => (x.accent = r.value))}
              >
                {a.accent === r.value && <Check size={13} strokeWidth={3} color="#fff" />}
              </button>
            ))}
            <label
              class={`st-swatch st-swatch-custom${custom ? " is-on" : ""}`}
              style={custom ? { background: a.accent } : undefined}
              title="自定义颜色"
            >
              {!custom && <Pipette size={12} strokeWidth={2.2} />}
              <input type="color" value={custom ? a.accent : (view.systemAccent ?? "#2f6bff")} onInput={(e) => set((x) => (x.accent = (e.target as HTMLInputElement).value))} />
            </label>
            {view.systemAccent && (
              <button class={`st-chip${a.accent === "system" ? " is-on" : ""}`} onClick={() => set((x) => (x.accent = "system"))}>
                跟随系统
              </button>
            )}
          </div>
        </Row>
      </Section>

      <Section
        title="玻璃"
        description={glass ? undefined : "当前系统不支持窗口材质，使用不透明底色"}
        help={
          glass
            ? "材质由系统绘制：macOS 26 为液态玻璃，更早 macOS 为毛玻璃，Windows 11 为亚克力。"
            : "需要 Windows 11 22H2 或更新版本。"
        }
      >
        <Row label="材质">
          <Segmented
            value={a.material as "glass" | "clear" | "hud" | "none"}
            options={[
              { value: "glass", label: "玻璃" },
              { value: "clear", label: "通透" },
              { value: "hud", label: "深邃" },
              { value: "none", label: "不透明" },
            ]}
            onChange={(v) => set((x) => (x.material = v))}
          />
        </Row>
        <Row label="底色浓度" help="越高文字越清晰，越低越通透。">
          <Slider value={a.tint} min={0} max={100} unit="%" onChange={(v) => set((x) => (x.tint = v))} />
        </Row>
        <Row label="看看效果">
          <Button
            onClick={() => {
              void Settings.previewPanel(!previewing);
              setPreviewing(!previewing);
            }}
          >
            {previewing ? "收起主窗口" : "预览主窗口"}
          </Button>
        </Row>
      </Section>

      <Section title="布局">
        <Row label="窗口宽度">
          <Slider value={a.width} min={520} max={1200} step={20} unit=" px" onChange={(v) => set((x) => (x.width = v))} />
        </Row>
        <Row label="可见行数">
          <Slider value={a.rows} min={4} max={14} unit=" 行" onChange={(v) => set((x) => (x.rows = v))} />
        </Row>
        <Row label="行高">
          <Segmented
            value={a.density as "compact" | "normal" | "comfortable"}
            options={[
              { value: "compact", label: "紧凑" },
              { value: "normal", label: "标准" },
              { value: "comfortable", label: "宽松" },
            ]}
            onChange={(v) => set((x) => (x.density = v))}
          />
        </Row>
        <Row label="字号">
          <Slider value={a.fontSize} min={12} max={18} unit=" px" onChange={(v) => set((x) => (x.fontSize = v))} />
        </Row>
        <Row label="显示来源标记" help="结果行右侧显示「应用」「文件」等标签。">
          <Toggle label="显示来源标记" checked={a.showSource} onChange={(v) => set((x) => (x.showSource = v))} />
        </Row>
        <Row label="显示预览" help="选中文件或剪贴板条目时在右侧展示预览。">
          <Toggle label="显示预览" checked={a.showPreview} onChange={(v) => set((x) => (x.showPreview = v))} />
        </Row>
        <Row label="显示文件属性" help="选中文件时在右侧显示类型、大小、时间等属性；也可在窗口底部随时开关。">
          <Toggle label="显示文件属性" checked={a.showMeta} onChange={(v) => set((x) => (x.showMeta = v))} />
        </Row>
      </Section>

      <Section title="深度定制" help="保存后立刻生效，无需重启。">
        <Row label="theme.css" description="变量与配色">
          <Button onClick={() => void Settings.editUserFile("theme.css")}>编辑</Button>
        </Row>
        <Row label="user.css" description="自定义样式">
          <Button onClick={() => void Settings.editUserFile("user.css")}>编辑</Button>
        </Row>
        <Row label="user.js" description="界面钩子" help="可改写输入、调整排序或添加快捷键。">
          <Button onClick={() => void Settings.editUserFile("user.js")}>编辑</Button>
        </Row>
      </Section>
    </>
  );
}
