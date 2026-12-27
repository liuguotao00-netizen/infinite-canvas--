# ADR 0006：工作流任务两阶段提交、任务幂等与生命周期

## 背景
工作流任务（RunningHub / ComfyUI）需要与计费预占在同一事务内创建统一任务记录，但原实现在数据库事务内直接调用上游 HTTP 提交，长事务会长时间占用连接/锁；若提交阶段失败或进程中断，还需保证任务终态与计费退款一致。同时原实现把 `clientTaskId` 当作任务主键、用任务 ID 冒充上游请求号、仅靠前端轮询推进工作流结果、物理删除用户任务，且 AI 创建工作流草稿没有独立的执行归属与留存期限，导致重复计费、重复提交、后台不收敛和额度统计互相污染。任务需要独立的防重身份、服务端指定的执行种类、可回收的正文生命周期与不依赖页面的后台收敛。

## 决策

### 1. 任务幂等与操作键
- `POST /api/v1/tasks` 必填稳定 `idempotencyKey`（去空白后 1–190 字符）；`tasks` 持有非空 `idempotency_key`、`request_hash` 与创建关联 `client_task_id`，以 `(user_id, idempotency_key)` 唯一约束防重。
- 请求指纹 `TaskRequestHash` 覆盖任务类型、操作、模型意图、项目/节点、提示词、来源与 `input`（键顺序规范化、数组顺序保留，排除 `idempotencyKey`、trace/request ID、报价/价格、签名、内部 `_exec` 等临时字段）。
- 在选模与预占前按账号+操作键查回执：同键同指纹返回原任务（隐藏或正文已清理时只返回最小回执，不复活正文也不新建任务）；同键不同指纹返回 409 `idempotency_key_conflict`；该操作键已属于内部草稿时拒绝复用；并发首创由唯一约束兜底后重读回执（PostgreSQL 不在已中止事务内查询）。
- 防重是任务级能力，不依赖 `billing_orders`：关闭算力计费（`creditsEnabled=false`）时仍执行幂等校验并创建设防重任务，只是跳过预占与账单创建；运行期间切换开关不追溯改写已创建任务的计费路径。
- 服务器生成任务 ID：普通任务 `task_`、工作流任务 `wf-<capability>-`、内部草稿 `draft_`；`client_task_id` 只做前端占位映射（按账号解析）。每个独立输出/操作使用独立操作键，同一次操作的网络重试、401 重放与刷新恢复复用同一对键（见 [ADR 0008](0008-frontend-local-first-sync.md)）。

### 2. 执行归属：standard / workflow / agent_draft
- `tasks.execution_kind` 非空，由服务端指定为 `standard`、`workflow`、`agent_draft`，分别对应普通生成 worker、工作流执行器、同步草稿执行器；不再靠用户可传字符串或 `wf-` 前缀决定执行权。
- 普通 worker 领取条件为 `execution_kind = standard` 且 `provider NOT IN (runninghub, comfyui)`；工作流执行器只处理 `workflow`；内部草稿用 `ClaimAgentDraftExecution` 以状态/租约 CAS 领取，防止同键并发二次调用上游。
- 任务 ID 与上游请求号分离：上游回执 ID 只写 `provider_request_id`；不落明文凭据，协议绑定/工作流计划只存服务端标识与版本。

### 3. 短事务预建与不可变计划
- `generation` 创建任务时在同一事务内完成配额准入、计费预占（开启计费时）、任务记录/工作流不可变计划持久化（`tasks.workflow_plan_json`，包含 provider、模型、协议/模板版本、渠道与 `BridgeID`、工作流参数、随机默认值）与账单 `taskId` 关联；上游网络提交在事务提交后执行。
- `workflows.SubmitPreparedChannelModelWorkflow` 在事务外**只读取已持久化计划**执行上游提交，不重新解析/重算；无计划或计划损坏返回明确错误，任务失败并走统一终态收敛（退款/待核对）。同一操作键/workflow 任务重复调用返回既有状态，不重复提交上游。
- 提交阶段更新状态使用条件更新/CAS（仅 `status=queued AND provider_request_id=''` 等预期状态），冲突后重新读取状态，不覆盖已 running/终态记录；空 plan/ID/失败均进入统一终态。
- **真实供应商请求号同事务绑定**：创建阶段只把账单推进到 `running`，`MarkBillingRunning` 传入空上游 ID，禁止把内部 `task.ID` 当作上游请求号；上游实际受理后由 `generation/service.BindAcceptedProviderRequest` 在同一事务内同时写入 `tasks.provider_request_id` 与账单 `billing_orders.provider_request_id`（空 ID 忽略、冲突 CAS 失败，不伪造 ID）。请求日志只读展示任务/供应商信息，不再从日志回填或改写账单 `provider_request_id`（`logs/application/billing_side_effect_test.go`）。
- **稳定提交键与派发状态**：向上游发送创建/模型请求前必须在本地校验、协议编译与前置媒体上传全部完成后、实际发起供应商 HTTP 前，以租约/状态 CAS 持久化 `provider_submit_key` 与 `provider_dispatch_state=sending`（工作流域预提交同样走条件写入）；写状态失败或租约已不归当前 worker 时立即中止，绝不继续请求上游。同一尝试恢复时复用持久提交键；已进入 `sending/accepted/unknown` 但缺少 `provider_request_id` 的任务不得重排重发：领取后按幂等键查询协议回执（`ReceiptAdapter`），已受理则绑定真实上游任务号并回查，明确 `rejected` 才条件回退 `pending`、换新提交键并按条件重试/切线，无法确认则写 `failed + provider_dispatch_state=unknown` 并让账单 Finalize 转 `uncertain`。上游明确 4xx 业务拒绝（排除 408/409/425/429）才把 `sending` 回退 `pending` 允许退款/切线；5xx、网络、超时保持未知。`MarkTaskSucceeded/MarkTaskFailedWithEvidence/ReleaseTaskForWorkerShutdown/绑定上游 ID` 均要求当前租约 owner 与未过期租约，旧代次迟到不能写终态或覆盖结果；worker 关停时已发送任务保持 `running` 等待恢复核对而非回 `queued`。
- **工作流域统一提交状态分类**：RunningHub 提交/轮询、工作流 Agent 草稿与 Comfy Bridge 统一复用 `taskstate.IsDefinitiveRejectionStatus` 唯一规则：仅非 408/409/425/429 的 4xx 业务拒绝视为确认未受理（任务 `failed + provider_dispatch_state=pending`、证据 `submissionOutcome=not_submitted`，可按失败退款或允许重试）；408/409/425/429、5xx、网络断连/超时、响应不可解析及 RunningHub 已提交任务轮询非确定拒绝状态一律按 `unknown` 转 `uncertain`，绝不自动退款或换键重发。Comfy Bridge 提交前用服务端请求 ID 派生稳定 `client_id`/`extra_data` 幂等键，恢复 `checkpoint=submitting` 且无 `prompt_id` 时按原幂等键查询 ComfyUI `/queue` 与 `/history` 核对；其失败回调/刷新统一遵循显式 4 态（`rejected`/`upstream_failed`/`result_persistence_failed`/`unknown`，详见 [ADR 0007](0007-task-delivery-billing-reconciliation.md)），凡 `result_persistence_failed`/`unknown` 或 checkpoint 已含 `promptId`/`state="submitted"` 但结果不明者均收敛账单 `uncertain` 绝不静默退款；重放回调幂等且派发标记不一致拒绝。

### 4. 隐藏、内部草稿与可见性分层
- `tasks.user_hidden_at` 表示用户主动从历史移除，不使用 GORM 全局软删作用域（内部 worker 与对账仍可见）。`DELETE /api/v1/tasks/:id` 只条件设置 `user_hidden_at`，同账号重复隐藏幂等；不调用取消、退款或对象删除；内部草稿不能走该入口。
- 公开读取统一使用可见性谓词：`user_id = 当前账号 AND user_hidden_at IS NULL AND execution_kind <> 'agent_draft'`，覆盖任务列表/详情/批量状态/文本 SSE/工作台恢复，先过滤再分页；隐身后晚到缓存或自动回填不得重新插入历史。
- 任务可见性与配额口径：公开任务列表/详情/批量/取消/作品历史与可见统计排除隐藏任务与内部草稿（`execution_kind=agent_draft`）；Agent 思考步与视觉分析步已彻底硬切为 `generation/application` 同步流式 LLM Gateway（`ExecuteDirectTextStep`，内存回调零延迟流式透传，不再写入异步 `tasks` 表或 `task_text_delta` 轮询，已彻底删除旧异步代理任务过滤补丁），`task_text_delta` 仅保留给普通画布文本节点异步任务使用。账号任务配额（`CountUserTasks`/`SumUserTaskBytes`）排除隐藏任务与内部草稿；轮次生成任务数/视频秒数只统计媒体生成任务（`canvas_image`/`canvas_video`/`canvas_audio`/`video`），不含对话或视频分析模型步。活动并发、预占与真实文件不因隐藏释放；隐藏活动任务继续由后台执行器完成并交付/结算（或进入待核对）。
- 内部草稿（`execution_kind=agent_draft`）使用同一 `tasks` 表的结果、证据与恢复机制，但不进入用户任务列表、作品历史、活跃计数与常规生成统计；AI 工作流草稿成功完成后以 `completed_at + 24h` 写入 `content_expires_at`，仅本人在期限内可取回，读取不续期；租约过期的失联草稿由清理 worker 置失败，发送阶段不明（sending/unknown）按待核对收敛，不静默退款。

### 5. 后台收敛与正文清理（不依赖页面）
- **工作流结果收敛**：`workflow-result-convergence` 由 bootstrap `Lifecycle` 托管，启动即扫描、每 5 秒扫描到期的 `execution_kind=workflow` 活动任务（`next_poll_at`/租约到期条件），复用 `GetWorkflowTask` 的查询与终态路径；不依赖浏览器轮询，与页面查询共用条件更新/CAS，不产生第二次提交。与 `workflow-prepared-recovery`（预建超时补偿）职责分离。
- **正文清理**：`task-content-cleanup` 由 `Lifecycle` 托管，启动即扫描、每 1 分钟执行：
  - 到期内部草稿（`content_expires_at <= now` 且未清理）清除正文与临时结果，保留最小防重/账务证据回执；到期后接口即拒绝读取，不等 worker 执行。
  - 已隐藏且已终态的任务仅在无待恢复媒体、无未决取消请求、且关联账单为 `settled`/`refunded` 或无账单时清理正文；活动任务、待核对或未结清账单保留必要正文/证据。
  - 清理内容包括 `prompt`、`input_json`、`result_json`、`text_draft`、`error`、`workflow_plan_json`、`protocol_binding_json`、`media_recovery_json`、`storage_bytes` 与 `task_text_delta`，写入 `content_purged_at`；保留用户/操作键/请求摘要/任务与账单关联/终态/`settlement_evidence_json` 等防重与审计最小回执。
  - 清理正文前先把任务引用的资源候选（`resource:`、`/api/resources/{id}`、`resourceId` 等）写入 `execution_diagnostic_json.taskContentCleanup`；随后按候选逐个调用 storage 的 `ReleaseUnreferencedResource` 确认引用，确认无引用后软删资源并写入 `resource_deletion_jobs` 异步删除，绝不在事务内直连云存储。引用来源包括任务、素材、画布、日志、作品历史、`creative_workflows.data` 与 `user_configs.image_history`；任一路查询或解密失败则该轮不删并保留候选，部分失败可重试。任务仍被引用或资源仍被任一来源引用时返回 `retained` 不删除。
- `billing-reconcile` 继续按游标收敛“任务已终态但账单仍 `reserved/running`”，同时兜底收敛 Agent 同步流式模型步滞留超时订单（`task_id=""` 且 `scene="agent_direct_text"` 且 `status IN ('reserved','running')` 转 `uncertain`，见 [ADR 0007](0007-task-delivery-billing-reconciliation.md)）；上述三个 worker 互不替代，均通过条件更新/租约避免重复处理。

### 6. 终态、字段 patch 与事务边界
- 计费预占、任务记录与计划预建、账单 `taskId` 关联在同一事务；外部网络提交、结果回写等在事务外或短事务内完成。删除 workflows 侧 `WorkflowTaskRecord -> toModel -> SaveTask` 与重复退款/终态分支；`UpdateWorkflowTaskFields(tx/id/owner, expectedStatus, patch)` 仅按允许字段 patch 更新指定列并带预期状态 CAS，未投影字段不被覆盖；所有工作流终态事务遵循统一全局锁序，在锁/更新 `tasks` 行前先调用 `LockTaskSettlementAccountInTx` 预锁算力账户。
- 任务终态与账单终态统一复用 `billing.FinalizeTaskOutcomeInTx`（见 ADR 0007）；关停只中止执行不写用户取消。

## 结果
工作流创建不再持有长事务等待上游；任务按账号+操作键防重（含关闭计费场景）；一个任务只有一个执行者；真实上游请求号在受理后与账单同事务绑定，不从日志伪造/回填；隐藏任务与内部草稿不污染用户可见列表、历史与额度，且后台收敛、正文清理与无引用资源回收不依赖页面、不互相领取。相关测试见 `generation/application/task_create_idempotency_test.go`、`generation/application/task_creation_binding_test.go`、`generation/application/remaining_scope_test.go`、`generation/application/task_cleanup_resources_test.go`、`generation/repository/task_lifecycle_test.go`、`generation/repository/visibility_stats_test.go`、`workflows/application/workflow_plan_test.go`、`workflows/application/workflow_recovery_test.go`、`workflows/application/workflow_remaining_test.go`、`logs/application/billing_side_effect_test.go` 与 `workflows/application/workflow_transaction_test.go`。
