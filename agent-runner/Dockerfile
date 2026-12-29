# syntax=docker/dockerfile:1.7
# 独立 Agent Node/Pi 运行时镜像。
# 与 Go 主服务彻底分离，支持独立内存/CPU/PID 配额。
# 注意：活跃子进程句柄（activeRuns）与 POST /v1/runs/:id/cancel 绑定在实例进程内存内，
# 推荐单副本部署；如需多副本扩容，必须在负载均衡层按 runId 配置粘性会话路由。

FROM node:22-alpine

# 仅保留 TLS 根证书；HEALTHCHECK 直接使用 Node 22 内置 fetch，无需额外安装 wget。
RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S app -G app

WORKDIR /app
COPY agent-runtime/pi/package.json agent-runtime/pi/package-lock.json /app/agent-runtime/pi/
RUN npm ci --omit=dev --ignore-scripts --no-audit --no-fund --prefix /app/agent-runtime/pi
COPY agent-runtime/pi/agent-runtime.mjs /app/agent-runtime/pi/agent-runtime.mjs
COPY agent-runtime/pi/lib /app/agent-runtime/pi/lib
COPY agent-runner/package.json agent-runner/server.mjs agent-runner/run-directories.mjs agent-runner/session-admission.mjs /app/
# /app 下全部脚本与只读依赖归属 root:app 只读（目录 0550 / 文件 0440）；仅单 Run 临时运行目录归属 app:app（0700）。
RUN chown -R root:app /app \
    && find /app -type d -exec chmod 0550 {} + \
    && find /app -type f -exec chmod 0440 {} + \
    && mkdir -p /tmp/mfncanvas-agent-runs \
    && chown app:app /tmp/mfncanvas-agent-runs \
    && chmod 0700 /tmp/mfncanvas-agent-runs

ENV NODE_ENV=production \
    AGENT_RUNNER_RUNTIME=/app/agent-runtime/pi/agent-runtime.mjs \
    PORT=8081

USER app
EXPOSE 8081
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=3 \
    CMD node -e "fetch('http://127.0.0.1:' + (process.env.PORT || 8081) + '/healthz').then(r => process.exit(r.ok ? 0 : 1)).catch(() => process.exit(1))"
CMD ["node", "server.mjs"]
