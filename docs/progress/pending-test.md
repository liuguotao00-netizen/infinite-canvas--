---
title: 待测试
description: 当前版本可测项、真实命令结果与未验证环境
---

# 待测试

本文档只记录**当前版本实际可测试/可验证**的变更项与真实执行证据，不夸大已执行范围。未在本机执行、本轮未跑或最新代码尚未通过的环境项明确标注，不与历史记录混用。

## 1. 本轮实际验证证据

以下命令在本机（macOS arm64，Go 1.26.0 / Bun）执行：

| 验证项 | 命令 | 结果 |
| --- | --- | --- |
| 后端格式化（全仓，只读查单/状态拆分前快照） | `gofmt -l cmd internal payment-plugins payment-sdk canvas-agent/native/comfy-bridge` | 无输出 |
| 后端静态检查（全仓，只读查单/状态拆分前快照） | `go vet ./...` | 通过（无输出） |
| 后端全量单测（只读查单/状态拆分前快照） | `go test -p 2 -count=1 ./...` | **通过**（exit 0；含 `internal/archtest` 23.225s、`internal/bootstrap` 27.423s、路由 golden/契约与 SQLite 物理 schema 测试） |
| 后端最新变更文件格式化 | `gofmt -l internal/bootstrap/billing_task_query.go internal/bootstrap/billing_task_query_test.go internal/bootstrap/http_billing.go internal/bootstrap/billing_bindings.go internal/bootstrap/bootstrap.go internal/modules/generation/application/task_query.go internal/modules/generation/application/task_query_test.go internal/modules/generation/service/task_query.go internal/modules/workflows/application/workflow_task_query.go internal/modules/workflows/application/workflow_task_query_test.go` | 无输出 |
| 后端受影响包静态检查（最新） | `go vet ./internal/bootstrap ./internal/modules/generation/... ./internal/modules/workflows/... ./internal/modules/billing/... ./internal/archtest ./internal/transport/router` | 通过（exit 0） |
| 后端受影响业务包测试（最新） | `go test -count=1 ./internal/bootstrap ./internal/modules/generation/application ./internal/modules/workflows/application ./internal/modules/generation/service ./internal/modules/billing/service ./internal/transport/router` | **通过**（bootstrap 17.476s、generation/application 5.550s、workflows/application 1.953s、generation/service 2.801s、billing/service 4.296s、router 2.829s） |
| WP14 可观测性收尾格式化 | `gofmt -l` 本轮变更 Go 文件 | 无输出 |
| WP14 可观测性收尾静态检查与构建 | `go vet` / `go build` `./internal/platform/observability ./internal/modules/generation/... ./internal/modules/billing/... ./internal/bootstrap ./internal/archtest` | 通过（exit 0） |
| WP14 可观测性收尾测试 | `go test -count=1 ./internal/platform/observability ./internal/modules/generation/... ./internal/modules/billing/... ./internal/bootstrap ./internal/archtest` | **通过**（observability 0.611s、generation/application 18.263s、billing/service 14.601s、bootstrap 46.152s、archtest 18.614s） |
| WP03/WP01 去业务化受影响包 | `gofmt -l` 受影响文件；`go test -count=1 ./internal/modules/channels/... ./internal/modules/generation/... ./internal/modules/workflows/... ./internal/modules/billing/... ./internal/bootstrap ./internal/archtest` | **通过**（含 bootstrap 19.462s、archtest 5.211s）。 |
| 后端架构/契约测试（最终） | `go test -p 2 -count=1 ./...` / `go test -count=1 ./internal/archtest` | **通过**（全量 Go 通过；含新增 `TestRepositoryNoCrossModuleServiceCalls`、305 路由 golden、契约与 SQLite 物理 schema） |
| 后端最终构建/静态检查 | `gofmt -l ...` / `go build ./...` / `go vet ./...` | 通过（格式无输出） |
| 前端类型检查 | `cd web && bun run typecheck` | 通过（`tsc --noEmit`） |
| 前端生产构建 | `cd web && bun run build` | 通过（`vite build` 完成 `✓ built in 43.35s`） |
| 前端边界自测 | `cd web && bun run test:boundaries` | 通过（18 个用例全部通过） |
| 前端边界检查 | `cd web && bun run check:boundaries` | 通过（扫描 862 个源文件，0 新增违规，0 静态循环，0 feature 级循环） |
| 前端单元测试（最终） | `cd web && bun run test:run` | **通过**：85 个测试文件、255 个用例全部通过（此前偶发超时用例复测通过） |
| 真实后端 Playwright E2E（最终） | `E2E_PORT=3100 E2E_BROWSER_CHANNEL=chrome bash scripts/run-e2e.sh` | **通过**：17/17（1 个真实后端 smoke + 4 个真实后端契约/页面用例 + 12 个确定性 mock flows），临时 SQLite 迁移 `current=1 latest=1`、真实 Go 服务 `/healthz`、`/readyz` 就绪；真实用例覆盖算力运营页无旧 resolve、模型 bindable-protocols、会话生命周期/Cookie HttpOnly、管理员 strict DTO 与统一错误信封 |
| Docker 镜像与容器 smoke | 从已清理 AppleDouble 的上下文 `docker build -t mfncanvas:verify`；独立 `migrate up`；容器默认端口（内部 3000，映射 3101）启动并检查探针与 metrics | **通过**：镜像构建成功；`healthz=200`、`readyz=200`、无 token `/metrics=401`、Bearer 正确 `/metrics=200`；镜像非 root `USER app`、Expose 3000 |
| 插件锁/画布契约/Comfy Bridge | `python3 scripts/verify-plugin-packages-lock.py`、`go generate ./internal/modules/canvas/contract` diff、独立模块 `go vet && go test` | 通过：129 归档一致、生成物无漂移、Bridge 测试通过 |
| 关键并发 race | `go test -race -count=1`（billing/service 核对并发、generation/application 幂等/隐藏/配额、workflows/application、payment/application、bootstrap Lifecycle/RuntimeIsolation/实时会话） | 全部通过 |
| SQLite 迁移生命周期 | 临时 SQLite：`go run ./cmd/migrate up/status`、受保护 `down` 拒绝、`down --allow-destructive`、`up/status` | 通过，`current=1 latest=1`，破坏性回滚守卫生效 |
| PostgreSQL 迁移生命周期 | 隔离临时库（本地 PostgreSQL 服务）：`up/status`、受保护 `down` 拒绝、`down --allow-destructive`、`up/status` | 通过，`current=1 latest=1`，破坏性回滚守卫生效 |
| PostgreSQL 物理 schema 与数据库测试 | `TEST_DATABASE_DSN=<临时库> go test ./internal/archtest -run TestPhysicalSchemaPostgres`；`go test ./internal/modules/payment/application ./internal/modules/billing/... ./internal/modules/storage/service ./internal/platform/database/...` | 通过（含 payment 渠道流水部分唯一索引与并发、任务核对投影 SQL 等；本地 PG 18.6 与临时 Docker PG 16 容器均通过） |
| Compose 配置校验 | `docker compose -f docker-compose.yml config` 与 `local.yml config`（注入生产必填变量） | 通过 |
| 生产配置拒绝 | 缺失 `ADMIN_PASSWORD`/`METRICS_TOKEN`/`PUBLIC_BASE_URL` 时启动配置校验 | 按预期拒绝启动 |

> 说明：以上结果基于当前代码；未运行真实外部支付/存储/上游凭据联调。E2E 真实/模拟边界见对应说明；CI 远程 job 未在本机触发，本机执行了等价的 PostgreSQL 16/Docker/迁移/测试验证。真实生产部署与切换不在本地验证范围，需按计划单独授权。

## 2. 本次实现项（可测）

### 2.1 任务幂等与执行归属
- `POST /api/v1/tasks` 必填稳定 `idempotencyKey`（1–190 字符）；`tasks.idempotency_key`/`request_hash` 非空并以 `(user_id, idempotency_key)` 唯一约束防重。同键同指纹返回原任务（隐藏/正文清理后只返回最小回执，不复活正文、不新建），同键不同指纹返回 409 `idempotency_key_conflict`；并发首创由唯一约束兜底后重读回执。
- 任务级幂等不依赖账单：关闭 `creditsEnabled` 时仍防重，且跳过预占与账单创建；开启时在同一创建事务内完成配额准入、预占、任务与不可变计划写入。
- 服务器生成任务 ID 前缀为 `task_`（普通）/`wf-<capability>-`（工作流）/`draft_`（内部草稿）；`client_task_id` 仅做前端占位映射（按账号解析）。
- `execution_kind` 为服务端指定的 `standard`/`workflow`/`agent_draft`；普通 `task-worker` 只领取 `standard` 且排除 `runninghub`/`comfyui`，工作流执行器处理 `workflow`，内部草稿以 `ClaimAgentDraftExecution` 状态/租约 CAS 领取，避免同键并发二次调用上游。
- 真实上游请求号绑定：创建阶段 `MarkBillingRunning` 传空上游 ID（不用内部 `task.ID` 伪造）；上游受理后 `BindAcceptedProviderRequest` 在同一事务写 `tasks.provider_request_id` 与 `billing_orders.provider_request_id`；日志写入不再回写/回填账单 `provider_request_id`（`logs/application/billing_side_effect_test.go`）。
- 相关测试：`generation/application/task_create_idempotency_test.go`（含关闭计费重放/冲突、隐藏后重放不重建）、`generation/repository/task_lifecycle_test.go`（幂等唯一约束、隐藏幂等与排除、普通 worker 跳过工作流/草稿、草稿 24h 窗口、清理保留防重回执）、`generation/application/remaining_scope_test.go`（不伪造上游 ID、同账号并发准入、隐藏后台完成、清理 worker 启动扫描）、`workflows/application/workflow_remaining_test.go`（Prepare 不写任务 ID、受理后绑定真实 ID、草稿重放/过期、收敛 worker 退出）。

### 2.2 AI 工作流草稿 24 小时取回与全站计费开关
- `POST /api/v1/workflows/agent-draft` 必填 `idempotencyKey`；同键重放返回原草稿或 `status=processing`（不返回空 `draft`），同键不同指纹 409 `idempotency_key_conflict`；已过期重放不新建/不重新生成。
- 草稿作为 `execution_kind=agent_draft` 的受管内部任务写入 `tasks`，成功响应补充 `draftId/status/completedAt/expiresAt/billingStatus`，成功完成时 `expiresAt = completedAt + 24h`。
- 新增 `GET /api/v1/workflows/agent-drafts`（`page/pageSize`，默认 20，`pageSize>100` 回退 20）与 `GET /api/v1/workflows/agent-drafts/:id`，仅当前账号；列表含处理中与未过期成功摘要；详情返回相同成功契约；`now >= expiresAt` 或正文已清理返回 400「草稿已过期」，不存在/非本人 404；读取不续期。
- 草稿跟随全站计费开关：读取 `creditsEnabled`，关闭时仍生成/记用量与日志、不建账单、不预占不扣费；开启时创建事务内预占；无 `billing_orders` 时 `billingStatus=unbilled`。读取开关失败显式报错，不当作关闭；运行中切换不追溯已创建草稿/任务。
- 内部草稿不进入用户任务列表、作品历史、活跃计数与素材库；正文到期由独立清理 worker 处理，但接口按服务器时间立即拒绝过期读取。
- 相关测试：`workflows/application/workflow_remaining_test.go`（草稿重放/处理中/过期/不重复创建、上游请求号提取）、`generation/repository/task_lifecycle_test.go`、`generation/application/task_create_idempotency_test.go`。

### 2.3 历史隐藏、内部草稿与正文清理
- `DELETE /api/v1/tasks/:id` 只写 `user_hidden_at`（重复隐藏同账号幂等），**不取消、不退款、不删文件/素材**，禁止删除内部草稿；需要停止另调 `/api/v1/tasks/:id/cancel` 或 `/api/v1/canvas/tasks/stop`。
- 公开列表/详情/批量状态/文本 SSE/工作台恢复统一按 `当前账号 AND user_hidden_at IS NULL AND execution_kind <> 'agent_draft'` 过滤；任务计数/任务空间/活跃统计/作品生成历史排除隐藏任务与内部草稿，内部对账与后台收敛不过滤。
- 隐藏活动任务仍由后台执行器完成交付/终态与计费收敛；`task-content-cleanup` 由 `Lifecycle` 托管（启动即扫描 + 每 1 分钟）：清理到期草稿正文、清理满足“已隐藏 + 终态 + 无待恢复媒体 + 无未决取消 + 账单已结清/已退款或无账单”的隐藏任务正文；`PurgeTaskContent` 清空 `prompt/input_json/result_json/text_draft/error/workflow_plan_json/protocol_binding_json/media_recovery_json` 与 `task_text_delta`，`storage_bytes=0` 并写 `content_purged_at`，保留用户/操作键/请求摘要/账单关联/终态/`settlement_evidence_json` 最小回执。失联草稿按状态失败并收敛计费（发送中断转待核对，不静默退款）。
- 隐藏任务/到期草稿清理正文前先把资源候选写入 `execution_diagnostic_json.taskContentCleanup`，随后通过 storage `ReleaseUnreferencedResource` 逐个确认引用；无引用时软删资源并写入 `resource_deletion_jobs`（异步 worker 删除），不删除仍被画布/素材/任务/历史/日志/创作工作流/用户生图历史引用的对象，查询或解密失败不删并可重试；物理对象由删除 outbox worker 完成。
- 相关测试：`generation/repository/task_lifecycle_test.go`、`generation/repository/visibility_stats_test.go`（统计/作品历史排除隐藏与草稿、引用查询错误返回）、`generation/application/remaining_scope_test.go`（隐藏后台完成、清理 worker）、`generation/application/task_cleanup_resources_test.go`、`storage/service/resource_unreferenced_test.go`。

### 2.4 无页面后台收敛
- 新增 `workflow-result-convergence` worker（`Lifecycle` 托管，启动即扫描，每 5 秒）：扫描 `execution_kind=workflow` 的到期活动任务，复用 `GetWorkflowTask` 的状态推进与终态路径，不依赖浏览器轮询，不二次提交上游；与 `workflow-prepared-recovery`、`billing-reconcile` 职责分离。
- `workflow-prepared-recovery` 由 workflows 注入 `ActiveComfyBridgeRequestTaskIDsSubquery`，generation 在 SQL 中 `NOT EXISTS` 排除已有 Bridge 请求的任务，按 `(created_at,id)` 游标批量补偿；`billing-reconcile` 按游标收敛“任务终态但账单仍 `reserved/running`”。
- 相关测试：`workflows/application/workflow_remaining_test.go`（`TestWorkflowResultConvergenceCancel`）、`workflows/application/workflow_recovery_test.go`、`generation/application/task_outcome_integration_test.go`、`billing/service/task_outcome_test.go`。

### 2.5 账单人工核对：reconcile / batch-review 与显式补扣/免除
- 新增 `POST /api/admin/billing-orders/:id/reconcile` 与 `POST /api/admin/billing-orders/batch-review`；旧通用单条/批量核对路由及其端口、handler、前端导出均已删除（`payment/anomalies/:id/resolve` 保留为充值支付异常处理）。
- `GET /api/admin/billing-orders` 增加 `reviewVersion`、`allowedActions`、`blockedReason`、`taskStatus`、`taskActive`、`providerSubmitted`、`delivered`、`evidenceAvailable`、`reviewReason`、`billingUnit`；`reviewVersion` 由账单与关联任务核对字段摘要生成，写动作在写入前重验，缺失 400、过期 409 `conflict`。
- 状态矩阵：`reserved/running` 与活动 `uncertain` 只返回 `reconcile`；活动任务核查只记录审计与核查结果、不直接结算/退款/取消；非活动 `uncertain` 允许 `reconcile/settle/refund`；`refunded` 只允许 `restore_charge/restore_waive`；`settled` 无动作；40 分钟 running 只是核查提示。
- `settle-uncertain`/`refund-uncertain`/`restore-refunded` 全部仅管理员、校验 `reviewVersion`+备注+证据、CAS 状态机与管理员审计；`restore-refunded` 以 `action=charge|waive` 显式选择补扣（缺省 `charge`）或免除（不写扣费流水）。普通结算与晚到成功遇到已退款账单跳过，不自动补扣；仅管理员 `restore-refunded` 的 `charge` 产生补扣流水。
- `batch-review` 只接受 `reconcile/settle/refund`，1–100 条、同 ID 去重、冲突动作整批 409；每单项独立事务，响应 `{items:[{id,outcome,status,reason,msg}], succeededCount, processingCount, failedCount}`，局部业务失败按项返回；无效整批输入 4xx。
- 相关测试：`billing/service/billing_review_test.go`（活动单核查不改账、非管理员/版本冲突、批量去重/冲突/部分失败、不隐式补扣、`waive` 保持已退款并审计、类型化错误判断、并发同版本只成功一次）、`billing/service/billing_task_query_test.go`（querier 不支持/失败/成功结算/异常/旧版本跳过）、`billing/service/wp5_regression_test.go`、`billing/service/task_outcome_test.go`、`billing/service/settlement_test.go`。

### 2.6 账单只读查单接入（业务包测试已通过）
- 已接入 `TaskExecutorQuerier`：`internal/bootstrap/billing_task_query.go` 按 `execution_kind` 分派（`workflow`/`agent_draft` → `workflows.QueryBillingTask`，其余 → `generation.QueryBillingTask`），`bootstrap.go`/`billing_bindings.go` 注入 `Querier`，`http_billing.go` 为单条核查与批量审核设置 45 秒上限 context；`ReconcileBillingOrderWithQuerier`/`ReviewBillingOrdersWithQuerier` 在账单事务外查单。
- 查单只读、不改 `tasks`/`billing_orders`：普通协议通过既有声明式 adapter 轮询上游；工作流读取 Comfy Bridge 落库请求行或只读轮询 RunningHub；`RealProviderRequestID` 拒绝空值或与内部任务 ID 相同的值。无真实上游号/草稿处理中返回 `pending`/`unsupported`，401/403 返回 `unauthorized`，其他失败 `query_failed`；查单终态证据由账单事务内统一收敛，证据不足转待核对，不猜测退款；草稿仅终态已有证据时返回已落库证据，否则 `unsupported`。
- **当前验证状态**：最新代码 `go test -p 2 -count=1 ./...` 全量通过（含 `internal/archtest`、`bootstrap`、路由与契约）；`TestTaskActiveStatusesContract` 已同步到 `generation/service/task_list_query.go` 并通过。
- 相关测试文件：`internal/bootstrap/billing_task_query_test.go`、`internal/modules/generation/application/task_query_test.go`、`internal/modules/workflows/application/workflow_task_query_test.go`（以上三个包在本轮最新复测中均通过）。

### 2.7 支付渠道流水号唯一约束
- `payment_orders.provider_trade_no` 增加部分唯一索引 `ux_payment_provider_trade_no (provider_trade_no) WHERE provider_trade_no <> ''`：同一非空渠道流水号最多入账一笔；空字符串允许多笔订单共存；履约锁内复核 + 物理唯一约束兜底并发入账，两订单并发使用同流水仅一笔成功。
- 相关测试：`payment/application/provider_trade_unique_test.go`（SQLite 与 PostgreSQL `TEST_DATABASE_DSN` 用例均通过；PostgreSQL 测试在临时 PG16 容器与本地 PG18 均实测）。

### 2.8 前端运行时端口、操作键、删除语义与账号隔离
- `web/src/app/main.tsx` 显式构造并安装具名强类型运行时（`createClientRuntime` / `installClientRuntime` / `bindAccountSession`）；`web/src/shared/runtime-bridge.ts` 只保留 `ClientRuntimePorts`（`session/canvas/assets/generation`）、Provider/hook 与具名函数，已移除字符串注册表、`call<T>`、`registerRuntimeBridge` 与无约束 `any[]`；重复安装不同实例/未初始化访问会抛错。
- 生成操作键按账号 scope 在 IndexedDB 持久化 `{clientTaskId, idempotencyKey}`；同一操作的重试/刷新/401 重放复用同一对键，显式不一致会报错，重新生成由调用方传新的 `clientTaskId`；`createGenerationTask` 统一补齐两键；AI 工作流草稿一次请求保留同一 `idempotencyKey`，处理中不重发，断连按 `draftId` 重查。
- 删除任务先确认「从历史移除（运行不会停止，仍可能继续计费；如需停止请使用取消）」，再独立确认删除生成历史；`DELETE /api/v1/tasks/:id` 只隐藏不取消；前端写账号 scope 历史墓碑，迟到轮询/同步合并不复活；隐藏/删除历史错误不吞并汇总提示；删除只作用于选中的可见项。
- 工作流弹窗新增「最近草稿」，通过草稿列表/详情接口取回并展示服务器 `expiresAt`；处理中不交给空 draft 规范化；草稿不进入任务历史/素材库。
- 切号/保存失败：主动切号前先停新操作并 flush 旧 scope；失败时保持原账号并弹窗提示“切换账号前本地保存失败”，支持导出本地数据或稍后重试；登录失效/登出强制隔离旧账号内存与缓存，不把旧数据写入访客或新账号。
- 相关测试：`web/src/shared/runtime-bridge.test.ts`、`web/src/features/runtime/services/account-session.test.ts`、`web/src/shared/lib/generation-operation-keys.test.ts`、`web/src/shared/lib/generation-history-tombstones.test.ts`、`web/src/features/workbench/services/generation-history/image-history-hide.test.ts`。

### 2.9 跨域只读表查询收口
- 管理端支付订单列表改为 JOIN `users/service.Directory` 子查询，保留用户名搜索、分页、总数与排序；缺少目录投影显式失败。
- 团队加人改为 `users/service.UserExists`；用户不存在仍返回无权，数据库错误原样上抛。
- 账单核对不再由 billing 仓储直读 `tasks`：generation 提供有界核对投影 `internal/shared/taskreview.Snapshot`（`Get/Lock/LoadBillingReviewSnapshot(s)`），billing 审阅路径要求注入 `TaskSnapshotReader`；bootstrap 的 `billing_task_snapshots.go` 仅转发 adapter，读取失败与缺端口均返回错误，不把失败当成空快照。
- 任务对账扫描改为 `billing_order_id IN (billing 公开 reserved/running ID 子查询)`，保留 `(created_at,id)` 游标与批量上限。
- 预建工作流补偿不再由 generation 仓储直读 `comfy_bridge_requests`：`workflows/service.ActiveComfyBridgeRequestTaskIDsSubquery` 提供 `task_id` 子查询，generation 继续在原 SQL 中 `NOT EXISTS` 组合，保持游标/批量与防饥饿；管理端支付订单与团队加人分别改用 `users.Directory`/`UserExists`；工作流种子初始化标记与 Bridge 锁由用例/注入锁函数协作。
- workflows application 在结果保存前完成大小、MIME、持久引用校验，bootstrap 仅保留存储端口与跨域 DTO 投影，不再承载业务判定。
- 本轮验证：`go test -p 2 -count=1 ./...` 全量通过（含 `internal/archtest`），`TestRepositoryNoCrossModuleServiceCalls` 通过；生产仓储无跨模块 service import，也无直读他域表的原始 SQL（只读投影由 owner 公开子查询提供）。

### 2.10 WP03/WP01 bootstrap 去业务化
- 生成/工作流报价与预占改为类型化 `QuoteRequest`/`ReserveBillingRequest`；用量、价档、`vquality`/`videoSeconds` 与参考素材由 `billing.DeriveBillingUsage` 与选模决策共用推导。积分开启时缺少报价/预占端口显式失败。
- 逻辑模型路由的 `capabilityOptions` 改写收回 `channels/application.ResolveLogicalModelTaskSelection`；渠道探测默认值收回 `channels/service.ChannelModelProbeInput`，generation 只执行。
- 渠道模型查找收回 `channels/service.LoadChannelModelForGeneration`；定价快照统一为 `shared/pricing.ChannelPricing`，`billing_application.go` 目录适配直接返回 channels 快照。
- 算力倍率回落收回 `billing.CreditPolicyMultiplier`；声明式协议判断绑定 `channelsApp.IsDeclarativeProtocol`；插件目录能力类型收回 `channels/service.PluginCatalogModelType`。
- `modelPriceQuoteAdapter` 仅做 channels 报价窄 DTO 与 billing `QuoteRequest` 的字段转换及价格未配置错误映射。
- 本轮验证：`go test -count=1 ./internal/modules/channels/... ./internal/modules/generation/... ./internal/modules/workflows/... ./internal/modules/billing/... ./internal/bootstrap ./internal/archtest` 通过。

### 2.11 WP14 可观测性收尾
- 实例 `Metrics` 注册表新增并实际采集：`task_create_results_total{result}`、`billing_review_actions_total{action,outcome}`、`task_cleanup_results_total{kind,result}`、`worker_pending_items{queue}`。不使用 Prometheus 全局注册表，埋点 nil-safe。
- 任务创建在 `CreateTask` 入口按 `created/replayed/idempotency_conflict/error` 计数；业务校验失败不计入 `error`，幂等重放不记错误。
- 账单人工动作经 bootstrap 注入 Metrics，覆盖单条与批量核查/结算/退款/补扣/免除；错误结果固定 `failed`。
- 正文清理按 `draft/hidden_task/resource` 记录 `deleted/retained/failed/skipped`；`billing-reconcile` 与 `task-content-cleanup` 每轮用已有候选查询数量更新 `worker_pending_items`。
- 相关测试：`observability_test.go`、`health_test.go`、`generation/application/task_metrics_test.go`、`billing/service/billing_review_metrics_test.go`。

### 2.12 视频渠道模型测试修复

- `RunChannelModelProbe` 对视频能力提交异步任务后，按协议 `poll.intervalSeconds` 轮询到终态（`channel_probe.go`），不再把上游已受理的 `PENDING` 任务立即判为失败；区分完成、上游失败与超时，保留同步返回视频的结果快速路径。
- 新增测试 `generation/application/channel_probe_test.go`：异步 `processing → completed` 轮询成功、上游 `failed` 错误透传；测试通过。
- 真实配置复测：已启用 `happywan`（`dashscope-happywan-video`）通过管理端模型测试接口返回 HTTP 200 / `durationMs=197638`（含等待上游视频探测任务完成，轮询遵循协议间隔），未修改配置。

## 3. 未验证 / 待人工确认（不得记为通过）

1. **PostgreSQL**：临时数据库与隔离 `postgres:16` Docker 容器均已通过迁移、`TestPhysicalSchemaPostgres`、payment 渠道流水部分唯一索引、billing/storage 与数据库并发测试（本地 PostgreSQL 18.6 亦通过）。
2. **Docker 与 CI**：Docker 镜像构建与容器 smoke 已在本机通过（非 root、默认 PORT=3000、`/healthz`、`/readyz`、`/metrics` 401/200）；Compose 配置校验通过；生产必填配置缺失时启动校验已实测拒绝。CI 远程 `postgres-migration`/`e2e`/`docker-smoke` job 尚未在托管 CI 触发，需提交后由流水线验证。
3. **真实后端 Playwright E2E 覆盖边界**：本机 17/17 通过：5 个真实后端用例（smoke + 算力运营页无旧 resolve、模型可绑定协议、会话生命周期/Cookie HttpOnly、管理员 strict DTO 与统一错误信封）与 12 个 API mock flows。切号持久化失败/导出、生成幂等重放、草稿 24h 跨端恢复、账单核查/批量审核的真实数据浏览器用例仍主要由单测/集成覆盖，需后续补充真实种子数据 E2E。
4. **真实外部服务**：支付宝/微信支付沙箱、真实对象存储（S3/TOS/OSS/COS/七牛）与真实 LLM/工作流上游未联调（无凭据/外网环境）；支付异常、对账分页与查单上游调用由单测/契约测试覆盖，尚未在真实渠道验证。
5. **真实生产切换**：计划 WP15 要求真实切换/发版前另行授权；本轮未部署、未清库、未提交或打 tag；切换前需按计划完成维护窗口、在途数据核对与回滚演练。

## 4. 已归档历史

- 上一轮（模块化单体 WP1–WP9 及前端 WP10/WP11 收口）执行过的 PostgreSQL 迁移/物理 schema、插件包锁校验、真实后端 E2E、全量 race 组合等历史记录已在本轮重写时移除其旧结论；如需复现应以当前代码重新执行对应命令并记录结果。
