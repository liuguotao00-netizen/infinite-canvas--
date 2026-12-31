# ADR 0009：通用画布 Agent 的执行边界

状态：已落地核心执行治理与验收（审批/缓存/任务/撤销/计划/表单/等待调用/检查点/真实计费联合事务），持续按模块手册维护。

## 已接入

API 工具调用的重放以持久化原回执为准。每次仍核对画布归属；新调用使用当前策略与快照版本。`bridge_handlers_test.go` 覆盖同键异参、跨标签变更和原回执重放。

### 同步流式 LLM Gateway 与单一固定共享端口 Bridge（不可变 `RunLeaseFence`）

- **同步流式模型步（`ExecuteDirectTextStep`）**：Agent 思考步与长视频分析视觉步彻底脱离异步 `tasks` 队列与 `task_text_delta` 80–250ms 轮询，改由 `generation/application.ExecuteDirectTextStep(ctx, actor, req, onDelta)` 同步直连执行：
  - 事务内严格按统一锁序（`ensureActiveUserTx` → `ReserveBillingForModel`）创建 `task_id=""`、`scene="agent_direct_text"` 的 `billing_orders` 幂等预占（保留 `ClientTaskID` 幂等键、关联 `agent_turn_id` 与多图视觉/结构化输出能力）；
  - 事务外直连声明式流式协议与 `streaming_agent_parser`，热路径采用**纯内存/单连接复用 Redis PubSub 直推 + PG 检查点落库**：消息首包写一次 `message_start` 检查点，后续流式文本/思考增量零 PG 写事务直推 `EventBroker.PublishDelta` → SSE `event: agent_delta`（全进程共享单条 `*redis.PubSub` 连接并按活跃 SSE 订阅引用计数精确 `Subscribe/Unsubscribe`，消除 `PSubscribe(delta:*)` 扇出风暴；无 `id:`、不动 `cursor`、不查 PG），步结束由 `message_end` 一次性持久化权威全文与思考内容（页面刷新/断线重放由 PG 检查点 `agent_run_events` 保障，遇 `model_retry` 直接清空前端临时缓冲）；
  - 双 Runner 统一 5s 进程组 `SIGTERM→SIGKILL` 关停、统一 `AGENT_RUN_DIR`/`PI_AGENT_DIR` 与孤儿清扫，远端 `Cancel()` 通过 `POST /v1/runs/:id/cancel` 优雅保末行快照再断流（多实例经 Redis `agent-cancel-listener` 远程取消）；`agent-runtime/pi` 模块化拆分为 `lib/{bridge-client,bridge-provider,protocol,schema-validator,session-restore}.mjs` 并以 `typebox` 替代手写参数校验、移除 `splitChunks` 假流式；
  - 上游明确错误（`401/403/404/429`）同步上报分布式线路熔断器，未受理失败在调用内按统一规则无感切备线（不落 `tasks` 表，全局已废除人工暂停确认态）；结束后单事务按真实 Token 实结并记录 `api_call_logs`；
  - 若进程崩溃或连接异常中断导致直连单滞留，`billing-reconcile` worker 按 `stepTimeout + grace`（默认 20 分钟）将 `task_id=""`、`scene="agent_direct_text"` 且仍为 `reserved/running` 的订单自动收敛为 `uncertain`（绝不双扣或静默退款），`billing-auto-refund` 排除 `task_id=""` 直连单；`task_text_delta` 仅保留给普通画布文本节点异步任务使用，旧 `WaitTextStep`/`DeltaAfter`/`onTaskCreated` 已全链路删除。
- **单一固定共享端口 Bridge 与不可变 `RunLeaseFence`**：
  - 进程级仅启动**单一固定 Bridge HTTP Server**（生产通过 `AGENT_BRIDGE_LISTEN_ADDR` 如 `0.0.0.0:18081` 监听，本地开发默认 `127.0.0.1:0` 分配 1 个端口全进程复用）；
  - 每次 Run 领取/接管租约时创建不可变 `RunLeaseFence{RunID, LeaseOwner, LeaseEpoch}` 并签发独立高熵 Bearer `sessionToken`，在内存路由表注册 `sessionToken → {RunLeaseFence, cancelFn}`，下发 `bridgeUrl = "http://<host>:<port>/bridge/runs/{runID}"`，复用全部 4 个端点 `/bridge/runs/{runID}/{model,tool,tool-validation,event}`；
  - Bridge 全链路回调（`/model`、`/tool`、`/tool-validation`、`/event`、Pi 会话快照与 `budget_stop`）严格使用会话绑定的不可变 `RunLeaseFence` 执行 DB CAS，严禁从 DB 重读最新租约绕过 fencing；任一 Run 返回 `ErrLeaseLost` 时，仅从路由表注销该单条 Token 并停止对应子进程，严禁关闭共享 HTTP Server；优雅关停由 `bootstrap` 显式调用 `agentService.Close(stopCtx)` 回收。

### 原生工具调用与逐调用参数纠偏（D3）

- 工具入口只消费 generation 协议适配与流式解析产生的原生 Chat/Responses/Claude/Gemini 工具调用及事件。正文、Markdown、代码块、结构化输出正文与 JSON 示例只作为内容，不从正文提取/修补/执行工具指令，也不保留 `structured-json`、`prompt-json` 或 `CANVAS_AGENT_JSON_FALLBACK` 等文本协议降级。无原生工具能力的模型可继续普通生成，需工具或视觉能力的会话明确提示能力不支持，不默默丢图。
- 模型网关先对完整批次做整步结构检查：调用数量、整体参数输出上限、ID 有效唯一、目录内合法工具名与完成状态（上游截断在协议层拒绝）。无法可靠配对的整步拒绝且零工具副作用；先登记全部 ID，坏参数首项不放行同 ID 后项；未知/禁用/未授权工具按策略拒绝且不泄露未暴露 schema。
- 整批可靠时按调用纠偏：单条超限、非法 JSON、非对象、缺字段/错类型/越界只拒该调用，回执绑定原 `callId`，明确 `taskSubmitted=false`、稳定 `reason=invalid_tool_arguments`/`requiredAction`、安全字段路径与问题、允许值、修正/拆分建议及仅本轮暴露工具的参数契约；不回显敏感原始值、不猜填参数；错误项不写画布、不建任务、不预占，推理用量照实计量。其余独立合法调用照常校验/审批/执行，依赖错误项结果的调用不提前执行，`apply_canvas_batch` 仍原子，权限/审批/预算/基线不被绕过。
- 回执先持久化再交付 Pi 与 SSE 投影；重复校验回调、重连与进程恢复经作用域/访问权复核后回放同一回执，原键异参拒绝；修正后以新原生调用 ID 重提，不重放已成功兄弟调用；业务提交未知先查原回执/对账，不当参数错误重试。Pi 进程重启恢复快照时，只对未答原生工具调用按原 callId 回放或幂等执行并追加真实 toolResult 后续跑下一模型步：坏参数按持久化原始错误类型与摘要回放 `/tool-validation` 回执，合法收费兄弟调用经 `/tool` 原键核对回执，不重跑原始提示、不重复副作用。
- 连续含参数问题的模型步最多 3 批自动纠偏（同批多错计一次、重放不计数、重启不清零、完整有效批次重置）；第 4 批仍错停止自动纠偏并明确报告且零工具执行；权限拒绝/撤销/审批拒绝/余额不足不进入参数纠偏循环。
- Codex 无 `steps` 的 `set_agent_state` 改走受工作版本 CAS 保护的会话状态更新用例并校验节点归属；工具事实统一投影进度/阶段/可恢复性/`mediaUrl`/`assetId`/`canRecoverMedia` 与 `get_generation_config.videoDuration`，Pi/Codex/MCP 共用同一事实与权限判定。

## 统一管线与等待调用

- 所有平台工具（Pi Bridge、Codex 平台调用、审批后续与恢复）经统一调度阶段：校验身份/调用重放/当前策略 → 冻结 `ActionIntent`（不改画布、不建任务、不预占）→ 用户独立决定 → 以稳定动作键认领并经唯一业务用例执行 → 凭真实回执提交事件/计划/撤销/缓存。模型不能批准自己或认定成功。
- `agent_waiting_calls` 分离等待表单/审批的工具调用与表单存储：答案/拒绝/审批决定/过期与回执写入、唤醒原 Run（或 Codex claim 载荷）在同一事务 CAS 完成；API Run 的 `waiting_input`/`waiting_approval`/`waiting_media` 释放进程与租约（其中 `waiting_media` 由 `MediaWaiterPool` 经 `OnTaskTerminal` 回调零轮询唤醒，停止 Run 绝不取消已提交媒体任务），恢复时以 Pi custom message 注入真实结果触发下一模型步，不重跑原提示、不创建付费任务；旧版本冲突、同答幂等、失租/取消、重启、`approved+ready` 重放与字段级审批重验均有测试。
- 工具执行策略在 `toolcatalog/specs/*.json` 逐工具声明，由 `PolicyFor` 只读校验；批量画布工具把多个低风险写入合并为一个原子操作组。计划支持纯建议步骤与确认点指纹去重，审批等待和画布/媒体补写统一接入恢复 worker。
- `agent_project_checkpoints` 是独立于长期记忆与 Pi JSONL 的确定性事实投影；恢复与每模型步重查真实版本。Pi 使用唯一原生 compaction，Codex 使用线程 `summary:auto`/用量；网关先缩短可重查旧只读回执，再裁剪完整轮次，未答表单/待批动作/未结任务不截断；压缩失败保留确定事实并显式回报。
- 真实计费联合事务（余额预占、账本流水、定价、任务创建、授权消费、画布占用）已用真实生产用例与 GORM 故障注入验证：回滚零扣费零广播，提交一扣费一次广播；竞争矩阵覆盖失租、取消、未知提交核对与权限收紧/版本变化。不依赖 Agent 的普通画布编辑、上传、手动生成与账单由不装配 Agent/worker 的业务栈测试固定。
- 上下文用量展示硬切 `schemaVersion=1` 的双范围载荷（`model_input` / `session`）与七类分类；Generation 提供实际协议窗口/输出限制及归一化供应商输入，Agent 负责来源追踪、分类估算、总量校准、唯一展示预算和事件发布。分类计数经 `TokenCounter` 注入，当前无已验证离线模型编码映射时使用确定性 Unicode 启发式（不联网、不下载词表），只作估算展示，后续可替换为离线分词器。纯统计事件不推进业务版本；用量投影与事件续放分离，统计失败只降级展示，不改变提示词、裁剪、授权、任务或账单。

### 长视频分析与细节复查（E2）

- **职责归属与零轮询终态推送**：`application` 为薄组合根（5 组 `Ports` + 9 个单向 DAG 纯子包（含 `stuckguard`），零反向依赖与零 `repository`/`gorm` 渗透，由 `TestAgentSubdomainLayering` 守卫）；`canvas` 拥有视频来源解析与真实 FFmpeg 解码（含 256KiB `cappedBuffer`、45s 超时、`shutdownCtx`、按已知长度预占临时配额与 `singleflight` 60s 独立上下文）；`application/mediainspect` 编排视频分析与图片视觉准备；`application/waiting.MediaWaiterPool` 与 `application/mediabatch` 订阅全站统一的 `bootstrap` 异步有界 `taskTerminalDispatcher`（同时承接 `generation` 与 `workflows` 事务外 `OnTaskTerminal` 回调，本机零延迟直推 + 跨实例有界队列发布 Redis Pub/Sub `agent:task_done` 并跳过同 `origin` 自发自收）实现媒体任务终态零轮询即时推送；停止或失败 Run 绝不取消已提交画布媒体任务，保留静默回写原节点。
- **批量并发媒体生成**：由 `agent` 21 张专属表中的 `agent_media_batches` 及 49 工具规范源中的 `generate_media_batch`（1–40 项、支持 `"api"` 与 `"external"` 外部直通无金丝雀批量生成、API 侧支持 `canary` 试跑、并发 1–10、单条重试上限与单审批卡/重报价，及 `media_batch_progress` 实时进度推送）与 `media_batch_control`（已收回 `"api"` 内部环境，`continue`/`retry`/`cancel`/`status`）构成，由 `application/mediabatch` 子包承载（停止 Run 时由 `mediabatch.Runner.CloseAfterStop` 取消未提交项并保留在途项静默回写）。
- 覆盖与去重：按视觉模型 `maxImages`（与 24 的上限取小）动态分批，以 4 秒取帧窗口和游标循环覆盖整个请求区间，不再以前 48 帧静默截断；同批按帧 `digest` 去重并保留重复时间戳映射，重复静帧不增加模型批次，≤250ms 的短区间/复查按 `original`（0.1 秒间隔）取原帧；真实 FFmpeg 探测返回容器原始毫秒时长，避免全片请求尾部产生无帧空窗口。
- 真实解码与容器验收：`CANVAS_VIDEO_FFMPEG_PATH` 启动校验绝对可执行路径，主镜像运行阶段安装 FFmpeg 并默认 `/usr/bin/ffmpeg`；真实 FFmpeg 集成覆盖第 48 帧后尾部独有内容、静态帧跨批去重、短区间原帧、复查合并上限、尾段失败、预算耗尽、取消/超时、部分结果与未覆盖区间及临时目录/进程释放（`canvas/canvas_agent_video_ffmpeg_test.go`、`bootstrap/video_analysis_ffmpeg_integration_test.go`、`bootstrap/video_analysis_optional_test.go`）；Docker CI smoke 用真实视频验证独立 HTTP 创建→连续取帧→关闭/释放与 `/readyz`。
- 模型结果边界：模型输出 `text` 与 `reviews` 仅作为业务结果经区间规则处理，任何 `toolCalls`/`actions` 等字段都被忽略，不能触发通用工具调用；`reviews` 限定在当前批覆盖区间内、单段 ≤1000ms、每批最多 4 段，重叠/相接合并后最多复查 4 个区间/8 个批次且不递归，非法项计入 `ignoredReviews`。
- 命令示例：`go test -count=1 ./internal/modules/canvas ./internal/bootstrap -run 'TestRealFFmpeg|TestCanvasVideoAnalysisIndependentHTTPRealFFmpeg'`；未安装 ffmpeg 的环境会跳过并提示，CI `backend` job 会安装 FFmpeg 后执行真实解码用例；Docker smoke 会验证主镜像内 `/usr/bin/ffmpeg`、独立 HTTP 视频创建/连续取帧/关闭释放与生产 `/readyz`。
- 预算与幂等：每批模型步携带原 `agentTurnId`/`maxCredits`，批前读取 `TurnUsage` 核实正数上限，无法核实或超限时停止；批次幂等键只依赖用户、Run/Call、节点、问题、请求/覆盖区间与视觉模型身份，不含临时会话 ID，重启/并发重放不重复建单或预占。分析模型步不计入视频生成任务与秒数。
- 结果与停止：返回 `requestedRange`、`observedRanges`、`uncoveredRanges`、`partial`、`stoppedReason`（`completed/budget_exhausted/budget_unavailable/upstream_failed/frame_extraction_failed/incomplete/cancelled/timeout` 等）、`observations`、`reviews`、`text`、`modelCalls` 等；尾段失败/预算耗尽/取消/超时保留已观察区间和部分结果，无任何观察时显式失败；无论成功、失败、取消或超时都释放临时会话与取帧进程。

## 后续合并门槛

Agent 仅拥有意图、决定、尝试关联与计划。Canvas 负责实际变更、逆操作与回执，Generation 负责交付，Billing 负责预占与结算，Channels 负责报价。客户端与模型不得宣告成功。普通手动业务不依赖 Agent 记录。

双端必须在准备时冻结命令及影响范围；审批与执行分别记录，任何变化重新授权。每次收费须有独立决定，未知提交只核对，撤销不影响已提交任务。计划按真实产物推进，表单和检查点不能授权。通用撤销、计划、断点补偿与长上下文检查点已按本 ADR 与模块手册落地并纳入验收；后续改动须继续满足门槛。


### 会话权限和媒体单次授权

- 金额与冻结：`QuotedAmount`（展示/消费上限来源）、`ReservedAmount`（实际冻结，视频 Token 含 10% 缓冲）、`AuthorizedHoldLimit`（授权冻结上限，必须 >= 实际冻结）、`ChargeLimit`（最终实扣最高）、`SettledAmount` 与 `ProviderCost` 分离；媒体授权命令冻结计价来源/策略/版本/规格/作用域/有效期/冻结上限/消费上限/来源。`CreateQuotedTask` 在同一事务内按当前报价复核计价身份并核对实际冻结 <= 授权冻结上限与轮次预算、消费上限一致后再消费授权与占节点；未用预占在终态释放。
- 可信预算与耗尽：API Run 创建时保存额度/任务数/秒数/`budget_version`/`budget_permission_version`/`budget_expires_at`；外部提案使用服务端签发、按会话作用域唯一且版本化的 `agent_turn_budgets`，绑定用户/项目/会话/执行身份/权限版本/有效期。积分上限唯一来源是服务端持久化的 `agent_session_permissions.max_credits_microcredits`（非 `read_only` 模式必填且严格 `> 0`，默认 200 积分、上限 1,000,000 积分，仅 `read_only` 允许 0；新会话默认 `request_approval`，未显式切换 `auto` 前必人工审批），`max_generation_tasks` 与 `max_video_seconds` 统一为 `0 = 不限`、正数（1..9999）表示硬上限；用户显式切换为 `auto` 且存在有效正积分上限后可在确认上限内自动执行，外部请求只能继续收紧（用户不限制的任务数/视频秒数外部可主动收紧为正数，但同样不可回升；请求 0 不抹掉已收紧正上限，换 execution/run ID 不重置用量且需重新确认）；权限/预算变化或过期使旧授权失效，用户更新确认预算时同事务同步外部预算记录对应维度并递增版本，外部请求不能提高上限。人工审批不得突破正数硬上限。正预算/任务数/视频秒数耗尽返回稳定停止码（`agent_budget_exceeded` / `generation_budget_exceeded` / `video_seconds_budget_exceeded`），停止后续模型步/建单并收敛未决等待与审批为失效。审批决定、自动执行与消费事务内复核 Run 租约 owner/epoch/有效期、停驻等待指针/授权版本/尝试代次、权限版本与预算版本；失租/撤权/账号或价格变化时旧授权失效，停驻等待释放租约后的合法人工审批按持久等待指针复核、不要求活跃租约；外部按服务端预算作用域与执行范围复核。
- **4 项预算语义统一**：`maxCredits` 必填且严格 `> 0`（前端要求 `>= 1`，默认 200、上限 1,000,000，仅 `read_only` 允许 0）；`maxSteps`、`maxGenerationTasks`、`maxVideoSeconds` 统一为 `0 = 不限`（其中 `maxSteps=0` 在 Go 网关与 Pi 运行时均表示不限制步数并受防死循环安全硬上限 `MaxAllowedSteps=9999` 保护，正数最大 9999；负数/小数等非法值一律明确拒绝）。

`GET/PUT /api/v1/agent/permission` 按登录账号、项目和会话读写权限，修改需带 `version`、`maxCreditsMicrocredits`（每轮积分上限，微积分，非 `read_only` 模式必填 `> 0` 且不超过 1,000,000 积分，默认 200 积分；仅 `read_only` 允许 0）、`maxGenerationTasks` 与 `maxVideoSeconds`（每轮任务数/视频秒数上限，0 统一表示不限，正数不超过 9999）。三档权限：默认 `request_approval` 对画布写入与每笔收费媒体生成逐笔确认并展示报价；`read_only` 禁止写入与收费媒体动作；`auto` 会真实花费积分，仅在服务端确认的正数积分上限、可选任务数/视频秒数硬上限与已核实剩余积分内由唯一授权入口（`application/payment`）生成逐笔自动授权，额度不可核实、剩余不足或超限时回到审批卡。每笔授权冻结独立报价、单笔上限、有效期、一次性消费及来源（`manual`/`auto`，写入 `agent_approvals.source` 与冻结命令）；模型文字、表单、建议确认与普通写审批不能授予收费权限，外部参数只能从服务端确认的上限出发并进一步收紧（不得回升），公开请求的 `input.agentTurn` 不参与授权。`autoGenerateMedia` 旧开关已移除，不再是第二决定源。Codex 用 `POST /api/v1/agent/actions/propose` 提案，API 经 Bridge 生成预览；`GET /api/v1/agent/actions` 查卡片，`POST /api/v1/agent/actions/decide` 提交 `approved`、`rejected`、`cancelled` 或 `observe`，`POST /api/v1/agent/actions/requote` 修改待审批媒体参数并重新预检、报价、生成新版本。授权消费、画布节点占用、任务、账单、预占与流水共用 Generation 建单事务，锁内复核账号状态、权限版本、报价、租约/等待、轮次积分与累计任务数/视频秒数，任一步失败整体回滚，提交后通知。核对只查询原尝试并按归属补写；未知状态不换键重新提交。工具策略由 `toolcatalog/specs/*.json` 的 `policy` 声明并由 `PolicyFor` 校验，计费工具 `alwaysApprove` 表示必须逐笔走媒体授权通道而非绕过授权；审批等待进入 `waiting_approval` 并通过 `agent_waiting_calls` 返回真实审批回执/拒绝/过期，批准前按字段级操作校验目标。

恢复 worker 核对已认领、待核对、`approved+ready` 重放同一授权以及过期申请；`undo` 支持排版、标题、文本、分组字段、普通节点及连线增删；同字段冲突、新依赖、任务绑定与删除组的恢复均拒绝；不撤销任务或账单。

- 会话计划与结构化提问：`GET/POST /api/v1/agent/work` 读取或准备，`POST /api/v1/agent/work/answer` 必须携带 `waitingCallId + formId + formVersion + version` 一次消费并恢复原调用，`POST /api/v1/agent/work/advice` 确认纯建议步骤，`POST /api/v1/agent/work/resume` 供 Codex 以 `claim/complete/release` 领取恢复权。`set_agent_state.steps` 按依赖顺序提交，纯建议使用 `stage=advice` 且不绑定工具、不创建任务；`present_choices` 唯一输入为 `fields` 与 `workVersion`，支持文本、数值、参数、单选、多选、节点和当前画布已成功的素材节点；不保留旧 `questions` 与 `choices` 事件。`WorkForm`、`WaitingCall`、`Approval/ExecutionAttempt` 三类状态独立建模：表单只表达回答，等待调用只表达恢复状态，审批只表达授权，执行尝试与真实回执单独记录执行结果。表单回答不等于审批，执行成功不等于新授权；完成只取真实动作回执或用户建议确认。表单按确认点指纹去重；提交或拒绝后原等待调用自动携带真实结果与最新 `workVersion` 继续，不重跑原用户提示；前端只通过统一交互面板渲染当前活动 `form + waiting` 与审批卡。多个低风险画布写入可经 `apply_canvas_batch` 合并为一个原子审批组和一次撤销记录。

- 会话工作记录允许追加步骤或改标题，原执行条件不可替换。`agent_action_intents` 与 `agent_execution_attempts` 同时保存 `step_id` 和 `step_version`。`GET /api/v1/agent/work` 从当前画布及审批回执重建 `facts`，供 API 和 Codex 续轮参考；该投影不具授权效力。

### 生命周期、上下文、等待过期与可选性（D1）

- 等待过期：恢复扫描以同一时间点拆分过期 `waiting` 与活跃 `ready/resuming/未到期 waiting` 两条独立游标分页查询，有过期与并发记录均不会永久占满窗口。过期关闭在单事务内锁 Run、按等待阶段与 `expires_at<=now` CAS 置 `expired`，并同步取消 Run、投影工具 `deferred`、关闭残留等待与调用，释放画布占用；回答/拒绝/取消/过期/审批竞争只有一个 CAS 赢家，过期或失租结果不能重新 ready、领取恢复或重新授权。旧执行者迟到写入被租约 fence 拒绝；恢复仍只注入原等待的真实结果，不重跑原提示。
- 跨轮上下文：新 Run 从同会话最近 Run 的 `agentState`、工作记录及当前画布事实恢复 phase/摘要/计划/引用与任务摘要，只接受白名单事实字段并过滤失效节点，跨轮不复制任何旧批准或授权；每模型步按当前画布版本、最新 `agentState`、Skill 路由与检查点重新计算系统提示与用量分段。
- 限制执行层：`maxSteps` 由 Go 模型网关与 Pi 运行时统一校验（`0` 表示不限步数但受防死循环安全硬上限 9999 保护，正数夹紧到 9999，负数/小数拒绝）；`timeoutMs`/Run 超时由 Pi 与 Go 租约上下文收敛为 `run_timeout`；`agentStepMaxOutputTokens`/`agentStepTimeoutSeconds` 在 Generation 同步流式模型步层生效；`agentHistoryMB` 在 Pi 会话快照保存时按账号容量清理最旧会话并只保留同 Run 最新 revision，超限或策略读取失败显式失败 Run；运行时策略非法/越界值不会静默变为“不限制”。
- 前端事件与取消：SSE 永久 4xx 立即停止，429/503 尊重 `Retry-After`，短暂断线与序列缺口按游标/快照水位续放，终态不倒退；取消失败或服务端未确认终态保持待核对与运行态，确认终态后才清理。
- Agent 可选性：普通画布、上传、手动生成与真实预占不依赖 Agent；无 Agent 端口时 `sync-status.agent` 为空且可正常删除画布，runner 离线时独立 Run 显式失败 `runtime_start_failed`，活动查询失败时拒绝 sync-status/删除而不假装空闲；缺少占用查询但存在清理回调同样拒绝删除。


### 会话重命名与批量删除补充（D2）

- 会话标题是画布 `chatSessions` 本地优先数据的一部分，重命名只更新标题与更新时间，不改会话 ID、Codex 线程与线程归属；保存失败回滚并提示，刷新、切项目与双窗口并发修改按现有三路合并收敛。
- 批量删除仅作用于当前模式明确勾选的可见会话；确认框分别说明取消执行（运行中的 Agent 先取消当前执行，已提交任务/账单不因此删除或退款）与删除历史（本地记录及平台 Agent 数据）。删除当前会话后切换到有效会话或空白；重复点击去重，迟到 Run/SSE 事件不重建已删会话；部分失败只移除成功项并保留失败项可重试。
- `DELETE /api/v1/agent/conversations/:id?projectId=...`（**彻底禁止复用已删除 `conversation_id`**，已硬切删除废弃参数 `sessionVersion`、`scopeFingerprint` 与旧 `superseded` 同 ID 复用清库机）要求账号活跃并校验项目/会话作用域：事务内先校验无未决收费尝试（删会话仅拦截未确认提交的 `ready/claimed/unconfirmed` 尝试与仍含 `pending/submitting` 条目的活跃 `agent_media_batches`，对已提交并拿到真实 `taskId` 的 `running` 态任务及全部已 `submitted` 批次放行删除会话并保持画布任务静默回写；删整个画布 `PurgeProjectsInTx` 仍拦截 `running`/`submitted` 防止丢失画布回写目标），再向 `agent_conversation_deletions` 写入唯一墓碑（唯一索引 `ux_agent_conversation_deletions_scope (user_id, project_id, conversation_id)`，状态仅 `deleting → deleted`），取消活跃 Run 并等待本地/远端 Node 退出后物理清理 Run/事件/Pi 快照/工具调用/画布变更记录/冻结上下文/工作/等待/媒体批次/权限/检查点/轮次预算/可清理审批意图尝试，最后将墓碑置为 `deleted` 并永久保留（不随会话数据清理而删除）；保留独立长期记忆、用户级 Profile、已交付任务、真实账单与审计记录。`CreateRun`（合并建 Run 与写首事件为同一事务）、`SaveProjectCheckpoint`、`SetPermission` 等写入路径遇已进入 `deleting` 或已 `deleted` 的 `conversation_id` 一律返回 409 `conflict` 拒绝复用，严禁触发任何清库操作；前端删除/清空会话后一律生成全新 UUID `conversationId`。
- Codex 前端按账号 scope 持久化每会话清理台账（`platformDeleted`/`codexArchive`/失败阶段，已移除 `sessionVersion`），刷新、双窗口与重启只补做未完成步骤，完整成功后清除；未连接或线程属于其他本地服务时归档显式失败、保留会话并可重试。
