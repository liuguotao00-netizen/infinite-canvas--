#!/usr/bin/env bash
# 打包 Go 后端 + 迁移工具 + 支付插件可执行体 + Vite SPA + 官方插件包 + 独立 Agent runner 运行时，
# 供宝塔等环境非 Docker 部署（生产 Agent 必须运行独立 runner，不回退本地内嵌进程）。
set -euo pipefail
# 禁止 macOS 在外置卷 / tar / cp 时生成 AppleDouble (._*) 伴生文件污染发布包。
export COPYFILE_DISABLE=1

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
mkdir -p "$OUT/bin" "$OUT/web/dist" "$OUT/plugin-packages" "$OUT/agent-runner/pi" "$OUT/data"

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

echo "==> 复制独立 agent-runner 运行时（生产 Agent 必需，主服务不内置 Node）"
cp -R "$ROOT/agent-runner/." "$OUT/agent-runner/"
rm -rf "$OUT/agent-runner/node_modules" "$OUT/agent-runner/Dockerfile" "$OUT/agent-runner/test"
find "$OUT/agent-runner" -name '*.test.*' -delete
mkdir -p "$OUT/agent-runner/pi/lib"
cp "$ROOT/agent-runtime/pi/agent-runtime.mjs" "$ROOT/agent-runtime/pi/package.json" "$ROOT/agent-runtime/pi/package-lock.json" "$OUT/agent-runner/pi/"
cp "$ROOT/agent-runtime/pi/lib/"*.mjs "$OUT/agent-runner/pi/lib/"
# 清理 cp 阶段在非 APFS 卷上可能带入或产生的 AppleDouble 与 Finder 元数据文件。
find "$OUT" \( -name '._*' -o -name '.DS_Store' \) -delete

echo "==> 写入运行脚本、环境变量模板与部署说明（不生成 .env，防止升级覆盖线上密钥）"
cat > "$OUT/.env.example" <<'EOF'
# ===== 没烦恼创作生产环境变量模板（非 Docker 独立部署）=====
# 首次部署请复制为 .env（cp .env.example .env）并修改以下标记为【必填】的项；
# 发布包不包含 .env，升级解压覆盖文件时不会覆盖线上已有的 .env 密钥。
# 可用 `openssl rand -base64 48` / `openssl rand -hex 24` 生成随机密钥。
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

# 【必填】Redis 地址（生产强烈建议配置 REDIS_PASSWORD）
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
# 可选：视频分析 ffmpeg 绝对路径；Docker 主镜像默认 /usr/bin/ffmpeg，发布包留空时首次自动下载精简 ffmpeg 到用户缓存目录
# CANVAS_VIDEO_FFMPEG_PATH=

# 数据库：仅支持 postgres（生产请替换为独立数据库账号与强口令）
STORAGE_DRIVER=postgres
DATABASE_DSN=postgres://postgres:CHANGE_ME_STRONG_PASSWORD@127.0.0.1:5432/infinite_canvas?sslmode=disable
# 可选：数据库连接池与 PostgreSQL 会话级超时保护（留空使用后端默认值）
# DB_MAX_OPEN_CONNS=50
# DB_MAX_IDLE_CONNS=20
# DB_CONN_MAX_LIFETIME=30m
# DB_CONN_MAX_IDLE_TIME=10m
# DB_STATEMENT_TIMEOUT_MS=15000
# DB_LOCK_TIMEOUT_MS=5000
# DB_IDLE_IN_TX_TIMEOUT_MS=30000

# 服务端口（Nginx 反代到该端口）
PORT=3000

# 观测性
LOG_LEVEL=info
LOG_FORMAT=json
SHUTDOWN_TIMEOUT_SECONDS=35
# 【必填】保护 /metrics 的 Bearer Token，不少于 16 位随机串
METRICS_TOKEN=
# 可选：MCP 专用私网/回环白名单（host[:port]，逗号分隔；与普通上游白名单独立）
# MCP_ALLOWED_PRIVATE_HOSTS=
# 可选：普通上游/对象存储私网白名单（host[:port]，逗号分隔）
# CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS=
# 仅本地开发显式开启：允许支付插件缺失二进制时运行时执行 go build；生产保持 false
# PAYMENT_PLUGIN_DEV_BUILD=false
# GIN_MODE=release

# ---------- Agent 独立运行时（生产必填，不回退本地内嵌进程） ----------
# 主服务通过 AGENT_RUNNER_URL 调用独立 Node 22 agent-runner；发布包已附带 agent-runner/ 与 start-agent-runner.sh。
# 【必填】独立 agent-runner 地址；同机部署默认监听 8081，保持默认即可
AGENT_RUNNER_URL=http://127.0.0.1:8081
# 【必填】不少于 32 位随机串（可用 `openssl rand -hex 24` 生成）；Go 服务与 agent-runner 必须使用同一个值
AGENT_RUNNER_TOKEN=
# 【必填】runner 回调本 Go 服务 Bridge 的主机名；同机部署填 127.0.0.1，跨机部署填写本机可达内网地址/IP
AGENT_BRIDGE_HOST=127.0.0.1
# 【必填】进程级固定共享 Bridge 监听地址（生产禁止 :0）；同机部署默认 127.0.0.1:18081，跨机部署改为 0.0.0.0:18081
AGENT_BRIDGE_LISTEN_ADDR=127.0.0.1:18081
# agent-runner 监听端口（start-agent-runner.sh 默认 8081）；可选 runner 配额参数（并发上限唯一由 AGENT_RUNNER_MAX_SESSIONS 控制）：
# AGENT_RUNNER_PORT=8081
# AGENT_RUNNER_MAX_SESSIONS=8
# AGENT_RUNNER_NODE_MEMORY_MB=512
# AGENT_RUNNER_MAX_QUEUE=64
# AGENT_RUNNER_QUEUE_TIMEOUT_SECONDS=60
EOF

cat > "$OUT/migrate.sh" <<'EOF'
#!/usr/bin/env bash
# 版本化数据库迁移入口：./migrate.sh up | down | status [-target=N]
# PostgreSQL 使用 goose session advisory lock 保护多实例并发迁移；
# 首版 down 与 down -target=0 默认拒绝，必须显式追加 --allow-destructive。
set -euo pipefail
# 禁止 macOS 在外置卷 / tar / cp 时生成 AppleDouble (._*) 伴生文件污染发布包。
export COPYFILE_DISABLE=1
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$SCRIPT_DIR"
if [[ ! -f "./.env" ]]; then
  echo "未找到 ./.env；首次部署请先执行 cp .env.example .env 并填写必填配置" >&2
  exit 1
fi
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
# 生产推荐使用独立迁移步骤并设置 AUTO_MIGRATE=false；迁移受 PostgreSQL session lock 保护。
set -euo pipefail
# 禁止 macOS 在外置卷 / tar / cp 时生成 AppleDouble (._*) 伴生文件污染发布包。
export COPYFILE_DISABLE=1
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$SCRIPT_DIR"
if [[ ! -f "./.env" ]]; then
  echo "未找到 ./.env；首次部署请先执行 cp .env.example .env 并填写必填配置" >&2
  exit 1
fi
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

cat > "$OUT/start-agent-runner.sh" <<'EOF'
#!/usr/bin/env bash
# 启动独立 Agent Node/Pi 运行时服务（生产必须运行，主服务不内置 Node，且绝不回退本地内嵌进程）。
# 需要 Node.js >= 22.19.0 与 npm（首次运行及 package-lock.json 变更时自动安装 agent-runner/pi 生产依赖）。
set -euo pipefail
# 禁止 macOS 在外置卷 / tar / cp 时生成 AppleDouble (._*) 伴生文件污染发布包。
export COPYFILE_DISABLE=1
# 解析物理路径：Node ESM 入口判断会按 realpath 比较，发布目录经软链接（如 current -> releases/x）启动时 logical pwd 会让 server.mjs 被静默跳过。
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd -P)"
cd "$SCRIPT_DIR"
if [[ ! -f "./.env" ]]; then
  echo "未找到 ./.env；首次部署请先执行 cp .env.example .env 并填写必填配置" >&2
  exit 1
fi
set -a
# shellcheck disable=SC1091
source ./.env
set +a
if ! command -v node >/dev/null 2>&1; then
  echo "需要 Node.js >= 22.19.0 运行 agent-runner；未检测到 node 命令，请安装后重试" >&2
  exit 1
fi
# 精确校验 Node.js 主/次/修订版本号 >= 22.19.0（避免低版本 ESM/特性不兼容）。
NODE_VERSION_RAW="$(node -v 2>/dev/null || true)"
NODE_VERSION_CORE="${NODE_VERSION_RAW#v}"
NODE_VERSION_CORE="${NODE_VERSION_CORE%%-*}"
IFS='.' read -r NODE_MAJOR NODE_MINOR NODE_PATCH _ <<< "$NODE_VERSION_CORE"
if ! [[ "${NODE_MAJOR:-}" =~ ^[0-9]+$ && "${NODE_MINOR:-}" =~ ^[0-9]+$ && "${NODE_PATCH:-}" =~ ^[0-9]+$ ]]; then
  echo "无法解析当前 Node.js 版本（${NODE_VERSION_RAW:-未知}）；运行 agent-runner 需要 Node.js >= 22.19.0" >&2
  exit 1
fi
NODE_MAJOR=$((10#${NODE_MAJOR}))
NODE_MINOR=$((10#${NODE_MINOR}))
if (( NODE_MAJOR < 22 || (NODE_MAJOR == 22 && NODE_MINOR < 19) )); then
  echo "当前 Node.js 版本过低（${NODE_VERSION_RAW}）；运行 agent-runner 需要 Node.js >= 22.19.0，请升级后重试" >&2
  exit 1
fi
if ! command -v npm >/dev/null 2>&1; then
  echo "需要 npm 以安装或维护 agent-runner/pi 生产依赖；未检测到 npm 命令，请安装后重试" >&2
  exit 1
fi
# .env 的 PORT 属于 Go 主服务；runner 使用独立端口，默认 8081。
export PORT="${AGENT_RUNNER_PORT:-8081}"
PI_DIR="$SCRIPT_DIR/agent-runner/pi"
LOCK_FILE="$PI_DIR/package-lock.json"
LOCK_HASH_FILE="$PI_DIR/.lock.sha256"
export AGENT_RUNNER_RUNTIME="$PI_DIR/agent-runtime.mjs"

# 通过比对 package-lock.json SHA-256 哈希决定是否重跑 npm ci，确保版本升级更新依赖包且离线复用未变更依赖。
if command -v sha256sum >/dev/null 2>&1; then
  CURRENT_LOCK_HASH="$(sha256sum "$LOCK_FILE" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  CURRENT_LOCK_HASH="$(shasum -a 256 "$LOCK_FILE" | awk '{print $1}')"
else
  CURRENT_LOCK_HASH="$(node -e 'const fs=require("node:fs"),crypto=require("node:crypto");process.stdout.write(crypto.createHash("sha256").update(fs.readFileSync(process.argv[1])).digest("hex"));' "$LOCK_FILE")"
fi
INSTALLED_LOCK_HASH=""
if [[ -f "$LOCK_HASH_FILE" ]]; then
  INSTALLED_LOCK_HASH="$(tr -d '[:space:]' < "$LOCK_HASH_FILE")"
fi
if [[ ! -d "$PI_DIR/node_modules" || "$CURRENT_LOCK_HASH" != "$INSTALLED_LOCK_HASH" ]]; then
  echo "==> 安装或同步 agent-runner 生产依赖（npm ci --omit=dev）"
  (cd "$PI_DIR" && npm ci --omit=dev --ignore-scripts --no-audit --no-fund)
  printf '%s\n' "$CURRENT_LOCK_HASH" > "$LOCK_HASH_FILE"
fi
exec node "$SCRIPT_DIR/agent-runner/server.mjs"
EOF

cat > "$OUT/nginx-mfncanvas.conf.example" <<'EOF'
# 宝塔/Nginx 反代示例：放到站点配置（http {} 上下文内）后执行 nginx -t && nginx -s reload。
# HTTPS 建议使用面板 SSL 证书；以下只反代本机 3000 端口，Go 同进程托管 /api 与 SPA。
# 注意：画布协作、任务进度与 Agent 流式响应均使用 SSE，必须关闭 proxy_buffering / proxy_cache 并配置长超时。

# 仅在存在协议升级请求头（如 WebSocket）时传递 Connection: upgrade；普通 HTTP/SSE 请求保持连接语义，修复 HTTP/1.1 keep-alive。
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      '';
}

server {
    listen 80;
    server_name canvas.example.com;

    # 覆盖最大视频/文件上传体积。
    client_max_body_size 150m;

    # 禁止公网直接探测 /metrics；仅允许本机与私网（RFC 1918）监控采集器凭 METRICS_TOKEN 访问。
    location = /metrics {
        allow 127.0.0.1;
        allow ::1;
        allow 10.0.0.0/8;
        allow 172.16.0.0/12;
        allow 192.168.0.0/16;
        deny all;
        proxy_pass http://127.0.0.1:3000;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Connection "";
    }

    location / {
        proxy_pass http://127.0.0.1:3000;
        proxy_http_version 1.1;
        # 使用 $http_host 保留非标准端口，避免丢失端口导致 WebSocket/CSRF Origin 403。
        proxy_set_header Host $http_host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        # 保护 SSE 实时流与大文件上传：关闭缓冲与缓存并保持长连接超时。
        proxy_buffering off;
        proxy_cache off;
        proxy_request_buffering off;
        chunked_transfer_encoding on;
        proxy_connect_timeout 60s;
        proxy_send_timeout 3600s;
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
- `agent-runner/`：独立 Agent Node/Pi 运行时（`server.mjs` 等与 `pi/agent-runtime.mjs`、`pi/lib/*.mjs`、`package.json`/`package-lock.json`）
- `.env.example`：生产环境变量模板（`APP_ENV=production`；发布包不附带 `.env`，升级解压绝不覆盖线上密钥）
- `migrate.sh`、`start-api.sh`、`start-agent-runner.sh`：迁移、主服务与独立 Agent runner 启动脚本
- `nginx-mfncanvas.conf.example`：Nginx 反代示例（已关闭缓冲/缓存保护 SSE 长流）
- `data/`：上传分片、插件运行时等本地数据根目录（`DATA_DIR`）

## 服务器要求

- Linux x86_64（本包默认 `linux/amd64`；可用 `GOOS`/`GOARCH` 重新打包）
- Redis（必需）：把地址写入 `.env` 的 `REDIS_ADDR`
- 数据库：PostgreSQL 16+（必需，仅支持 PostgreSQL）
- 主服务二进制不需要 Node.js / Bun 运行时；但**生产 Agent 强制使用独立 agent-runner，不回退本地内嵌进程**。发布包附带 `agent-runner/` 运行时，运行 `start-agent-runner.sh` 的机器需要 Node.js >= 22.19.0 与 npm（首次启动或 `package-lock.json` 哈希变化时自动同步 `agent-runner/pi` 生产依赖；若目标机无外网访问能力，可预先在同架构联网机器进入 `agent-runner/pi` 执行 `npm ci --omit=dev --ignore-scripts --no-audit --no-fund` 并记录 `sha256sum package-lock.json | awk '{print $1}' > .lock.sha256` 后一并上传）；也可在 `.env` 将 `AGENT_RUNNER_URL` / `AGENT_BRIDGE_HOST` 指向已有独立 runner。
- 视频分析：Docker 主镜像已内置 `/usr/bin/ffmpeg` 并默认设置 `CANVAS_VIDEO_FFMPEG_PATH=/usr/bin/ffmpeg`；独立发布包不内置 ffmpeg，可在 `.env` 将 `CANVAS_VIDEO_FFMPEG_PATH` 指向目标机绝对可执行路径（如 `/usr/bin/ffmpeg`），或留空由服务首次按平台下载精简 ffmpeg 到用户缓存目录（需要可访问外网）。

## 生产密钥准备

首次部署先执行 `cp .env.example .env`，以下生产项为【必填】，缺失或使用弱值会导致主服务、迁移或 agent-runner 拒绝启动：

```bash
openssl rand -base64 48   # JWT_SECRET（不少于 32 字符）
openssl rand -base64 32   # DATA_ENCRYPT_KEY
openssl rand -base64 24   # ADMIN_PASSWORD（不少于 12 位，且不能是 mfncanvas）
openssl rand -hex 24      # METRICS_TOKEN（不少于 16 位）
openssl rand -hex 24      # AGENT_RUNNER_TOKEN（不少于 32 位；主服务与 agent-runner 共用同一个值）
```

- `ADMIN_PASSWORD`：首次启动空库时创建管理员使用；`ADMIN_PHONE` 可选（留空表示不绑定，无默认值）。
- `JWT_SECRET`：会话与签名密钥，长度不少于 32 字符且不能使用默认值。
- `DATA_ENCRYPT_KEY`：存储/渠道/支付凭据加密密钥，与 `JWT_SECRET` 独立；**轮换后旧密文不可解密，需重新录入相关凭据**。
- `PUBLIC_BASE_URL`：对外访问地址（合法 URL，无 userinfo/fragment），用于 Cookie `Secure` 判定、CSRF 同源校验与资源签名链接。
- `METRICS_TOKEN`：保护 `/metrics` 的 Bearer Token（不少于 16 字符），未携带/错误返回 401；`/readyz` 与 `HEALTHCHECK` 使用就绪探针。
- `AGENT_RUNNER_URL`：独立 agent-runner 地址，模板默认同机 `http://127.0.0.1:8081`；跨机部署改为实际可达地址。
- `AGENT_RUNNER_TOKEN`：Go 服务与 agent-runner 共用的 Bearer 密钥（不少于 32 位），两侧必须完全一致。
- `AGENT_BRIDGE_HOST`：runner 回调本 Go 服务 Bridge 的主机名；同机部署填 `127.0.0.1`，跨机部署填写本机可达内网地址/IP。
- `AGENT_BRIDGE_LISTEN_ADDR`：进程级固定共享 Bridge 监听地址（生产必填且禁止 `:0`）；同机填 `127.0.0.1:18081`，跨机填 `0.0.0.0:18081`。

## 上传与启动

```bash
# 上传并解压到服务器，例如 /www/wwwroot/mfncanvas
cd /www/wwwroot/mfncanvas
chmod +x bin/* start-api.sh migrate.sh start-agent-runner.sh
# 首次部署复制模板并填写必填项（升级解压不会覆盖已有 .env）：
cp -n .env.example .env
# 编辑 .env，填写 DATABASE_DSN / REDIS_PASSWORD / JWT_SECRET / DATA_ENCRYPT_KEY / PUBLIC_BASE_URL /
# METRICS_TOKEN / ADMIN_PASSWORD / AGENT_RUNNER_TOKEN，并核对 AGENT_RUNNER_URL / AGENT_BRIDGE_HOST / AGENT_BRIDGE_LISTEN_ADDR
./start-agent-runner.sh    # 先启动独立 Agent runner（按 lock 哈希自动同步依赖；不监听 .env 的 3000，默认 8081）
./start-api.sh
```

`start-api.sh` 默认先执行 `migrate up`（设置 `AUTO_MIGRATE=false` 可跳过），再启动服务；PostgreSQL 迁移使用 session 级 advisory lock，多实例并发安全。生产推荐使用 systemd/守护进程执行独立迁移步骤后再启动服务；Agent runner 与主服务都需由 systemd/宝塔「进程守护」守护，工作目录必须为 release 根目录。主服务启动不会回退本地 Node；若 runner 未启动，Agent Run 会显式失败 `runtime_start_failed`，普通画布/上传/手动生成仍可用。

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
2. PostgreSQL：执行 `DROP DATABASE infinite_canvas; CREATE DATABASE infinite_canvas;`。
3. 清空浏览器站点数据：DevTools → Application → Clear site data（IndexedDB、Local Storage、Session Storage、Cookies、Cache Storage）。
4. 执行 `./migrate.sh up` 重建空库。
5. 重新启动服务，重新登录并验证 Cookie 会话、画布/上传/生成/管理端。

## Nginx + HTTPS

1. 将 `nginx-mfncanvas.conf.example` 复制到站点配置，修改 `server_name` 并把 `proxy_pass` 指向 `127.0.0.1:3000`（确保保留 `proxy_buffering off;` 与 `proxy_cache off;` 以保障 SSE 推送）。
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
| `STORAGE_DRIVER` / `DATABASE_DSN` | 仅 `postgres`（生产必填） |
| `DB_MAX_OPEN_CONNS` / `DB_*_TIMEOUT_MS` | 可选，数据库连接池与 PostgreSQL 会话级超时保护 |
| `REDIS_ADDR` / `REDIS_PASSWORD` | Redis 连接（必需） |
| `JWT_SECRET` / `DATA_ENCRYPT_KEY` / `PUBLIC_BASE_URL` / `METRICS_TOKEN` | 生产必填密钥/地址；`METRICS_TOKEN` ≥16 保护 `/metrics` |
| `AGENT_RUNNER_URL` / `AGENT_RUNNER_TOKEN` / `AGENT_BRIDGE_HOST` | 生产必填：独立 agent-runner 地址、≥32 位共享 token、Bridge 回调主机名；不回退本地内嵌进程 |
| `AGENT_BRIDGE_LISTEN_ADDR` | 生产必填固定共享 Bridge 监听地址（禁止 `:0`）；同机 `127.0.0.1:18081`，跨机 `0.0.0.0:18081` |
| `AGENT_RUNNER_PORT` / `AGENT_RUNNER_*` | 可选，`start-agent-runner.sh` 端口（默认 8081）与 runner 并发/内存/队列配额 |
| `CANVAS_OFFICIAL_PLUGIN_DIR` / `PAYMENT_PLUGIN_PACKAGES_DIR` | 插件包目录 |
| `CANVAS_VIDEO_FFMPEG_PATH` | 可选，视频分析 ffmpeg 路径 |
| `TRUSTED_PROXIES` | 可选，可信代理 IP/CIDR |
| `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` | 可选，普通上游/对象存储私网出站白名单 host[:port] |
| `MCP_ALLOWED_PRIVATE_HOSTS` | 可选，MCP 专用私网白名单 host[:port]（独立于普通上游） |
| `PAYMENT_PLUGIN_DEV_BUILD` | 仅本地开发显式开启支付插件运行时构建；生产保持 false |
EOF

chmod +x "$OUT/start-api.sh" "$OUT/migrate.sh" "$OUT/start-agent-runner.sh"
find "$OUT/bin" -type f -exec chmod +x {} +

echo "==> 打包 tar.gz"
find "$OUT" \( -name '._*' -o -name '.DS_Store' \) -delete
TAR="$ROOT/mfncanvas-release-${GOOS}-${GOARCH}.tar.gz"
tar --exclude='._*' --exclude='.DS_Store' -C "$OUT/.." -czf "$TAR" "$(basename "$OUT")"
ls -lh "$OUT/bin/"* "$TAR"
echo "完成：$OUT"
echo "压缩包：$TAR"
echo "上传到服务器后解压，按 $OUT/README-DEPLOY.md 启动。"
