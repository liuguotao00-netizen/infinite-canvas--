---
title: 数据库说明
description: PostgreSQL 专一支持 + Dialect 方言扩展口、Goose 原生 00001_init.sql 基线、SHA-256 指纹预检、17 模块 model/dto 113 张业务表归属与重置流程
---

# 数据库说明

本文档描述后端当前目标 schema、版本化迁移流程、迁移锁与 17 模块 113 张业务表归属（另含 1 张元数据表 `schema_meta`）。后端通过 GORM 访问数据库，但**生产建表只允许版本化迁移**，启动路径不执行 `AutoMigrate`。

## 1. 数据库支持范围

- 专一支持 **PostgreSQL**（`STORAGE_DRIVER=postgres`，默认 `postgres`），使用 `pgx/v5` 驱动，已彻底移除 SQLite（`github.com/libtnb/sqlite`）与 MySQL 分支；传入 `sqlite`、`mysql` 或 `postgresql` 等未注册驱动名直接报错拒绝。
- 底层 `internal/platform/database/dialect.go` 保留极薄 `Dialect` 接口与方言注册表（收口 `EnsureDatabase`、`OpenDialector`、`AdvisoryXactLock`/`AdvisoryXactLockKey`、`SkipLockedClause`、`OctetLengthExpr`、`GooseSessionLocker`、`MigrationFS`），当前仅注册唯一实现 `postgres`；未来扩展其他关系型数据库时只需新增实现，业务模块零改动。
- 短字符串字段使用显式 `character varying(N)`（GORM `size:N`）；标识/引用列统一使用 `64` / `80` 字符以容纳 `prefix-<uuid>` 前缀 ID（如 `user-<uuid>`、`session-<uuid>`）；时间戳使用 `timestamp with time zone`（`TIMESTAMPTZ`）；正文、JSON、URL 使用 `text`。
- 连接使用完整 `DATABASE_DSN`（Docker Compose 内网使用服务名 `postgres:5432`）；上传分片、临时文件与插件运行时目录由 `DATA_DIR` 派生。连接池与会话超时由 `DB_MAX_OPEN_CONNS`（默认 `50`）、`DB_MAX_IDLE_CONNS`（默认 `20`）、`DB_CONN_MAX_LIFETIME`（默认 `30m`）、`DB_CONN_MAX_IDLE_TIME`（默认 `10m`）、`DB_STATEMENT_TIMEOUT_MS`（默认 `15000`）、`DB_LOCK_TIMEOUT_MS`（默认 `5000`）与 `DB_IDLE_IN_TX_TIMEOUT_MS`（默认 `30000`）显式约束，并接入结构化脱敏 GORM 慢查询 slog 日志（200ms 阈值，只打 SQL 模板与耗时，绝不打印参数或密钥）。全部业务仓储强制经 `Store.DB(ctx)` 透传 `WithContext(ctx)`（由 `TestRepositoryRequiresContext` 守卫）。
- **无数据库外键约束**：`00001_init.sql` 与全部运行时 `model/` 均无外键/GORM 关系声明（`TestMigrationDisablesForeignKeyConstraints` 强校验）；`user_id`、`task_id`、`billing_order_id`、`owner_key` 等均为逻辑引用，由模块事务与业务方法维护一致性。

## 2. 版本化迁移

工具链：`github.com/pressly/goose/v3`（Goose 原生 SQL 迁移），版本表为 `goose_db_version`，基线指纹表为 `schema_meta`。

### 命令入口

统一入口为 `cmd/migrate`（二进制名 `mfncanvas-migrate`）：

```bash
go run ./cmd/migrate up                              # 升级到最新版本并写入 schema_meta.baseline_sha256
go run ./cmd/migrate status                          # 查看 current/latest 与每个版本状态
go run ./cmd/migrate down                            # 回滚最近 1 个版本（首版需 --allow-destructive）
go run ./cmd/migrate down -target=0 --allow-destructive  # 清空全部表（破坏性，需显式确认）
go run ./cmd/migrate up -target=1                    # 仅迁移到指定版本
go run ./cmd/migrate down -target=1                  # 回滚到指定版本（不含目标版本）
```

- 命令读取与主服务相同的 `STORAGE_DRIVER` / `DATABASE_DSN` / `DATA_DIR` 配置；严格校验命令、`-target` 与多余参数（`up -target` 必须 ≥1，负数与未知命令直接报错）。
- **破坏性回滚保护**：首版 `down`（会删除全部表）与 `down -target=0` 默认报错拒绝执行，必须显式传入 `--allow-destructive` 或设置 `MIGRATE_ALLOW_DESTRUCTIVE=1`。
- 迁移集合只在 `internal/platform/database/migrations/migrations.go` 的 `FSForDialect` 通过 `//go:embed postgres/*.sql` 加载，业务包禁止使用 goose 全局 `init` 副作用。
- `migrations.LatestVersion()` 返回当前最新版本号；bootstrap 启动时只读校验数据库版本与基线 SQL 指纹，`current != latest` 或 `baseline_sha256` 不匹配均拒绝启动并提示执行迁移/重建空库。

### 迁移并发锁与周期 Worker 咨询锁

- **PostgreSQL 迁移锁与 `statement_timeout = 0`**：使用 goose 官方 session 级 advisory lock（`lock.NewPostgresSessionLocker()` + `goose.WithSessionLocker`），并由 `statementTimeoutSessionLocker` 包装：获取迁移锁前自动执行 `SET statement_timeout = 0`（避免大表 DDL/建索引继承运行期 15s 会话超时），解锁归还连接池前自动 `RESET statement_timeout` 恢复连接启动超时。多实例/迁移服务并发执行 `up` 时由数据库会话锁串行化，锁随迁移连接释放。
- **周期 Worker 独占连接咨询锁互斥**：多实例部署下，10 个周期后台 Worker（`channel-monitor`、`billing-reconcile`、`task-content-cleanup`、`api-log-cleanup`、`client-diagnostic-cleanup`、`payment`、`resource-deletion`、`storage-capacity`、`upload-cleanup`、`workflow-prepared-recovery`）统一经 `database.TryWithAdvisoryLock` 在独立独占数据库连接（`*sql.Conn`）上使用 `pg_try_advisory_lock`（锁键按 `schema + lockName` 的 FNV-1a 64-bit 派生）互斥执行，退出前通过 `context.WithoutCancel + 5s` 超时执行 `pg_advisory_unlock` 防锁泄漏，避免多实例重复扫描与写放大。
- `database.EnsureUpToDate` 的启动只读预检与 `Up`/`UpTo`/`Down`/`DownTo` 共用同一指纹校验入口；迁移体在 goose 事务内执行，失败整体回滚。

### 版本历史与 `00001_init.sql` 基线约定

| 版本 | 文件 | 说明 |
| --- | --- | --- |
| 1 | `internal/platform/database/migrations/postgres/00001_init.sql` | **最终完整 PostgreSQL schema 单一来源**（114 张业务表 + 1 张 `schema_meta`，403 个索引，含 12 个部分索引 / 7 个部分唯一索引）；与 17 模块 `model/` 通过真实 PG 物理测试双向对齐 |

- **未发布前可直接修改 `00001_init.sql` 基线**：项目尚未上线，不保留旧数据兼容/回填/双读；任何 schema 变更直接同步对应模块的 `model/` 结构体与 `migrations/postgres/00001_init.sql`（不追加 `00002+` 修旧数据迁移，也不保留历史列兼容；已彻底删除旧 GORM `00001_init.go`、`initschema/` 64 文件与手写列/索引预检）。
- **发布后只能追加版本**：一旦正式发布/冻结基线，`00001_init.sql` 不可再修改，后续结构变更必须新增 `00002_*.sql`、`00003_*.sql` 等版本，且迁移版本必须保持单向、可回滚。
- 当前 `LatestVersion() == 1`；新环境或重置环境直接从 PostgreSQL 空库执行 `go run ./cmd/migrate up` 建立完整基线（开发阶段只有完整的 `00001_init.sql`）。
- **基线 SHA-256 指纹只读预检（`internal/platform/database/migrate.go` 的 `preflightFingerprint`）**：在 goose 查询版本或运行 `up/down/status` 前只读校验，不匹配时返回 `ErrMigrationPending` 且绝不修改原库，提示“保留原库并在新空库重建”：
  - 未初始化库（无 `goose_db_version`）必须是纯空 schema，存在任何未版本化业务表立即拒绝；
  - 已初始化库必须满足 `current == migrations.LatestVersion()`，且 `schema_meta(key='baseline_sha256')` 与嵌入 `00001_init.sql` 的 SHA-256 指纹完全一致；
  - 凡旧同号 v1、缺 `schema_meta`、手工改表或基线 SQL 已更新的旧库均只读拒绝并完整保留原库业务数据。
- **物理 schema 自动防漂移（`internal/archtest`）**：
  - `schema_ownership_test.go`（`TestTableOwnershipExplicitAndUnique`、`TestMigrationDisablesForeignKeyConstraints`）汇总 17 模块 `model.Models()` + `billing/team` + `platform/audit` 共 **114 张业务表**（另含 1 张元数据表 `schema_meta`），与 `00001_init.sql` 的 `CREATE TABLE` 双向精确对齐并断言零外键。
  - `schema_physical_test.go`（`TestPhysicalSchemaPostgres`）在真实 PostgreSQL 隔离 schema 上执行 `00001_init.sql` 后，读取 `pg_attribute`/`format_type`、`pg_index`、`pg_constraint`、`pg_get_expr` 逐表自动核对全部 **114 张业务表** 的列、数据类型族、NotNull、复合主键（如 `canvas_edit_leases(owner_key, canvas_id, node_id)`、`canvas_media_version_counters(owner_key, canvas_id, node_id)`）、全部 **403 个索引**与 **12 个部分索引（含 7 个部分唯一索引）** 的 `WHERE` 谓词：
    - `idx_users_phone_unique ON users (phone) WHERE (phone <> ''::text)`（部分唯一）
    - `idx_billing_orders_settled_perf ON billing_orders (settled_at, channel_id, model_key) WHERE (status = 'settled'::text)`（性能聚合部分索引）
    - `idx_channel_model_key_active ON channel_models (channel_id, model_key) WHERE (deleted_at IS NULL)`（部分唯一）
    - `idx_channel_model_price_tier_active ON channel_model_price_tiers (channel_model_id, selector_key) WHERE (deleted_at IS NULL)`（部分唯一）
    - `idx_logical_models_code ON logical_models (code) WHERE (archived_at IS NULL)`（部分唯一）
    - `ux_payment_provider_trade_no ON payment_orders (provider_trade_no) WHERE (provider_trade_no <> '')`（部分唯一）
    - `idx_payment_reconciliation_running_unique ON payment_reconciliation_runs (provider_id, bill_date) WHERE (status = 'running')`（部分唯一）
    - `idx_tasks_claim ON tasks (status, lease_expires_at, created_at) WHERE (status IN ('queued', 'running'))`
    - `idx_tasks_next_poll_at ON tasks (next_poll_at) WHERE (next_poll_at IS NOT NULL)`
    - `ux_agent_memory_candidates_pending_fp ON agent_memory_candidates (user_id, canvas_id, fingerprint) WHERE (status = 'pending')`（部分唯一）
    - `idx_knowledge_entries_domain ON knowledge_entries (scope, knowledge_domain) WHERE (knowledge_domain <> '')`
    - `idx_knowledge_entries_valid_until ON knowledge_entries (valid_until) WHERE (valid_until IS NOT NULL)`
  - `database.OpenTestDB(t)` 统一连接 `TEST_DATABASE_DSN` 指向的真实 PostgreSQL 实例（支持 Unix Domain Socket 与 TCP），每次测试创建唯一隔离 schema（`test_<short_uuid>`）、执行 `BaselineUpSQL("postgres")` 并在 `t.Cleanup` 自动 `DROP SCHEMA CASCADE`。

### 00001 最终 schema 关键约定

- 画布域四张表 `canvas_projects`、`canvas_edit_leases`、`canvas_mutation_receipts`、`canvas_shares` 统一使用归属列 **`owner_key`**（不再有 `user_id`）；`canvas_projects` 已移除软删列 `deleted_at`（立即物理硬删），复合索引为 `idx_canvas_projects_owner_updated (owner_key, updated_at)`、`idx_canvas_projects_owner_title (owner_key, title)`、`idx_canvas_projects_owner_nodes (owner_key, node_count)`。团队归属未来只通过 `internal/shared/workspace.OwnerKey` 扩展，不新增画布团队列。
- `users` 表新增 `display_name`（`varchar(64) DEFAULT '' NOT NULL`，允许重名，用于用户自助修改展示昵称而不改登录 `username`）；已删除旧自定义渠道权限列（本地/自定义渠道已下线），`users` 也不持久化 `credits`（由 `credit_accounts` 投影）。
- `tasks` 在既有任务字段之外包含：`workflow_plan_json`（工作流 Prepare 阶段不可变执行计划）、`settlement_evidence_json`（终态计费证据快照）、`idempotency_key`（非空，账号内操作键）、`request_hash`（非空，内容指纹）、`client_task_id`（仅前端占位映射）、`execution_kind`（非空，服务端指定 `standard`/`workflow`/`agent_draft`）、`user_hidden_at`（用户从历史移除，不用 GORM 软删）、`content_expires_at`/`content_purged_at`（正文期限与清理标记）、`provider_submit_key`/`provider_dispatch_state`（上游稳定提交键与发送阶段 `pending/sending/accepted/unknown`）、`execution_diagnostic_json`、`cancellation_source`/`cancellation_actor_id`/`cancellation_requested_at`、`route_run`、`storage_bytes`（写入前在 Go 侧一次性计算，恢复 PG HOT Update）等（已彻底移除旧 `route_switch_*` 暂停态列）。任务级唯一约束与索引：`ux_tasks_user_idempotency (user_id, idempotency_key)`（唯一）、`idx_tasks_user_created (user_id, created_at)`、`idx_tasks_user_project_created (user_id, project_id, created_at)`、`idx_tasks_user_status_created (user_id, status, created_at)`、`idx_tasks_user_visible (user_id, user_hidden_at, created_at)`、`idx_tasks_user_client (user_id, client_task_id)`、`idx_tasks_user_drafts (user_id, execution_kind, completed_at)`、`idx_tasks_execution_claim (execution_kind, status)`、`idx_tasks_content_expiry (content_expires_at, created_at)`、`idx_tasks_status_created (status, created_at)`、部分索引 `idx_tasks_claim (status, lease_expires_at, created_at) WHERE status IN ('queued','running')`、部分索引 `idx_tasks_next_poll_at (next_poll_at) WHERE next_poll_at IS NOT NULL`、`idx_tasks_provider_cancel (provider_cancel_status, status, provider_cancel_next_check_at)`、`idx_tasks_created_epoch`、`idx_tasks_user_storage (user_id, storage_bytes)`、`idx_tasks_agent_turn_id` 等（已移除被复合索引左前缀覆盖的 `idx_tasks_user_id`/`idx_tasks_status` 以及低选择度 `idx_tasks_type`/`idx_tasks_source`/`idx_tasks_provider_cancel_status`）。
- `billing_orders` 包含 `request_hash`（请求指纹）、`agent_turn_id`（画布 Agent 单轮预算累计键）、`amount_microcredits`（报价预计金额/消费上限来源）、`reserved_amount_microcredits`（实际冻结，可含视频 Token 10% 缓冲）、`authorized_hold_limit_microcredits`（授权冻结上限）、`charge_limit_set` 与正数 `charge_limit_microcredits`（可设最终实扣上限）、`uncapped_amount_microcredits`（超限前未截断金额，如 Token 实际费用）、`actual_amount_microcredits`（结算实收）、`price_policy`（`unified`/`channel`）与独立成本快照 `cost_*`（供应商成本）；唯一索引 `ux_billing_user_idempotency (user_id, idempotency_key)`；同一用户同幂等键仅允许一单，跨用户互不复用；状态 `reserved/running/settled/refunded/uncertain`，人工核对补充的 `resolution_note`/`resolved_by` 等字段随单持久化。
- `payment_orders` 包含支付订单金额/商品/库存预留/状态/插件快照与履约字段；关键唯一约束：`idx_payment_user_idempotency (user_id, idempotency_key)`（唯一）、`merchant_order_no` 唯一、**`ux_payment_provider_trade_no (provider_trade_no) WHERE provider_trade_no <> ''` 部分唯一索引**（同一非空渠道流水号最多被一个订单占用入账，空流水号允许多笔未支付订单共存）。`payment_anomalies` 为支付异常一等表（如关单后收到真实支付 `closed_order_paid`、已付款会员目标用户组被删 `membership_group_missing`），唯一约束 `idx_payment_anomaly_order_kind (order_id, kind)`。
- `upload_reservations` 包含 `reserved_bytes`、`status`（`active`/`consumed`/`released`）、`expires_at`、`consumed_at`、`resource_id` 等配额预留字段，并新增 **4 列 S3 Multipart 无状态分片状态列**（`storage_location_id`、`object_key`、`multipart_upload_id`、`parts_json`），云存储分片上传跨实例全无状态；建立 `user_id`/`status`/`expires_at` 索引。
- `api_call_logs` 的 `request_id`、`trace_id` 为非空列并建索引；**17 个业务模块严格拆清 `model/` 与 `dto/`**：带 `gorm:` tag 的持久化实体统一归属 `internal/modules/<module>/model/`（实现 `model.Models() []any`，由 `TestNoCrossModuleModelImport` 禁止跨模块导入），纯对外/跨模块契约归属 `internal/modules/<module>/dto/`（由 `TestNoGormTagInDTO` 禁止含 `gorm:` tag）。
- `resources` 不含 `public_url` 列，对象访问只按 `storage_setting_id` 指向的 `storage_locations` 快照解析。
- `storage_locations` 仅保留 9 列：`id, scope, owner_id, provider, location_digest, value_json, active, created_at, updated_at`；凭据密文写入 `value_json`（`enc:v1:`）。不建 `storage_provider_tests` 表，连接测试使用无状态 HMAC `testTicket`。
- 补偿/队列表：`resource_deletion_jobs`（删除 outbox，软删后异步清理对象）、`resource_offload_jobs`（离线上传/落本地补偿队列，新增 `origin_instance_id` 列及复合热索引 `idx_resource_offload_jobs_origin (status, origin_instance_id, next_attempt_at)` 供多实例按来源实例精准领取本地待补传文件）与 `upload_reservations`（上传/生成结果配额预留、S3 Multipart 状态与过期索引）。
- 多实例插件权威存储表：新增 `plugin_registry_entries`（主键 `id`，存 `source`/`file_name`/`package_sha256`/`manifest_json`/`history_json`/`withdrawn`/`revision`/`installed_at`/`updated_at`）与 `plugin_package_blobs`（主键 `sha256`，存不可变内容寻址包体 `data bytea`/`size_bytes`/`created_at`），配合本地不可变 `unpacked/<sha256>/` 目录与 Redis 广播实现全集群插件热同步。
- 不建/已删除表：**已移除无消费方的 `task_logs`、`tools`、`tool_favorites`**、空壳表 `logical_model_price_skus` 与 **3 张图像拆层执行计划表**（`generation_execution_plans`、`generation_execution_steps`、`generation_execution_attempts`，图像拆层已简化为一击直达）；明确保留 `billing/team` 团队钱包骨架及 `teams`/`team_memberships`/`credit_transfers` 3 张表作为未来扩展项；同时不包含历史废弃的 `storage_objects`（媒体真相源为 `resources`）、`accounted_storage` 回填标记、旧 `ai_call_logs`、`storage_provider_tests`、`video_tasks`/`canvas_image_tasks`/`canvas_audio_tasks` 等旧分表。

### agent_runs / agent_run_events / agent_pi_sessions / agent_tool_calls

- `agent_runs`：API/创作 Agent 持久化 Run（`id`、`user_id`、`project_id`、`conversation_id`、`status=queued/running/waiting_input/waiting_approval/waiting_media/completed/failed/cancelled`（`waiting_input` 等待表单、`waiting_approval` 等待审批、`waiting_media` 等待单张或批量异步媒体完成，均释放进程与租约；回答/审批/终态到达后原 Run 重新排队恢复）、`idempotency_key`、`request_hash`、`model_selection_json`、`thinking_level`、`agent_turn_id`、`max_credits/max_steps/max_generation_tasks/max_video_seconds`（`max_credits` 必填 >0，其余三项 `0 = 不限`，其中 `max_steps=0` 受防死循环安全硬上限 9999 保护）、预算元数据 `budget_version/budget_permission_version/budget_expires_at`、`state_json`、`revision`、`active_task_id`、`waiting_call_id`/`resume_waiting_call_id`/`resume_epoch`、`error_code/error`、租约字段 `lease_owner/lease_epoch/lease_expires_at/heartbeat_at/owner_started_at`、时间戳）。唯一约束 `ux_agent_runs_user_idempotency (user_id, idempotency_key)`；所有状态/事件写入必须在 `lease_owner + lease_epoch` 与 `revision` CAS fence 事务内完成。
- `agent_turn_budgets`：外部执行服务端签发的轮次预算记录（主键 `scope_key` 按 `external:<user>:<project>:<conversation>` 作用域唯一、`user_id/project_id/conversation_id/runtime/execution_id/run_id/agent_turn_id`、`permission_version`、单调 `version`、`source`、`max_credits_microcredits/max_generation_tasks/max_video_seconds`、`expires_at` 与时间戳）；各维度初始正上限只来自用户通过 `PUT /api/v1/agent/permission` 确认的 `agent_session_permissions` 对应列（积分 `max_credits_microcredits`、任务数 `max_generation_tasks`、视频秒数 `max_video_seconds`，0 表示该维度未确认），未确认维度不登记外部自报正数且需人工审批；绑定执行身份、权限版本与有效期，外部提案只能收紧，预算/权限/执行身份变化需重新确认并使旧授权失效。
- `agent_session_permissions`：按 `(user_id, project_id, conversation_id)` 唯一的会话权限记录（`mode`、单调 `version`、用户显式确认的 `max_credits_microcredits`/`max_generation_tasks`/`max_video_seconds`，均默认 0 表示未确认）；权限模式/预算变更在权限版本 CAS 事务内生效，任一预算维度变化时同一事务同步该会话已存在的 `agent_turn_budgets` 对应上限与权限版本。
- `agent_run_events`：append-only 检查点事件日志，联合主键 `(run_id, sequence)`；仅持久化检查点事件（`run_status`/`message_start`/`message_end`/`tool_*`/`waiting_call`/`model_retry`/`run_completed|failed|cancelled` 等），作为 Run 状态投影、SSE 游标重放与审计的唯一事件来源（热路径流式 token 走纯内存/Redis PubSub 直推 `event: agent_delta`，不写本表、不推进 `cursor`）；终态 Run 按保留策略清理。
- `agent_pi_sessions`：Pi Agent Session JSONL 快照（`conversation_id`、`run_id`、`revision`、`session_jsonl`、时间戳，唯一 `(run_id, revision)`），是模型对话上下文恢复的唯一权威；新 Run 按 `conversation_id` 取最近快照续跑。
- `agent_tool_calls`：Bridge `/tool` 幂等记录（`run_id`、`call_id`、`tool_name`、`arguments_json`、`result_json`、`status`、`lease_epoch`），唯一 `(run_id, call_id)`；相同 callId 直接 replay，不重复执行画布/媒体写操作。
- `agent_waiting_calls`：等待表单、审批与异步媒体/批量媒体调用的统一持久记录（`kind=form|approval|media|media_batch`、`runtime=api|codex`、`run_id`、`call_id`、`tool_name`、`form_id/form_version`、`task_id`、`batch_id`、`status=waiting/ready/resuming/resumed/cancelled/expired`、`arguments_json`、`resume_json`、`resume_epoch`、`expires_at` 等），唯一 `(run_id, call_id)` 与 `form_id`；画布与媒体审批等待（`kind=approval`，Run 进入 `waiting_approval`）、表单提问等待（`kind=form`，Run 进入 `waiting_input`）及异步单张/批量媒体等待（`kind=media|media_batch`，Run 进入 `waiting_media`）共用此表。
- `agent_media_batches`：批量并发媒体生成任务的独立持久化表（`id`、`user_id`、`project_id`、`conversation_id`、`run_id`、`call_id`、`approval_id`、`mode`、`model_name`、`phase=approval|canary|canary_done|running|done`、`concurrency`、`canary`、`max_retries`、`cap_microcredits`、`total_items`、`items_json`、`revision`、`lease_owner`、`lease_expires_at`），以分布式调度租约保障多实例单赢家推进，支撑单卡审批重报价、三金额口径冻结、一等内部 `submitting` 先占后提、并发槽流控、试跑抽查、免二次审批重试与进程重启幂等对账续跑。
- `agent_project_checkpoints`：确定性项目事实检查点（按 `user_id/project_id/conversation_id` 主键，`version`、`hash`、`payload_json`、`updated_at`），由当前画布 revision/对象版本、审批确认、待办步骤、未答表单、任务 ID 与等待调用确定归约；与 `agent_memory_*`、`agent_pi_sessions` 及实时事实分开，摘要不代表批准，恢复时重查真实版本。
- 本模块持久化表实体归属 `internal/modules/agent/model`（纯契约归 `agent/dto`），运行时只有 `application` 事务内通过 `repository` 访问。
- `agent_conversation_deletions`：瘦身后的会话永久不可复用墓碑表（`id`、`user_id`、`project_id`、`conversation_id`、`state=deleting|deleted`、`created_at`、`updated_at`；已硬切删除旧列 `session_version`/`scope_fingerprint` 与 `superseded` 状态；唯一墓碑索引 **`ux_agent_conversation_deletions_scope (user_id, project_id, conversation_id)`**）。删除会话先在事务内校验无未决支付（存在则 409 `agent_payment_unresolved` 且不落墓碑、不取消 Run）再写入 `deleting` 墓碑，取消活跃 Run 并等待退出后物理清理会话数据并将墓碑置为 `deleted` 永久保留；任何写入路径（`CreateRun`/`SaveProjectCheckpoint`/`SetPermission` 等）遇已存在墓碑的 `conversation_id` 一律返回 409 `conflict` 拒绝复用，彻底根治同 ID 复用清库竞态；不随会话数据清理而删除。
- `agent_canvas_memory_settings` / `agent_memory_candidates`：按画布记忆治理三开关配置（主键 `(user_id, canvas_id)`）与对话后待决记忆候选表（`id`、`user_id`、`canvas_id`、`conversation_id`、`run_id`、`scope=canvas|global`、`section`、`text`、`fingerprint`、`reason`、`status=pending|accepted|dismissed`、`created_at`/`decided_at`）；建立复合查询索引 `idx_agent_memory_candidates_owner_canvas_status (user_id, canvas_id, status, created_at)` 与**部分唯一索引 `ux_agent_memory_candidates_pending_fp (user_id, canvas_id, fingerprint) WHERE (status = 'pending')`**，保证同画布待决候选按指纹幂等去重；删除画布与注销账号级联清理。

## 3. 表与模型归属

每张业务表只允许有一个归属模块（`goose_db_version` 与 `schema_meta` 为迁移系统/元数据表，不计入业务表）。17 个业务模块的 `model/` 实体（`TableName()` / `model.Models()`）、`billing/team`（明确保留 `teams`/`team_memberships`/`credit_transfers` 3 张团队扩展骨架表）、`platform/audit`、`internal/archtest/schema_ownership_test.go`（共 **114 张运行时业务表 + 1 张 `schema_meta`**）与 `internal/platform/database/migrations/postgres/00001_init.sql` 必须与下表 100% 双向一致；新增表必须先确定唯一归属并同步本文档与 schema 门禁测试。

| 归属（`model/` 路径） | 表数 | 表 |
| --- | ---: | --- |
| `settings` | 2 | `settings`、`banner_announcements` |
| `knowledge` | 2 | `knowledge_sources`、`knowledge_entries` |
| `poselibrary` | 2 | `pose_library_sources`、`pose_library_items` |
| `logs` | 2 | `api_call_logs`（替代旧 `ai_call_logs`）、`client_diagnostic_reports` |
| `users` | 12 | `users`、`user_configs`、`user_voices`、`character_cards`、`product_cards`、`user_groups`、`user_group_channels`、`assets`、`asset_folders`、`official_assets`、`agent_skills`、`agent_skill_files` |
| `auth` | 4 | `user_sessions`、`login_logs`、`risk_events`、`sms_send_records` |
| `storage` | 10 | `resources`、`resource_references`、`storage_locations`、`storage_settings`、`upload_reservations`、`resource_deletion_jobs`、`resource_offload_jobs`、`user_storage_grants`、`user_storage_states`、`user_daily_upload_usages` |
| `billing` + `billing/team` | 7 + 3 | `credit_accounts`、`credit_ledger_entries`、`billing_orders`、`membership_periods`、`topup_products`、`redeem_batches`、`redeem_codes`；团队扩展骨架 `teams`、`team_memberships`、`credit_transfers`（`internal/modules/billing/team` 保留模型/仓储与单测，不挂路由） |
| `payment` | 6 | `payment_provider_configs`、`payment_orders`、`payment_notifications`、`payment_anomalies`、`payment_reconciliation_runs`、`payment_reconciliation_items` |
| `channels` | 11 | `model_channels`、`channel_api_keys`、`channel_models`、`channel_model_price_tiers`、`logical_models`、`logical_model_revisions`、`logical_model_routes`、`model_capability_templates`、`channel_protocol_selections`、`channel_route_policies`、`channel_catalog_snapshots`（仅 `[]string` 模型 ID 快照） |
| `generation` | 6 | `tasks`、`task_text_delta`、`route_attempts`、`video_generation_logs`、`image_generation_logs`、`generation_policies` |
| `canvas` | 7 | `canvas_projects`、`canvas_edit_leases`、`canvas_mutation_receipts`、`canvas_shares`、`canvas_media_versions`、`canvas_media_version_counters`、`canvas_snapshots`（全部使用 `owner_key`） |
| `agent` | 21 | `agent_conversation_work`、`agent_session_permissions`、`agent_action_intents`、`agent_approvals`、`agent_execution_attempts`、`agent_waiting_calls`、`agent_media_batches`、`agent_project_checkpoints`、`agent_turn_budgets`、`agent_runs`、`agent_run_events`、`agent_pi_sessions`、`agent_tool_calls`、`agent_canvas_mutations`、`agent_memory_documents`、`agent_memory_revisions`、`agent_profiles`、`agent_canvas_memory_settings`、`agent_memory_candidates`、`agent_run_contexts`、`agent_conversation_deletions` |
| `workflows` | 3 | `creative_workflows`、`comfy_bridges`、`comfy_bridge_requests` |
| `bridge` | 8 | `bridge_devices`、`bridge_pairing_sessions`、`bridge_capability_snapshots`、`bridge_jobs`、`bridge_job_attempts`、`bridge_control_outboxes`、`bridge_job_events`、`bridge_artifacts` |
| `admin` | 6 | `prompts`、`prompt_categories`、`plugin_platform_states`、`user_plugin_states`、`plugin_registry_entries`、`plugin_package_blobs` |
| `analytics` | 0 | 无表（只读聚合模块，消费其他模块公开 Reader） |
| `platform/audit` | 1 | `admin_audit_events`（仅通过 `platform/audit` 公开方法写入/查询） |

> 表名说明：`task_text_delta` 为**单数**表名（模型 `TaskTextDelta` 显式 `TableName() = "task_text_delta"`，仅保留给普通画布文本节点异步任务 SSE 重放；Agent 思考步已硬切同步流式 LLM Gateway `ExecuteDirectTextStep`，不再写 `tasks` 或 `task_text_delta`）；其索引名沿用 `idx_task_text_deltas_sequence (task_id, sequence)` 与 `idx_task_text_deltas_user_created (user_id, created_at)`。

## 4. 核心表说明

### users / user_configs / user_groups

- `users`：`id`（主键）、`username`（唯一）、`display_name`（展示昵称，`varchar(64) DEFAULT '' NOT NULL`，允许重名且不影响登录 `username`）、`password`（哈希）、`avatar_url`、`role`（`guest`/`user`/`admin`）、`user_group`（基础组 code）、`membership_until`（会员权益链游标）、`wechat_id`、`phone`（规范化存储）、`status`（`active`/`ban`）、`last_login_at`、`password_updated_at`、`extra` JSON、`created_at`/`updated_at`。不再有旧自定义渠道权限列；用户可用算力不落 `users`，统一由 `credit_accounts` 微积分账户投影。
- `user_configs`：`user_id` 主键，`model_config`（用户模型/偏好配置 JSON）、`image_history`（历史同步数据）与时间戳；不支持用户自配 S3/WebDAV，也拒绝旧本地渠道凭据字段。
- `user_voices`：用户个人音色库（`id` 主键，`(user_id, updated_at)` 复合索引），承载收藏渠道音色（`favorite`）、文字描述设计音色（`designed`）、授权参考录音克隆音色（`cloned`）及通用音色档案（`reference`）。
- `character_cards`：用户跨画布角色/模特档案卡库（`id` 主键，`(user_id, updated_at)` 复合索引，`revision` 乐观锁），`definition_json` 持久化多套服装定妆照（最多 12 套）、外貌/体型/一致性锁词及对 `user_voices` 的逻辑音色绑定，所有写/删在同事务内同步维护 `resource_references`（`owner_type="character_card"`）阻断存储回收误删。
- `product_cards`：用户跨画布商品/SKU 事实卡库（`id` 主键，`(user_id, updated_at)` 复合索引，`revision` 乐观锁），`definition_json` 持久化 1–5 张多角度商品实拍与 `cutout` 透明抠图主体槽位、`visualAnchor`、`verifiedSpecs`、`sellingPoints`、`avoidClaims`，写/删同事务同步维护 `resource_references`（`owner_type="product_card"`）。
- `user_groups`：分组定义（倍率 `ratio_basis_points`、徽章等）；`user_group_channels` 为分组可访问渠道关联表。

### user_sessions

- `user_sessions`：登录会话（`id`、`user_id`、`jti`、`refresh_token_hash`、`device_id`/`device_name`/`ip`/`user_agent`、`created_at`/`last_seen_at`/`expires_at`/`revoked_at`）。**轮换宽限字段**：`previous_refresh_hash`（上一代 refresh 哈希，带索引）与 `rotated_at`。轮换与设备信息在同一事务内以 `WHERE id=? AND refresh_token_hash=?` CAS 落库；旧 token 在 `RefreshRotationGrace`（8s）内重放视为多 Tab 并发刷新，返回 409 `refresh_in_progress`（可重试、不吊销会话），窗外重放才判定盗用并吊销。

### assets / asset_folders / official_assets

- `assets`：个人素材库（`id`、`user_id`、`folder_id`、`kind`、`title`、`cover_url`、`category`、`status`、`tags` JSON、`payload` 完整 Asset JSON、时间戳）；回收站是 `status=archived`，不是独立表。生成结果由前端物化写入 `generation_<sha256>` 行，后端只在媒体恢复时补登。素材登记在账号配额锁 + owner 事务锁内按账号 + 规范主资源身份幂等（`resource:<id>`、资源文件地址、去签名/时效 query 的 HTTP(S) 地址与本地媒体键归一化；同任务按任务 + 输出序号区分多输出，输出序号优先取交付回执/输出元数据而非节点 ID 后缀），并发双标签只保留一份素材并返回已有素材 ID；无新增列/索引，候选按账号与主资源令牌保守预筛后逐条精确比较。过期归档清理按 `(updated_at, id)` 稳定游标分页并越过持续被画布引用的素材；引用检查区分主媒体、历史、独立版本和预览，损坏画布文档按 fail-closed 保留素材并返回错误。
- `asset_folders`：一层自定义文件夹（`id`、`user_id`、`name`、`name_key`、`position`）。
- `official_assets`：管理端公开素材库。

### resources / storage_locations / 上传与补偿队列

- `resources`：用户媒体与生成结果的云端真相源（前端键 `resource:{id}`，经 `/api/resources/{id}/file` 读取）。字段：`id`、`user_id`、`kind`、`status`（`pending`/`ready`/`failed`/`deleted`）、`provider`、`endpoint`、`bucket`、`storage_setting_id`、`object_key`、`mime_type`、`size`、`width`/`height`/`duration_ms`/`etag`、播放副本与缩略图字段、`upload_key`（幂等键，`(user_id, upload_key)` 唯一）、`error`、`created_at`、`updated_at`。配额 `usedBytes` 只汇总 `status=ready` 的 `size`（playback 副本不计）。
- `resource_references`：结构化资源反向引用表（归属 `storage` 模块，`resource_id`、`owner_type`、`owner_id`、`user_id`、`created_at`），随日志/任务/素材/工作流写入维护，用于 O(1) 索引化检查资源引用关系，彻底消灭对大表的前导 `%` LIKE 全表扫与深分页 `OFFSET`。
- `storage_locations`：不可变对象存储位置快照与凭据密文；`scope + owner_id + provider + location_digest` 唯一，`value_json` 保存 `enc:v1:` 加密后的 provider 配置。
- `storage_settings`：storage 模块自有的单行平台存储配置表（主键 `id` 固定 `platform`，`value_json` 保存加密后的存储配置，`updated_at`），与 `settings` 聚合解耦；`settings` 表不持久化存储 Provider 配置。
- `upload_reservations`：上传会话与生成结果的配额预留与 S3 Multipart 无状态分片状态（`id`、`user_id`、`size`、`reserved_bytes`、`day`、`kind`（`whole`/`chunk`）、`status`（`active`/`consumed`/`released`）、`expires_at`、`consumed_at`、`resource_id`、`storage_location_id`、`object_key`、`multipart_upload_id`、`parts_json`、`created_at`）。配额准入按 `used + active.reserved_bytes + size <= quota` 在同一事务校验；云存储分片上传全走无状态 S3 Multipart（`multipart_upload_id` 与 `parts_json` 落库支持多实例无粘性完成/中止）；上传完成/生成结果落盘后转 `consumed`，失败或过期清理转 `released` 并清理云端未完成分片或本地分片目录。索引：`user_id`、`status`、`expires_at`。
- `resource_deletion_jobs`：删除 outbox（`id`、`user_id`、`resource_id`、冻结的 `provider/endpoint/bucket/storage_setting_id/object_key`、`status`、`attempts`、`next_attempt_at`、`last_error`、租约字段、时间戳）；资源删除先事务标记 `deleted` 并入队，再由 worker 用独立超时 context 删除对象、失败退避重试。超时未就绪僵尸资源（`pending`/`failed`）按 `(updated_at, id)` 稳定游标多页有界扫描，快速预检被引用项后继续越过；最终引用检查、状态条件认领（仍为 `pending`/`failed`、早于截止时间、无关联活跃上传预留）与删除 outbox 登记在账号配额锁 + owner 事务锁 + 单事务内串行，上传完成、素材新增引用与资源回收共用同一锁顺序；复用同一删除 outbox 在事务外清理本地与云端对象，失败保留任务重试；`resource_id` 为空的任务用于补传 CAS 冲突产生的孤儿对象。
- `resource_offload_jobs`：云存储失败落本地的离线上传补偿队列（`id`、`resource_id` 唯一、`origin_instance_id` 标记落盘来源实例、`target_*` 冻结目标、`status`：`pending/processing/done/failed/cancelled`、`attempts`、`last_error`、本地清理时间等；复合索引 `idx_resource_offload_jobs_origin (status, origin_instance_id, next_attempt_at)` 保障多实例仅认领本机持有本地文件的任务）。补传完成时以 CAS 切换资源；切换失败且目标云端对象未被任何未删除资源采用时登记孤儿删除任务，已被采用的对象不会被删除。
- `user_storage_grants` / `user_storage_states` / `user_daily_upload_usages`：用户存储配额、赠送授权与每日上传量统计。

### tasks / 任务关联表

- `tasks`：图片、视频、音频、文本与内部工作流草稿统一生成任务表；`status` 状态机 `queued → running → succeeded | failed | cancelled`，文本回放专用 `text_replay`。`execution_kind` 为 `standard`/`workflow`/`agent_draft`（非空），决定唯一执行者；`idempotency_key`/`request_hash` 非空并以 `(user_id, idempotency_key)` 唯一防重；`client_task_id` 仅作前端占位映射，服务端任务 ID 前缀为 `task_`/`wf-<capability>-`/`draft_`。主要字段：`id`、`user_id`、`idempotency_key`、`request_hash`、`client_task_id`、`execution_kind`、`user_hidden_at`、`content_expires_at`、`content_purged_at`、`provider_submit_key`、`provider_dispatch_state`、`project_id`、`provider`、`type`、`status`、`stage`、`progress`、`prompt`、`operation`、`agent_turn_id`、`video_seconds`（规范任务输入视频秒数，用于轮次累计生成秒数）、`model`、`logical_model_id`/`logical_model_revision_id`/`route_id`/`channel_model_id`、`protocol_binding_json`、`workflow_plan_json`（工作流不可变执行计划）、`provider_request_id`、`provider_cancel_status/error/attempts/requested_at/cancelled_at/next_check_at`、`route_run`、`input_json`、`result_json`、`text_draft`、`media_recovery_json`、`settlement_evidence_json`（终态计费证据快照：任务类型、模型/渠道、Token 用量、音频实测时长/证据来源、视频秒数、提交结果、`resultPersistenceFailed`/`upstreamSucceeded`/`mediaRecovery` 等）、`execution_diagnostic_json`、`cancellation_source`/`cancellation_actor_id`/`cancellation_requested_at`、`error`、`attempts`、`lease_owner`、`lease_expires_at`、`next_poll_at`、`billing_order_id`、`storage_bytes`、时间戳等。索引：`ux_tasks_user_idempotency (user_id, idempotency_key)`、`idx_tasks_user_created (user_id, created_at)`、`idx_tasks_user_project_created (user_id, project_id, created_at)`、`idx_tasks_user_status_created (user_id, status, created_at)`、`idx_tasks_user_visible (user_id, user_hidden_at, created_at)`、`idx_tasks_user_client (user_id, client_task_id)`、`idx_tasks_user_drafts (user_id, execution_kind, completed_at)`、`idx_tasks_execution_claim (execution_kind, status)`、`idx_tasks_content_expiry (content_expires_at, created_at)`、`idx_tasks_status_created (status, created_at)`、`idx_tasks_claim (status, lease_expires_at, created_at)`、`idx_tasks_provider_cancel (provider_cancel_status, status, provider_cancel_next_check_at)`、`idx_tasks_created_epoch`、`idx_tasks_user_storage (user_id, storage_bytes)` 等。用户可见列表/详情/批量/文本流统一先按 `user_id + user_hidden_at IS NULL + execution_kind <> 'agent_draft'` 过滤再分页；`DELETE /api/v1/tasks/:id` 只写 `user_hidden_at`（重复隐藏幂等），不取消、不退款、不删行；隐藏任务与内部草稿不计入任务数/任务空间/活跃计数/作品历史，内部对账与后台收敛仍可读取；正文清理写 `content_purged_at` 并保留最小防重回执。Agent 思考步与长视频分析视觉步已硬切至 `generation/application.ExecuteDirectTextStep` 同步流式 LLM Gateway（直接落 `billing_orders` 的 `task_id=""` + `scene="agent_direct_text"` 与 `api_call_logs`，不再写入异步 `tasks` 表或 `task_text_delta`）；轮次生成任务数/视频秒数只统计媒体生成任务，不含对话或视频分析模型步。
- `tasks` 派发恢复与锁序（P0-5/P0-6 固化）：`provider_dispatch_state` 在发送前由租约/状态 CAS 写 `sending`，写失败或失租不得请求上游；`sending/accepted/unknown` 无 `provider_request_id` 时统一 worker 不重排重发，按原 `provider_submit_key` 查询协议回执，已受理绑定真实上游 ID 并回查，明确未受理才条件回退 `pending` 换键重试/切线，未知写 `failed + unknown` 证据且账单 Finalize 为 `uncertain`；工作流域（RunningHub 提交、Agent 草稿、Comfy Bridge）共用 `taskstate.IsDefinitiveRejectionStatus` 状态分类（仅非 408/409/425/429 的 4xx 业务拒绝为确认未受理，其余未知；Comfy Bridge 请求以 `comfy_bridge_requests.checkpoint_json` 的 `dispatch` 标记/`state=submitting` 无 `prompt_id` 持久化未知提交，任务同步写 `failed + unknown`）。`MarkTaskSucceeded/MarkTaskFailedWithEvidence/绑定上游 ID/ReleaseTaskForWorkerShutdown` 均校验当前租约 owner 与有效期，worker 关停时已发送任务保持 `running` 等待核对而非 `queued`。联合写入进程内存储配额锁在最外层、数据库事务前获取；事务内顺序为管理员保护/用户行 → 任务准入 → 算力账户 → 审批/执行尝试 → 账号画布锁 → 画布/素材行 → 任务/账单/订单；任务终态与支付履约均先锁用户行/算力账户，再锁任务/账单/支付订单。
- 备用线路同步自动切线与分布式熔断：已彻底移除旧 C 端 15 分钟暂停确认态、`tasks.route_switch_*` 列与 `POST /api/v1/tasks/:id/route-switch` 接口。上游返回 `401/403`（渠道 10m）、`404`（渠道模型 10m）、`429`（渠道 30s 或 `Retry-After` 上限 10m）写入本机缓存 + Redis `canvas:logical-route-health:*` 熔断；选路与路由模拟自动跳过已熔断线路。仅当确认未提交上游时在当前 worker 租约内原地同步切换至下一候选可用线路，事务内严格遵守活跃用户行 → 算力账户 → 任务 → 账单锁序：`unified` 模式锁定用户售价仅更新成本快照与线路绑定；`channel` 模式按原订单创建时间重算（含分时 `TokenPriceRulesJSON`）并在原 `ChargeLimit`/余额内原子补扣或退回预占差额；超限或余额不足直接终止切线并保留原失败退款。
- 任务列表查询支持服务端 `type`/`source`/`status`/`activeOnly`/`projectId` 过滤与分页；`activeOnly=true` 对应 `status IN (queued, running)`。`provider` 为 `runninghub`/`comfyui` 的记录属于工作流任务，统一生成 worker 不领取；工作流任务在计费事务内预建记录与不可变计划（`workflow_plan_json`），上游提交在事务外执行，Submit 只读取计划不重算，超时未提交由恢复 worker 失败并收敛计费。
- 对外统一使用 **`id`** 表示本系统任务主键，上游回执 ID 写在 **`providerRequestId`**；不对外暴露 `task_id` 或 `errorDetail`。关联表中的 `task_id` 列是逻辑引用（无 FK 约束），值对应 `tasks.id`。
- 关联表：`route_attempts`（供应换路尝试快照，唯一 `(task_id, route_run, attempt_number)`）、`task_text_delta`（流式文本增量，`kind` 区分 `text`/`reasoning`，唯一 `(task_id, sequence)`）、`generation_policies`（生成前置内容合规审核与参考图内存压缩单行策略配置，归属 `generation` 模块自治）。
- 任务创建/成功/失败/取消与计费预占、结算、退款/待核对在同一数据库事务内收敛（`FinalizeTaskOutcomeInTx`）；重复终态幂等或冲突，不二次结算；账单终态规则见 [ADR 0007](../adr/0007-task-delivery-billing-reconciliation.md)。

### canvas_media_versions / canvas_media_version_counters / 画布媒体版本

- `canvas_media_versions`：画布域持久化媒体版本与分支（`id`、`owner_key`、`canvas_id`、`node_id`、`version_number`、`parent_version_id`、`source=generate/upload`、`dedup_key`、`media_fingerprint`、`media_json` 完整媒体原件信息、`candidates_json` 版本候选数组（按 `outputIndex` 唯一，每项含媒体原件，不内嵌 data URL，候选资源与素材同时参与归属与资源保留校验）、`generation_json` 生成参数快照、`input_snapshot_json` 消费输入快照、`receipt_json` 执行回执、`created_at`）。**已彻底移除 `pending_reason` 列与 `idx_canvas_versions_pending` 索引**。唯一约束 `ux_canvas_versions_dedup (owner_key, canvas_id, node_id, dedup_key)` 保证同一产物/版本重放不重复登记，不同创作即使输出相同也可用不同去重键保留独立来源；`ux_canvas_versions_node_number` 保证节点内版本号唯一递增。索引 `idx_canvas_versions_owner_canvas_node (owner_key, canvas_id, node_id, created_at)` 支持按画布/节点分页（按版本号倒序）；`idx_canvas_versions_parent` 支持分支查询。
- `canvas_media_version_counters`：节点版本号单调发号器（`owner_key`、`canvas_id`、`node_id` 联合主键，`last_number`）。登记版本时与版本行同事务更新；删除最大值后继续使用下一个编号，保证同节点版本号永不复用。
- 版本生命周期：`CreateCanvasMediaVersion` 强制校验 `canvasID` 合法性并要求父 `canvas_projects`、目标节点与父版本均已存在且归属当前用户（父画布不存在返回 404，节点或父版本不存在直接返回 409 拒写且**绝不落库、不扣配额**，彻底消除 pending 版本行与画布保存热路径扫描；前端先确保画布建库保存，再按父→子拓扑序提交）。同去重键必须内容摘要一致才幂等返回原版本，同键异参返回 409 `idempotency_key_conflict`；客户端版本 ID 重复且归属/内容不一致同样返回 409 `idempotency_key_conflict`。父版本链查环使用 PostgreSQL `WITH RECURSIVE` 一次性查询。删除只删除版本行并且只允许删除非当前、无子分支的版本。
- 画布立即物理硬删与媒体版本回收：画布单删与批量删除已硬切为**立即物理硬删**（无 7 天软删保留）。删除入口 `deleteCanvasProjectsHard` 在配额锁（`WithQuota`）→ 账号锁（`LockCanvasOwnerTx`）→ 画布行锁单事务内原子完成：租约校验、Agent 活动校验与级联清理、提取文档与版本/候选/快照/回执中的资源候选、物理删除 `canvas_media_versions` / `canvas_media_version_counters` / `canvas_projects` 及其反向引用，并调用 `storage.ReleaseUnreferencedResourcesTx` 在同一事务复核其他画布、素材、任务、历史/候选引用后，仅对确实无其他引用的原件立即软删并登记 `resource_deletion_jobs` outbox（共享同一对象身份的其他资源行只释放本次引用，不重复登记对象删除）；任一步失败整体回滚。事务提交后失效账号存储用量缓存使配额释放立即生效，对象字节由删除 worker 在事务外清理。后台 `canvas-project-cleanup` 调度器仅保留用于清理历史遗留软删画布行及定期清理过期归档素材。
- 接口（canvas 模块）：`GET /api/v1/canvas-projects/:id/versions?nodeId=&page=&pageSize=`（分页历史，不限制节点内最近 30 条展示投影）、`POST /api/v1/canvas-projects/:id/versions`（登记版本/分支：强制要求父画布存在、写准入/可写状态、限流幂等、请求体 2 MiB 上限、结构化数据容量与节点版本数量上限、父版本同节点且父链无环、候选数组结构与输出序号唯一、媒体/候选不内嵌 data URL 且引用资源为本人就绪资源/素材归属本人；同去重键同参幂等返回原版本）、`DELETE /api/v1/canvas-projects/:id/versions/:versionId`（禁止删除当前选中版本与仍有子分支的版本；删除并发/不存在返回稳定 404；只删版本记录不删资源文件）。
- 资源保留：画布版本主媒体、候选、生成参数、输入快照与回执，以及画布文档中的主媒体/历史版本/预览引用均参与存储对象引用查询（`ListStorageObjectReferences` 返回「画布项目」「画布版本」引用）；引用查询对 `resource:<id>`、相对/绝对 `/api/resources/<id>/...` URL 与 JSON `resourceId` 等结构做带转义预筛与结构精确校验，LIKE 特殊字符按字面量匹配，键集分页越过假阳性且有界返回，版本/候选/历史中的旧资源不会被存储回收误删；只读分享不暴露版本树。

### video_generation_logs / image_generation_logs

视频创作台与生图工作台的成果历史表（**不是运行态轮询表**）。两表结构一致：`id`（前端记录 ID）、`user_id`、`task_id`、结果标识（`video_id` / `image_id`）、`status`、`payload_json`（完整成果卡片 JSON）、`created_at`、`updated_at`、`deleted_at`（软删除，保留 7 天阻止旧客户端缓存复活）。删除时软删除并清空 `payload_json`。入库列仅读 `payload_json` 内嵌结构，不读旧根级字段。

### canvas_projects / canvas_edit_leases / canvas_mutation_receipts / canvas_shares

- `canvas_projects`：主键 `(owner_key, id)`；`project_data` 保存完整 `CanvasProject` JSON（节点/连线/会话/设置/视口），标量列表列 `title`（`varchar(200)`）、`node_count`（`integer`）、`thumbnail_url`（`text`）随画布保存同步维护（列表与分页查询 `Omit("project_data")` 按标量列过滤排序，告别 `project_data::jsonb` 动态 TOAST 解析），`revision` 云端版本用于乐观并发与增量合并，画布删除为**立即物理硬删**（已彻底移除 `deleted_at` 软删列）。索引 `idx_canvas_projects_owner_updated (owner_key, updated_at)`、`idx_canvas_projects_owner_title (owner_key, title)`、`idx_canvas_projects_owner_nodes (owner_key, node_count)`。
- `canvas_edit_leases`：节点级编辑租约，主键 `(owner_key, canvas_id, node_id)`（节点唯一；`session_id`、`token`、`expires_at`，30 秒 TTL，服务端时间为准）；同节点作者文本共享一份租约，已删除 `field` 维度列/主键。
- `canvas_mutation_receipts`：ops `mutationId` 幂等回执（`id`、`owner_key`、`canvas_id`、`mutation_id`、`payload_digest`、`result_json`、`revision`、`created_at`）。
- `canvas_shares`：公开分享（`id`、`owner_key`、`project_id`、`token_hash` 唯一、`token_cipher` 加密令牌、`enabled`、`expires_at`、时间戳）；`(owner_key, project_id)` 唯一，同一归属同一画布最多一条。
- 写路径统一 `PATCH /api/v1/canvas-projects/:id/operations`：先 TryCreate 回执再 Finalize，升级为**叶子路径字段级并发合并**（不再因 `baseRevision != currentRevision` 一刀切拒写；在行锁下基于 `before/beforeValue` 将操作合并到最新文档，不同节点或同节点不同字段自动合并成功并递增 `revision`，仅同字段基线冲突时返回顶层 `reason=canvas_field_conflict`）。

### settings / banner_announcements

- `settings`：`key` 主键、`value` JSON、`created_at`、`updated_at`；键包含 `public`、`private`、`feature_availability`、`credit_policy`、`billing_auto_refund`、`agent-skills-initialized`、`creative-workflows-official-initialized`。字段语义见 [系统配置数据结构](system-settings.md)。保存分区配置在事务内通过 PostgreSQL `SELECT ... FOR UPDATE` 行锁读取当前值后应用 patch；JSON 解析错误显式返回。
- `banner_announcements`：常驻通知公告（json 富文本标题、正文、启停/排序与时间戳）。

### agent_skills / agent_skill_files

- `agent_skills`：系统预设与用户 Skill 同表，按 `source`（`system`/`user`）与 `owner_user_id` 隔离；`content` 最多 20000 Unicode 字符；停用的系统 Skill 不返回画布。未登录（guest）Skill 只存浏览器 IndexedDB，不入库。
- `agent_skill_files`：系统 Skill 附属目录与文件（`skill_id` + `path` 联合主键、`kind`、`content`、`sort`）；根 `SKILL.md` 仍以 `agent_skills.content` 为唯一来源；写入系统 Skill 时同事务替换附属记录。

### bridge_*（本地桥接模块 8 张表）

- `bridge_devices`：已配对本地设备台账（`id`、`user_id`、`device_instance_id`、`key_thumbprint`、`public_key`、`name`、`platform`、`arch`、`client_version`、`protocol_version`、`status`、`paused`、`description`、`max_concurrency`、`connection_epoch`、`capability_revision`、`grant_revision`、`access_token_hash`/`access_token_expires_at`、`refresh_token_hash`、**`prev_refresh_token_hash`**（`varchar(64) DEFAULT '' NOT NULL`，用于 Refresh Token 轮换宽限与重放检测熔断吊销）、`refresh_token_expires_at`/`refresh_rotated_at`、`last_seen_at`、`revoked_at`/`revoke_reason`、时间戳）；唯一约束 `idx_bridge_device_user_inst (user_id, device_instance_id)`。
- `bridge_pairing_sessions` / `bridge_capability_snapshots`：基于高熵一次性授权令牌（`authorize_token_hash`）与可选纯 IP Loopback 回调（`callback_url`/`callback_state`/`auth_code_hash`）的防钓鱼 OAuth 授权会话，以及设备上报的本地能力快照（专注本机 ComfyUI / 剪映草稿 / FFmpeg 媒体质检 / 本地 RAG / 本地 MCP Host 5 大确定性创作能力与硬件探测，已移除远程 Shell 与 8 位手动配对码）。
- `bridge_jobs` / `bridge_job_attempts` / `bridge_control_outboxes` / `bridge_job_events` / `bridge_artifacts`：两阶段 30s `StartPermit` 作业主表、尝试记录、多副本 Redis 控制消息 outbox、作业事件流与跨机产物中转元数据（产物经 `storage` 落盘并通过 `resource_references` 的 `bridge_artifact` 引用阻断回收误删）。

### comfy_bridges / comfy_bridge_requests

- `comfy_bridges`：ComfyUI Bridge 设备（`id`、`owner_scope`、`owner_id`、`name`、`token_hash` 唯一、`enabled`、`last_seen_at`、`capabilities_json`、时间戳）；只保存 Token SHA-256 摘要。
- `comfy_bridge_requests`：桥接持久化请求队列（`id`、`bridge_id`、归属、`task_id`、`kind`、`status`：`pending/claimed/succeeded/failed`、`payload_json`、`result_json`、`error`、`lease_token`、`lease_expires_at`、`checkpoint_json`、`completed_at`、`cleanup_ready_at`、`expires_at`、时间戳）；普通执行请求一小时硬截止，`inspect_workflow` 三十秒硬截止。

### api_call_logs

上游 AI 调用与计费/生成内容快照的排障明细表，管理端日志中心与运营总览基于该表聚合（`request_id`/`trace_id` 非空索引，`created_at_epoch` 供聚合）。

主要字段：`id`、`user_id`、`channel_id`、`task_id`、`billing_order_id`、`trace_id`、`request_id`、`source`、`capability`、`operation`、`request_kind`、`billable`、`method`、`path`、`api_format`、`model`、`status`、`status_code`、`duration_ms`、`poll_count`、`provider_status`、`input_tokens`、`output_tokens`、`cached_tokens`、`cache_write_tokens`、`usage_available`、`media_count`、`video_seconds`、`provider_request_id`、`route_run`、`estimated_cost_micros`、`cost_available`、`currency`、`error_code`、`error`、`request_body`、`response_body`（脱敏截断）、`generation_content_json`、`started_at`、`created_at`、`storage_bytes`。日志按系统设置保留策略清理，不在写入路径强制滚动删除失败日志。

### payment_* / billing_* / channels 相关

- `payment_provider_configs`：支付渠道配置（凭据加密，记录配置快照对应的插件版本/摘要以判定 `requiresReconfigure`）；`payment_orders`：支付订单，主要字段：`id`、`user_id`、`idempotency_key`、`product_id`/`product_name`/`product_kind`、`product_snapshot_at`、`credits_microcredits`/`storage_bytes`/`storage_duration_days`/`membership_days`/`membership_group`/`membership_starts_at`/`membership_ends_at`、`amount_fen`/`currency`/`charge_amount_fen`/`charge_currency`/`exchange_rate_micros`、`payment_method`、`status`（`created/pending/closing/closed/credited/create_failed`）、`provider_id`/`plugin_id`/`plugin_version`/`config_version`/`provider_config_id`/`provider_config_version`、`checkout_mode`/`checkout_value`/`checkout_expires_at`、`expires_at`（下单固化，刷新不延长）、`stock_reserved`、`merchant_order_no`（唯一）、`provider_trade_no`、`provider_status`、`notify_raw`、`paid_at`/`credited_at`/`closed_at`/`last_queried_at`（UTC RFC3339，查单节流/退避）/`last_error`、时间戳。索引：唯一 `idx_payment_user_idempotency (user_id, idempotency_key)`、唯一 `merchant_order_no`、**部分唯一 `ux_payment_provider_trade_no (provider_trade_no) WHERE provider_trade_no <> ''`**（非空渠道流水号不可重复，空字符串允许多笔订单共存）及常用单列查询索引；履约在锁内复验流水唯一性并由该物理约束覆盖并发入账，空流水号不参与唯一约束。`payment_notifications`：通知收件箱（验签结果、幂等键、处理状态）；`payment_anomalies`：支付异常一等模型（`id`、`provider_id`、`config_id`、`order_id`、`kind`：`closed_order_paid` / `membership_group_missing`、`provider_trade_no`、`amount_fen`、`currency`、`status`：`open`/`resolved`/`ignored`、`resolution`：`manual_refund`/`waived`/`other`、`resolution_note`、`external_refund_no`、`resolved_by`、`resolved_at`、时间戳；唯一 `(order_id, kind)`，`provider_id`/`status`/`created_at` 索引）；`payment_reconciliation_runs` / `payment_reconciliation_items`：对账批次与明细；`payment_reconciliation_items` 持久化 `provider_trade_no`（渠道交易号）、`amount_fen`（金额分）、`currency`（币种）三列以支持管理端对账明细真实展示；`payment_reconciliation_runs` 带**运行态部分唯一索引** `idx_payment_reconciliation_running_unique (provider_id, bill_date) WHERE status = 'running'`（同渠道同账单日同时只允许一个执行中批次，历史批次与明细全部保留；超过 30 分钟的僵死 `running` 批次由新批次接管并标 `failed`）。对账窗口按 `paid_at`（空时回落 `credited_at`）圈单。
- `credit_accounts` / `credit_ledger_entries`：算力账户与流水（保留团队账户 Kind、`TeamID`/`MembershipID`/`TransferID` 等扩展列）；`billing_orders`：任务预占/结算/退款/待核对订单，含 `request_hash` 与唯一索引 `ux_billing_user_idempotency (user_id, idempotency_key)`，状态 `reserved/running/settled/refunded/uncertain`；`price_policy` 记录本单用户售价策略（`unified`/`channel`），`quantity` 为计费用量，`business_quantity` 记录规范业务用量（视频/音频生成秒数、图片/文本请求数），`reference_video_billed` 与 `reference_video_seconds` 记录参考视频是否计入本次计费及规范参考秒数（人工核对/恢复补扣与终态结算共用同一成本口径）；`cost_*` 为独立成本快照（`cost_configured`/`cost_unit_price_microcredits`/`cost_output_token_price_microcredits`/`cost_billing_mode`/`cost_quantity`/`cost_amount_microcredits` 等，不向用户公开）；`topup_products`（库存商品以原子预留扣减 `stock_remaining`，不再按已支付订单重算）、`redeem_batches`、`redeem_codes`、`membership_periods`。
- `teams` / `team_memberships` / `credit_transfers`：团队 wallet 扩展骨架，仅 `internal/modules/billing/team` 单测覆盖，不挂路由/前端入口；未来启用需接入团队路由、权限与 `OwnerKey` 解析。
- `model_channels`：渠道连接（名称、`api_format`、`base_url`、`key_selection_mode` 多 Key 分发模式、`media_transport_json` 渠道参考素材发送方式、桥接 `bridge_id`、启停）；`channel_api_keys`：渠道多 API Key 唯一权威表（每把 Key 独立 UUID、AES-GCM 密文、脱敏展示串、启停/自动停用状态与最近探活耗时）；`channel_models`：模型行（`protocol` 存注册表 providerId、`protocol_release`、`capability_config`、价档、`catalog_model_key` 等，含部分唯一索引 `idx_channel_model_key_active (channel_id, model_key) WHERE deleted_at IS NULL`），真相源；`channel_model_price_tiers`（渠道价档表，销售价与 `cost_*` 成本价分离）；`logical_models` / `logical_model_revisions` / `logical_model_routes`：前台逻辑模型（`price_policy` 为 `unified` 或 `channel`；统一价字段 `billing_mode`/`unit_price_microcredits`/`input_price_microcredits`/`output_price_microcredits`/`cached_price_microcredits`/`cache_write_price_microcredits`/`image_pricing` 与视频参考单价 `reference_video_billing`/`reference_video_unit_price_microcredits`/`reference_video_output_token_price_microcredits`）；`model_capability_templates`、`channel_protocol_selections`、`channel_route_policies`（渠道亲和、容错熔断与自动巡检单行策略）、`channel_catalog_snapshots`。
- `creative_workflows`：公开/个人创作工作流模板（JSON 定义与归属）；`prompts` / `prompt_categories`：提示词库；`pose_library_sources` / `pose_library_items`：站点级姿势参考图库来源元数据与图片对象存储同步条目（原图与缩略图由 `storage` 统一写入对象存储，用户选用时独立复制为个人 `resources`，删除姿势条目不影响已复制资源）；`plugin_platform_states` / `user_plugin_states`：插件平台/用户状态；`plugin_registry_entries` / `plugin_package_blobs`：多实例共享的插件注册表元数据与按内容寻址的插件包二进制体；`admin_audit_events`：管理端审计事件（目标类型使用 `audit.TargetType` 权威枚举，跨模块对象名称水合与查询入口归口 `admin` 模块，`platform/audit` 保持纯单表基础设施零业务表耦合）。

## 5. 开发环境重置流程

本项目不提供旧数据迁移/兼容读取；修改 schema 或升级代码后按以下五步重建：

1. 停止后端与相关测试进程（以及 Docker Compose 的 app/migrate 容器）。
2. 重置 PostgreSQL 数据库：断开连接后执行 `DROP DATABASE infinite_canvas; CREATE DATABASE infinite_canvas;`（或新建空库并更新 `DATABASE_DSN`）；不要尝试在旧库上继续跑迁移。
3. 清空浏览器站点数据：DevTools → Application → Clear site data（勾选 IndexedDB、Local Storage、Session Storage、Cookies、Cache Storage）；旧 localStorage/token/画布缓存全部丢弃，可通过控制台执行 `localStorage.clear(); indexedDB.databases?.()` 后手动删除站点数据库并强制刷新。
4. 重新执行迁移：`go run ./cmd/migrate up`（非 Docker 发布包内为 `./migrate.sh up`，Compose 为 `docker compose run --rm migrate up`），确认 `status` 显示 `current=1 latest=1`。
5. 启动服务并重新登录，验证 Cookie 会话（`mfncanvas_access` / `mfncanvas_refresh`）、`/api/auth/me`、画布/上传/生成/管理端回归。

## 6. CI 与验证

- `.github/workflows/ci.yml` 的后端测试 job 在真实 **PostgreSQL** service 上设置 `TEST_DATABASE_DSN`，验证 `up → status → down（显式 --allow-destructive）→ status → up`、`go test -count=1 ./...`（含 `./internal/archtest`、`./internal/bootstrap` 与 114 张业务表物理 schema 校验 `TestPhysicalSchemaPostgres`）、Pi 运行时与 `agent-runner/server.test.mjs` 测试，以及关键并发包 `go test -race`。
- `docker-smoke` job 在构建主镜像与 `agent-runner` 镜像后，启动 PostgreSQL、Redis 与独立 runner，验证缺少 `AGENT_*` 的生产配置 fail-fast、通过容器内 `/app/migrate` 对空 PostgreSQL 执行迁移，并验证 `/readyz`、不带 token 的 `/metrics` 401、带 `METRICS_TOKEN` 的 `/metrics` 200 以及默认容器端口 3000。
- 模块仓储与应用测试统一通过 `database.OpenTestDB(t)` 连接 `TEST_DATABASE_DSN`（支持 Unix Domain Socket 与 TCP）在隔离随机 PostgreSQL schema 上执行 `BaselineUpSQL("postgres")` 并自动清理，禁止手写建表。

开发基线：仅在新空 PostgreSQL 库运行 `go run ./cmd/migrate up`，确认 `current=1 latest=1`。禁止对仍在使用的库执行重置步骤；显式破坏性回滚只用于可丢弃的隔离测试库。
