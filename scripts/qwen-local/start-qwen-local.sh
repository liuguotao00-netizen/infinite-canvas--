#!/usr/bin/env bash
# 本机千问联调：登记 web-qwen（3001）Portal，再启动 QwenWorkCN。
# 独立站前端仍是 web/（3000），互不影响。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
CONFIG="$ROOT/scripts/qwen-local/local-h5.json"
APP="/Applications/QwenWorkCN.app"
PORTAL="http://127.0.0.1:3001/qwen-portal"

if [[ ! -d "$APP" ]]; then
  echo "未找到 $APP，请先安装千问办公客户端。"
  exit 1
fi
if [[ ! -f "$CONFIG" ]]; then
  echo "缺少配置：$CONFIG"
  exit 1
fi

echo "检查本机服务…"
if ! curl -fsS "$PORTAL" >/dev/null 2>&1; then
  echo "千问前端未就绪：请先在 web-qwen/ 执行 pnpm install && pnpm dev"
  echo "（独立站 web/ 仍用 3000；千问副本用 3001）"
  exit 1
fi
if ! curl -fsS "http://127.0.0.1:8080/api/health" >/dev/null 2>&1; then
  echo "后端未就绪：请先在仓库根目录 go run .（需 /api/health = ok）"
  exit 1
fi

echo "退出已运行的千问办公…"
osascript -e 'tell application "QwenWorkCN" to quit' >/dev/null 2>&1 || true
pkill -x QwenWorkCN >/dev/null 2>&1 || true
sleep 2

echo "使用配置启动：$CONFIG"
open -n -a "$APP" --args --standard-web-app-config="$CONFIG"

cat <<EOF

已启动千问办公（登记 web-qwen）。

下一步：
1. 登录千问账号
2. 在客户端打开：$PORTAL
3. 确认免登与 canvas.* 工具

独立站：web/ → http://127.0.0.1:3000
千问副本：web-qwen/ → http://127.0.0.1:3001

修改 local-h5.json 后须重新执行本脚本。
EOF
