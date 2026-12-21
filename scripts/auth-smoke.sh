#!/usr/bin/env bash
# 认证链路冒烟测试（需后端已启动、Redis 可用）
set -euo pipefail

BASE="${BASE_URL:-http://127.0.0.1:8080}"
USER="${SMOKE_USER:-admin}"
PASS="${SMOKE_PASS:-}"
if [ -z "$PASS" ]; then
  echo "请设置 SMOKE_PASS 为可用账号密码（可尝试 .env 中 ADMIN_PASSWORD）" >&2
  exit 1
fi
DEVICE="${SMOKE_DEVICE:-smoke-test-device}"
COOKIE_JAR="$(mktemp)"
trap 'rm -f "$COOKIE_JAR"' EXIT

echo "== health/ready =="
curl -fsS "$BASE/healthz" | head -c 80
echo
curl -fsS "$BASE/readyz" | head -c 120
echo

echo "== csrf reject (login without Origin/Referer must be 403) =="
CSRF_CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/api/auth/login" -H 'Content-Type: application/json' -d '{}')
if [ "$CSRF_CODE" != "403" ]; then
  echo "CSRF 校验失败：无 Origin/Referer 登录返回 $CSRF_CODE（期望 403）" >&2
  exit 1
fi

echo "== captcha (login) =="
CAPTCHA_JSON=$(curl -fsS "$BASE/api/auth/captcha?scene=login")
CAPTCHA_ID=$(echo "$CAPTCHA_JSON" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p' | head -1)
test -n "$CAPTCHA_ID" && echo "captcha id: $CAPTCHA_ID"

echo "== login =="
LOGIN_JSON=$(curl -fsS -c "$COOKIE_JAR" -X POST "$BASE/api/auth/login" \
  -H 'Content-Type: application/json' \
  -H "Origin: $BASE" \
  -H "Referer: $BASE/" \
  -d "{\"username\":\"$USER\",\"password\":\"$PASS\",\"deviceId\":\"$DEVICE\"}")
LOGIN_CODE=$(echo "$LOGIN_JSON" | grep -o '"code":[0-9]*' | head -1 | cut -d: -f2)
if [ "${LOGIN_CODE:-1}" != "0" ]; then
  echo "登录失败: $(echo "$LOGIN_JSON" | grep -o '"msg":"[^"]*"' | head -1)"
  echo "请设置 SMOKE_USER / SMOKE_PASS 为可用账号（默认可尝试 .env 中 ADMIN_*）"
  exit 1
fi
test -s "$COOKIE_JAR" && echo "cookie ok"

echo "== me =="
curl -fsS -b "$COOKIE_JAR" "$BASE/api/auth/me" | head -c 200
echo

echo "== sessions =="
curl -fsS -b "$COOKIE_JAR" "$BASE/api/auth/sessions" | head -c 300
echo

echo "== sms status (public) =="
curl -sS "$BASE/api/auth/sms/status?requestId=smoke-nonexistent" | head -c 200
echo

echo "== logout =="
curl -fsS -b "$COOKIE_JAR" -c "$COOKIE_JAR" -X POST "$BASE/api/auth/logout" \
  -H "Origin: $BASE" -H "Referer: $BASE/" | head -c 120
echo

echo "OK"