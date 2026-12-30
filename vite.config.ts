import { resolve } from "node:path";
import { defineConfig } from "vite";

export default defineConfig({
  server: {
    // `mygo dev` 时应用加载这个地址（mygo.config.ts 的 devUrl）。
    port: 5173,
    strictPort: true,
    watch: { ignored: ["**/.mygo/**", "**/build/**"] },
  },
  build: {
    target: "es2022",
    rollupOptions: {
      input: {
        launcher: resolve(import.meta.dirname, "index.html"),
        settings: resolve(import.meta.dirname, "settings.html"),
        feature: resolve(import.meta.dirname, "feature.html"),
        // 扩展的悬浮窗（桌面宠物这类）用的宿主页面
        float: resolve(import.meta.dirname, "float.html"),
        // 截图时盖在屏幕上的框选界面
        capture: resolve(import.meta.dirname, "capture.html"),
        // Snipaste 风格悬浮贴图窗口
        pinshot: resolve(import.meta.dirname, "pinshot.html"),
        // 桌面便利贴独立悬浮窗
        sticky: resolve(import.meta.dirname, "sticky.html"),
      },
    },
  },
});
