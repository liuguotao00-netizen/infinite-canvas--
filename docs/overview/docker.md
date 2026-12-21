---
title: Docker 部署
description: Docker Compose、Render 与独立发布包部署说明（端口 3000、探针、指标鉴权与生产必填项）
---

# Docker 部署

项目提供多阶段 `Dockerfile`、两套 Compose 编排（生产与本地构建）以及 Render Blueprint。镜像内包含：

- `bun` 构建的 Vite SPA（`/app/web/dist`）
- Go 主服务 `/app/server`、迁移工具 `/app/migrate`
- 支付 RPC 可执行体 `/app/bin/payment-alipay`、`/app/bin/payment-wechat`
- 官方插件包目录 `/app/plugin-packages`
- 非 root `app` 用户运行；`HEALTHCHECK` 请求 `http://127.0.0.1:${PORT}/readyz`（默认 `PORT=3000`，就绪探针检查数据库/Redis/迁移版本/worker）

Go 构建镜像为 `golang:1.26-alpine`，与根目录 `go.mod` 的 `go 1.26.0` 保持一致。`api-build` 阶段支持通过 `--build-arg GOPROXY=https://goproxy.cn,direct` 指定 Go 模块代理（默认保持官方 `proxy.golang.org`），受限网络环境可覆盖该参数后构建。

## 1. 准备 `.env`

```bash
cp .env.example .env
```

Compose 会强制设置 `APP_ENV=production`，因此 `.env` 中以下生产必填项缺失/弱值会导致应用/迁移容器拒绝启动：

```bash
openssl rand -base64 48   # JWT_SECRET（不少于 32 字符）
openssl rand -base64 32   # DATA_ENCRYPT_KEY（存储/渠道/支付凭据加密，与 JWT 独立）
openssl rand -base64 24   # ADMIN_PASSWORD（不少于 12 位且不能是 mfncanvas）
openssl rand -hex 24      # METRICS_TOKEN（不少于 16 位）
# PUBLIC_BASE_URL：本机访问填 http://localhost:3000；线上填 https://你的域名
```

- `ADMIN_PASSWORD`：首次启动空库时创建管理员使用；已存在则忽略，不覆盖密码。`ADMIN_PHONE` 可选，留空表示不绑定（无默认值）。
- `DATA_ENCRYPT_KEY` 轮换后旧密文不可解密，需要重新录入渠道/存储/支付凭据。
- Compose 会显式覆盖容器内 `PORT: "3000"`、`REDIS_ADDR=redis:6379`、`STORAGE_DRIVER=postgres` 与容器内 `DATABASE_DSN`；`.env` 中的本地 `PORT=8080` 不会污染容器。

## 2. Compose 编排

### 服务与依赖

两套编排（`docker-compose.yml` 与 `docker-compose.local.yml`）结构一致：

| 服务 | 说明 | 健康检查/依赖 | 持久卷 |
| --- | --- | --- | --- |
| `postgres` | PostgreSQL 16，库名默认 `infinite_canvas` | `pg_isready` 健康后 `migrate` 才启动 | `postgres-data:/var/lib/postgresql/data` |
| `redis` | Redis 7（AOF 持久化），必需依赖 | `redis-cli ping` 健康后 `app` 才启动 | `redis-data:/data` |
| `migrate` | 一次性迁移服务：`/app/migrate up`，成功后退出 | 依赖 `postgres` healthy；`app` 依赖其 `service_completed_successfully` | `canvas-data:/app/data` |
| `app` | 主服务，`AUTO_MIGRATE=false`（迁移由 `migrate` 服务完成） | 依赖 `postgres`/`redis` healthy 且 `migrate` 成功完成 | `canvas-data:/app/data` |

- `postgres` / `redis` 默认不映射宿主机端口，避免与本机服务冲突；容器内通过 `postgres:5432`、`redis:6379` 访问。
- 应用容器内固定监听 `3000`；宿主机端口默认 `3000:3000`，可用 `APP_PORT` 覆盖（如 `APP_PORT=3001`）。
- 两套 Compose 的 `migrate`/`app` 服务均显式传入 `JWT_SECRET`、`DATA_ENCRYPT_KEY`、`PUBLIC_BASE_URL`、`ADMIN_PASSWORD`、`METRICS_TOKEN` 必填校验。
- 持久卷为命名卷（`postgres-data`、`redis-data`、`canvas-data`），由镜像内 `app` 用户拥有 `/app/data`，避免宿主机目录权限问题。

### 生产/服务器部署（拉取或构建镜像）

```bash
cp .env.example .env    # 填写 JWT_SECRET / DATA_ENCRYPT_KEY / PUBLIC_BASE_URL / ADMIN_PASSWORD / METRICS_TOKEN
docker compose up -d --build
docker compose logs -f migrate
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

### 改用 SQLite

Compose 默认覆盖为 PostgreSQL。若需 SQLite 单容器运行，可直接使用镜像：

```bash
docker run -d --name mfncanvas \
  --env-file .env \
  -e APP_ENV=production \
  -e STORAGE_DRIVER=sqlite \
  -e DATABASE_DSN=/app/data/infinite-canvas.db \
  -e DATA_DIR=/app/data \
  -e REDIS_ADDR=host.docker.internal:6379 \
  -e PUBLIC_BASE_URL=https://canvas.example.com \
  -p 3000:3000 \
  -v mfncanvas-data:/app/data \
  mfncanvas:latest
```

- 入口脚本默认 `AUTO_MIGRATE=true`，单容器启动会先执行 `/app/migrate up`；设置 `AUTO_MIGRATE=false` 可关闭（生产推荐独立迁移服务/任务）。
- 镜像默认 `PORT=3000`；`.env` 若带本地 `PORT=8080`，`docker run --env-file` 会覆盖为 8080，需显式 `-e PORT=3000` 或在 `.env` 使用 3000。
- 生产模式仍要求 `.env` 中提供 `ADMIN_PASSWORD`、`JWT_SECRET`、`DATA_ENCRYPT_KEY`、`PUBLIC_BASE_URL`、`METRICS_TOKEN`。
- SQLite 路径必须指向持久卷（如 `/app/data/infinite-canvas.db`），否则容器重建会丢库。
- Redis 需指向可达的外部实例；`host.docker.internal` 在 Linux 下需改用宿主机 IP 并附加 `--add-host=host.docker.internal=host-gateway`。

## 3. 探针、指标与反向代理

- Docker `HEALTHCHECK` 使用 `/readyz`（就绪探针，检查数据库、Redis、迁移版本、worker 与关停状态）；`/healthz` 仅反映进程存活，不访问外部依赖。
- 生产模式 `/metrics` 必须配置 `METRICS_TOKEN`（≥16 位）；请求需携带 `Authorization: Bearer <token>`（常量时间比较），未携带/错误 Token 返回 401。CI Docker smoke 同时验证无 Token 401 与带 Token 200。
- `/readyz` 检查失败返回 HTTP 503，进程进入优雅关停时立即返回 503。
- 置于 Nginx 后时设置 `PUBLIC_BASE_URL` 为对外 HTTPS 地址；仅当存在可信反代时才配置 `TRUSTED_PROXIES`（IP/CIDR 逗号分隔），默认不信任 `X-Forwarded-For` / `X-Real-IP`。
- 访问日志只记录路由模板（`c.FullPath()`），不会把公开分享 token 等路径参数写入日志。

## 4. Render 部署（`render.yaml`）

`render.yaml` 定义：

- Web 服务 `infinite-canvas`（Docker 运行时，`healthCheckPath: /readyz`，`plan: starter`）
- `preDeployCommand: "/app/migrate up"`：部署前执行版本化迁移；`AUTO_MIGRATE=false` 关闭容器 entrypoint 的默认迁移，避免重复执行
- `DATA_ENCRYPT_KEY` 与 `JWT_SECRET` 使用 `generateValue: true` 自动生成（注意 `DATA_ENCRYPT_KEY` 轮换后旧密文不可解）
- `ADMIN_PASSWORD`、`ADMIN_PHONE`（可选）、`METRICS_TOKEN`、`PUBLIC_BASE_URL` 为 `sync: false`，需在部署前于控制台设置；`ADMIN_PASSWORD` 同样受生产强密码校验
- `PORT=3000`、`APP_ENV=production`、`STORAGE_DRIVER=postgres`
- `DATABASE_DSN` 通过 `fromDatabase` 引用 PostgreSQL 实例；`REDIS_ADDR` 通过 `fromService` 引用 Render Redis 的 `hostport`
- 持久盘 `infinite-canvas-data` 挂载到 `/app/data`（1 GB）
- 已移除旧变量 `JWT_EXPIRE_HOURS`；`PUBLIC_BASE_URL` 需在 Render 控制台手动填写实际 `https://<服务域名>`

> 部署前请在 Render 控制台核对 `fromService.property: hostport`、计划等级、持久盘与 `preDeployCommand` 的账号限制；若控制台提示不可用，按实际计划调整配置。

首次部署后打开 Web 服务地址，使用 `ADMIN_USERNAME` / `ADMIN_PASSWORD` 登录。

## 5. 非 Docker 发布包

`scripts/build-release.sh` 生成 `release/` 与 `mfncanvas-release-<os>-<arch>.tar.gz`，包含：

- `bin/mfncanvas-server`、`bin/mfncanvas-migrate`、`bin/payment-alipay`、`bin/payment-wechat`
- `web/dist/`、`plugin-packages/`
- `.env` 生产模板（`APP_ENV=production`；`ADMIN_PASSWORD` 留空占位并注明 ≥12 位且禁止 `mfncanvas`，`ADMIN_PHONE` 可选，`JWT_SECRET`/`DATA_ENCRYPT_KEY`/`PUBLIC_BASE_URL`/`METRICS_TOKEN` 必填项提示）、`.env.example`
- `migrate.sh`、`start-api.sh`、`nginx-mfncanvas.conf.example`
- `README-DEPLOY.md`（生产密钥生成、迁移锁/破坏性回滚保护/五步重置流程、环境变量说明）

行为说明：

- `start-api.sh` 默认 `PORT=3000`、`AUTO_MIGRATE=true`（先执行 `./bin/mfncanvas-migrate up` 再启动服务；生产推荐独立迁移并设 `AUTO_MIGRATE=false`）；迁移受 PostgreSQL session lock / SQLite flock 保护，并拒绝首版/清空式破坏性 `down`，除非显式 `--allow-destructive`。
- 发布包不写死已知管理员密码；不包含 Node.js/Bun 运行时。
- 与 `.env` 相同，生产需填齐 `ADMIN_PASSWORD`、`JWT_SECRET`、`DATA_ENCRYPT_KEY`、`PUBLIC_BASE_URL`、`METRICS_TOKEN`、`DATABASE_DSN`（若用 PostgreSQL）。

详细步骤见发布包内 `README-DEPLOY.md` 与 [本地开发](../backend/local-development.md)。
