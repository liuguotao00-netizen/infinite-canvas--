# mfn-bridge & mfn-bridge-desktop

`mfn-bridge`（短命令别名 `mfn`）是没烦恼创作（`mfncanvas`）的跨平台零 CGO 单二进制本地连接核心，配合同级目录 `mfn-bridge-desktop`（Tauri 2 极薄桌面控制壳）构成**一核双模免浏览器双向直连体系**（受管理后台 `localBridgeEnabled` 总闸门控制，默认关闭）：

1. **方式一：桌面客户端 + 反向本地受控执行 + 本地 MCP Host（云 → 端）**
   - 设备通过 OAuth Device Code（8 位配对码 `XXXX-XXXX`）与本机生成的 **Ed25519 密钥对**（存储于 macOS Keychain / Windows DPAPI / Linux SecretService，服务标识 `cn.meifannao.bridge`）绑定云端账号，主动建立 `WSS /api/bridge/v1/connect`；
   - 内置纯 Go SQLite WAL 四表账本（`~/.mfn-bridge/state.db`）与**两阶段 30s `StartPermit` 安全门**；云端画布 Agent 调用 `bridge_*` 工具需经网页人工审批 + 本机信任策略核验（越界触发桌面端置顶三态确认弹窗：`仅本次允许` / `允许并加入信任范围` / `拒绝`）；
   - 内置 5 大确定性本地创作能力：本地 MCP Host（`~/.mfn-bridge/mcp.json`）、硬件与软件探测 `probe`、剪映草稿工程生成 `jianying`、本地文件夹 `rag`、本机 `comfyui`、`ffprobe` 媒体质检 `mediaqa`（已彻底移除远程 Shell 与目录别名机制，确保本机安全隔离）。
2. **方式二：正向 CLI + stdio MCP + 多文件 Skill Pack（端 → 云，服务脚本与终端 Agent）**
   - 日常 CLI 与 `mfn mcp` 100% 免浏览器直连 `/api/bridge/v1/*`（401 单飞互斥 + Ed25519 签名自动刷新续期，旧 RefreshToken 异常重放自动触发设备吊销熔断）；
   - 原生支持本项目 **13 类一等画布节点**（`image`, `panorama`, `text`, `config`, `video`, `audio`, `colorgrade`, `media-conversion`, `director`, `group`, `note`, `character`, `product`）三级省 Token 读取与原子增删改连线批处理、资源上传下载、素材列表、可用逻辑模型与实时参数 Schema 探查、任务 `--wait` 阻塞跟踪，并正交桥接服务端单源 `external` 全量平台工具（知识库检索、角色卡/商品卡锚点操作与受会话权限保护的媒体生成提案）；
   - 支持一键将 `mfn-bridge` / `mfn` 装入系统 `PATH`，并一键探测与幂等无损武装 **Claude Code、Codex CLI、Cursor、Antigravity、Windsurf、OpenClaw** 6 大终端 Agent（Skill 目录 `mfn-bridge`，stdio MCP 服务键名 `mfncanvas`）。
3. **系统级共享 ComfyUI 算力桥子命令（`comfy-worker`）**
   - 内置 `mfn-bridge comfy-worker` 子命令服务于管理后台系统级共享 ComfyUI 工作流渠道（`/api/bridge/comfy/*`），统一单二进制分发。

## 构建与测试

```bash
# 1. Go 核心静态检查、竞态测试与零 CGO 编译
cd mfn-bridge
go vet ./...
go test -race -count=1 ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o mfn-bridge ./cmd/mfn-bridge

# 2. Tauri 2 桌面客户端前端构建与 Rust 校验
cd ../mfn-bridge-desktop
bun install
bun run build
cd src-tauri && cargo check
```

## 常用命令速查

```bash
# 设备码登录配对与本机环境自检
mfn-bridge login --server https://your-domain.example.com
mfn status
mfn doctor

# 一键为本机已安装的终端 Agent 安装多文件 Skill Pack 与 stdio MCP
mfn skill install --target all
mfn mcp-config --install claude

# 账号余额、13 节点画布编排、单源平台工具与资源流转
mfn account whoami --json
mfn account balance --json
mfn canvas list --json
mfn canvas create --title "第1集分镜画布" --use --json
mfn canvas get --summary --json
mfn tool list --json
mfn resource upload ./shot01.png --json

# 启动无头反向受控守护进程
mfn start
```
