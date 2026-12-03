#!/usr/bin/env bash
# 构建没烦恼创作 .qwapp，并在访达中打开产物目录（可拖到千问办公安装）。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
QWAPP="$ROOT/qwapp"
APP="/Applications/QwenWorkCN.app"

cd "$QWAPP"

if [[ ! -d node_modules ]]; then
  echo "安装 QWAPP 依赖…"
  npm install
fi

echo "校验并构建 .qwapp…"
npx --no-install qwapp validate
npx --no-install qwapp build

ARTIFACT="$(ls -1t dist/*.qwapp 2>/dev/null | head -1 || true)"
if [[ -z "$ARTIFACT" ]]; then
  echo "未找到 dist/*.qwapp"
  exit 1
fi

ABS="$(cd "$(dirname "$ARTIFACT")" && pwd)/$(basename "$ARTIFACT")"
echo "产物：$ABS"
shasum -a 256 "$ABS" | awk '{print "SHA-256:", $1}'

# 尽量用客户端直接打开安装；失败则打开所在目录
if [[ -d "$APP" ]]; then
  echo "尝试用千问办公打开安装包…"
  open -a "$APP" "$ABS" 2>/dev/null || open -R "$ABS"
else
  echo "未找到 $APP，已在访达中显示安装包。"
  open -R "$ABS"
fi

cat <<EOF

安装说明：
1. 若客户端已弹出安装确认，按提示完成安装
2. 否则把 $ABS 拖到千问办公窗口，或在「我的应用」里选择本地安装
3. 打开「没烦恼创作」后：
   - 线上：默认加载 https://ai.meifannao.cn/canvas
   - 本机：点顶栏「本机」，需先 pnpm dev（http://127.0.0.1:3000）与 go run .
4. 本机 iframe 只认 127.0.0.1，不要用 localhost

EOF
