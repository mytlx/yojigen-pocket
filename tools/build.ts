// MyGo 0.7.4 always requests a timestamp for non-ad-hoc macOS signatures.
// Opt in per checkout for private local certificates only; keep release builds unchanged.
import { spawnSync } from "node:child_process";
import { delimiter, join } from "node:path";

const env = { ...process.env };
const gitConfig = (...args: string[]) =>
  spawnSync("git", ["config", "--local", ...args], { encoding: "utf8" }).stdout?.trim();
if (process.platform === "darwin" && !env.CI && !env.POCKET_SIGN_IDENTITY &&
    gitConfig("--bool", "--get", "pocket.offlineSigning") === "true") {
  const identity = gitConfig("--get", "pocket.signingIdentity");
  if (identity && identity !== "-") {
    env.POCKET_LOCAL_SIGNER = identity;
    env.PATH = join(import.meta.dirname, "macos-local-sign") + delimiter + env.PATH;
    console.log("本地构建：使用固定证书签名，不请求在线时间戳。");
  }
}
// mygo build 不写 -platform 时只打本机的架构（Apple 芯片的 Mac 上就是 arm64）。
// Mac 和 Windows 一样按芯片分开打包：在 Mac 上默认 Apple 芯片和 Intel 各打一个；写了 -platform 就照写的打。
const args = process.argv.slice(2);
const hasPlatform = args.some((a) => /^--?platform(=|$)/.test(a));
if (process.platform === "darwin" && !hasPlatform) args.unshift("-platform", "darwin/arm64,darwin/amd64");
const result = spawnSync("mygo", ["build", ...args], { env, stdio: "inherit" });
if (result.error) console.error(result.error.message);
process.exit(result.status ?? 1);
