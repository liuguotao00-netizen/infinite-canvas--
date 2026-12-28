# AGENTS.md

本文档用于约束本项目中的 AI / 自动化开发行为。开发时优先遵循本文件，其次遵循用户当前消息。文档、注释与代码必须保持一致；文档与代码冲突时，先核对代码与测试，再同步修正文档。

## 基本原则
- 一个业务规则只有一个权威实现。
- 一个业务状态只有一个负责修改它的模块。
- 一个业务写入只有一个最外层事务。
- 一个收费任务只有一个真实建单入口。
- 一个生成请求只有一个规范输入构造流程。
- 一个跨模块接口必须有真实消费方和明确边界价值。
- 禁止只负责转发参数的 service、hook、adapter 和组件。
- 禁止为了兼容旧版本而保留两套实现。
- 禁止在 bootstrap、HTTP handler、React 组件中复制业务判定。
- 优先复用现有成熟库，保持单文件 1200 行硬上限（全仓后端非测试 Go 文件严格 `< 750` 行并由 `archtest` 永久守卫，`staticcheck -checks U1000` 零死代码）。
- 先读现有代码，再动手修改，优先沿用项目已有结构和写法。
- 单文件行数硬上限统一为 **1200 行**（`web/scripts/check-boundaries.mjs` 与 AGENTS 唯一阈值，不再使用 500/1000 等其他阈值）；后端非测试 Go 文件严格 `< 750` 行（由 `archtest` 永久守卫）。
- 代码分层清晰、边界清晰、无过度耦合、无循环依赖，文件夹内文件职责清晰；优先采用成熟模块化设计。
- 写代码保持最少行数，能简单实现就不要引入复杂抽象；不做只转发一层的包装组件/接口。
- 标准格式、协议、解析、压缩、加密、日期等通用能力优先使用成熟稳定的库，不要手写底层实现，除非用户明确要求或项目已有实现必须沿用。
- 不要为了“兼容更多场景”写大量分支，只实现当前明确需要的功能。
- 项目尚未上线，**不需要兼容旧数据**：表结构或字段调整时直接按新设计修改，不写旧字段兼容、数据迁移兜底或删除旧表的清理逻辑；**未发布前允许直接修改原生 PostgreSQL 基线 `internal/platform/database/migrations/postgres/00001_init.sql`**。开发阶段只有完整的 `00001_init.sql`（通过 `embed.FS` 按方言目录加载，已彻底移除旧 `00001_init.go`、`initschema/` 与手写列/索引预检）。启动与迁移预检（`migrate.go` 的 `preflightFingerprint`，只读拒绝且保留原库）校验 `goose_db_version` 最新版本与 `schema_meta.baseline_sha256`（对嵌入 `00001_init.sql` 的 SHA-256 指纹），并在 `internal/archtest/schema_physical_test.go`（`TestPhysicalSchemaPostgres`）中于真实 PostgreSQL 逐表/列/非空/复合主键/索引/部分索引 WHERE 谓词自动防漂移比对；旧库（含旧同号 v1 或指纹不一致库）拒绝原地升级或回滚，请保留原库，另配空库初始化。
- 修改完成后按范围执行验证：后端 `gofmt`、`go build ./...`、`go test -count=1 ./...`、`go vet ./...`、`go test ./internal/archtest`（涉及并发再跑 `go test -race`）；前端 `bun run typecheck`、`bun run test:run`、`bun run test:boundaries`、`bun run check:boundaries`，涉及构建/打包时执行 `bun run build`。
- 不要改无关文件，不要顺手重构、禁止重复造轮子、禁止引入功能重叠的两套库。
- 用户已批准的方案内可直接修改必要文件；超出方案范围或涉及破坏性操作时先说明。
- 如果工作区已有用户改动，不要回滚，不要覆盖；只在必要范围内追加修改。
- 关键模块公开 API、事务/锁/状态机/安全边界/状态迁移与关键配置必须补中文注释。

## 反复提醒沉淀

- 如果开发过程中总是遇到某个问题，或者用户反复提醒同一个注意事项，需要把该注意事项补充到本文件。
- 补充时写成明确、可执行的规则，避免只写模糊描述。
- 新规则应放到最相关的章节；找不到合适章节时放到“项目注意事项”。
- **优雅关停严禁设置 `http.Server.BaseContext`**：仅通过关闭独立 `sseShutdownCh` 通知活跃 SSE/WS 长流体面退出，确保在途 `POST`/`PATCH` 写请求的上下文不被误杀，得以在 14s HTTP 排空预算（总预算 35s 切分为 14s HTTP / 9s Agent / 12s Worker）内正常完成。
- **客户端取消/断连统一返回 499**：非 4xx 业务 `AppError` 的 `context.Canceled` / broken pipe / conn reset / `http.ErrAbortHandler` 统一由 `httpx.FailError` 映射为 HTTP `499`（`reason=client_canceled`）+ 标准 JSON 错误信封 + `slog.Warn`，禁止吞掉错误返回 200。
- **删系统渠道 409 强保护与单条标红**：`DELETE /api/admin/channels/:id` 被活跃逻辑模型或在途任务占用时返回 409 `conflict` 并列出阻塞清单（`blockingLogicalModels` / `activeTaskCount`）；价档（`channel_model_price_tiers`）统一软删；失效路线仅单条标红，绝不清空健康备线。
- **逻辑模型能力边界后端单源**：由后端纯函数 `LogicalCapabilityBounds` 与 `POST /api/admin/logical-models/capability-preview` 输出权威并集/交集边界，禁止前端重复推导。
- **画布加载对齐影策**：`GET` 不在内存改写 DB 原文（仅保存时经 `RepairPurgedCanvasMediaOnSave` 清理已强删断链媒体引用）、`canvas_projects` 无 `deleted_at` 软删列、`patch_node` 强制完整 `Before` 校验。
- **审计日志归口与 23 项枚举强对账**：审计日志路由与查询归口 `admin` 模块（底层持久化表归 `platform/audit`），目标类型严格使用 `audit.TargetType` **23 项**权威枚举（`AllTargetTypes()`）并由 `archtest` 与前端强对账。
- **匿名设置零渠道泄露**：`GET /api/settings` 固定返回 `modelChannel.channels: []`，永不向匿名端暴露上游渠道 `baseUrl`/`remark`/`id`/`models`，已彻底删除 `SettingsChannelAdapter` 与 `ChannelSettingsPort`。
- **会员用户组删除双保险与 `paid_anomaly` 终态**：删除用户组在单一事务内对 `user_groups` 加 `FOR UPDATE` 行锁，检查关联用户、全部启停会员卡、非 `credited` 订单及未到期生效会员期（创建会员订单加 `FOR SHARE` 锁）；同时支付履约遇 `membership_group_missing` 时原子登记 `payment_anomalies` 并将订单推进至兜底终态 `paid_anomaly`（退出定时查单与过期关单死循环）。
- **Go 文件行数与死代码硬门禁**：全仓非测试 Go 文件严格 `< 750` 行并由 `archtest` 永久守卫，`staticcheck -checks U1000` 与全仓 `deadcode -test -filter='^mfncanvas/'` 保持零死代码。

## 后端规范

- 后端使用 Go 1.26 + Gin + GORM（与根目录 `go.mod` 一致）；传输层位于 `internal/transport/`，业务实现位于 `internal/modules/<能力>/`，基础能力位于 `internal/platform/` 与 `internal/shared/`。旧 `internal/service`、`internal/handler`、`internal/repository`、`internal/model` 已从构建移除，禁止新增旧技术层代码或别名包。
- 模块公开 API 与 `model/`/`dto/` 严分层约束：`service/operations.go` 与 `service/public_facade.go` 已全部删除，禁止恢复；禁止任何 `type X = model.X` / `type X = repository.X` / `var X = repository.X` 重导出（`TestNoModuleFacadeReexports` 零容忍）。**14 个业务模块严格分离 `model/` 与 `dto/`**：带 `gorm:` tag 的数据库表实体统一归各自模块 `model/`（实现 `model.Models() []any`），由 `archtest` 的 `TestNoCrossModuleModelImport` 强制禁止跨模块导入对方 `model/`；对外 HTTP 与跨模块契约统一归 `dto/`（纯 `json:` tag），由 `TestNoGormTagInDTO` 强制禁止 `dto/` 出现 `gorm:` tag（仅对外/跨模块传递的类型才在 `dto/` 定义，严禁为纯内部表制造无用同名镜像 `dto`）。接收 `*gorm.DB` 事务参数的仓储/服务/用例及 `bootstrap`/`platform` 函数严禁丢弃参数改用外层连接池（由 `TestNoDiscardedTxParam` 强制防连接池自死锁与事务快照撕裂）；全 14 模块 `*/application` 严禁直写 GORM 查询（`TestNoDirectGormQueriesInApplication`），全部业务仓储统一透传 `WithContext(ctx)`（`TestRepositoryRequiresContext`）。`generation/application.Deps` 按领域分组为 `Identity/Settings/Channels/Workflows/Billing/Logs/Storage/Media/Runtime/Admin`，禁止恢复单层 god-struct。登录用户/操作者 DTO 统一使用 `internal/shared/userprincipal`（`AuthUser` 与含 `UserGroup` 的 `Actor`），handler/application 不得重复定义并逐字段复制；任务/支付/设置/资源/会话日志等契约直接使用模块 `dto` 类型，不在 bootstrap 逐字段搬运。
- 错误体系统一为 `*kernel.AppError` 与 `kernel.NewBusinessError(reason, message)`，HTTP 状态由 `kernel.StatusForReason` 统一映射；禁止新增实现 `Code() string` 的领域错误或 `httpx` 旧分支。`POST /api/v1/resources/access` 批量单项错误作为数据记录保留 `error: {code, reason, msg}`（`code` 为 HTTP 状态），不得删除或改名。
- 长耗时外部调用不得置于数据库事务内：工作流任务计费预占、任务记录与不可变执行计划（`tasks.workflow_plan_json`）同事务预建，上游提交在事务提交后执行且只读取已持久化计划、不重新解析默认值；`runninghub`/`comfyui` 工作流任务由 `workflows` 域提交/补偿，统一生成 worker 必须跳过；预建超时由 `workflow-prepared-recovery` worker 失败+收敛计费；任务状态条件更新使用 CAS，不得整行保存覆盖未投影字段。任务列表过滤（`type`/`source`/`status`/`activeOnly`/`projectId`）与分页全部在服务端完成，新增筛选必须同步索引、`00001_init.sql` 与契约测试。
- 跨模块事务锁顺序：进程内存储配额锁（`storage.Runtime.WithQuota`）作为最外层保护必须在开启数据库事务前获取，事务内不反向等待配额锁；数据库事务内统一为管理员保护锁（`LockActiveAdminGuardTx`）/用户行（`LockUserActiveTx`、`LockUserTx`）→ 任务准入（`LockUserTaskAdmission`）→ 算力账户 → 审批/执行尝试 → 账号级画布锁（`LockCanvasOwnerTx`）→ 画布/素材行 → 任务/账单/订单。画布写入、单/批量画布删除、画布媒体版本删除、素材变更、建单联合事务与事务内节点占用（`ApplyCanvasOperationsInUnitTx`）共用该顺序：建单事务内准入只做无锁只读校验，画布占用不重复取配额锁、不独立提交或广播；支付履约与任务终态同样先锁用户行/算力账户再锁任务/账单/订单（`LockTaskSettlementAccountInTx` 在写任务前预锁算力账户）。对象写入/删除、上游提交、视频解码和进程停止一律在事务外，一个业务写入只允许最外层事务提交后通知。任务发送前须在本地校验、协议编译与媒体上传全部成功后以租约/状态 CAS 持久化 `provider_dispatch_state=sending`，写失败或失租不得继续请求；`sending/accepted/unknown` 无上游 ID 不得重排重发，按原提交键/回执核对，明确未受理才 `pending` 换键重试/切线，未知收敛 `failed + unknown` 且账单 `uncertain`；Comfy Bridge 已取得 `promptID` 后的超时/空输出耗尽/产物超限/解析失败与 RunningHub 轮询非确定拒绝状态一律按 `unknown` 收敛账单 `uncertain`、绝不静默退款；终态与上游 ID 绑定均校验当前租约 owner，旧代次不能写终态。反向时序并发、回滚零副作用、重放与 Agent 可选性契约测试入口为 `internal/bootstrap/lock_order_contract_test.go`、`internal/bootstrap/lock_order_dualdb_test.go`、`agent_billing_chain_test.go`、`agent_optional_test.go`、`agent_lifecycle_optional_test.go`（全部基于真实 PostgreSQL 隔离 Schema 运行）。
- **任务交付与计费规则**（[ADR 0007](docs/adr/0007-task-delivery-billing-reconciliation.md)）：任务成功先持久化结果与 `tasks.settlement_evidence_json` 证据快照并交付，再在同一事务调用 `billing.FinalizeTaskOutcomeInTx` 尝试结算；业务性结算失败（余额不足/证据缺失/金额非法）不回滚成功任务而是将账单置 `uncertain`，基础设施错误才回滚重试；上游成功但结果保存失败写任务 `failed` + `result_persistence_failed` + 账单 `uncertain`，绝不静默退款；`failed/cancelled` 仅在确认未提交上游、无交付/无媒体恢复/无结果保存失败时退款，否则 `uncertain`。所有账单状态迁移走唯一 CAS 状态机入口；`billing_orders` 幂等键按 `(user_id, idempotency_key)` 唯一并保存 `request_hash`，同键不同指纹返回 409 `idempotency_key_conflict`。`billing-reconcile` worker 除收敛终态任务与未终态账单外，还对 Agent 同步流式模型步（`task_id=""` 且 `scene="agent_direct_text"`）滞留超时的 `reserved/running` 订单收敛为 `uncertain`；`billing-auto-refund` 明确排除已交付/恢复/结果保存失败/上游成功/`uncertain` 订单与无任务直连单；已退款后晚到作品不自动补扣，仅管理员显式 `restore-refunded`。人工核对入口为 `settle-uncertain`/`refund-uncertain`/`restore-refunded`（管理员、证据与备注必填、CAS+审计；人工核定/补扣金额同时不得超过预授权金额与正数 `charge_limit_microcredits`，超限 400 且事务回滚保持原状态）。
- **渠道同步无感自动切线与分布式熔断（对齐影策）**：已彻底废除旧 C 端 15 分钟暂停确认态（`tasks.route_switch_*` / `POST /api/v1/tasks/:id/route-switch` / `route-switch-expiry` worker）与拆层 `ExecutionPlan` 绑定任务（图像拆层已简化为一击直达，删除 3 张 `generation_execution_*` 表）。上游返回明确错误时写入本机缓存 + Redis 分布式熔断器（`RouteCircuitBreaker`）：`401/403` 熔断渠道 10m（`channel:<id>`）、`404` 熔断渠道模型 10m（`channel-model:<id>`）、`429` 熔断渠道 30s（遵循上游合理 `Retry-After`，上限 10m），选路自动跳过已熔断线路。确认未提交上游（`provider_dispatch_state` 为空或 `pending` 且无 `provider_request_id`）时，事务外最多探测 4 条未试且未熔断的候选线路，随后在单一事务内严格按统一锁序（活跃用户行 `LockUserActiveTx` → 算力账户 → 任务 → 账单）原子原地切线：`unified` 锁用户售价不变、仅更新供应商成本快照与线路/协议绑定；`channel` 按原订单创建时间重算并在余额与原 `ChargeLimit`/轮次预算内原子补扣或退回预占差额，超限或余额不足跳过该候选；全部候选不可直切时直接失败并按确认未提交全额退款，绝不进入人工暂停确认态。Agent 同步流式模型步与免单逻辑模型任务共用同一套熔断与无感切线规则。
- **双定价与金额语义**（[ADR 0007](docs/adr/0007-task-delivery-billing-reconciliation.md)）：逻辑模型支持 `unified`（统一售价）与 `channel`（跟随渠道价档）双策略，用户售价与供应商成本独立快照；计费数量、成本与终态结算的唯一规则位于 `internal/shared/billingrules`（`fixed_request`/`per_second`/`token`/`image_usage`，业务用量与计费用量分离，视频 Token 预占含 10% 缓冲，成本按成本价档与实际用量独立计算）。账单分离报价预计 `amount_microcredits`、实际冻结 `reserved_amount_microcredits`、授权冻结上限 `authorized_hold_limit_microcredits`、可设消费上限 `charge_limit_set`/`charge_limit_microcredits`、超限前未截断金额 `uncapped_amount_microcredits` 与实收 `actual_amount_microcredits`；实际金额超过消费上限按业务性结算失败转 `uncertain`，不静默截断或补扣。
- **对象存储、设置子域、渠道 CRUD 与插件集群同步**：存储运行时策略（`storage.Service.runtimePolicy`）读取失败必须显式向上返回错误，不得静默回退默认策略；用户 `credits` 仅由算力账户投影（`billing.AvailableCredits`/`CreditAccount.AvailableMicrocredits`），不得恢复 `users.credits` 持久列或回退读取。公开存储配置唯一来源为 `GET /api/storage/config`（`settings.Public` 不再投影 `storage`），存储模式已硬切为 `server_s3`（彻底移除 `server_sqlite_s3`）；配置真相在 storage 模块的 `storage_settings`/`storage_locations`，资源反向引用通过结构化表 `resource_references` 维护，素材按资源键查询走 `POST /api/v1/assets/by-resource-keys`。七牛云 Kodo 全链路统一走 AWS SDK v2 S3 兼容协议（已拔除 `github.com/qiniu/go-sdk/v7`）；阿里云 OSS / 腾讯云 COS（及 S3/TOS）支持 STS 临时凭据（`SessionToken`）；容量统计仅在行锁事务内只读局部更新 `CapacityBytes/CapacityCheckedAt/CapacityExceeded` 三列且超限仅标告警与暴露 `mfncanvas_storage_capacity_exceeded` 指标、**绝不自动禁用生产 S3**（默认容量阈值 `0` 不限）；保存存储设置仅在连接地址/桶/区域/凭据/PathStyle 实质变化时才要求 15 分钟 HMAC `TestTicket`；云存储分片上传全走无状态 S3 Multipart（`upload_reservations` 扩展 `storage_location_id`/`object_key`/`multipart_upload_id`/`parts_json` 4 列）；`resource_offload_jobs` 新增 `origin_instance_id` 标记来源实例；大视频全链路走受控临时文件流式化避免 OOM。管理端保留 **5 个设置子域**实行完全对称的最小 DTO 双硬切（`GET/POST /api/admin/settings/{basic,storage,payment,sms,public}`，已彻底删除整包 `GET /api/admin/settings` 以及 `GET/POST /api/admin/settings/channels` 与全量覆写 `ReplaceModelChannels`）：每个子域仅收、仅返本域最小脱敏 DTO 且写操作强制非空操作者审计，禁止恢复整包 `AdminSettings` 入参或跨模块拼装整包返回。渠道管理硬切为**单条 CRUD + `expectedUpdatedAt` 乐观锁 + 409 占用强保护 + 软删清密钥**（`GET/POST /api/admin/channels`、`PATCH/DELETE /api/admin/channels/:id`、`POST /api/admin/channels/:id/duplicate`、`POST /api/admin/channels/export|import`、`GET/PUT /api/admin/channels/model-group-order`、`PUT /api/admin/channels/display-group-order`；修改 `baseUrl` 严禁沿用旧密钥；删除前强校验被活跃逻辑模型或在途任务占用时返回 409 `conflict` 并列出阻塞清单，通过后同事务清空密钥并软删本渠道模型与 `channel_model_price_tiers` 价档；失效路线单条标红、绝不清空健康备线；逻辑模型能力边界由后端单源纯函数 `LogicalCapabilityBounds` 与 `POST /api/admin/logical-models/capability-preview` 输出，禁止前端重复推导）。插件热变更（安装/卸载/启停/协议发布）统一通过 `pluginruntime.Center` 两阶段原子切换原语（`Stage*` → `CommitPlan` → 短 PG 事务写状态+审计，失败单锁 `RestoreRecord` 回滚）移出 PG 事务；声明式插件落 PG 权威表（`plugin_registry_entries` + 内容寻址 `plugin_package_blobs`）+ 不可变 `unpacked/<sha256>/` 本地解包缓存 + Redis 广播（`plugin-cluster-sync`）实现全集群热同步。
- **支付与支付插件安全**：支付配置字段单一来源为 `internal/modules/payment/service/gateway/config_fields.go`（与插件 `manifest.Configuration.Fields` 及 Descriptor 契约测试对账）：统一使用 `siteOrigin`（不得恢复 `publicBaseUrl`），支付宝必填 `sellerId`，支持插件声明动态表单与支付方式字段（如易支付 `payTypes`）；配置快照插件版本不匹配返回 `requiresReconfigure` 且禁止用旧配置下单。生产环境**禁止通过 HTTP 上传含可执行载荷的支付插件**（仅随镜像只读交付；HTTP 仅放行声明式协议 JSON 插件且禁止覆盖内置插件）；支付插件 RPC 可执行体构造时只读解析、启动前按宿主机平台严格白名单校验二进制魔数与架构（Linux ELF64 匹配 GOARCH / macOS Mach-O / Windows PE）、stdout/stderr 并发限流（普通 RPC 2 MiB/30s，日对账 `download_trade_bill` 32 MiB/2m 并分批游标比对），生产禁止运行时 `go build`（仅 `PAYMENT_PLUGIN_DEV_BUILD=true` 本地显式开启）；RPC `ProviderError.Temporary` 区分临时故障与明确拒绝，避免临时故障误关单。已付款会员订单严格按订单冻结快照履约（不再比对可变商品表 `updated_at`，仅目标用户组被删时原子登记 `payment_anomalies` 的 `membership_group_missing`）。支付对账明细表 `payment_reconciliation_items` 持久化 `provider_trade_no`/`amount_fen`/`currency` 三列并在管理端对账明细接口返回真实字段。支付异常（`closed_order_paid`/`membership_group_missing`）写 `payment_anomalies` 一等表并由管理端人工处理（`open → resolved|ignored`，备注必填、CAS+审计），**不实现网关自动原路退款**。
- 自定义/本地渠道已彻底下线：禁止恢复旧用户自定义渠道权限列、功能开关中的自定义渠道字段、前端直连渠道凭据、协议包 `user.custom-channel` scope 或旧代理端口；任务请求不得携带本地渠道凭据。
- 高风险 HTTP 契约由 `internal/archtest/contract_test.go`（含双向跨端 `TestCrossEndStrictContracts`）、`internal/archtest/canvas_capability_contract_test.go`（8 节点能力描述器、连线矩阵与单步 CAS 撤销前后端双向对账）与路由 golden（351 条路由）强制对账：任务/支付/对账/逻辑模型/设置/资源 Go JSON tag 与前端类型关键字段、密码与禁用 `ErrorReason`、`users.credits` 投影、无旧 `Code()` 错误分支、审计目标类型 `audit.TargetType` 23 项权威枚举与前端对账及关键路由入口；修改契约必须同步文档、测试与前端类型。
- 数据库专一支持 **PostgreSQL**（`STORAGE_DRIVER=postgres`，已彻底移除 SQLite 依赖与分支，传 `sqlite` 直接报错拒绝）；底层 `internal/platform/database` 保留极薄 `Dialect` 接口与方言注册表供未来扩展其他关系型数据库而不改动业务模块；连接池与会话超时通过 `DB_MAX_OPEN_CONNS`/`DB_MAX_IDLE_CONNS`/`DB_CONN_MAX_LIFETIME`/`DB_CONN_MAX_IDLE_TIME`/`DB_STATEMENT_TIMEOUT_MS`/`DB_LOCK_TIMEOUT_MS`/`DB_IDLE_IN_TX_TIMEOUT_MS` 显式约束；版本化迁移采用 Goose 原生 SQL（`internal/platform/database/migrations/postgres/00001_init.sql`），详见 [ADR 0003](docs/adr/0003-versioned-migrations.md) 与 [数据库说明](docs/backend/backend-database.md)。
- `handler/` 只处理 HTTP 入参、调用用例/服务、返回统一信封；请求体统一使用 `httpx.DecodeJSON` / `DecodeJSONWithLimit` / `DecodeOptionalJSON`，禁止 `json.NewDecoder` 解析业务请求，禁止私有 JSON body 解析辅助函数。
- `service/` 放业务逻辑、默认值、校验、时间、ID、鉴权等处理；`application/` 放用例编排（`generation/application.Deps` 按领域分组）；`repository/` 只做数据库访问与 GORM 查询；`model/` 定义本模块数据库持久化表实体（含 `gorm:` tag 与 `Models() []any`，禁止被其他模块导入）；`dto/` 定义纯对外/跨模块契约与枚举（零 `gorm:` tag）。列表接口的过滤、分页与标签筛选在服务端完成。
- **统一 HTTP 响应契约**（详见 [接口响应约定](docs/backend/api-response.md)）：
  - 成功：HTTP `200`（创建类可显式 `201`）返回 `{ code: 0, data, msg: "ok" }`，分页/列表数据放在 `data` 内。
  - 失败：一律使用真实 HTTP `4xx/5xx`，**不再返回 `200 + code: 1`**；响应体 `{ code: 1, reason, data?, msg, retryable? }`。
  - `reason` 只输出在顶层稳定字段；不向 `data` 复制 `reason`，不输出 `data.errorCode`；前端只读取顶层 `reason`，不解析 `msg`。
  - 未分类错误固定 500 + `reason=internal` + `msg="内部错误"`，完整错误只写服务端日志（带请求 ID），禁止回显 SQL/路径/上游响应；客户端取消/断连（非 4xx 业务 `AppError` 的 `context.Canceled`/broken pipe/conn reset/`http.ErrAbortHandler`）统一由 `httpx.FailError` 映射为 HTTP `499`（`reason=client_canceled`）+ 标准 JSON 错误信封 + `slog.Warn`，禁止吞掉错误返回 200。
  - 二进制/流式/SSE 首字节前失败仍返回 JSON 错误信封；首字节后失败只记日志并中止流。
- **认证双轨**（详见 [认证与短信模块](docs/backend/auth-module.md) / [ADR 0002](docs/adr/0002-auth-cookie-bearer.md)）：
  - 浏览器会话使用 HttpOnly Cookie：`mfncanvas_access`（`Path=/api`）与 `mfncanvas_refresh`（`Path=/api/auth`），`SameSite=Lax`，生产/TLS `Secure`；响应体不返回 token，前端不读写 token。
  - 机器调用使用 `/api/auth/token`、`/token/refresh`、`/token/revoke` 返回 `{accessToken, refreshToken, expiresIn, user}`，永不设置 Cookie，拒绝仅 Cookie 认证。
  - 带 `Authorization` 的请求只走 Bearer；格式非法/空 token 直接 401，绝不回退 Cookie；Bearer 不读 Cookie、跳过 CSRF。
  - Cookie 认证的写请求与会写 Cookie 的认证端点必须通过 CSRF 同源校验（缺失 `Origin`/`Referer`、`Origin: null`、跨源均 403 `csrf_failed`）。
- 账号认证、自助资料与生命周期安全：支持用户名或 11 位大陆手机号（可选 `+86`）+ 密码登录（双标识联合计数防爆破与恒定耗时防枚举），已绑手机账号注销走 `delete_account` 一次性短信验证码、**无手机账号支持使用当前密码经 bcrypt 校验注销**，用户可自助修改展示昵称 `PATCH /api/auth/profile`（持久化在 `users.display_name`，允许重名且不改登录 `username`）；`POST /api/auth/password/setup` 挂按用户每分钟 10 次限流（`auth_password_setup`）；`/api/auth/sms/status` 对匿名请求严格脱敏防枚举（不回显厂商原始错误）；`sms_send_records` 仅存脱敏与 AES-GCM 密文手机号。删除/注销先完成身份、验证码/密码与管理员守卫校验，再在同一事务内清理 Agent 数据（清理前捕获非终态 Run ID）、撤销会话、变更账号并审计；任意校验或事务失败保留账号、会话与 Agent 数据。停用/禁用在同一事务内置 `ban`、取消该用户全部非终态 Agent Run、撤销会话并审计，不取消在途生成任务、不重新提交。提交后清会话缓存并通知停止捕获的运行进程，通知失败不回滚已提交变更，由入口状态复核与 Agent 恢复 worker 收敛。所有可能减少活跃管理员的写入（降级/禁用/删除/管理员自助注销）共用 `users` 管理员保护锁（PostgreSQL 事务级 advisory lock），并发至少保留一名活跃管理员。普通资料编辑保留会话，改密、停用/禁用与管理员降级才吊销会话；账号读取失败或状态复核失败必须 fail-closed，禁止停用主体继续模型步、工具写入、审批、提案、恢复重放或新建计费任务/预占。
- 新增数据表时：在所属模块的 `model/` 中定义结构体与 `TableName()` 并登记至 `model.Models()`，同步更新 `internal/platform/database/migrations/postgres/00001_init.sql`（**未发布前直接改 00001 基线**；正式发布冻结后只能追加新版本迁移）、`docs/backend/backend-database.md` 的表归属矩阵（14 模块 + `billing/team` + `platform/audit` 共 **92 张业务表 + 1 张 `schema_meta`**：新增 `canvas_snapshots` 服务端整画布历史快照、`client_diagnostic_reports` 客户端诊断报告与 `agent_canvas_mutations` 单步 CAS 精准撤销表，`canvas_projects` 新增 `preview_thumbnails_json` 4 图封面列；已移除 `task_logs`/`tools`/`tool_favorites`、空壳表 `logical_model_price_skus` 与 3 张 `generation_execution_*` 拆层计划表；明确保留 `billing/team` 团队钱包骨架及 `teams`/`team_memberships`/`credit_transfers` 3 张表作为未来扩展项；新增 `plugin_registry_entries` 与 `plugin_package_blobs`；`users` 新增 `display_name`；`canvas_projects` 无 `deleted_at` 软删列；`resource_offload_jobs` 新增 `origin_instance_id`；`upload_reservations` 新增 4 列 S3 Multipart；`channel_models` 与 `channel_model_price_tiers` 使用 `WHERE deleted_at IS NULL` 部分唯一索引）与 `internal/archtest/schema_ownership_test.go`；schema 无数据库外键约束（禁止添加 FK/GORM 关系声明，逻辑引用由业务事务维护）。`task_text_delta` 保持单数表名，不得改回复数（且仅服务于普通画布文本节点异步任务）。启动与迁移预检（`migrate.go` 的 `preflightFingerprint`，只读拒绝且保留原库）校验 `goose_db_version` 最新版本与 `schema_meta.baseline_sha256`（对嵌入 `00001_init.sql` 的 SHA-256 指纹），迁移会话锁期间自动 `SET statement_timeout = 0` 并在解锁前 `RESET`，并在真实 PostgreSQL 通过 `TestPhysicalSchemaPostgres` 机审全量 **92 张业务表（339 个索引，含 8 个部分索引 / 6 个部分唯一索引）** 的列、类型、非空、复合主键、索引与部分索引 WHERE 谓词；旧库（含旧同号 v1 或指纹不一致）拒绝原地升级或回滚，请保留原库，另配空库初始化。
- 运行时配置集中在 `internal/platform/config`（结构体 + env 标签 + 聚合校验）；生产模式（`APP_ENV=production` 或 `RENDER=true`）强校验并拒绝启动：`ADMIN_PASSWORD` 必填且 ≥12 位非 `mfncanvas`（`ADMIN_PHONE` 无默认、可选）、`JWT_SECRET` 必填 ≥32 且非默认、`DATA_ENCRYPT_KEY` 必填 ≥16 字符、`PUBLIC_BASE_URL` 必填且为合法 URL、`METRICS_TOKEN` 必填 ≥16、`DATABASE_DSN` 必填、`AGENT_RUNNER_URL` 必填且为合法 URL、`AGENT_RUNNER_TOKEN` 必填 ≥32、`AGENT_BRIDGE_HOST` 必填、`AGENT_BRIDGE_LISTEN_ADDR` 必填且禁止 `:0`（生产推荐 `0.0.0.0:18081`）；支持 `SHUTDOWN_TIMEOUT_SECONDS`（默认 35s）、`REDIS_TLS`、`FFMPEG_PATH`/`FFPROBE_PATH`（以及 `CANVAS_VIDEO_FFMPEG_PATH`）；开发模式留空时临时生成密钥/回落开发默认（未配 `AGENT_RUNNER_URL` 时回退本地内嵌 Node 子进程）并告警；错误信息不打印密钥值。`MCP_ALLOWED_PRIVATE_HOSTS` 为 MCP 专用白名单，独立于 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS`。
- 统一出站走 `internal/platform/outbound`，禁止裸 `http.Client`/http.Get/Post/Head/DefaultTransport 与第三方 HTTP 客户端（archtest 强制）；对象存储、AI 代理、图片代理、MCP 均需防 SSRF 与重定向逐跳校验；视频代理必须在写响应头前校验上游状态/`video/*` 内容类型/Content-Length，超限不得伪装完整 200。
- 装配顺序必须无环：`bootstrap` 禁止用 `var` 声明模块 service 类型做延迟绑定或循环赋值（archtest 强制），禁止包级 `init` 副作用与包级可变缓存/函数变量；报价、选模、能力准入、计费用量推导与渠道探测等业务规则归属对应模块，不写在 bootstrap。
- `internal/shared` 只保留纯共享类型/规则（禁止 GORM 与云厂商 SDK）；管理审计日志查询/管理归口 `admin` 模块，底层持久化归 `internal/platform/audit`（目标类型采用 `audit.TargetType` 23 项权威枚举并由 `archtest` 与前端强对账），对象存储驱动归 `internal/platform/storage`。无引用的导出函数/类型与死代码必须消除（archtest `TestNoUnusedExportedFunctionsAndTypes` 基线为空，`staticcheck -checks U1000` 零死代码）。
- `handler/` 禁止导入 `platform/database`（或 `gorm.io/*`、`repository`、`model`）；响应必须使用显式 DTO，禁止 `map[string]any`/`gin.H`（包括 `httpx.OK`/SelectorExpr 与 `httpx.Response{Data: map}`，archtest 强制）。
- 后台 worker 与多实例 HA 治理统一由 bootstrap 生命周期托管：`Lifecycle` 用显式互斥量/计数/关闭标志实现 `GoTask`/`GoWorker`，接收 `context.Context`、可取消、可等待（WaitGroup），所有后台协程统一接入 `observability.RecoverGoroutine` 并上报 `mfncanvas_goroutine_panics_total`，关停只中止执行不写业务 `cancelled`；优雅关停采用**分段独立预算**（`SHUTDOWN_TIMEOUT_SECONDS` 默认 35s，依次立即摘流 `/readyz`→关闭独立 `sseShutdownCh` 通知活跃 SSE/WS 长流体面退出〔严禁在 `http.Server` 上设置 `BaseContext`，保障在途 POST 写请求正常完成〕→14s HTTP 排空→9s Agent 优雅停机→12s Worker 退出），禁止裸 `go func()` 常驻循环与包级可变状态（由 `TestNoUnmanagedGoroutines` 等 archtest 零容忍强制）。**7 个周期 Worker**（`billing-reconcile`、`task-content-cleanup`、`api-log-cleanup`、`payment`、`storage-capacity`、`upload-cleanup`、`workflow-prepared-recovery`）统一经 `database.TryWithAdvisoryLock` 在 PG 独占 `*sql.Conn` 上使用会话级非阻塞咨询锁互斥防多实例重复扫；多实例 Agent Bridge 采用 Redis 鉴权与跨实例远程取消（`agent-cancel-listener`）；Agent Delta 跨实例传输使用单条复用 `*redis.PubSub` 按活跃 SSE 引用计数精确 `Subscribe/Unsubscribe`，消除 `PSubscribe` 扇出风暴。
- 中间件固定顺序 `RequestID → AccessLog → Metrics → Recover → CORS → CSRF`；路由分层限流统一走 `internal/platform/ratelimit`（基于 `redis_rate` 分布式限流，Redis 故障按策略 fail-closed）；访问日志只记录 `c.FullPath()` 路由模板不记录原始路径/query；错误日志对 URL userinfo/Bearer Token/密钥参数脱敏；`/readyz` 共享带超时 checkCtx 且**已解耦独立 `agent_runner`**（`agent_runner` 由后台 15s 探活更新 `mfncanvas_agent_runner_up` 与原子降级状态，避免瞬断摘流主站）；`/metrics` 生产要求 `METRICS_TOKEN` 常量时间校验；只注册真实采集的指标（共 **46 个** Prometheus 业务指标，含 `mfncanvas_http_rate_limited_total`、`mfncanvas_payment_anomalies_open`、`mfncanvas_billing_orders_uncertain`、`mfncanvas_ws_active_connections`、`mfncanvas_agent_runner_up`、`mfncanvas_storage_capacity_exceeded`）。

## 后端模块结构与边界速查

```text
cmd/
  server/main.go                  # 仅 config.Load + bootstrap.Run(ctx)
  migrate/main.go                 # 版本化迁移 up/down/status（PostgreSQL 原生 SQL + SHA-256 指纹）
  gen-agent-tool-schemas/main.go  # 从 toolcatalog/specs/*.json 生成前端工具 Schema（flag -out）
  payment-alipay/main.go          # 支付宝支付 RPC 插件可执行体
  payment-wechat/main.go          # 微信支付 RPC 插件可执行体
internal/
  platform/                       # 最底层，无业务概念
    audit/                        # 管理审计持久化（admin_audit_events）
    config/ kernel/ httpx/ secret/ outbound/ observability/ database/ redis/ ratelimit/
    storage/                      # 对象存储 Driver 多实现：s3（含七牛 Kodo S3 兼容）/ volcengine(ve-tos-golang-sdk/v2) / cos / oss（支持 STS 与无状态 S3 Multipart）
  shared/                         # 跨模块可复用纯领域/规则/端口（无 GORM、云 SDK 与模块间业务编排）
    agentbudget/ assets/          # Agent 预算公共规则、Resource access 策略（Purpose/Variant/Delivery）
    billingrules/ deliveryreceipt/ effectiveinput/ mediaconfig/ paymentrules/
    pricing/ taskreview/ taskstate/ verifications/ eventstream/ userprincipal/ workspace/
    protocol/                     # 声明式 manifest 加载/执行/校验
    pluginruntime/                # 插件生命周期/发行包/支付插件清单
  modules/
    settings/                     # 站点/公开/认证/功能开关/运行时配额/日志清理/公告（非存储、非渠道）
    logs/                         # api_call_logs 写入/查询/脱敏/清理/生成内容快照
    users/                        # 用户、分组、素材、用户数据快照、Agent Skill、用户配置
    auth/                         # 登录/会话/Cookie+Bearer token/短信/验证码/账号安全
    storage/                      # 存储配置/测试票据、resources、配额、上传/下载访问、offload、playback、grants
    billing/                      # 算力账户/流水/账单/定价/充值/会员/兑换码；billing/team 扩展骨架（不挂路由）
    channels/                     # model_channels、channel_models、逻辑模型、能力合同、协议绑定、AI 渠道代理
    payment/                      # 支付渠道配置、支付订单、通知履约、对账（复用 billing 权益）
    generation/                   # 任务状态机、提交/轮询/取消/终态、同步流式直连模型步（ExecuteDirectTextStep）、同步无感切线、媒体恢复、协议执行
    canvas/                       # document 纯领域包、项目/同步/租约/分享/库/删除/媒体版本/视频分析(VideoAnalyses)/实时/资源守卫/限流
    agent/                        # API Agent Run 编排：model/dto/service/application(/memory,/prompts,/tools)/repository/runtime/handler(/bridge)/toolcatalog（严格端口边界，不 import 其他业务模块）
    workflows/                    # 创作工作流、RunningHub/Comfy 桥接
    analytics/                    # 运营总览/分析/CSV（只读聚合，顶层模块）
    admin/                        # 管理端跨模块聚合（用户详情、插件、系统设置聚合等），顶层模块
  transport/
    middleware/                   # auth、csrf、cors、storage_readonly 等
    router/                       # 仅组装 middleware 与各模块路由，不写业务/SQL
  bootstrap/                      # 构造模块、不可变依赖装配、迁移校验、worker/servers/优雅关闭（含 agentService.Close）
  archtest/                       # 架构约束测试（go list / AST / PG 89 业务表物理校验 / 非测试 Go <750 行 / tx 纪律 / 裸协程门禁 / model-dto 边界 / 双向跨端契约）
  webdist/                        # 托管 SPA 静态产物与回退
```

> 画布纯领域文档算法位于 `internal/modules/canvas/document/`；HTTP 路由只在 `internal/transport/router/` 组装中间件与 handler，不写业务/SQL。

**模块依赖 DAG（写入 `internal/archtest/deps_test.go` 的显式白名单，禁止白名单外 import）**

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
    agent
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
| `users` | `GetProfile`/`UpdateProfile`、`AdminList`/`Detail`/`BatchBan`、素材 CRUD、`UserDataSnapshot`、`SkillService`、`Get/SaveUserConfig` | `users`、`user_configs`、`user_groups`、`user_group_channels`、`assets`、`asset_folders`、`official_assets`、`agent_skills`、`agent_skill_files` |
| `auth` | `Login`/`Register`/`Refresh`/`Logout`、`IssueTokenPair`/`Rotate`/`Revoke`、`Authenticate`、验证码/短信/票据、会话管理 | `user_sessions`、`login_logs`、`risk_events`、`sms_send_records` |
| `storage` | `StorageConfig`、`SaveAdminStorageSettings`、`TestConnection`、`ResourceService`、`UploadService`、Offload/Deletion worker、`Quota`/`Grants` | `resources`、`resource_references`、`storage_locations`、`storage_settings`、`upload_reservations`、`resource_deletion_jobs`、`resource_offload_jobs`、`user_storage_grants`、`user_storage_states`、`user_daily_upload_usages` |
| `billing` | `CreditService`、`MembershipService`、`Topup`/`RedeemService`、`Quote`、`BillingWorker`；`billing/team` 骨架 | `credit_accounts`、`credit_ledger_entries`、`billing_orders`、`membership_periods`、`topup_products`、`redeem_batches`、`redeem_codes`、`teams`、`team_memberships`、`credit_transfers` |
| `payment` | `ProviderConfig`、`CreateOrder`、`HandleNotification`、`Reconcile`、`ListOrders`/`Detail`、`PaymentAnomaly` 列表/详情/处理（手动登记，不自动退款）、`RefreshPaymentPlugins` | `payment_provider_configs`、`payment_orders`、`payment_notifications`、`payment_anomalies`、`payment_reconciliation_runs`、`payment_reconciliation_items` |
| `channels` | `ResolveLogicalModel`/`Route`、`RouteCircuitBreaker`、`PublicModels`/`ModelCatalog`/`Quote`、`AdminChannelCRUD`（乐观锁+软删清密钥）、`AdminChannelModelService`、`TestChannelModel`、`AIProxy`、`ChannelHealth`、`RouteCache` | `model_channels`、`channel_models`、`channel_model_price_tiers`、`logical_models`、`logical_model_revisions`、`logical_model_routes`、`model_capability_templates`、`channel_protocol_selections`、`channel_catalog_snapshots` |
| `generation` | `TaskService`（Create/List/Get/Batch/Cancel/RecoverMedia/Delete/TextEvents）、`ExecuteDirectTextStep`（Agent 同步流式 LLM Gateway）、同步无感切线、`TaskWorker`、`TaskStateMachine`、`ProtocolExecutor`、`BillingHook`、`billing-reconcile` worker、终态证据快照 | `tasks`（含 `workflow_plan_json`/`settlement_evidence_json`）、`task_text_delta`、`route_attempts`、`video_generation_logs`、`image_generation_logs` |
| `canvas` | `ProjectService`、`SyncService`、`LeaseService`、`MediaVersionService`、`VideoAnalyses`（独立视频分析与取帧会话）、`ShareService`、`RealtimeHub`、`RateLimiter`、`AssetGuard` | `canvas_projects`、`canvas_edit_leases`、`canvas_mutation_receipts`、`canvas_shares`、`canvas_media_versions`、`canvas_media_version_counters`（`owner_key`） |
| `agent` | `POST/GET /api/v1/agent/runs`、SSE events/cancel、App Service（Run 状态机/不可变 `RunLeaseFence`/恢复清理 worker）、Go+Pi 子进程 runner 与单一固定共享端口 Bridge | `agent_conversation_work`、`agent_session_permissions`、`agent_action_intents`、`agent_approvals`、`agent_execution_attempts`、`agent_waiting_calls`、`agent_project_checkpoints`、`agent_turn_budgets`、`agent_runs`、`agent_run_events`、`agent_pi_sessions`、`agent_tool_calls`、`agent_memory_documents`、`agent_memory_revisions`、`agent_profiles`、`agent_run_contexts`、`agent_conversation_deletions` |
| `workflows` | `UserWorkflowService`、`WorkflowExecutor`、`ComfyBridgeService`、`RunningHubClient` | `creative_workflows`、`comfy_bridges`、`comfy_bridge_requests` |
| `analytics` | `Overview`、`RequestAnalytics`、`ExportCSV`（只读聚合） | 无（只读其他模块公开 Reader） |
| `admin` | `AdminOverviewService`、`UserDetailAggregator`、`SecurityService`、`PluginAdminService`、审计日志查询归口（`audit.TargetType` 23 项枚举） | `prompts`、`prompt_categories`、`plugin_platform_states`、`user_plugin_states`、`plugin_registry_entries`、`plugin_package_blobs` |

## 前端规范

- 前端使用 Vite + React Router（数据路由）、React、TypeScript、Ant Design、Tailwind CSS、Zustand、TanStack Query，包管理器与锁文件统一为 Bun（`web/bun.lock`）。
- 编写 Ant Design 相关代码时，参考 https://ant.design/llms-full.txt 理解组件 API、示例和设计规范，并优先结合项目当前 antd 版本与既有写法。
- 唯一请求层为 `web/src/shared/api/client.ts`（`credentials: "include"` Cookie 认证、401 single-flight 刷新、统一 `ApiError` 读取顶层 `reason`、CSRF 由同源 Cookie 与服务端校验）；禁止直连 axios 或其他 fetch 封装，禁止读写认证 token 或 `Authorization` 头。
- **前端 feature 清单（实际目录，禁止新增无归属 feature）**：`web/src/features/{account,admin,asset-state,assets,auth,canvas,inspiration,layout,plugins,prompts,runtime,workbench,workflows}`。跨 feature 只能通过公开 `index.ts`；硬禁 `workbench → canvas` 跨 feature 依赖；`web/scripts/check-boundaries.mjs` 同时强制零静态+动态 `import()` 循环依赖、零死文件与禁止 `app/` 深层穿透 feature 内部；运行时组合根位于 `web/src/features/runtime/`。
- **`web/src/types/` 归属规则**：`web/src/types/` 游离目录已移除。通用跨 feature 类型放在 `web/src/shared/types/`（如 `state-ports.ts`、按领域拆分的 `canvas-{node,project,media-version,assistant-session,context-usage}.ts` 等 Discriminated Union 与资源/媒体/Agent 类型）；仅单个 feature 使用的类型放在该 feature 的类型目录或 `services/api` 内，不得在 `features/`/`shared/` 之外新建类型目录。跨层依赖通过端口回调/构造器显式注入，禁止动态 `import` 全局 store。管理端路由页面已移除单行转发壳，`router.tsx` 直接懒加载 `features/admin/workspace/*`，全仓禁止残留 Next.js `"use client";` 指令。
- 通用基础 UI 原语唯一目录为 **`web/src/shared/components/ui/`**（已合并并删除 `web/src/shared/ui/`，并由 `web/scripts/check-boundaries.mjs` 禁止重新创建 `shared/ui/`）；通用媒体存储与媒体预览组件位于 `web/src/shared/media/` 与 `web/src/shared/components/media/`；素材持久化 store 独立在 `features/asset-state/`，作为 runtime 与 assets UI 的无循环公共入口；旧 `web/src/{components,lib,hooks,constant,services,stores}` 目录保持清空。
- 已经放在全局 store 或全局 hook 中的状态/动作，组件需要时直接使用对应 store/hook，不要为了“纯组件”层层透传 props；避免组件参数过多。
- 全局组件、常量、配置等全局性质内容不要作为 props/参数层层传递；哪里需要就在哪里直接从对应全局入口获取。
- 多个页面重复出现的 UI 副作用动作（复制并提示、下载并提示、统一确认弹窗）优先抽成 `web/src/shared/hooks/` 全局 hook；不要放进 store，除非确实是需要共享/订阅的状态。
- **画布目录规范**：可复用的画布组件归 `features/canvas/components/`，画布分层领域模块归 `features/canvas/{connection,editor,generation,interaction,lib,media,services,stores,viewport}/`；路由页面私有结构与私有 hooks 保留在 `features/canvas/workspace/[id]/{components,hooks}/`（不存在独立的 `features/canvas/hooks/` 目录）；`app/(user)/canvas/` 仅保留路由壳。
- 页面里只有一个主业务组件时直接写在 `page.tsx`，不要单独拆 `Manager` 组件再传一堆 props；不要新增只做简单转发的组件。
- 页面私有 hook 放在对应页面目录下，例如 `admin/assets/use-admin-assets.ts`；只有多个页面真实复用的 hook 才放到外层 `hooks/`。
- 管理后台页面私有组件放到各自页面目录的 `components/` 下（如 `admin/assets/components/`、`admin/prompts/components/`）；不要为单页面使用放到 `admin/components/` 共享目录。
- 管理后台主题、背景、卡片阴影、表格配色等统一在 `web/src/shared/lib/app-theme.ts`、`AppProviders` 或必要的全局 CSS 作用域中配置；页面私有组件不要自己写 `dark ? ...` 主题分支。
- 生成任务只使用 `web/src/shared/generation-runtime.ts` 单轨状态机（`xstate`，端口注入，无 feature 依赖），画布与工作台共享；禁止恢复旧双轨执行器或手写取消/重试/SSE/队列状态机（队列用 `p-queue`、重试用 `p-retry`、SSE 用 `eventsource-parser`、本地文档/API schema 用 `zod`、测试 HTTP mock 用 `msw`）。
- 视频与画布生成共用有效输入：`web/src/shared/lib/video-input-plan.ts` 是模式支持、图片上限交集（首尾帧计入）、去重/参考顺序、未参与引用与有效参考时长的唯一规范输入；`web/src/shared/lib/video-request-snapshot.ts` 是画布与视频工作台首次提交/重试/草稿升级共用的唯一请求快照。`canvas_text` 参考媒体由 `web/src/shared/api/image.ts` 唯一组装（一条资源只产生一个媒体 part，视频说明文本与真实媒体分开），服务端按协议补全 URL/内联并校验能力与归属。
- 本地数据硬切：`local-document-store` 使用 `idb` + `p-queue` + `navigator.locks` + epoch + `zod` 校验并按账号 scope 隔离；`localStorage` 只用于极小 UI 偏好，不得读写认证 token、业务凭据（如渠道 `apiKey`）或大 JSON，Codex 本地 Agent token 仅保留当前会话内存连接信息；保留 `announcement-banner`、`canvas-node-hover-toolbar`、`device-id` 等正常 UI/设备偏好 store。
- **本地优先、云端权威**（[ADR 0008](docs/adr/0008-frontend-local-first-sync.md)）：画布/素材写入先 durable 落 IndexedDB 成功再异步同步云端；云端失败不回滚本地、保留每账号 scope 的 outbox/journal 并提示“本地已保存、云端排队/同步失败”；`idb-store` 打开/读写/删除失败必须抛 `StorageError`，禁止静默返回假成功（仅显式可选 UI 偏好可用 `tryGet`/`trySet` 并提示降级）；列表/素材库/选择器只把经过同一搜索/排序/筛选的本地 pending 项与服务端分页合并并标记“待同步”，不隐藏远端为空时的本地 pending 项；删除先写本地 tombstone/outbox 且只作用于明确选中的可见 ID（或确认后的服务端 total 删除），远端确认后再清理本地；重试复用同一 `mutationId`，`canvas_revision_conflict` 三路 rebase 有限重放、冲突保留 recovery 副本与差异提示；`CanvasSyncPendingError` 只表示本地已保存待云端确认，不更改 mutation 身份；切号前先 flush 当前 scope，旧账号队列保留在旧 scope 不合并；损坏文档/日志写恢复备份并可导出，不静默删除。
- 保留当前有效参数 `vquality`、`videoSize`（活跃于模型定价、视频设置/生成请求与 Canvas Agent 配置）；只清理旧数字后缀/旧模式/旧回填分支。
- 组件优先使用函数组件和现有 hooks，不新增大型状态管理方案；UI 图标统一使用 `lucide-react`（已全量替换并卸载 `@ant-design/icons`）；页面文案保持中文。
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

- 部署配置与代码同源维护：`Dockerfile` Go 版本必须与 `go.mod` 一致（当前 `golang:1.26-alpine`），构建 `cmd/server`、`cmd/migrate`、`cmd/payment-alipay`、`cmd/payment-wechat`，复制 `plugin-packages/`，使用非 root 用户与 `HEALTHCHECK /readyz`（默认 `PORT=3000`）；运行阶段安装 `ffmpeg` 并校验 `/usr/bin/ffmpeg` 可执行，默认 `CANVAS_VIDEO_FFMPEG_PATH=/usr/bin/ffmpeg`（如显式配置必须为绝对且可执行路径，否则启动校验拒绝）；主镜像不含 Node/Pi，独立 Agent 运行时由 `agent-runner/Dockerfile`（`node:22-alpine` + `/app/agent-runtime/pi` 生产依赖，`package.json`/`package-lock.json` 锁定 `@earendil-works/pi-coding-agent@1.10.0`、`@earendil-works/pi-ai@1.10.0`、`typebox@1.3.27`）提供。
- Agent Go+Pi 运行架构：`internal/modules/agent` 保持 `allowedModuleDeps["agent"] = {}`，端口适配器只在 `internal/bootstrap/agentadapters`（拆分为 `canvas_adapter`/`catalog_adapter`/`media_adapter`/`model_step_adapter`/`policy_account_adapter`/`runtime_bridge_adapter`）；`runtime/` 仅定义 `Runner`/`Session` 端口与本地开发内嵌子进程/NDJSON/临时目录，不碰 HTTP/DB；生产环境（及显式配置 `AGENT_RUNNER_URL` 时）统一经 `bootstrap/agentadapters.RemoteRunner`（基于 `platform/outbound.NewInternalServiceClient`）调用独立只读容器 `agent-runner/`（对齐影策 `yingce-agent`，失败绝不回退本地进程，双 Runner 统一 5s 进程组关停与 `POST /v1/runs/:id/cancel` 优雅保末行），主镜像 `Dockerfile` 不含 Node；`handler/bridge` 采用**进程级单一固定共享端口**（生产 `AGENT_BRIDGE_LISTEN_ADDR` 如 `0.0.0.0:18081` + `AGENT_BRIDGE_HOST`，本地开发默认 `127.0.0.1:0` 全进程复用），按 Run 签发独立高熵 Bearer `sessionToken` 与不可变 `RunLeaseFence` 路由至 `/bridge/runs/:runID/{model,tool,tool-validation,event}`，失租时仅注销单条 Token 并停止对应子进程、绝不关闭共享监听；Agent 思考步改走 `generation/application` 同步流式 LLM Gateway（`ExecuteDirectTextStep`，完整复用渠道选路/声明式协议/`billing_orders` 幂等预占实结与 `api_call_logs`，彻底脱离异步 `tasks` 队列与 `task_text_delta` 轮询，崩溃/中断滞留的 `task_id=""` + `scene="agent_direct_text"` 账单由 `billing-reconcile` 超时收敛为 `uncertain`）；流式增量走**热路径纯内存/Redis PubSub 直推 + PG 检查点落库**：token 经 `EventBroker.PublishDelta` 直推 `event: agent_delta`（不写 PG、不动 `cursor`），PG `agent_run_events` 仅落检查点（`run_status`/`message_start`/`message_end`/`tool_*`/`waiting_call`/`model_retry`/`run_completed|failed|cancelled`），持久化通知按 `runID` 异步去重并将 SSE 兜底轮询放宽至 5s；`agent-runtime/pi/`（模块化拆分 + `typebox` 校验）与 `canvas-agent/`（外部 Agent）完全分离；工具 schema 以 `toolcatalog/specs/*.json`（33 个工具，含逐工具 `policy` 声明）为唯一规范源，前端生成文件由 `go run ./cmd/gen-agent-tool-schemas` 生成并有 Go 漂移测试；API 模式前端只消费服务端 Run/SSE（`agent-run/` 模块基于单源 Zod v4 `z.infer` 校验并消费 `event: agent_delta`、`server-events/`、`canvas-agent-session.ts`、`canvas-agent-run-controller.ts`），不保留浏览器 API 循环与协议状态；思考深度按模型 `TextThinkingConfig` 能力选择并保存每模型偏好，单次空输出/超时重试临时降级 `off` 不覆盖用户选择。
- `docker-compose.yml` 与 `docker-compose.local.yml` 保持同一结构：Postgres/Redis（生产 `docker-compose.yml` 默认 `--maxmemory-policy noeviction` 禁止驱逐状态键）/独立 `agent-runner`（`read_only`/`tmpfs`/`cap_drop: [ALL]`/`mem_limit`/`pids_limit`/`healthcheck`）、一次性 `migrate` 服务 + `depends_on.service_completed_successfully`、持久卷、`APP_ENV=production`、显式容器 `PORT=3000`、传入 `ADMIN_PASSWORD`/`METRICS_TOKEN`/`JWT_SECRET`/`DATA_ENCRYPT_KEY`/`PUBLIC_BASE_URL`/`AGENT_RUNNER_TOKEN` 必填校验，并注入 `AGENT_RUNNER_URL=http://agent-runner:8081`、`AGENT_BRIDGE_HOST=app`、`AGENT_BRIDGE_LISTEN_ADDR=0.0.0.0:18081`、`SHUTDOWN_TIMEOUT_SECONDS=35`（匹配 `stop_grace_period: 45s`）与多实例友好连接池 `DB_MAX_OPEN_CONNS=20`/`DB_MAX_IDLE_CONNS=10`。`render.yaml` 包含 Web 服务（`plan: standard`、`healthCheckPath: /readyz`、`preDeployCommand: "/app/migrate up"`、持久盘、Redis `noeviction`、`DB_MAX_OPEN_CONNS=15`/`DB_MAX_IDLE_CONNS=10`、`SHUTDOWN_TIMEOUT_SECONDS=35`、`AGENT_RUNNER_URL/AGENT_RUNNER_TOKEN/AGENT_BRIDGE_HOST`、`AGENT_BRIDGE_LISTEN_ADDR=0.0.0.0:18081`）与独立私有 `agent-runner` 服务（`pserv`、`plan: standard`、`agent-runner/Dockerfile`，由 Render 执行 TCP 8081 探测），不保留 `JWT_EXPIRE_HOURS`。
- 环境变量以 `.env.example` 与 `docs/backend/local-development.md` 为准：删旧变量（`JWT_EXPIRE_HOURS`、`PROMPT_DATA_DIR`、`CANVAS_PUBLIC_BASE_URL`、`CANVAS_ALLOW_PRIVATE_UPSTREAMS`、`CANVAS_MCP_ALLOWED_PRIVATE_HOSTS`）；新增 `MCP_ALLOWED_PRIVATE_HOSTS`（仅 MCP）、`PAYMENT_PLUGIN_DEV_BUILD`（仅本地显式开启支付插件运行时构建）、`REDIS_TLS`、`FFMPEG_PATH`/`FFPROBE_PATH`、`AGENT_BRIDGE_LISTEN_ADDR`（生产必填且禁 `:0`）与 `SHUTDOWN_TIMEOUT_SECONDS`（默认 35s）；`DATA_ENCRYPT_KEY` 是独立的凭据加密密钥（生产必填且 ≥16 字符，轮换需重新录入凭据）；`ADMIN_PHONE` 无默认值、可选；`METRICS_TOKEN` 生产必填 ≥16。
- Docker/Compose/Render/发布包端口统一 `3000`（独立 `agent-runner` 容器/服务内部端口 `8081`，不暴露公网）；本地后端默认 `8080`，前端 dev `3000`。发布脚本 `scripts/build-release.sh` 仅使用 bun，打包迁移/支付可执行体、插件包、独立 `agent-runner/` 运行时（`start-agent-runner.sh`，目标机运行需 Node.js >= 22.19.0 与 npm，首次自动 `npm ci --omit=dev`）、完整 `.env` 模板（`ADMIN_PASSWORD` 与 `AGENT_RUNNER_TOKEN` 空占位）与迁移锁/破坏性保护/五步重置说明；`start-api.sh` 默认先迁移再启动且 `PORT=3000`。
- 迁移并发与保护：PostgreSQL 使用 goose session 级 advisory lock；`cmd/migrate down` 首版/`-target=0` 默认拒绝，必须 `--allow-destructive` 或 `MIGRATE_ALLOW_DESTRUCTIVE=1`。
- CI（`.github/workflows/ci.yml`）必须覆盖：gofmt、`go vet`、`staticcheck -checks U1000`、`go build`、archtest（含 schema ownership、model/dto 边界、非测试 Go `< 750` 行、`TestNoDiscardedTxParam`、`TestNoUnmanagedGoroutines`、`TestRepositoryRequiresContext`、`TestNoDirectGormQueriesInApplication`、双向跨端 `TestCrossEndStrictContracts`、`TestCanvasCapabilityCrossEndContract` 与 PostgreSQL 92 张业务表物理 schema）、真实 PostgreSQL 服务下的全量 `go test -count=1 ./...`（含 `./internal/bootstrap`）与关键并发包 `go test -race`、Pi 运行时 `agent-runtime/pi` 的 `npm test`（含等待调用携带真实结果恢复且不重跑原提示）、`canvas-agent` 单测、PostgreSQL `migrate up/status/down/status/up`、`canvas-agent/native/comfy-bridge` 独立 Go 模块 gofmt/vet/test、前端 typecheck/vitest/边界自测/边界检查（静态+动态环、零死文件、禁 `workbench → canvas`）/build、Playwright 真实后端 E2E（`scripts/run-e2e.sh`）、`agent-runner/server.test.mjs` 与主镜像/独立 `agent-runner` 镜像构建、缺少 Agent 变量 fail-fast、镜像迁移 smoke（`/readyz`、无 token `/metrics` 401、带 `METRICS_TOKEN` 200、默认端口 3000）。
- 零基线与快照治理：前后端架构门禁均采用**零容忍模式**（已彻底删除旧 `internal/archtest/baseline.txt` 与 `web/scripts/check-boundaries.baseline.json` 豁免脚手架，任何违规或超 1200 行直接失败）；`internal/transport/router/testdata/routes.golden` 本地变更需 `UPDATE_ROUTES_GOLDEN=1 ROUTES_GOLDEN_CONFIRM=1`；CI 环境禁止设置更新变量并在 diff 中拒绝快照漂移。`plugin-conformance.yml` 使用 `./internal/shared/protocol` 覆盖官方协议包与支付包/支付 RPC 测试，并增加 `payment-plugins` 契约测试，以 Python 脚本校验插件包锁；插件包锁为仓库内固定基线，不依赖外部兄弟目录。历史一次性脚本已移除，禁止恢复旧目录引用。
- Canvas Agent：`canvas-agent/package.json`、`canvas-agent/.codex-plugin/plugin.json`、`index.mjs`、`codex.mjs` 版本号同步（当前 `0.1.6`）；网页/README/features 推荐启动命令统一为 `npx -y @mfncanvas/canvas-agent@latest`；本地 Token 仅保存在 `~/.mfncanvas/codex-agent.json`（`0600`），服务只监听 `127.0.0.1` 并使用常量时间校验，站点会话只认 HttpOnly Cookie，本地 Agent Token 不写入 localStorage。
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
- 架构决策记录位于 `docs/adr/`：模块 DAG（0001）、认证双轨（0002）、版本化迁移与迁移锁（0003）、存储一致性（0004）、运行时生命周期与可观测性（0005）、工作流任务两阶段提交与预建补偿（0006）、任务结果交付与计费待核对/幂等（0007）、前端本地优先同步与待同步可见性（0008）、通用画布 Agent 执行边界（0009）、Agent 记忆架构（0010）；重大架构变更必须新增或更新 ADR。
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
- 画布立即物理硬删、叶子路径字段级并发合并与素材强删断链修复：`CreateCanvasMediaVersion` 校验 `canvasID` 合法性并强制要求父 `canvas_projects`、目标节点与父版本均已存在且归属当前用户（否则直接 404/409 拒写且绝不落库、不扣配额，已彻底移除 `canvas_media_versions.pending_reason` 列、`idx_canvas_versions_pending` 索引与 `canvas_version_pending` 错误码；前端登记版本前先保存画布再按父→子拓扑序提交）。画布单删/批删已硬切为**立即物理硬删**（无 `canvas_projects.deleted_at` 软删列、无 7 天软删保留）：在配额锁（`WithQuota`）→ 账号锁（`LockCanvasOwnerTx`）→ 画布行锁单事务内原子完成租约校验、Agent 活动校验与级联清理、画布与媒体版本/计数器/引用物理删除，以及无其他引用资源的即时软删与 `resource_deletion_jobs` outbox 投递（提交后失效配额缓存立即释放配额）；`canvas-project-cleanup` 调度器仅定期清理过期归档素材。画布同步（`PATCH /api/v1/canvas-projects/:id/operations`）升级为**叶子路径字段级并发合并**（`patch_node` 强制完整 `Before` 校验）：不同节点或同节点不同字段在行锁下基于 `before/beforeValue` 自动合并并递增 Revision，仅同字段基线冲突才返回 `canvas_field_conflict`。素材删除支持 `purge=true` 二次确认强删（跳过画布/历史引用拦截，仍保护官方素材、跨用户资源与在途生成任务，秒级释放存储配额）；画布加载严格对齐影策（`GET` 不在内存改写 DB 原文），仅在保存/同步时经 `RepairPurgedCanvasMediaOnSave` 自动检测并清理已强删的断链媒体引用（详见 [画布数据结构](docs/backend/canvas-data-structure.md)）。

## 通用画布 Agent 执行规则

- 嵌套事务不能提前广播：画布占用、授权、建单和预占在同一事务内，只有外层提交后通知。恢复 worker 只核对已提交的尝试；撤销排版只逆转原坐标，禁止覆盖无关编辑。

- 界面仅投影回执；Pi 与 Codex 只适配协议，平台操作应共用服务端授权与执行。模型的文字、表单答案、工具参数与计划勾选都不是用户批准。外部直接注册 MCP 与 Codex 共用服务端只读查询 `POST /api/v1/agent/actions/query` 和写入审批 `POST /api/v1/agent/actions/propose`；Bridge 只接受 `protocolVersion=1`，未知 Agent 线格式直接拒绝，不保留浏览器本地写/查询执行器或旧协议兼容兜底。
- 新会话应默认请求审批。准备阶段冻结主体、范围、版本和规范命令，不产生副作用。普通写审批不得覆盖收费，每个收费任务独立报价、上限、有效期和一次授权；执行前重新检查权限、归属、版本与价格。外部执行初始正上限（`max_credits_microcredits`、`max_generation_tasks`、`max_video_seconds` 三维度）只能来自用户通过 `PUT /api/v1/agent/permission` 显式确认的上限，未设置时即使请求 ≤ 服务端默认上限也不得自动付款，外部请求只能收紧且换 execution/run ID、重试或审批不能绕过。**Agent 4 项预算语义统一**：`maxCredits` 必填且 `> 0`（前端表单限制 `>= 1`，默认 200、上限 1,000,000，仅 `read_only` 会话允许为 0，不再用 0 表示“退回人工审批”）；`maxSteps`、`maxGenerationTasks`、`maxVideoSeconds` 统一为 `0 = 不限`（其中 `maxSteps=0` 在执行期受防死循环安全硬上限 `MaxAllowedSteps=9999` 保护，正数最大 9999；负数/小数等非法值一律拒绝）。
- 调用身份与动作尝试分开。原键异参拒绝，重放仍检查访问权。无可信版本的读取、报价、任务和错误不缓存。未知提交先查业务回执，禁止换键重发；补写只能针对原任务。画布撤销不能退款。
- 工具入口只消费原生工具调用/事件（正文、代码块、结构化正文与 JSON 示例不触发工具）；整步结构错误零副作用拒绝，单条参数错误绑定原 `callId` 预写结构化纠偏回执（`taskSubmitted=false`），连续最多 3 批有界纠偏；Pi 进程恢复对未答调用按原 `callId` 回放/幂等核对并追加真实 `toolResult` 续跑，不重跑原提示、不重复副作用（详见 [ADR 0009](docs/adr/0009-agent-execution.md) 与 [模块手册](internal/modules/agent/README.md)）。
- 会话删除禁止复用已删除 `conversation_id`：`DELETE /api/v1/agent/conversations/:id?projectId=...`（已硬切删除废弃参数 `sessionVersion` 与旧 `superseded` 复用清库机）在事务内先校验无未决支付（存在 `stage=media` 且尝试 `ready/claimed/unconfirmed` 时返回 409 `agent_payment_unresolved` 且不取消 Run、不落墓碑），随后持久化 `agent_conversation_deletions` 唯一墓碑（唯一索引 `ux_agent_conversation_deletions_scope (user_id, project_id, conversation_id)`，状态仅 `deleting → deleted`），取消活跃 Run 并等待本地/远端 Node 退出后物理清理该会话数据（保留 `deleted` 墓碑防复用）；`CreateRun`（合并建 Run 与写首事件为同一事务）、`SaveProjectCheckpoint`、`SetPermission` 等写入路径遇已进入删除或已删除的 `conversation_id` 一律返回 409 拒绝复用；删除/清空会话后前端一律生成全新 UUID `conversationId`，并按账号 scope 持久化逐会话清理台账，部分失败只补未完成步骤。
- Agent 不得成为普通画布、素材、任务和计费的运行前提。新增工具与运行时按 [模块手册](internal/modules/agent/README.md) 逐项核验；未落地项必须在交付说明中列出。

- 会话计划与结构化提问：`GET/POST /api/v1/agent/work` 读取或准备，`POST /api/v1/agent/work/answer` 按会话版本、表单 ID 和版本一次消费，`POST /api/v1/agent/work/advice` 确认纯建议步骤，`POST /api/v1/agent/work/resume` 供 Codex 以 `claim/complete/release` CAS 领取/结束等待调用恢复权。`set_agent_state.steps` 按依赖顺序提交，纯建议步骤使用 `stage=advice` 且不绑定工具、不创建任务；`present_choices.fields` 支持文本、数值、参数、单选、多选、节点和当前画布已成功的素材节点。表单按确认点指纹去重，已回答/拒绝/过期的相同确认点不反复询问；完成只取真实动作回执或用户建议确认，表单回答不授权付款。多个低风险画布写入可用 `apply_canvas_batch` 合并为一个原子审批组和一次撤销记录。
- 等待调用与恢复：表单提交/拒绝和审批决定（批准、拒绝、过期、失效）在各自事务内同时更新 `agent_waiting_calls`（`waiting → ready → resuming → resumed`）并携带真实结果唤醒原 Run/Codex 调用；审批等待使用 `waiting_approval`，画布与媒体共用同一等待表。旧版本回答 409，同答重复按当前状态幂等重放且不推进版本。API Run 在 `waiting_input/waiting_approval` 释放进程与租约，恢复 worker 按原租约 epoch 领取恢复权，以 Pi custom message 携带真实结果触发下一模型步，绝不重跑原始用户提示或直接创建付费任务；Codex 前端按 claim 载荷恢复原线程并 complete/release；取消/过期/失租不得恢复或写终态。`agent_waiting_calls` 最终回答/拒绝/审批回执不可重放为新授权。审批批准前按字段级操作校验重验本次触及的目标，无关画布修改不使审批失效；恢复 worker 同时处理 `approved+ready` 重放与 `claimed/unconfirmed` 核对补写。
- 检查点与长上下文：`agent_project_checkpoints` 只由当前画布 revision/对象版本、审批确认、待办、未答表单、任务 ID 与等待调用确定性归约，与 `agent_memory_*`、`agent_pi_sessions` 分开；只读 `GET /agent/work` 不隐式写检查点，恢复/模型步重查真实版本。Pi 仅保留其原生 compaction 调度，Codex 仅使用线程 `summary:auto` 与用量接口；模型网关先缩短可重查旧只读回执再按完整轮次裁剪，禁止截断未答表单、待批动作与未结任务引用；压缩失败必须保留确定事实并继续注入，超限显式停止，不隐式发起收费总结。
- 会话工作记录允许追加步骤或改标题，原执行条件不可替换。`agent_action_intents` 与 `agent_execution_attempts` 同时保存 `step_id` 和 `step_version`。`GET /api/v1/agent/work` 从当前画布及审批回执重建 `facts/checkpoint`，供 API 和 Codex 续轮参考；该投影不具授权效力。
- Agent 可选性验收：禁止以隐藏助手 UI 或返回 503 代替移除 Agent。测试必须在不调用 `wireAgent`、不启动 agent-recovery/cleanup worker 的业务栈上验证普通画布编辑、上传、手动生成与真实账单预占仍完整可用；`internal/bootstrap/agent_optional_test.go` 为固定入口。真实计费联合事务故障验收见 `internal/bootstrap/agent_billing_chain_test.go`（真实预占/账本/任务/授权消费/画布占用，故障回滚零扣费零广播，成功一扣费一次广播），不得用直插实体或仅模拟代替。
