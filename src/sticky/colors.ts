export interface StickyColorPreset {
  id: string;
  label: string;
  bg: string;
}

export const STICKY_PRESETS: StickyColorPreset[] = [
  { id: "yellow", label: "暖黄", bg: "#fff3b0" },
  { id: "green", label: "薄荷", bg: "#d9f4d7" },
  { id: "blue", label: "晴蓝", bg: "#d6ecff" },
  { id: "purple", label: "淡紫", bg: "#eadcff" },
  { id: "pink", label: "樱粉", bg: "#ffdce8" },
  { id: "glass", label: "毛玻璃", bg: "glass" },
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

const presetMap = new Map(STICKY_PRESETS.map((p) => [p.id, p.bg]));

function isHexColor(s: string): boolean {
  return /^#[0-9a-f]{6}$/i.test(s);
}

/** 解析便利贴底色（预设、毛玻璃或自定义 #RRGGBB）并自动计算高对比度文字色。 */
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
      hex: "#fff3b0",
    };
  }
  const hex = isHexColor(c) ? c : presetMap.get(c) ?? "#fff3b0";
  const r = parseInt(hex.slice(1, 3), 16);
  const g = parseInt(hex.slice(3, 5), 16);
  const b = parseInt(hex.slice(5, 7), 16);
  const lum = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
  const light = lum >= 0.56;
  return {
    isGlass: false,
    bg: hex,
    headerBg: light ? "rgba(0, 0, 0, 0.045)" : "rgba(255, 255, 255, 0.07)",
    ink: light ? "#1c1f26" : "#f4f6fa",
    muted: light ? "rgba(28, 31, 38, 0.56)" : "rgba(244, 246, 250, 0.64)",
    line: light ? "rgba(28, 31, 38, 0.11)" : "rgba(255, 255, 255, 0.14)",
    hover: light ? "rgba(28, 31, 38, 0.08)" : "rgba(255, 255, 255, 0.11)",
    dot: hex,
    hex,
  };
}

/** 取便利贴第一行非空文字作为标题（折叠条 / 管理卡片共用）。 */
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
