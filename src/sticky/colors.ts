export interface StickyColorPreset {
  id: string;
  label: string;
  bg: string;
  headerBg: string;
  line: string;
  dot: string;
}

export const STICKY_PRESETS: StickyColorPreset[] = [
  { id: "yellow", label: "暖黄", bg: "#fff7c2", headerBg: "#fceb8a", line: "rgba(176, 138, 16, 0.24)", dot: "#f5d742" },
  { id: "green", label: "薄荷", bg: "#e2f8df", headerBg: "#bfebb8", line: "rgba(46, 138, 58, 0.22)", dot: "#7dd872" },
  { id: "blue", label: "晴蓝", bg: "#e0f2ff", headerBg: "#b8dfff", line: "rgba(38, 116, 198, 0.22)", dot: "#6cb8f6" },
  { id: "pink", label: "樱粉", bg: "#ffe5f0", headerBg: "#ffc4dd", line: "rgba(196, 56, 114, 0.22)", dot: "#f78fb8" },
  { id: "purple", label: "淡紫", bg: "#f2e7ff", headerBg: "#dcc4ff", line: "rgba(120, 68, 196, 0.22)", dot: "#b892f8" },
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

/** 解析便利贴底色（预设、毛玻璃或自定义 #RRGGBB）并自动计算同色系标题条与高对比度文字色。 */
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
      hex: "#fff7c2",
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
  const hex = isHexColor(c) ? c : "#fff7c2";
  const r = parseInt(hex.slice(1, 3), 16);
  const g = parseInt(hex.slice(3, 5), 16);
  const b = parseInt(hex.slice(5, 7), 16);
  const lum = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
  const light = lum >= 0.56;
  return {
    isGlass: false,
    bg: hex,
    headerBg: `color-mix(in srgb, ${hex} 88%, ${light ? "#000" : "#fff"})`,
    ink: light ? "#1c1f26" : "#f4f6fa",
    muted: light ? "rgba(28, 31, 38, 0.56)" : "rgba(244, 246, 250, 0.64)",
    line: `color-mix(in srgb, ${hex} 72%, ${light ? "#000" : "#fff"})`,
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
      .replace(/^-\s*\[[ xX]\]\s*/, "")
      .trim();
    if (s) return s.length > 40 ? `${s.slice(0, 40)}…` : s;
  }
  return "空白便利贴";
}
