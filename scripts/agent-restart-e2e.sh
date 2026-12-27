#!/usr/bin/env bash
# 隔离真实进程重启恢复 E2E：PostgreSQL + Redis + 真实 Go 服务。
# 覆盖两条完整重启恢复链路：
#   1. Codex 外部等待表单调用：登记等待 → 提交答案 → SIGTERM 停服 → 同库重启 → 读取可继续状态并 claim/complete 严格恢复一次；
#   2. API Agent Run：配置文本渠道与模型 → 发起 API Run → 通过真实共享 Bridge 持久化 session_snapshot →
#      SIGTERM 优雅停服释放租约 → 新实例同库重启由 RunRecoveryWorker 自动接管并还原 sessionJsonl → 完成终态与 SSE run_completed。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/mfncanvas-agent-restart-e2e.XXXXXX")"
DATA_DIR="${WORK_DIR}/data"
DB_DSN="${AGENT_RESTART_E2E_DATABASE_DSN:-postgres://postgres:postgres@127.0.0.1:5432/infinite_canvas_restart_e2e?sslmode=disable}"
SERVER_LOG="${WORK_DIR}/server.log"
SERVER_PID=""
REDIS_PID=""
PORT="${AGENT_RESTART_E2E_PORT:-3321}"
REDIS_PORT="${AGENT_RESTART_REDIS_PORT:-6398}"
BASE="http://127.0.0.1:${PORT}"
COOKIE_JAR="${WORK_DIR}/cookies.txt"
CLEANUP_DONE=0

# 优雅停止后端进程：先发 SIGTERM，超时后自动升级 SIGKILL，防止停服僵死。
stop_server() {
  if [[ -z "$SERVER_PID" ]]; then
    return 0
  fi
  if kill -0 "$SERVER_PID" 2>/dev/null; then
    kill -TERM "$SERVER_PID" 2>/dev/null || true
    local waited=0
    local max_wait="${AGENT_RESTART_STOP_TIMEOUT_TENTHS:-100}"
    while kill -0 "$SERVER_PID" 2>/dev/null; do
      if (( waited >= max_wait )); then
        echo "警告：后端进程 (PID=${SERVER_PID}) 优雅停服超时，升级发送 SIGKILL" >&2
        kill -KILL "$SERVER_PID" 2>/dev/null || true
        break
      fi
      sleep 0.1
      waited=$((waited + 1))
    done
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  SERVER_PID=""
}

stop_redis() {
  if [[ -z "$REDIS_PID" ]]; then
    return 0
  fi
  if kill -0 "$REDIS_PID" 2>/dev/null; then
    kill -TERM "$REDIS_PID" 2>/dev/null || true
    local waited=0
    while kill -0 "$REDIS_PID" 2>/dev/null; do
      if (( waited >= 30 )); then
        kill -KILL "$REDIS_PID" 2>/dev/null || true
        break
      fi
      sleep 0.1
      waited=$((waited + 1))
    done
    wait "$REDIS_PID" 2>/dev/null || true
  fi
  REDIS_PID=""
}

# 清理函数使用哨兵变量并解除 trap，避免收到 INT/TERM 后 exit 再次触发 EXIT 造成重入。
cleanup() {
  local status="${1:-$?}"
  if [[ "$CLEANUP_DONE" == "1" ]]; then
    return 0
  fi
  CLEANUP_DONE=1
  trap - EXIT INT TERM
  stop_server
  stop_redis
  rm -rf "$WORK_DIR"
  exit "$status"
}
trap 'cleanup $?' EXIT
trap 'cleanup 130' INT
trap 'cleanup 143' TERM

random_secret() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 32
  else
    python3 -c 'import secrets; print(secrets.token_hex(32))'
  fi
}

# 真实 Redis 协议级探活：优先使用 redis-cli ping，缺失时通过 TCP 发送 RESP PING 并断言返回 +PONG。
redis_ping() {
  local addr="$1"
  local host="${addr%:*}"
  local port="${addr##*:}"
  if command -v redis-cli >/dev/null 2>&1; then
    [[ "$(redis-cli -h "$host" -p "$port" ping 2>/dev/null || true)" == "PONG" ]]
    return $?
  fi
  python3 - "$host" "$port" <<'PY'
import socket
import sys

host, port = sys.argv[1], int(sys.argv[2])
try:
    with socket.create_connection((host, port), timeout=1.0) as sock:
        sock.settimeout(1.0)
        sock.sendall(b"*1\r\n$4\r\nPING\r\n")
        resp = sock.recv(64)
    sys.exit(0 if resp.startswith(b"+PONG") else 1)
except OSError:
    sys.exit(1)
PY
}

wait_redis() {
  local addr="$1"
  for _ in $(seq 1 50); do
    if redis_ping "$addr"; then
      return 0
    fi
    if [[ -n "$REDIS_PID" ]] && ! kill -0 "$REDIS_PID" 2>/dev/null; then
      echo "临时 redis-server 提前退出：" >&2
      cat "${WORK_DIR}/redis.log" >&2 || true
      exit 1
    fi
    sleep 0.2
  done
  echo "Redis (${addr}) 就绪探测超时，未收到 PONG 响应" >&2
  [[ -f "${WORK_DIR}/redis.log" ]] && cat "${WORK_DIR}/redis.log" >&2 || true
  exit 1
}

wait_health() {
  for _ in $(seq 1 60); do
    if curl -fsS "${BASE}/healthz" >/dev/null 2>&1 && curl -fsS "${BASE}/readyz" >/dev/null 2>&1; then
      return 0
    fi
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then
      echo "后端进程提前退出：" >&2
      cat "$SERVER_LOG" >&2 || true
      exit 1
    fi
    sleep 0.5
  done
  echo "后端在超时时间内未就绪：" >&2
  cat "$SERVER_LOG" >&2 || true
  exit 1
}

# 使用参数数组调用 curl，避免字符串拼接与动态求值风险。
api() {
  local method="$1" path="$2" body="${3:-}"
  local curl_args=(-fsS -b "$COOKIE_JAR" -c "$COOKIE_JAR" -X "$method" "${BASE}${path}" -H "Origin: ${BASE}")
  if [[ -n "$body" ]]; then
    curl_args+=(-H 'Content-Type: application/json' -d "$body")
  fi
  curl "${curl_args[@]}"
}

# 安全提取 JSON 嵌套字段：按路径参数数组逐层索引，绝不动态求值。
# 注意：使用 -c 而非 heredoc，确保管道传入的 stdin 保留给 json.load(sys.stdin)。
json_field() {
  python3 -c '
import json
import sys

cur = json.load(sys.stdin)
for key in sys.argv[1:]:
    if isinstance(cur, list):
        cur = cur[int(key)]
    elif isinstance(cur, dict):
        cur = cur[key]
    else:
        raise KeyError(f"无法继续索引字段 {key!r}（当前类型为 {type(cur).__name__}）")
if cur is None:
    print("")
elif isinstance(cur, bool):
    print("true" if cur else "false")
else:
    print(cur)
' "$@"
}

# 检查必需工具。
command -v go >/dev/null 2>&1 || { echo "需要 go 工具链" >&2; exit 1; }
command -v curl >/dev/null 2>&1 || { echo "需要 curl" >&2; exit 1; }
command -v python3 >/dev/null 2>&1 || { echo "需要 python3" >&2; exit 1; }
command -v node >/dev/null 2>&1 || { echo "需要 node 运行 API Agent Run 恢复测试桩" >&2; exit 1; }

mkdir -p "$DATA_DIR"
if [[ -n "${AGENT_RESTART_E2E_REDIS_ADDR:-}" ]]; then
  export REDIS_ADDR="$AGENT_RESTART_E2E_REDIS_ADDR"
  wait_redis "$REDIS_ADDR"
else
  command -v redis-server >/dev/null 2>&1 || { echo "需要 redis-server 或设置 AGENT_RESTART_E2E_REDIS_ADDR" >&2; exit 1; }
  mkdir -p "${WORK_DIR}/redis"
  redis-server --port "$REDIS_PORT" --bind 127.0.0.1 --save "" --appendonly no --dir "${WORK_DIR}/redis" >"${WORK_DIR}/redis.log" 2>&1 &
  REDIS_PID=$!
  export REDIS_ADDR="127.0.0.1:${REDIS_PORT}"
  wait_redis "$REDIS_ADDR"
fi

# 写入零依赖 Node ESM 运行时桩：
# - 进程首次执行该 Run：经真实 Go 共享 Bridge (/event) 持久化 session_snapshot，写 phase1 哨兵文件后挂起等待 SIGTERM；
# - 进程重启被新实例接管恢复：强校验 req.sessionJsonl 完整还原了阶段 1 标记，再经真实 Bridge 发 assistant 消息并 settled。
RUNTIME_STUB="${WORK_DIR}/fake-agent-runtime.mjs"
cat > "$RUNTIME_STUB" <<'EOF'
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const workDir = path.dirname(fileURLToPath(import.meta.url));
const phase1File = path.join(workDir, "api-run-phase1.json");
const phase2File = path.join(workDir, "api-run-phase2.json");

function writeJsonAtomic(targetPath, data) {
  const tmpPath = `${targetPath}.${process.pid}.tmp`;
  fs.writeFileSync(tmpPath, JSON.stringify(data, null, 2), "utf8");
  fs.renameSync(tmpPath, targetPath);
}

async function postBridgeEvent(req, event) {
  const res = await fetch(`${req.bridgeUrl}/event`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Authorization: `Bearer ${req.bearerToken}`,
    },
    body: JSON.stringify({
      protocolVersion: req.protocolVersion || 1,
      runId: req.runId,
      event,
    }),
  });
  if (!res.ok) {
    const body = await res.text().catch(() => "");
    throw new Error(`Bridge /event 返回 HTTP ${res.status}: ${body}`);
  }
}

const chunks = [];
for await (const chunk of process.stdin) {
  chunks.push(chunk);
}
const rawInput = Buffer.concat(chunks).toString("utf8").trim();
const req = JSON.parse(rawInput);
const marker = `restart-e2e-persisted-session:${req.runId}`;

if (!fs.existsSync(phase1File)) {
  const snapshotLine = JSON.stringify({
    type: "session",
    version: 3,
    id: req.runId,
    timestamp: new Date().toISOString(),
    cwd: workDir,
    marker,
  });
  await postBridgeEvent(req, {
    type: "session_snapshot",
    sessionJsonl: snapshotLine,
  });
  writeJsonAtomic(phase1File, {
    runId: req.runId,
    bridgeUrl: req.bridgeUrl,
    marker,
  });
  // 等待主服务优雅停服下发 SIGTERM；保留兜底定时防止孤儿进程。
  const holdTimer = setTimeout(() => process.exit(0), 120_000);
  const onStop = () => {
    clearTimeout(holdTimer);
    process.exit(0);
  };
  process.on("SIGTERM", onStop);
  process.on("SIGINT", onStop);
} else {
  const phase1 = JSON.parse(fs.readFileSync(phase1File, "utf8"));
  const receivedSession = typeof req.sessionJsonl === "string" ? req.sessionJsonl : "";
  const firstLine = receivedSession.split(/\r?\n/).find((line) => line.trim() !== "") || "";
  let parsedHeader = null;
  try {
    parsedHeader = JSON.parse(firstLine);
  } catch {
    parsedHeader = null;
  }
  if (
    !parsedHeader ||
    parsedHeader.type !== "session" ||
    parsedHeader.version !== 3 ||
    parsedHeader.id !== req.runId ||
    !receivedSession.includes(phase1.marker)
  ) {
    process.stdout.write(
      `${JSON.stringify({
        type: "runtime_error",
        code: "session_not_restored",
        message: "重启恢复后未收到合法 v3 session header 或阶段 1 持久化的 sessionJsonl",
      })}\n`,
    );
    process.exit(1);
  }
  writeJsonAtomic(phase2File, {
    runId: req.runId,
    bridgeUrl: req.bridgeUrl,
    receivedSessionJsonl: receivedSession,
  });
  await postBridgeEvent(req, {
    type: "message_start",
    message: { role: "assistant" },
  });
  await postBridgeEvent(req, {
    type: "message_end",
    message: {
      role: "assistant",
      stopReason: "stop",
      content: [{ type: "text", text: "API Run 重启恢复完成" }],
    },
  });
  process.stdout.write(`${JSON.stringify({ type: "settled" })}\n`);
  process.exit(0);
}
EOF

export APP_ENV=development
export STORAGE_DRIVER=postgres
export DATABASE_DSN="$DB_DSN"
export DATA_DIR
export PORT
export WEB_DIST_DIR="${ROOT}/web/dist"
export CANVAS_OFFICIAL_PLUGIN_DIR="${ROOT}/plugin-packages"
export PAYMENT_PLUGIN_PACKAGES_DIR="${ROOT}/plugin-packages"
export JWT_SECRET="$(random_secret)"
export DATA_ENCRYPT_KEY="$(random_secret)"
export PUBLIC_BASE_URL="$BASE"
export ADMIN_USERNAME="admin"
export ADMIN_PASSWORD="Agent-Restart-E2E-2026"
export METRICS_TOKEN="$(random_secret)"
export LOG_LEVEL=error
export LOG_FORMAT=text
export AGENT_RUNTIME_DIR="$RUNTIME_STUB"
export AGENT_LEASE_TTL_SECONDS=5
export AGENT_LEASE_HEARTBEAT_SECONDS=2
export AGENT_RECOVERY_INTERVAL_SECONDS=1

cd "$ROOT"
go build -o "${WORK_DIR}/server" ./cmd/server
go build -o "${WORK_DIR}/migrate" ./cmd/migrate
"${WORK_DIR}/migrate" up >/dev/null
"${WORK_DIR}/migrate" status | grep -q 'current=1 latest=1'

start_server() {
  local instance_id="$1"
  AGENT_INSTANCE_ID="$instance_id" "${WORK_DIR}/server" >"$SERVER_LOG" 2>&1 &
  SERVER_PID=$!
  wait_health
}

RUN_STAMP="$(date +%s)-$$"
start_server "restart-e2e-node-1"

api POST /api/auth/login "{\"username\":\"admin\",\"password\":\"${ADMIN_PASSWORD}\"}" >/dev/null
CANVAS_ID="restart-e2e-${RUN_STAMP}"
api PATCH "/api/v1/canvas-projects/${CANVAS_ID}/operations" "{\"mutationId\":\"mut-${CANVAS_ID}\",\"operations\":[{\"type\":\"create_canvas\",\"id\":\"${CANVAS_ID}\",\"patch\":{\"title\":\"\\\"进程重启恢复\\\"\"}}]}" >/dev/null

# ==============================================================================
# 链路 1：Codex 外部等待表单调用重启恢复
# ==============================================================================
CONV="restart-conversation-${RUN_STAMP}"
PROPOSAL=$(api POST /api/v1/agent/work "{\"projectId\":\"${CANVAS_ID}\",\"conversationId\":\"${CONV}\",\"version\":0,\"runtime\":\"external\",\"execution\":\"restart-assistant\",\"callId\":\"restart-call\",\"fields\":[{\"id\":\"color\",\"label\":\"颜色\",\"kind\":\"single\",\"options\":[\"蓝色\",\"红色\"]}]}")
FORM_ID=$(printf '%s' "$PROPOSAL" | json_field data form id)
FORM_VERSION=$(printf '%s' "$PROPOSAL" | json_field data form version)
WORK_VERSION=$(printf '%s' "$PROPOSAL" | json_field data version)
WAITING_ID=$(printf '%s' "$PROPOSAL" | json_field data waiting id)

ANSWER=$(api POST /api/v1/agent/work/answer "{\"projectId\":\"${CANVAS_ID}\",\"conversationId\":\"${CONV}\",\"version\":${WORK_VERSION},\"waitingCallId\":\"${WAITING_ID}\",\"formId\":\"${FORM_ID}\",\"formVersion\":${FORM_VERSION},\"reject\":false,\"answers\":{\"color\":\"蓝色\"}}")
printf '%s' "$ANSWER" | json_field data waiting status | grep -q '^ready$'

# 真实进程停止并同库重启，验证等待调用与表单结果持久化。
stop_server
start_server "restart-e2e-node-2"

AFTER=$(api GET "/api/v1/agent/work?projectId=${CANVAS_ID}&conversationId=${CONV}")
printf '%s' "$AFTER" | python3 -c '
import json
import sys

d = json.load(sys.stdin)["data"]
assert d["form"]["state"] == "answered", d
assert d["waiting"]["status"] == "ready" and d["waiting"]["canResume"] is True, d
assert "resume" not in d["waiting"], d
'

CLAIM=$(api POST /api/v1/agent/work/resume "{\"projectId\":\"${CANVAS_ID}\",\"conversationId\":\"${CONV}\",\"waitingCallId\":\"${WAITING_ID}\",\"action\":\"claim\"}")
EPOCH=$(printf '%s' "$CLAIM" | python3 -c '
import json
import sys

w = json.load(sys.stdin)["data"]["waiting"]
assert w["resume"]["answers"]["color"] == "蓝色", w
assert w["resume"]["callId"] == "restart-call", w
print(w["resumeEpoch"])
')
DONE=$(api POST /api/v1/agent/work/resume "{\"projectId\":\"${CANVAS_ID}\",\"conversationId\":\"${CONV}\",\"waitingCallId\":\"${WAITING_ID}\",\"action\":\"complete\",\"resumeEpoch\":${EPOCH}}")
printf '%s' "$DONE" | json_field data waiting status | grep -q '^resumed$'

# ==============================================================================
# 链路 2：API Agent Run 真实进程重启与租约接管恢复
# ==============================================================================
PROTOCOLS_RESP=$(api GET "/api/admin/channels/models/bindable-protocols?capability=text")
TEXT_PROTOCOL=$(printf '%s' "$PROTOCOLS_RESP" | python3 -c '
import json
import sys

protocols = json.load(sys.stdin).get("data", {}).get("protocols") or []
preferred = ["openai-chat", "openai-chat-completions", "openai-responses"]
enabled_ids = [p.get("providerId", "") for p in protocols if p.get("enabled") and p.get("providerId")]
for target in preferred:
    if target in enabled_ids:
        print(target)
        sys.exit(0)
for pid in enabled_ids:
    if not pid.startswith("workflow"):
        print(pid)
        sys.exit(0)
raise SystemExit("未找到可用的 text 声明式协议")
')

CHANNEL_REMARK="agent-restart-e2e"
CHANNELS_RESP=$(api GET /api/admin/channels)
CHANNEL_EXISTING=$(printf '%s' "$CHANNELS_RESP" | python3 -c '
import json
import sys

remark = sys.argv[1]
channels = list(json.load(sys.stdin).get("data", {}).get("channels") or [])
for ch in channels:
    if ch.get("remark") == remark or ch.get("name") == "Restart E2E 文本渠道":
        print(f"{ch.get(\"id\", \"\")}\t{ch.get(\"updatedAt\", \"\")}")
        sys.exit(0)
' "$CHANNEL_REMARK")

if [[ -n "$CHANNEL_EXISTING" ]]; then
  IFS=$'\t' read -r CHANNEL_ID CHANNEL_UPDATED_AT <<< "$CHANNEL_EXISTING"
  CHANNEL_PATCH_BODY=$(python3 - "$CHANNEL_UPDATED_AT" "$CHANNEL_REMARK" <<'PY'
import json
import sys

expected_updated_at, remark = sys.argv[1], sys.argv[2]
print(json.dumps({
    "expectedUpdatedAt": expected_updated_at,
    "name": "Restart E2E 文本渠道",
    "apiFormat": "openai",
    "baseUrl": "https://api.openai.com/v1",
    "apiKey": "sk-restart-e2e-placeholder",
    "timeout": 60,
    "enabled": True,
    "remark": remark,
    "sortOrder": 0,
}, ensure_ascii=False))
PY
)
  api PATCH "/api/admin/channels/${CHANNEL_ID}" "$CHANNEL_PATCH_BODY" >/dev/null
else
  CHANNEL_CREATE_BODY=$(python3 - "$CHANNEL_REMARK" <<'PY'
import json
import sys

remark = sys.argv[1]
print(json.dumps({
    "name": "Restart E2E 文本渠道",
    "apiFormat": "openai",
    "baseUrl": "https://api.openai.com/v1",
    "apiKey": "sk-restart-e2e-placeholder",
    "timeout": 60,
    "enabled": True,
    "remark": remark,
    "sortOrder": 0,
}, ensure_ascii=False))
PY
)
  CREATED_CHANNEL=$(api POST /api/admin/channels "$CHANNEL_CREATE_BODY")
  CHANNEL_ID=$(printf '%s' "$CREATED_CHANNEL" | json_field data id)
fi
[[ -n "$CHANNEL_ID" ]] || { echo "创建或更新 Restart E2E 文本渠道失败：未获取到 channel id" >&2; exit 1; }

MODEL_KEY="restart-e2e-text-${RUN_STAMP}"
MODEL_CREATE_BODY=$(python3 - "$MODEL_KEY" "$TEXT_PROTOCOL" <<'PY'
import json
import sys

model_key, protocol = sys.argv[1], sys.argv[2]
payload = {
    "modelKey": model_key,
    "providerModelKey": model_key,
    "displayName": "Restart E2E 文本模型",
    "description": "进程重启恢复 E2E 专用文本模型",
    "capability": "text",
    "protocol": protocol,
    "enabled": True,
    "billingMode": "fixed_request",
    "capabilityConfig": {
        "version": 1,
        "text": {
            "streaming": True,
            "contextWindowTokens": 128000,
            "maxOutputTokens": 16384,
            "references": {"promptMaxChars": 32000},
        },
    },
    "priceTiers": [
        {
            "name": "默认",
            "billingMode": "fixed_request",
            "unitPriceMicrocredits": 0,
            "enabled": True,
            "priceConfigured": True,
        }
    ],
}
print(json.dumps(payload, ensure_ascii=False))
PY
)
api POST "/api/admin/channels/${CHANNEL_ID}/models" "$MODEL_CREATE_BODY" >/dev/null

API_CONV="restart-api-conversation-${RUN_STAMP}"
API_IDEM_KEY="restart-api-idem-${RUN_STAMP}"
CREATE_RUN_BODY=$(python3 - "$CANVAS_ID" "$API_CONV" "$CHANNEL_ID" "$MODEL_KEY" "$API_IDEM_KEY" <<'PY'
import json
import sys

project_id, conv_id, channel_id, model_key, idem_key = sys.argv[1:6]
print(json.dumps({
    "projectId": project_id,
    "conversationId": conv_id,
    "prompt": "验证 API Agent Run 跨进程重启恢复与会话快照持久化",
    "textChannelId": channel_id,
    "textModel": model_key,
    "idempotencyKey": idem_key,
}, ensure_ascii=False))
PY
)
CREATED_RUN=$(api POST /api/v1/agent/runs "$CREATE_RUN_BODY")
API_RUN_ID=$(printf '%s' "$CREATED_RUN" | json_field data run id)

# 等待阶段 1 运行时通过真实 Bridge 持久化 session_snapshot 并落盘哨兵文件。
PHASE1_READY=0
for _ in $(seq 1 60); do
  if [[ -f "${WORK_DIR}/api-run-phase1.json" ]]; then
    PHASE1_READY=1
    break
  fi
  sleep 0.2
done
if [[ "$PHASE1_READY" != "1" ]]; then
  echo "API Agent Run 未在超时内进入阶段 1（未写入 session_snapshot）：" >&2
  api GET "/api/v1/agent/runs/${API_RUN_ID}" >&2 || true
  cat "$SERVER_LOG" >&2 || true
  exit 1
fi

query_run_lease_owner() {
  local run_id="$1"
  if command -v psql >/dev/null 2>&1; then
    psql "$DB_DSN" -At -v ON_ERROR_STOP=1 -v run_id="$run_id" -c "SELECT COALESCE(lease_owner, '') FROM agent_runs WHERE id = :'run_id';"
    return 0
  fi
  local helper_src="${WORK_DIR}/query_lease_owner.go"
  if [[ ! -f "$helper_src" ]]; then
    cat > "$helper_src" <<'GOEOF'
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, os.Getenv("DATABASE_DSN"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer conn.Close(ctx)
	var owner string
	if err := conn.QueryRow(ctx, "SELECT COALESCE(lease_owner, '') FROM agent_runs WHERE id = $1", os.Args[1]).Scan(&owner); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(owner)
}
GOEOF
  fi
  go run "$helper_src" "$run_id"
}

RUNNING_SNAP=$(api GET "/api/v1/agent/runs/${API_RUN_ID}")
printf '%s' "$RUNNING_SNAP" | json_field data status | grep -q '^running$'
PHASE1_LEASE_OWNER="$(query_run_lease_owner "$API_RUN_ID" | tr -d '\r\n')"

# 真实进程优雅停服并切换新实例 ID 同库重启：验证 Run 不被误写 cancelled/failed，且由新实例自动抢占恢复完成。
stop_server
start_server "restart-e2e-node-3"

FINAL_SNAP=""
FINAL_STATUS=""
for _ in $(seq 1 60); do
  FINAL_SNAP=$(api GET "/api/v1/agent/runs/${API_RUN_ID}")
  FINAL_STATUS=$(printf '%s' "$FINAL_SNAP" | json_field data status)
  if [[ "$FINAL_STATUS" == "completed" || "$FINAL_STATUS" == "failed" || "$FINAL_STATUS" == "cancelled" ]]; then
    break
  fi
  sleep 0.5
done

if [[ "$FINAL_STATUS" != "completed" ]]; then
  echo "API Agent Run 重启后未恢复至 completed（实际状态：${FINAL_STATUS}）：" >&2
  printf '%s\n' "$FINAL_SNAP" >&2
  cat "$SERVER_LOG" >&2 || true
  exit 1
fi

PHASE2_LEASE_OWNER="$(query_run_lease_owner "$API_RUN_ID" | tr -d '\r\n')"

printf '%s' "$FINAL_SNAP" | python3 -c '
import json
import sys

snap = json.load(sys.stdin)["data"]
with open(sys.argv[1], "r", encoding="utf-8") as f:
    phase1 = json.load(f)
with open(sys.argv[2], "r", encoding="utf-8") as f:
    phase2 = json.load(f)
phase1_lease_owner = sys.argv[3]
phase2_lease_owner = sys.argv[4]

assert snap["status"] == "completed", snap
assert snap.get("finalText") == "API Run 重启恢复完成", snap
assert int(snap.get("latestEventSeq", 0)) >= 3, snap
assert phase1["runId"] == snap["id"] and phase2["runId"] == snap["id"], (phase1, phase2, snap)
assert phase1.get("bridgeUrl") and phase2.get("bridgeUrl"), (phase1, phase2)
assert phase1["bridgeUrl"] != phase2["bridgeUrl"], (phase1, phase2)
assert phase1_lease_owner == "restart-e2e-node-2", phase1_lease_owner
assert phase2_lease_owner == "restart-e2e-node-3", phase2_lease_owner
assert phase1["marker"] in phase2.get("receivedSessionJsonl", ""), (phase1, phase2)
first_line = next((line for line in phase2.get("receivedSessionJsonl", "").splitlines() if line.strip()), "")
header = json.loads(first_line)
assert header.get("type") == "session" and header.get("version") == 3 and header.get("id") == snap["id"], header
' "${WORK_DIR}/api-run-phase1.json" "${WORK_DIR}/api-run-phase2.json" "$PHASE1_LEASE_OWNER" "$PHASE2_LEASE_OWNER"

# 终态 Run 的 SSE 事件流应可完整回放并包含 run_completed 后自然结束。
SSE_OUT=$(curl -fsS --max-time 15 -b "$COOKIE_JAR" -H "Origin: ${BASE}" "${BASE}/api/v1/agent/runs/${API_RUN_ID}/events")
printf '%s' "$SSE_OUT" | python3 -c '
import sys

body = sys.stdin.read()
assert "event: run_snapshot" in body, body[:500]
assert "event: agent_event" in body, body[:500]
assert "\"run_completed\"" in body or "\"kind\":\"run_completed\"" in body, body[:1000]
assert "API Run 重启恢复完成" in body, body[:1000]
'

echo "agent restart E2E passed: external waiting call and API agent run both survived server restart and recovered"
