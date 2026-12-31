# AGENTS.md

本文档是本项目的 AI / 自动化开发行为宪法与架构骨架索引。开发时优先遵循本文件，其次遵循用户当前消息。文档、注释与代码必须保持一致；冲突时先核对代码与测试，再同步修正文档。

## 1. 核心原则与开发纪律

- **单一权威实现**：一个业务规则只有一个权威实现；一个业务状态只有一个负责修改的模块；一个业务写入只有一个最外层事务；一个收费任务只有一个真实建单入口；一个生成请求只有一个规范输入构造流程。
- **拒绝冗余抽象与双轨**：跨模块接口必须有真实消费方与边界价值；禁止只转发参数的 service/hook/adapter/组件；禁止在 bootstrap、HTTP handler、React 组件中复制业务判定；禁止为兼容旧版本保留两套实现。
- **开发阶段不兼容旧数据**：项目未上线，表结构或字段调整直接按新设计修改，不写旧字段兼容、数据回填或兼容分支；允许直接修改原生 PostgreSQL 基线 `internal/platform/database/migrations/postgres/00001_init.sql`（正式发布冻结后改为追加版本迁移）。
- **先读后改与最小改动**：先读现有代码并沿用已有结构；不改无关文件、不顺手重构、不重复造轮子、不引入功能重叠的两套库；只实现当前明确需要的功能；工作区已有用户改动严禁回滚或覆盖。
- **规模与死代码硬上限**：后端非测试 Go 文件严格 `< 1200` 行（`archtest` 永久守卫），`staticcheck -checks U1000` 与 `deadcode -test -filter='^mfncanvas/'` 零死代码；前端单文件硬上限 `1200` 行（`web/scripts/check-boundaries.mjs` 唯一阈值）。
- **成熟库优先**：协议、格式、压缩、加密、队列、状态机、表单校验等通用能力优先复用项目既有成熟库。
- **关键处必写中文注释**：公开 API、核心流程、事务/锁序、状态机、安全/计费边界、关键配置及非显而易见的算法必须写清晰的中文注释，确保团队可直接阅读维护（改代码同步改注释）。
- **方案授权边界**：用户已批准方案内可直接修改必要文件；超出范围或涉及破坏性操作前先说明确认。
- **改动后必跑范围验证**：
  - 后端：`gofmt`、`go build ./...`、`go vet ./...`、`go test -count=1 ./internal/archtest` 及相关包测试（涉及并发加跑 `go test -race`）；
  - 前端：`cd web && bun run typecheck && bun run test:boundaries && bun run check:boundaries && bun run test:run`（涉及打包再跑 `bun run build`）。

## 2. 全仓架构骨架（防偏移锚点）

> 以下三张骨架图锚定全局分层与锁序边界；精确边白名单、表清单与字段细节以代码门禁与文末路由表为准。

### 2.1 后端分层与模块依赖骨架

```mermaid
flowchart TD
  Router["transport/router & middleware (仅组装路由与中间件)"] --> Top["顶层模块: admin / analytics"]
  Router --> Core["核心模块: bridge / canvas / workflows / generation / payment / channels / billing / storage"]
  Router --> Base["基础模块: auth / users / logs / settings"]
  Router --> Agent["独立模块: agent (零模块依赖，9 子包 DAG)"]
  Top --> Core
  Core --> Base
  Top & Core & Base --> Shared["internal/shared (纯共享领域/协议，禁 GORM/云 SDK)"]
  Top & Core & Base & Agent & Shared --> Platform["internal/platform (无业务概念基础设施)"]
  Bootstrap["internal/bootstrap (唯一组合根 & agentadapters 注入)"] -. "DI" .-> Top & Core & Base & Agent
```

- **单模块内部分层**：`handler/`（解码+信封）→ `application/`（编排，禁直写 GORM）→ `service/`（业务规则/校验）→ `repository/`（纯 DB，全传 `WithContext(ctx)`）；`model/` 持本模块带 `gorm:` 实体（**禁跨模块导入**），`dto/` 持对外/跨模块契约（**零 `gorm:` tag**）。
- **模块职责速查**（DAG 白名单见 `internal/archtest/deps_test.go` 与 [ADR 0001](docs/adr/0001-modular-monolith-dag.md)，表归属见 [backend-database.md](docs/backend/backend-database.md)）：
  - **基础**：`settings`（站点/开关/策略/公告，非存储/渠道）、`knowledge`（系统+用户通用知识库/品类树）、`poselibrary`（姿势参考图库）、`logs`（`api_call_logs`/诊断）、`users`（用户/分组/素材/技能/音色/配置）、`auth`（登录/会话/Cookie+Bearer/短信/安全）。
  - **核心**：`storage`（存储配置与驱动/资源/配额/上传/回收）、`billing`（算力账户/流水/账单/定价/会员/兑换码+`team` 骨架）、`channels`（渠道 CRUD/逻辑模型/能力边界/熔断/AI 代理）、`payment`（支付配置/订单/通知履约/对账/异常）、`generation`（任务状态机/直连流式 `ExecuteDirectTextStep`/无感切线/计费收敛）、`canvas`（`document/` 纯域/同步/租约/分享/版本/快照/视频分析）、`workflows`（工作流/RunningHub/Comfy 桥接）、`bridge`（设备 Ed25519 配对/多副本 WSS Hub/两阶段 `StartPermit`/S3 跨机产物/13 类节点与单源外部工具网关，与 `agent` 零互导）、`agent`（独立 Run 编排/9 子包 DAG/Bridge/`toolcatalog`）。
  - **顶层**：`analytics`（只读运营聚合）、`admin`（管理端聚合/插件管理/审计日志归口）。

### 2.2 前端分层与画布/Agent 拓扑

```mermaid
flowchart TD
  App["src/app (路由壳，禁穿透 feature 内部)"] --> Runtime["features/runtime (运行时组合根)"]
  App & Runtime --> Features["业务 features (仅经 index.ts 跨导，禁 workbench -> canvas)"]
  Features --> Shared["src/shared (api/client.ts, components/ui|media, types, hooks, lib, stores)"]

  subgraph CanvasLayer ["画布与 Agent 单向四层"]
    L4["L4 页面装配: workspace/[id]/{hooks,components} (组合根注入端口)"]
    L3["L3 UI 表现层: workspace/components & agent/ui (零适配器直连)"]
    L2["L2 用例与编排: media/application & agent/hooks"]
    L1["L1/L0 纯域与原语: canvas/lib, media/domain, agent/core, workspace/primitives (零 React/DOM)"]
    L4 --> L3 --> L2 --> L1
  end
```

- **合法 feature 清单（禁新增无归属目录）**：`web/src/features/{account,admin,asset-state,assets,auth,bridge,canvas,inspiration,layout,plugins,prompts,runtime,workbench,workflows}`。

### 2.3 跨模块事务锁序与 IO 边界

```mermaid
flowchart LR
  Quota["事务外: storage.Runtime.WithQuota"] --> TxStart["PG 事务内"]
  TxStart --> L1["1. 管理员/用户行"] --> L2["2. 任务准入"] --> L3["3. 算力账户"] --> L4["4. 审批/尝试"] --> L5["5. 画布 owner"] --> L6["6. 画布/素材行"] --> L7["7. 任务/账单/订单"]
  L7 --> Commit["提交"] --> PostIO["事务外: 对象 IO / 上游请求 / 视频解码 / 停进程 / 广播"]
```

- 事务内严禁反向等配额锁或做长耗时外部 IO；一次业务写入只允许最外层事务提交后通知广播。

## 3. 后端硬红线与权威契约

- **技术栈与严格边界**：Go 1.26 + Gin + GORM；禁止恢复旧技术层（`internal/{service,handler,repository,model}`）、禁止模块 facade 重导出（`type X = model.X`）；接收 `*gorm.DB` 事务参数的函数严禁丢弃参数改用外层连接池（`TestNoDiscardedTxParam`）；`generation/application.Deps` 保持按领域分组；操作者 DTO 统一使用 `internal/shared/userprincipal`；`bootstrap` 禁止延迟绑定循环赋值、包级 `init` 副作用或包级可变状态。
- **统一 HTTP 响应与错误体系**（[api-response.md](docs/backend/api-response.md)）：
  - 成功返回 HTTP `200`/`201` + `{ code: 0, data, msg: "ok" }`；失败一律真实 `4xx/5xx` + `{ code: 1, reason, data?, msg, retryable? }`，严禁返回 `200 + code: 1`；`reason` 只放顶层，前端不解析 `msg`。
  - 错误体系统一 `*kernel.AppError` + `kernel.NewBusinessError`，未分类错误固定 `500 / internal` 不泄露 SQL/路径/上游正文；客户端取消/断连（`context.Canceled`/broken pipe/conn reset/`http.ErrAbortHandler`）统一由 `httpx.FailError` 映射为 HTTP `499`（`reason=client_canceled`）+ `slog.Warn`，禁止吞错返回 200。
  - 请求体统一用 `httpx.DecodeJSON*`，禁止裸 `json.NewDecoder`；响应必须使用显式 DTO，禁止 `gin.H`/`map[string]any`；`POST /api/v1/resources/access` 批量单项错误结构 `error: {code, reason, msg}` 保持不变。
- **认证双轨与账号安全**（[ADR 0002](docs/adr/0002-auth-cookie-bearer.md)、[auth-module.md](docs/backend/auth-module.md)）：
  - 浏览器会话走 HttpOnly Cookie（`mfncanvas_access` / `mfncanvas_refresh`，响应不回 token，写请求与写 Cookie 端点强制 CSRF 同源校验）；机器调用走 `/api/auth/token*` Bearer，带 `Authorization` 绝不回退 Cookie。
  - 支持用户名或大陆手机号 + 密码登录；已绑手机注销走短信验证码，无手机支持当前密码 bcrypt 注销；所有减少活跃管理员的操作共用 `LockActiveAdminGuardTx`；账号/状态读取失败必须 fail-closed；用户 `credits` 仅由 `credit_accounts` 投影，不落 `users` 列。
- **数据库专一 PostgreSQL 与物理防漂移**（[ADR 0003](docs/adr/0003-versioned-migrations.md)、[backend-database.md](docs/backend/backend-database.md)）：
  - 仅支持 `STORAGE_DRIVER=postgres`（底层保留极薄 `Dialect` 扩展口）；无数据库外键约束；新增/变更表同步所属模块 `model/Models()`、`00001_init.sql`、`backend-database.md` 与 `schema_ownership_test.go`；`task_text_delta` 保持单数表名且仅服务普通画布文本任务。
  - 启动只读校验 `goose_db_version` 与 `schema_meta.baseline_sha256`（不匹配拒绝原地升级并保留原库），并在真实 PostgreSQL 通过 `TestPhysicalSchemaPostgres` 机审全量表/列/主键/索引及部分索引 `WHERE` 谓词。
- **任务交付、双定价与渠道无感切线**（[ADR 0007](docs/adr/0007-task-delivery-billing-reconciliation.md)）：
  - 成功先落结果与 `settlement_evidence_json` 再同事务 `FinalizeTaskOutcomeInTx`；业务结算失败置账单 `uncertain` 不回滚已交付结果；上游成功但落盘失败写 `failed + result_persistence_failed` + `uncertain`，**绝不静默退款**；`failed/cancelled` 仅确认未提交且无交付/恢复/落盘失败才退款。
  - 发送前本地校验/编译/媒体上传后 CAS 写 `provider_dispatch_state=sending`；`sending/accepted/unknown` 无上游 ID 禁重排重发，按原提交键核对回执；Comfy 取得 `promptID` 后异常与 RunningHub 非确定拒绝均按 `unknown` 转 `uncertain`；终态/上游 ID 绑定校验租约 owner。
  - 逻辑模型支持 `unified`/`channel` 双定价与独立成本快照，计费唯一规则源为 `internal/shared/billingrules`；账单分离 `amount`/`reserved`/`authorized_hold_limit`/`charge_limit`/`uncapped`/`actual`，超限转 `uncertain` 不静默截断；人工核对须管理员+证据+备注且不超预授权与消费上限。
  - 上游明确错写本机+Redis 分布式熔断器（`401/403` 渠道 10m、`404` 模型 10m、`429` 渠道 30s 或 `Retry-After` 上限 10m）；确认未提交时最多探测 4 条未熔断候选并在单事务按锁序原地无感切线。
- **渠道/设置/存储/支付/画布/插件关键守卫**：
  - 自定义/本地渠道已下线；匿名 `GET /api/settings` 固定 `modelChannel.channels: []`；管理端设置固定 5 对称子域（`GET/POST /api/admin/settings/{basic,storage,payment,sms,public}`）并强制操作者审计。
  - 渠道走单条 CRUD + 乐观锁 + 改 `baseUrl` 禁沿用旧密钥；删渠道被活跃逻辑模型或在途任务占用返回 `409 conflict` 列阻塞清单，价档软删、失效路线单条标红；逻辑模型能力边界由后端 `LogicalCapabilityBounds` 单源输出。
  - 存储固定 `server_s3`（七牛 Kodo 走 S3、云分片走无状态 S3 Multipart）；`runtimePolicy` 读错显式报错；容量超限只告警不禁用 S3；资源反向引用存 `resource_references`。
  - 支付配置单源 `payment/service/gateway/config_fields.go`（`siteOrigin`、支付宝必填 `sellerId`）；生产禁 HTTP 上传可执行支付插件（仅声明式 JSON 且禁覆写内置）；RPC 启前校验宿主机二进制魔数与限流；删会员组前单事务 `FOR UPDATE` 校验关联用户/会员卡/未结订单/生效会员期（下单 `FOR SHARE`），履约缺组登记 `payment_anomalies` 并推订单至 `paid_anomaly` 终态（人工处理，不自动退款）。
  - 画布 `GET` 不改写 DB 原文（保存经 `RepairPurgedCanvasMediaOnSave` 自愈强删断链）；删除为立即物理硬删（无 `deleted_at`）；同步走叶子路径合并，`patch_node` 强制完整 `Before` 校验；媒体版本缺父画布/节点/父版本即 404/409 拒写。
  - 审计查询归口 `admin`（持久化归 `platform/audit`），目标类型严守 `audit.TargetType` 28 项枚举前后端对账；插件热变更经 `pluginruntime.Center` 两阶段移出 PG 事务 + Redis 广播。
- **运行时生命周期、出站与可观测性**（[ADR 0005](docs/adr/0005-runtime-lifecycle-observability.md)）：
  - 出站统一走 `internal/platform/outbound`（防 SSRF + 重定向校验），禁裸 `http.Client`。
  - **优雅关停严禁设 `http.Server.BaseContext`**：仅关独立 `sseShutdownCh` 让 SSE/WS 退出，确保在途写请求在 14s HTTP 排空完成（35s 预算：14s HTTP / 9s Agent / 12s Worker）。
  - 后台协程统一经 `Lifecycle` + `RecoverGoroutine` 托管，禁裸 `go func()`（`TestNoUnmanagedGoroutines`）；10 周期 Worker 经 `TryWithAdvisoryLock` 互斥；中间件序 `RequestID → AccessLog → Metrics → Recover → CORS → CSRF`；`/readyz` 解耦 `agent_runner`；`/metrics` 生产强鉴权。

## 4. 通用画布 Agent 核心边界

完整设计见 [ADR 0009](docs/adr/0009-agent-execution.md)、[ADR 0010](docs/adr/0010-agent-memory-architecture.md)、[agent-runtime.md](docs/backend/agent-runtime.md) 与 [agent/README.md](internal/modules/agent/README.md)。

- **模块与子包隔离**：`internal/modules/agent` 零业务模块依赖，外部能力仅经 `bootstrap/agentadapters` 注入；`application` 为薄组合根 + 9 个单向 DAG 纯子包（5 零 DB + 4 窄仓储，由 `TestAgentSubdomainLayering` 与 `TestAgentApplicationServiceScaleGuard` 永久守卫）。
- **共享端口 Bridge 与不可变 Fence**：进程级单一固定共享 Bridge 端口，按 Run 签发独立 Bearer `sessionToken` 与不可变 `RunLeaseFence` 执行 DB CAS，失租仅注销单条 Token 与停子进程、绝不关闭共享监听；生产强制调用独立只读容器 `agent-runner/`（绝不静默回退本地进程）。
- **同步流式思考步与零 PG 写放大**：思考步与视频分析视觉步走 `generation/application.ExecuteDirectTextStep`（脱离异步 `tasks`），流式增量走内存/单连接复用 Redis PubSub 直推 `event: agent_delta`（不写 PG、不动 `cursor`），PG `agent_run_events` 仅落检查点；超时滞留直连单由 `billing-reconcile` 收敛 `uncertain`。
- **工具契约与原生调用**：唯一规范源为 `toolcatalog/specs/*.json`（前端生成文件由 `go run ./cmd/gen-agent-tool-schemas` 生成并有漂移测试）；只消费原生工具调用（正文/代码块/JSON 示例不触发工具）；整步结构错零副作用拒绝，单条参数错绑定原 `callId` 写结构化回执，连续最多 3 批有界纠偏（按 `toolName` 持久防绕过）。
- **权限、预算与审批边界**：新会话默认 `request_approval`；4 项预算语义统一：`maxCredits` 必填 `> 0`（仅 `read_only` 允许 0），`maxSteps`/`maxGenerationTasks`/`maxVideoSeconds` 统一 `0 = 不限`（`maxSteps=0` 受防死循环安全硬上限 9999 保护）；模型文字、表单回答、计划勾选与普通写审批均不授予收费权限；外部请求只能从用户服务端确认的正上限收紧；每次收费独立报价、冻结命令、单次消费并重验租约/版本/余额。
- **等待态、零轮询推送与停止语义**：表单（`waiting_input`）、审批（`waiting_approval`）与异步单/批量媒体（`waiting_media`）均释放 Node 进程与租约；`waiting_media` 由 `MediaWaiterPool` 订阅 `taskTerminalDispatcher`（本机直推 + Redis `agent:task_done`）零轮询唤醒；**停止 Run / 删除会话绝不取消已提交拿到 `taskId` 的画布媒体任务**，保留后台静默回写原节点。
- **会话删除永久墓碑**：`DELETE /api/v1/agent/conversations/:id?projectId=...` 校验无未决收费尝试后写入 `agent_conversation_deletions` 永久墓碑，禁止复用已删 `conversation_id`（所有写入路径遇墓碑返回 409 `conflict`）；前端删会话后一律生成新 UUID。
- **Agent 可选性铁律**：普通画布编辑、上传、手动生成与计费绝不依赖 Agent 装配，由 `internal/bootstrap/agent_optional_test.go` 永久守卫。

## 5. 前端与画布 UI 规范

- **技术栈与唯一请求层**：Vite + React Router + React + TypeScript + Ant Design（参考 https://ant.design/llms-full.txt ）+ Tailwind CSS + Zustand + TanStack Query，包管理统一 Bun（`web/bun.lock`）；请求唯一走 `web/src/shared/api/client.ts`（Cookie 认证、401 single-flight、顶层 `reason`），禁止裸 fetch/axios 或前端读写认证 token；图标统一 `lucide-react`；文案保持中文。
- **目录、类型与解耦门禁**（`web/scripts/check-boundaries.mjs` 零容忍守卫静态+动态 0 环、0 死文件、0 未使用导出）：
  - 跨 feature 只走各自 `index.ts`，**硬禁 `workbench → canvas`**，禁止 `app/` 深层穿透 feature，禁止残留 Next.js `"use client";`；
  - 跨 feature 类型归 `web/src/shared/types/`，基础 UI 原语归 `web/src/shared/components/ui/`，通用媒体归 `web/src/shared/media/` 与 `shared/components/media/`，跨页 UI 副作用抽到 `shared/hooks/`；
  - 页面单主组件直写 `page.tsx`，私有 hook/组件留本页目录，减少无意义拆层与全局 store/配置的逐层 props 透传。
- **媒体解码器硬释放单源**：全仓业务 `.tsx` **严禁直接书写原生 `<video>`/`<audio>` JSX 或手写解码器释放**，统一使用 `shared/components/media/resource-media.tsx`（`ResourceVideo`/`ResourceAudio`/`ResourceVideoThumbnail`），纯离屏 `.ts` 工具直调 `shared/lib/media-decoder.ts` 的 `releaseMediaElementDecoder`（边界门禁永久拦截）。
- **生成状态机与统一有效输入**：生成任务唯一走 `shared/generation-runtime.ts`（`xstate` 单轨，队列用 `p-queue`、重试用 `p-retry`、SSE 用 `eventsource-parser`、校验用 `zod`、测试 mock 用 `msw`）；视频模式/参考图上限/快照统一走 `shared/lib/video-input-plan.ts` 与 `video-request-snapshot.ts`；保留有效参数 `vquality`/`videoSize`。
- **本地优先、云端权威**（[ADR 0008](docs/adr/0008-frontend-local-first-sync.md)）：业务数据使用 `shared/lib/idb-store.ts` / `scoped-idb-store.ts` 按账号 scope 隔离，`localStorage` 仅存极小 UI 偏好（禁存凭据/大 JSON）；`idb-store` 失败必须抛 `StorageError`，禁止静默返回假成功；云端失败不回滚本地并保持 pending 可见、保留冲突 recovery 副本与切号前 flush。
- **画布 UI 规范**：严守画布主题（`canvasThemes` / `useThemeStore` / Ant Design token），禁止硬编码黑白色破坏浅/深色切换；顶部工具栏与状态信息保持极简扁平（无边框/阴影/胶囊背景，轻微 hover 反馈）；图片节点默认尊重原图比例；面板交互克制，尽量少占画布空间。

## 6. 部署、CI、文档与发版本流程

- **部署与配置同源**（[docker.md](docs/overview/docker.md)、[local-development.md](docs/backend/local-development.md)、`.env.example`）：
  - 主镜像 Go 版本与 `go.mod` 一致、构建 `server`/`migrate`/`payment-alipay`/`payment-wechat`、内置 `ffmpeg`（默认 `/usr/bin/ffmpeg`）、非 root、不含 Node；独立 `agent-runner/Dockerfile` 承载 Node/Pi（容器内部端口 `8081`，进程内活跃句柄多副本需按 `runId` 粘性路由）。
  - 容器/发布端口统一 `3000`（本地后端 `8080`、前端 dev `3000`）；生产模式强校验 `ADMIN_PASSWORD`/`JWT_SECRET`/`DATA_ENCRYPT_KEY`/`PUBLIC_BASE_URL`/`METRICS_TOKEN`/`DATABASE_DSN`/`AGENT_RUNNER_URL`/`AGENT_RUNNER_TOKEN`/`AGENT_BRIDGE_HOST`/`AGENT_BRIDGE_LISTEN_ADDR`（禁 `:0`）；`cmd/migrate down` 首版/`-target=0` 须 `--allow-destructive`。
  - `mfn-bridge/` 为独立零 CGO Go 核心模块（短命令 `mfn`，Ed25519 系统密钥库 + SQLite WAL 四表账本 + 两阶段 30s `StartPermit` 安全门 + 7 大本地 Runner + 13 类节点与单源外部工具 CLI/`mfn mcp` + 多文件 Skill Pack + `comfy-worker` 子命令）；`mfn-bridge-desktop/` 为 Tauri 2 极薄桌面控制壳（WebView 零 `shell`/`fs` 权限）；全站由 `settings.FeatureAvailability.localBridgeEnabled`（默认 `false`）统一管控。
- **零基线与契约快照**：前后端架构门禁均零容忍（无 baseline 豁免）；`routes.golden` 本地变更需 `UPDATE_ROUTES_GOLDEN=1 ROUTES_GOLDEN_CONFIRM=1`，CI 禁止更新变量；高风险跨端契约与 13 节点能力矩阵由 `internal/archtest` 强制对账，改契约必须同步前后端类型、测试与文档；团队功能未上线（仅保留 `billing/team` 骨架与 3 表，禁挂路由或前端入口）。
- **文档同步纪律**：
  - `README.md` 保持精简；文档统一位于根目录 `docs/`；`docs/progress/todo.md` 记待办，`docs/progress/pending-test.md` 记已实现待验证项，用户确认后再写进 `docs/overview/features.md`；`CHANGELOG.md` 的 `Unreleased` 仅保留版本级归纳；每次任务完成前须核查 `todo.md` 与 `pending-test.md` 是否需更新；不写过期日期、禁止死链。
- **发版本流程**：
  1. 将 `CHANGELOG.md` 的 `Unreleased` 整理为新版本记录并保留空 `Unreleased` 标题；
  2. 递增根目录 `VERSION`；
  3. 将当前未提交改动全部提交到 Git，并为该提交打对应版本号 tag（如 `v0.0.5`）；
  4. 发版本流程中不执行编译、测试或构建，除非用户明确要求。
- **反复提醒沉淀**：若开发过程中反复遇到同一问题，须以可执行短句沉淀到最相关章节（若已能用 `archtest` / `check-boundaries.mjs` 机审拦截，则优先写门禁测试而不堆叠文档文字）。

### 按需查阅专题文档路由表

| 修改领域 | 必读权威文档 / 机审入口 |
| --- | --- |
| 模块依赖与分层 | [ADR 0001](docs/adr/0001-modular-monolith-dag.md)、`internal/archtest/deps_test.go`、`web/scripts/boundaries/*.mjs` |
| 数据库表与迁移 | [backend-database.md](docs/backend/backend-database.md)、[ADR 0003](docs/adr/0003-versioned-migrations.md)、`00001_init.sql` |
| 接口响应与认证 | [api-response.md](docs/backend/api-response.md)、[auth-module.md](docs/backend/auth-module.md)、[ADR 0002](docs/adr/0002-auth-cookie-bearer.md) |
| 存储与本地优先同步 | [ADR 0004](docs/adr/0004-storage-consistency.md)、[ADR 0008](docs/adr/0008-frontend-local-first-sync.md) |
| 任务/工作流/计费/支付 | [ADR 0006](docs/adr/0006-workflow-task-two-phase-commit.md)、[ADR 0007](docs/adr/0007-task-delivery-billing-reconciliation.md)、[credit-recharge.md](docs/backend/credit-recharge.md) |
| 画布节点与数据结构 | [canvas-data-structure.md](docs/backend/canvas-data-structure.md)、[canvas-node-manual.md](docs/canvas/canvas-node-manual.md)、[canvas-shortcuts.md](docs/canvas/canvas-shortcuts.md) |
| Agent 执行与记忆 | [ADR 0009](docs/adr/0009-agent-execution.md)、[ADR 0010](docs/adr/0010-agent-memory-architecture.md)、[agent-runtime.md](docs/backend/agent-runtime.md)、[agent/README.md](internal/modules/agent/README.md) |
| 配置、运行时与部署 | [system-settings.md](docs/backend/system-settings.md)、[ADR 0005](docs/adr/0005-runtime-lifecycle-observability.md)、[docker.md](docs/overview/docker.md)、[local-development.md](docs/backend/local-development.md) |
