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

| HTTP | 典型 `reason` | 语义 |
| --- | --- | --- |
| 400 | `invalid_argument` | 参数缺失/格式错误/DTO 校验失败（固定使用 400，不再混用 422） |
| 400 | `canvas_media_assets_pending`、`upload_file_too_large`、`redeem_*`、`..._exceeded` | 业务前置条件不满足 |
| 401 | `unauthorized` | 未登录、会话失效、非法 `Authorization` 头（不回退 Cookie） |
| 403 | `forbidden`、`csrf_failed`、`quota_exceeded`、`storage_capacity_exceeded`、`storage_read_only` | 已认证但无权限、CSRF 同源校验失败、额度/存储只读限制 |
| 404 | `not_found` | 资源不存在或对当前用户不可见 |
| 409 | `conflict`、`idempotency_key_conflict`、`canvas_resources_missing`、`canvas_revision_conflict`、`canvas_mutation_id_reused`、`canvas_field_conflict`、`canvas_object_missing`、`canvas_edit_lease_conflict` | 并发冲突、同幂等键不同请求指纹/用户冲突（`idempotency_key_conflict`）、管理端账单核对版本不一致（`conflict`）、编辑租约/字段冲突、引用资源缺失、状态不允许 |
| 429 | `rate_limited`、`daily_upload_exceeded`、`upload_session_limit` | 限流/上传配额超限；限流响应带 `Retry-After` 秒数头，`retryable=true` |
| 500 | `internal` | 未分类内部错误，响应固定 `msg="内部错误"` |
| 502/503/504 | `bad_gateway`、`unavailable`、`timeout` | 上游/依赖不可用或超时 |

### 错误映射（`httpx.FailError` 唯一实现）

1. `*kernel.AppError`：`Status` 作为 HTTP 状态（非法值兜底 400），`Reason` 作为顶层 `reason`（为空时按状态映射），`Message` 作为 `msg`，`Details` 作为 `data`，`Retryable` 作为 `retryable`。领域错误统一通过 `kernel.NewBusinessError(reason, message)` 构造，HTTP 状态由 `kernel.StatusForReason` 唯一映射（如 `daily_upload_exceeded`/`upload_session_limit` → 429、`insufficient_pool_credits` → 402、`storage_offload_budget` → 503、其余配额/校验类 → 400/403/409），不再存在 `Code() string` 领域错误分支。
2. 实现 `SafeMessage() string` 的错误：400 + `reason=invalid_argument`，`msg` 取安全消息。
3. 其他未分类错误：500 + `reason=internal`、`msg="内部错误"`，禁止回显 SQL、文件路径、上游响应或堆栈；完整错误连同 `request_id` 写入服务端日志。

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
- 任务查询/列表/批量/删除走 `GET|DELETE /api/v1/tasks`、`GET /api/v1/tasks/:id`、`POST /api/v1/tasks/status`；文本流式 `GET /api/v1/tasks/:id/text-events`；视频内容下载 `GET /api/v1/videos/:id/content`。
- `GET /api/v1/tasks` 的过滤与分页全部在服务端完成：`type`/`source`/`status` 支持多值；`activeOnly=true` 等价于 `status IN (queued, running)`，与显式 `status` 同时出现取交集；`projectId` 按画布项目过滤；`page`/`pageSize`（兼容 `limit`；`<=0` 或 `>200` 时回退默认 `100`）分页。非法 `status`/`activeOnly` 返回 400 `invalid_argument`。查询使用 `idx_tasks_user_created`、`idx_tasks_user_project_created`、`idx_tasks_user_status_created`、`idx_tasks_user_visible` 等索引（见 [数据库说明](backend-database.md)）。
- **隐藏语义**：公开任务读取（列表/详情/批量/文本 SSE/工作台恢复）统一只返回当前账号 `user_hidden_at IS NULL` 且非 `agent_draft` 的任务，后端的隐藏任务与内部草稿对公开入口按不存在处理。`DELETE /api/v1/tasks/:id` 只把当前账号任务写入 `user_hidden_at`，成功返回 `{"deleted":true}`，同账号重复删除幂等；**不取消任务、不退款、不删除文件或素材**，也不允许删除内部草稿。停止运行仍使用独立取消接口 `POST /api/v1/tasks/:id/cancel`（画布定位走 `/api/v1/canvas/tasks/stop`）。
- **计费开关**：关闭 `creditsEnabled` 时任务仍可创建与生成、继续写用量/日志并保留任务级幂等，但不创建账单、不预占、不扣费；开启时在同一创建事务内预占。开关在创建时读取，运行期间切换不追溯改写已创建任务/草稿的计费路径（见 [系统配置](system-settings.md)）。

### AI 创建工作流草稿
- `POST /api/v1/workflows/agent-draft`：`POST` 请求保留 `prompt`、`model`、`channelId`、`protocol`、`references` 等字段，新增必填 `idempotencyKey`；同键同指纹重放返回原草稿/处理中状态，同键不同指纹 409 `idempotency_key_conflict`，已过期草稿重放不新建也不重新生成。成功响应返回 `{draft, warnings, model, draftId, status, completedAt, expiresAt, billingStatus}`（`billingStatus` 为关联账单状态；未创建账单时为 `unbilled`）；处理中返回 `status=processing`、`draftId` 等标识且不含空 `draft`（前端不得对空 draft 规范化）；失败使用统一错误信封，不返回未持久化的成功结果。
- `GET /api/v1/workflows/agent-drafts`：仅当前登录账号；查询 `page`/`pageSize`（默认 20，`pageSize>100` 按 20 处理），按创建时间倒序返回处理中与未过期成功草稿摘要 `{items: [{draftId, status, model, prompt, completedAt, expiresAt, createdAt}]}`。
- `GET /api/v1/workflows/agent-drafts/:id`：仅本人可取回；返回与创建成功相同的草稿契约；成功完成后 `expiresAt = completedAt + 24h`，`now >= expiresAt` 或正文已清理返回 400 `invalid_argument`（草稿已过期），不存在/非本人返回 404 `not_found`。读取不续期；草稿不进入任务列表、作品历史、活跃计数或素材库。
- 草稿列表/详情在 `expiresAt` 或 `content_purged_at` 之后即不可读取，不等待清理 worker 执行。

### 管理端账单核查与批量审核
- `GET /api/admin/billing-orders`：管理员登录；查询 `status`（默认 `review`，支持 `all` 或具体账单状态）、`keyword`、`page`、`pageSize`，返回 `{orders, total}`。每条账单在基础字段外包含 `reviewVersion`、`allowedActions`、`blockedReason`、`taskStatus`、`taskActive`、`providerSubmitted`、`delivered`、`evidenceAvailable`、`reviewReason`、`billingUnit`。`status=review` 中的 40 分钟以上 running 只是核查提示，不是退款依据。
- `POST /api/admin/billing-orders/:id/reconcile`：管理员登录；请求 `{reviewVersion, note}`（`note` 依据必填）。返回 `{id, outcome, status, reason, msg, reviewVersion, allowedActions, taskStatus, stillRunning, queryKind, queryMessage}`。活动任务只记录核查并返回 `allowedActions=["reconcile"]`，不结算、不退款、不自动取消；查单不支持/无权/未决/失败均不猜测改账，只有已确认任务终态且证据明确才进入统一终态收敛。`reviewVersion` 缺失 400，版本不一致 409 `conflict`。核查通过只读 `TaskExecutorQuerier` 按 `execution_kind` 分派 generation/workflows 在 45 秒上限内查单（普通协议轮询上游，工作流读 Comfy Bridge 落库行或轮询 RunningHub，查询不写任务/账单）；`queryKind` 区分 `unsupported`/`unauthorized`/`pending`/`query_failed`/`terminal`（无执行器时兼容返回 `no_executor`）。
- `POST /api/admin/billing-orders/:id/settle-uncertain`：仅管理员处理非活动 `uncertain` 账单；请求 `reviewVersion`、`note` 与 `amountMicrocredits`/`durationMs`/`inputTokens`/`outputTokens`/`cachedTokens`/`cacheWriteTokens`/`providerRequestId` 等证据；证据/备注缺失或非法返回 400，版本/状态冲突返回 409，成功返回最新账单核对结果（含 `reviewVersion`/`allowedActions`）。
- `POST /api/admin/billing-orders/:id/refund-uncertain`：仅管理员处理非活动 `uncertain` 账单；请求 `reviewVersion` 与 `note`（必填），退回预授权；版本/状态冲突 409。
- `POST /api/admin/billing-orders/:id/restore-refunded`：仅管理员处理 `refunded` 账单；请求 `reviewVersion`、`note`、`action`（`charge` 补扣，缺省按 `charge`；`waive` 仅免除不写扣费流水），`charge` 还需按计费模式提供证据；不自动补扣晚到成功或自动任务。
- `POST /api/admin/billing-orders/batch-review`：管理员登录；请求 `{items: [{id, action, reviewVersion, note, ...证据}], note}`。仅支持 `action=reconcile|settle|refund`（批量不支持补扣/免除），1–100 条；按 ID 去重，同一 ID 冲突动作整批返回 409 `conflict`；单项未填 `note` 可复用顶层 `note`。成功响应使用标准信封，`data` 为 `{items: [{id, outcome, status?, reason?, msg?}], succeededCount, processingCount, failedCount}`：按原顺序返回，`failed` 计入 `failedCount`，`processing`/`review` 计入 `processingCount`，其余计入 `succeededCount`；每单独立事务，局部业务失败按项返回，不泄漏数据库错误。整批输入非法（空、超过 100、未知动作等）返回 4xx。
- 原通用单条/批量核对路由已删除且不保留别名/兼容 handler（路由 golden 与契约测试负向断言）；`POST /api/admin/payment/anomalies/:id/resolve` 属于支付异常处理，保持独立。
- 人工核对动作全部要求管理员、版本校验、证据/备注校验、CAS 状态迁移与管理员审计；收银/账户流水与审计同事务，审计失败整体回滚。
- 画布写路径统一 `PATCH /api/v1/canvas-projects/:id/operations`（幂等 `mutationId` 回执 + 行 revision CAS）；分享公开只读走 `GET /api/public/canvas-shares/:token` 与 `/resources/:resourceId/file`。
- 已移除 `/api/v1/images/generations`、`/api/v1/images/edits`、`/api/v1/audio/speech`、`POST /api/v1/videos`、站内 `/chat/completions` 与 `/responses` 代理等旧路径，不保留别名或重定向。
- 探针与指标位于根路由：`/healthz`（存活）、`/readyz`（数据库/Redis/迁移版本/worker/关停状态，未就绪返回 503）、`/metrics`（可选 `METRICS_TOKEN` Bearer 保护）；不保留 `/api/health`。
