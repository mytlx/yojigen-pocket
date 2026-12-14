import { Settings } from "../mygo";

/** 浏览器自己的提示性错误，以及跨源脚本那种什么信息都没有的「Script error.」，不记。 */
const noise = [/ResizeObserver loop/i, /^Script error\.?$/i];

/** WebKit 的 stack 里没有消息本身，只有调用栈；匿名代码的栈只剩一串「@」，没用。 */
function describe(err: unknown): string {
  if (err && typeof err === "object") {
    const e = err as { name?: string; message?: string; stack?: string };
    const head = e.message ? `${e.name && e.name !== "Error" ? e.name + ": " : ""}${e.message}` : String(err);
    const frames = (e.stack ?? "")
      .split("\n")
      .filter((l) => l.trim() && l.trim() !== "@" && !(e.message && l.includes(e.message)));
    return frames.length ? `${head}\n${frames.join("\n")}` : head;
  }
  return String(err);
}

/**
 * 把页面里没被处理的错误（脚本异常、没人接的 Promise 拒绝）记进软件日志，来源写成 web:<page>。
 * 设置 → 日志里能看到，排查「点了没反应」这类问题时不用开开发者工具。
 */
export function reportPageErrors(page: string) {
  const send = (message: string) => {
    if (!message || noise.some((r) => r.test(message.trim()))) return;
    // 上报本身失败就算了，不能再引出新的错误。
    Settings.reportPageError(page, message).catch(() => {});
  };
  addEventListener("error", (e) => {
    if (noise.some((r) => r.test(e.message ?? ""))) return;
    if (e.error) send(describe(e.error));
    else if (e.message) send(`${e.message}${e.filename ? `（${e.filename}:${e.lineno}:${e.colno}）` : ""}`);
  });
  addEventListener("unhandledrejection", (e) => {
    send("没有处理的异步错误：" + describe(e.reason));
  });
}
