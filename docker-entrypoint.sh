#!/bin/sh
set -eu

# 单进程运行：Go 同时提供 /api 与 WEB_DIST_DIR 下的 Vite SPA。
export WEB_DIST_DIR="${WEB_DIST_DIR:-/app/web/dist}"
export DATA_DIR="${DATA_DIR:-/app/data}"
export PORT="${PORT:-3000}"

# 默认启动前执行版本化迁移，保证 `docker run` 单容器场景也能直接启动；
# Compose/Render 使用独立 migrate 服务或 preDeployCommand 时可设 AUTO_MIGRATE=false 跳过。
if [ "${AUTO_MIGRATE:-true}" = "true" ]; then
    /app/migrate up
fi

exec /app/server
