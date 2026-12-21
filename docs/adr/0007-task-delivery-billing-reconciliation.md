# ADR 0007：任务结果交付与计费待核对、幂等及单事务边界

## 背景
生成任务的结果交付与计费结算原先是分离且非原子的：任务终态与账单状态可能不一致，音频/Token 结算依赖旧 `result_json`，结算失败可能回滚已成功的任务或静默退款，外部可任意写账单状态，重试缺少幂等指纹，异常账单缺少人工核对入口。业务上要求“结果可交付、计费可对账、未知状态不静默退款或补扣”；同时人工核对必须按账单/任务状态授权，不能凭“已受理/运行超时”直接动账，旧通用单条/批量核对入口与隐式补扣路径必须彻底移除。

## 决策

### 1. 任务成功交付与计费分离
- 任务成功先在同一事务内持久化 `tasks.status=succeeded`、`result_json`、进度/终态时间与 `settlement_evidence_json`，结果可立即读取交付；再在同一事务调用计费收敛入口尝试结算。
- `settlement_evidence_json` 是独立于展示结果的计费证据快照（任务类型、模型/渠道、Token 用量、音频实测时长与证据来源、视频秒数、提交结果、`resultPersistenceFailed`/`mediaRecovery`/`upstreamSucceeded`/`providerSubmitted` 等）。音频时长在结果序列化/保存前测量结果字节或资源时长；无法测量记为 `unavailable` 证据，不读旧 `result_json` 回填。
- **业务性结算失败**（余额不足、证据缺失/非法、金额校验失败）不回滚已成功任务，也不向事务返回基础设施错误；在同一事务内把账单置为 `uncertain` + `error_text`。只有数据库/基础设施错误返回 error，让整个事务回滚并由 worker 重试。
- Token 记账/用量证据失败不回滚成功任务终态；文本流增量落库失败只记录降级标记，不改任务成功状态与计费证据。
- 上游成功但本地结果保存失败时：同一事务写任务 `failed` + 诊断 `result_persistence_failed` + 账单 `uncertain`，绝不静默退款。

### 2. 账单状态机与单事务终态
- 账单状态：`reserved → running → settled | refunded | uncertain`；`uncertain` 可由管理员人工核定为 `settled`/`refunded`；`refunded` 仅允许管理员显式恢复补扣（`charge`）或免除（`waive`）。
- 所有状态迁移必须经过唯一的 `TransitionBillingOrderTx(tx, orderID, expectedStatus, targetStatus, updates)`（SQL 条件 `WHERE id=? AND status=?`，冲突返回 `ErrBillingStateConflict`）；删除外部模块任意写账单状态的入口。状态不变的证据/供应商 ID/操作人受限更新单独处理，不绕过合法迁移校验。
- 任务终态与账单终态的唯一入口是 `billing.FinalizeTaskOutcomeInTx(tx, orderID, outcome)`：
  - `outcome=succeeded(evidence)`：在事务内尝试结算；业务失败→同事务 `uncertain`；基础设施错误→回滚重试。
  - `outcome=failed(reason, review)` / `cancelled(reason, review)`：仅确认未提交上游、无交付资源、无媒体恢复、无结果保存失败时才 `refunded`；任何不确定情况（上游已受理/结果未知、有上游成功证据、结果保存失败、媒体恢复、交付资源）一律 `uncertain`。
  - 账单已处于终态（`settled`/`refunded`/`uncertain`）时幂等跳过，不重复结算/退款，也不自动重试 `uncertain`。
- 工作流任务复用同一 `FinalizeTaskOutcomeInTx`，删除 workflows 重复退款/终态分支。

### 3. 幂等键与请求指纹
- `billing_orders` 保存 `request_hash` 并建立唯一索引 `ux_billing_user_idempotency (user_id, idempotency_key)`；`ReserveBillingAtomic` 接收 `userID`、`idempotencyKey`、`requestHash`。
- 同一用户同幂等键且指纹一致：返回原订单（重放幂等）；同键不同参数/指纹：返回 409 `idempotency_key_conflict`；不得跨用户复用同一幂等键。任务级幂等身份见 [ADR 0006](0006-workflow-task-two-phase-commit.md)，两者均不依赖对方存在即可防重。
- 结果未知（网络/上游超时）时不得换新幂等键重复执行扣费，必须走恢复/对账与人工核对；幂等键不能在账务结果未知时被重用于不同请求。

### 4. 后台收敛、自动退款与晚到结果
- **`billing-reconcile` worker**（`bootstrap` 生命周期托管）：按 `(created_at, id)` 游标批量扫描“任务已终态但账单仍 `reserved/running`”的记录，带租约锁任务，读取已持久化 `settlement_evidence_json` 还原 outcome，并调用同一个 `FinalizeTaskOutcomeInTx` 收敛；单条失败记录并继续推进游标；不自动重试 `uncertain`。
- **`billing-auto-refund` worker**：默认关闭，只在开启自动退款设置时工作；查询严格限定 `task.status IN (failed, cancelled)`、结果未交付（`result_json` 无媒体 URL）、无 `media_recovery`、无 `result_persistence_failed`、证据中无 `upstreamSucceeded`/`mediaRecovery`/`providerSubmitted`/`submissionOutcome=unknown|accepted`、账单仍 `reserved/running` 且超过宽限期的订单；审核通过后 CAS 退款并写审计；明确排除 `uncertain` 与 `succeeded`。
- **已退款后晚到作品**：默认不自动补扣。普通结算入口遇到 `refunded` 直接跳过/返回（`SettlementSources.RestoreRefundedBilling` 为空操作），晚到成功、自动任务与自动恢复不产生补扣流水；仅管理员显式调用 `restore-refunded` 的 `charge` 才按证据补扣并写流水与审计。管理员按日志/媒体恢复路径需要补扣时也走同一显式授权、证据与审计规则。

### 5. 人工核对：按状态授权、并发版本与只读查单
- **状态矩阵**：
  - `reserved/running` 且任务仍活动：管理员可发起核查，只记录核查与允许动作，**不直接结算或退款**，也不自动取消任务；支持的情况下另行调用既有取消能力。任务已终态、账单仍冻结时，才按持久证据复用 `FinalizeTaskOutcomeInTx` 收敛。
  - `uncertain`：允许管理员按证据人工结算（`settle`）或退款（`refund`）；任务仍活动时只允许核查。结果未知/证据不足时不允许猜测退款，`uncertain` 不被自动 worker 改写。
  - `settled`：不重复结算，不经核对接口改写；`refunded`：仅允许显式 `restore_charge`/`restore_waive`；`reserved/running` 的 40 分钟列表筛选仅作核查提示，不是退款依据。
- **列表响应**：`GET /api/admin/billing-orders` 保持 `status/keyword/page/pageSize` 过滤与分页（默认 `status=review`），在账单字段外增加 `reviewVersion`、`allowedActions`、`blockedReason`、`taskStatus`、`taskActive`、`providerSubmitted`、`delivered`、`evidenceAvailable`、`reviewReason`、`billingUnit`。`reviewVersion` 由受锁账单与关联任务核对字段摘要生成，能检测同状态下的证据变化，所有写动作在写入前重新校验。
- **允许动作**：`reserved/running` 与活动 `uncertain` 仅 `reconcile`；非活动 `uncertain` 为 `reconcile/settle/refund`；`refunded` 为 `restore_charge/restore_waive`；`settled` 为空。版本缺失返回 400，版本不一致返回 409 `conflict`，不信任浏览器计算的金额。
- **单条核查** `POST /api/admin/billing-orders/:id/reconcile`：请求 `{reviewVersion, note}`（依据必填），返回 `{id, outcome, status, reason, msg, reviewVersion, allowedActions, taskStatus, stillRunning, queryKind, queryMessage}`；核查不自动取消、不改活动任务账务。查单通过只读端口 `billing/service.TaskExecutorQuerier` 在账单事务外执行，结果类型区分 `no_executor`/`unsupported`/`unauthorized`/`pending`/`query_failed`/`terminal`；不支持、无权、未决、失败均只记录核查不改账，终态证据明确才进入统一终态收敛，终态却缺证据转待核对。
  - **接入状态（已落地）**：`TaskExecutorQuerier` 已由 `bootstrap/billing_task_query.go` 注入（`billing_bindings.go` 保存 `Querier`，`bootstrap.go` 用 `newBillingTaskQuerier(generationApp, workflowsApp)` 构造，`http_billing.go` 给单条核查/批量审核统一注入 45 秒上限 context）。按 `execution_kind` 分派：`workflow`/`agent_draft` 交 `workflows.QueryBillingTask`，其余交 `generation.QueryBillingTask`；查询过程只读、不写 `tasks`/`billing_orders`，网络调用发生在账单事务外。普通协议通过既有 adapter 只读轮询上游，工作流读取 Comfy Bridge 已落库请求行或轮询 RunningHub；无真实上游号/协议不支持/草稿处理中返回 `pending`/`unsupported`，401/403 返回 `unauthorized`，其他失败返回 `query_failed`；`RealProviderRequestID` 拒绝空值或与内部任务 ID 相同的值，防止把内部 ID 当上游号。失败终态若证据不足由账单侧转待核对，不猜测退款；草稿仅终态已有证据时返回已落库证据，否则 `unsupported`。
- **单项动作**（全部仅管理员、校验 `reviewVersion`、备注必填、CAS + 审计；人工核定不放宽预授权上限，金额/时长/Token 必须为非负整数或使用服务端已有可信证据）：
  - `POST /api/admin/billing-orders/:id/settle-uncertain`：仅 `uncertain` 且任务非活动；请求 `reviewVersion/note` + `amountMicrocredits`/`durationMs`/`inputTokens`/`outputTokens`/`cachedTokens`/`cacheWriteTokens`/`providerRequestId` 等证据，按计费模式核定后迁移到 `settled`。
  - `POST /api/admin/billing-orders/:id/refund-uncertain`：仅 `uncertain` 且任务非活动；请求 `reviewVersion/note`，退回预授权到 `refunded`。
  - `POST /api/admin/billing-orders/:id/restore-refunded`：仅 `refunded`；请求 `reviewVersion/note` 与 `action`（`charge` 补扣，缺省按 `charge`；`waive` 仅免除补扣不写扣费流水）；`charge` 必须提供证据并走同一人工补扣授权、证据与审计，`waive` 仅更新处理结论并写审计。
- **批量审核** `POST /api/admin/billing-orders/batch-review`：请求 `{items: [{id, action, reviewVersion, note, ...证据}], note}`。仅接受 `reconcile`/`settle`/`refund`（不支持批量补扣/免除），1–100 条；按 ID 去重，同单冲突动作整批 409；项未填备注可复用顶层 `note`；整批输入非法返回 4xx。每单独立事务、逐项复用同一单条用例与状态机，按原顺序返回 `items: [{id, outcome, status, reason, msg}]` 及 `succeededCount/processingCount/failedCount`；局部业务失败按项返回，不泄漏数据库错误；重试已成功项按最新版本/状态幂等处理。
- **旧路由已移除**：原通用单条/批量核对路由及其端口、handler 与前端导出均已删除，不保留别名/兼容分支；路由 golden 与 `internal/archtest/contract_test.go` 正向断言 `reconcile`/`batch-review` 路由、负向断言旧路由不存在。充值支付异常处理 `POST /api/admin/payment/anomalies/:id/resolve` 属独立业务，保持不变。

### 6. 事务顺序、审计与并发
- 有关联任务时按“任务 → 账单 → 受影响账户/池 → 流水与审计”顺序加锁处理；多账户按固定顺序；锁定后复核归属、`reviewVersion` 与预期状态。审核记录、余额/冻结、流水、操作人、备注与 `admin_audit_events` 同事务提交，审计写失败整体回滚。
- 管理员发起核查、自动 worker、用户取消/终态并发时，以 CAS/版本校验与重读决定唯一生效动作；旧版本不得覆盖新结果。
- 工作流任务预建计划、真实供应商请求号同事务绑定与任务幂等/清理见 [ADR 0006](0006-workflow-task-two-phase-commit.md)。

### 7. 关停与取消分离
- worker 生命周期 ctx 与任务执行 ctx 分离：用户取消走 `cancel` 终态与退款/待核对；worker 关停只中止 HTTP/执行，不写 `cancelled`。未向上游提交的释放租约保持 `queued`；已提交/结果未知的保持 `running` 并标记待恢复，由恢复 worker 查询或超时转 `failed + uncertain`。
- 调度器关停等待有超时与取消传播；`Runtime` 完成通知不阻塞 `wg.Done()`，避免关停死锁。

## 结果
- 不存在任务终态与账单 `reserved/running` 永久不一致（除恢复 worker 正在处理）；不存在外部任意状态写入或旧通用核对入口；人工核对按状态矩阵授权，活动单核查不直改账，晚到结果不自动补扣，人工补扣/免除显式可审计。
- 相关实现见 `internal/modules/billing/service/{billing_review,billing_reconcile,billing_batch_review,billing_task_query,uncertain_review,task_outcome,refund_billing_worker,settlement}.go`、`internal/bootstrap/{billing_task_query,http_billing,billing_bindings}.go`、`internal/modules/generation/application/task_query.go`、`internal/modules/workflows/application/workflow_task_query.go` 与测试 `billing/service/billing_review_test.go`、`billing_task_query_test.go`、`task_outcome_test.go`、`wp5_regression_test.go`、`settlement_test.go`、`bootstrap/billing_task_query_test.go`、`generation/application/task_query_test.go`、`workflows/application/workflow_task_query_test.go`、`internal/archtest/contract_test.go`。
