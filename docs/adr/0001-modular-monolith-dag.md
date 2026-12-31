# ADR 0001：模块化单体、依赖 DAG 与数据所有权

## 背景
后端原先按 handler/service/repository/model 技术层平铺，业务边界模糊且存在包级共享状态。重构要求后端按业务能力组织为模块化单体，依赖保持单向且无环；同时明确数据表所有权、只读查询投影与事务所有者，避免“Go import 看似解耦、SQL 与装配仍跨域”的隐式耦合。

## 决策
- 业务模块位于 `internal/modules/<capability>/`：`model`、`dto`、`repository`、`service`、`application`、`handler` 按实际归属严格分层。**17 个业务模块彻底拆清 `model/` 与 `dto/`**：带 `gorm:` tag 的数据库表实体统一归各自模块 `model/`（实现 `model.Models() []any`），由 `internal/archtest/model_boundary_test.go` 的 `TestNoCrossModuleModelImport` 强制禁止跨模块导入对方 `model/`；对外 HTTP 与跨模块契约统一归 `dto/`（纯 `json:` tag），由 `TestNoGormTagInDTO` 强制禁止 `dto/` 含 `gorm:` tag（仅对外/跨模块传递的类型在 `dto/` 定义，严禁为纯内部表制造无用同名镜像 `dto`）。
- 模块间只通过公开业务方法、显式依赖注入或窄业务端口协作，不跨模块导入其他模块的 `model`、`repository`，也不依赖旧技术层。模块依赖白名单（`internal/archtest/deps_test.go`）、循环检测、全 17 模块 `*/application` 禁直写 GORM（`TestNoDirectGormQueriesInApplication`）、全仓储透传上下文（`TestRepositoryRequiresContext`）、未托管裸协程门禁（`TestNoUnmanagedGoroutines`）、双向跨端契约（`TestCrossEndStrictContracts`）与事务参数纪律（`TestNoDiscardedTxParam`，覆盖模块及 `bootstrap`/`platform`，禁止丢弃 `*gorm.DB` 绕回外层连接池）由 `internal/archtest` 零容忍强制。
- 模块公开 API 不提供 `service/operations.go` 隐藏 store 包装入口；`service/public_facade.go` 已全部删除，禁止任何 `type X = model.X` / `type X = repository.X` / `var X = repository.X` 重导出（`TestNoModuleFacadeReexports` 零容忍）；跨模块用例以显式 `store` 参数的公开函数、`Service` 方法或模块 `dto` 暴露。
- 登录用户/操作者 DTO 统一在 `internal/shared/userprincipal`，各 handler/application 复用同一类型，禁止重复定义 `AuthUser`/`Actor` 并逐字段复制；`Actor` 含 `UserGroup` 字段，`users/dto.AdminUser` 仅复用 `users/dto.User` 并附加投影 `credits`。
- `generation/application.Deps` 按领域拆分为 `IdentityDeps/SettingsDeps/ChannelDeps/WorkflowDeps/BillingDeps/LogDeps/StorageDeps/MediaDeps/RuntimeDeps/AdminDeps` 分组；handler/bootstrap 在任务、支付、设置、资源、会话日志等契约上直接消费模块 `dto`/公开 service 类型，禁止全字段 DTO 复制映射。
- 领域错误统一为 `*kernel.AppError`（`kernel.NewBusinessError(reason, message)`），不使用 `Code() string` 旧接口；批量接口的单项错误对象保留 `code`（HTTP 状态）+ `reason` + `msg` 并写入响应契约文档。

### 仓储边界与数据所有权
- **单写者与仓储职责**：每张业务表归属唯一模块（见 [数据库说明](../backend/backend-database.md) 的表归属矩阵）；`repository/` 只读本域表、执行本域查询与 GORM 持久化，不得调用其他模块的 `service/` 或 `application/`。跨表写一律由表所有者的事务能力完成；逻辑引用（无数据库外键）由业务事务维护。
- **仓储禁止跨域编排**：事务内的锁顺序、状态机推进与跨域调用上移到调用方用例；仓储不得为了拿到锁或初始化标记而直接调用他域 service。当前生产仓储已无跨模块 `service/application` 调用，`archtest.TestRepositoryNoCrossModuleServiceCalls` 防回退；工作流初始化标记与 Bridge 任务锁分别由应用用例和注入的锁函数协作，仍保持同一事务。
- **只读查询投影**：跨模块列表搜索、关联展示、对账与统计由表所有者提供有界只读投影（列白名单、只返回稳定标识/展示字段/核对字段，不暴露整行可变实体或凭据），交给使用方在同一数据库连接上组合子查询/JOIN；过滤、分页、游标、反连接与排序保持在 SQL 中完成，禁止逐行跨域调用、先分页再内存过滤或拉取无界 ID 列表。异常的投影读取必须显式返回错误，不得当成空列表或 0。
  - 已落地的投影示例：`users/service.Directory` 只输出 `id/username`，供 billing 账单/流水、payment 支付订单与 logs 日志在同一 SQL 中按用户名筛选；`users/service.UserExists` 供团队加人校验用户存在；`channels/service.Directory` 只输出 `id/name` 供日志渠道筛选；logs 通过 bootstrap 注入的任务/订单/资源只读快照补全展示；analytics 只接收各域只读 reader；generation 提供 `taskreview.Snapshot` 有界列投影（`internal/shared/taskreview`，仅稳定核对字段），billing 通过注入的 `TaskSnapshotReader` 读取，禁止反向导入 generation；billing 提供 `OpenReconcileBillingOrderIDs` 供 generation 对账扫描组合 `IN` 子查询；workflows 提供 `ActiveComfyBridgeRequestTaskIDsSubquery` 供 generation 预建补偿组合 `NOT EXISTS`；`bootstrap/personal_storage_usage.go` 只组合 canvas/users/generation/logs 各域公开用量读取，任一失败即返回错误。
- **事务归用例、业务决策归模块**：`handler/` 只处理 HTTP 入参与统一信封；`application/` 或用例服务持有事务边界与流程编排；`service/` 实现业务规则、默认值、校验与状态迁移；`repository/` 只做数据库访问。跨域写必须在同一事务调用各所有者能力，不能把业务决策塞进 bootstrap、DTO 或回调。
- **跨模块锁顺序与提交后通知**：进程内存储配额锁（`storage.Runtime.WithQuota`）作为最外层保护必须在开启数据库事务前获取，事务内不反向等待配额锁；数据库事务内的统一取锁顺序为 `管理员保护锁（LockActiveAdminGuardTx）/用户行（LockUserActiveTx、LockUserTx）→ 任务准入（LockUserTaskAdmission）→ 算力账户 → 审批/执行尝试 → 账号级画布锁（LockCanvasOwnerTx）→ 画布/素材行 → 任务/账单/订单`。画布写入、素材变更、建单联合事务与事务内节点占用（`ApplyCanvasOperationsInUnitTx`）共用该顺序：建单在事务外先拿配额锁，事务内准入只做无锁只读校验，画布占用不重复取配额锁、不独立提交或广播。账号停用/删除与收费建单在用户行锁上串行：停用先持锁时建单等待并返回 `account_disabled` 且零任务/账单/流水/广播，建单先持锁时停用等待至建单提交后再生效。支付履约与任务终态联合写入同样先锁用户行/算力账户，再锁任务/账单/支付订单；`FinalizeTaskOutcomeInTx` 自身也在锁账单前预锁算力账户。一个业务写入只允许最外层事务提交后广播；对象写入/删除、上游提交、视频解码与进程停止必须在事务外，通知失败由持久回执与恢复 worker 收敛。契约与真实 PostgreSQL 相反时序并发用例见 `internal/bootstrap/lock_order_contract_test.go`、`internal/bootstrap/lock_order_dualdb_test.go`、`agent_billing_chain_test.go`、`agent_optional_test.go`、`agent_lifecycle_optional_test.go`。
- 长耗时外部调用不得放在数据库事务内：工作流任务在计费事务内预建任务记录，提交上游在事务外执行，失败或超时由恢复 worker 置失败并退款；任务成功终态与计费收敛规则见 [ADR 0007](0007-task-delivery-billing-reconciliation.md)。

### 组合根 bootstrap
- `internal/bootstrap` 只按无环顺序构造平台资源、各域实例与只读端口，注入依赖，管理 `Lifecycle` worker/HTTP 路由并处理优雅关闭；启动校验必需依赖，禁止用 `var` 延迟绑定模块 service 或反向构造。
- bootstrap 不决定选模、能力准入、报价/计费推导、退款、核账授权等业务规则，也不直接写表或调用 `NewStore`；渠道、计费、存储、生成、工作流等业务规则归属各自模块。业务跨域能力以显式端口/函数注入，禁止通过 `init` 副作用或包级可变缓存注册。
  - 上述投影与边界已完成接线：bootstrap 仅构造投影适配器（如 `billing_task_snapshots.go`）与窄端口绑定，不再执行结果大小/MIME/持久引用校验（已移入 workflows application），bootstrap 仅保留跨域 DTO 投影与端口映射，不作为新业务规则落点。仓储跨域 service 调用与已知跨域只读表查询已清零。
- `internal/shared` 只保留纯共享类型与规则（无 GORM 与云厂商 SDK）；管理审计持久化归 `internal/platform/audit`，对象存储驱动归 `internal/platform/storage`。

## 结果
当前 `internal/modules/{settings,knowledge,poselibrary,logs,users,auth,storage,billing,channels,payment,generation,canvas,workflows,bridge,agent,analytics,admin}` 承载业务代码；其中 `agent` 为严格端口边界模块（`allowedModuleDeps["agent"] = {}`，外部能力全部由 `internal/bootstrap/agentadapters` 注入），`bridge` 与 `agent` 保持零互导正交同级关系（仅经 `bootstrap/agentadapters` 的 `LocalBridgePort` 与 `ExternalAgentToolPort` 窄接口双向接线）；旧 `internal/service`、`internal/handler`、`internal/repository`、`internal/model` 不再参与构建。`analytics` 为只读聚合模块，不拥有写层/表，通过注入 reader 读取各域公开投影。

仓储跨域 service 调用已清零并由 `archtest` 守卫；`bootstrap` 仅保留跨域 DTO 投影与端口映射，不作为新业务规则落点。
