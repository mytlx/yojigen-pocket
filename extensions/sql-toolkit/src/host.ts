import { pocket, type PocketContext } from "../../sdk/pocket";

export interface ToolkitCtx {
  platform: string;
  detached: boolean;
  toast(text: string, error?: boolean): void;
  copy(text: string, label?: string): Promise<void>;
  copySilent(text: string): Promise<void>;
  readClipboard(): Promise<string>;
  remember(value: string): void;
  saveAs(name: string, content: string): Promise<string | null>;
}

const hasPocket = () => typeof window !== "undefined" && Boolean((window as unknown as { pocket?: unknown }).pocket);

export function makeCtx(c?: PocketContext | null): ToolkitCtx {
  return {
    platform: c?.platform ?? "windows",
    detached: c?.detached ?? false,
    toast(text: string, error?: boolean) {
      if (hasPocket()) {
        void pocket.ui.toast(text, error);
      }
    },
    async copy(text: string, label?: string) {
      if (!text) return;
      if (hasPocket()) {
        await pocket.ui.copy(text, label);
        return;
      }
      if (typeof navigator !== "undefined" && navigator.clipboard) {
        await navigator.clipboard.writeText(text);
      }
    },
    async copySilent(text: string) {
      if (!text) return;
      if (hasPocket() && typeof pocket.copyText === "function") {
        await pocket.copyText(text);
        return;
      }
      if (typeof navigator !== "undefined" && navigator.clipboard) {
        await navigator.clipboard.writeText(text);
      }
    },
    async readClipboard(): Promise<string> {
      if (hasPocket()) {
        return (await pocket.readClipboard()) ?? "";
      }
      if (typeof navigator !== "undefined" && navigator.clipboard) {
        return await navigator.clipboard.readText();
      }
      return "";
    },
    remember(value: string) {
      if (hasPocket()) {
        void pocket.ui.remember(value);
      }
    },
    async saveAs(name: string, content: string): Promise<string | null> {
      if (hasPocket() && pocket.fs?.saveAs) {
        return await pocket.fs.saveAs(name, content);
      }
      return null;
    },
  };
}

export const storage = {
  async get<T>(key: string): Promise<T | null> {
    try {
      if (hasPocket()) {
        return await pocket.storage.get<T>(key);
      }
      if (typeof localStorage !== "undefined") {
        const raw = localStorage.getItem(`pocket.sql-toolkit.${key}`);
        return raw ? (JSON.parse(raw) as T) : null;
      }
    } catch {
      // ignore storage read error
    }
    return null;
  },
  async set(key: string, value: unknown): Promise<void> {
    try {
      if (hasPocket()) {
        await pocket.storage.set(key, value);
        return;
      }
      if (typeof localStorage !== "undefined") {
        localStorage.setItem(`pocket.sql-toolkit.${key}`, JSON.stringify(value));
      }
    } catch {
      // ignore storage write error
    }
  },
};

export function onHostEnter(fn: (ctx: PocketContext) => void): () => void {
  if (hasPocket()) {
    return pocket.onEnter(fn);
  }
  fn({
    api: 1,
    plugin: "sql-toolkit",
    tool: "sql-toolkit",
    input: "",
    args: {},
    detached: false,
    float: false,
    platform: "windows",
    version: "dev",
  });
  return () => undefined;
}
