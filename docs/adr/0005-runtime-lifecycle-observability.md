# ADR 0005：运行时生命周期、依赖注入与可观测性

## 背景
任务调度、实时连接、插件运行时和缓存状态不能依赖包级全局变量，否则无法隔离实例、优雅关停和复现测试问题。panic 请求、日志敏感信息、指标鉴权与就绪检查也必须纳入统一运行时约束。

## 决策
- 所有运行状态归服务实例持有：任务调度、实时 Hub、限流器、媒体并发、日志清理、存储容量、插件中心、出站连接池、数据库与 Redis 客户端均由 `bootstrap` 显式构造并注入；禁止包级可变缓存/延迟绑定 service 指针/包级 `init` 副作用（archtest 基线为空，只减不增）。
- **Lifecycle 并发安全**：`bootstrap/lifecycle.go` 以显式 mutex + 活跃任务计数 + 关闭标志 + 通知实现 `GoTask`/`GoWorker`；`Shutdown` 先置关闭标志禁止新任务，再取消根 ctx、等待活跃任务，退出超时记录未退出 worker/任务，不误报成功；`storage` 等异步任务接收并传播 ctx。移除未使用 `ErrAlreadyRunning`。
- 后台 worker 统一接收 `context.Context`，支持取消和等待退出；任务执行 ctx 与 worker 生命周期 ctx 分离（关停不写业务 `cancelled`）；`logs`/`storage` 调度器 `Stop` 使用带超时的等待，cron 回调接收 ctx 并在取消时尽快退出。
- 沙箱/出站统一走 `platform/outbound`：普通上游、MCP、SOCKS/HTTP 代理分别执行 DNS 本地解析、全地址策略校验与 IP 直连（保留 SNI/Host），支持 `host:port`/IPv6；MCP 白名单 `MCP_ALLOWED_PRIVATE_HOSTS` 独立于普通上游 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS`；TUN fake-IP 明确不支持（需显式私网白名单）。
- **中间件顺序**固定为 `RequestID → AccessLog → Metrics → Recover → CORS → CSRF`：panic 请求仍进入访问日志与 500 指标，`Recover` 输出统一 500 JSON 错误信封；认证在路由组挂载，存储只读拦截在写路由组。
- **日志**：统一结构化 slog（json/text），访问日志只记录路由模板 `c.FullPath()`、请求 ID/Trace ID、状态、耗时与字节数，不记录原始 URL/query（避免分享 token 泄漏）；错误字符串统一做 URL userinfo、Bearer Token 与常见密钥参数脱敏（`error`/`err` 属性也覆盖）；不打印完整 DSN/密钥。
- **指标与探针**：`/healthz` 仅进程存活；`/readyz` 检查数据库、Redis、迁移版本、worker 与关停状态（共享带超时的 checkCtx，超时后不再启动未受控 goroutine，失败返回 503）；`/metrics` 在生产要求 `METRICS_TOKEN`（≥16 位，常量时间比较，无/错 Token 返回 401）。只保留并真实采集实际业务指标：`http_requests_total`、`http_request_duration_seconds`、`http_inflight_requests`、`worker_running`、`worker_tasks_total`、`worker_task_duration_seconds`、`worker_pending_items`、`task_state_transitions_total`、`task_create_results_total`、`task_cleanup_results_total`、`billing_review_actions_total`、`storage_operations_total`、`storage_job_backlog`、`api_log_drops_total`、`plugin_reload_total`、`readiness_check_failures_total`、`db_ping_failures_total`；未采集指标不得注册，指标实例经 bootstrap 注入，不使用 Prometheus 全局注册表。`task_create_results_total` 按 `result=created/replayed/idempotency_conflict/error` 在创建入口记录，业务校验失败不计入 `error`；`billing_review_actions_total` 按 `action=reconcile/settle/refund/restore_charge/restore_waive` 与固定 `outcome` 记录，错误结果只用 `failed`；`task_cleanup_results_total` 按 `kind=draft/hidden_task/resource` 与 `result=deleted/retained/failed/skipped` 记录；`worker_pending_items` 由 `billing-reconcile` 与 `task-content-cleanup` 每轮用已有候选查询数量更新，队列标签仅为 `task_billing_reconcile`/`task_content_cleanup`。
- **运行时组件**：支付插件注册表在全部验证通过后才提交 Provider（部分失败不残留）；视频模型预设改为 `PresetCatalog` 实例（bootstrap 构造一次解析嵌入 JSON，查询返回深拷贝）；`provider_task_recovery` 等后台路径不吞错误，领取错误返回/记录指标；`settings` JSON 解析错误显式返回。

## 结果
`internal/archtest/baseline.txt` 保持清零（新增违规拒绝写入基线，CI 禁止更新）；`go test -race ./internal/bootstrap ./internal/modules/logs ./internal/modules/storage ./internal/modules/generation ./internal/modules/channels` 覆盖并发隔离、关停与生命周期；panic 请求有 500 指标/访问日志且分享路径不泄露 token；只有真实采集项进入 `/metrics`。
