// @ts-check

import {
  defineQwenWorkApp,
} from "@qwenwork/app-sdk/config"

export default defineQwenWorkApp({
  runtime: { minVersion: "2.2.0" },
  id: "com.mfncanvas.infinite-canvas",
  name: "没烦恼创作",
  version: "1.0.0",
  description: "在千问办公中打开没烦恼创作完整站点，由千问 Agent 通过工具操作画布。",
  author: "没烦恼创作",
  sdk: {
    global: "qw",
  },
  main: {
    entry: "src/main.ts",
    environment: "node",
    scope: "installation",
    activation: "onDemand",
    retention: "idle",
  },
  views: [
    {
      id: "main",
      entry: "src/ui/index.html",
      title: "没烦恼创作",
      security: {
        csp: {
          frameDomains: [
            "https://ai.meifannao.cn",
            "http://127.0.0.1:*",
          ],
        },
      },
    },
  ],
  entrypoints: { primaryView: "main" },
  resources: [
    { source: "resources/agent/AGENT.md", target: "agent/AGENT.md" },
  ],
  permissions: [],
})
