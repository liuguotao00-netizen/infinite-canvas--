# ADR 0005：运行时生命周期、依赖注入与可观测性

## 背景
任务调度、实时连接、插件运行时和缓存状态不能依赖包级全局变量，否则无法隔离实例、优雅关停和复现测试问题。panic 请求、日志敏感信息、指标鉴权与就绪检查也必须纳入统一运行时约束。

## 决策
- 所有运行状态归服务实例持有：任务调度、实时 Hub、限流器、媒体并发、日志清理、存储容量、插件中心、出站连接池、数据库与 Redis 客户端均由 `bootstrap` 按无环不可变顺序显式构造并注入；禁止包级可变缓存/延迟绑定 service 指针/包级 `init` 副作用（`internal/archtest` 零容忍强制，已彻底删除旧 `baseline.txt` 豁免脚手架）。
- **Lifecycle 并发安全、全协程 panic 恢复、分段优雅关停与多实例咨询锁**：`bootstrap/lifecycle.go` 以显式 mutex + 活跃任务计数 + 关闭标志 + 通知实现 `GoTask`/`GoWorker`；全仓后台 Worker、协程与 `/readyz` 探针统一接入 `observability.RecoverGoroutine`（脱敏记录堆栈并递增白名单组件计数指标 `mfncanvas_goroutine_panics_total`，`GoWorker` 遇 panic 带指数退避安全拉起直至 `ctx.Done()`），未托管裸 `go` 语句由 `TestNoUnmanagedGoroutines` 零容忍拦截。优雅关停采用**分段独立预算**（默认 `SHUTDOWN_TIMEOUT_SECONDS=35`，匹配容器 `stop_grace_period: 45s`）：① 立即标记 `/readyz` 503 摘流；② 关闭独立 `sseShutdownCh` 通知所有活跃 SSE 长流体面退出（**严禁在 `http.Server` 上设置 `BaseContext`**，保障在途普通 HTTP 写请求的上下文不被误杀）；③ 14s 独立预算排空 HTTP Server（默认总和 35s 按 40%/25%/35% 切分）；④ 9s 独立预算调用 `agentService.Close` 优雅停止活跃 Run、子进程与共享 Bridge Server；⑤ 12s 独立预算等待全部 Worker 退出，并释放 `VideoAnalyses` 等资源。多实例部署下，7 个周期 Worker（`billing-reconcile`/`task-content-cleanup`/`api-log-cleanup`/`payment`/`storage-capacity`/`upload-cleanup`/`workflow-prepared-recovery`）统一经 `database.TryWithAdvisoryLock` 在 PG 独占连接上使用会话级非阻塞咨询锁互斥。
- 后台 worker 统一接收 `context.Context`，支持取消和等待退出；任务执行 ctx 与 worker 生命周期 ctx 分离（关停不写业务 `cancelled`）；`logs`/`storage` 调度器 `Stop` 使用带超时的等待，cron 回调接收 ctx 并在取消时尽快退出。
- 沙箱/出站统一走 `platform/outbound`：普通上游、内部服务（`NewInternalServiceClient` 禁用重定向与外部代理隔离）、MCP、SOCKS/HTTP 代理分别执行 DNS 本地解析、全地址策略校验与 IP 直连（保留 SNI/Host），支持 `host:port`/IPv6；MCP 白名单 `MCP_ALLOWED_PRIVATE_HOSTS` 独立于普通上游 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS`；TUN fake-IP 明确不支持（需显式私网白名单）。
- **中间件顺序与统一分布式限流**：固定顺序 `RequestID → AccessLog → Metrics → Recover → CORS → CSRF`：panic 请求仍进入访问日志与 500 指标，`Recover` 输出统一 500 JSON 错误信封；认证在路由组挂载，存储只读拦截在写路由组（放行取消与查询）；基于 `redis_rate` 的 `internal/platform/ratelimit` 为认证、验证码、改密（`auth_password_setup`）、支付回调、兑换、代理、上传、任务、Agent Run、工作流提交与日志导出提供统一分层限流（拒绝计数上报 `mfncanvas_http_rate_limited_total`）。
- **日志**：统一结构化 slog（json/text），访问日志只记录路由模板 `c.FullPath()`、请求 ID/Trace ID、状态、耗时与字节数，不记录原始 URL/query（避免分享 token 泄漏）；错误字符串统一做 URL userinfo、Bearer Token 与常见密钥参数脱敏（`error`/`err` 属性也覆盖）；不打印完整 DSN/密钥。
- **指标与探针（全部 46 个 Prometheus 业务指标）**：`/healthz` 仅进程存活；`/readyz` 仅检查主站核心依赖：数据库、Redis、迁移版本（30s 缓存）、存储目录可写、worker 与关停状态（共享带超时的 checkCtx，失败返回 503），**已解耦独立 `agent_runner`**（独立 runner 改为后台每 15s 探活更新 `mfncanvas_agent_runner_up` 与原子降级状态，避免 runner 瞬断触发 K8s/LB 摘流整个主站）；`/metrics` 在生产要求 `METRICS_TOKEN`（≥16 位，常量时间比较，无/错 Token 返回 401）。Prometheus `method` 标签白名单化（7 种标准方法，其余归一 `"OTHER"`），`agent_tool_policy_rejections_total` 按工具目录白名单归一防止高基数。所有指标注册在实例独立 `prometheus.Registry`（见 `internal/platform/observability/metrics.go`，附带 Go/Process collector，不使用全局默认注册表），只保留并真实采集以下 **46 个指标（24 通用 + 22 Agent）**：
  - **通用与平台/任务/存储/账务/运维指标（24 个）**：
    - `http_requests_total{method,route,status}`
    - `http_request_duration_seconds{method,route,status}`
    - `http_inflight_requests`
    - `mfncanvas_http_rate_limited_total{rule}`（HTTP 429 限流拒绝计数）
    - `mfncanvas_payment_anomalies_open`（待人工处理的支付异常数）
    - `mfncanvas_billing_orders_uncertain`（待人工核对的 `uncertain` 账单数）
    - `mfncanvas_ws_active_connections`（活跃 WebSocket 实时连接数）
    - `mfncanvas_agent_runner_up`（独立 Agent Runner 后台探活状态 1/0）
    - `mfncanvas_storage_capacity_exceeded`（启用中对象存储容量超限告警 1/0）
    - `worker_running{worker}`
    - `worker_tasks_total{worker,result}`
    - `worker_task_duration_seconds{worker}`
    - `worker_pending_items{queue}`（`task_billing_reconcile` / `task_content_cleanup`）
    - `task_state_transitions_total{type,from,to}`
    - `task_create_results_total{result}`（`created` / `replayed` / `idempotency_conflict` / `error`，业务校验失败不计入 `error`）
    - `task_cleanup_results_total{kind,result}`（`draft` / `hidden_task` / `resource` × `deleted` / `retained` / `failed` / `skipped`）
    - `billing_review_actions_total{action,outcome}`（`reconcile` / `settle` / `refund` / `restore_charge` / `restore_waive`）
    - `storage_operations_total{provider,operation,result}`
    - `storage_job_backlog{kind,status}`
    - `api_log_drops_total{reason}`
    - `plugin_reload_total{result}`
    - `readiness_check_failures_total{check}`
    - `db_ping_failures_total{database}`
    - `mfncanvas_goroutine_panics_total{component}`（后台协程 panic 捕获计数，按白名单组件归一）
  - **Agent 运行时、策略、记忆、工具纠偏与审批恢复指标（22 个）**：
    - `agent_runs_total{status}`
    - `agent_runs_active{status}`
    - `agent_run_transitions_total{status}`
    - `agent_tool_calls_total{tool,result}`
    - `agent_node_starts_total{result,reason}`
    - `agent_recovery_runs_total{result}`
    - `agent_cleanup_runs_total{result}`
    - `agent_lease_takeovers_total{result}`
    - `agent_bridge_request_duration_seconds{endpoint,result}`
    - `agent_sse_connections`
    - `agent_budget_rejections_total{kind}`
    - `agent_tool_policy_read_failures_total{boundary}`
    - `agent_tool_policy_rejections_total{tool,reason}`
    - `agent_tool_policy_conflicts_total`
    - `agent_memory_actions_total{action,result}`
    - `agent_tool_outcomes_total{outcome}`
    - `agent_tool_error_classes_total{class}`
    - `agent_tool_corrections_total{status}`
    - `agent_tool_replays_total{result}`
    - `agent_waitings_total{kind,result}`
    - `agent_approval_decisions_total{actor,decision}`
    - `agent_recovery_conflicts_total{reason}`
- **运行时组件**：插件热变更统一采用 `pluginruntime.Center` 两阶段原子切换原语（`StageInstall`/`StageUninstall`/`StageSetEnabled`/`StagePublishDeclarativeProtocol` → `CommitPlan` → 短 PG 事务写状态+审计，失败单锁 `RestoreRecord` 回滚，彻底移出 PG 事务），声明式插件持久化至 PG 权威表（`plugin_registry_entries`/`plugin_package_blobs`）+ 不可变 `unpacked/<sha256>/` 本地解包目录 + Redis 广播（`plugin-cluster-sync`）全集群同步；生产禁止通过 HTTP 上传含可执行载荷的支付插件；支付插件注册表在全部验证通过后才提交 Provider（部分失败不残留）；视频模型预设改为 `PresetCatalog` 实例（bootstrap 构造一次解析嵌入 JSON，查询返回深拷贝）；`provider_task_recovery` 等后台路径不吞错误，领取错误返回/记录指标；`settings` JSON 解析错误显式返回。

## 结果
前后端架构门禁均为零基线豁免（`internal/archtest` 无 `baseline.txt`，新增违规即红灯）；`go test -race` 在真实 PostgreSQL 隔离 schema 下覆盖并发隔离、关停与生命周期；panic 请求有 500 指标/访问日志且分享路径不泄露 token；全部 **46 个**真实采集指标均进入 `/metrics`。
