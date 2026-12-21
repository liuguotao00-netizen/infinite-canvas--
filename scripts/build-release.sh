#!/usr/bin/env bash
# 打包 Go 后端 + 迁移工具 + 支付插件可执行体 + Vite SPA + 官方插件包，供宝塔等环境非 Docker 部署。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="${RELEASE_DIR:-$ROOT/release}"
GOOS="${GOOS:-linux}"
GOARCH="${GOARCH:-amd64}"
TARGET_SUFFIX=""
if [[ "$GOOS" == "windows" ]]; then
  TARGET_SUFFIX=".exe"
fi

cd "$ROOT"

# 统一使用 bun 与 web/bun.lock，不再回退 pnpm/npm。
if ! command -v bun >/dev/null 2>&1; then
  echo "需要 bun（用于构建 web 前端）；请先安装 bun 1.3+" >&2
  exit 1
fi

echo "==> 清理 $OUT"
rm -rf "$OUT"
mkdir -p "$OUT/bin" "$OUT/web/dist" "$OUT/plugin-packages" "$OUT/data"

echo "==> 编译 Go 后端与迁移工具 ($GOOS/$GOARCH)"
LDFLAGS="-s -w"
for cmd in server migrate payment-alipay payment-wechat; do
  out_name="$cmd"
  case "$cmd" in
    server) out_name="mfncanvas-server" ;;
    migrate) out_name="mfncanvas-migrate" ;;
  esac
  echo "    - cmd/$cmd -> bin/${out_name}${TARGET_SUFFIX}"
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
    go build -trimpath -ldflags="$LDFLAGS" -o "$OUT/bin/${out_name}${TARGET_SUFFIX}" "./cmd/$cmd"
done

echo "==> 构建前端 (Vite SPA)"
cd "$ROOT/web"
bun install --frozen-lockfile
bun run build
cp -R "$ROOT/web/dist/." "$OUT/web/dist/"

echo "==> 复制官方插件包 plugin-packages"
cp -R "$ROOT/plugin-packages/." "$OUT/plugin-packages/"

echo "==> 写入运行脚本、环境变量模板与部署说明"
cp "$ROOT/.env.example" "$OUT/.env.example"

cat > "$OUT/.env" <<'EOF'
# ===== 没烦恼创作生产环境变量模板（非 Docker 独立部署）=====
# 部署前必须修改以下标记为【必填】的项；可用 `openssl rand -base64 48` 生成随机密钥。
APP_ENV=production

ADMIN_USERNAME=admin
# 【必填】不少于 12 位的强密码（禁止 mfncanvas）；留空会导致生产模式拒绝启动
ADMIN_PASSWORD=
# 可选：管理员绑定手机号，留空表示不绑定
ADMIN_PHONE=

# 【必填】不少于 32 位随机串
JWT_SECRET=
ACCESS_TOKEN_MINUTES=120
REFRESH_TOKEN_DAYS=30

# 【必填】存储/渠道/支付凭据加密密钥；轮换会使旧密文不可解，需要重新录入凭据
DATA_ENCRYPT_KEY=

# 【必填】Redis 地址
REDIS_ADDR=127.0.0.1:6379
# REDIS_PASSWORD=
REDIS_DB=0
REDIS_PREFIX=mfncanvas

# 【必填】对外访问地址（HTTPS 域名，用于 Cookie Secure / CSRF / 签名链接）
PUBLIC_BASE_URL=https://canvas.example.com
# 反向代理 IP/CIDR，逗号分隔；默认不信任转发头
# TRUSTED_PROXIES=127.0.0.1

# 数据目录与静态资源
DATA_DIR=data
WEB_DIST_DIR=web/dist
CANVAS_OFFICIAL_PLUGIN_DIR=plugin-packages
PAYMENT_PLUGIN_PACKAGES_DIR=plugin-packages
# PLUGIN_RUNTIME_DATA_DIR=data/plugin-runtime
# CANVAS_VIDEO_FFMPEG_PATH=

# 数据库：sqlite 或 postgres（默认 postgres）
STORAGE_DRIVER=sqlite
DATABASE_DSN=data/infinite-canvas.db
# PostgreSQL 示例：
# STORAGE_DRIVER=postgres
# DATABASE_DSN=postgres://postgres:postgres@127.0.0.1:5432/infinite_canvas?sslmode=disable

# 服务端口（Nginx 反代到该端口）
PORT=3000

# 观测性
LOG_LEVEL=info
LOG_FORMAT=json
SHUTDOWN_TIMEOUT_SECONDS=10
# 【必填】保护 /metrics 的 Bearer Token，不少于 16 位随机串
METRICS_TOKEN=
# 可选：MCP 专用私网/回环白名单（host[:port]，逗号分隔；与普通上游白名单独立）
# MCP_ALLOWED_PRIVATE_HOSTS=
# 可选：普通上游/对象存储私网白名单（host[:port]，逗号分隔）
# CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS=
# 仅本地开发显式开启：允许支付插件缺失二进制时运行时执行 go build；生产保持 false
# PAYMENT_PLUGIN_DEV_BUILD=false
# GIN_MODE=release
EOF

cat > "$OUT/migrate.sh" <<'EOF'
#!/usr/bin/env bash
# 版本化数据库迁移入口：./migrate.sh up | down | status [-target=N]
# PostgreSQL 使用 goose session advisory lock，SQLite 使用 DATA_DIR/.migrate.lock 文件锁；
# 首版 down 与 down -target=0 默认拒绝，必须显式追加 --allow-destructive。
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$SCRIPT_DIR"
set -a
# shellcheck disable=SC1091
source ./.env
set +a
export DATA_DIR="${DATA_DIR:-data}"
exec ./bin/mfncanvas-migrate "$@"
EOF

cat > "$OUT/start-api.sh" <<'EOF'
#!/usr/bin/env bash
# 启动后端：默认先执行迁移，再启动 Go 服务（同进程托管 /api 与 web/dist）。
# 生产推荐使用独立迁移步骤并设置 AUTO_MIGRATE=false；迁移受 PostgreSQL session lock / SQLite flock 保护。
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$SCRIPT_DIR"
set -a
# shellcheck disable=SC1091
source ./.env
set +a
export DATA_DIR="${DATA_DIR:-data}"
export WEB_DIST_DIR="${WEB_DIST_DIR:-web/dist}"
export CANVAS_OFFICIAL_PLUGIN_DIR="${CANVAS_OFFICIAL_PLUGIN_DIR:-$SCRIPT_DIR/plugin-packages}"
export PAYMENT_PLUGIN_PACKAGES_DIR="${PAYMENT_PLUGIN_PACKAGES_DIR:-$SCRIPT_DIR/plugin-packages}"
export PORT="${PORT:-3000}"
if [[ "${AUTO_MIGRATE:-true}" == "true" ]]; then
  ./bin/mfncanvas-migrate up
fi
exec ./bin/mfncanvas-server
EOF

cat > "$OUT/nginx-mfncanvas.conf.example" <<'EOF'
# 宝塔/Nginx 反代示例：放到站点配置后执行 nginx -t && nginx -s reload。
# HTTPS 建议使用面板 SSL 证书；以下只反代本机 3000 端口，Go 同进程托管 /api 与 SPA。

server {
    listen 80;
    server_name canvas.example.com;

    client_max_body_size 100m;

    location / {
        proxy_pass http://127.0.0.1:3000;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 3600s;
    }
}
EOF

cat > "$OUT/README-DEPLOY.md" <<'EOF'
# 独立部署说明（非 Docker）

## 目录结构

- `bin/mfncanvas-server`：Go 主服务（监听 `PORT`，默认 3000，同时托管 `/api` 与 `web/dist`）
- `bin/mfncanvas-migrate`：版本化数据库迁移工具（`up` / `down` / `status`）
- `bin/payment-alipay`、`bin/payment-wechat`：支付 RPC 插件可执行体，必须与主服务同目录
- `web/dist/`：前端静态资源（`WEB_DIST_DIR`）
- `plugin-packages/`：官方协议/支付插件包（`CANVAS_OFFICIAL_PLUGIN_DIR`）
- `.env` / `.env.example`：环境变量模板（`APP_ENV=production`，必填项见下）
- `migrate.sh`、`start-api.sh`：迁移与启动脚本
- `nginx-mfncanvas.conf.example`：Nginx 反代示例
- `data/`：SQLite、上传分片、插件运行时等本地数据根目录（`DATA_DIR`）

## 服务器要求

- Linux x86_64（本包默认 `linux/amd64`；可用 `GOOS`/`GOARCH` 重新打包）
- Redis（必需）：把地址写入 `.env` 的 `REDIS_ADDR`
- 数据库：SQLite（默认）或 PostgreSQL；不支持 MySQL
- 不需要 Node.js / Bun 运行时

## 生产密钥准备

`.env` 中以下五项为【必填】，缺失或使用弱值会导致进程拒绝启动：

```bash
openssl rand -base64 48   # JWT_SECRET（不少于 32 字符）
openssl rand -base64 32   # DATA_ENCRYPT_KEY
openssl rand -base64 24   # ADMIN_PASSWORD（不少于 12 位，且不能是 mfncanvas）
openssl rand -hex 24      # METRICS_TOKEN（不少于 16 位）
```

- `ADMIN_PASSWORD`：首次启动空库时创建管理员使用；`ADMIN_PHONE` 可选（留空表示不绑定，无默认值）。
- `JWT_SECRET`：会话与签名密钥，长度不少于 32 字符且不能使用默认值。
- `DATA_ENCRYPT_KEY`：存储/渠道/支付凭据加密密钥，与 `JWT_SECRET` 独立；**轮换后旧密文不可解密，需重新录入相关凭据**。
- `PUBLIC_BASE_URL`：对外访问地址（合法 URL，无 userinfo/fragment），用于 Cookie `Secure` 判定、CSRF 同源校验与资源签名链接。
- `METRICS_TOKEN`：保护 `/metrics` 的 Bearer Token（不少于 16 字符），未携带/错误返回 401；`/readyz` 与 `HEALTHCHECK` 使用就绪探针。

## 上传与启动

```bash
# 上传并解压到服务器，例如 /www/wwwroot/mfncanvas
cd /www/wwwroot/mfncanvas
chmod +x bin/* start-api.sh migrate.sh
# 编辑 .env，填写 JWT_SECRET / DATA_ENCRYPT_KEY / PUBLIC_BASE_URL 等必填项
./start-api.sh
```

`start-api.sh` 默认先执行 `migrate up`（设置 `AUTO_MIGRATE=false` 可跳过），再启动服务；PostgreSQL 迁移使用 session 级 advisory lock，SQLite 使用 `DATA_DIR/.migrate.lock` 文件锁，多实例并发安全。生产推荐使用 systemd/守护进程执行独立迁移步骤后再启动服务。

生产建议使用 systemd 或宝塔「进程守护」守护该进程，工作目录必须为 release 根目录。

## 迁移与数据库重置

```bash
./migrate.sh status        # 查看当前/最新版本与迁移记录
./migrate.sh up            # 升级到最新 schema
./migrate.sh down          # 回滚一个版本（首版会删除全部表，默认被破坏性保护拒绝）
./migrate.sh down -target=0 --allow-destructive  # 显式确认清空全部表
```

服务启动时只做迁移版本只读预检：版本落后或领先会拒绝启动，必须显式执行 `./migrate.sh up` 或回退代码。

本项目尚未上线，不兼容旧库/旧数据，未发布前 schema 变更直接修改 00001 基线；开发或重置环境请直接重建数据库：

1. 停止服务（systemd/守护进程）。
2. SQLite：删除 `DATA_DIR` 下的 `*.db`、`*.db-wal`、`*.db-shm`（如 `data/infinite-canvas.db*`）；PostgreSQL：执行 `DROP DATABASE infinite_canvas; CREATE DATABASE infinite_canvas;`。
3. 清空浏览器站点数据：DevTools → Application → Clear site data（IndexedDB、Local Storage、Session Storage、Cookies、Cache Storage）。
4. 执行 `./migrate.sh up` 重建空库。
5. 重新启动服务，重新登录并验证 Cookie 会话、画布/上传/生成/管理端。

## Nginx + HTTPS

1. 将 `nginx-mfncanvas.conf.example` 复制到站点配置，修改 `server_name` 并把 `proxy_pass` 指向 `127.0.0.1:3000`。
2. 配置 HTTPS 证书后，将 `PUBLIC_BASE_URL` 改为 `https://你的域名` 并重启服务。
3. 反代未配置时，`TRUSTED_PROXIES` 留空即可；如前置多层代理，仅填写可信代理 IP/CIDR。

## 环境变量要点

| 变量 | 说明 |
| --- | --- |
| `APP_ENV` | 生产必须为 `production` |
| `PORT` | 后端监听端口，默认 3000 |
| `ADMIN_USERNAME` / `ADMIN_PASSWORD` / `ADMIN_PHONE` | 生产必填强密码（≥12 且非 `mfncanvas`）；手机号可选 |
| `WEB_DIST_DIR` | SPA 目录，默认 `web/dist` |
| `DATA_DIR` | 数据根目录，默认 `data` |
| `STORAGE_DRIVER` / `DATABASE_DSN` | `sqlite` 或 `postgres`（生产必填） |
| `REDIS_ADDR` / `REDIS_PASSWORD` | Redis 连接（必需） |
| `JWT_SECRET` / `DATA_ENCRYPT_KEY` / `PUBLIC_BASE_URL` / `METRICS_TOKEN` | 生产必填密钥/地址；`METRICS_TOKEN` ≥16 保护 `/metrics` |
| `CANVAS_OFFICIAL_PLUGIN_DIR` / `PAYMENT_PLUGIN_PACKAGES_DIR` | 插件包目录 |
| `CANVAS_VIDEO_FFMPEG_PATH` | 可选，视频分析 ffmpeg 路径 |
| `TRUSTED_PROXIES` | 可选，可信代理 IP/CIDR |
| `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` | 可选，普通上游/对象存储私网出站白名单 host[:port] |
| `MCP_ALLOWED_PRIVATE_HOSTS` | 可选，MCP 专用私网白名单 host[:port]（独立于普通上游） |
| `PAYMENT_PLUGIN_DEV_BUILD` | 仅本地开发显式开启支付插件运行时构建；生产保持 false |
EOF

chmod +x "$OUT/start-api.sh" "$OUT/migrate.sh"
find "$OUT/bin" -type f -exec chmod +x {} +

echo "==> 打包 tar.gz"
TAR="$ROOT/mfncanvas-release-${GOOS}-${GOARCH}.tar.gz"
tar -C "$OUT/.." -czf "$TAR" "$(basename "$OUT")"
ls -lh "$OUT/bin/"* "$TAR"
echo "完成：$OUT"
echo "压缩包：$TAR"
echo "上传到服务器后解压，按 $OUT/README-DEPLOY.md 启动。"
