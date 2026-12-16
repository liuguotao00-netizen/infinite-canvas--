# 构建 Vite 前端静态产物。
FROM oven/bun:1.3.14 AS web-build

WORKDIR /app/web
COPY web/package.json web/bun.lock ./
RUN --mount=type=cache,target=/root/.bun/install/cache bun install --frozen-lockfile --cache-dir=/root/.bun/install/cache
COPY VERSION /app/VERSION
COPY CHANGELOG.md /app/CHANGELOG.md
COPY web ./
RUN bun run build

# 构建 Go 后端入口。
FROM golang:1.25-alpine AS api-build

WORKDIR /app
ENV GOTOOLCHAIN=auto
COPY go.mod go.sum ./
COPY internal ./internal
COPY cmd ./cmd
COPY payment-sdk ./payment-sdk
COPY payment-plugins ./payment-plugins
# go.mod / 依赖要求 >=1.26：在 1.25 镜像内由 auto 自动下载工具链
RUN go env -w GOTOOLCHAIN=auto && go version && go build -o /server ./cmd/server

FROM debian:bookworm-slim

WORKDIR /app
COPY VERSION /app/VERSION
COPY CHANGELOG.md /app/CHANGELOG.md
COPY --from=api-build /server /app/server
COPY docker-entrypoint.sh /app/docker-entrypoint.sh
RUN chmod +x /app/docker-entrypoint.sh
COPY --from=web-build /app/web/dist /app/web/dist
ENV WEB_DIST_DIR=/app/web/dist
ENV PORT=3000
ENV PROMPT_DATA_DIR=/app/data/prompts
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/*
RUN mkdir -p /app/data/prompts

EXPOSE 3000
CMD ["/app/docker-entrypoint.sh"]
