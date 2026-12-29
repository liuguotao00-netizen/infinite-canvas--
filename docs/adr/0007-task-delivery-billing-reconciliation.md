# ADR 0007：任务结果交付与计费待核对、幂等及单事务边界

## 背景
生成任务的结果交付与计费结算原先是分离且非原子的：任务终态与账单状态可能不一致，音频/Token 结算依赖旧 `result_json`，结算失败可能回滚已成功的任务或静默退款，外部可任意写账单状态，重试缺少幂等指纹，异常账单缺少人工核对入口。业务上要求“结果可交付、计费可对账、未知状态不静默退款或补扣”；同时人工核对必须按账单/任务状态授权，不能凭“已受理/运行超时”直接动账，旧通用单条/批量核对入口与隐式补扣路径必须彻底移除。

## 决策

### 1. 任务成功交付与计费分离
- 任务成功先在同一事务内持久化 `tasks.status=succeeded`、`result_json`、进度/终态时间与 `settlement_evidence_json`，结果可立即读取交付；再在同一事务调用计费收敛入口尝试结算。
- `settlement_evidence_json` 是独立于展示结果的计费证据快照（任务类型、模型/渠道、Token 用量、音频实测时长与证据来源、视频生成秒数、参考视频秒数、图片实际用量、提交结果、`resultPersistenceFailed`/`mediaRecovery`/`upstreamSucceeded`/`providerSubmitted` 等）。音频时长在结果序列化/保存前测量结果字节或资源时长；无法测量记为 `unavailable` 证据，不读旧 `result_json` 回填。普通 `canvas_image` 成功结算前必须记录真实图片用量（缺失/无效转 `uncertain`）。终态结算按与报价相同的数量规则处理生成秒数/参考视频秒数/图片像素/Token 分类；实际金额超过账单 `charge_limit_microcredits` 属于业务性结算失败，转 `uncertain`，禁止静默截断上限或超限补扣。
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
- 工作流任务（RunningHub/Comfy Bridge/Agent 草稿）失败终态复用同一规则：提交结果未知写 `submissionOutcome=unknown` 且任务 `failed + provider_dispatch_state=unknown`，`FinalizeTaskOutcomeInTx` 置 `uncertain` 不退款；408/409/425/429、5xx、网络断连/超时与 RunningHub 轮询非确定拒绝状态一律按 `unknown` 转 `uncertain`，不得按明确拒绝自动退款，只有其余 4xx 业务拒绝或上游明确终态失败才允许退款。**Comfy Bridge 失败回调与刷新统一采用显式 4 态契约**（`workflows/application/comfy_bridge.go`）：
  1. `rejected`（或 `pending`）：上游明确业务拒绝、确认未受理，任务 `failed + provider_dispatch_state=pending`、`submissionOutcome=not_submitted`，可安全退款；
  2. `upstream_failed`：上游 ComfyUI 明确执行失败（非未知、非结果落盘失败），按 `failureConfirmed` 收敛（不标 `unknown`、不标 `resultUnparsable`）；
  3. `result_persistence_failed`：上游已执行成功但产物超限（>128MB）、结果 URL 解析失败或本地结果持久化失败，置 `resultUnparsable=true` 落证据并收敛账单 `uncertain`，绝不静默退款；
  4. `unknown`：提交中断或已取得 `promptId` 后的等待超时/空输出耗尽/状态不明，任务 `failed + provider_dispatch_state=unknown`、`submissionOutcome=unknown` 并收敛账单 `uncertain`，绝不静默退款。
  Comfy Bridge 查单/刷新读取请求检查点派发标记（`rejected`/`upstream_failed`/`result_persistence_failed`/`unknown`）及是否已存在 `promptId`/`state=submitted`，绝不把未知提交或产物落盘失败伪装成未受理退款；查询确认 `succeeded` 结果后仍按成功交付/结算收敛。
- 工作流任务复用同一 `FinalizeTaskOutcomeInTx`，删除 workflows 重复退款/终态分支。

### 3. 幂等键与请求指纹
- `billing_orders` 保存 `request_hash` 并建立唯一索引 `ux_billing_user_idempotency (user_id, idempotency_key)`；`ReserveBillingAtomic` 接收 `userID`、`idempotencyKey`、`requestHash`。
- 同一用户同幂等键且指纹一致：返回原订单（重放幂等）；同键不同参数/指纹：返回 409 `idempotency_key_conflict`；不得跨用户复用同一幂等键。任务级幂等身份见 [ADR 0006](0006-workflow-task-two-phase-commit.md)，两者均不依赖对方存在即可防重。
- 结果未知（网络/上游超时）时不得换新幂等键重复执行扣费，必须走恢复/对账与人工核对；幂等键不能在账务结果未知时被重用于不同请求。

### 4. 后台收敛、自动退款与晚到结果
- **`billing-reconcile` worker**（`bootstrap` 生命周期托管）：① 按 `(created_at, id)` 游标批量扫描“任务已终态但账单仍 `reserved/running`”的记录，带租约锁任务，读取已持久化 `settlement_evidence_json` 还原 outcome，并调用同一个 `FinalizeTaskOutcomeInTx` 收敛；② 兜底扫描 Agent 同步流式 LLM Gateway（`ExecuteDirectTextStep`）因进程崩溃或异常中断滞留超时的无任务直连账单（`task_id = '' AND scene = 'agent_direct_text' AND status IN ('reserved','running')` 且超过 `stepTimeout + grace`，默认 20 分钟），自动收敛为 `uncertain`（绝不自动退款、绝不永久卡死）；单条失败记录并继续推进游标，不自动重试 `uncertain`。
- **`billing-auto-refund` worker**：默认关闭，只在开启自动退款设置时工作；查询严格限定 `task_id <> ''`、`task.status IN (failed, cancelled)`、结果未交付（`result_json` 无媒体 URL）、无 `media_recovery`、无 `result_persistence_failed`、证据中无 `upstreamSucceeded`/`mediaRecovery`/`providerSubmitted`/`submissionOutcome=unknown|accepted`、账单仍 `reserved/running` 且超过宽限期的订单；审核通过后 CAS 退款并写审计；明确排除无任务直连单（`agent_direct_text`）、`uncertain` 与 `succeeded`。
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
- **单项动作**（全部仅管理员、校验 `reviewVersion`、备注必填、CAS + 审计；人工核定不得突破预授权金额与正数授权消费上限 `charge_limit_microcredits`，超限返回 400 且事务回滚保持原状态，不静默扣超；金额/时长/Token 必须为非负整数或使用服务端已有可信证据）：
  - `POST /api/admin/billing-orders/:id/settle-uncertain`：仅 `uncertain` 且任务非活动；请求 `reviewVersion/note` + `amountMicrocredits`/`durationMs`/`inputTokens`/`outputTokens`/`cachedTokens`/`cacheWriteTokens`/`providerRequestId` 等证据，按计费模式核定后迁移到 `settled`。
  - `POST /api/admin/billing-orders/:id/refund-uncertain`：仅 `uncertain` 且任务非活动；请求 `reviewVersion/note`，退回预授权到 `refunded`。
  - `POST /api/admin/billing-orders/:id/restore-refunded`：仅 `refunded`；请求 `reviewVersion/note` 与 `action`（`charge` 补扣，缺省按 `charge`；`waive` 仅免除补扣不写扣费流水）；`charge` 必须提供证据并走同一人工补扣授权、证据与审计，`waive` 仅更新处理结论并写审计。
- **批量审核** `POST /api/admin/billing-orders/batch-review`：请求 `{items: [{id, action, reviewVersion, note, ...证据}], note}`。仅接受 `reconcile`/`settle`/`refund`（不支持批量补扣/免除），1–100 条；按 ID 去重，同单冲突动作整批 409；项未填备注可复用顶层 `note`；整批输入非法返回 4xx。每单独立事务、逐项复用同一单条用例与状态机，按原顺序返回 `items: [{id, outcome, status, reason, msg}]` 及 `succeededCount/processingCount/failedCount`；局部业务失败按项返回，不泄漏数据库错误；重试已成功项按最新版本/状态幂等处理。
- **旧路由已移除**：原通用单条/批量核对路由及其端口、handler 与前端导出均已删除，不保留别名/兼容分支；路由 golden 与 `internal/archtest/contract_test.go` 正向断言 `reconcile`/`batch-review` 路由、负向断言旧路由不存在。充值支付异常处理 `POST /api/admin/payment/anomalies/:id/resolve` 属独立业务，保持不变。

### 6. 事务顺序、审计与并发
- **任务终态锁序**：任务终态联合写入统一按 `用户行 → 算力账户 → 任务/账单/订单` 取锁：各终态入口（含 `workflows` 终态事务）在同一事务写任务行前调用 `billing.LockTaskSettlementAccountInTx` 预锁账单归属算力账户，`FinalizeTaskOutcomeInTx` 自身在锁账单前也会先锁算力账户，禁止任务/账单先于算力账户的锁反转；`billing-reconcile`、自动/确认线路切换与人工恢复事务遵循同一顺序。支付履约按 `用户行 → 算力账户（积分/会员商品）→ 支付订单（含渠道流水冲突复核）→ 权益发放` 取锁，已关闭订单只登记异常不改用户/算力账户；画布/素材/建单与支付/终态并发在真实 PostgreSQL 隔离 schema 由 `internal/bootstrap/lock_order_dualdb_test.go` 的可控屏障用例覆盖。
- 管理员发起核查、自动 worker、用户取消/终态并发时，以 CAS/版本校验与重读决定唯一生效动作；旧版本不得覆盖新结果。
- 工作流任务预建计划、真实供应商请求号同事务绑定与任务幂等/清理见 [ADR 0006](0006-workflow-task-two-phase-commit.md)。

### 7. 关停与取消分离
- worker 生命周期 ctx 与任务执行 ctx 分离：用户取消走 `cancel` 终态与退款/待核对；worker 关停只中止 HTTP/执行，不写 `cancelled`。只有确认未发送（无上游任务号且 `provider_dispatch_state` 为 `pending`/空）的释放租约才保持 `queued`；已取得上游任务号或已进入 `sending/accepted/unknown` 的保持 `running` 并标记立即恢复，由统一 worker 按幂等键/回执核对（不重排重发），确认未受理才重试/切线，无法确认收敛 `failed + unknown` 且账单 `uncertain`。旧代次写终态/绑定上游 ID 均被租约 CAS 拒绝。
- 调度器关停等待有超时与取消传播；`Runtime` 完成通知不阻塞 `wg.Done()`，避免关停死锁。

### 8. 双定价、唯一计费数量、成本快照与备用线路切换
- 逻辑模型支持 `unified`（逻辑模型统一售价）与 `channel`（跟随实际供应线路销售价档）两种策略；每笔任务只采用一种用户售价，供应商成本按实际线路独立固化在账单 `cost_*` 快照（`CostPricing`/`CostBillingMode`/`CostQuantity`/`CostAmountMicrocredits`），不向用户目录/报价暴露内部成本。管理端可编辑、回读并再次保存 `unified`，来源同步（`SourceChannelModelID`）仅在未显式传策略时默认渠道价，不得静默覆写已选 `unified` 与统一价字段。
- **唯一计费数量规则**（`internal/shared/billingrules/charge.go`，billing 报价/预占/结算与 channels 报价共用）：`fixed_request` 下视频/音频每个实际计费请求数量固定为 1（秒数仅保留为业务用量），图片/文本使用规范化 `RequestCount`（请求次数/张数，至少 1）；`per_second` 使用生成秒数并按规则累加计入的参考视频秒数；`token` 使用估算/实际分类 Token（视频按公式/实际输出 Token 并保留 10% 预占缓冲，文本区分普通输入/缓存读/缓存写/输出）；`image_usage` 使用输入张数与输出数量/像素档。业务用量与计费用量分离保存，任务/预算保留规范输入秒数，成本按业务/实际用量独立计算（按秒分别以生成秒数×普通成本单价 + 参考秒数×参考成本单价计算，Token 参考计费使用参考输出 Token 成本单价），禁止把用户计费数量直接赋给成本数量。
- **双定价配置与目录**：统一价按逻辑模型规则（`fixed_request`、`per_second`、`token`、图片 `image_usage`、参考视频）与分组倍率/汇率计算，允许使用只配置成本档、没有渠道销售价的启用线路；实际线路仍必须具备满足该计费模式的必需成本价档，缺失成本明确拒绝，不按 0 默许。渠道价按选中线路有效价档计算，同时要求线路具备有效销售价档与必需成本价档，缺成本在保存/目录/选路/报价均拒绝。成本按成本价档与成本计费模式独立计算（固定按次=1、按秒生成+参考、Token 百万单位及缓存分类、图片像素档，不乘用户倍率）。两者共用同一计费引擎与舍入规则。
- **终态结算口径**：`FinalizeTaskOutcomeInTx` 使用与报价相同的计费数量/参考视频/像素/Token 分类规则；普通 `canvas_image` 成功前复用 `RecordImageBillingUsage` 固化真实图片用量；证据缺失/无效或实际金额超过 `charge_limit_microcredits` 统一转 `uncertain`，不静默按上限结算或补扣。
- **故障同步无感自动切线与分布式熔断**：已彻底废除旧 C 端 15 分钟暂停确认态（`tasks.route_switch_*` 列、`POST /api/v1/tasks/:id/route-switch` 接口与 `route-switch-expiry` worker）。
  - **分布式熔断器（`RouteCircuitBreaker`）**：上游返回明确 HTTP 错误时写入本机缓存 + Redis 分布式熔断：`401/403` 熔断渠道 10 分钟（`channel:<channelID>`）、`404` 熔断渠道模型 10 分钟（`channel-model:<channelModelID>`）、`429` 熔断渠道 30 秒（遵循上游合理 `Retry-After`，上限 10 分钟），选路自动跳过已熔断线路。
  - **同步无感原地切线**：只在确认原线路未提交上游（无 `provider_request_id` 且 `provider_dispatch_state` 为空或 `pending`）时发起，事务外按排除已试与已熔断线路最多探测 4 条候选线路（不持有任何行锁）；随后开启唯一数据库事务严格按全局锁序先锁定活跃用户行（`ensureActiveUserTx`）→ 算力账户 → 任务 → 账单并在当前 `tx` 内复核（受 `TestNoDiscardedTxParam` 守护）：
    - `unified` 模式：锁定用户售价与版本不变，仅更新供应商成本快照、路由/协议绑定与尝试；
    - `channel` 模式：按原订单创建时间重算备用线路价格（含分时 `TokenPriceRulesJSON`）并在账户余额、原 `ChargeLimit` 与轮次预算内原子补扣或退回预占差额（补冻结写 reserve 流水、降价差额写 refund 流水）；若超出原 `ChargeLimit`、余额不足或轮次预算不足则跳过该候选；
    - 免单任务（`BillingOrderID == ""`）跳过账单调整与账户锁，直接原地切线并记录失败尝试。
  - **无可用候选直接失败全额退款**：若全部候选不可直切，立即终止切线并按“原线路确认未提交”写任务 `failed` 与全额退款，绝不进入人工暂停确认态。原线路结果未知（`sending/accepted/unknown`）一律不自动切线，先查原任务回执或收敛 `uncertain`；历史订单按成交快照解释，不被后续模型配置修改重算。

### 9. 图像拆层一击直达（已硬切下线 `ExecutionPlan` 多步计划表）
- 图像拆层已简化为直接提交标准单步生成任务，彻底移除原 `generation_execution_plans`/`generation_execution_steps`/`generation_execution_attempts` 3 张多步执行计划表及相关认领/重报价状态机，减少无消费方的多表状态复杂度；费用预占、终态交付与计费对账全部走标准生成任务唯一入口。

### 10. 报价预计金额、实际冻结、授权上限与消费上限（P0-3）

- 金额语义明确分离且统一冻结在报价/命令/账单：`QuotedAmount`（报价预计金额，展示与消费上限来源 `amount_microcredits`）、`ReservedAmount`（实际冻结 `reserved_amount_microcredits`，视频 Token 含 10% 缓冲）、`AuthorizedHoldLimit`（授权冻结上限 `authorized_hold_limit_microcredits`，必须覆盖实际冻结）、`ChargeLimit`（最终实扣最高 `charge_limit_microcredits`，`charge_limit_set` 标记是否设置正数上限）、`UncappedAmountMicrocredits`（超限前未截断金额，如 Token 实际费用）、`SettledAmount`（订单实收 `actual_amount_microcredits`）与 `ProviderCost`（独立成本快照 `cost_*`）。
- 报价与审批卡/Agent 授权冻结计价来源（渠道价/统一价）、价格版本、价档/线路/模型或逻辑模型修订、计费模式/规格/用量、作用范围（预算作用域、执行/运行/轮次、权限版本）、有效期、冻结上限、消费上限与授权来源；供应商成本只保留在账单内部，不向用户报价展示。
- `CreateQuotedTask` 在同一建单事务内复算报价并核对计价身份/版本/规格/消费上限、实际预占是否等于当前报价冻结需求且不超过授权冻结上限与轮次预算；不再要求 `order.ReservedAmount == quote.Amount`，也不放宽为仅比较 `<=`。预算不足、冻结上限不足、消费上限不一致或授权过期均在消费授权与占节点前拒绝并回滚零任务/零账单/零预占/零流水；最终结算继续受消费上限约束，未用预占在结算/退款时释放差额并写账本流水。双策略视频 Token 5 秒 720p 算例：预计 108000、含 10% 缓冲实际冻结 118800，两种策略均可成功建单与终态释放。
- 可信轮次预算与耗尽：API Run 创建时保存额度/任务数/秒数/预算版本/权限版本/有效期；外部提案经服务端签发、按会话作用域唯一且版本化的 `agent_turn_budgets` 记录，绑定执行身份、权限版本与有效期。外部三维度初始正上限只来自用户通过 `PUT /api/v1/agent/permission` 显式确认的 `agent_session_permissions` 3 预算列（`max_credits_microcredits` 非 `read_only` 模式必填严格 `> 0`、默认 200 积分、仅 `read_only` 允许 0；`max_generation_tasks`、`max_video_seconds` 统一 `0 = 不限`）；未设置时外部首笔即使 ≤ 服务端默认上限 200 也不得成为已确认额度或自动付款，只回人工审批；显式确认且 `auto` 后可在确认额度内自动执行，外部请求只能继续收紧，请求 0 不抹掉正上限、收紧后不可回升、换 execution/run ID 不重置；用户更新确认预算时同事务以 `GetTurnBudgetForUpdate` 同步外部预算记录三维度并递增版本，预算/权限/执行变化需重新确认并使旧批准失效。正预算/任务数/视频秒数耗尽时，在授权消费前拒绝并返回稳定停止码，停止后续模型步与建单，同时将相关待审批/等待收敛为失效（不产生无限等待卡）；人工审批不得突破正数硬上限。审批决定、自动执行与授权消费事务内复核租约 owner/epoch/有效期、停驻等待指针/授权版本/尝试代次、权限版本与预算版本；停驻等待释放租约后的合法人工审批不要求活跃租约。

## 结果
- 不存在任务终态与账单 `reserved/running` 永久不一致（除恢复 worker 正在处理）；不存在外部任意状态写入或旧通用核对入口；人工核对按状态矩阵授权，活动单核查不直改账，晚到结果不自动补扣，人工补扣/免除显式可审计。
- 相关实现见 `internal/modules/billing/service/{billing_review,billing_reconcile,billing_batch_review,billing_task_query,uncertain_review,task_outcome,refund_billing_worker,settlement}.go`、`internal/bootstrap/{billing_task_query,http_billing,billing_bindings}.go`、`internal/modules/generation/application/task_query.go`、`internal/modules/workflows/application/workflow_task_query.go` 与测试 `billing/service/billing_review_test.go`、`billing_task_query_test.go`、`task_outcome_test.go`、`wp5_regression_test.go`、`settlement_test.go`、`bootstrap/billing_task_query_test.go`、`generation/application/task_query_test.go`、`workflows/application/workflow_task_query_test.go`、`internal/archtest/contract_test.go`。
