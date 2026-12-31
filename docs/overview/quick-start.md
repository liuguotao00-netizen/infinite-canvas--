---
title: 快速开始
description: 用最少步骤把没烦恼创作跑起来
---

# 快速开始

推荐使用 Docker Compose 一键启动；需要改代码时使用本地开发方式。

## Docker 启动

需要 Docker 与 Docker Compose。

```bash
git clone <你的仓库地址>
cd mfncanvas
cp .env.example .env

# 生成并填写生产必填项（APP_ENV=production 缺失/弱值会拒绝启动）
openssl rand -base64 48   # JWT_SECRET（≥32 字符）
openssl rand -base64 32   # DATA_ENCRYPT_KEY（≥16 字符）
openssl rand -base64 24   # ADMIN_PASSWORD（≥12 位且不能是 mfncanvas）
openssl rand -hex 24      # METRICS_TOKEN（≥16 位）
openssl rand -hex 24      # AGENT_RUNNER_TOKEN（≥32 位，主服务与 agent-runner 共用）
# 并在 .env 设置 PUBLIC_BASE_URL=http://localhost:3000（线上改为 https://你的域名）
# AGENT_RUNNER_URL/AGENT_BRIDGE_HOST 由 Compose 覆盖为 http://agent-runner:8081 / app，无需手动填写

docker compose up -d --build
```

Compose 会依次启动 PostgreSQL、Redis、独立 `agent-runner`（Agent Node/Pi 运行时，主镜像不含 Node 但内置 FFmpeg）、一次性迁移服务 `migrate`（PostgreSQL session 锁保护并发迁移）、迁移成功后启动应用容器；容器内固定 `PORT=3000`，宿主机默认映射 `3000`（可用 `APP_PORT` 覆盖）。`ADMIN_PHONE` 可选，留空表示不绑定。生产强制使用独立 `agent-runner`，不会回退本地内嵌 Node。

启动后访问：

```text
http://localhost:3000
```

默认管理员账号：

```text
用户名：admin（对应 .env 的 ADMIN_USERNAME）
密码：.env 中的 ADMIN_PASSWORD（必须自行设置，无默认弱密码）
```

探针与指标：`/healthz`（存活）、`/readyz`（数据库/Redis/迁移版本/worker 就绪，未就绪 503）；生产 `/metrics` 需 `Authorization: Bearer <METRICS_TOKEN>`，否则 401。

首次登录后建议尽快在管理后台修改管理员密码。

## 本地构建镜像启动

如需基于当前源码本地构建镜像（独立项目名与本地镜像标签）：

```bash
cp .env.example .env   # 同样填写 JWT_SECRET / DATA_ENCRYPT_KEY / PUBLIC_BASE_URL / ADMIN_PASSWORD / METRICS_TOKEN / AGENT_RUNNER_TOKEN
docker compose -f docker-compose.local.yml up -d --build
```

## 本地开发启动

需要 Go 1.26+、Node.js >=22.19.0（本地内嵌 Agent 运行时；生产使用独立 `agent-runner` 镜像/服务）、Bun 1.3+、PostgreSQL（16+）与可访问的 Redis。

```bash
cp .env.example .env
# 本地使用内嵌 Agent 运行时前先安装 Pi 依赖：cd agent-runtime/pi && npm ci --ignore-scripts && cd ../..
go run ./cmd/migrate up                  # 必需：空库先执行版本化迁移
go run ./cmd/server                      # 后端默认 http://127.0.0.1:8080（开发默认管理员密码 mfncanvas 仅本地并告警）

cd web && bun install && bun run dev     # 前端 http://localhost:3000，代理 /api 到 8080
```

生产模式（`APP_ENV=production` 或 `RENDER=true`）强制要求 `ADMIN_PASSWORD`（≥12 位且非 `mfncanvas`）、`JWT_SECRET`（≥32）、`DATA_ENCRYPT_KEY`（≥16 字符）、`PUBLIC_BASE_URL`、`METRICS_TOKEN`（≥16）、`DATABASE_DSN`、`AGENT_RUNNER_URL`、`AGENT_RUNNER_TOKEN`（≥32）与 `AGENT_BRIDGE_HOST`，固定使用独立 `agent-runner` 且不回退本地内嵌 Node。本地迁移 `go run ./cmd/migrate down -target=0 --allow-destructive` 需显式确认（默认拒绝清空）。完整环境变量、迁移锁、数据库模式与五步重置流程见 [本地开发](../backend/local-development.md)。

## 首次使用建议

- 进入管理后台「模型与渠道」配置渠道、模型协议/能力合同/价档并启用；前台只展示已发布启用的模型。
- 如需云存储，在管理后台配置对象存储并完成连接测试；未配置时使用服务器本地存储。
- 如需开放注册或开启短信登录，在「基础设置 / 短信设置」中配置（短信仅启用一家厂商，Redis 必需）。
- 如需维护系统提示词，可进入管理后台 `/admin/prompts` 进行增删改查与分类管理。
- 需要本机连接（桌面客户端 / `mfn` CLI / stdio MCP / 终端 Agent Skill）时，先在管理后台 `/admin/features` 开启「本地连接」，再访问 `/bridge` 或参阅 [mfn-bridge/README.md](../../mfn-bridge/README.md)。

## 说明

- 站点登录态仅由 HttpOnly Cookie（`mfncanvas_access` / `mfncanvas_refresh`）承载，前端不保存 token；写请求做 CSRF 同源校验（缺失/跨源 Origin 返回 403 `csrf_failed` 并中止处理）。
- 画布、素材、生成记录按账号隔离：未登录使用游客本地 scope，登录后同步到账号/云端；本地优先保存并显示 pending 待同步项，云端失败不回滚本地；渠道凭据不写入浏览器存储，系统渠道配置仅在服务端加密保存。
- AI 创作须登录，统一使用系统渠道（`channelId`+`model` 或 `logicalModelId`）；本地/自定义渠道及前端直连凭据已下线。
- 支付配置统一使用 `siteOrigin`；关单后收到支付会在管理端「支付异常」中人工处理（不自动原路退款）。
- 数据库仅支持 PostgreSQL（`STORAGE_DRIVER=postgres`，底层保留极薄 `Dialect` 接口），无外键约束；未发布前直接修改 `migrations/postgres/00001_init.sql` 基线，正式发布后只追加新版本。不兼容旧库/旧浏览器缓存，升级或重置请按五步流程重建。
