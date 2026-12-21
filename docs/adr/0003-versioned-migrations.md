# ADR 0003：版本化数据库迁移

## 背景
生产数据库 schema 必须可追踪、可回滚，禁止启动路径隐式 AutoMigrate 覆盖线上结构；数据库支持范围收敛为 SQLite + PostgreSQL，且项目尚未上线，不需要旧数据兼容或在线改名迁移。多实例/多进程并发启动迁移需要互斥保护，破坏性回滚需要显式确认。

## 决策
- 使用 `pressly/goose/v3` 和 `goose_db_version` 版本表；迁移入口统一为 `cmd/migrate`（`up` / `down` / `status`，支持 `-target=N`，严格校验未知命令/负数/多余参数）。
- 迁移集合只在 `internal/platform/database/migrations/migrations.go` 的 `ForDialect` 显式注册，禁止业务包使用 goose 全局 `init` 副作用。
- **迁移锁**：PostgreSQL 使用 goose 官方 session 级 advisory lock（`lock.NewPostgresSessionLocker()` + `goose.WithSessionLocker`）；SQLite 使用 `gofrs/flock` 对 `DATA_DIR/.migrate.lock` 加进程文件锁（未加载配置的测试退回系统临时目录）。`Up`/`UpTo`/`Down`/`DownTo` 与启动期只读预检 `EnsureUpToDate` 共用同一锁入口。
- **破坏性回滚保护**：首版 `down`（删除全部表）与 `down -target=0` 默认报错拒绝，必须显式 `--allow-destructive` 或 `MIGRATE_ALLOW_DESTRUCTIVE=1`。
- **`00001_init.go` 是最终完整 schema 的单一来源**，表结构由 `00001_init.go` 的 `initModels()` 与 `initschema/*.go` 定义。**项目尚未发布，允许直接修改 00001 基线**：任何 schema 变更（新增 `payment_anomalies`、`tasks.workflow_plan_json`/`settlement_evidence_json`、`billing_orders.request_hash` 与 `ux_billing_user_idempotency`、`upload_reservations` 预留字段、移除旧列等）直接写入 00001 + initschema，不追加“修旧数据”的 00002+ 迁移，不写回填/兼容分支。**发布冻结后只能追加新版本**，不得再改 00001。
- 已包含于 00001 的关键约定：
  - 画布域 `canvas_projects`、`canvas_edit_leases`、`canvas_mutation_receipts`、`canvas_shares` 直接使用 `owner_key`（无 `user_id` 列与旧索引）。
  - `users` 无旧自定义渠道权限列（本地/自定义渠道已彻底下线）；`task_text_delta` 表名保持单数（索引名沿用历史复数命名）；`payment_anomalies` 为支付异常一等表；无数据库外键约束（`DisableForeignKeyConstraintWhenMigrating: true`，模型不声明 GORM 关系）。
  - `api_call_logs.request_id`/`trace_id` 非空并建索引；`resources` 无 `public_url`；`storage_locations` 仅 9 列；`resource_deletion_jobs`、`resource_offload_jobs`、`upload_reservations` 为最终补偿/预留队列。
- 数据库方言仅保留 `sqlite` 与 `postgres`；移除 MySQL 驱动与 `postgresql` 等别名分支，配置校验遇到不支持的值直接失败。
- bootstrap 启动只做只读版本预检：`current != latest`（落后或领先）均拒绝启动，并提示执行迁移/回退代码。
- 测试通过 `database.OpenTestDB(t)` 在 `t.TempDir()` 创建独立 SQLite 并执行全量迁移；`AutoMigrate` 仅用于迁移体内部与测试临时库，禁止用于生产启动路径。`internal/archtest` 的 schema ownership 测试对比每个运行时模型与 initschema 的列/主键/索引(含优先级)/无 FK；物理 schema 测试在真实迁移后用 SQLite `PRAGMA` 与 PostgreSQL `information_schema`/`pg_indexes`/`pg_constraint` 校验；PostgreSQL 测试使用 `TEST_DATABASE_DSN`（未设置时跳过，CI 设置后运行）。
- 不兼容旧库/旧数据：开发与环境重置按五步流程删除/重建数据库并清空浏览器持久化（见 `docs/backend/local-development.md`）。

## 结果
SQLite 与 PostgreSQL 共享版本化迁移路径与并发锁；CI 的 `backend` job 在 SQLite、`postgres-migration` job 在 PostgreSQL 16 上分别验证 `up → status → down（显式确认）→ status → up`、物理 schema 与关键数据库测试；Docker 镜像迁移 smoke 覆盖空库建表。详细 schema 与表归属见 [数据库说明](../backend/backend-database.md)。
