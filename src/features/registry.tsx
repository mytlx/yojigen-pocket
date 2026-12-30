import type { FunctionComponent } from "preact";
import type { FeatureProps } from "./types";

export interface FeatureSpec {
  height: number;
  load: () => Promise<FunctionComponent<FeatureProps>>;
}

let cssPromise: Promise<unknown> | null = null;
function ensureFeaturesCSS(): Promise<unknown> {
  return (cssPromise ??= import("./features.css"));
}

const loadedCache = new Map<string, FunctionComponent<FeatureProps>>();
const inflightCache = new Map<string, Promise<FunctionComponent<FeatureProps>>>();

/**
 * 功能页注册表：全部按需动态加载，避免主启动器冷启动时把 23 个内置工具、
 * CodeMirror 6 和全部功能样式表同步塞进首屏主包。
 */
export const features: Record<string, FeatureSpec> = {
  translate: { height: 520, load: () => import("./translate").then((m) => m.TranslateTool) },
  ocr: { height: 460, load: () => import("./ocr").then((m) => m.OcrTool) },
  reader: { height: 540, load: () => import("./reader").then((m) => m.ReaderTool) },
  calc: { height: 440, load: () => import("./calc").then((m) => m.CalcTool) },
  clipboard: { height: 500, load: () => import("./clipboard").then((m) => m.ClipboardTool) },
  snippets: { height: 500, load: () => import("./snippets").then((m) => m.SnippetsTool) },
  sticky: { height: 500, load: () => import("./sticky").then((m) => m.StickyManagerTool) },
  find: { height: 540, load: () => import("./find").then((m) => m.FindTool) },
  filetype: { height: 540, load: () => import("./filetype").then((m) => m.FileTypeTool) },
  wintools: { height: 500, load: () => import("./wintools").then((m) => m.WinToolsPage) },
  pin: { height: 560, load: () => import("./pin").then((m) => m.PinPage) },
  hosts: { height: 520, load: () => import("./hosts").then((m) => m.HostsTool) },
  json: { height: 480, load: () => import("./json").then((m) => m.JsonTool) },
  codec: { height: 420, load: () => import("./codec").then((m) => m.CodecTool) },
  hash: { height: 420, load: () => import("./hash").then((m) => m.HashTool) },
  timestamp: { height: 470, load: () => import("./timestamp").then((m) => m.TimestampTool) },
  regex: { height: 520, load: () => import("./regex").then((m) => m.RegexTool) },
  jwt: { height: 480, load: () => import("./jwt").then((m) => m.JwtTool) },
  clicker: { height: 520, load: () => import("./clicker").then((m) => m.ClickerTool) },
  macro: { height: 580, load: () => import("./macro").then((m) => m.MacroTool) },
  inputtest: { height: 470, load: () => import("./inputtest").then((m) => m.InputTest) },
  random: { height: 440, load: () => import("./random").then((m) => m.RandomTool) },
  color: { height: 420, load: () => import("./color").then((m) => m.ColorTool) },
  urlparse: { height: 440, load: () => import("./urlparse").then((m) => m.UrlTool) },
  text: { height: 500, load: () => import("./text").then((m) => m.TextTool) },
};

/** 同步取出已加载过的功能组件，第二次打开零闪烁。 */
export function getLoadedFeature(name: string): FunctionComponent<FeatureProps> | undefined {
  return loadedCache.get(name);
}

/** 按需加载功能样式与组件，并去重并发加载请求。 */
export function loadFeature(name: string): Promise<FunctionComponent<FeatureProps>> {
  const hit = loadedCache.get(name);
  if (hit) return Promise.resolve(hit);
  const spec = features[name];
  if (!spec) return Promise.reject(new Error(`没有这个功能：${name}`));
  let pending = inflightCache.get(name);
  if (!pending) {
    pending = Promise.all([ensureFeaturesCSS(), spec.load()])
      .then(([, comp]) => {
        loadedCache.set(name, comp);
        inflightCache.delete(name);
        return comp;
      })
      .catch((err) => {
        inflightCache.delete(name);
        throw err;
      });
    inflightCache.set(name, pending);
  }
  return pending;
}
