#!/usr/bin/env bash
# 本地等价 E2E 启动脚本：准备全新数据库 → 迁移 → 启动真实后端（托管 web/dist）→ 运行 Playwright。
#
# 默认使用 SQLite（临时目录）+ 本机 Redis；传入 E2E_DATABASE_DSN（postgresql:// 或 postgres://）时自动使用 PostgreSQL。
# 依赖：go、bun、curl、openssl（或 python3 生成随机密钥）、Redis、已安装 Playwright 浏览器。
#
# 可选环境变量：
#   E2E_PORT=3000                    后端/前端端口
#   E2E_DATABASE_DSN=...             覆盖数据库 DSN（默认临时 SQLite 文件）
#   E2E_STORAGE_DRIVER=sqlite|postgres
#   E2E_REDIS_ADDR=127.0.0.1:6379    Redis 地址
#   E2E_BUILD_WEB=1                  启动前重新构建前端（默认仅在 web/dist 缺失时构建）
#   E2E_KEEP_DATA=1                  结束后保留临时数据目录用于排查
#   E2E_INSTALL_BROWSER=1            执行 bun x playwright install --with-deps chromium
#   E2E_BROWSER_CHANNEL=chrome       显式使用系统 Chrome（默认在本地缺少 Playwright 自带 Chromium 时自动回退系统 Chrome；CI 保持 Playwright Chromium）
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PORT="${E2E_PORT:-3000}"
REDIS_ADDR="${E2E_REDIS_ADDR:-127.0.0.1:6379}"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/mfncanvas-e2e.XXXXXX")"
DATA_DIR="${WORK_DIR}/data"
SERVER_LOG="${WORK_DIR}/server.log"
SERVER_PID=""

cd "$ROOT"

cleanup() {
  status=$?
  if [[ -n "$SERVER_PID" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  if [[ "${E2E_KEEP_DATA:-0}" != "1" ]]; then
    rm -rf "$WORK_DIR"
  else
    echo "E2E 数据保留在：$WORK_DIR"
  fi
  exit $status
}
trap cleanup EXIT INT TERM

random_secret() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 32
  else
    python3 -c 'import secrets; print(secrets.token_hex(32))'
  fi
}

if [[ "${E2E_INSTALL_BROWSER:-0}" == "1" ]]; then
  (cd "$ROOT/web" && bun x playwright install --with-deps chromium)
fi

echo "==> 准备工作目录 $DATA_DIR"
mkdir -p "$DATA_DIR"

if [[ -z "${E2E_DATABASE_DSN:-}" ]]; then
  if [[ "${E2E_STORAGE_DRIVER:-sqlite}" == "postgres" ]]; then
    export E2E_DATABASE_DSN="postgres://postgres:postgres@127.0.0.1:5432/infinite_canvas?sslmode=disable"
  else
    export E2E_DATABASE_DSN="${DATA_DIR}/e2e.db"
  fi
fi
if [[ -z "${E2E_STORAGE_DRIVER:-}" ]]; then
  case "$E2E_DATABASE_DSN" in
    postgres://*|postgresql://*) E2E_STORAGE_DRIVER="postgres" ;;
    *) E2E_STORAGE_DRIVER="sqlite" ;;
  esac
fi

export APP_ENV=development
export STORAGE_DRIVER="$E2E_STORAGE_DRIVER"
export DATABASE_DSN="$E2E_DATABASE_DSN"
export DATA_DIR
export REDIS_ADDR
export PORT
export WEB_DIST_DIR="${ROOT}/web/dist"
export CANVAS_OFFICIAL_PLUGIN_DIR="${ROOT}/plugin-packages"
export PAYMENT_PLUGIN_PACKAGES_DIR="${ROOT}/plugin-packages"
export JWT_SECRET="${JWT_SECRET:-$(random_secret)}"
export DATA_ENCRYPT_KEY="${DATA_ENCRYPT_KEY:-$(random_secret)}"
export PUBLIC_BASE_URL="http://127.0.0.1:${PORT}"
export ADMIN_USERNAME="${E2E_USER:-admin}"
# 显式传入本地 E2E 测试凭据（满足生产密码强度约束，不使用已知弱默认值）
export ADMIN_PASSWORD="${E2E_PASS:-E2e-Strong-Pass-2026}"
export ADMIN_PHONE="${ADMIN_PHONE:-}"
export METRICS_TOKEN="${METRICS_TOKEN:-$(random_secret)}"
export LOG_LEVEL=error
export LOG_FORMAT=text

if [[ "${E2E_BUILD_WEB:-0}" == "1" || ! -f "$ROOT/web/dist/index.html" ]]; then
  echo "==> 构建前端静态产物"
  (cd "$ROOT/web" && bun install --frozen-lockfile && bun run build)
fi

echo "==> 构建并执行数据库迁移"
go build -o "${WORK_DIR}/server" ./cmd/server
go build -o "${WORK_DIR}/migrate" ./cmd/migrate
"${WORK_DIR}/migrate" up
"${WORK_DIR}/migrate" status

echo "==> 启动后端 http://127.0.0.1:${PORT}"
"${WORK_DIR}/server" >"$SERVER_LOG" 2>&1 &
SERVER_PID=$!

ready=0
for _ in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:${PORT}/healthz" >/dev/null 2>&1; then
    ready=1
    break
  fi
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    echo "后端启动失败：" >&2
    cat "$SERVER_LOG" >&2
    exit 1
  fi
  sleep 1
done
if [[ "$ready" != "1" ]]; then
  echo "后端在 60 秒内未就绪：" >&2
  cat "$SERVER_LOG" >&2
  exit 1
fi
curl -fsS "http://127.0.0.1:${PORT}/readyz" >/dev/null

echo "==> 运行 Playwright E2E"
cd "$ROOT/web"
# 本地无 Playwright 自带 Chromium 时自动回退系统 Chrome，避免下载浏览器；CI/显式设置保持原样。
if [[ -z "${E2E_BROWSER_CHANNEL:-}" && -z "${CI:-}" ]]; then
  browsers_cache="${PLAYWRIGHT_BROWSERS_PATH:-}"
  if [[ -z "$browsers_cache" ]]; then
    case "$(uname -s)" in
      Darwin) browsers_cache="${HOME}/Library/Caches/ms-playwright" ;;
      *) browsers_cache="${HOME}/.cache/ms-playwright" ;;
    esac
  fi
  if ! find "$browsers_cache" -maxdepth 1 \( -name 'chromium-*' -o -name 'chromium_headless_shell-*' \) 2>/dev/null | grep -q .; then
    if [[ -x "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" ]]; then
      export E2E_BROWSER_CHANNEL=chrome
      echo "==> 未检测到 Playwright 自带 Chromium，使用系统 Chrome"
    elif command -v google-chrome >/dev/null 2>&1; then
      export E2E_BROWSER_CHANNEL=chrome
      echo "==> 未检测到 Playwright 自带 Chromium，使用系统 Chrome（$(command -v google-chrome)）"
    fi
  fi
fi
if [[ -n "${E2E_BROWSER_CHANNEL:-}" ]]; then
  echo "==> Playwright 浏览器通道：${E2E_BROWSER_CHANNEL}"
fi
E2E_BASE_URL="http://127.0.0.1:${PORT}" E2E_USER="$ADMIN_USERNAME" E2E_PASS="$ADMIN_PASSWORD" \
  bun run test:e2e

echo "==> E2E 完成"
