---
title: 接口响应约定
description: 后端统一 HTTP 状态、错误信封、reason 契约与前端处理约定
---

# 接口响应约定

所有业务接口统一由 `internal/platform/httpx` 输出 JSON 信封与安全响应头，handler 不得自建信封或直接 `json.NewEncoder` 写响应。前端唯一请求层为 `web/src/shared/api/client.ts`，统一以真实 HTTP 状态和顶层 `reason` 判断结果。

## 1. 成功响应

HTTP 状态为 `200`（资源创建类接口允许显式 `201`）：

```json
{
  "code": 0,
  "data": {},
  "msg": "ok"
}
```

- `code`：成功固定 `0`。
- `data`：业务数据；列表与分页信息都放在 `data` 内，不再使用顶层字段。
- `msg`：成功固定 `ok`。

## 2. 失败响应

失败一律使用真实的 HTTP `4xx/5xx` 状态码，**不再出现 `HTTP 200 + code: 1`**：

```json
{
  "code": 1,
  "reason": "canvas_revision_conflict",
  "data": { "currentRevision": 3 },
  "msg": "画布版本冲突，请刷新后重试",
  "retryable": false
}
```

- `reason`：稳定、机器可读的原因，**只输出在顶层**；不向 `data` 复制 `reason`，也不输出 `data.errorCode` / `data.reason`。
- `data`：可选错误明细（`kernel.AppError.Details` 原样输出），如画布版本冲突的 `currentRevision`；业务明细之外不得写入 `reason` / `errorCode`。
- `msg`：可安全展示给用户的中文错误消息；未分类错误的内部细节只写服务端日志，不返回客户端。
- `retryable`：可选布尔；限流/临时不可用等可重试错误为 `true`（由 `kernel.AppError.Retryable` 输出）。`omitempty` 为 false 时省略字段；前端 `ApiError.retryable` 在字段缺失时按 `status=0/408/429/5xx` 推断。业务层不得根据中文 `msg` 判断错误类型或是否重试。

Canvas 同步冲突统一为顶层 `reason=canvas_revision_conflict`，且 `data.currentRevision` 必须存在：

```json
{
  "code": 1,
  "reason": "canvas_revision_conflict",
  "data": { "currentRevision": 12 },
  "msg": "画布已被其他会话更新"
}
```

## 3. HTTP 状态与 reason 语义

完整 `ErrorReason` 与 HTTP 状态映射唯一定义在 `internal/platform/kernel/error_codes.go`（`kernel.StatusForReason`）：

| HTTP | 典型 `reason` | 语义 |
| --- | --- | --- |
| 400 | `invalid_argument`、`invalid_password`、`password_mismatch` | 参数缺失/格式错误/DTO 校验失败（固定使用 400，不再混用 422）、密码复杂度校验失败（`invalid_password`）、两次密码不一致（`password_mismatch`） |
| 400 | `canvas_media_assets_pending`、`upload_file_too_large`、`upload_reservation_expired`、`redeem_invalid`、`redeem_used`、`redeem_expired`、`redeem_batch_once`、`membership_group_missing`、`user_group_in_use`、`agent_not_supported`、`asset_count_exceeded`、`canvas_count_exceeded`、`structured_capacity_exceeded`、`structured_data_exceeded`、`task_data_exceeded`、`task_count_exceeded`、`upstream_dns_failed` | 业务前置条件不满足、能力不支持或常规数量/结构上限超限 |
| 401 | `unauthorized` | 未登录、会话失效、非法 `Authorization` 头（不回退 Cookie） |
| 402 | `insufficient_pool_credits`、`agent_budget_exceeded` | 算力池余额不足，或 Agent 本轮正数积分预算耗尽（注：轮次任务数/视频秒数耗尽在工具/事件回执中使用稳定停止码 `generation_budget_exceeded`、`video_seconds_budget_exceeded`） |
| 403 | `forbidden`、`account_disabled`、`csrf_failed`、`quota_exceeded`、`storage_capacity_exceeded`、`storage_read_only`、`channel_not_allowed`、`upload_file_type_not_allowed` | 已认证但无权限、账号已停用/禁用（`account_disabled`）、CSRF 同源校验失败、渠道/文件类型未授权或存储容量只读限制 |
| 404 | `not_found` | 资源、画布或实体不存在，或对当前用户不可见（含登记媒体版本时父画布不存在） |
| 409 | `conflict`、`idempotency_key_conflict`、`refresh_in_progress`、`canvas_resources_missing`、`canvas_revision_conflict`、`canvas_mutation_id_reused`、`canvas_field_conflict`、`canvas_object_missing`、`canvas_edit_lease_conflict`、`canvas_agent_busy`、`asset_in_use`、`agent_payment_unresolved`、`quote_upper_bound_exceeded` | 并发冲突、禁止复用已删除 `conversation_id`（`conflict`）、同幂等键不同请求指纹/用户冲突（`idempotency_key_conflict`）、8 秒刷新宽限窗并发轮换（`refresh_in_progress`，可重试不登出）、管理端账单核对版本不一致（`conflict`）、编辑租约/字段冲突、引用资源缺失、画布节点/父版本不存在直接拒写（`canvas_object_missing`/`conflict`，不再落库 pending）、活跃 Agent 活动占用（`canvas_agent_busy` 附 `canvasId`/`agent`）、素材被画布引用拒绝修改/删除（`asset_in_use`）、存在未决 Agent 收费尝试拒绝清理（`agent_payment_unresolved`）、拆层重报价所需总额超过用户提交上限（`quote_upper_bound_exceeded`） |
| 413 | `canvas_video_too_large` | 独立视频分析上传文件或请求体超过 100 MB 上限 |
| 422 | `canvas_video_no_decoder`、`canvas_video_extraction_failed` | 视频分析解码器准备失败、视频无法读取或取帧失败（不回显 FFmpeg/路径细节） |
| 424 | `canvas_video_source_unavailable` | 视频分析来源 URL/站内资源无法由服务端直接读取（前端可改为上传文件） |
| 429 | `rate_limited`、`daily_upload_exceeded`、`upload_session_limit`、`canvas_video_analysis_busy` | 限流/每日上传量超限/上传会话数超限/视频分析会话忙碌；限流响应带 `Retry-After` 秒数头，`retryable=true` |
| 499 | `client_canceled` | 客户端主动取消请求或连接中断（`context.Canceled` / broken pipe / conn reset / `http.ErrAbortHandler`），统一由 `httpx.FailError` 映射为 HTTP `499` + 标准 JSON 错误信封 + `slog.Warn`，禁止吞掉错误返回 200 |
| 500 | `internal`、`resource_access_failed` | 未分类内部错误（固定 `msg="内部错误"`）或资源访问解析内部失败 |
| 502 | `bad_gateway`、`output_incomplete` | 上游网关异常或模型/协议输出截断不完整 |
| 503 | `unavailable`、`storage_offload_budget` | 依赖服务临时不可用或本地离线转存预算耗尽 |
| 504 | `timeout`、`step_timeout` | 视频分析等有界操作超时或 Agent 单步模型/执行超时 |

### 错误映射（`httpx.FailError` 唯一实现）

1. `*kernel.AppError`：`Status` 作为 HTTP 状态（非法值兜底 400），`Reason` 作为顶层 `reason`（为空时按状态映射），`Message` 作为 `msg`，`Details` 作为 `data`，`Retryable` 作为 `retryable`。领域错误统一通过 `kernel.NewBusinessError(reason, message)` 构造，HTTP 状态由 `kernel.StatusForReason` 唯一映射（如 `insufficient_pool_credits`/`agent_budget_exceeded` → 402、`daily_upload_exceeded`/`upload_session_limit`/`canvas_video_analysis_busy` → 429、`storage_offload_budget` → 503、`output_incomplete` → 502、`step_timeout` → 504、其余配额/校验类 → 400/403/409），不再存在 `Code() string` 领域错误分支。4xx 业务 `AppError` 即使 `Cause` 包含 `context.Canceled`，仍按业务 4xx 输出，不被 499 覆盖。
2. 客户端取消/断连：非 4xx 业务 `AppError` 的 `context.Canceled`、broken pipe、conn reset 或 `http.ErrAbortHandler` 统一映射为 HTTP `499`（`kernel.CodeClientClosedRequest`）+ `reason=client_canceled` 标准 JSON 错误信封 + `slog.Warn`（含 `request_id`），禁止吞掉错误或静默返回 200 空体（`httpx.DecodeJSON` 读 body 遇 `context.Canceled` 同样回落本分支）。
3. 实现 `SafeMessage() string` 的错误：400 + `reason=invalid_argument`，`msg` 取安全消息。
4. 其他未分类错误：500 + `reason=internal`、`msg="内部错误"`，禁止回显 SQL、文件路径、上游响应或堆栈；完整错误连同 `request_id` 写入服务端日志。

### 批量接口的单项错误（唯一例外）

`POST /api/v1/resources/access` 的外层仍是标准成功信封，但每个数组项的失败会以数据记录返回：`{ "resourceId": "...", "error": { "code": 400, "reason": "upload_file_too_large", "msg": "..." } }`。这里的 `code` 是该单项对应的 HTTP 状态（稳定数值字段，供前端既有批量访问逻辑读取），`reason` 与顶层 `reason` 使用同一套稳定常量，`msg` 为可安全展示文案；该结构由 `storage/service.BuildResourceAccessFailure` 构造，并有契约测试与前端 `ResourceAccessResult` 类型对账。

## 4. 请求解析契约

- 统一使用 `httpx.DecodeJSON(w, r, &dto)`：默认请求体上限 **1 MiB**，拒绝未知字段，拒绝尾随第二个 JSON 值，解码后使用 `go-playground/validator/v10` 校验 DTO 标签；失败直接写出 `400 invalid_argument` 信封并返回错误。
- 大请求路由（画布批量写入、Comfy Bridge、媒体导入等）显式使用 `httpx.DecodeJSONWithLimit(w, r, &dto, maxBytes)` 并按路由配置上限。
- 允许空 body 的 `POST/PATCH` 使用 `httpx.DecodeOptionalJSON`（仍需拒绝未知字段与尾随值）。
- handler 不再使用 `json.NewDecoder` / `json.Unmarshal(r.Body)` 解析业务请求体；DTO 通过请求字段标签声明校验规则，错误信息包含字段路径。
- 机器 Bearer 接口（`/api/auth/token*`）同样遵循上述解码与错误信封。

## 5. 响应头与流式接口

- JSON 响应统一附加：`Content-Type: application/json; charset=utf-8`、`Cache-Control: no-store`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: same-origin`。
- 请求 ID 通过 `X-Request-ID` 回传，并贯穿访问日志、错误日志与运行指标。
- CORS 仅允许配置白名单来源且仅对白名单开启 `Allow-Credentials`；生产默认同源。
- 二进制/流式接口（资源文件、CSV、媒体代理、SSE）：
  - 成功时直接输出流并显式设置 `Content-Type`、`Content-Disposition`、`Cache-Control`、`X-Content-Type-Options: nosniff`；公开分享媒体额外带 `Referrer-Policy: no-referrer`。
  - 首字节写出前失败：仍返回上述 JSON 错误信封与真实 HTTP 状态。
  - 首字节写出后失败：只记录服务端日志并中止连接，不再拼接 JSON。
  - SSE（如 `GET /api/v1/tasks/:id/text-events`）以 `text/event-stream` 输出，每个事件帧以空行结束：
    - 建连/鉴权/参数校验失败发生在写流之前，仍返回普通 JSON 错误信封与 4xx 状态（401/400/404）。
    - 建连成功后事件类型为 `delta`（`data: {sequence, content}`，可带 `id: <sequence>`，支持 `?after=<sequence>` 续传）、`done`（`data: 终态任务投影`）与 `error`（`data: {message}`）；`error` 事件后服务端关闭流，由客户端任务轮询/重连收敛终态，不再改写 HTTP 状态。
    - 标准事件帧为 `event: <name>\n` + 可选 `id: <n>\n` + `data: <json>\n\n`；前端使用 `eventsource-parser` 解析，流结束/中断时刷新尾部缓冲，未闭合尾事件按标准解析器语义丢弃并由轮询兜底，不手写切帧、不恢复旧的 `[DONE]` 文本协议。
  - CSV 导出对以 `= + - @ Tab CR` 开头的单元格做公式注入转义（`httpx.SafeCSVRow`），并设置 `nosniff`。

## 6. 前端处理约定

- 统一通过 `shared/api/client.ts` 的 `requestJSON` / `requestBlob` / `requestStream` / `uploadWithProgress` 发起请求；`credentials: "include"` 使用 HttpOnly Cookie 会话，不读写 token，不使用 `Authorization` 头。
- 非 2xx 响应统一抛出 `ApiError`：包含 `status`、顶层 `reason`、`msg`（message）、`retryable`、`data`。业务层只根据 `ApiError.reason` 与 `status` 判断（例如余额不足判断 `reason=insufficient_pool_credits`，不解析中文 `msg`），不再读取已删除的 `data.errorCode` / `data.reason`。
- `401` 时由 client 单飞调用 `POST /api/auth/refresh` 重试一次（登录/注册/短信/密码重置/refresh/token 等不可刷新端点除外）；刷新返回认证失败才清理本地会话状态，刷新遇到 5xx/网络错误保留会话供重试；不自动调用 `/api/auth/logout`。请求被取消时统一抛出 `AbortError`，401 重试失败原样抛出新的错误，不返回旧 401。
- 429/限流：读取响应 `Retry-After` 或认证发送接口 `data.retryAfterSeconds` 展示等待时间；可重试请求按 `retryable` 与退避策略处理。
- 上传走 `uploadWithProgress`（进度、超时/取消信号覆盖完整 body 消费、401 刷新重试）；SSE 使用 `eventsource-parser` 解析，不手写切帧。
- 网络错误、服务不可达、响应体不是约定 JSON 时，按 `ApiError` 的网络异常分支处理（`status=0` 且无业务 `reason`，`msg` 提示后端连接失败），不当作业务成功。

## 7. 领域接口边界速查

### 任务幂等、创建与隐藏
- 图、视频、音频、文本与工作流创作统一走 `POST /api/v1/tasks`。请求必须携带稳定 `idempotencyKey`（去空白后 1–190 字符，缺失或过长返回 400 `invalid_argument`）；`clientTaskId` 只作前端占位映射。服务端按 `(user_id, idempotency_key)` 与规范化请求指纹防重：同键同指纹返回原任务/草稿（隐藏或正文已清理时只返回最小原任务回执，不复活正文、不新建任务），同键不同指纹返回 409 `idempotency_key_conflict`，同一操作键不能同时用于任务与内部草稿。并发首创由唯一约束兜底后重读回执。
- `POST /api/v1/tasks` 返回的服务器任务 ID 前缀为 `task_`（普通）/`wf-<capability>-`（工作流）/`draft_`（内部草稿）；响应仍为 `{type, task}`。创建事务内完成配额准入、计费预占（开关关闭时跳过）、任务与不可变计划写入；上游网络调用在事务提交后执行。
- 任务查询/列表/批量/删除走 `GET /api/v1/tasks`、`GET|DELETE /api/v1/tasks/:id`、`POST /api/v1/tasks/status`；文本流式 `GET /api/v1/tasks/:id/text-events`；视频内容下载 `GET /api/v1/videos/:id/content`。备用线路切线已硬切为**同步无感自动切线 + 分布式熔断**（彻底废除旧 C 端 15 分钟暂停确认态与 `POST /api/v1/tasks/:id/route-switch` 接口，详见 [系统配置](system-settings.md) 与 [ADR 0007](../adr/0007-task-delivery-billing-reconciliation.md)）。
- `GET /api/v1/tasks` 的过滤与分页全部在服务端完成：`type`/`source`/`status` 支持多值；`activeOnly=true` 等价于 `status IN (queued, running)`，与显式 `status` 同时出现取交集；`projectId` 按画布项目过滤；`page`/`pageSize`（兼容 `limit`；`<=0` 或 `>200` 时回退默认 `100`）分页。非法 `status`/`activeOnly` 返回 400 `invalid_argument`。查询使用 `idx_tasks_user_created`、`idx_tasks_user_project_created`、`idx_tasks_user_status_created`、`idx_tasks_user_visible` 等索引（见 [数据库说明](backend-database.md)）。
- **隐藏语义**：公开任务读取（列表/详情/批量/取消与工作台恢复）统一只返回当前账号 `user_hidden_at IS NULL` 且非 `agent_draft` 的任务，隐藏任务与内部草稿对公开列表/详情/批量按不存在处理；Agent 思考步改走 `generation/application` 同步流式 LLM Gateway（`ExecuteDirectTextStep`），不再写入异步 `tasks` 表或 `task_text_delta`。`DELETE /api/v1/tasks/:id` 只把当前账号任务写入 `user_hidden_at`，成功返回 `{"deleted":true}`，同账号重复删除幂等；**不取消任务、不退款、不删除文件或素材**，也不允许删除内部草稿。停止运行仍使用独立取消接口 `POST /api/v1/tasks/:id/cancel`（画布定位走 `/api/v1/canvas/tasks/stop`；存储只读态放行取消接口）。账号任务配额（`CountUserTasks`/`SumUserTaskBytes`）排除隐藏任务与内部草稿；轮次生成任务数/视频秒数只统计媒体生成任务，不含对话或视频分析模型步。
- **计费开关**：关闭 `creditsEnabled` 时任务仍可创建与生成、继续写用量/日志并保留任务级幂等，但不创建账单、不预占、不扣费；开启时在同一创建事务内预占。开关在创建时读取，运行期间切换不追溯改写已创建任务/草稿的计费路径（见 [系统配置](system-settings.md)）。

### 有效参考输入与媒体传输

- `canvas_text` 的结构化 `messages` 参考媒体由请求层唯一组装：同一持久化资源只产生一个 `image_url`/`video_url` 分片；参考视频说明文本保留为独立 `text` 分片，与真实 `video_url` 媒体分片语义分开，不重复注入。
- 前端本地上传/临时媒体先持久化为 `resource:<id>` 引用，消息分片只携带 `storageKey`；服务端在提交上游前按渠道/模型 `mediaTransport` 与实际协议决定输出签名 URL 或内联 data URL，并校验当前账号资源归属、字节上限与文本模型 `text.references.maxImages/maxVideos`。模型不支持对应媒体能力时显式拒绝，不静默丢图/丢视频。
- 视频工作台与画布共用规范有效输入：`video-input-plan.ts` 唯一产出模式支持、图片上限交集（仅在 `modeLimits[operation].maxImages` 与 `references.maxImages` 均为正数时取较小值，模型上限为 0 时模式不得放宽；首尾帧计入）、去重与参考顺序、未参与当前模式的引用（保留草稿并提示、不计报价）与参考视频有效时长；`video-request-snapshot.ts` 是画布提交/重试与工作台提交/重试共用的唯一请求快照，最终 HTTP `operation/prompt/input.config/referenceImages/referenceVideos/referenceAudios` 与规范输入一致。参考视频时长逐段毫秒向上取整为秒后求和，前端展示/报价、服务端报价与任务预占/结算使用同一口径；未知时长保持拒绝准确按参考视频计费提交。报价、提交、重试三者使用同一有效输入，不静默截断引用。

### 独立视频分析会话（不依赖 Agent）

独立接口由 `canvas` 模块拥有视频会话、资源归属与解码，`handler` 只解析 HTTP 并调用 bootstrap 注入的用例；无需启动 Agent/Pi，不创建模型任务、账单或 Agent 记录，与助手的付费视觉分析（`analyze_video`）分开。取帧只做 FFmpeg 解码抽帧，不调用视觉模型。

- `POST /api/v1/canvas/video-analysis`：`multipart/form-data` 仅允许单个 `file`（视频文件）或 `url`（≤8192 字节）表单项；请求体上限 `100_000_000 + 1 MiB`（multipart 开销），文件上限 100 MB；按登录账号限制 60 次/分钟（`Retry-After`）。返回 `{id, durationMs}`。多余表单项、字段非法、空文件或 URL 非法返回 400 `invalid_argument`。
- `POST /api/v1/canvas/video-analysis/:id/frames`：严格 JSON（未知字段拒绝，请求体 ≤4096 字节），字段 `startMs`、`endMs`、`original`、`detailed`、`previousFrameUs`（毫秒/微秒整数，游标可为 `null`）。区间必须满足 `startMs >= 0`、`endMs > startMs`、`endMs <= durationMs`、单次跨度 ≤4000ms、`original=true` 时跨度 ≤250ms、`previousFrameUs >= 0`，否则返回 400 `invalid_argument`。返回 `{frames: [{timestampMs, jpeg(base64), digest}], nextMs, lastFrameUs}`；默认每 1 秒取一帧、`detailed=true` 每 0.5 秒取一帧、`original=true` 短区间按 0.1 秒间隔取原帧；单批最多 24 帧（单帧 ≤512 KiB、整批 ≤12 MiB），`nextMs` 非空时作为下一次 `startMs` 游标继续取帧，为空时客户端按本次窗口末尾继续分段。帧时间戳、JPEG、digest 与 `durationMs` 均由真实 FFmpeg 解码结果产生，不使用伪脚本或固定估算值；`durationMs` 直接取容器时长（毫秒），不附加额外尾段避免全片覆盖时出现空窗口。
- `DELETE /api/v1/canvas/video-analysis/:id`：主动关闭并释放临时目录与配额，成功返回 `{code: 0, msg: "ok"}`；重复或并发关闭幂等，不产生负计数；其他账号关闭不删除原会话（不泄漏存在性）。
- 会话与资源归属：会话仅对创建账号可见，其他账号取帧返回 404 `not_found`；`url` 为 `/api/resources/:id/file` 时由 canvas 应用层校验资源属于当前账号（越权返回 424 `canvas_video_source_unavailable` 且不创建会话），外部 URL 仅允许 HTTP(S) 且经统一出站客户端与 SSRF 校验读取。
- 解码器与容器：`CANVAS_VIDEO_FFMPEG_PATH` 配置时必须为绝对路径且指向可执行的 FFmpeg，启动配置校验不通过直接拒绝启动；主镜像运行阶段安装 FFmpeg 并固定 `CANVAS_VIDEO_FFMPEG_PATH=/usr/bin/ffmpeg`，镜像构建与 CI Docker smoke 均验证真实视频创建→连续取帧→关闭/释放；未配置时按精简 FFmpeg 缓存源尝试准备，失败返回 `canvas_video_no_decoder` 并由启动准备任务记录错误告警。
- 限额与清理：每账号最多 4 个并发会话、全局 64 个；会话最长保留 20 分钟，到期自动取消、删除临时目录并释放配额；进程关停 `VideoAnalyses.Close` 取消全部会话并等待清理完成；同一会话同时只允许一个取帧进程（并发取帧返回 429 `canvas_video_analysis_busy`，`Retry-After: 1`、`retryable=true`）。
- 认证与错误：沿用 `/api/v1` Cookie/Bearer 双轨认证与写路由存储只读拦截；未登录 401 `unauthorized`；错误响应统一 `{code: 1, reason, msg, retryable?}`，不向客户端回显 FFmpeg 输出、临时路径或内部错误细节（见第 3 节状态表）。

### 助手长视频分析（analyze_video，E2）

- 归属与职责：`canvas.VideoAnalyses` 仍负责来源解析（优先节点 `storageKey` 的 `resource:<id>` 或站内资源地址，其次非临时 `content` URL；`data:`/`blob:` 临时预览拒绝）、账号归属、解码、取帧与会话释放；`agent` 应用用例编排分段、视觉模型选择、预算、复查与结果；`internal/bootstrap/agentadapters` 按职责拆解为 `canvas_adapter.go`（含 `VideoAnalysisAdapter` 适配 `agentdto.VideoAnalysisPort`）、`model_step_adapter.go`、`media_adapter.go`、`catalog_adapter.go`、`policy_account_adapter.go`、`runtime_bridge_adapter.go`，选模/能力解析等业务归属 `channels`/`generation` 模块。与独立视频分析接口不同，`analyze_video` 会按视觉模型能力与轮次预算发起收费视觉模型步（不计入视频生成任务数与视频秒数），不在工具内直接创建媒体任务。
- 能力与分批：使用 Run 已选文本模型并校验 `text.references.maxImages`；不支持图片输入返回 `vision_not_supported`，未选择且目录无可用视觉模型返回 `vision_model_unavailable`。每批最多 `min(maxImages, 24)` 张去重帧，按 4 秒取帧窗口跨多批覆盖整个请求区间（无 48 帧截断），区间 ≤250ms 时按 `original=true`（0.1 秒间隔）取原帧；同批相同 `digest` 静帧去重并保留重复时间映射。
- 复查与工具边界：模型输出中的 `text` 与 `reviews` 仅为业务结果，其他字段（包括 `toolCalls`/`actions` 等）一律忽略且不产生工具调用。`reviews` 只接受本批覆盖区间内、单段 ≤1000ms、每批最多 4 段的合法项，重叠/相接项合并后最多复查 4 个区间、最多 8 个复查模型批次，每区间只复查一次且不递归；非法项计入 `ignoredReviews`。
- 批次身份与预算：每批模型步通过 Run/Call/节点/问题/请求区间/视觉模型与覆盖范围生成稳定幂等键和 `ClientTaskID`，重放/重启/并发复用原模型任务与预占；每批带原 `AgentTurnID`/`MaxCredits` 并在批前读取 `TurnUsage` 核实正数上限，预算不可核实返回 `budget_unavailable`，达到上限或建单返回 `agent_budget_exceeded` 时停止为 `budget_exhausted`。
- 结果契约（工具结果 JSON，前端 `canvas-agent-tool-detail.ts` 精确投影安全字段）：`ok`、`durationMs`、`requestedRange`、`observedRanges`、`uncoveredRanges`、`partial`、`stoppedReason`、`stoppedMessage?`、`text`、`observations[{batchIndex,startMs,endMs,text,frames,duplicateFrames}]`、`reviews[{startMs,endMs,status,text?,message?}]`（`status` 为 `reviewed/partial/failed/skipped_budget/skipped_limit`）、`frames`、`duplicateFrames`、`modelCalls`、`ignoredReviews`；失败时补充 `code`、`message`、`errorClass`、`retryable=false`、`requiredAction=report_to_user`。`stoppedReason` 稳定取值：`completed`、`budget_exhausted`、`budget_unavailable`、`upstream_failed`、`frame_extraction_failed`、`incomplete`、`cancelled`、`timeout`；前置校验失败使用 `node_not_found`/`invalid_node_type`/`video_source_missing`/`invalid_range`/`vision_not_supported`/`vision_model_unavailable`/`canvas_video_*` 等稳定原因。尾段失败、预算耗尽、取消/超时保留已观察区间与部分结果；无任何观察时 `ok=false` 并返回未覆盖区间。会话在返回前释放，不把前 48 帧当全片。

### AI 创建工作流草稿
- `POST /api/v1/workflows/agent-draft`：`POST` 请求保留 `prompt`、`model`、`channelId`、`protocol`、`references` 等字段，新增必填 `idempotencyKey`；同键同指纹重放返回原草稿/处理中状态，同键不同指纹 409 `idempotency_key_conflict`，已过期草稿重放不新建也不重新生成。成功响应返回 `{draft, warnings, model, draftId, status, completedAt, expiresAt, billingStatus}`（`billingStatus` 为关联账单状态；未创建账单时为 `unbilled`）；处理中返回 `status=processing`、`draftId` 等标识且不含空 `draft`（前端不得对空 draft 规范化）；失败使用统一错误信封，不返回未持久化的成功结果。
- `GET /api/v1/workflows/agent-drafts`：仅当前登录账号；查询 `page`/`pageSize`（默认 20，`pageSize>100` 按 20 处理），按创建时间倒序返回处理中与未过期成功草稿摘要 `{items: [{draftId, status, model, prompt, completedAt, expiresAt, createdAt}]}`。
- `GET /api/v1/workflows/agent-drafts/:id`：仅本人可取回；返回与创建成功相同的草稿契约；成功完成后 `expiresAt = completedAt + 24h`，`now >= expiresAt` 或正文已清理返回 400 `invalid_argument`（草稿已过期），不存在/非本人返回 404 `not_found`。读取不续期；草稿不进入任务列表、作品历史、活跃计数或素材库。
- 草稿列表/详情在 `expiresAt` 或 `content_purged_at` 之后即不可读取，不等待清理 worker 执行。

### 充值支付、会员与兑换
- 支付订单创建 `POST /api/payment/orders` 与收银台刷新 `POST /api/payment/orders/:id/pay`：单用户活跃未支付订单上限为 5。新建下单入口按 `created/pending/closing/create_failed` 统计（`create_failed` **计入**五单上限以封堵刷单；渠道明确拒绝未建单时立即关单释放库存，不进入 `create_failed`），达到 5 笔、同用户并发准入超限或新配置需要重新保存时返回明确 4xx（上限为 409 `conflict`）；既有 `create_failed` 订单通过幂等重放或刷新重试激活为 `pending` 时，在用户行锁事务内仅核对当前活跃收银台订单数（`created/pending/closing`）不超过 5（放行原单重试激活，并发恢复与新建共享最后一个名额，超限 409 且不调用收银台）。同一用户幂等重放命中已有订单不重复计数。
- 支付对账明细 `GET /api/admin/payment-reconcile/:id/items` 返回分页 `total` 及每条明细持久化真实字段 `providerTradeNo`、`amountFen`、`currency`；管理端设置统一采用 **5 个对称子域接口** `GET/POST /api/admin/settings/{basic,storage,payment,sms,public}`（已删除整包 `GET /api/admin/settings` 与旧 `settings/channels` 全量覆写接口），渠道管理采用单条 CRUD `/api/admin/channels*`（删除 409 强保护）且逻辑模型能力边界由 `POST /api/admin/logical-models/capability-preview` 单源输出；前端按规范资源键批量回查账号素材走 `POST /api/v1/assets/by-resource-keys`（替代无上限串行分页扫描）。
- 收银台刷新复用原订单 `expiresAt`，不延长订单期限；`pending` 幂等重放同时检查 `expiresAt` 与较短 `checkoutExpiresAt`，任一过期返回 400 `invalid_argument`「订单已过期」，且不返回已过期收银台；新建/刷新在创建收银台前后复核到期边界，渠道返回已过期收银台不得落库为 `pending`。对账/查单/关单/补发与支付回调遇到订单钉住的 `provider_config`/`plugin_id`/`plugin_version` 与当前运行插件不一致时返回 409 `conflict`（批量查单在失败项中记录错误并继续处理其他订单），不得静默改用新插件履约。
- 对账批次被 30 分钟僵死接管或并发完成后，旧执行者迟到的完成/失败更新因代次（`running + started_at`）不匹配返回 409 `conflict`，不覆盖终态也不写入陈旧明细。
- 支付回调重复事件幂等（同一事件仅入队一次、同一订单仅入账一次权益）；已关闭订单收到真实支付登记 `payment_anomalies` 一等记录，由管理员显式处理；会员并发续期不重叠、确认无活跃会员后才回落基础用户组，**会员订单读取失败显式返回错误（fail-closed），不降级为基础组或默认计价倍率**；兑换码跨用户/同批次并发仅成功一次；算力池精确扣减不足时失败且不串扣其他池（`insufficient_pool_credits`）。
- 管理端模型能力 `capabilityConfig.image.responseFormat` 使用 `{supported, default}` 对象（默认值 `auto|url|b64_json`），保存与再次打开回读保持对象结构；渠道模型 `priceCurrency` 保存时规范化并校验（仅 `credits/USD/CNY`，非法返回 400 `invalid_argument`）；文本分时 Token 价档（`tokenPriceRulesEnabled/tokenPriceRules`）与视频价档选择器（`videoSeconds`/`fpsBand` 等）保存后回读及二次保存不丢失；统一价 Token 计费仅支持文本与视频前台模型（音频编辑器不提供 Token 选项，后端对 audio Token 统一价保存返回 400）；运行时策略越界由服务端夹紧并在管理端提示，不返回假成功配置。

### 管理端账单核查与批量审核
- `GET /api/admin/billing-orders`：管理员登录；查询 `status`（默认 `review`，支持 `all` 或具体账单状态）、`keyword`、`page`、`pageSize`，返回 `{orders, total}`。每条账单在基础字段外包含 `reviewVersion`、`allowedActions`、`blockedReason`、`taskStatus`、`taskActive`、`providerSubmitted`、`delivered`、`evidenceAvailable`、`reviewReason`、`billingUnit`。`status=review` 中的 40 分钟以上 running 只是核查提示，不是退款依据。
- `POST /api/admin/billing-orders/:id/reconcile`：管理员登录；请求 `{reviewVersion, note}`（`note` 依据必填）。返回 `{id, outcome, status, reason, msg, reviewVersion, allowedActions, taskStatus, stillRunning, queryKind, queryMessage}`。活动任务只记录核查并返回 `allowedActions=["reconcile"]`，不结算、不退款、不自动取消；查单不支持/无权/未决/失败均不猜测改账，只有已确认任务终态且证据明确才进入统一终态收敛。`reviewVersion` 缺失 400，版本不一致 409 `conflict`。核查通过只读 `TaskExecutorQuerier` 按 `execution_kind` 分派 generation/workflows 在 45 秒上限内查单（普通协议轮询上游，工作流读 Comfy Bridge 落库行或轮询 RunningHub，查询不写任务/账单）；`queryKind` 区分 `unsupported`/`unauthorized`/`pending`/`query_failed`/`terminal`（无执行器时兼容返回 `no_executor`）。
- `POST /api/admin/billing-orders/:id/settle-uncertain`：仅管理员处理非活动 `uncertain` 账单；请求 `reviewVersion`、`note` 与 `amountMicrocredits`/`durationMs`/`inputTokens`/`outputTokens`/`cachedTokens`/`cacheWriteTokens`/`providerRequestId` 等证据；证据/备注缺失或非法、核定金额超过预授权金额或正数授权消费上限（`chargeLimitMicrocredits`）返回 400 且事务回滚保持 `uncertain`，版本/状态冲突返回 409，成功返回最新账单核对结果（含 `reviewVersion`/`allowedActions`）。
- `POST /api/admin/billing-orders/:id/refund-uncertain`：仅管理员处理非活动 `uncertain` 账单；请求 `reviewVersion` 与 `note`（必填），退回预授权；版本/状态冲突 409。
- `POST /api/admin/billing-orders/:id/restore-refunded`：仅管理员处理 `refunded` 账单；请求 `reviewVersion`、`note`、`action`（`charge` 补扣，缺省按 `charge`；`waive` 仅免除不写扣费流水），`charge` 还需按计费模式提供证据且补扣金额不得超过预授权金额或正数消费上限；不自动补扣晚到成功或自动任务。
- `POST /api/admin/billing-orders/batch-review`：管理员登录；请求 `{items: [{id, action, reviewVersion, note, ...证据}], note}`。仅支持 `action=reconcile|settle|refund`（批量不支持补扣/免除），1–100 条；按 ID 去重，同一 ID 冲突动作整批返回 409 `conflict`；单项未填 `note` 可复用顶层 `note`。成功响应使用标准信封，`data` 为 `{items: [{id, outcome, status?, reason?, msg?}], succeededCount, processingCount, failedCount}`：按原顺序返回，`failed` 计入 `failedCount`，`processing`/`review` 计入 `processingCount`，其余计入 `succeededCount`；每单独立事务，局部业务失败按项返回，不泄漏数据库错误。整批输入非法（空、超过 100、未知动作等）返回 4xx。
- 原通用单条/批量核对路由已删除且不保留别名/兼容 handler（路由 golden 与契约测试负向断言）；`POST /api/admin/payment/anomalies/:id/resolve` 属于支付异常处理，保持独立。
- 人工核对动作全部要求管理员、版本校验、证据/备注校验、CAS 状态迁移与管理员审计；收银/账户流水与审计同事务，审计失败整体回滚。
- 画布写路径统一 `PATCH /api/v1/canvas-projects/:id/operations`（幂等 `mutationId` 回执 + 行 revision CAS + 非创建请求必须携带且匹配当前 `baseRevision`；`baseRevision` 过期返回 409 `canvas_revision_conflict`，由客户端拉取远端三路合并后提交新 mutation）；分享公开只读走 `GET /api/public/canvas-shares/:token` 与 `/resources/:resourceId/file`。
- 已移除 `/api/v1/images/generations`、`/api/v1/images/edits`、`/api/v1/audio/speech`、`POST /api/v1/videos`、站内 `/chat/completions` 与 `/responses` 代理等旧路径，不保留别名或重定向。
- 探针与指标位于根路由：`/healthz`（存活）、`/readyz`（数据库/Redis/迁移版本/worker/关停状态，未就绪返回 503）、`/metrics`（可选 `METRICS_TOKEN` Bearer 保护）；不保留 `/api/health`。


### 图像拆层（一击直达，已移除多步执行计划）

- 图像拆层已简化为单次直达的标准生成任务（走统一 `POST /api/v1/tasks` 与常规计费/交付闭环）；原多步拆层执行计划路由（`/api/v1/generation/plans*`）与 3 张 `generation_execution_*` 计划表已彻底硬切删除，不保留兼容别名。

### 会话权限和媒体单次授权

`GET/PUT /api/v1/agent/permission` 按登录账号、项目和会话读写权限，修改需带 `version`、`maxCreditsMicrocredits`（非 `read_only` 模式必填且严格 `> 0`，默认 200 积分、上限 1,000,000 积分，仅 `read_only` 允许 0）、`maxGenerationTasks` 与 `maxVideoSeconds`（每轮最多生成任务数与视频秒数，统一 `0 = 不限`，正数不超过 9999），同一事务 CAS 并同步该会话外部轮次预算记录的对应维度与权限版本。三档权限：默认 `request_approval` 对画布写入与每笔收费媒体生成逐笔确认并展示报价；`read_only` 禁止写入与收费媒体动作；`auto` 会在用户确认的上限内自动执行并产生真实扣费，仅在用户通过权限 API 确认的积分正预算、已核实剩余积分与任务数/视频秒数硬上限内由唯一授权入口生成逐笔自动授权，未设置正预算（0）、额度不可核实或不足时回到审批卡。每笔授权冻结独立报价、计价来源/版本/规格/作用范围/有效期、预计金额与冻结上限/消费上限、一次性消费与来源（`agent_approvals.source=manual|auto`）；旧 `autoGenerateMedia` 开关已移除，客户端幂等键前缀、模型文字、表单答案、建议确认与普通写审批都不能授予或伪造收费权限；外部提案不能以自报额度/任务数/视频秒数首次登记为已确认上限，未确认维度自报正数被忽略并回到审批，只能从用户确认的上限出发并进一步收紧（请求 0 不抹正上限、收紧后不可回升、换 execution/run ID 不重置且需重新确认）。授权消费、画布节点占用、任务、账单、预占与流水在同一次建单事务内完成并锁内复核账号状态、权限版本、报价（复算计价身份并校验实际冻结不超过授权冻结上限与预算、消费上限一致）、租约/停驻等待、轮次积分与累计任务数/视频秒数，任一步失败整体回滚，提交后通知。正预算/任务数/视频秒数耗尽时停止后续模型步/建单并返回稳定停止码（`agent_budget_exceeded`/`generation_budget_exceeded`/`video_seconds_budget_exceeded`），相关待审批/等待收敛失效。Codex 与外部直接注册 MCP 用 `POST /api/v1/agent/actions/propose` 提案、`POST /api/v1/agent/actions/query` 执行只读工具查询，API 经 Bridge 生成预览；`GET /api/v1/agent/actions` 查卡片，`POST /api/v1/agent/actions/decide` 提交 `approved`、`rejected`、`cancelled` 或 `observe`，`POST /api/v1/agent/actions/requote` 仅修改待审批媒体参数并重新预检、报价、生成新版本。核对只查询原尝试并按归属补写，未知状态不换键重新提交。工具策略由 `toolcatalog/specs/*.json` 的 `policy` 声明并由 `PolicyFor` 校验，计费工具 `alwaysApprove` 表示必须逐笔走媒体授权通道；审批等待使用 `waiting_approval` 和 `agent_waiting_calls`（`kind=approval`）。测试入口为 Agent application 的 `TestPaymentConsumptionRollsBackAndOnlyOneWins`、`TestMediaQuoteEditCreatesNewVersionAndInvalidatesOldApproval`、`TestSessionPermissionBothRuntimes`、`TestSessionPermissionBudgetValidationAndVersionCAS`、`TestExternalBudgetServerSignedHardening`、`TestExternalTaskAndVideoLimitsComeFromConfirmedSessionPermission`、`TestMediaAuthorizationThreeModesZeroBudgetAndSource`、`TestMediaVideoSecondsAccumulateAndRejectCumulativeOverflow` 与 bootstrap 的 `agent_billing_chain_test.go`/`agent_authorization_budget_test.go`。

审批等待使用 `waiting_approval` 和 `agent_waiting_calls`（`kind=approval`），拒绝、过期、失效或批准后的真实回执返回原 API Run/Codex 调用；批准前按字段级 `ValidateCanvasOperations` 重验目标，无关画布修改不使审批失效。恢复 worker 核对 `approved+ready` 重放同一授权、`claimed/unconfirmed` 画布观察补执行/媒体只查原任务，过期审批关闭未执行尝试。`undo` 支持排版、标题、文本、分组字段、普通节点及连线增删；同字段冲突、新依赖、任务绑定与删除组的恢复均拒绝；不撤销任务或账单。

- 会话计划与结构化提问：`GET/POST /api/v1/agent/work` 读取或准备，`POST /api/v1/agent/work/answer` 必须携带 `waitingCallId + formId + formVersion + version` 一次消费，`POST /api/v1/agent/work/advice` 确认纯建议步骤。`set_agent_state.steps` 按依赖顺序提交，`stage=advice` 为不绑定工具、不创建任务的纯建议步骤；`present_choices.fields` 支持文本、数值、参数、单选、多选、节点和当前画布已成功的素材节点。表单按确认点指纹去重，相同确认点不反复询问；完成只取真实动作回执或用户建议确认，表单回答不授权付款；提交或拒绝后原等待调用携带真实结果与最新 `workVersion` 自动恢复继续，不重跑原用户提示。多个低风险画布写入可经 `apply_canvas_batch` 合并为一个原子审批组和一次撤销记录。

- 会话工作记录允许追加步骤或改标题，原执行条件不可替换。`agent_action_intents` 与 `agent_execution_attempts` 同时保存 `step_id` 和 `step_version`。`GET /api/v1/agent/work` 从当前画布及审批回执重建 `facts`，供 API 和 Codex 续轮参考；该投影不具授权效力。
- 会话重命名与删除（禁止复用已删 `conversation_id`）：前端行内重命名经现有 `chatSessions` 画布投影与本地落盘持久化，只改标题/更新时间，不改变会话 ID 或 Codex 线程 ID（保存失败回滚并提示）；历史列表仅处理明确勾选的当前模式可见会话，确认框区分取消执行与删除历史。`DELETE /api/v1/agent/conversations/:id?projectId=...` 仅需 `projectId`（已硬切删除废弃 Query 参数 `sessionVersion` 与旧 `superseded` 复用清库机），响应 `{projectId, conversationId, deletedRuns}`。删除事务内先复核账号活跃并校验无未决收费尝试（存在 `stage=media` 且尝试处于 `ready/claimed/unconfirmed` 时返回 409 `agent_payment_unresolved` 且不落墓碑、不取消活跃 Run、不删除数据；未批准的 `waiting` 媒体尝试可随会话清理），随后在 `agent_conversation_deletions` 写入唯一墓碑（`ux_agent_conversation_deletions_scope (user_id, project_id, conversation_id)`，状态 `deleting → deleted`），取消活跃 Run 并等待进程退出后物理清理 Run/事件/Pi 快照/工具调用/冻结上下文/可清理审批意图尝试/等待/工作/权限/检查点/轮次预算，并将墓碑置为 `deleted` 永久保留（保留长期记忆、用户级 Profile、已交付任务、真实账单与审计）。重复删除幂等返回 `deletedRuns=0`；任意写入接口（`CreateRun`/`SaveProjectCheckpoint`/`SetPermission` 等）遇已删除或删除中的 `conversation_id` 一律返回 409 `conflict` 拒绝复用；前端删除/清空会话一律生成全新 UUID `conversationId`，并按账号 scope 在 IndexedDB 持久化每会话清理台账（平台已删/Codex 已归档/失败阶段，不含 `sessionVersion`），刷新、双窗口与重启后只重试未完成步骤，完整成功后清除台账；画布级 Agent 清理同样拒绝存在未决收费的项目。
