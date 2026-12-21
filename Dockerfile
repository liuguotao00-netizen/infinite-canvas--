# syntax=docker/dockerfile:1.7
# 没烦恼创作生产镜像：多阶段构建 Vite SPA 与 Go 后端（server/migrate/支付插件），
# 运行阶段以非 root 用户启动，先迁移或由 Compose 独立 migrate 服务完成迁移。

# ---------- 前端构建 ----------
FROM oven/bun:1.3.14 AS web-build

WORKDIR /app/web
# 统一使用 web/bun.lock；禁止回退 pnpm/npm。
COPY web/package.json web/bun.lock ./
RUN --mount=type=cache,target=/root/.bun/install/cache \
    bun install --frozen-lockfile --cache-dir=/root/.bun/install/cache
COPY VERSION /app/VERSION
COPY CHANGELOG.md /app/CHANGELOG.md
COPY web ./
RUN bun run build

# ---------- 后端与插件可执行体构建 ----------
# Go 版本必须与根目录 go.mod 的 go 指令一致（1.26）。
FROM golang:1.26-alpine AS api-build

WORKDIR /app
# 纯 Go 构建（SQLite 使用 modernc 纯 Go 驱动），禁用工具链自动下载，避免版本漂移。
ENV CGO_ENABLED=0 \
    GOTOOLCHAIN=local
# 允许通过 --build-arg 指定模块代理（默认官方 proxy，受限网络环境可切镜像），GOSUMDB 跟随代理配置保持默认校验。
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
ARG TARGETOS=linux
ARG TARGETARCH=amd64

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY internal ./internal
COPY cmd ./cmd
COPY payment-sdk ./payment-sdk
COPY payment-plugins ./payment-plugins

# 构建主服务、迁移工具以及支付 RPC 插件可执行体。
RUN --mount=type=cache,target=/root/.cache/go-build \
    set -eu; \
    for cmd in server migrate payment-alipay payment-wechat; do \
      GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath -ldflags="-s -w" -o "/out/$cmd" "./cmd/$cmd"; \
    done

# ---------- 运行镜像 ----------
FROM debian:bookworm-slim AS runtime

WORKDIR /app

# ca-certificates：HTTPS 上游/对象存储；curl：HEALTHCHECK 探针；tzdata：日志与定时任务本地时区。
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system app \
    && useradd --system --gid app --home-dir /app --shell /usr/sbin/nologin app

COPY VERSION /app/VERSION
COPY CHANGELOG.md /app/CHANGELOG.md
COPY --from=api-build /out/server /app/server
COPY --from=api-build /out/migrate /app/migrate
# 支付插件解析规则：优先 server 同目录，其次 server 同目录/bin。
COPY --from=api-build /out/payment-alipay /app/bin/payment-alipay
COPY --from=api-build /out/payment-wechat /app/bin/payment-wechat
COPY --from=web-build /app/web/dist /app/web/dist
# 官方协议/支付插件包目录（.yingce-plugin），与 CANVAS_OFFICIAL_PLUGIN_DIR 对齐。
COPY plugin-packages /app/plugin-packages
COPY docker-entrypoint.sh /app/docker-entrypoint.sh

RUN chmod +x /app/docker-entrypoint.sh /app/server /app/migrate /app/bin/payment-alipay /app/bin/payment-wechat \
    && mkdir -p /app/data \
    && chown -R app:app /app

ENV WEB_DIST_DIR=/app/web/dist \
    DATA_DIR=/app/data \
    CANVAS_OFFICIAL_PLUGIN_DIR=/app/plugin-packages \
    PAYMENT_PLUGIN_PACKAGES_DIR=/app/plugin-packages \
    PORT=3000 \
    GIN_MODE=release

USER app

EXPOSE 3000

# 存活探针只检查进程与 HTTP；就绪探针 /readyz 检查数据库/Redis/迁移版本。
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
    CMD curl -fsS "http://127.0.0.1:${PORT}/readyz" >/dev/null || exit 1

ENTRYPOINT ["/app/docker-entrypoint.sh"]
