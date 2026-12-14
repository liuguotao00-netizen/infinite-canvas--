#!/usr/bin/env bash
# 打包 Go 后端 + Next.js 前端，供宝塔等环境非 Docker 部署。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="${RELEASE_DIR:-$ROOT/release}"
GOOS="${GOOS:-linux}"
GOARCH="${GOARCH:-amd64}"

cd "$ROOT"

echo "==> 清理 $OUT"
rm -rf "$OUT"
mkdir -p "$OUT/bin" "$OUT/web" "$OUT/data"

echo "==> 编译 Go 后端 ($GOOS/$GOARCH)"
CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go build -ldflags="-s -w" -o "$OUT/bin/mfncanvas-server" ./cmd/server

echo "==> 构建前端 (Next.js standalone)"
cd "$ROOT/web"
if command -v bun >/dev/null 2>&1; then
  bun install --frozen-lockfile
  CANVAS_PREBUILT_BRIDGE="${CANVAS_PREBUILT_BRIDGE:-0}" bun run build
elif command -v npm >/dev/null 2>&1; then
  if [[ ! -d node_modules ]]; then
    npm install
  fi
  # 无 bun 时跳过 bridge 脚本，直接 next build（Comfy Bridge 可选）
  CANVAS_PREBUILT_BRIDGE=1 npx next build
else
  echo "需要 bun 或 npm" >&2
  exit 1
fi

echo "==> 组装前端 standalone"
cp -R "$ROOT/web/.next/standalone/." "$OUT/web/"
mkdir -p "$OUT/web/.next"
cp -R "$ROOT/web/.next/static" "$OUT/web/.next/static"
cp -R "$ROOT/web/public" "$OUT/web/public"

echo "==> 写入运行脚本与配置模板"
cp "$ROOT/.env.example" "$OUT/.env.example"
cat > "$OUT/.env" <<'EOF'
ADMIN_USERNAME=admin
ADMIN_PASSWORD=请改成强密码
ADMIN_PHONE=17622859000
JWT_SECRET=请改成足够长的随机串
ACCESS_TOKEN_MINUTES=120
REFRESH_TOKEN_DAYS=30
STORAGE_DRIVER=sqlite
DATABASE_DSN=data/infinite-canvas.db
REDIS_ADDR=127.0.0.1:6379
REDIS_DB=0
REDIS_PREFIX=mfncanvas
PORT=8080
EOF

cat > "$OUT/start-api.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
set -a
# shellcheck disable=SC1091
source ./.env
set +a
export PORT="${PORT:-8080}"
exec ./bin/mfncanvas-server
EOF

cat > "$OUT/start-web.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
export NODE_ENV=production
export HOSTNAME=0.0.0.0
export PORT="${WEB_PORT:-3000}"
# Next 把 /api 代理到 Go
export API_BASE_URL="${API_BASE_URL:-http://127.0.0.1:8080}"
cd web
# standalone 产物目录结构：server.js 在 web/ 或 web/web/，按实际位置启动
if [[ -f server.js ]]; then
  exec node server.js
elif [[ -f web/server.js ]]; then
  cd web && exec node server.js
else
  echo "找不到 server.js，请检查打包目录" >&2
  exit 1
fi
EOF

cat > "$OUT/nginx-ai.meifannao.cn.conf.example" <<'EOF'
# 宝塔：可放到 /www/server/panel/vhost/nginx/ai.meifannao.cn.conf 后 nginx -t && nginx -s reload
# HTTPS 建议用面板 SSL 申请后自动改写；以下为 HTTP 反代示例

server {
    listen 80;
    server_name ai.meifannao.cn;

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

## 目录

- `bin/mfncanvas-server`：Go 后端（默认监听 8080）
- `web/`：Next.js standalone（默认 3000，并把 `/api` 转到 Go）
- `.env`：环境变量（务必修改密码与 JWT_SECRET）
- `data/`：SQLite 与日志目录（运行时写入）
- `start-api.sh` / `start-web.sh`：启动脚本
- `nginx-*.conf.example`：Nginx 反代示例

## 服务器要求

- Linux x86_64（本包默认 `linux/amd64`）
- Node.js 20+（只跑前端）
- Redis（宝塔安装 Redis，地址写在 `.env` 的 `REDIS_ADDR`）

## 上传与启动

```bash
# 上传整个 release 目录到服务器，例如：
# /www/wwwroot/mfncanvas-release

cd /www/wwwroot/mfncanvas-release
chmod +x bin/mfncanvas-server start-api.sh start-web.sh
# 编辑 .env
mkdir -p data

# 终端 1：后端
./start-api.sh

# 终端 2：前端
./start-web.sh
```

生产建议用 systemd 或宝塔「进程守护」分别守护两个进程。

## Nginx + HTTPS

1. 反代到 `http://127.0.0.1:3000`（不必对外暴露 8080）
2. 宝塔给域名申请 Let’s Encrypt，强制 HTTPS

## 环境变量要点

| 变量 | 说明 |
|------|------|
| `PORT` | Go 端口，默认 8080 |
| `API_BASE_URL` | 前端代理后端，默认 `http://127.0.0.1:8080` |
| `REDIS_ADDR` | 如宝塔 Redis：`127.0.0.1:6379` |
| `DATABASE_DSN` | 相对运行目录，如 `data/infinite-canvas.db` |
EOF

chmod +x "$OUT/start-api.sh" "$OUT/start-web.sh" "$OUT/bin/mfncanvas-server"

# standalone 在 monorepo 下可能多一层 web/
if [[ -f "$OUT/web/web/server.js" && ! -f "$OUT/web/server.js" ]]; then
  echo "==> 规范化 standalone 目录（上移 web/web）"
  # 保持 start-web.sh 兼容两种结构
  true
fi

echo "==> 打包 tar.gz"
TAR="$ROOT/mfncanvas-release-${GOOS}-${GOARCH}.tar.gz"
tar -C "$OUT/.." -czf "$TAR" "$(basename "$OUT")"
ls -lh "$OUT/bin/mfncanvas-server" "$TAR"
echo "完成：$OUT"
echo "压缩包：$TAR"
echo "上传到服务器后解压，按 $OUT/README-DEPLOY.md 启动。"
