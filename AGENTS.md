# AGENTS.md

本文档用于约束本项目中的 AI / 自动化开发行为。开发时优先遵循本文件，其次遵循用户当前消息。文档、注释与代码必须保持一致；文档与代码冲突时，先核对代码与测试，再同步修正文档。

## 基本原则

- 先读现有代码，再动手修改，优先沿用项目已有结构和写法。
- 单文件行数硬上限统一为 **1200 行**（`web/scripts/check-boundaries.mjs` 与 AGENTS 唯一阈值，不再使用 500/1000 等其他阈值）；关键模块仍鼓励拆小。
- 代码分层清晰、边界清晰、无过度耦合、无循环依赖，文件夹内文件职责清晰；优先采用成熟模块化设计。
- 写代码保持最少行数，能简单实现就不要引入复杂抽象；不做只转发一层的包装组件/接口。
- 标准格式、协议、解析、压缩、加密、日期等通用能力优先使用成熟稳定的库，不要手写底层实现，除非用户明确要求或项目已有实现必须沿用。
- 不要为了“兼容更多场景”写大量分支，只实现当前明确需要的功能。
- 项目尚未上线，**不需要兼容旧数据**：表结构或字段调整时直接按新设计修改，不写旧字段兼容、数据迁移兜底或删除旧表的清理逻辑；**未发布前允许直接修改 `00001_init.go` 基线**（不追加 `00002+` 修旧库迁移），正式发布冻结后只能追加新版本。开发/部署环境按 [本地开发](docs/backend/local-development.md) 的五步流程重置数据库与浏览器持久化。
- 修改完成后按范围执行验证：后端 `gofmt`、`go build ./...`、`go test -count=1 ./...`、`go vet ./...`、`go test ./internal/archtest`（涉及并发再跑 `go test -race`）；前端 `bun run typecheck`、`bun run test:run`、`bun run test:boundaries`、`bun run check:boundaries`，涉及构建/打包时执行 `bun run build`。
- 不要改无关文件，不要顺手重构、禁止重复造轮子、禁止引入功能重叠的两套库。
- 用户已批准的方案内可直接修改必要文件；超出方案范围或涉及破坏性操作时先说明。
- 如果工作区已有用户改动，不要回滚，不要覆盖；只在必要范围内追加修改。
- 关键模块公开 API、事务/锁/状态机/安全边界/状态迁移与关键配置必须补中文注释。

## 反复提醒沉淀

- 如果开发过程中总是遇到某个问题，或者用户反复提醒同一个注意事项，需要把该注意事项补充到本文件。
- 补充时写成明确、可执行的规则，避免只写模糊描述。
- 新规则应放到最相关的章节；找不到合适章节时放到“项目注意事项”。

## 后端规范

- 后端使用 Go 1.26 + Gin + GORM（与根目录 `go.mod` 一致）；传输层位于 `internal/transport/`，业务实现位于 `internal/modules/<能力>/`，基础能力位于 `internal/platform/` 与 `internal/shared/`。旧 `internal/service`、`internal/handler`、`internal/repository`、`internal/model` 已从构建移除，禁止新增旧技术层代码或别名包。
- 模块公开 API 约束：`service/operations.go` 与 `service/public_facade.go` 已全部删除，禁止恢复；禁止任何 `type X = model.X` / `type X = repository.X` / `var X = repository.X` 重导出（archtest `TestNoModuleFacadeReexports` 基线为空）。`settings/logs/users/auth/storage/billing/channels/payment/generation/admin` 的公开 DTO 与持久化实体统一定义在模块 `dto/`（`model/` 仅保留 canvas/workflows 内部模型）；跨模块 DTO/能力通过模块 `dto`、显式 `store` 参数公开函数或 `Service` 方法暴露。`generation/application.Deps` 按领域分组为 `Identity/Settings/Channels/Workflows/Billing/Logs/Storage/Media/Runtime/Admin`，禁止恢复单层 god-struct。登录用户/操作者 DTO 统一使用 `internal/shared/userprincipal`（`AuthUser` 与含 `UserGroup` 的 `Actor`），handler/application 不得重复定义并逐字段复制；任务/支付/设置/资源/会话日志等契约直接使用模块 `dto` 类型，不在 bootstrap 逐字段搬运。
- 错误体系统一为 `*kernel.AppError` 与 `kernel.NewBusinessError(reason, message)`，HTTP 状态由 `kernel.StatusForReason` 统一映射；禁止新增实现 `Code() string` 的领域错误或 `httpx` 旧分支。`POST /api/v1/resources/access` 批量单项错误作为数据记录保留 `error: {code, reason, msg}`（`code` 为 HTTP 状态），不得删除或改名。
- 长耗时外部调用不得置于数据库事务内：工作流任务计费预占、任务记录与不可变执行计划（`tasks.workflow_plan_json`）同事务预建，上游提交在事务提交后执行且只读取已持久化计划、不重新解析默认值；`runninghub`/`comfyui` 工作流任务由 `workflows` 域提交/补偿，统一生成 worker 必须跳过；预建超时由 `workflow-prepared-recovery` worker 失败+收敛计费；任务状态条件更新使用 CAS，不得整行保存覆盖未投影字段。任务列表过滤（`type`/`source`/`status`/`activeOnly`/`projectId`）与分页全部在服务端完成，新增筛选必须同步索引、initschema 与契约测试。
- **任务交付与计费规则**（[ADR 0007](docs/adr/0007-task-delivery-billing-reconciliation.md)）：任务成功先持久化结果与 `tasks.settlement_evidence_json` 证据快照并交付，再在同一事务调用 `billing.FinalizeTaskOutcomeInTx` 尝试结算；业务性结算失败（余额不足/证据缺失/金额非法）不回滚成功任务而是将账单置 `uncertain`，基础设施错误才回滚重试；上游成功但结果保存失败写任务 `failed` + `result_persistence_failed` + 账单 `uncertain`，绝不静默退款；`failed/cancelled` 仅在确认未提交上游、无交付/无媒体恢复/无结果保存失败时退款，否则 `uncertain`。所有账单状态迁移走唯一 CAS 状态机入口；`billing_orders` 幂等键按 `(user_id, idempotency_key)` 唯一并保存 `request_hash`，同键不同指纹返回 409 `idempotency_key_conflict`。`billing-reconcile` worker 收敛终态任务与未终态账单，`billing-auto-refund` 明确排除已交付/恢复/结果保存失败/上游成功/`uncertain` 订单；已退款后晚到作品不自动补扣，仅管理员显式 `restore-refunded`。人工核对入口为 `settle-uncertain`/`refund-uncertain`/`restore-refunded`（管理员、证据与备注必填、CAS+审计）。
- 存储运行时策略（`storage.Service.runtimePolicy`）读取失败必须显式向上返回错误，不得静默回退默认策略；用户 `credits` 仅由算力账户投影（`billing.AvailableCredits`/`CreditAccount.AvailableMicrocredits`），不得恢复 `users.credits` 持久列或回退读取。公开存储配置唯一来源为 `GET /api/storage/config`（`settings.Public` 不再投影 `storage`）；配置真相在 storage 模块的 `storage_settings`/`storage_locations`。
- 支付配置字段单一来源为 `internal/modules/payment/service/gateway/config_fields.go`（与插件 Descriptor 契约测试对账）：统一使用 `siteOrigin`（不得恢复 `publicBaseUrl`），支付宝必填 `sellerId`；配置快照插件版本不匹配返回 `requiresReconfigure` 且禁止用旧配置下单。支付异常（如 `closed_order_paid`）写 `payment_anomalies` 一等表并由管理端人工处理（`open → resolved|ignored`，备注必填、CAS+审计），**不实现网关自动原路退款**；支付插件 RPC 可执行体构造时只读解析、stdout/stderr 并发限流，生产禁止运行时 `go build`（仅 `PAYMENT_PLUGIN_DEV_BUILD=true` 本地显式开启）。
- 自定义/本地渠道已彻底下线：禁止恢复旧用户自定义渠道权限列、功能开关中的自定义渠道字段、前端直连渠道凭据或旧代理端口；任务请求不得携带本地渠道凭据。
- 高风险 HTTP 契约由 `internal/archtest/contract_test.go` 与路由 golden 强制对账：任务/支付/设置/资源 Go JSON tag 与前端类型关键字段、`users.credits` 投影、无旧 `Code()` 错误分支及关键路由入口；修改契约必须同步文档、测试与前端类型。
- 数据库只支持 **SQLite + PostgreSQL**（`STORAGE_DRIVER=sqlite|postgres`，默认 `postgres`），不引入 MySQL 分支；版本化迁移见 [ADR 0003](docs/adr/0003-versioned-migrations.md) 与 [数据库说明](docs/backend/backend-database.md)。
- `handler/` 只处理 HTTP 入参、调用用例/服务、返回统一信封；请求体统一使用 `httpx.DecodeJSON` / `DecodeJSONWithLimit` / `DecodeOptionalJSON`，禁止 `json.NewDecoder` 解析业务请求，禁止私有 JSON body 解析辅助函数。
- `service/` 放业务逻辑、默认值、校验、时间、ID、鉴权等处理；`application/` 放用例编排（`generation/application.Deps` 按领域分组）；`repository/` 只做数据库访问与 GORM 查询；`dto/` 定义公开 DTO、持久化实体结构体与枚举（settings/logs/users/auth/storage/billing/channels/payment/generation/admin）；`model/` 仅保留 canvas/workflows 内部持久化模型与枚举。列表接口的过滤、分页与标签筛选在服务端完成。
- **统一 HTTP 响应契约**（详见 [接口响应约定](docs/backend/api-response.md)）：
  - 成功：HTTP `200`（创建类可显式 `201`）返回 `{ code: 0, data, msg: "ok" }`，分页/列表数据放在 `data` 内。
  - 失败：一律使用真实 HTTP `4xx/5xx`，**不再返回 `200 + code: 1`**；响应体 `{ code: 1, reason, data?, msg, retryable? }`。
  - `reason` 只输出在顶层稳定字段；不向 `data` 复制 `reason`，不输出 `data.errorCode`；前端只读取顶层 `reason`，不解析 `msg`。
  - 未分类错误固定 500 + `reason=internal` + `msg="内部错误"`，完整错误只写服务端日志（带请求 ID），禁止回显 SQL/路径/上游响应。
  - 二进制/流式/SSE 首字节前失败仍返回 JSON 错误信封；首字节后失败只记日志并中止流。
- **认证双轨**（详见 [认证与短信模块](docs/backend/auth-module.md) / [ADR 0002](docs/adr/0002-auth-cookie-bearer.md)）：
  - 浏览器会话使用 HttpOnly Cookie：`mfncanvas_access`（`Path=/api`）与 `mfncanvas_refresh`（`Path=/api/auth`），`SameSite=Lax`，生产/TLS `Secure`；响应体不返回 token，前端不读写 token。
  - 机器调用使用 `/api/auth/token`、`/token/refresh`、`/token/revoke` 返回 `{accessToken, refreshToken, expiresIn, user}`，永不设置 Cookie，拒绝仅 Cookie 认证。
  - 带 `Authorization` 的请求只走 Bearer；格式非法/空 token 直接 401，绝不回退 Cookie；Bearer 不读 Cookie、跳过 CSRF。
  - Cookie 认证的写请求与会写 Cookie 的认证端点必须通过 CSRF 同源校验（缺失 `Origin`/`Referer`、`Origin: null`、跨源均 403 `csrf_failed`）。
- 新增数据表时：在 `internal/platform/database/migrations/00001_init.go` 的 `initModels()` / `initschema/` 中定义最终结构（**未发布前直接改 00001 基线**；正式发布冻结后只能追加新版本迁移），显式归属唯一模块，并同步更新 `docs/backend/backend-database.md` 的表归属矩阵（13 模块）与 `internal/archtest/schema_ownership_test.go` 的运行时模型清单；schema 无数据库外键约束（禁止添加 FK/GORM 关系声明，逻辑引用由业务事务维护）。`task_text_delta` 保持单数表名，不得改回复数。
- 运行时配置集中在 `internal/platform/config`（结构体 + env 标签 + 聚合校验）；生产模式（`APP_ENV=production` 或 `RENDER=true`）强校验并拒绝启动：`ADMIN_PASSWORD` 必填且 ≥12 位非 `mfncanvas`（`ADMIN_PHONE` 无默认、可选）、`JWT_SECRET` 必填 ≥32 且非默认、`DATA_ENCRYPT_KEY` 必填、`PUBLIC_BASE_URL` 必填且为合法 URL、`METRICS_TOKEN` 必填 ≥16、`DATABASE_DSN` 必填；开发模式留空时临时生成密钥/回落开发默认并告警；错误信息不打印密钥值。`MCP_ALLOWED_PRIVATE_HOSTS` 为 MCP 专用白名单，独立于 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS`。
- 统一出站走 `internal/platform/outbound`，禁止裸 `http.Client`/http.Get/Post/Head/DefaultTransport 与第三方 HTTP 客户端（archtest 强制）；对象存储、AI 代理、图片代理、MCP 均需防 SSRF 与重定向逐跳校验；视频代理必须在写响应头前校验上游状态/`video/*` 内容类型/Content-Length，超限不得伪装完整 200。
- 装配顺序必须无环：`bootstrap` 禁止用 `var` 声明模块 service 类型做延迟绑定或循环赋值（archtest 强制），禁止包级 `init` 副作用与包级可变缓存/函数变量；报价、选模、能力准入、计费用量推导与渠道探测等业务规则归属对应模块，不写在 bootstrap。
- `internal/shared` 只保留纯共享类型/规则（禁止 GORM 与云厂商 SDK）；管理审计持久化归 `internal/platform/audit`，对象存储驱动归 `internal/platform/storage`。无引用的导出函数/类型属于死导出，必须消除（archtest `TestNoUnusedExportedFunctionsAndTypes` 基线为空）。
- `handler/` 禁止导入 `platform/database`（或 `gorm.io/*`、`repository`、`model`）；响应必须使用显式 DTO，禁止 `map[string]any`/`gin.H`（包括 `httpx.OK`/SelectorExpr 与 `httpx.Response{Data: map}`，archtest 强制）。
- 后台 worker 统一由 bootstrap 生命周期托管：`Lifecycle` 用显式互斥量/计数/关闭标志实现 `GoTask`/`GoWorker`，接收 `context.Context`、可取消、可等待（WaitGroup），关停只中止执行不写业务 `cancelled`；调度器 `Stop` 带超时与取消传播；禁止裸 `go func()` 常驻循环与包级可变状态（archtest 强制）。
- 中间件固定顺序 `RequestID → AccessLog → Metrics → Recover → CORS → CSRF`；访问日志只记录 `c.FullPath()` 路由模板不记录原始路径/query；错误日志对 URL userinfo/Bearer Token/密钥参数脱敏；`/readyz` 共享带超时 checkCtx；`/metrics` 生产要求 `METRICS_TOKEN` 常量时间校验；只注册真实采集的指标。

## 后端模块结构与边界速查

```text
cmd/
  server/main.go             # 仅 config.Load + bootstrap.Run(ctx)
  migrate/main.go            # 版本化迁移 up/down/status（SQLite/PostgreSQL）
  payment-alipay/main.go     # 支付宝支付 RPC 插件可执行体
  payment-wechat/main.go     # 微信支付 RPC 插件可执行体
internal/
  platform/                  # 最底层，无业务概念
    audit/                   # 管理审计持久化（admin_audit_events）
    config/ kernel/ httpx/ secret/ outbound/ observability/ database/ redis/
    storage/                 # 对象存储 Driver 多实现：s3(+tos v2)/cos/qiniu/oss（官方 SDK）
  shared/                    # 跨模块可复用纯领域/规则/端口（无 GORM、云 SDK 与模块间业务编排）
    assets/                  # Resource access 策略（Purpose/Variant/Delivery）
    billingrules/ mediaconfig/ paymentrules/ pricing/ taskstate/ verifications/
    eventstream/ userprincipal/ workspace/
    protocol/                # 声明式 manifest 加载/执行/校验
    pluginruntime/           # 插件生命周期/发行包/支付插件清单
  modules/
    settings/                # 站点/公开/认证/功能开关/运行时配额/日志清理/公告（非存储、非渠道）
    logs/                    # api_call_logs 写入/查询/脱敏/清理/生成内容快照
    users/                   # 用户、分组、素材、用户数据快照、Agent Skill、用户配置
    auth/                    # 登录/会话/Cookie+Bearer token/短信/验证码/账号安全
    storage/                 # 存储配置/测试票据、resources、配额、上传/下载访问、offload、playback、grants
    billing/                 # 算力账户/流水/账单/定价/充值/会员/兑换码；billing/team 扩展骨架（不挂路由）
    channels/                # model_channels、channel_models、逻辑模型、能力合同、协议绑定、AI 渠道代理
    payment/                 # 支付渠道配置、支付订单、通知履约、对账（复用 billing 权益）
    generation/              # 任务状态机、提交/轮询/取消/终态、媒体恢复、协议执行、文本/音频/视频/图片执行器
    canvas/                  # document 纯领域包、项目/同步/租约/分享/库/删除/实时/资源守卫/限流
    workflows/               # 创作工作流、RunningHub/Comfy 桥接
    analytics/               # 运营总览/分析/CSV（只读聚合，顶层模块）
    admin/                   # 管理端跨模块聚合（用户详情、插件、系统设置聚合等），顶层模块
  transport/
    middleware/              # auth、csrf、cors、storage_readonly 等
    router/                  # 仅组装 middleware 与各模块路由，不写业务/SQL
  bootstrap/                 # 构造模块、依赖装配、迁移校验、worker/servers/优雅关闭
  archtest/                  # 架构约束测试（go list / AST）
  webdist/                   # 托管 SPA 静态产物与回退
```

> 画布纯领域文档算法位于 `internal/modules/canvas/document/`；HTTP 路由只在 `internal/transport/router/` 组装中间件与 handler，不写业务/SQL。

**模块依赖 DAG（写入 `internal/archtest/arch_test.go` 的显式白名单，禁止白名单外 import）**

```mermaid
flowchart LR
  subgraph sharedpkg [shared 公共包（非模块，可按规则直接引用）]
    audit
    protocol
    pluginruntime
  end
  subgraph base [基础模块]
    settings
    logs
    users
    auth
  end
  subgraph core [业务模块]
    storage
    billing
    channels
    payment
    generation
    canvas
    workflows
  end
  subgraph top [顶层只读/聚合模块]
    analytics
    admin
  end
  auth --> users
  auth --> settings
  auth --> audit
  settings --> audit
  users --> settings
  users --> audit
  users --> storage
  logs --> settings
  logs --> storage
  storage --> settings
  storage --> audit
  billing --> settings
  billing --> users
  billing --> audit
  channels --> settings
  channels --> logs
  payment --> billing
  payment --> users
  payment --> storage
  payment --> settings
  payment --> audit
  generation --> channels
  generation --> billing
  generation --> storage
  generation --> logs
  generation --> settings
  generation --> protocol
  generation --> pluginruntime
  canvas --> generation
  canvas --> storage
  canvas --> logs
  canvas --> settings
  workflows --> generation
  workflows --> channels
  workflows --> storage
  workflows --> logs
  workflows --> settings
  analytics --> logs
  analytics --> generation
  analytics --> billing
  analytics --> users
  analytics --> storage
  analytics --> channels
  admin --> settings
  admin --> users
  admin --> storage
  admin --> logs
  admin --> billing
  admin --> channels
  admin --> payment
  admin --> workflows
  admin --> auth
  admin --> generation
```

**模块 public service 清单与边界速查**（完整说明见 [ADR 0001](docs/adr/0001-modular-monolith-dag.md)；跨模块只允许调用下列公开能力，禁止导入其他模块的 `model`/`repository`）

| 模块 | 公开能力 | 持有表 |
| --- | --- | --- |
| `settings` | `GetPublic`/`GetAdmin`/`SaveAdmin(input, actor)`、`RuntimePolicy`、`FeatureEnabled`、`LogCleanupPolicy`、`RefreshSchedulers` | `settings`、`banner_announcements` |
| `logs` | `LogAPICall(ctx, entry)` 唯一写入口、`LogProxyCall`/`LogTaskCall`/`LogWorkflowCall`、`QueryAdmin`、`GetAdminDetail`、`Cleanup`、`ChannelHealth`、`ExportCSV` | `api_call_logs` |
| `users` | `GetProfile`/`UpdateProfile`、`AdminList`/`Detail`/`BatchBan`、素材 CRUD、`UserDataSnapshot`、`SkillService`、`Get/SaveUserConfig` | `users`、`user_configs`、`user_groups`、`assets`、`asset_folders`、`official_assets`、`agent_skills`、`agent_skill_files` |
| `auth` | `Login`/`Register`/`Refresh`/`Logout`、`IssueTokenPair`/`Rotate`/`Revoke`、`Authenticate`、验证码/短信/票据、会话管理 | `user_sessions`、`login_logs`、`risk_events`、`sms_send_records` |
| `storage` | `StorageConfig`、`SaveAdminStorageSettings`、`TestConnection`、`ResourceService`、`UploadService`、Offload/Deletion worker、`Quota`/`Grants` | `resources`、`storage_locations`、`upload_reservations`、`resource_deletion_jobs`、`resource_offload_jobs`、用户存储表 |
| `billing` | `CreditService`、`MembershipService`、`Topup`/`RedeemService`、`Quote`、`BillingWorker`；`billing/team` 骨架 | `credit_accounts`、`credit_ledger_entries`、`billing_orders`、`membership_periods`、`topup_products`、`redeem_*`、`teams`/团队骨架 |
| `payment` | `ProviderConfig`、`CreateOrder`、`HandleNotification`、`Reconcile`、`ListOrders`/`Detail`、`PaymentAnomaly` 列表/详情/处理（手动登记，不自动退款）、`RefreshPaymentPlugins` | `payment_provider_configs`、`payment_orders`、`payment_notifications`、`payment_anomalies`、对账表 |
| `channels` | `ResolveLogicalModel`/`Route`、`PublicModels`/`ModelCatalog`/`Quote`、`AdminChannelModelService`、`TestChannelModel`、`AIProxy`、`ChannelHealth`、`RouteCache` | `model_channels`、`channel_models`、`channel_model_price_tiers`、`logical_model*`、能力模板/快照 |
| `generation` | `TaskService`（Create/List/Get/Batch/Cancel/RecoverMedia/Delete/TextEvents）、`VideoAnalysisService`、`TaskWorker`、`TaskStateMachine`、`ProtocolExecutor`、`BillingHook`、`billing-reconcile` worker、终态证据快照 | `tasks`（含 `workflow_plan_json`/`settlement_evidence_json`）、`task_logs`、`task_text_delta`、`route_attempts`、生成历史表 |
| `canvas` | `ProjectService`、`SyncService`、`LeaseService`、`ShareService`、`RealtimeHub`、`RateLimiter`、`AssetGuard` | `canvas_projects`、`canvas_edit_leases`、`canvas_mutation_receipts`、`canvas_shares`（`owner_key`） |
| `workflows` | `UserWorkflowService`、`WorkflowExecutor`、`ComfyBridgeService`、`RunningHubClient` | `creative_workflows`、`comfy_bridges`、`comfy_bridge_requests` |
| `analytics` | `Overview`、`RequestAnalytics`、`ExportCSV`（只读聚合） | 无（只读其他模块公开 Reader） |
| `admin` | `AdminOverviewService`、`UserDetailAggregator`、`SecurityService`、`PluginAdminService` | 内容表 `prompts`、`prompt_categories`、`tools`、`tool_favorites`、插件状态表 |

## 前端规范

- 前端使用 Vite + React Router（数据路由）、React、TypeScript、Ant Design、Tailwind CSS、Zustand、TanStack Query，包管理器与锁文件统一为 Bun（`web/bun.lock`）。
- 编写 Ant Design 相关代码时，参考 https://ant.design/llms-full.txt 理解组件 API、示例和设计规范，并优先结合项目当前 antd 版本与既有写法。
- 唯一请求层为 `web/src/shared/api/client.ts`（`credentials: "include"` Cookie 认证、401 single-flight 刷新、统一 `ApiError` 读取顶层 `reason`、CSRF 由同源 Cookie 与服务端校验）；禁止直连 axios 或其他 fetch 封装，禁止读写认证 token 或 `Authorization` 头。
- **前端 feature 清单（实际目录，禁止新增无归属 feature）**：`web/src/features/{account,admin,asset-state,assets,auth,canvas,inspiration,layout,plugins,prompts,runtime,workbench,workflows}`。跨 feature 只能通过公开 `index.ts`；运行时组合根位于 `web/src/features/runtime/`。
- **`web/src/types/` 归属规则**：`web/src/types/` 游离目录已移除。通用跨 feature 类型放在 `web/src/shared/types/`（如 `state-ports.ts`、资源/画布/媒体/Agent 类型）；仅单个 feature 使用的类型放在该 feature 的类型目录或 `services/api` 内，不得在 `features/`/`shared/` 之外新建类型目录。跨层依赖通过端口回调/构造器显式注入，禁止动态 `import` 全局 store。
- 通用媒体存储与媒体预览组件位于 `web/src/shared/media/` 与 `web/src/shared/components/media/`；素材持久化 store 独立在 `features/asset-state/`，作为 runtime 与 assets UI 的无循环公共入口；旧 `web/src/{components,lib,hooks,constant,services,stores}` 目录保持清空。
- 已经放在全局 store 或全局 hook 中的状态/动作，组件需要时直接使用对应 store/hook，不要为了“纯组件”层层透传 props；避免组件参数过多。
- 全局组件、常量、配置等全局性质内容不要作为 props/参数层层传递；哪里需要就在哪里直接从对应全局入口获取。
- 多个页面重复出现的 UI 副作用动作（复制并提示、下载并提示、统一确认弹窗）优先抽成 `web/src/shared/hooks/` 全局 hook；不要放进 store，除非确实是需要共享/订阅的状态。
- **画布目录规范**：可复用的画布组件归 `features/canvas/components/`，跨页面公共画布 hooks 归 `features/canvas/hooks/`，纯算法/同步/状态/服务归 `features/canvas/{lib,services,stores}/`；路由页面私有结构与私有 hooks 保留在 `features/canvas/workspace/[id]/{components,hooks}/`；`app/(user)/canvas/` 仅保留路由壳。
- 页面里只有一个主业务组件时直接写在 `page.tsx`，不要单独拆 `Manager` 组件再传一堆 props；不要新增只做简单转发的组件。
- 页面私有 hook 放在对应页面目录下，例如 `admin/assets/use-admin-assets.ts`；只有多个页面真实复用的 hook 才放到外层 `hooks/`。
- 管理后台页面私有组件放到各自页面目录的 `components/` 下（如 `admin/assets/components/`、`admin/prompts/components/`）；不要为单页面使用放到 `admin/components/` 共享目录。
- 管理后台主题、背景、卡片阴影、表格配色等统一在 `web/src/shared/lib/app-theme.ts`、`AppProviders` 或必要的全局 CSS 作用域中配置；页面私有组件不要自己写 `dark ? ...` 主题分支。
- 生成任务只使用 `web/src/shared/generation-runtime.ts` 单轨状态机（`xstate`，端口注入，无 feature 依赖），画布与工作台共享；禁止恢复旧双轨执行器或手写取消/重试/SSE/队列状态机（队列用 `p-queue`、重试用 `p-retry`、SSE 用 `eventsource-parser`、本地文档/API schema 用 `zod`、测试 HTTP mock 用 `msw`）。
- 本地数据硬切：`local-document-store` 使用 `idb` + `p-queue` + `navigator.locks` + epoch + `zod` 校验并按账号 scope 隔离；`localStorage` 只用于极小 UI 偏好，不得读写认证 token、业务凭据（如渠道 `apiKey`）或大 JSON，Codex 本地 Agent token 仅保留当前会话内存连接信息；保留 `announcement-banner`、`canvas-node-hover-toolbar`、`device-id` 等正常 UI/设备偏好 store。
- **本地优先、云端权威**（[ADR 0008](docs/adr/0008-frontend-local-first-sync.md)）：画布/素材写入先 durable 落 IndexedDB 成功再异步同步云端；云端失败不回滚本地、保留每账号 scope 的 outbox/journal 并提示“本地已保存、云端排队/同步失败”；`idb-store` 打开/读写/删除失败必须抛 `StorageError`，禁止静默返回假成功（仅显式可选 UI 偏好可用 `tryGet`/`trySet` 并提示降级）；列表/素材库/选择器只把经过同一搜索/排序/筛选的本地 pending 项与服务端分页合并并标记“待同步”，不隐藏远端为空时的本地 pending 项；删除先写本地 tombstone/outbox 且只作用于明确选中的可见 ID（或确认后的服务端 total 删除），远端确认后再清理本地；重试复用同一 `mutationId`，`canvas_revision_conflict` 三路 rebase 有限重放、冲突保留 recovery 副本与差异提示；`CanvasSyncPendingError` 只表示本地已保存待云端确认，不更改 mutation 身份；切号前先 flush 当前 scope，旧账号队列保留在旧 scope 不合并；损坏文档/日志写恢复备份并可导出，不静默删除。
- 保留当前有效参数 `vquality`、`videoSize`（活跃于模型定价、视频设置/生成请求与 Canvas Agent 配置）；只清理旧数字后缀/旧模式/旧回填分支。
- 组件优先使用函数组件和现有 hooks，不新增大型状态管理方案；UI 图标优先使用 `lucide-react` 或项目已使用的 Ant Design 图标；页面文案保持中文。
- 不要为复杂逻辑硬塞进组件；优先抽同目录工具函数/小组件；样式优先 Tailwind className 或少量内联 style，不新增大量全局 CSS；`globals.css` 只放基础变量、重置、通用样式与必要的第三方覆盖。
- 代码尽量短小直接，少拆不必要组件，少做多层 props 传递。
- 前端业务数据需要浏览器本地持久化时使用既有 IndexedDB 封装（`shared/lib/idb-store.ts` / `scoped-idb-store.ts`）并按账号 scope 隔离。

## 画布 UI 规范

- 做画布前端 UI 时必须遵循当前画布主题；优先使用 `canvasThemes`、`useThemeStore` 或 Ant Design `ConfigProvider` token；不要硬编码黑白、stone、slate 等颜色导致浅色/深色不一致。
- 新增画布按钮、弹窗、浮层时，尽量复用已有工具栏、节点面板、Modal 的视觉风格。
- 画布顶部工具栏和状态信息优先采用极简扁平风格：无边框、无阴影、无胶囊背景，融入整体背景，弱化按钮感，仅保留轻微 hover 反馈。
- 图片节点尺寸逻辑要尊重原始比例，除非功能明确要求自由变形。
- 批量生成、多图展示、助手面板等画布交互要尽量简洁，不要占用过多画布空间。

## 部署、CI 与 Agent 规范

- 部署配置与代码同源维护：`Dockerfile` Go 版本必须与 `go.mod` 一致（当前 `golang:1.26-alpine`），构建 `cmd/server`、`cmd/migrate`、`cmd/payment-alipay`、`cmd/payment-wechat`，复制 `plugin-packages/`，使用非 root 用户与 `HEALTHCHECK /readyz`（默认 `PORT=3000`）。
- `docker-compose.yml` 与 `docker-compose.local.yml` 保持同一结构：Postgres/Redis healthcheck、一次性 `migrate` 服务 + `depends_on.service_completed_successfully`、持久卷、`APP_ENV=production`、显式容器 `PORT=3000`、传入 `ADMIN_PASSWORD`/`METRICS_TOKEN`/`JWT_SECRET`/`DATA_ENCRYPT_KEY`/`PUBLIC_BASE_URL` 必填校验。`render.yaml` 使用 `healthCheckPath: /readyz`、`preDeployCommand: "/app/migrate up"`、持久盘与 Redis，不保留 `JWT_EXPIRE_HOURS`。
- 环境变量以 `.env.example` 与 `docs/backend/local-development.md` 为准：删旧变量（`JWT_EXPIRE_HOURS`、`PROMPT_DATA_DIR`、`CANVAS_PUBLIC_BASE_URL`、`CANVAS_ALLOW_PRIVATE_UPSTREAMS`、`CANVAS_MCP_ALLOWED_PRIVATE_HOSTS`）；新增 `MCP_ALLOWED_PRIVATE_HOSTS`（仅 MCP）与 `PAYMENT_PLUGIN_DEV_BUILD`（仅本地显式开启支付插件运行时构建）；`DATA_ENCRYPT_KEY` 是独立的凭据加密密钥（不是仅由 JWT 派生，轮换需重新录入凭据）；`ADMIN_PHONE` 无默认值、可选；`METRICS_TOKEN` 生产必填 ≥16。
- Docker/Compose/Render/发布包端口统一 `3000`；本地后端默认 `8080`，前端 dev `3000`。发布脚本 `scripts/build-release.sh` 仅使用 bun，打包迁移/支付可执行体、插件包、完整 `.env` 模板（`ADMIN_PASSWORD` 空占位）与迁移锁/破坏性保护/五步重置说明；`start-api.sh` 默认先迁移再启动且 `PORT=3000`。
- 迁移并发与保护：PostgreSQL 使用 goose session 级 advisory lock，SQLite 使用 `DATA_DIR/.migrate.lock` 文件锁；`cmd/migrate down` 首版/`-target=0` 默认拒绝，必须 `--allow-destructive` 或 `MIGRATE_ALLOW_DESTRUCTIVE=1`。
- CI（`.github/workflows/ci.yml`）必须覆盖：gofmt、`go vet`、`go build`、archtest（含 schema ownership 与物理 schema）、SQLite `go test -count=1 ./...`、关键并发包 `go test -race`、SQLite 与 PostgreSQL `migrate up/status/down/status/up`、PostgreSQL service 设置 `TEST_DATABASE_DSN` 运行数据库/并发/物理 schema 测试、`canvas-agent/native/comfy-bridge` 独立 Go 模块 gofmt/vet/test、前端 typecheck/vitest/边界自测/边界检查/build、Playwright 真实后端 E2E（`scripts/run-e2e.sh`）与 Docker 构建/镜像迁移 smoke（`/readyz`、无 token `/metrics` 401、带 `METRICS_TOKEN` 200、默认端口 3000）。
- 基线与快照治理：`internal/archtest/baseline.txt` 只减不增（`UPDATE_ARCH_BASELINE=1` 仅本地且拒绝新增条目）；`internal/transport/router/testdata/routes.golden` 本地变更需 `UPDATE_ROUTES_GOLDEN=1 ROUTES_GOLDEN_CONFIRM=1`；CI 环境禁止设置更新变量并在 diff 中拒绝基线/快照漂移。`plugin-conformance.yml` 使用 `./internal/shared/protocol` 覆盖官方协议包与支付包/支付 RPC 测试，并增加 `payment-plugins` 契约测试，以 Python 脚本校验插件包锁；插件包锁为仓库内固定基线，不依赖外部兄弟目录。历史一次性脚本已移除，禁止恢复旧目录引用。
- Canvas Agent：`canvas-agent/package.json`、`.codex-plugin/plugin.json`、`index.mjs`、`codex.mjs` 版本号同步（当前 `0.1.6`）；网页/README/features 推荐启动命令统一为 `npx -y @mfncanvas/canvas-agent@latest`；本地 Token 仅保存在 `~/.mfncanvas/codex-agent.json`（`0600`），服务只监听 `127.0.0.1` 并使用常量时间校验，站点会话只认 HttpOnly Cookie，本地 Agent Token 不写入 localStorage。
- `canvas-agent/native/comfy-bridge` 是独立 Go 模块，不随 npm 包发布；原未接入构建的 `canvas-agent/scripts/build-comfy-bridge.ts` 死代码已删除，禁止恢复无消费方的构建脚本。

## 文档规范

- README 保持简洁，只放项目介绍、核心功能、快速开始、端口/目录树与文档入口。
- `docs/index.md` 放给 AI 使用的文档索引；文档统一位于根目录 `docs/`（不存在 `docs/content/docs/` 或 Next.js 文档站）。
- 详细功能介绍写到 `docs/overview/features.md`，并与实际 feature 清单/接口一致。
- 后续待办写到 `docs/progress/todo.md`；已实现但还需要用户测试确认的事项写到 `docs/progress/pending-test.md`。
- `docs/progress/pending-test.md` 只记录当前版本实际可测试的变更；历史过程记录必须明确标记为“已归档历史”，不得保留“旧 `internal/service`/旧 handler 仍待迁移”“尚未完成”等与最终状态矛盾的内容；`CHANGELOG.md` 的 `Unreleased` 只保留版本级归纳。
- 每次 todo 事项完成后，先从 `docs/progress/todo.md` 移到 `docs/progress/pending-test.md`，不要直接写进正式功能说明；用户确认测试通过后再更新 `docs/overview/features.md`。
- 每次任务完成前，都要根据实际变更检查并更新 `docs/progress/todo.md` 和 `docs/progress/pending-test.md`；如果功能或待办没有变化，也要确认无需修改。
- 接口响应规则写到 `docs/backend/api-response.md`；数据库结构写到 `docs/backend/backend-database.md`；认证写到 `docs/backend/auth-module.md`；系统配置写到 `docs/backend/system-settings.md`；本地开发与重置流程写到 `docs/backend/local-development.md`。
- 架构决策记录位于 `docs/adr/`：模块 DAG（0001）、认证双轨（0002）、版本化迁移与迁移锁（0003）、存储一致性（0004）、运行时生命周期与可观测性（0005）、工作流任务两阶段提交与预建补偿（0006）、任务结果交付与计费待核对/幂等（0007）、前端本地优先同步与待同步可见性（0008）；重大架构变更必须新增或更新 ADR。
- 文档不要写过期日期；除非用户明确要求记录具体时间。文档中的链接、路径、命令、端口必须与仓库实际文件一致，禁止死链与旧目录树。

## 发版本流程

- 发版本时，先把 `CHANGELOG.md` 的 `Unreleased` 变更整理成新的版本记录，并保留空的 `Unreleased` 标题。
- 按当前版本号提升一个版本，更新根目录 `VERSION`。
- 将当前未提交的代码全部提交到 Git。
- 提交完成后，给当前提交打最新版本号对应的 tag，例如 `v0.0.5`。
- 发版本流程中不要执行编译、测试或构建，除非用户明确要求。

## 项目注意事项

- Docker 部署链路（镜像内 SPA 静态产物 `WEB_DIST_DIR=/app/web/dist`、非 root 运行、`HEALTHCHECK /readyz`、独立 `migrate` 服务与持久卷、生产必填 `ADMIN_PASSWORD`/`METRICS_TOKEN`）已写入 `Dockerfile`、Compose、`render.yaml`、`scripts/build-release.sh` 与 `docs/overview/docker.md`；修改部署文件时同步更新这些文档与 `.env.example`，不再保留过时说明。
- 团队功能未上线：仅保留 `internal/modules/billing/team` 骨架与 `teams`/`team_memberships`/`credit_transfers` 表及测试；禁止恢复团队路由、`CanvasTeamScope`、前端团队入口，也不要把骨架误认为已上线能力。
- 支付插件配置字段已统一为 `siteOrigin`（`config_fields.go` 为唯一来源，与插件 Descriptor 契约对账），旧 `publicBaseUrl` 字段名已删除，不得恢复；支付宝必填 `sellerId`。
