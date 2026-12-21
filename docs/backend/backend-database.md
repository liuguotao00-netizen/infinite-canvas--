---
title: 数据库说明
description: SQLite + PostgreSQL 版本化迁移、00001 最终 schema、表归属、迁移锁与重置流程
---

# 数据库说明

本文档描述后端当前目标 schema、版本化迁移流程、迁移锁与表归属。后端通过 GORM 访问数据库，但**生产建表只允许版本化迁移**，启动路径不执行 `AutoMigrate`。

## 1. 数据库支持范围

- 仅支持 **SQLite** 与 **PostgreSQL**（`STORAGE_DRIVER=sqlite|postgres`），默认 `postgres`。
- 已移除 MySQL 驱动与 `mysql` / `postgresql` 别名分支；配置校验遇到不支持的值直接失败。
- SQLite 使用纯 Go 驱动（modernc），默认启用 WAL、`busy_timeout` 与 `_txlock=immediate`，适合本地开发与单机部署；PostgreSQL 使用 `pgx/v5`，用于生产与多实例部署。
- 短字符串字段通过 `gorm:"size:N"` 声明长度（PostgreSQL 为 `varchar(N)`，SQLite 为 `text`）；标识/引用列统一使用 `size:64` 以容纳 `prefix-<uuid>` 前缀 ID（如 `user-<uuid>`、`session-<uuid>`），避免 PostgreSQL 长度校验失败；正文、JSON、URL 使用文本类型。
- SQLite 默认库路径、上传分片、临时文件与插件运行时统一由 `DATA_DIR` 派生；PostgreSQL 使用完整 `DATABASE_DSN`（Docker Compose 内网使用服务名 `postgres:5432`）。
- **无数据库外键约束**：迁移使用 `DisableForeignKeyConstraintWhenMigrating: true`，模型不声明 GORM 关系/外键；`user_id`、`task_id`、`billing_order_id`、`owner_key` 等均为逻辑引用，由模块事务与业务方法维护一致性。`schema_ownership` 测试显式断言两侧均无 FK/关系声明。

## 2. 版本化迁移

工具链：`github.com/pressly/goose/v3`（Go migrations），版本表为 `goose_db_version`。

### 命令入口

统一入口为 `cmd/migrate`（二进制名 `mfncanvas-migrate`）：

```bash
go run ./cmd/migrate up                              # 升级到最新版本
go run ./cmd/migrate status                          # 查看 current/latest 与每个版本状态
go run ./cmd/migrate down                            # 回滚最近 1 个版本（首版需 --allow-destructive）
go run ./cmd/migrate down -target=0 --allow-destructive  # 清空全部表（破坏性，需显式确认）
go run ./cmd/migrate up -target=1                    # 仅迁移到指定版本
go run ./cmd/migrate down -target=1                  # 回滚到指定版本（不含目标版本）
```

- 命令读取与主服务相同的 `STORAGE_DRIVER` / `DATABASE_DSN` / `DATA_DIR` 配置；严格校验命令、`-target` 与多余参数（`up -target` 必须 ≥1，负数与未知命令直接报错）。
- **破坏性回滚保护**：首版 `down`（会删除全部表）与 `down -target=0` 默认报错拒绝执行，必须显式传入 `--allow-destructive` 或设置 `MIGRATE_ALLOW_DESTRUCTIVE=1`。
- 迁移集合只在 `internal/platform/database/migrations/migrations.go` 的 `ForDialect` 中显式注册，业务包禁止使用 goose 全局 `init` 副作用。
- `migrations.LatestVersion()` 返回当前最新版本号；bootstrap 启动时只读校验数据库版本，`current != latest`（落后或领先）均拒绝启动并提示执行迁移/回退代码。

### 迁移并发锁

- **PostgreSQL**：使用 goose 官方 session 级 advisory lock（`lock.NewPostgresSessionLocker()` + `goose.WithSessionLocker`）。多实例/迁移服务并发执行 `up` 时由数据库会话锁串行化，锁随迁移连接释放。
- **SQLite**：goose 无内置跨进程锁，使用 `gofrs/flock` 对 `DATA_DIR/.migrate.lock` 加文件锁（`TryLockContext` 轮询等待）；未加载配置的单元测试退回系统临时目录的 `mfncanvas-migrate.lock`，不在源码目录生成锁文件。
- `database.EnsureUpToDate` 的启动版本预检与 `Up`/`UpTo`/`Down`/`DownTo` 共用同一锁入口，避免并发迁移过程中读到中间版本。
- 锁只解决并发互斥，不替代版本化迁移；迁移体在 goose 事务内执行，失败整体回滚。

### 版本历史与 00001 基线约定

| 版本 | 文件 | 说明 |
| --- | --- | --- |
| 1 | `00001_init.go` | **最终完整 schema 单一来源**；表结构定义在 `00001_init.go` 的 `initModels()` 与 `migrations/initschema/*.go` |
| 2 | `00002_canvas_owner_key.go` | **已删除**：旧 `user_id → owner_key` 在线改名/索引补偿属于旧数据兼容层，已整体移除；`owner_key` 列与索引直接写入 00001 基线 |

- **未发布前可直接修改 00001 基线**：项目尚未上线，不保留旧数据兼容/回填/双读；任何 schema 变更（`tasks` 的幂等/执行归属/隐藏/正文期限/供应商提交字段与索引、`tasks.workflow_plan_json`/`settlement_evidence_json`、`billing_orders.request_hash` 与唯一索引、`payment_orders.provider_trade_no` 部分唯一索引、`payment_anomalies`、`upload_reservations` 预留字段、移除旧列等）都直接写入 `00001_init.go` + `initschema/`，不追加 `00002+` 修旧数据迁移，也不保留历史列兼容。
- **发布后只能追加版本**：一旦正式发布/冻结基线，`00001_init.go` 不可再修改，后续结构变更必须新增 `00002_*.go`、`00003_*.go` 等版本，且迁移版本必须保持单向、可回滚。
- 当前 `LatestVersion() == 1`；新环境/重置环境从空库执行 `00001_init.go` 重建。
- `database.OpenTestDB(t)` 使用 `t.TempDir()` 的 SQLite 临时库并执行完整迁移；`AutoMigrate` 只允许出现在迁移体内部与测试临时库，禁止在启动路径调用。
- schema 一致性由 `internal/archtest` 强制：`TestInitschemaMatchesRuntimeModels` 对比每个运行时模型与 initschema 的列、主键、普通/组合/唯一索引（含优先级）与外键/关系；`TestPhysicalSchemaSQLite`/`TestPhysicalSchemaPostgres` 在真实迁移后通过 `PRAGMA` 与 `information_schema`/`pg_indexes`/`pg_constraint` 校验物理表结构。

### 00001 最终 schema 关键约定

- 画布域四张表 `canvas_projects`、`canvas_edit_leases`、`canvas_mutation_receipts`、`canvas_shares` 统一使用归属列 **`owner_key`**（不再有 `user_id`）；画布项目复合索引为 `idx_canvas_projects_owner_deleted_updated (owner_key, deleted_at, updated_at)`。团队归属未来只通过 `internal/shared/workspace.OwnerKey` 扩展，不新增画布团队列。
- `users` 表已删除旧自定义渠道权限列（本地/自定义渠道已下线），`users` 也不持久化 `credits`（由 `credit_accounts` 投影）。
- `tasks` 在既有任务字段之外包含：`workflow_plan_json`（工作流 Prepare 阶段不可变执行计划）、`settlement_evidence_json`（终态计费证据快照）、`idempotency_key`（非空，账号内操作键）、`request_hash`（非空，内容指纹）、`client_task_id`（仅前端占位映射）、`execution_kind`（非空，服务端指定 `standard`/`workflow`/`agent_draft`）、`user_hidden_at`（用户从历史移除，不用 GORM 软删）、`content_expires_at`/`content_purged_at`（正文期限与清理标记）、`provider_submit_key`/`provider_dispatch_state`（上游稳定提交键与发送阶段 `pending/sending/accepted/unknown`）、`execution_diagnostic_json`、`cancellation_source`/`cancellation_actor_id`/`cancellation_requested_at`、`route_run`、`storage_bytes` 等。任务级唯一约束与索引：`ux_tasks_user_idempotency (user_id, idempotency_key)`（唯一）、`idx_tasks_user_created (user_id, created_at)`、`idx_tasks_user_project_created (user_id, project_id, created_at)`、`idx_tasks_user_status_created (user_id, status, created_at)`、`idx_tasks_user_visible (user_id, user_hidden_at, created_at)`、`idx_tasks_user_client (user_id, client_task_id)`、`idx_tasks_user_drafts (user_id, execution_kind, completed_at)`、`idx_tasks_execution_claim (execution_kind, status)`、`idx_tasks_content_expiry (content_expires_at, created_at)`、`idx_tasks_status_created (status, created_at)`、`idx_tasks_claim (status, lease_expires_at, created_at)`、`idx_tasks_provider_cancel (provider_cancel_status, status, provider_cancel_next_check_at)`、`idx_tasks_created_epoch`、`idx_tasks_user_storage (user_id, storage_bytes)`；另有 GORM 生成的单列索引（如 `trace_id`/`request_id`/`project_id`/`source`/`type`/`status`/逻辑模型与渠道列/`billing_order_id`/`provider_request_id`/`lease_owner`/`lease_expires_at`/`next_poll_at` 等）。
- `billing_orders` 包含 `request_hash`（请求指纹）与唯一索引 `ux_billing_user_idempotency (user_id, idempotency_key)`；同一用户同幂等键仅允许一单，跨用户互不复用；状态 `reserved/running/settled/refunded/uncertain`，人工核对补充的 `resolution_note`/`resolved_by` 等字段随单持久化。
- `payment_orders` 包含支付订单金额/商品/库存预留/状态/插件快照与履约字段；关键唯一约束：`idx_payment_user_idempotency (user_id, idempotency_key)`（唯一）、`merchant_order_no` 唯一、**`ux_payment_provider_trade_no (provider_trade_no) WHERE provider_trade_no <> ''` 部分唯一索引**（同一非空渠道流水号最多被一个订单占用入账，空流水号允许多笔未支付订单共存）。`payment_anomalies` 为支付异常一等表（如关单后收到真实支付 `closed_order_paid`），唯一约束 `idx_payment_anomaly_order_kind (order_id, kind)`。
- `upload_reservations` 包含 `reserved_bytes`、`status`（`active`/`consumed`/`released`）、`expires_at`、`consumed_at`、`resource_id` 等配额预留字段，并建立 `status`/`expires_at` 索引。
- `api_call_logs` 的 `request_id`、`trace_id` 为非空列并建索引；`logs/dto` 中 `ApiCallLog`（实体，带持久化标签）与 `APICallLogView`（查询视图）分离，展示字段不再通过 `gorm:"-"` 污染实体。模块公开 DTO 与持久化实体统一归属 `internal/modules/<module>/dto/`（`canvas`/`workflows` 保留 `model/` 内部模型），跨模块只消费模块公开 service 或 `dto`。
- `resources` 不含 `public_url` 列，对象访问只按 `storage_setting_id` 指向的 `storage_locations` 快照解析。
- `storage_locations` 仅保留 9 列：`id, scope, owner_id, provider, location_digest, value_json, active, created_at, updated_at`；凭据密文写入 `value_json`（`enc:v1:`）。不建 `storage_provider_tests` 表，连接测试使用无状态 HMAC `testTicket`。
- 补偿/队列表：`resource_deletion_jobs`（删除 outbox，软删后异步清理对象）、`resource_offload_jobs`（离线上传/落本地补偿队列）与 `upload_reservations`（上传/生成结果配额预留与过期索引）。
- 不建/已删除：`storage_objects`（媒体真相源为 `resources`）、`accounted_storage` 回填标记、旧 `ai_call_logs`、`storage_provider_tests`、`video_tasks`/`canvas_image_tasks`/`canvas_audio_tasks` 等旧分表。

## 3. 表与模型归属

每张业务表只允许有一个归属模块（`goose_db_version` 为迁移系统表，不计入）。运行时模型 `TableName()`、`initschema` 与 `00001_init.go` 的 `initModels()` 必须与下表一致；新增表必须先确定唯一归属并同步本文档与 schema 测试。

| 归属 | 表 |
| --- | --- |
| settings | `settings`、`banner_announcements` |
| logs | `api_call_logs`（替代旧 `ai_call_logs`） |
| users | `users`、`user_configs`、`user_groups`、`user_group_channels`、`assets`、`asset_folders`、`official_assets`、`agent_skills`、`agent_skill_files` |
| auth | `user_sessions`、`login_logs`、`risk_events`、`sms_send_records` |
| storage | `resources`、`storage_locations`、`storage_settings`、`upload_reservations`、`resource_deletion_jobs`、`resource_offload_jobs`、`user_storage_grants`、`user_storage_states`、`user_daily_upload_usages` |
| billing | `credit_accounts`、`credit_ledger_entries`、`billing_orders`、`membership_periods`、`topup_products`、`redeem_batches`、`redeem_codes`；团队扩展骨架 `teams`、`team_memberships`、`credit_transfers`（`internal/modules/billing/team` 保留模型/仓储与单测，不挂路由） |
| payment | `payment_provider_configs`、`payment_orders`、`payment_notifications`、`payment_anomalies`、`payment_reconciliation_runs`、`payment_reconciliation_items` |
| channels | `model_channels`、`channel_models`、`channel_model_price_tiers`、`logical_models`、`logical_model_revisions`、`logical_model_routes`、`logical_model_price_skus`、`model_capability_templates`、`channel_protocol_selections`、`channel_catalog_snapshots`（仅 `[]string` 模型 ID 快照） |
| generation | `tasks`、`task_logs`、`task_text_delta`、`route_attempts`、`video_generation_logs`、`image_generation_logs` |
| canvas | `canvas_projects`、`canvas_edit_leases`、`canvas_mutation_receipts`、`canvas_shares`（全部使用 `owner_key`） |
| workflows | `creative_workflows`、`comfy_bridges`、`comfy_bridge_requests` |
| admin 内容 | `prompts`、`prompt_categories`、`tools`、`tool_favorites`、`plugin_platform_states`、`user_plugin_states` |
| platform/audit | `admin_audit_events`（仅通过 `platform/audit` 公开方法写入/查询） |

> 表名说明：`task_text_delta` 为**单数**表名（模型 `TaskTextDelta` 显式 `TableName() = "task_text_delta"`，不按 GORM 默认复数 `task_text_deltas` 生成）；其索引名沿用 `idx_task_text_deltas_sequence (task_id, sequence)` 与 `idx_task_text_deltas_user_created (user_id, created_at)`，索引名中的复数仅作历史命名，表名以单数为准。

## 4. 核心表说明

### users / user_configs / user_groups

- `users`：`id`（主键）、`username`（唯一）、`password`（哈希）、`avatar_url`、`role`（`guest`/`user`/`admin`）、`user_group`（基础组 code）、`membership_until`（会员权益链游标）、`wechat_id`、`phone`（加密存储）、`status`（`active`/`ban`）、`last_login_at`、`password_updated_at`、`extra` JSON、`created_at`/`updated_at`。不再有旧自定义渠道权限列；用户可用算力不落 `users`，统一由 `credit_accounts` 微积分账户投影。
- `user_configs`：`user_id` 主键，`model_config`（用户模型/偏好配置 JSON）、`image_history`（历史同步数据）与时间戳；不支持用户自配 S3/WebDAV，也拒绝旧本地渠道凭据字段。
- `user_groups`：分组定义（倍率 `ratio_basis_points`、徽章等）；`user_group_channels` 为分组可访问渠道关联表。

### assets / asset_folders / official_assets

- `assets`：个人素材库（`id`、`user_id`、`folder_id`、`kind`、`title`、`cover_url`、`category`、`status`、`tags` JSON、`payload` 完整 Asset JSON、时间戳）；回收站是 `status=archived`，不是独立表。生成结果由前端物化写入 `generation_<sha256>` 行，后端只在媒体恢复时补登。
- `asset_folders`：一层自定义文件夹（`id`、`user_id`、`name`、`name_key`、`position`）。
- `official_assets`：管理端公开素材库。

### resources / storage_locations / 上传与补偿队列

- `resources`：用户媒体与生成结果的云端真相源（前端键 `resource:{id}`，经 `/api/resources/{id}/file` 读取）。字段：`id`、`user_id`、`kind`、`status`（`pending`/`ready`/`failed`/`deleted`）、`provider`、`endpoint`、`bucket`、`storage_setting_id`、`object_key`、`mime_type`、`size`、`width`/`height`/`duration_ms`/`etag`、播放副本与缩略图字段、`upload_key`（幂等键，`(user_id, upload_key)` 唯一）、`error`、`created_at`、`updated_at`。配额 `usedBytes` 只汇总 `status=ready` 的 `size`（playback 副本不计）。
- `storage_locations`：不可变对象存储位置快照与凭据密文；`scope + owner_id + provider + location_digest` 唯一，`value_json` 保存 `enc:v1:` 加密后的 provider 配置。
- `storage_settings`：storage 模块自有的单行平台存储配置表（主键 `id` 固定 `platform`，`value_json` 保存加密后的存储配置，`updated_at`），与 `settings` 聚合解耦；`settings` 表不持久化存储 Provider 配置。
- `upload_reservations`：上传会话与生成结果的配额预留（`id`、`user_id`、`size`、`reserved_bytes`、`day`、`kind`（`whole`/`chunk`）、`status`（`active`/`consumed`/`released`）、`expires_at`、`consumed_at`、`resource_id`、`created_at`）。配额准入按 `used + active.reserved_bytes + size <= quota` 在同一事务校验；上传完成/生成结果落盘后转 `consumed`，失败或过期清理转 `released` 并回收分片目录。索引：`user_id`、`status`、`expires_at`。
- `resource_deletion_jobs`：删除 outbox（`id`、`user_id`、`resource_id`、冻结的 `provider/endpoint/bucket/storage_setting_id/object_key`、`status`、`attempts`、`next_attempt_at`、`last_error`、租约字段、时间戳）；资源删除先事务标记 `deleted` 并入队，再由 worker 用独立超时 context 删除对象、失败退避重试。
- `resource_offload_jobs`：云存储失败落本地的离线上传补偿队列（`id`、`resource_id` 唯一、`target_*` 冻结目标、`status`：`pending/processing/done/failed/cancelled`、`attempts`、`last_error`、本地清理时间等）。
- `user_storage_grants` / `user_storage_states` / `user_daily_upload_usages`：用户存储配额、赠送授权与每日上传量统计。

### tasks / 任务关联表

- `tasks`：图片、视频、音频、文本与内部工作流草稿统一生成任务表；`status` 状态机 `queued → running → succeeded | failed | cancelled`，文本回放专用 `text_replay`。`execution_kind` 为 `standard`/`workflow`/`agent_draft`（非空），决定唯一执行者；`idempotency_key`/`request_hash` 非空并以 `(user_id, idempotency_key)` 唯一防重；`client_task_id` 仅作前端占位映射，服务端任务 ID 前缀为 `task_`/`wf-<capability>-`/`draft_`。主要字段：`id`、`user_id`、`idempotency_key`、`request_hash`、`client_task_id`、`execution_kind`、`user_hidden_at`、`content_expires_at`、`content_purged_at`、`provider_submit_key`、`provider_dispatch_state`、`project_id`、`provider`、`type`、`status`、`stage`、`progress`、`prompt`、`operation`、`model`、`logical_model_id`/`logical_model_revision_id`/`route_id`/`channel_model_id`、`protocol_binding_json`、`workflow_plan_json`（工作流不可变执行计划）、`provider_request_id`、`provider_cancel_status/error/attempts/requested_at/cancelled_at/next_check_at`、`route_run`、`input_json`、`result_json`、`text_draft`、`media_recovery_json`、`settlement_evidence_json`（终态计费证据快照：任务类型、模型/渠道、Token 用量、音频实测时长/证据来源、视频秒数、提交结果、`resultPersistenceFailed`/`upstreamSucceeded`/`mediaRecovery` 等）、`execution_diagnostic_json`、`cancellation_source`/`cancellation_actor_id`/`cancellation_requested_at`、`error`、`attempts`、`lease_owner`、`lease_expires_at`、`next_poll_at`、`billing_order_id`、`storage_bytes`、时间戳等。索引：`ux_tasks_user_idempotency (user_id, idempotency_key)`、`idx_tasks_user_created (user_id, created_at)`、`idx_tasks_user_project_created (user_id, project_id, created_at)`、`idx_tasks_user_status_created (user_id, status, created_at)`、`idx_tasks_user_visible (user_id, user_hidden_at, created_at)`、`idx_tasks_user_client (user_id, client_task_id)`、`idx_tasks_user_drafts (user_id, execution_kind, completed_at)`、`idx_tasks_execution_claim (execution_kind, status)`、`idx_tasks_content_expiry (content_expires_at, created_at)`、`idx_tasks_status_created (status, created_at)`、`idx_tasks_claim (status, lease_expires_at, created_at)`、`idx_tasks_provider_cancel (provider_cancel_status, status, provider_cancel_next_check_at)`、`idx_tasks_created_epoch`、`idx_tasks_user_storage (user_id, storage_bytes)` 等。用户可见列表/详情/批量/文本流统一先按 `user_id + user_hidden_at IS NULL + execution_kind <> 'agent_draft'` 过滤再分页；`DELETE /api/v1/tasks/:id` 只写 `user_hidden_at`（重复隐藏幂等），不取消、不退款、不删行；隐藏任务与内部草稿不计入任务数/任务空间/活跃计数/作品历史，内部对账与后台收敛仍可读取；正文清理写 `content_purged_at` 并保留最小防重回执。
- 任务列表查询支持服务端 `type`/`source`/`status`/`activeOnly`/`projectId` 过滤与分页；`activeOnly=true` 对应 `status IN (queued, running)`。`provider` 为 `runninghub`/`comfyui` 的记录属于工作流任务，统一生成 worker 不领取；工作流任务在计费事务内预建记录与不可变计划（`workflow_plan_json`），上游提交在事务外执行，Submit 只读取计划不重算，超时未提交由恢复 worker 失败并收敛计费。
- 对外统一使用 **`id`** 表示本系统任务主键，上游回执 ID 写在 **`providerRequestId`**；不对外暴露 `task_id` 或 `errorDetail`。关联表中的 `task_id` 列是逻辑引用（无 FK 约束），值对应 `tasks.id`。
- 关联表：`route_attempts`（供应换路尝试快照，唯一 `(task_id, route_run, attempt_number)`）、`task_logs`（执行日志）、`task_text_delta`（流式文本增量，唯一 `(task_id, sequence)`）。
- 任务创建/成功/失败/取消与计费预占、结算、退款/待核对在同一数据库事务内收敛（`FinalizeTaskOutcomeInTx`）；重复终态幂等或冲突，不二次结算；账单终态规则见 [ADR 0007](../adr/0007-task-delivery-billing-reconciliation.md)。

### video_generation_logs / image_generation_logs

视频创作台与生图工作台的成果历史表（**不是运行态轮询表**）。两表结构一致：`id`（前端记录 ID）、`user_id`、`task_id`、结果标识（`video_id` / `image_id`）、`status`、`payload_json`（完整成果卡片 JSON）、`created_at`、`updated_at`、`deleted_at`（软删除，保留 7 天阻止旧客户端缓存复活）。删除时软删除并清空 `payload_json`。入库列仅读 `payload_json` 内嵌结构，不读旧根级字段。

### canvas_projects / canvas_edit_leases / canvas_mutation_receipts / canvas_shares

- `canvas_projects`：主键 `(owner_key, id)`；`project_data` 保存完整 `CanvasProject` JSON（节点/连线/会话/设置/视口），`revision` 云端版本用于 ops 冲突检测，`deleted_at` 软删除（超过 7 天物理清理）。索引 `idx_canvas_projects_owner_deleted_updated (owner_key, deleted_at, updated_at)`、`idx_canvas_projects_deleted_at (deleted_at)`。
- `canvas_edit_leases`：节点字段级编辑租约，主键 `(owner_key, canvas_id, node_id, field)`（`field` 默认空串表示整节点；非空表示字段级；`session_id`、`token`、`expires_at`，约 30 秒 TTL）。空 `field` 与任意字段租约互斥，非空字段仅与同字段/整节点互斥。
- `canvas_mutation_receipts`：ops `mutationId` 幂等回执（`id`、`owner_key`、`canvas_id`、`mutation_id`、`payload_digest`、`result_json`、`revision`、`created_at`）。
- `canvas_shares`：公开分享（`id`、`owner_key`、`project_id`、`token_hash` 唯一、`token_cipher` 加密令牌、`enabled`、`expires_at`、时间戳）；`(owner_key, project_id)` 唯一，同一归属同一画布最多一条。
- 写路径统一 `PATCH /api/v1/canvas-projects/:id/operations`：先 TryCreate 回执再 Finalize，行 revision CAS；冲突返回顶层 `reason=canvas_revision_conflict` + `data.currentRevision`。

### settings / banner_announcements

- `settings`：`key` 主键、`value` JSON、`created_at`、`updated_at`；键包含 `public`、`private`、`feature_availability`、`credit_policy`、`billing_auto_refund`、`agent-skills-initialized`、`creative-workflows-official-initialized`。字段语义见 [系统配置数据结构](system-settings.md)。保存分区配置在事务内通过行锁读取当前值（PostgreSQL `FOR UPDATE` / SQLite immediate 写锁）后应用 patch；JSON 解析错误显式返回。
- `banner_announcements`：常驻通知公告（json 富文本标题、正文、启停/排序与时间戳）。

### agent_skills / agent_skill_files

- `agent_skills`：系统预设与用户 Skill 同表，按 `source`（`system`/`user`）与 `owner_user_id` 隔离；`content` 最多 20000 Unicode 字符；停用的系统 Skill 不返回画布。未登录（guest）Skill 只存浏览器 IndexedDB，不入库。
- `agent_skill_files`：系统 Skill 附属目录与文件（`skill_id` + `path` 联合主键、`kind`、`content`、`sort`）；根 `SKILL.md` 仍以 `agent_skills.content` 为唯一来源；写入系统 Skill 时同事务替换附属记录。

### comfy_bridges / comfy_bridge_requests

- `comfy_bridges`：ComfyUI Bridge 设备（`id`、`owner_scope`、`owner_id`、`name`、`token_hash` 唯一、`enabled`、`last_seen_at`、`capabilities_json`、时间戳）；只保存 Token SHA-256 摘要。
- `comfy_bridge_requests`：桥接持久化请求队列（`id`、`bridge_id`、归属、`task_id`、`kind`、`status`：`pending/claimed/succeeded/failed`、`payload_json`、`result_json`、`error`、`lease_token`、`lease_expires_at`、`checkpoint_json`、`completed_at`、`cleanup_ready_at`、`expires_at`、时间戳）；普通执行请求一小时硬截止，`inspect_workflow` 三十秒硬截止。

### api_call_logs

上游 AI 调用与计费/生成内容快照的排障明细表，管理端日志中心与运营总览基于该表聚合（`request_id`/`trace_id` 非空索引，`created_at_epoch` 供聚合）。

主要字段：`id`、`user_id`、`channel_id`、`task_id`、`billing_order_id`、`trace_id`、`request_id`、`source`、`capability`、`operation`、`request_kind`、`billable`、`method`、`path`、`api_format`、`model`、`status`、`status_code`、`duration_ms`、`poll_count`、`provider_status`、`input_tokens`、`output_tokens`、`cached_tokens`、`cache_write_tokens`、`usage_available`、`media_count`、`video_seconds`、`provider_request_id`、`route_run`、`estimated_cost_micros`、`cost_available`、`currency`、`error_code`、`error`、`request_body`、`response_body`（脱敏截断）、`generation_content_json`、`started_at`、`created_at`、`storage_bytes`。日志按系统设置保留策略清理，不在写入路径强制滚动删除失败日志。

### payment_* / billing_* / channels 相关

- `payment_provider_configs`：支付渠道配置（凭据加密，记录配置快照对应的插件版本/摘要以判定 `requiresReconfigure`）；`payment_orders`：支付订单，主要字段：`id`、`user_id`、`idempotency_key`、`product_id`/`product_name`/`product_kind`、`product_snapshot_at`、`credits_microcredits`/`storage_bytes`/`storage_duration_days`/`membership_days`/`membership_group`/`membership_starts_at`/`membership_ends_at`、`amount_fen`/`currency`/`charge_amount_fen`/`charge_currency`/`exchange_rate_micros`、`payment_method`、`status`（`created/pending/closing/closed/credited/create_failed`）、`provider_id`/`plugin_id`/`plugin_version`/`config_version`/`provider_config_id`/`provider_config_version`、`checkout_mode`/`checkout_value`/`checkout_expires_at`、`expires_at`、`stock_reserved`、`merchant_order_no`（唯一）、`provider_trade_no`、`provider_status`、`notify_raw`、`paid_at`/`credited_at`/`closed_at`/`last_queried_at`/`last_error`、时间戳。索引：唯一 `idx_payment_user_idempotency (user_id, idempotency_key)`、唯一 `merchant_order_no`、**部分唯一 `ux_payment_provider_trade_no (provider_trade_no) WHERE provider_trade_no <> ''`**（非空渠道流水号不可重复，空字符串允许多笔订单共存）及常用单列查询索引；履约在锁内复验流水唯一性并由该物理约束覆盖并发入账，空流水号不参与唯一约束。`payment_notifications`：通知收件箱（验签结果、幂等键、处理状态）；`payment_anomalies`：支付异常一等模型（`id`、`provider_id`、`config_id`、`order_id`、`kind`：`closed_order_paid`、`provider_trade_no`、`amount_fen`、`currency`、`status`：`open`/`resolved`/`ignored`、`resolution`：`manual_refund`/`waived`/`other`、`resolution_note`、`external_refund_no`、`resolved_by`、`resolved_at`、时间戳；唯一 `(order_id, kind)`，`provider_id`/`status`/`created_at` 索引）；`payment_reconciliation_runs` / `payment_reconciliation_items`：对账批次与明细。
- `credit_accounts` / `credit_ledger_entries`：算力账户与流水（保留团队账户 Kind、`TeamID`/`MembershipID`/`TransferID` 等扩展列）；`billing_orders`：任务预占/结算/退款/待核对订单，含 `request_hash` 与唯一索引 `ux_billing_user_idempotency (user_id, idempotency_key)`，状态 `reserved/running/settled/refunded/uncertain`；`topup_products`（库存商品以原子预留扣减 `stock_remaining`，不再按已支付订单重算）、`redeem_batches`、`redeem_codes`、`membership_periods`。
- `teams` / `team_memberships` / `credit_transfers`：团队 wallet 扩展骨架，仅 `internal/modules/billing/team` 单测覆盖，不挂路由/前端入口；未来启用需接入团队路由、权限与 `OwnerKey` 解析。
- `model_channels`：渠道连接（名称、`api_format`、`base_url`、密钥加密存储、`media_transport_json` 渠道参考素材发送方式、桥接 `bridge_id`、启停）；`channel_models`：模型行（`protocol` 存注册表 providerId、`protocol_release`、`capability_config`、价档、`catalog_model_key` 等），真相源；`channel_model_price_tiers`（渠道价档表）；`logical_models` / `logical_model_revisions` / `logical_model_routes` / `logical_model_price_skus`：前台逻辑模型；`model_capability_templates`、`channel_protocol_selections`、`channel_catalog_snapshots`。
- `creative_workflows`：公开/个人创作工作流模板（JSON 定义与归属）；`prompts` / `prompt_categories`：提示词库；`tools` / `tool_favorites`：工具箱条目与收藏；`plugin_platform_states` / `user_plugin_states`：插件平台/用户状态；`admin_audit_events`：管理端审计事件。

## 5. 开发环境重置流程

本项目不提供旧数据迁移/兼容读取；修改 schema 或升级代码后按以下五步重建：

1. 停止后端与相关测试进程（以及 Docker Compose 的 app/migrate 容器）。
2. 重置数据库：
   - SQLite：删除 `DATA_DIR` 下的数据库与 WAL/SHM（如 `data/infinite-canvas.db`、`data/infinite-canvas.db-wal`、`data/infinite-canvas.db-shm`）。
   - PostgreSQL：执行 `DROP DATABASE infinite_canvas; CREATE DATABASE infinite_canvas;`（需要先断开连接）或重建专用测试库；不要尝试在旧库上继续跑迁移。
3. 清空浏览器站点数据：DevTools → Application → Clear site data（勾选 IndexedDB、Local Storage、Session Storage、Cookies、Cache Storage）；旧 localStorage/token/画布缓存全部丢弃，可通过控制台执行 `localStorage.clear(); indexedDB.databases?.()` 后手动删除站点数据库并强制刷新。
4. 重新执行迁移：`go run ./cmd/migrate up`（非 Docker 发布包内为 `./migrate.sh up`，Compose 为 `docker compose run --rm migrate up`），确认 `status` 显示 `current=1 latest=1`。
5. 启动服务并重新登录，验证 Cookie 会话（`mfncanvas_access` / `mfncanvas_refresh`）、`/api/auth/me`、画布/上传/生成/管理端回归。

## 6. CI 与验证

- `.github/workflows/ci.yml` 的 `backend` job 在 SQLite 上验证 `up → status → down（显式 --allow-destructive）→ status → up`、`go test -count=1 ./...` 与 `go test -race` 关键并发包。
- `postgres-migration` job 在 PostgreSQL 16 service 上验证 `up → status → down → status → up`，设置 `TEST_DATABASE_DSN` 后运行 `go test ./internal/platform/database/...` 与关键数据库/并发测试（含 storage PostgreSQL 幂等、billing 事务与物理 schema 断言）。
- `docker-smoke` job 在构建镜像后通过容器内 `/app/migrate` 对 SQLite 执行迁移并验证 `/readyz`、不带 token 的 `/metrics` 401、带 `METRICS_TOKEN` 的 `/metrics` 200 以及默认容器端口 3000。
- 模块仓储测试使用 `database.OpenTestDB(t)`（临时 SQLite + 全量迁移），禁止手写建表；PostgreSQL 专用测试读取 `TEST_DATABASE_DSN`，未设置时跳过（含物理 schema 与支付渠道流水部分唯一索引并发测试）。
