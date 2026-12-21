---
title: 本地开发
description: 前后端分开启动、环境变量、数据库迁移锁、开发环境重置与验证命令
---

# 本地开发

需要修改代码时建议前后端分开启动：Go 后端提供 `/api` 与探针，Vite 开发服务器提供前端并代理 `/api`。

## 1. 环境要求

- Go **1.26+**（与根 `go.mod` 的 `go 1.26.0` 一致）
- Bun 1.3+（前端唯一包管理器，锁文件 `web/bun.lock`）
- Redis（**必需依赖**：验证码、短信频控、会话吊销、画布实时与限流）
- 数据库：**PostgreSQL**（默认）或 **SQLite**；不支持 MySQL
- 可选：Docker（用于 Compose/PostgreSQL/Redis/真实后端 E2E）；Playwright 浏览器（运行 E2E）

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
| `DATA_ENCRYPT_KEY` | 凭据加密密钥，与 `JWT_SECRET` 相互独立；生产必填；开发留空临时生成（重启后旧凭据无法解密），本地建议固定填写 |
| `PUBLIC_BASE_URL` | 生产必填（合法 URL，无 userinfo/fragment）；开发可留空（按请求同源），用于 CSRF/Cookie Secure/资源签名 |
| `METRICS_TOKEN` | 保护 `/metrics` 的 Bearer Token；生产必填且 ≥16 字符（常量时间比较，未携带返回 401）；开发留空不鉴权 |
| `REDIS_ADDR` | 默认 `127.0.0.1:6379`；`REDIS_PASSWORD`/`REDIS_DB`/`REDIS_PREFIX` 按需设置 |
| `STORAGE_DRIVER` | 默认 `postgres`；仅支持 `sqlite`/`postgres` |
| `DATABASE_DSN` | 生产必填；开发默认 `postgres://postgres:postgres@127.0.0.1:5432/infinite_canvas?sslmode=disable` 并告警；SQLite 用 `data/infinite-canvas.db` |
| `DATA_DIR` | 本地数据根目录，默认 `data`（SQLite 派生、上传分片、临时文件、迁移锁 `.migrate.lock`、插件运行时） |
| `TRUSTED_PROXIES` | 可选，可信反向代理 IP/CIDR；为空时不信任 `X-Forwarded-For` |
| `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` | 可选，普通/对象存储出站私网/回环白名单，格式 `host[:port]`、逗号分隔 |
| `MCP_ALLOWED_PRIVATE_HOSTS` | 可选，**MCP 专用**私网/回环白名单（`host[:port]` 逗号分隔），与普通上游白名单互不影响 |
| `PAYMENT_PLUGIN_DEV_BUILD` | 默认 `false`；仅本地显式开启允许支付插件缺失二进制时运行时执行 `go build`，生产始终禁止 |
| `ENABLE_PROVIDER_PLUGINS` | 可选，启用 provider 插件 enrichment（默认 false） |
| `CANVAS_OFFICIAL_PLUGIN_DIR` / `PAYMENT_PLUGIN_PACKAGES_DIR` | 默认自动查找仓库根 `plugin-packages/` |
| `PLUGIN_RUNTIME_DATA_DIR` | 可选，插件运行时数据目录（默认 `$DATA_DIR/plugin-runtime`） |
| `CANVAS_VIDEO_FFMPEG_PATH` | 可选，视频分析使用的 ffmpeg 绝对路径（未配置时自动探测/下载到 `DATA_DIR` 缓存） |
| `WEB_DIST_DIR` | 后端托管的前端构建产物目录；仅当目录内存在 `index.html` 时生效，默认自动探测 `web/dist` |
| `LOG_LEVEL` / `LOG_FORMAT` | `debug|info|warn|error`、`json|text`；日志对错误文本做 URL userinfo/令牌脱敏 |
| `SHUTDOWN_TIMEOUT_SECONDS` | 优雅关停等待 HTTP 与 worker 退出的最长时间（默认 10 秒） |
| `GIN_MODE` | 未配置时默认 `release`；本地调试可设 `debug` |

- 已删除旧变量（不再读取、不兼容别名）：`PROMPT_DATA_DIR`、`JWT_EXPIRE_HOURS`、`CANVAS_PUBLIC_BASE_URL`、`CANVAS_ALLOW_PRIVATE_UPSTREAMS`、`CANVAS_MCP_ALLOWED_PRIVATE_HOSTS`。
- 生产强校验（`APP_ENV=production` 或 `RENDER=true`）缺失/弱值会拒绝启动且错误信息不打印密钥值：`ADMIN_PASSWORD`（≥12 且非 `mfncanvas`）、`JWT_SECRET`（≥32 且非默认）、`DATA_ENCRYPT_KEY`、`PUBLIC_BASE_URL`（完整 URL）、`METRICS_TOKEN`（≥16）、`DATABASE_DSN`。
- SQLite 开发示例：

```bash
STORAGE_DRIVER=sqlite DATABASE_DSN=data/infinite-canvas.db DATA_DIR=data go run ./cmd/migrate up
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

- **迁移锁**：PostgreSQL 使用 goose session 级 advisory lock；SQLite 使用 `DATA_DIR/.migrate.lock` 文件锁（`gofrs/flock`）。多进程/多实例同时迁移会串行执行，不会重复建表。
- **破坏性回滚保护**：首版 `down` 与 `down -target=0` 默认拒绝，需显式 `--allow-destructive` 或 `MIGRATE_ALLOW_DESTRUCTIVE=1`。
- **00001 是未发布前可改的新基线**：当前项目尚未发布，schema 变更直接修改 `internal/platform/database/migrations/00001_init.go` 与 `initschema/`（不写旧数据迁移/兼容，不追加 00002 修旧库）；正式发布冻结后只能追加新版本。
- 迁移机制、最终 schema、无 FK 约定与表清单见 [数据库说明](backend-database.md)。

## 4. 启动后端

在仓库根目录执行：

```bash
go run ./cmd/server
```

后端读取根目录 `.env` 并默认监听 `http://127.0.0.1:8080`：

- 存活探针：`GET http://127.0.0.1:8080/healthz`（仅进程存活）
- 就绪探针：`GET http://127.0.0.1:8080/readyz`（检查数据库、Redis、迁移版本、worker 与关停状态，未就绪返回 503）
- 指标：`GET http://127.0.0.1:8080/metrics`（配置 `METRICS_TOKEN` 后需带 `Authorization: Bearer <token>`，否则 401）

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
2. 重置数据库：
   - SQLite：删除 `DATA_DIR` 下的数据库及 WAL/SHM（如 `data/infinite-canvas.db`、`data/infinite-canvas.db-wal`、`data/infinite-canvas.db-shm`），可同时删除 `.migrate.lock`。
   - PostgreSQL：断开连接后执行 `DROP DATABASE infinite_canvas; CREATE DATABASE infinite_canvas;`，或新建空库并更新 `DATABASE_DSN`。
3. 清空浏览器站点数据：DevTools → Application → Clear site data（勾选 IndexedDB、Local Storage、Session Storage、Cookies、Cache Storage），刷新页面。旧 token/旧画布缓存不再使用。
4. 重新执行迁移：`go run ./cmd/migrate up`，确认 `status` 为 `current=1 latest=1`。
5. 重新启动前后端并登录，验证 Cookie 会话（`mfncanvas_access`/`mfncanvas_refresh`）、`/api/auth/me`、画布/上传/生成/管理端回归；任务/草稿/隐藏与账单核查可按下文第 7 节的自测步骤检查。

## 7. 常用验证命令

后端（仓库根目录）：

```bash
gofmt -l cmd internal payment-plugins payment-sdk
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...          # 全量 race 在 SQLite 迁移密集型测试上耗时很长，通常使用下方 CI 的并发测试组合
go test -count=1 ./internal/archtest
```

- CI 并发 race 组合（见 `.github/workflows/ci.yml`）：`observability/outbound/middleware/payment gateway` 全包；`bootstrap` 的 `TestLifecycle|TestRuntimeIsolation|TestCanvasRealtimeSessionRevalidation`；`logs -run TestCleanupScheduler`；`generation -run TestRuntimeRun`；`channels -run TestCatalogConcurrentInvalidation`；`channels/service -run TestPresetCatalog`；`canvas/canvas handler/canvas service` 限流/慢消费者/租约冲突；`auth/repository -run TestRotateSessionRefreshConcurrentOnlyOneWins`；`settings/application -run TestSettingsConcurrentPartitionSavesDoNotOverwrite`；`billing/service -run TestFinalizeTaskOutcomeConcurrentOnlyOneSettlement|TestReserveBillingIdempotencyConflictThroughPricing`；`storage/service` 配额预留/并发 complete/并发 uploadKey；`generation/application` 失败/取消竞态；`platform/database -run TestConcurrentSQLiteMigrationOnlyRunsOnce`。

- `internal/archtest` 同时运行 schema ownership（列/主键/索引/无 FK）、真实迁移物理 schema（SQLite 始终运行；设置 `TEST_DATABASE_DSN` 后运行 PostgreSQL 隔离 schema 校验）、架构规则与契约测试。
- 架构基线与路由快照只减不增/需显式确认：`UPDATE_ARCH_BASELINE=1` 只允许本地缩减基线（新增违规会被拒绝）；路由快照本地变更需 `UPDATE_ROUTES_GOLDEN=1 ROUTES_GOLDEN_CONFIRM=1`；CI 环境禁止设置这两个更新变量，并在 diff 中检查基线/golden 是否变化。
- PostgreSQL 测试：设置 `TEST_DATABASE_DSN=postgres://postgres:postgres@127.0.0.1:5432/infinite_canvas_test?sslmode=disable` 后运行：

```bash
TEST_DATABASE_DSN=... go test -count=1 ./internal/archtest ./internal/modules/storage/service ./internal/modules/billing/... ./internal/platform/database/...
```

未设置 `TEST_DATABASE_DSN` 时 PostgreSQL 专用测试明确 skip。

前端（`web/` 目录）：

```bash
bun run typecheck
bun run test:run
bun run test:boundaries
bun run check:boundaries
bun run build
```

真实后端 E2E（需本机 Redis、Playwright Chromium 与已构建的 `web/dist`；`scripts/run-e2e.sh` 会准备临时 SQLite、执行 `migrate up`、以 `APP_ENV=development` 启动真实后端并托管 SPA）：

```bash
# 首次：cd web && bun x playwright install chromium
bash scripts/run-e2e.sh          # 默认临时 SQLite，端口 3000
E2E_BUILD_WEB=1 bash scripts/run-e2e.sh
# 指定测试凭据（脚本默认显式传强测试密码，不走生产默认值）：
E2E_USER=admin E2E_PASS=... bash scripts/run-e2e.sh
```

独立部署包构建：

```bash
bash scripts/build-release.sh    # 输出 release/ 与 mfncanvas-release-<os>-<arch>.tar.gz
```

认证链路冒烟（后端已启动且 Redis 可用）：

```bash
BASE_URL=http://127.0.0.1:8080 SMOKE_USER=admin SMOKE_PASS=... bash scripts/auth-smoke.sh
```

Comfy Bridge 独立 Go 模块：

```bash
cd canvas-agent/native/comfy-bridge && go vet ./... && go test -count=1 ./...
```

插件包归档锁校验：

```bash
python3 scripts/verify-plugin-packages-lock.py
```

### 后台 worker 与任务/草稿/账务核查自测

- `bootstrap` 通过 `Lifecycle` 托管后台 worker（全部接收 `context.Context`，关停只中止不写业务 `cancelled`）。与任务/草稿/计费相关的 worker：`workflow-prepared-recovery`（预建计划提交补偿）、`workflow-result-convergence`（启动即扫描，每 5 秒后台收敛已提交的 RunningHub/ComfyUI 工作流任务，不依赖页面轮询）、`billing-reconcile`（按 `(created_at,id)` 游标收敛终态任务/未结清账单）、`billing-auto-refund`（默认关闭，需管理端开启配置）、`task-content-cleanup`（启动即扫描，每 1 分钟清理到期草稿正文、可回收隐藏任务正文与失联草稿）。它们各自使用独立条件更新/租约，互不替代。
- 本地手动自测任务/草稿/隐藏语义：
  1. `POST /api/v1/tasks` 不传 `idempotencyKey` → 400；同一 `idempotencyKey` 重试同参数请求应返回同一任务，不同参数返回 409 `idempotency_key_conflict`；关闭 `features.creditsEnabled` 后重复上述请求仍防重，且新任务不产生账单/预扣。
  2. `DELETE /api/v1/tasks/:id` 只把任务从历史隐藏（重复删除幂等、不取消、不退款）；`GET /api/v1/tasks`、详情/批量/文本流不再返回该任务；需要停止运行请另调 `POST /api/v1/tasks/:id/cancel`。
  3. 工作流草稿：`POST /api/v1/workflows/agent-draft` 必填 `idempotencyKey`，处理中返回 `status=processing`；随后用 `GET /api/v1/workflows/agent-drafts` 与 `GET /api/v1/workflows/agent-drafts/:id` 取回，成功完成后 24 小时内可读、读取不续期，过期返回 400「草稿已过期」，非本人 404；草稿不出现在任务列表/历史/素材库。
  4. 管理端账单核查：`GET /api/admin/billing-orders` 查看 `reviewVersion`/`allowedActions`；`POST /api/admin/billing-orders/:id/reconcile` 对活动任务只核查不改账；`POST /api/admin/billing-orders/batch-review` 支持 1–100 条 `reconcile/settle/refund` 并逐项返回 `outcome`；旧通用单条/批量核对入口不再存在。`restore-refunded` 以 `action=charge|waive` 显式选择补扣或免除，晚到成功不自动补扣。
- PostgreSQL 专用测试（物理 schema、支付渠道流水部分唯一索引并发等）读取 `TEST_DATABASE_DSN`；未设置时这些用例明确 skip，不能把 SQLite 结果当作 PostgreSQL 已验证。

## 8. 排查提示

- 启动报 `配置校验失败`：按错误提示补齐 `ADMIN_PASSWORD`（生产 ≥12 且非 `mfncanvas`）、`JWT_SECRET`（生产 ≥32 字符）、`DATA_ENCRYPT_KEY`、`PUBLIC_BASE_URL`、`METRICS_TOKEN`（生产 ≥16 字符），并检查 `TRUSTED_PROXIES` 格式；错误信息不会打印密钥值。
- Redis 连接失败：先确认 `REDIS_ADDR` 可达（如 `redis-cli ping`）；本项目不提供内存 Redis 兜底。
- 后端启动后访问 `/readyz` 返回 503：查看返回的 `checks` 字段与日志，定位数据库、Redis、迁移版本或 worker 状态。
- 迁移卡住/串行等待：PostgreSQL 检查是否有其他会话持有迁移 advisory lock；SQLite 检查 `DATA_DIR/.migrate.lock` 是否被其他进程占用。
- 前端 `/api` 请求 404/跨域：确认 Vite 代理 `API_BASE_URL` 指向实际后端端口，并检查 `PUBLIC_BASE_URL` 与 CSRF 同源。
- 前端页面打不开（后端直接访问）：先执行 `cd web && bun run build`，或设置正确的 `WEB_DIST_DIR`。
- 文档位置：本仓库文档统一位于根目录 `docs/`（不存在 `docs/content/docs/` 或 Next.js 文档站）。
