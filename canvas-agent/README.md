# Canvas Agent

网页对话通过本地服务运行 Codex，插件通过同一个 MCP 操作画布。工具定义由服务端 `toolcatalog` 生成；画布/媒体/控制动作与只读查询统一调用服务端 Agent 接口完成鉴权、策略校验、审批和审计，网页只负责同步当前画布与展示结果。

当前 npm 包版本：`0.1.6`（`canvas-agent/package.json`、`canvas-agent/.codex-plugin/plugin.json`、`index.mjs` MCP Server 与 `codex.mjs` 客户端标识保持同一版本）。

## 启动

安装 Node.js 22+ 后，在终端执行唯一推荐启动命令，npx 会从 npm 获取服务及依赖：

```sh
npx -y @mfncanvas/canvas-agent@latest --origin <当前站点Origin>
```

首次启动自动生成 Token，保存在当前用户的 `~/.mfncanvas/codex-agent.json`；下次启动复用。终端显示 `Local URL` 和 `Connect token`，默认地址为 `http://127.0.0.1:3210`。网页与服务在同一台电脑运行，不需要克隆仓库或手工创建 `.env`；手动启动需通过 `--origin <当前站点Origin>`（或环境变量 `CANVAS_AGENT_ORIGINS`）显式授权站点来源，插件自动打开时会自动完成来源授权。

网页连接面板“方式二”自动生成的手动启动命令与此保持一致（`npx -y @mfncanvas/canvas-agent@latest --origin <当前站点Origin>`）；从插件自动连接时由插件通过一次性本机跳转自动授权站点 Origin，无需手工执行该命令。

Codex 尚未登录时执行 `npx -y @openai/codex@0.169.1 login` 并完成登录，已有登录态会直接复用。该版本与 `package.json` 的 `@openai/codex` 依赖一致。

## Token 与本地存储策略

- 服务 Token：首次启动用 `crypto.randomBytes(32)` 生成十六进制 Token；持久化在 `~/.mfncanvas/codex-agent.json`（写入权限 `0600`），仅当前系统用户可读；可通过 `CANVAS_AGENT_TOKEN`（至少 32 字符）覆盖。
- 服务只监听 `127.0.0.1`（默认端口 `3210`，可用 `CANVAS_AGENT_PORT` 覆盖），不对外网暴露；授权 Origin 或持 Token 调用 `GET /config` 返回 `{ url, hasToken }`，无 Origin 且无 Token 的本机存活探测仅返回最小非敏感状态 `{ running: true, hasToken }`（绝不泄露 `url`/`token`/`origins`）；只有 `npx -y @mfncanvas/canvas-agent@latest config` 子命令会输出 `{ url, token, origins }`，请勿分享。
- 所有 HTTP/SSE 请求均必须通过 `x-canvas-agent-token` 请求头携带 Token（禁止通过 URL query `?token=` 传递敏感凭证），并使用常量时间等值比较；未正确携带 Token 返回 401。
- 网站来源与本机端点隔离：实行强 Origin 白名单前置拦截，未授权的浏览器 Origin 在 Token 校验前即直接返回 403（且不反射 CORS/PNA 响应头），必须通过插件自动打开（本机 `/bootstrap` 一次性跳转签发）或在启动时传入 `--origin <origin>` / `CANVAS_AGENT_ORIGINS`（逗号分隔）显式授权。`GET /tools` 与 `POST /tools/call` 均严格拦截任何携带 `Origin` 请求头的浏览器请求（一律返回 403），仅允许无 `Origin` 的本机 MCP 进程调用。
- 视频分析：优先由网页上传 Blob；仅在必须传远程 URL 时才由本地 Agent 下载，且只允许 http/https 公网地址（拒绝回环/私网/链路本地/CGNAT/IPv6 本地地址）、禁止重定向，单文件最大 256MB，防止被网页诱导访问本机或内网资源；解码器在 Linux/Windows 优先使用内置精简 FFmpeg，在 macOS（`darwin/arm64`、`darwin/x64`）或未配置精简 FFmpeg 下载源时自动探测并回退至系统 PATH 中已安装的 `ffmpeg`（如 `brew install ffmpeg`）。
- 浏览器/网页侧：站点账号登录态只由 HttpOnly Cookie（`mfncanvas_access` / `mfncanvas_refresh`）承载；本地 Agent Token 仅用于连接本机 `127.0.0.1` 服务，与站点会话 Cookie 相互独立。插件打开画布时会通过 URL hash 传入 `agentUrl` / `agentToken`，页面消费后立即从地址栏移除，不写入 `localStorage`（网页端仅保留当前会话内存连接信息）。
- 断开连接会结束对应 Codex 进程，已提交的生成任务仍由现有画布流程处理。
- 网页删除 Codex 会话时分别执行平台 Agent 会话清理（幂等）与本地 `thread/archive` 归档：未连接本机服务或线程属于其他本地服务时归档显式失败，网页保留该会话并允许重试，不伪装删除成功；删除前会先停止该会话的在途 turn。
- 工具调用：Codex/MCP 只使用原生工具调用与服务端生成的工具目录，不从正文或 Markdown/JSON 示例提取执行指令，不启用文本协议回退。无 `steps` 的 `set_agent_state` 走受工作版本校验的会话状态更新用例并校验节点归属；模型步的进度、阶段、可恢复性、媒体地址/素材 ID 与视频时长约束来自同一服务端工具事实。模型不支持视觉时不会假装已查看图片。

## 插件自动连接

在 Codex 所在电脑执行：

```sh
codex plugin marketplace add ./canvas-agent
codex plugin add canvas-agent@mfncanvas
```

安装后新建 Codex 对话，说“帮我打开并连接到 没烦恼创作”。插件优先使用当前对话提供的画布地址或原画布标签；无法确定站点时再询问地址。

插件市场定义在仓库根目录的 `.agents/plugins/marketplace.json`，指向仓库内的 `canvas-agent` 插件目录。市场名 `mfncanvas` 仅为安装标识；插件从本地项目目录加载，MCP 和连接 Skill 通过 npx 使用 npm 上的服务，无需进入插件缓存安装依赖。

插件会启动服务、自动带入连接信息，并通过 MCP 确认目标画布。已有画布优先复用原浏览器标签；标签不可控时使用 `npx -y @mfncanvas/canvas-agent@latest open "<画布URL>" <浏览器> [浏览器参数...]`。浏览器支持 `chrome`、`edge`、`firefox`、`brave` 和 `default`，保持原浏览器及配置；画布地址沿用实际的 `/canvas/[id]` 路由。浏览器的本地网络权限提示由用户允许。

移除插件执行 `codex plugin remove canvas-agent`。

## 直接注册 MCP

与插件安装二选一：

```sh
codex mcp add mfncanvas -- npx -y @mfncanvas/canvas-agent@latest mcp
```

直接注册 MCP 不包含自动打开 Skill，需要先启动服务并连接画布。移除时执行 `codex mcp remove mfncanvas`。

## 本机配置与范围

`npx -y @mfncanvas/canvas-agent@latest config` 输出 `{url, token, origins}`，首次尚未启动时会提示先启动服务。

`CANVAS_AGENT_TOKEN`、`CANVAS_AGENT_PORT`、`CANVAS_AGENT_ORIGINS` 可选环境变量覆盖 Token、端口和预置来源；更改后重启服务。通常无需设置。

外部 MCP 默认只操作唯一已连接的画布；多个画布连接时，通过 MCP 环境变量 `CANVAS_AGENT_CLIENT_ID` 明确目标。

默认权限为 `workspace-write` 与 `on-request`，工作目录为实际 Agent 包目录。服务不写 Codex 全局配置文件；其他全局 MCP 是否合并到当前会话尚未联调确认。

## ComfyUI Bridge（独立 Go 模块）

`canvas-agent/native/comfy-bridge/` 是独立的 Go 模块（`module mfncanvas/comfy-bridge`），实现本地 ComfyUI Bridge 客户端与恢复/输出逻辑，不随 npm 包发布（`package.json` 的 `files` 仅包含 `index.mjs`、`codex.mjs` 与 `suggestions.mjs`）。

- 构建：`cd canvas-agent/native/comfy-bridge && go build -trimpath -ldflags="-s -w" -o MfnCanvas-ComfyBridge .`
- 测试：`cd canvas-agent/native/comfy-bridge && go vet ./... && go test -count=1 ./...`
- CI：`.github/workflows/ci.yml` 的 `comfy-bridge` job 独立执行 gofmt、`go vet` 与 `go test`。

原 `canvas-agent/scripts/build-comfy-bridge.ts` 未接入前端/发布流程且产物无消费方，已作为死代码删除；需要预编译二进制时直接使用上述 `go build` 命令。
