---
title: 本地开发
description: 前后端分开启动、环境变量、数据库迁移锁、开发环境重置与验证命令
---

# 本地开发

需要修改代码时建议前后端分开启动：Go 后端提供 `/api` 与探针，Vite 开发服务器提供前端并代理 `/api`。

## 1. 环境要求

- Go **1.26+**（与根 `go.mod` 的 `go 1.26.0` 一致）
- Node.js **>=22.19.0**（本地内嵌 Agent Go+Pi 运行时；生产使用独立 `agent-runner` 镜像/服务，主服务镜像不含 Node）
- Bun 1.3+（前端唯一包管理器，锁文件 `web/bun.lock`）
- Redis（**必需依赖**：验证码、短信频控、会话吊销、画布实时与限流）
- 数据库：**PostgreSQL**（16+，唯一受支持数据库；底层保留极薄 `Dialect` 方言接口，不支持 SQLite / MySQL）
- 可选：Docker（用于 Compose/PostgreSQL/Redis/真实后端 E2E）；Playwright 浏览器（运行 E2E）
- 真实 FFmpeg 集成可执行 `go test -count=1 ./internal/modules/canvas ./internal/bootstrap -run 'TestRealFFmpeg|TestCanvasVideoAnalysisIndependentHTTPRealFFmpeg'`（未安装 ffmpeg 时用例会跳过；CI 后端 job 会安装后执行）

## 2. 准备环境变量

```bash
cp .env.example .env
```

按需修改 `.env`，开发环境常用项（完整模板见 `.env.example`）：

| 变量 | 开发默认/说明 |
| --- | --- |
| `APP_ENV` | `development`；设为 `production`（或 `RENDER=true`）会强制校验密钥与 `PUBLIC_BASE_URL`、`ADMIN_PASSWORD`、`METRICS_TOKEN` |
| `PORT` | 后端监听端口，默认 `8080`（Docker/Compose/Render/发布包固定 `3000`） |
| `ADMIN_USERNAME` | 默认 `admin`；首次启动空库时用于创建默认管理员 |
| `ADMIN_PASSWORD` | 生产必填：不少于 12 位且不能是 `mfncanvas`；开发留空时回落为 `mfncanvas` 并打印警告（仅本地） |
| `ADMIN_PHONE` | 可选，管理员绑定手机号；无默认值，留空表示不绑定 |
| `JWT_SECRET` | 生产必填且 ≥32 字符且非默认值；开发留空时进程生成一次性临时密钥并告警（重启后旧会话失效） |
| `DATA_ENCRYPT_KEY` | 凭据加密密钥，与 `JWT_SECRET` 相互独立；生产必填且 **≥16 字符**；开发留空临时生成（重启后旧凭据无法解密），本地建议固定填写 |
| `PUBLIC_BASE_URL` | 生产必填（合法 URL，无 userinfo/fragment）；开发可留空（按请求同源），用于 CSRF/Cookie Secure/资源签名 |
| `METRICS_TOKEN` | 保护 `/metrics` 的 Bearer Token；生产必填且 ≥16 字符（常量时间比较，未携带返回 401）；开发留空不鉴权 |
| `REDIS_ADDR` / `REDIS_TLS` | 默认 `127.0.0.1:6379`、`REDIS_TLS=false`；`REDIS_PASSWORD`/`REDIS_DB`/`REDIS_PREFIX` 按需设置；生产 Compose/Render 强制 Redis `noeviction` 禁止驱逐状态键，云托管 TLS Redis 设 `REDIS_TLS=true` |
| `STORAGE_DRIVER` | 默认且仅支持 `postgres`（传 `sqlite` 等不支持的驱动会直接报错拒绝） |
| `DATABASE_DSN` | 生产必填；开发默认 `postgres://postgres:postgres@127.0.0.1:5432/infinite_canvas?sslmode=disable` 并告警 |
| `DB_MAX_OPEN_CONNS` / `DB_MAX_IDLE_CONNS` / `DB_CONN_MAX_LIFETIME` / `DB_CONN_MAX_IDLE_TIME` | PostgreSQL 连接池保护（后端直接运行默认 `50` / `20` / `30m` / `10m`；Docker Compose 生产编排默认收敛为 `20` / `10` 适配多实例部署，Render 为 `15` / `10`） |
| `DB_STATEMENT_TIMEOUT_MS` / `DB_LOCK_TIMEOUT_MS` / `DB_IDLE_IN_TX_TIMEOUT_MS` | PostgreSQL 会话级 SQL/锁/空闲事务超时保护（默认 `15000` / `5000` / `30000` ms） |
| `DATA_DIR` | 本地数据根目录，默认 `data`（上传分片、临时文件、插件运行时） |
| `TRUSTED_PROXIES` | 可选，可信反向代理 IP/CIDR；为空时不信任 `X-Forwarded-For` |
| `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` | 可选，普通/对象存储出站私网/回环白名单，格式 `host[:port]`、逗号分隔 |
| `MCP_ALLOWED_PRIVATE_HOSTS` | 可选，**MCP 专用**私网/回环白名单（`host[:port]` 逗号分隔），与普通上游白名单互不影响 |
| `PAYMENT_PLUGIN_DEV_BUILD` | 默认 `false`；仅本地显式开启允许支付插件缺失二进制时运行时执行 `go build`，生产始终禁止 |
| `ENABLE_PROVIDER_PLUGINS` | 可选，启用 provider 插件 enrichment（默认 false） |
| `CANVAS_OFFICIAL_PLUGIN_DIR` / `PAYMENT_PLUGIN_PACKAGES_DIR` | 默认自动查找仓库根 `plugin-packages/` |
| `PLUGIN_RUNTIME_DATA_DIR` | 可选，插件运行时数据目录（默认 `$DATA_DIR/plugin-runtime`） |
| `CANVAS_VIDEO_FFMPEG_PATH` / `FFMPEG_PATH` / `FFPROBE_PATH` | 可选，视频分析与媒体探测使用的 ffmpeg / ffprobe 路径；配置时均必须为绝对且可执行路径（启动校验失败拒绝启动）；主镜像默认 `CANVAS_VIDEO_FFMPEG_PATH=/usr/bin/ffmpeg`，本地未配置时视频分析尝试使用缓存/下载精简 FFmpeg，不可用时启动准备任务告警并返回 `canvas_video_no_decoder` |
| `WEB_DIST_DIR` | 后端托管的前端构建产物目录；仅当目录内存在 `index.html` 时生效，默认自动探测 `web/dist` |
| `LOG_LEVEL` / `LOG_FORMAT` | `debug|info|warn|error`、`json|text`；日志对错误文本做 URL userinfo/令牌脱敏 |
| `SHUTDOWN_TIMEOUT_SECONDS` | 优雅关停分段独立预算基准（默认 **35 秒**，匹配容器 `stop_grace_period: 45s`：立即摘流 `/readyz` 并关闭独立 `sseShutdownCh` 通知活跃 SSE 长流体面退出〔严禁设置 `http.Server.BaseContext`，保障在途写请求完成〕，随后按 14s HTTP / 9s Agent / 12s Worker 分段排空退出） |
| `GIN_MODE` | 未配置时默认 `release`；本地调试可设 `debug` |
| `AGENT_RUNNER_URL` / `AGENT_RUNNER_TOKEN` / `AGENT_BRIDGE_HOST` | 生产必填（`APP_ENV=production`/`RENDER=true`）：独立 agent-runner URL、≥32 位共享 token、Bridge 回调主机名；开发留空 `AGENT_RUNNER_URL` 回退本地内嵌 Node 子进程 |
| `AGENT_BRIDGE_LISTEN_ADDR` | 进程级单一固定共享 Bridge 监听地址：**生产必填且禁止 `:0`**（Compose/Render 固定为 `0.0.0.0:18081`），本地开发默认 `127.0.0.1:0` 全进程复用 |
| `AGENT_NODE_BIN` / `AGENT_RUNTIME_DIR` | Node 可执行文件与 Pi 运行时入口（默认 `node` / `agent-runtime/pi/agent-runtime.mjs`） |
| `AGENT_MAX_PROCESSES` / `AGENT_QUEUE_TIMEOUT_SECONDS` / `AGENT_NODE_MEMORY_MB` | Node 进程并发闸门（默认 8，硬顶 64）、排队超时（默认 60s）、堆内存限制（默认 512MB） |
| `AGENT_RUN_TIMEOUT_SECONDS` / `AGENT_RUN_TEMP_DIR` | 单 Run 超时（默认 1800s）与 0700 隔离临时目录根（退出即清理） |
| `AGENT_INSTANCE_ID` / `AGENT_LEASE_TTL_SECONDS` / `AGENT_LEASE_HEARTBEAT_SECONDS` | 多实例租约所有者（留空自动生成）、租约 TTL（默认 30s）、心跳续租（默认 10s） |
| `AGENT_RECOVERY_INTERVAL_SECONDS` / `AGENT_CLEANUP_INTERVAL_SECONDS` / `AGENT_RUN_RETENTION_DAYS` | 启动/周期恢复扫描（默认 15s）、终态数据清理周期（默认 3600s）与保留天数（默认 30 天） |

- 已删除旧变量（不再读取、不兼容别名）：`PROMPT_DATA_DIR`、`JWT_EXPIRE_HOURS`、`CANVAS_PUBLIC_BASE_URL`、`CANVAS_ALLOW_PRIVATE_UPSTREAMS`、`CANVAS_MCP_ALLOWED_PRIVATE_HOSTS`。
- 生产强校验（`APP_ENV=production` 或 `RENDER=true`）缺失/弱值会拒绝启动且错误信息不打印密钥值：`ADMIN_PASSWORD`（≥12 且非 `mfncanvas`）、`JWT_SECRET`（≥32 且非默认）、`DATA_ENCRYPT_KEY`（**≥16 字符**）、`PUBLIC_BASE_URL`（完整 URL）、`METRICS_TOKEN`（≥16）、`DATABASE_DSN`、`AGENT_RUNNER_URL`（合法 URL）、`AGENT_RUNNER_TOKEN`（≥32）、`AGENT_BRIDGE_HOST`、`AGENT_BRIDGE_LISTEN_ADDR`（必填固定 `host:port` 且禁 `:0`）。生产配置固定走独立 runner，不回退本地内嵌 Node。
- 本地初始化 PostgreSQL 与内嵌 Pi 依赖示例：

```bash
# 1. 安装本地内嵌 Agent 运行时依赖（如使用独立 agent-runner 则无需在宿主机安装）
(cd agent-runtime/pi && npm ci --ignore-scripts)

# 2. 对 PostgreSQL 执行版本化迁移（默认使用 .env 中的 DATABASE_DSN）
STORAGE_DRIVER=postgres DATABASE_DSN="postgres://postgres:postgres@127.0.0.1:5432/infinite_canvas?sslmode=disable" go run ./cmd/migrate up
```

> PostgreSQL 目标库不存在时会尝试自动创建，账号需具备 `CREATEDB` 权限；若数据库由 DBA 预先创建，可直接使用现有空库。

## 3. 执行数据库迁移

启动服务不会自动建表；bootstrap 只做只读版本校验，发现迁移版本与代码不一致（落后或领先）会拒绝启动并提示先执行迁移/回退代码。

```bash
go run ./cmd/migrate up
go run ./cmd/migrate status   # 期望 current=1 latest=1
```

其他命令：

```bash
go run ./cmd/migrate down                  # 回滚最近 1 个版本（首版会触发破坏性保护）
go run ./cmd/migrate down -target=0 --allow-destructive   # 清空全部表（显式确认）
```

- **迁移锁与超时保护**：PostgreSQL 使用 goose session 级 advisory lock（`lock.NewPostgresSessionLocker()`），并在迁移锁持有期间自动执行 `SET statement_timeout = 0`（解锁前 `RESET`），避免大表 DDL 受 15s 会话超时中断。多进程/多实例同时迁移会串行执行，不会重复建表。
- **破坏性回滚保护**：首版 `down` 与 `down -target=0` 默认拒绝，需显式 `--allow-destructive` 或 `MIGRATE_ALLOW_DESTRUCTIVE=1`。
- **`00001_init.sql` 是未发布前可改的新基线**：当前项目尚未发布，schema 变更直接同步对应模块的 `model/` 结构体与原生 PostgreSQL SQL 基线 `internal/platform/database/migrations/postgres/00001_init.sql`（已删除旧 `00001_init.go` 与 `initschema/`）。启动与迁移预检（`preflightFingerprint`）只读校验 `goose_db_version` 最新版本与 `schema_meta.baseline_sha256`（对嵌入 `00001_init.sql` 的 SHA-256 指纹）；旧库（含旧同号 v1 或指纹不一致）拒绝原地升级或回滚，请保留原库，另配空库初始化。
- 迁移机制、最终 schema、无 FK 约定与 **114 表 / 403 索引**归属清单见 [数据库说明](backend-database.md)。

## 4. 启动后端

在仓库根目录执行：

```bash
go run ./cmd/server
```

后端读取根目录 `.env` 并默认监听 `http://127.0.0.1:8080`：

- 存活探针：`GET http://127.0.0.1:8080/healthz`（仅进程存活）
- 就绪探针：`GET http://127.0.0.1:8080/readyz`（检查主站核心依赖 database/redis/migrations/storage/workers 与关停状态，未就绪返回 503；**已解耦独立 `agent_runner`**，runner 探活改由后台每 15s 更新 `mfncanvas_agent_runner_up`）
- 指标：`GET http://127.0.0.1:8080/metrics`（配置 `METRICS_TOKEN` 后需带 `Authorization: Bearer <token>`，否则 401；共注册 50 个 Prometheus 业务指标，含 `mfncanvas_http_rate_limited_total`、`mfncanvas_payment_anomalies_open`、`mfncanvas_billing_orders_uncertain`、`mfncanvas_ws_active_connections`、`mfncanvas_agent_runner_up`、`mfncanvas_storage_capacity_exceeded`、`mfncanvas_channel_circuit_trips_total`、`mfncanvas_channel_key_events_total`、`mfncanvas_channel_monitor_runs_total`、`mfncanvas_generation_moderation_total` 等）

首次启动且数据库中不存在管理员时，按 `ADMIN_USERNAME` / `ADMIN_PASSWORD` / 可选 `ADMIN_PHONE` 创建默认管理员；已存在则忽略，不覆盖密码。

## 5. 启动前端

```bash
cd web
bun install
bun run dev
```

前端默认访问 `http://localhost:3000`，Vite 开发代理把 `/api` 转发到 `http://127.0.0.1:8080`。后端端口不同时启动前设置 `API_BASE_URL`（如 `API_BASE_URL=http://127.0.0.1:8081 bun run dev`）。

## 6. 重置开发数据库与浏览器持久化

本项目采用硬切策略：不兼容旧库、旧字段、旧浏览器缓存与旧 token。切换分支或修改 00001 基线后按以下五步重建：

1. 停止后端、前端与测试进程（以及 `docker compose` 的 app/migrate 容器）。
2. 重置 PostgreSQL 数据库：断开连接后执行 `DROP DATABASE infinite_canvas; CREATE DATABASE infinite_canvas;`，或新建空库并更新 `DATABASE_DSN`。
3. 清空浏览器站点数据：DevTools → Application → Clear site data（勾选 IndexedDB、Local Storage、Session Storage、Cookies、Cache Storage），刷新页面。旧 token/旧画布缓存不再使用。
4. 重新执行迁移：`go run ./cmd/migrate up`，确认 `status` 为 `current=1 latest=1`。
5. 重新启动前后端并登录，验证 Cookie 会话（`mfncanvas_access`/`mfncanvas_refresh`）、`/api/auth/me`、画布/上传/生成/管理端回归；任务/草稿/隐藏与账单核查可按下文第 7 节的自测步骤检查。

## 7. 常用验证命令

后端（仓库根目录，需要可用的 PostgreSQL 实例并通过 `TEST_DATABASE_DSN` 传入，支持 TCP 或 Unix Domain Socket）：

```bash
export TEST_DATABASE_DSN="postgres://postgres:postgres@127.0.0.1:5432/infinite_canvas_test?sslmode=disable"
gofmt -l cmd internal payment-plugins payment-sdk
go build ./...
go vet ./...
go test -count=1 ./internal/archtest
go test -count=1 ./...
go test -race -count=1 ./internal/bootstrap ./internal/modules/agent/... ./internal/modules/generation/... ./internal/modules/billing/... ./internal/modules/workflows/...
```

- `internal/archtest` 同时运行 17 模块 `model/`/`dto/` 边界（`TestNoCrossModuleModelImport`、`TestNoGormTagInDTO`）、事务参数与上下文纪律（`TestNoDiscardedTxParam` 含 `bootstrap`/`platform`、`TestRepositoryRequiresContext`、`TestNoDirectGormQueriesInApplication` 全 17 模块）、未托管裸协程门禁（`TestNoUnmanagedGoroutines`）、双向跨端契约（`TestCrossEndStrictContracts`）、schema ownership（**114 表**双向对齐与无 FK）、真实 PostgreSQL **114 表 / 403 索引**物理 schema 校验（`TestPhysicalSchemaPostgres`）、架构规则与契约测试。
- 零基线与路由快照治理：前后端架构门禁均为零容忍模式（已彻底删除旧 `baseline.txt` 与 `check-boundaries.baseline.json` 豁免脚手架）；路由快照本地变更需 `UPDATE_ROUTES_GOLDEN=1 ROUTES_GOLDEN_CONFIRM=1`，CI 环境禁止设置更新变量并在 diff 中拒绝快照漂移。

前端（`web/` 目录）：

```bash
bun run typecheck
bun run test:run
bun run test:boundaries
bun run check:boundaries
bun run build
```

真实后端 E2E（需本机 PostgreSQL、Redis、Playwright Chromium 与已构建的 `web/dist`；`scripts/run-e2e.sh` 会使用隔离 PostgreSQL 库执行 `migrate up`、以 `APP_ENV=development` 启动真实后端并托管 SPA）：

```bash
# 首次：cd web && bun x playwright install chromium
E2E_DATABASE_DSN="postgres://postgres:postgres@127.0.0.1:5432/infinite_canvas_e2e?sslmode=disable" bash scripts/run-e2e.sh
E2E_BUILD_WEB=1 E2E_DATABASE_DSN="..." bash scripts/run-e2e.sh
# 指定测试凭据（脚本默认显式传强测试密码，不走生产默认值）：
E2E_USER=admin E2E_PASS=... E2E_DATABASE_DSN="..." bash scripts/run-e2e.sh
```

独立部署包构建（输出 `release/` 与 `mfncanvas-release-<os>-<arch>.tar.gz`，含独立 `agent-runner/` 运行时与 `start-agent-runner.sh`；目标机运行 runner 需要 Node.js >= 22.19.0 与 npm，主服务二进制不需要 Node/Bun）：

```bash
bash scripts/build-release.sh
```

认证链路冒烟（后端已启动且 Redis 可用）：

```bash
BASE_URL=http://127.0.0.1:8080 SMOKE_USER=admin SMOKE_PASS=... bash scripts/auth-smoke.sh
```

mfn-bridge 独立 Go 核心与 Tauri 2 桌面端：

```bash
cd mfn-bridge && go vet ./... && go test -race -count=1 ./...
cd ../mfn-bridge-desktop && bun install && bun run build && cd src-tauri && cargo check
```

插件包归档锁校验：

```bash
python3 scripts/verify-plugin-packages-lock.py
```

### 后台 worker 与任务/草稿/账务核查自测

- `bootstrap` 通过 `Lifecycle` 托管全部后台 worker（全部接收 `context.Context`，关停按分段独立预算中止不写业务 `cancelled`）。核心后台 worker 包括：
  - 任务与计费：`task-worker`（含同步无感自动切线与分布式 `401/403/404/429` 熔断；旧 `route-switch-expiry` 已彻底移除）、`provider-cancellation`、`workflow-prepared-recovery`（预建计划提交补偿）、`workflow-result-convergence`（每 5 秒后台收敛已提交的 RunningHub/ComfyUI 工作流任务）、`billing-reconcile`（收敛终态任务未结账单以及 Agent 同步流式直连超时的 `agent_direct_text` 订单）、`billing-auto-refund`（默认关闭）、`task-content-cleanup`（每 1 分钟清理到期草稿正文与可回收隐藏任务正文）；
  - 画布与存储/通信：`canvas-project-cleanup`（画布删除已硬切为立即物理硬删，本调度器仅保留清理历史遗留软删行与过期归档素材）、`resource-offload`（按 `origin_instance_id` 仅认领本实例落盘任务）、`resource-deletion`、`upload-cleanup`、`storage-capacity`（只读局部更新观测列与超限指标，绝不禁用生产 S3）、`api-log-cleanup`、`sms`、`payment`、`comfy-bridge`；
  - 多实例集群同步与观测：`plugin-cluster-sync`（Redis 广播插件热同步）、`storage-cache-invalidation`、`channel-catalog-pubsub`、`agent-runner-health`（每 15s 探活独立 runner 更新 `mfncanvas_agent_runner_up`）、`agent-cancel-listener`（跨实例远程取消 Run）、`business-metrics`（周期采集 `uncertain` 账单与 `open` 支付异常指标）；
  - Agent（装配 Agent 时注册）：`agent-event-pubsub`（单连接复用精确订阅 Delta 与检查点唤醒）、`agent-recovery`、`agent-cleanup`。
  - **10 个周期 Worker PG 咨询锁互斥**：`channel-monitor`、`billing-reconcile`、`task-content-cleanup`、`api-log-cleanup`、`client-diagnostic-cleanup`、`payment`、`resource-deletion`、`storage-capacity`、`upload-cleanup`、`workflow-prepared-recovery` 统一经 `database.TryWithAdvisoryLock` 在 PG 独占连接上使用会话级非阻塞咨询锁互斥防多实例重复扫。
- 本地手动自测任务/草稿/隐藏语义：
  1. `POST /api/v1/tasks` 不传 `idempotencyKey` → 400；同一 `idempotencyKey` 重试同参数请求应返回同一任务，不同参数返回 409 `idempotency_key_conflict`；关闭 `features.creditsEnabled` 后重复上述请求仍防重，且新任务不产生账单/预扣。
  2. `DELETE /api/v1/tasks/:id` 只把任务从历史隐藏（重复删除幂等、不取消、不退款）；`GET /api/v1/tasks`、详情/批量/文本流不再返回该任务；需要停止运行请另调 `POST /api/v1/tasks/:id/cancel`。
  3. 工作流草稿：`POST /api/v1/workflows/agent-draft` 必填 `idempotencyKey`，处理中返回 `status=processing`；随后用 `GET /api/v1/workflows/agent-drafts` 与 `GET /api/v1/workflows/agent-drafts/:id` 取回，成功完成后 24 小时内可读、读取不续期，过期返回 400「草稿已过期」，非本人 404；草稿不出现在任务列表/历史/素材库。
  4. 管理端账单核查：`GET /api/admin/billing-orders` 查看 `reviewVersion`/`allowedActions`；`POST /api/admin/billing-orders/:id/reconcile` 对活动任务只核查不改账；`POST /api/admin/billing-orders/batch-review` 支持 1–100 条 `reconcile/settle/refund` 并逐项返回 `outcome`；旧通用单条/批量核对入口不再存在。`restore-refunded` 以 `action=charge|waive` 显式选择补扣或免除，晚到成功不自动补扣。
- 全部数据库与集成测试均在真实 PostgreSQL（`TEST_DATABASE_DSN`）隔离 schema 下运行；未设置 `TEST_DATABASE_DSN` 时数据库测试会明确提示或跳过。

## 8. 排查提示

- 启动报 `配置校验失败`：按错误提示补齐 `ADMIN_PASSWORD`（生产 ≥12 且非 `mfncanvas`）、`JWT_SECRET`（生产 ≥32 字符）、`DATA_ENCRYPT_KEY`（生产 **≥16 字符**）、`PUBLIC_BASE_URL`、`METRICS_TOKEN`（生产 ≥16 字符）、`DATABASE_DSN`、`AGENT_RUNNER_URL`/`AGENT_RUNNER_TOKEN`（生产 ≥32 字符）/`AGENT_BRIDGE_HOST`/`AGENT_BRIDGE_LISTEN_ADDR`（生产必填且禁 `:0`），并检查 `TRUSTED_PROXIES` 格式；错误信息不会打印密钥值。
- Redis 连接失败：先确认 `REDIS_ADDR` 可达（如 `redis-cli ping`）；本项目不提供内存 Redis 兜底。
- 后端启动后访问 `/readyz` 返回 503：查看返回的 `checks` 字段与日志，定位数据库、Redis、迁移版本或 worker 状态。
- 迁移卡住/串行等待：在 PostgreSQL 检查是否有其他会话持有迁移 advisory lock。
- 前端 `/api` 请求 404/跨域：确认 Vite 代理 `API_BASE_URL` 指向实际后端端口，并检查 `PUBLIC_BASE_URL` 与 CSRF 同源。
- 前端页面打不开（后端直接访问）：先执行 `cd web && bun run build`，或设置正确的 `WEB_DIST_DIR`。
- 文档位置：本仓库文档统一位于根目录 `docs/`（不存在 `docs/content/docs/` 或 Next.js 文档站）。

开发基线：仅在新空库运行 `go run ./cmd/migrate up`，确认 `current=1 latest=1`。禁止对仍在使用的库执行重置步骤；显式破坏性回滚只用于可丢弃的隔离测试库。
