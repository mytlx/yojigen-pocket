/**
 * 扩展用的宿主接口（window.pocket）的类型。页面里先引入宿主提供的脚本：
 *
 *   <script src="/__pocket.js"></script>
 *
 * 然后 `import { pocket } from "../../sdk/pocket"` 就有类型提示了。接口都是异步的。
 */

export interface PocketContext {
  api: number;
  plugin: string;
  tool: string;
  /** 打开时带进来的文字（搜索框里关键词后面的内容、选中的文字）。 */
  input: string;
  /** 额外的参数。带入图片时有 image（文件路径），带入文件时有 files（JSON 数组）。 */
  args: Record<string, string>;
  detached: boolean;
  float: boolean;
  platform: "darwin" | "windows" | "linux";
  version: string;
}

export interface FileNode {
  path: string;
  name: string;
  isDir: boolean;
  size: number;
  modified: number;
  /** 创建时间（毫秒）。文件系统不记的时候没有。 */
  created?: number;
  children?: FileNode[];
}

export interface RunEvent {
  kind: "start" | "stdout" | "stderr" | "exit";
  text?: string;
  code: number;
  millis?: number;
  stopped?: boolean;
  note?: string;
}

export interface Language {
  id: string;
  name: string;
  ext: string;
  tool?: string;
  formatter?: string;
}

export interface Reminder {
  id: string;
  /** 毫秒时间戳。 */
  at: number;
  title: string;
  body?: string;
}

export interface SearchAction {
  type: "openTool" | "copy" | "paste" | "open" | "notify";
  title?: string;
  tool?: string;
  args?: Record<string, string>;
  text?: string;
  target?: string;
  shortcut?: string;
  keepOpen?: boolean;
}

export interface SearchDoc {
  id: string;
  title: string;
  subtitle?: string;
  keywords?: string[];
  body?: string;
  icon?: string;
  preview?: { type: "text" | "code" | "image"; text?: string; url?: string; info?: string };
  tool?: string;
  args?: Record<string, string>;
  actions?: SearchAction[];
  updatedAt?: number;
}

export interface FetchResult {
  status: number;
  ok: boolean;
  headers: Record<string, string>;
  text?: string;
  base64?: string;
}

export interface Pocket {
  api: number;
  context: PocketContext | null;
  /** 宿主把上下文交过来之后完成。 */
  ready: Promise<PocketContext>;
  call(method: string, ...args: unknown[]): Promise<unknown>;
  on<T = unknown>(event: string, fn: (data: T) => void): () => void;
  /** 每次带着内容进来时调用（第一次打开，以及窗口开着时再次被叫到）。 */
  onEnter(fn: (ctx: PocketContext) => void): () => void;
  ui: {
    toast(text: string, error?: boolean): Promise<void>;
    copy(text: string, label?: string): Promise<void>;
    close(): Promise<void>;
    detach(): Promise<void>;
    /** 记下当前的主要内容：分离成独立窗口时带过去。 */
    remember(value: string): Promise<void>;
  };
  storage: { get<T = unknown>(key: string): Promise<T | null>; set(key: string, value: unknown): Promise<void> };
  /** 文件读写。root 为空是扩展自己的私有目录；其余的要在清单的 permissions.dirs 里声明。 */
  fs: {
    tree(root?: string): Promise<FileNode[]>;
    read(root: string, path: string): Promise<string>;
    write(root: string, path: string, content: string): Promise<void>;
    createFile(root: string, dir: string, name: string, content?: string): Promise<string>;
    writeBinary?(root: string, dir: string, name: string, base64: string): Promise<string>;
    assetUrl?(root: string, path: string): Promise<string>;
    createFolder(root: string, dir: string, name: string): Promise<string>;
    rename(root: string, path: string, name: string): Promise<string>;
    move(root: string, path: string, dir: string): Promise<string>;
    delete(root: string, path: string): Promise<void>;
    reveal(root: string, path?: string): Promise<void>;
    abs(root: string, path?: string): Promise<string>;
    open(root: string, path: string): Promise<void>;
    openWith(root: string, path: string): Promise<void>;
    pick(exts?: string[]): Promise<{ name: string; path: string; text?: string; base64?: string } | null>;
    saveAs(name: string, content: string): Promise<string>;
  };
  fetch(
    url: string,
    options?: {
      method?: string;
      headers?: Record<string, string>;
      body?: string;
      bodyBase64?: string;
      multipart?: { field: string; filename: string; mime?: string; base64: string; fields?: Record<string, string> };
    },
  ): Promise<FetchResult>;
  runner: {
    languages(): Promise<Language[]>;
    format(lang: string, code: string): Promise<string>;
    run(request: { lang: string; code: string; stdin?: string; timeout?: number }, onEvent: (e: RunEvent) => void): Promise<void>;
    stop(): Promise<void>;
  };
  /** 悬浮窗工具专用。 */
  window: {
    info(): Promise<{ x: number; y: number; width: number; height: number; area: { x: number; y: number; width: number; height: number } }>;
    move(dx: number, dy: number): Promise<{ x: number; y: number; hit: boolean }>;
    ground(): Promise<number>;
    resize(width: number, height: number): Promise<void>;
    dragStart(): Promise<void>;
    dragMove(dx: number, dy: number): Promise<void>;
    setAlwaysOnTop(on: boolean): Promise<void>;
    close(): Promise<void>;
  };
  backend: { call<T = unknown>(method: string, ...params: unknown[]): Promise<T>; on(fn: (msg: { event: string; data: unknown }) => void): () => void };
  /**
   * 定时提醒（API 3，要声明 permissions.reminders）：由宿主保管，工具没开着、应用重启过也会到点通知。
   * set 每次给出全部提醒，换掉之前登记的；点通知会打开登记它的工具，args.reminder 是那条的 id。
   */
  reminders?: { set(list: Reminder[]): Promise<void>; list(): Promise<Reminder[]> };
  /**
   * 静态搜索索引（API 4，要声明 permissions.search 与 plugin.json 的 search）：
   * 交给宿主保管后，工具关着、应用重启过也能在主搜索框里毫秒级检索。
   */
  search?: {
    replace(scope: string, docs: SearchDoc[]): Promise<void>;
    upsert(scope: string, docs: SearchDoc[]): Promise<void>;
    remove(scope: string, ids: string[]): Promise<void>;
    clear(scope: string): Promise<void>;
  };
  /** 点对点直传（需声明 permissions.peer）。 */
  peer?: {
    status(): Promise<unknown>;
    start(port?: number): Promise<unknown>;
    stop(): Promise<void>;
    connect(token: string): Promise<unknown>;
    confirm(code: string): Promise<unknown>;
    reject(): Promise<void>;
    disconnect(): Promise<void>;
    pickFiles(): Promise<unknown>;
    sendFiles(paths: string[]): Promise<unknown>;
    sendText(text: string): Promise<unknown>;
    cancelTransfer(id: string): Promise<void>;
    clearHistory(): Promise<void>;
    revealFile(path: string): Promise<void>;
  };
  copyText(text: string): Promise<void>;
  /** 需声明 permissions.clipboard。 */
  readClipboard(): Promise<string>;
  /** 需声明 permissions.clipboard。 */
  readClipboardImage?(): Promise<string>;
  /** 需声明 permissions.clipboard。 */
  pasteText?(text: string): Promise<void>;
  getStorage?<T = unknown>(key: string): Promise<T | null>;
  setStorage?(key: string, value: unknown): Promise<void>;
  openExternal(url: string): Promise<void>;
  notify(title: string, body?: string): Promise<void>;
  hide(): Promise<void>;
}

export const pocket = (typeof window !== "undefined" ? (window as unknown as { pocket: Pocket }).pocket : undefined) as Pocket;
