export interface StickyColorPreset {
  id: string;
  label: string;
  bg: string;
  headerBg: string;
  line: string;
  dot: string;
}

export const STICKY_PRESETS: StickyColorPreset[] = [
  { id: "yellow", label: "暖黄", bg: "#fff7d1", headerBg: "#f7ebba", line: "rgba(180, 145, 24, 0.16)", dot: "#f5d76e" },
  { id: "green", label: "薄荷", bg: "#e4f9e0", headerBg: "#d2f1cc", line: "rgba(42, 138, 60, 0.16)", dot: "#7dd872" },
  { id: "blue", label: "晴蓝", bg: "#e4f2ff", headerBg: "#d3e9ff", line: "rgba(38, 118, 198, 0.16)", dot: "#78bdf8" },
  { id: "pink", label: "樱粉", bg: "#ffe8f1", headerBg: "#ffd6e6", line: "rgba(196, 56, 114, 0.16)", dot: "#f69ac1" },
  { id: "purple", label: "淡紫", bg: "#f1e8ff", headerBg: "#e4d5ff", line: "rgba(120, 68, 196, 0.16)", dot: "#bfa0f9" },
  { id: "glass", label: "毛玻璃", bg: "glass", headerBg: "", line: "", dot: "var(--accent)" },
];

export interface StickyTheme {
  isGlass: boolean;
  bg: string;
  headerBg: string;
  ink: string;
  muted: string;
  line: string;
  hover: string;
  dot: string;
  hex: string; // 给原生 color picker 用的 #rrggbb 值
}

const presetMap = new Map(STICKY_PRESETS.map((p) => [p.id, p]));

function isHexColor(s: string): boolean {
  return /^#[0-9a-f]{6}$/i.test(s);
}

/** 解析便利贴底色（预设、毛玻璃或自定义 #RRGGBB）并自动计算柔和悬停顶栏色与高对比度文字色。 */
export function resolveStickyTheme(color?: string): StickyTheme {
  const c = (color || "yellow").trim().toLowerCase();
  if (c === "glass") {
    return {
      isGlass: true,
      bg: "",
      headerBg: "",
      ink: "",
      muted: "",
      line: "",
      hover: "",
      dot: "var(--accent)",
      hex: "#fff7d1",
    };
  }
  const preset = presetMap.get(c);
  if (preset) {
    return {
      isGlass: false,
      bg: preset.bg,
      headerBg: preset.headerBg,
      ink: "#1c1f26",
      muted: "rgba(28, 31, 38, 0.56)",
      line: preset.line,
      hover: "rgba(28, 31, 38, 0.08)",
      dot: preset.dot,
      hex: preset.bg,
    };
  }
  const hex = isHexColor(c) ? c : "#fff7d1";
  const r = parseInt(hex.slice(1, 3), 16);
  const g = parseInt(hex.slice(3, 5), 16);
  const b = parseInt(hex.slice(5, 7), 16);
  const lum = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
  const light = lum >= 0.56;
  return {
    isGlass: false,
    bg: hex,
    headerBg: `color-mix(in srgb, ${hex} 93%, ${light ? "#000" : "#fff"})`,
    ink: light ? "#1c1f26" : "#f4f6fa",
    muted: light ? "rgba(28, 31, 38, 0.56)" : "rgba(244, 246, 250, 0.64)",
    line: `color-mix(in srgb, ${hex} 86%, ${light ? "#000" : "#fff"})`,
    hover: light ? "rgba(28, 31, 38, 0.08)" : "rgba(255, 255, 255, 0.11)",
    dot: hex,
    hex,
  };
}

/** 取便利贴第一行非空文本作为标题（折叠条 / 管理卡片共用）。 */
export function firstLineTitle(text: string): string {
  for (const raw of text.split("\n")) {
    const s = raw
      .trim()
      .replace(/^#{1,3}\s+/, "")
      .replace(/^-\s*\[[ xX]\]\s*/, "")
      .trim();
    if (s) return s.length > 40 ? `${s.slice(0, 40)}…` : s;
  }
  return "空白便利贴";
}

/** 提取标题行之后的剩余正文，避免单行便签在管理卡片里重复显示两次形成“重影”。 */
export function bodyExcerpt(text: string): string {
  const lines = text.split("\n");
  let skipped = false;
  const rest: string[] = [];
  for (const raw of lines) {
    const cleaned = raw.trim().replace(/^#{1,3}\s+/, "").replace(/^-\s*\[[ xX]\]\s*/, "").trim();
    if (!skipped) {
      if (cleaned) skipped = true;
      continue;
    }
    rest.push(raw.trimEnd());
  }
  return rest.join("\n").trim();
}
