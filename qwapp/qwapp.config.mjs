// @ts-check
import { capability, defineQwenWorkApp } from "@ali/qwenwork-app-desktop-sdk/config"

/**
 * 安装包占位：千问画布 UI 在 web-qwen/（Host 直开），不在此包内嵌远程页。
 * 后续若要把 UI 迁入包内 Vite，再改 View 入口。
 */
export default defineQwenWorkApp({
  id: "com.meifannao.canvas",
  name: "没烦恼创作",
  version: "1.2.0",
  description: "千问前端见仓库 web-qwen/；本包为安装占位。",
  author: "没烦恼",
  icon: "assets/icon.png",
  runtime: { minVersion: "2.2.0" },
  sdk: { global: "qw" },
  main: { entry: "src/main.ts", scope: "installation" },
  views: [{ id: "main", entry: "src/ui/index.html", title: "没烦恼创作" }],
  entrypoints: { primaryView: "main" },
  permissions: [capability.qwenwork.getVersion],
})
