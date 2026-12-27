---
title: Docker 部署
description: Docker Compose、Render 与独立发布包部署说明（端口 3000、探针、指标鉴权与生产必填项）
---

# Docker 部署

项目提供多阶段 `Dockerfile`（主服务）、独立 `agent-runner/Dockerfile`（Agent 运行时）、两套 Compose 编排（生产与本地构建）以及 Render Blueprint。

主镜像 `mfncanvas:latest` 内包含：

- `bun` 构建的 Vite SPA（`/app/web/dist`）
- Go 主服务 `/app/server`、迁移工具 `/app/migrate`
- 支付 RPC 可执行体 `/app/bin/payment-alipay`、`/app/bin/payment-wechat`
- 官方插件包目录 `/app/plugin-packages`
- 视频分析运行库：运行阶段安装 `ffmpeg`，构建时校验 `/usr/bin/ffmpeg` 可执行，并默认设置 `CANVAS_VIDEO_FFMPEG_PATH=/usr/bin/ffmpeg`（同时支持显式覆盖 `FFMPEG_PATH`/`FFPROBE_PATH`，启动配置校验要求绝对且可执行路径；视频分析与大视频流式探测使用真实 FFmpeg/FFprobe）
- 非 root `app` 用户运行；`HEALTHCHECK` 请求 `http://127.0.0.1:${PORT}/readyz`（默认 `PORT=3000`；就绪探针仅校验主站核心依赖 database/redis/migrations/storage/workers 与关停状态，**已解耦独立 `agent_runner`** 避免 runner 瞬断引发全站摘流）
- **不包含 Node/Pi**：生产 Agent 必须运行独立 `agent-runner` 镜像，主服务通过 `AGENT_RUNNER_URL` 调用，缺失时生产配置直接拒绝启动且绝不回退本地进程。

独立 Agent 运行时镜像 `agent-runner/Dockerfile` 基于 `node:22-alpine`，内置 `agent-runtime/pi` 生产依赖（`@earendil-works/pi-coding-agent@1.10.0`、`@earendil-works/pi-ai@1.10.0`、`typebox@1.3.27`）与 `agent-runner/server.mjs`，镜像内文件统一归属 `app` 用户（兼容只读根文件系统与非 root 运行），只监听容器内 `8081` 的 `/healthz` 与控制接口，不暴露公网端口。

Go 构建镜像为 `golang:1.26-alpine`，与根目录 `go.mod` 的 `go 1.26.0` 保持一致；主服务镜像运行阶段为 `debian:bookworm-slim`，Agent 运行时为 `node:22-alpine`。`api-build` 阶段支持通过 `--build-arg GOPROXY=https://goproxy.cn,direct` 指定 Go 模块代理（默认保持官方 `proxy.golang.org`），受限网络环境可覆盖该参数后构建。

## 1. 准备 `.env`

```bash
cp .env.example .env
```

`.env.example` **不能直接用于生产或 Compose**；复制后必须填齐全部必填项（Compose 会强制 `APP_ENV=production`，缺失/弱值会导致 `migrate`/`app`/`agent-runner` 拒绝启动）：

```bash
openssl rand -base64 48   # JWT_SECRET（不少于 32 字符）
openssl rand -base64 32   # DATA_ENCRYPT_KEY（不少于 16 字符；存储/渠道/支付凭据加密，与 JWT 独立）
openssl rand -base64 24   # ADMIN_PASSWORD（不少于 12 位且不能是 mfncanvas）
openssl rand -hex 24      # METRICS_TOKEN（不少于 16 位）
openssl rand -hex 24      # AGENT_RUNNER_TOKEN（不少于 32 位，Go 服务与 agent-runner 共用同一值）
# PUBLIC_BASE_URL：本机访问填 http://localhost:3000；线上填 https://你的域名
```

- `ADMIN_PASSWORD`：首次启动空库时创建管理员使用；已存在则忽略，不覆盖密码。`ADMIN_PHONE` 可选，留空表示不绑定（无默认值）。
- `DATA_ENCRYPT_KEY` 轮换后旧密文不可解密，需要重新录入渠道/存储/支付凭据。
- `AGENT_RUNNER_TOKEN` 必填且不少于 32 位；Compose 强制校验，未填写时直接报错拒绝启动。`AGENT_RUNNER_URL`（Compose 覆盖为 `http://agent-runner:8081`）、`AGENT_BRIDGE_HOST`（Compose 覆盖为 `app`）与 `AGENT_BRIDGE_LISTEN_ADDR=0.0.0.0:18081`（生产必填固定端口且禁止 `:0`）由 Compose 显式注入；独立部署/Render 需按实际地址填写。
- Compose 会显式覆盖容器内 `PORT: "3000"`、`REDIS_ADDR=redis:6379`、`STORAGE_DRIVER=postgres`、容器内 `DATABASE_DSN`、`SHUTDOWN_TIMEOUT_SECONDS=35`（匹配容器 `stop_grace_period: 45s`，按 15s HTTP / 10s Agent / 15s Worker 分段独立预算关停）以及多实例友好连接池 `DB_MAX_OPEN_CONNS=20` / `DB_MAX_IDLE_CONNS=10`；对接云托管 TLS Redis 时可设 `REDIS_TLS=true`。`.env` 中的本地 `PORT=8080` 不会污染容器。

## 2. Compose 编排

### 服务与依赖

两套编排（`docker-compose.yml` 与 `docker-compose.local.yml`）结构一致：

| 服务 | 说明 | 健康检查/依赖 | 持久卷 |
| --- | --- | --- | --- |
| `postgres` | PostgreSQL 16，库名默认 `infinite_canvas` | `pg_isready` 健康后 `migrate` 才启动 | `postgres-data:/var/lib/postgresql/data` |
| `redis` | Redis 7（AOF 持久化；生产 `docker-compose.yml` 默认 `--maxmemory 512mb --maxmemory-policy noeviction`，禁止驱逐短信队列/限流/防重放/熔断等状态键），必需依赖 | `redis-cli ping` 健康后 `app` 才启动 | `redis-data:/data` |
| `migrate` | 一次性迁移服务：`/app/migrate up`，成功后退出（会话锁期间自动 `SET statement_timeout = 0`） | 依赖 `postgres` healthy；`app` 依赖其 `service_completed_successfully` | `canvas-data:/app/data` |
| `agent-runner` | 独立 Agent Node/Pi 运行时：`/healthz` 就绪，只读根文件系统/tmpfs/cap_drop/内存与 PID 配额、`stop_grace_period: 45s` | `app` 依赖其 `service_healthy`；不暴露宿主机端口 | 无（仅临时目录） |
| `app` | 主服务，`AUTO_MIGRATE=false`、`AGENT_BRIDGE_LISTEN_ADDR=0.0.0.0:18081`、`SHUTDOWN_TIMEOUT_SECONDS=35`、`DB_MAX_OPEN_CONNS=20`、`DB_MAX_IDLE_CONNS=10`、`stop_grace_period: 45s`，通过 `AGENT_RUNNER_URL=http://agent-runner:8081` 调用独立 runner | 依赖 `postgres`/`redis` healthy、`migrate` 成功完成且 `agent-runner` healthy | `canvas-data:/app/data` |

- `postgres` / `redis` 默认不映射宿主机端口，避免与本机服务冲突；容器内通过 `postgres:5432`、`redis:6379` 访问；`agent-runner` 仅通过 Compose 内部网络以 `agent-runner:8081` 访问。
- 应用容器内固定监听 `3000`；宿主机端口默认 `3000:3000`，可用 `APP_PORT` 覆盖（如 `APP_PORT=3001`）。
- 两套 Compose 的 `migrate`/`app` 服务均显式传入 `JWT_SECRET`、`DATA_ENCRYPT_KEY`、`PUBLIC_BASE_URL`、`ADMIN_PASSWORD`、`METRICS_TOKEN` 与 `AGENT_RUNNER_TOKEN` 必填校验；`AGENT_RUNNER_URL=http://agent-runner:8081` 与 `AGENT_BRIDGE_HOST=app` 由 Compose 注入，生产不会回退本地内嵌 Node。
- 持久卷为命名卷（`postgres-data`、`redis-data`、`canvas-data`），由镜像内 `app` 用户拥有 `/app/data`，避免宿主机目录权限问题。

### 生产/服务器部署（拉取或构建镜像）

```bash
cp .env.example .env    # 必须填写 JWT_SECRET / DATA_ENCRYPT_KEY / PUBLIC_BASE_URL / ADMIN_PASSWORD / METRICS_TOKEN / AGENT_RUNNER_TOKEN
docker compose up -d --build
docker compose logs -f migrate
docker compose logs -f agent-runner
```

访问 `http://localhost:3000`（或 `http://服务器地址:3000`）。

### 本地源码构建编排

```bash
docker compose -f docker-compose.local.yml up -d --build
```

与生产编排的差异仅为项目名（`mfncanvas-local`）、镜像 tag（`infinite-canvas:local`）与容器名，端口与迁移流程保持 3000 对齐。

### 常用运维命令

```bash
docker compose ps
docker compose logs -f app
docker compose run --rm migrate status       # 查看迁移版本
docker compose run --rm migrate down         # 仅开发/测试回滚最近 1 版（首版需 --allow-destructive）
docker compose run --rm migrate down -target=0 --allow-destructive   # 显式清空全部表
docker compose down                          # 停止并保留数据卷
docker compose down -v                       # 停止并删除数据卷（含数据库/Redis/应用数据，用于重置）
```

### 数据库重置

本项目不兼容旧库数据。Docker 环境重置步骤：

1. `docker compose down`
2. `docker compose down -v`（清空 `postgres-data` / `redis-data` / `canvas-data`）
3. 清空浏览器站点数据（DevTools → Application → Clear site data）
4. `docker compose up -d --build`（`migrate` 会在空库上重建 00001 最终 schema）
5. 重新登录并验证 Cookie 会话、画布/上传/生成/管理端

### 独立运行容器（对接外部 PostgreSQL）

系统仅支持 PostgreSQL（已移除 SQLite）。若不使用 Compose 而以 `docker run` 单独启动主服务与独立 `agent-runner`（对接外部 PostgreSQL 与 Redis），生产仍必须提供可达的独立 `agent-runner` 与 `AGENT_RUNNER_URL`/`AGENT_RUNNER_TOKEN`/`AGENT_BRIDGE_HOST`：

```bash
docker network create mfncanvas-net 2>/dev/null || true
export AGENT_RUNNER_TOKEN="$(openssl rand -hex 24)"   # 至少 32 位；两侧共用

docker run -d --name mfncanvas-agent-runner --network mfncanvas-net \
  -e AGENT_RUNNER_TOKEN="$AGENT_RUNNER_TOKEN" \
  mfncanvas-agent-runner:latest

docker run -d --name mfncanvas --network mfncanvas-net \
  --env-file .env \
  -e APP_ENV=production \
  -e PORT=3000 \
  -e STORAGE_DRIVER=postgres \
  -e DATABASE_DSN="postgres://postgres:postgres@host.docker.internal:5432/infinite_canvas?sslmode=disable" \
  -e DATA_DIR=/app/data \
  -e REDIS_ADDR=host.docker.internal:6379 \
  -e PUBLIC_BASE_URL=https://canvas.example.com \
  -e AGENT_RUNNER_URL=http://mfncanvas-agent-runner:8081 \
  -e AGENT_RUNNER_TOKEN="$AGENT_RUNNER_TOKEN" \
  -e AGENT_BRIDGE_HOST=mfncanvas \
  -e AGENT_BRIDGE_LISTEN_ADDR=0.0.0.0:18081 \
  -p 3000:3000 \
  -v mfncanvas-data:/app/data \
  mfncanvas:latest
```

- 入口脚本默认 `AUTO_MIGRATE=true`，单主服务容器启动会先执行 `/app/migrate up`；设置 `AUTO_MIGRATE=false` 可关闭（生产推荐独立迁移服务/任务）。
- 镜像默认 `PORT=3000`；`.env` 若带本地 `PORT=8080`，`docker run --env-file` 会覆盖为 8080，因此命令中显式传入 `-e PORT=3000` 以保证与 `-p 3000:3000` 和容器 `HEALTHCHECK` 一致。
- 生产模式仍要求 `.env`/环境提供 `ADMIN_PASSWORD`（≥12 位且非 `mfncanvas`）、`JWT_SECRET`（≥32 字符）、`DATA_ENCRYPT_KEY`（≥16 字符）、`PUBLIC_BASE_URL`、`METRICS_TOKEN`（≥16 字符）、`DATABASE_DSN`、`AGENT_RUNNER_TOKEN`（≥32 字符），并通过 `AGENT_RUNNER_URL`/`AGENT_RUNNER_TOKEN`/`AGENT_BRIDGE_HOST` 对接独立 runner；Bridge 使用进程级单一固定共享监听端口（如 `AGENT_BRIDGE_LISTEN_ADDR=0.0.0.0:18081`）。
- PostgreSQL 与 Redis 需指向可达实例；`host.docker.internal` 在 Linux 下需改用宿主机 IP 并附加 `--add-host=host.docker.internal=host-gateway`。

## 3. 探针、指标与反向代理

- Docker `HEALTHCHECK` 使用 `/readyz`（就绪探针，仅校验主站核心依赖：数据库、Redis、迁移版本、本地存储可写、核心 worker 与关停状态，**已解耦独立 `agent_runner`** 避免 runner 瞬断触发 K8s/LB 摘流主站；独立 `agent_runner` 由后台每 15 秒探活更新 `mfncanvas_agent_runner_up` 指标与原子状态供 Agent 入口快速降级）；`/healthz` 仅反映进程存活，不访问外部依赖。
- 生产模式 `/metrics` 必须配置 `METRICS_TOKEN`（≥16 位）；请求需携带 `Authorization: Bearer <token>`（常量时间比较），未携带/错误 Token 返回 401。CI Docker smoke 同时验证无 Token 401 与带 Token 200，并用镜像内真实 FFmpeg 验证独立视频分析 HTTP 创建→连续取帧→关闭/释放及复检 `/readyz`。当前共注册 **46 个 Prometheus 业务指标**，重点新增运维告警指标包括：
  - `mfncanvas_http_rate_limited_total{rule}`：HTTP 429 限流拒绝计数；
  - `mfncanvas_payment_anomalies_open`：当前待人工处理的支付异常数量；
  - `mfncanvas_billing_orders_uncertain`：当前待人工核对的 `uncertain` 计费账单数量；
  - `mfncanvas_ws_active_connections`：当前活跃 WebSocket 实时连接数量；
  - `mfncanvas_agent_runner_up`：独立 Agent Runner 后台探活状态（`1` 可用 / `0` 不可用）；
  - `mfncanvas_storage_capacity_exceeded`：启用中的对象存储是否存在容量超限告警（`1` 告警 / `0` 正常，不禁用生产 S3）；
  - `mfncanvas_goroutine_panics_total{component}`：后台协程 panic 捕获计数。
- `/readyz` 检查失败返回 HTTP 503；进程收到 SIGTERM/SIGINT 进入优雅关停时立即将 `/readyz` 置 503 并关闭独立 `sseShutdownCh` 通知活跃 SSE 长流体面退出（**严禁在 `http.Server` 上设置 `BaseContext`**，保障在途普通 HTTP 写请求正常完成），随后按分段独立预算（默认 `SHUTDOWN_TIMEOUT_SECONDS=35`：15s HTTP 排空 → 10s Agent 停机 → 15s Worker 退出）平稳停机。
- 置于 Nginx 后时设置 `PUBLIC_BASE_URL` 为对外 HTTPS 地址；仅当存在可信反代时才配置 `TRUSTED_PROXIES`（IP/CIDR 逗号分隔），默认不信任 `X-Forwarded-For` / `X-Real-IP`。Nginx 反代模板（`nginx-mfncanvas.conf.example`）需保留：
  - `map $http_upgrade $connection_upgrade`（仅在 WebSocket 升级时传递 `Connection: upgrade`，避免破坏普通 HTTP/1.1 与 SSE 长连 keep-alive）；
  - `proxy_set_header Host $http_host;`（保留非标准端口，避免丢失端口引发 WebSocket / CSRF Origin 403）；
  - `client_max_body_size 150m;`（覆盖最大视频/文件上传）；
  - `location = /metrics` 仅允许 `127.0.0.1` 与 RFC 1918 私网采集器访问并拒绝公网探测；
  - `proxy_buffering off;`、`proxy_cache off;`、`proxy_request_buffering off;` 与 `3600s` 读写超时保护 SSE 流与大文件上传。
- 访问日志只记录路由模板（`c.FullPath()`），不会把公开分享 token 等路径参数写入日志。

## 4. Render 部署（`render.yaml`）

`render.yaml` 定义：

- Web 服务 `infinite-canvas`（Docker 运行时，`healthCheckPath: /readyz`，`plan: standard`（2GB RAM，适配 Go + FFmpeg + SSE + 插件运行时），`SHUTDOWN_TIMEOUT_SECONDS=35`、`DB_MAX_OPEN_CONNS=15`、`DB_MAX_IDLE_CONNS=10`）
- 私有服务 `infinite-canvas-agent-runner`（`type: pserv`，`plan: standard`，`agent-runner/Dockerfile`，`PORT=8081`，`AGENT_RUNNER_MAX_SESSIONS=4`、`AGENT_RUNNER_NODE_MEMORY_MB=384`；Render Blueprint 规范仅对 `type: web` 支持 `healthCheckPath`，`pserv` 由 Render 自动执行 TCP 8081 端口探测）：独立 Agent Node/Pi 运行时，不暴露公网；主服务生产强制 `AGENT_RUNNER_URL`，不会回退本地进程
- `preDeployCommand: "/app/migrate up"`：部署前执行版本化迁移；`AUTO_MIGRATE=false` 关闭容器 entrypoint 的默认迁移，避免重复执行
- `DATA_ENCRYPT_KEY`（≥16 字符）与 `JWT_SECRET` 使用 `generateValue: true` 自动生成（注意 `DATA_ENCRYPT_KEY` 轮换后旧密文不可解）
- `ADMIN_PASSWORD`、`ADMIN_PHONE`（可选）、`METRICS_TOKEN`、`PUBLIC_BASE_URL` 为 `sync: false`，需在部署前于控制台设置；`ADMIN_PASSWORD` 同样受生产强密码校验
- **Agent 变量**：`AGENT_RUNNER_URL=http://infinite-canvas-agent-runner:8081`、`AGENT_BRIDGE_HOST=infinite-canvas`、`AGENT_BRIDGE_LISTEN_ADDR=0.0.0.0:18081`（单一固定共享 Bridge 端口）已写入 Web 服务；`AGENT_RUNNER_TOKEN` 在 Web 服务与私有 runner 服务均设为 `sync: false`，部署前需在两侧填写**同一个不少于 32 位的随机串**（`openssl rand -hex 24`），否则 runner 启动失败或主服务鉴权失败
- `PORT=3000`、`APP_ENV=production`、`STORAGE_DRIVER=postgres`
- `DATABASE_DSN` 通过 `fromDatabase` 引用 PostgreSQL 实例；`REDIS_ADDR` 通过 `fromService` 引用 Render Redis 的 `hostport`（Redis 显式配置 `maxmemoryPolicy: noeviction`）
- 持久盘 `infinite-canvas-data` 挂载到 `/app/data`（1 GB）
- 已移除旧变量 `JWT_EXPIRE_HOURS`；`PUBLIC_BASE_URL` 需在 Render 控制台手动填写实际 `https://<服务域名>`

> 部署前请在 Render 控制台核对 `fromService.property: hostport`、私有服务的内网地址/端口（`AGENT_RUNNER_URL` 与 `AGENT_BRIDGE_HOST` 默认按服务名 `infinite-canvas-agent-runner` / `infinite-canvas` 填写，若服务名或区域不同需同步调整）、计划等级、持久盘与 `preDeployCommand` 的账号限制；若控制台提示不可用，按实际计划调整配置。Render 私有网络下 Bridge 固定监听 `18081` 端口，需确认主服务与 runner 同区域且允许私有网络访问 `18081`；首次部署建议查看两侧日志确认 runner TCP/健康接口与 Bridge 回调可达。

首次部署后打开 Web 服务地址，使用 `ADMIN_USERNAME` / `ADMIN_PASSWORD` 登录。

## 5. 非 Docker 发布包

`scripts/build-release.sh` 全程启用 `COPYFILE_DISABLE=1` 且排除 `._*` 与 `.DS_Store`，生成干净的 `release/` 与 `mfncanvas-release-<os>-<arch>.tar.gz`，包含：

- `bin/mfncanvas-server`、`bin/mfncanvas-migrate`、`bin/payment-alipay`、`bin/payment-wechat`
- `web/dist/`、`plugin-packages/`
- `agent-runner/`（`server.mjs`、`run-directories.mjs`、`session-admission.mjs` 与 `pi/` 的 `agent-runtime.mjs`/`package.json`/`package-lock.json`）；首次启动 runner 时执行 `npm ci --omit=dev` 安装生产依赖
- `.env` 生产模板（`APP_ENV=production`；`ADMIN_PASSWORD` 留空占位并注明 ≥12 位且禁止 `mfncanvas`，`ADMIN_PHONE` 可选，`JWT_SECRET`/`DATA_ENCRYPT_KEY`/`PUBLIC_BASE_URL`/`METRICS_TOKEN`/`AGENT_RUNNER_URL`/`AGENT_RUNNER_TOKEN`/`AGENT_BRIDGE_HOST` 必填项提示）、`.env.example`
- `migrate.sh`、`start-api.sh`、`start-agent-runner.sh`、`nginx-mfncanvas.conf.example`
- `README-DEPLOY.md`（生产密钥生成、独立 runner 启动、迁移锁/破坏性回滚保护/五步重置流程、环境变量说明）

行为说明：

- `start-api.sh` 默认 `PORT=3000`、`AUTO_MIGRATE=true`（先执行 `./bin/mfncanvas-migrate up` 再启动服务；生产推荐独立迁移并设 `AUTO_MIGRATE=false`）；迁移受 PostgreSQL session 级 advisory lock 保护，并拒绝首版/清空式破坏性 `down`，除非显式 `--allow-destructive`。
- `start-agent-runner.sh` 读取同一 `.env`，使用独立 `PORT`（默认 8081，不受主服务 `PORT=3000` 影响），首次执行自动安装 `agent-runner/pi` 生产依赖；运行机需要 Node.js >= 22.19.0 与 npm。主服务二进制不依赖 Node/Bun，但生产不再提供本地内嵌 Node 回退，必须能连通独立 runner。离线或内网无公网环境部署时，请预先在可联网构建机于 `agent-runner/pi/` 目录执行 `npm ci --omit=dev` 并将 `node_modules` 一并打包分发（同时提前安装本机 `ffmpeg` 并配置 `CANVAS_VIDEO_FFMPEG_PATH`）。
- 发布包不写死已知管理员密码；生产需填齐 `ADMIN_PASSWORD`（≥12 位且非 `mfncanvas`）、`JWT_SECRET`（≥32 字符）、`DATA_ENCRYPT_KEY`（≥16 字符）、`PUBLIC_BASE_URL`、`METRICS_TOKEN`（≥16 字符）、`AGENT_RUNNER_URL`、`AGENT_RUNNER_TOKEN`（≥32 位且与 runner 一致）、`AGENT_BRIDGE_HOST`、`DATABASE_DSN`。
- 视频分析：Docker 主镜像已内置 `/usr/bin/ffmpeg` 并默认 `CANVAS_VIDEO_FFMPEG_PATH=/usr/bin/ffmpeg`；非 Docker 发布包不内置 ffmpeg，可将 `CANVAS_VIDEO_FFMPEG_PATH` 设为目标机绝对可执行路径（离线部署必选），或留空在联网环境由首次取帧按平台校验下载精简 ffmpeg 到用户缓存目录。

详细步骤见发布包内 `README-DEPLOY.md` 与 [本地开发](../backend/local-development.md)。
