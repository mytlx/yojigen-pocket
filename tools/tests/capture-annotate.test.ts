import { describe, expect, test } from "bun:test";
import { aspectRatioLabel, formatColor, hslStr, nextColorFormat, placeToolbarPair, rgbStr } from "../../src/capture/geometry";
import { appendSmoothPoint, contrastInk, nextStepNumber, type Annotation } from "../../src/capture/annotate";

describe("capture geometry & color formatting", () => {
  test("formats HEX, RGB, and HSL accurately and cycles formats", () => {
    expect(formatColor(47, 107, 255, "hex")).toBe("#2F6BFF");
    expect(rgbStr(47, 107, 255)).toBe("rgb(47, 107, 255)");
    expect(formatColor(47, 107, 255, "rgb")).toBe("rgb(47, 107, 255)");
    expect(hslStr(255, 0, 0)).toBe("hsl(0, 100%, 50%)");
    expect(hslStr(0, 0, 0)).toBe("hsl(0, 0%, 0%)");
    expect(formatColor(255, 255, 255, "hsl")).toBe("hsl(0, 0%, 100%)");
    expect(nextColorFormat("hex")).toBe("rgb");
    expect(nextColorFormat("rgb")).toBe("hsl");
    expect(nextColorFormat("hsl")).toBe("hex");
  });

  test("identifies common aspect ratio badges cleanly", () => {
    expect(aspectRatioLabel(1920, 1080)).toBe("16:9");
    expect(aspectRatioLabel(800, 800)).toBe("1:1");
    expect(aspectRatioLabel(1600, 1200)).toBe("4:3");
    expect(aspectRatioLabel(1440, 900)).toBe("16:10");
    expect(aspectRatioLabel(500, 387)).toBe("");
    expect(aspectRatioLabel(4, 4)).toBe("");
  });

  test("placeToolbarPair keeps primary bar and property subbar inside viewport", () => {
    const screen = { w: 1200, h: 800 };
    const bar = { w: 520, h: 40 };
    const sub = { w: 360, h: 36 };

    // 选区在屏幕中上方：主条在选区下方，属性栏在主条下方
    const below = placeToolbarPair({ x: 200, y: 120, w: 600, h: 300 }, bar, sub, screen);
    expect(below.bar.y).toBe(430);
    expect(below.sub!.y).toBe(477);
    expect(below.sub!.y + sub.h).toBeLessThanOrEqual(screen.h);

    // 选区贴近屏幕底部：主条与属性栏整体翻到选区上方且不越界
    const above = placeToolbarPair({ x: 200, y: 500, w: 600, h: 280 }, bar, sub, screen);
    expect(above.bar.y).toBeLessThan(500);
    expect(above.sub!.y).toBeLessThan(above.bar.y);
    expect(above.sub!.y).toBeGreaterThanOrEqual(0);

    // 全屏选区：回落到选区内部且两栏互不重叠
    const full = placeToolbarPair({ x: 0, y: 0, w: 1200, h: 800 }, bar, sub, screen);
    expect(full.bar.y + bar.h).toBeLessThanOrEqual(screen.h);
    expect(full.sub!.y + sub.h).toBeLessThanOrEqual(full.bar.y);
  });
});

describe("annotation helpers", () => {
  test("nextStepNumber increments from highest step badge and recovers after undo", () => {
    const list: Annotation[] = [
      { id: "1", tool: "step", x: 10, y: 10, num: 1, color: "#FF3B30", width: 4 },
      { id: "2", tool: "rect", x1: 0, y1: 0, x2: 50, y2: 50, color: "#FF3B30", width: 4, filled: false, rounded: true },
      { id: "3", tool: "step", x: 30, y: 30, num: 2, color: "#FF3B30", width: 4 },
    ];
    expect(nextStepNumber([])).toBe(1);
    expect(nextStepNumber(list)).toBe(3);
    expect(nextStepNumber(list.slice(0, 2))).toBe(2);
  });

  test("appendSmoothPoint drops jitter points closer than threshold", () => {
    let pts = [{ x: 10, y: 10 }];
    pts = appendSmoothPoint(pts, { x: 11, y: 11 }, 3);
    expect(pts.length).toBe(1);
    pts = appendSmoothPoint(pts, { x: 15, y: 14 }, 3);
    expect(pts.length).toBe(2);
  });

  test("contrastInk picks dark ink for bright swatches and white ink for dark/vivid colors", () => {
    expect(contrastInk("#FFFFFF")).toBe("#181A20");
    expect(contrastInk("#FFCC00")).toBe("#181A20");
    expect(contrastInk("#1C1C1E")).toBe("#FFFFFF");
    expect(contrastInk("#FF3B30")).toBe("#FFFFFF");
    expect(contrastInk("#007AFF")).toBe("#FFFFFF");
  });
});
