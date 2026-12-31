# 没烦恼创作（mfncanvas）权威命令入口（极薄封装，无额外隐藏逻辑）
.PHONY: fmt check test test-race web-check web-test web-build edge-test e2e-list

GO_DIRS := cmd internal mfn-bridge payment-sdk payment-plugins
RACE_PKGS := \
	./internal/bootstrap/... \
	./internal/platform/... \
	./internal/transport/middleware/... \
	./internal/modules/agent/... \
	./internal/modules/bridge/... \
	./internal/modules/billing/... \
	./internal/modules/generation/... \
	./internal/modules/workflows/... \
	./internal/modules/storage/... \
	./internal/modules/canvas/... \
	./internal/modules/payment/... \
	./internal/modules/admin/... \
	./internal/modules/users/... \
	./internal/modules/auth/... \
	./internal/modules/channels/...

# 格式化全部 Go 源码（排除 macOS AppleDouble 文件）
fmt:
	find $(GO_DIRS) -name '*.go' -not -name '._*' -print0 | xargs -0 gofmt -w

# Go 静态检查：格式校验、go vet、全量编译与架构门禁
check:
	@unformatted=$$(find $(GO_DIRS) -name '*.go' -not -name '._*' -print0 | xargs -0 gofmt -l); \
	if [ -n "$$unformatted" ]; then \
		echo "以下 Go 文件未 gofmt："; \
		echo "$$unformatted"; \
		exit 1; \
	fi
	go vet ./...
	go build ./...
	go test -count=1 ./internal/archtest

# Go 全量单元测试
test:
	go test -count=1 ./...

# Go 核心并发包竞态检测
test-race:
	go test -race -count=1 $(RACE_PKGS)

# 前端类型检查与依赖边界门禁
web-check:
	cd web && bun run typecheck && bun run check:boundaries && bun run test:boundaries

# 前端单元测试
web-test:
	cd web && bun run test:run

# 前端生产构建
web-build:
	cd web && bun run build

# 边缘子系统测试（mfn-bridge / mfn-bridge-desktop / agent-runtime / agent-runner）
edge-test:
	(cd mfn-bridge && go vet ./... && staticcheck -checks U1000 ./... && test -z "$$(deadcode -test -filter='^mfncanvas/bridge/' ./...)" && go test -race -count=1 ./...)
	(cd mfn-bridge-desktop && bun run build && cargo check --manifest-path src-tauri/Cargo.toml --locked)
	(cd agent-runtime/pi && node --test test/*.test.mjs)
	(cd agent-runner && node --test *.test.mjs)

# 列出 Playwright E2E 用例清单（不启动服务）
e2e-list:
	cd web && bun x playwright test --list
