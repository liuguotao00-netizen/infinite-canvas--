#!/usr/bin/env bash
# 认证链路冒烟测试（需后端已启动、Redis 可用）
set -euo pipefail

BASE="${BASE_URL:-http://127.0.0.1:8080}"
USER="${SMOKE_USER:-admin}"
PASS="${SMOKE_PASS:-mfncanvas}"
DEVICE="${SMOKE_DEVICE:-smoke-test-device}"

echo "== health =="
curl -fsS "$BASE/api/health" | head -c 80
echo

echo "== captcha (login) =="
CAPTCHA_JSON=$(curl -fsS "$BASE/api/auth/captcha?scene=login")
CAPTCHA_ID=$(echo "$CAPTCHA_JSON" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p' | head -1)
test -n "$CAPTCHA_ID" && echo "captcha id: $CAPTCHA_ID"

echo "== login =="
LOGIN_JSON=$(curl -fsS -X POST "$BASE/api/auth/login" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"$USER\",\"password\":\"$PASS\",\"deviceId\":\"$DEVICE\"}")
LOGIN_CODE=$(echo "$LOGIN_JSON" | sed -n 's/.*"code":\([0-9]*\).*/\1/p' | head -1)
if [ "${LOGIN_CODE:-1}" != "0" ]; then
  echo "登录失败: $(echo "$LOGIN_JSON" | sed -n 's/.*"msg":"\([^"]*\)".*/\1/p')"
  echo "请设置 SMOKE_USER / SMOKE_PASS 为可用账号（默认可尝试 .env 中 ADMIN_*）"
  exit 1
fi
TOKEN=$(echo "$LOGIN_JSON" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p' | head -1)
test -n "$TOKEN" && echo "token ok (${#TOKEN} chars)"

echo "== me =="
curl -fsS "$BASE/api/auth/me" -H "Authorization: Bearer $TOKEN" | head -c 200
echo

echo "== sessions =="
curl -fsS "$BASE/api/auth/sessions" -H "Authorization: Bearer $TOKEN" | head -c 300
echo

echo "== sms status (public) =="
curl -fsS "$BASE/api/auth/sms/status" | head -c 200
echo

echo "OK"