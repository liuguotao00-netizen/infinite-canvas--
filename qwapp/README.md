# 没烦恼创作 QWAPP

千问办公应用壳：iframe 打开生产站点（`https://ai.meifannao.cn/?embed=1`），千问 Agent Dock 通过画布工具操作当前打开的项目。站点顶栏保留，内置助手在 embed 模式下关闭。

生产包只允许 iframe 与 `postMessage` 使用 `https://ai.meifannao.cn`。本地联调时把 `src/bridge-protocol.ts` 里 `SITE_ORIGIN` 临时改为 `http://127.0.0.1:3000`，并把 `qwapp.config.mjs` 的 `frameDomains` 临时加上该 origin 后重新 `npm run build`。

## 本机联调

1. 仓库根目录启动 Go（默认 8080）。
2. `web/` 启动 Next：`pnpm dev`（iframe 必须用 `127.0.0.1`，不要用 `localhost`）。
3. 本目录安装并构建：

```bash
npm ci --ignore-scripts --no-audit --no-fund
npm run validate
npm run build
```

4. 千问办公写入 `~/.qwenworkcn/qwapps-state/qwapp-enabled.flag` 后重启，安装 `dist/com.meifannao.canvas-*.qwapp`（应用 ID：`com.meifannao.canvas`）。
5. 打开应用 → 用顶栏进入一张画布 → 在右侧 Dock 说「读一下当前画布」。

未打开画布时工具会返回「当前没有打开的画布」。独立浏览器访问站点（无 `embed=1`）时内置助手仍可用。
