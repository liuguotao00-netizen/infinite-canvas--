#!/bin/sh
set -eu

# Single process: Go serves /api and the Vite SPA from WEB_DIST_DIR.
export WEB_DIST_DIR="${WEB_DIST_DIR:-/app/web/dist}"
export PORT="${PORT:-3000}"
exec /app/server
