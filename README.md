# 没烦恼创作 (mfncanvas)

面向图片、视频、音频与文本的 AI 创作工作台，把无限画布编排、统一生成任务、参考素材、工作流、对话 Agent 与提示词/素材库放在同一个界面里。

## 核心功能

- **无限画布**：多画布项目、节点拖拽缩放、连线、小地图、撤销重做、导入导出；本地优先保存（pending/tombstone/outbox）与账号同步、版本冲突恢复、公开只读分享与实时协作
- **统一 AI 创作**：图/视频/音频/文本/工作流统一走 `POST /api/v1/tasks` 任务链路，支持流式文本、停止/重试/恢复；任务结果先交付并固化计费证据，成功结算失败进入待核对（人工复核），自动退款严格排除已交付任务
- **创作工作台**：生图工作台与视频创作台，任务刷新恢复、历史结果合并、分类管理与素材复用
- **参考素材与媒体**：服务器素材库、我的素材、本地图片缓存；存储配额事务预留与上传分片失败重试/云存储清理 outbox；系统对象存储（S3/火山 TOS/阿里云 OSS/腾讯 COS/七牛）与资源台账 `resources`
- **3D 导演台与全景图**：独立 3D 场景布置角色/模型/机位、截图与时间轴关键帧、全景背景
- **Agent 与本地连接（`mfn-bridge`）**：画布内云端创作 Agent 与免浏览器一核双模本地桥 `mfn-bridge`（Tauri 2 桌面端 + 反向 5 大确定性本地创作能力〔本机 ComfyUI / 剪映草稿 / FFmpeg 媒体质检 / 本地 RAG / 本地 MCP Host，彻底移除远程 Shell 与 `WorkspaceRoots`〕，以及正向 `mfn` CLI + stdio MCP + 多文件 Skill Pack 一键武装 6 大终端 Agent）双向协同；统一 49 工具准入、会话权限与画布/单次付费/本地桥接审批、持久等待表单续接、确定性项目检查点、计划/撤销/任务恢复与可选编排（停用 Agent 不影响普通画布/上传/生成/计费）
- **提示词与工作流**：提示词库管理、公开/个人创作工作流模板、系统/用户 Skill
- **管理后台**：用户（严格 DTO）、模型与渠道、支付/账单/对账/支付异常人工处理、充值/兑换码、日志与审计、存储设置、功能开关与运行时配额

## 技术栈

- 前端：Vite、React Router、React、TypeScript、Tailwind CSS、Ant Design、Zustand、TanStack Query，Bun 构建
- 后端：Go 1.26、Gin、GORM；PostgreSQL（`pgx`，通过极薄 `Dialect` 接口留有方言扩展口），Redis 为必需依赖
- 数据库迁移：`pressly/goose/v3`（原生 SQL `migrations/postgres/00001_init.sql` + SHA-256 指纹只读校验），统一入口 `cmd/migrate`；生产只通过版本化迁移建表；PostgreSQL 使用 session 级 advisory lock；破坏性回滚需 `--allow-destructive`
- 认证：浏览器 HttpOnly Cookie（`mfncanvas_access` / `mfncanvas_refresh`）+ Gin 原生 CSRF 同源校验（失败中止）；机器调用 Bearer Token（`/api/auth/token*`）双轨隔离
- 本地优先同步：IndexedDB 严格持久化（失败抛 `StorageError`），按账号 scope 隔离的 pending/outbox/tombstone 与三路 rebase 冲突恢复（普通 409 合并成功不产生假冲突，仅真实不可合并/耗尽/落盘失败保留恢复副本）；远删仅以云端权威状态确认，恢复副本可在画布列表导出或另存为新画布
- 部署：Docker / Docker Compose / Render（`render.yaml`）/ 非 Docker 发布包（`scripts/build-release.sh`）

## 快速开始

### Docker Compose（推荐）

需要 Docker 与 Docker Compose。生产 compose 会启动 PostgreSQL、Redis、一次性 `migrate` 服务、独立 `agent-runner`（Agent Node/Pi 运行时，主镜像不含 Node）与应用容器，端口统一为 `3000`。

```bash
cp .env.example .env

# 生成并填写生产必填项（APP_ENV=production 时缺失/弱值会拒绝启动；Compose 强制校验）
openssl rand -base64 48   # 写入 .env 的 JWT_SECRET（≥32 字符）
openssl rand -base64 32   # 写入 .env 的 DATA_ENCRYPT_KEY（≥16 字符）
openssl rand -base64 24   # 写入 .env 的 ADMIN_PASSWORD（≥12 位且非 mfncanvas）
openssl rand -hex 24      # 写入 .env 的 METRICS_TOKEN（≥16 位）
openssl rand -hex 24      # 写入 .env 的 AGENT_RUNNER_TOKEN（≥32 位，主服务与 agent-runner 共用）
# 同时在 .env 设置 PUBLIC_BASE_URL=http://localhost:3000（对外部署改为 HTTPS 域名）；ADMIN_PHONE 可选
# AGENT_RUNNER_URL/AGENT_BRIDGE_HOST 由 Compose 覆盖为 http://agent-runner:8081 / app，无需手动填写
```

`.env.example` 不能直接复制后用于生产/Compose；缺失 `AGENT_RUNNER_TOKEN` 等必填项会在启动前报错。

迁移与启动：

```bash
docker compose up -d --build        # Postgres + Redis + agent-runner + migrate(up) + app
docker compose logs -f migrate      # 查看迁移结果
docker compose logs -f agent-runner # 查看独立 Agent 运行时健康状态
docker compose -f docker-compose.local.yml up -d --build   # 本地源码构建等价编排
```

启动后访问 `http://localhost:3000`，默认管理员用户名 `admin`，密码为 `.env` 中的 `ADMIN_PASSWORD`（无默认弱密码；`ADMIN_PHONE` 可选）。主镜像包含 `cmd/server`、`cmd/migrate`、支付插件可执行体（`/app/bin/payment-*`）、`plugin-packages/`、前端静态产物与视频分析所需 FFmpeg（`/usr/bin/ffmpeg`，默认 `CANVAS_VIDEO_FFMPEG_PATH=/usr/bin/ffmpeg`），默认 `PORT=3000`、`HEALTHCHECK` 使用 `/readyz`；独立 `agent-runner` 镜像包含 Node 22 与 Pi 运行时（`/healthz`），生产不会回退本地内嵌 Node。

### 本地开发

需要 Go 1.26+、Node.js >=22.19.0（本地内嵌 Agent 运行时；生产使用独立 `agent-runner` 镜像）、Bun 1.3+、PostgreSQL（16+）与可访问的 Redis。

```bash
cp .env.example .env
# 按需修改数据库/Redis；生产密钥可参考上方 openssl 生成。开发模式未设管理员密码时回落为 mfncanvas 并告警（仅本地）。
# 本地使用内嵌 Agent 运行时前先安装 Pi 依赖：cd agent-runtime/pi && npm ci --ignore-scripts && cd ../..

go run ./cmd/migrate up             # 必需：空库先执行版本化迁移（00001 基线；未发布前直接改基线）
go run ./cmd/server                 # 后端默认 http://127.0.0.1:8080

# 另开终端启动前端（Vite 开发服务器，默认代理 /api 到 127.0.0.1:8080）
cd web && bun install && bun run dev   # http://localhost:3000
```

探针与指标：`/healthz`（存活）、`/readyz`（数据库/Redis/迁移/worker 就绪，未就绪返回 503）、`/metrics`（生产必须配置 `METRICS_TOKEN` 并带 `Authorization: Bearer <token>`，否则 401）。

数据库重置（不兼容旧库/旧浏览器缓存）：重建 PostgreSQL 空库 → 清空浏览器站点数据 → 重新 `go run ./cmd/migrate up` → 重启并重新登录。`down` 首版/`-target=0` 需显式 `--allow-destructive`。完整五步流程见 [本地开发](docs/backend/local-development.md#6-重置开发数据库与浏览器持久化)。

## 端口与数据目录

| 场景 | 端口/路径 |
| --- | --- |
| 本地后端 `go run ./cmd/server` | `PORT` 默认 `8080` |
| 本地前端 Vite dev | `3000`（代理 `/api` 到 `API_BASE_URL`，默认 `http://127.0.0.1:8080`） |
| Docker 镜像 / Compose / Render | 主服务容器内 `3000`，独立 `agent-runner` 容器内 `8081`（不暴露宿主机）；Compose 宿主机 `3000`（可用 `APP_PORT` 覆盖） |
| 非 Docker 发布包 | `start-api.sh` 默认 `PORT=3000`，`start-agent-runner.sh` 默认 `8081`；Nginx 反代到 `127.0.0.1:3000` |
| 数据根目录 | `DATA_DIR`（默认 `data`；Docker 内 `/app/data`） |
| 前端静态产物 | `WEB_DIST_DIR`（Docker 内 `/app/web/dist`，发布包 `web/dist`） |

## 环境变量

完整模板与注释见 [.env.example](.env.example)。要点：

- `APP_ENV`：`development` / `production`（`RENDER=true` 同样视为生产）。
- 生产必填：`ADMIN_PASSWORD`（≥12 位且非 `mfncanvas`；`ADMIN_PHONE` 可选无默认）、`JWT_SECRET`（≥32 字符且非默认）、`DATA_ENCRYPT_KEY`（≥16 字符）、`PUBLIC_BASE_URL`（合法 URL）、`METRICS_TOKEN`（≥16 字符）、`DATABASE_DSN`、`AGENT_RUNNER_URL`（合法 URL）、`AGENT_RUNNER_TOKEN`（≥32 字符）、`AGENT_BRIDGE_HOST`、`AGENT_BRIDGE_LISTEN_ADDR`（生产必填固定 `host:port` 且禁 `:0`）。生产强制使用独立 `agent-runner`，不回退本地内嵌 Node；`DATA_ENCRYPT_KEY` 用于存储/渠道/支付凭据加密，轮换后旧密文不可解，需重新录入凭据。
- `STORAGE_DRIVER` / `DATABASE_DSN`：仅支持 `postgres`（默认 `postgres`，传 `sqlite` 等不支持驱动直接报错拒绝）。
- `REDIS_ADDR` 等 Redis 配置：必需；`TRUSTED_PROXIES`：可信反向代理，默认不信任转发头；`CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS`：普通上游/对象存储私网出站白名单 `host[:port]`；`MCP_ALLOWED_PRIVATE_HOSTS`：MCP 专用私网白名单（独立）；`PAYMENT_PLUGIN_DEV_BUILD`：仅本地显式开启支付插件运行时构建（生产禁止）。
- 端口与探针：Docker/Compose/Render/发布包 `PORT=3000`，本地默认 `8080`；`/readyz` 为就绪探针，`/metrics` 生产需 Bearer Token。
- 插件与媒体：`DATA_DIR`、`CANVAS_OFFICIAL_PLUGIN_DIR`、`PAYMENT_PLUGIN_PACKAGES_DIR`、`PLUGIN_RUNTIME_DATA_DIR`、`CANVAS_VIDEO_FFMPEG_PATH`。
- 本地桥接（`mfn-bridge`）：`CANVAS_BRIDGE_VERSION`（默认 `0.1.0`）、`CANVAS_BRIDGE_DOWNLOAD_BASE_URL`（可选，`http://` 或 `https://`）、`CANVAS_BRIDGE_SIGNED`（默认 `false`）。
- 已移除：`JWT_EXPIRE_HOURS`、`PROMPT_DATA_DIR`、`CANVAS_PUBLIC_BASE_URL`、`CANVAS_ALLOW_PRIVATE_UPSTREAMS`、`CANVAS_MCP_ALLOWED_PRIVATE_HOSTS`。

## 目录结构

```text
.
├── cmd/
│   ├── server/                # 主服务入口（config.Load + bootstrap.Run）
│   ├── migrate/               # 版本化迁移入口（up/down/status）
│   ├── gen-agent-tool-schemas/# 根据 toolcatalog/specs/*.json 生成前端工具 Schema
│   ├── payment-alipay/        # 支付宝支付 RPC 插件可执行体
│   └── payment-wechat/        # 微信支付 RPC 插件可执行体
├── internal/
│   ├── modules/           # 业务模块（17）：settings/knowledge/poselibrary/logs/users/auth/storage/billing/channels/payment/generation/canvas/workflows/bridge/agent/analytics/admin
│   ├── platform/          # config/database/httpx/kernel/observability/outbound/redis/secret/audit/storage
│   ├── shared/            # assets/protocol/pluginruntime/billingrules/pricing/workspace/userprincipal 等纯共享包
│   ├── transport/         # middleware 与 router（仅装配与 DTO 适配）
│   ├── bootstrap/         # 依赖装配、生命周期、worker、优雅关闭
│   ├── archtest/          # 架构约束测试（DAG/边界/无包级可变缓存等）
│   └── webdist/           # 托管 Vite 静态产物与 SPA 回退
├── web/                   # Vite + React Router 前端（app / features / shared）
├── mfn-bridge/            # 跨平台零 CGO 本地连接核心（短命令 mfn：守护进程 / CLI / stdio MCP / Skill 武装器 / comfy-worker）
├── mfn-bridge-desktop/    # Tauri 2 极薄桌面控制壳（五视图控制台、托盘驻留、越界确认弹窗）
├── agent-runner/          # 独立 Agent Node 运行时镜像/服务（生产必选，与主镜像分离）
├── agent-runtime/pi/      # Pi SDK 运行时与依赖（本地内嵌或独立 runner 使用）
├── plugin-packages/       # 官方协议/支付插件包（.yingce-plugin）
├── payment-plugins/       # 支付 RPC 插件实现
├── payment-sdk/           # 支付插件 RPC 协议类型
├── scripts/               # build-release.sh、run-e2e.sh、插件包锁校验等
├── docs/                  # 项目文档与 ADR
├── Dockerfile             # 多阶段构建（bun + golang:1.26 + debian-slim 非 root 运行，运行阶段含 FFmpeg）
├── docker-compose.yml     # 生产编排（Postgres/Redis/agent-runner/migrate/app）
├── docker-compose.local.yml
├── agent-runner/Dockerfile # 独立 Node 22 + Pi 运行时镜像
├── render.yaml            # Render Blueprint（Web + 私有 agent-runner + Redis + Postgres + 持久盘 + 预部署迁移）
├── docker-entrypoint.sh   # 默认先 migrate up 再启动 server
├── .env.example
└── data/                  # 本地默认数据目录（运行时不入库）
```

- 后端模块依赖 DAG、公开 service 清单与边界速查见 [AGENTS.md](AGENTS.md) 与 [ADR 0001](docs/adr/0001-modular-monolith-dag.md)。
- 前端类型归属：`web/src/types/` 游离目录已移除，类型统一放在 `web/src/shared/types/` 或对应 feature 的类型目录。

## 文档

- [文档索引](docs/index.md)
- [快速开始（部署）](docs/overview/quick-start.md)
- [Docker 部署](docs/overview/docker.md)
- [功能介绍](docs/overview/features.md)
- [本地开发与重置流程](docs/backend/local-development.md)
- [接口响应约定](docs/backend/api-response.md)
- [数据库说明](docs/backend/backend-database.md)
- [认证与短信模块](docs/backend/auth-module.md)
- [系统配置数据结构](docs/backend/system-settings.md)
- [画布数据结构](docs/backend/canvas-data-structure.md)
- 架构决策记录：[0001 模块化单体 DAG](docs/adr/0001-modular-monolith-dag.md)、[0002 认证双轨](docs/adr/0002-auth-cookie-bearer.md)、[0003 版本化迁移](docs/adr/0003-versioned-migrations.md)、[0004 存储一致性](docs/adr/0004-storage-consistency.md)、[0005 运行时生命周期与可观测性](docs/adr/0005-runtime-lifecycle-observability.md)、[0006 工作流任务两阶段提交](docs/adr/0006-workflow-task-two-phase-commit.md)、[0007 任务交付与计费待核对](docs/adr/0007-task-delivery-billing-reconciliation.md)、[0008 前端本地优先同步](docs/adr/0008-frontend-local-first-sync.md)、[0009 通用画布 Agent 执行边界](docs/adr/0009-agent-execution.md)、[0010 Agent 记忆架构](docs/adr/0010-agent-memory-architecture.md)
- 本地连接（`mfn-bridge`）：[mfn-bridge/README.md](mfn-bridge/README.md)
- 模块开发手册：[internal/modules/agent/README.md](internal/modules/agent/README.md)
- Agent Go+Pi 运行架构：[docs/backend/agent-runtime.md](docs/backend/agent-runtime.md)
