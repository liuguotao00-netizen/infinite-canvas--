---
title: 画布数据结构
description: 画布本地存储、节点结构、媒体文件与清理机制
---

# 画布数据结构

本文档说明当前画布在前端本地保存的数据结构、媒体文件存储与清理方式，以及账号同步的远端合同。类型定义归属 `web/src/shared/types/`（画布类型已按领域拆分为 `canvas-node.ts`、`canvas-project.ts`、`canvas-media-version.ts`、`canvas-assistant-session.ts`、`canvas-context-usage.ts`，并经 `web/src/shared/types/canvas.ts` 汇总导出）或对应 feature 类型目录（原游离 `web/src/types/` 已移除）。

## 生成与交付合同字段归属与跨端样例

- **生成合同 `GenerationSpec`**：权威定义在 Go `internal/modules/canvas/contract/generation.go`，经 `go generate` 生成 TS 合同；节点字段为 `generationSpec`，包含版本、模式、规范提示词、模型选择、参数选项、引用绑定与文本输入模式。确认执行前可编辑；确认后作为消费输入快照的一部分冻结。跨端样例：`internal/modules/canvas/contract/testdata/generation_spec_cases.json` 由 Go `TestGenerationSpecCrossEndCases` 与 TS `generation-contract-cases.test.ts` 共同校验。有效输入角色/顺序/去重/首尾帧/蒙版/音频/视频模式/仅资源键与纯文本样例：`internal/shared/effectiveinput/testdata/effective_input_cases.json`（Go 与前端共享同一份跨端断言）。
- **图像拆层一击直达（已移除 `ExecutionPlan` 多步计划表）**：图像拆层已简化为单次直达标准生成任务，原 `generation_execution_plans`/`generation_execution_steps`/`generation_execution_attempts` 三张拆层执行计划表与旧暂停确认态已彻底硬切删除，不再持久化多步计划状态机。
- **报价合同 `QuoteSnapshot`**：归属 channels 定价与 billing 报价；保存售价策略（`pricePolicy=channel|unified`）、适用价档、价格/能力版本、渠道/模型或逻辑模型与修订版本、预计金额、冻结上限与独立成本快照；服务端在建单事务内按实时价格复核，模型/渠道下架或缺价直接拒绝。
- **结果合同 `ExecutionReceipt`**：任务/账单事实归属 generation/billing，画布交付回执归属 canvas/generation 交付规则；`tasks` 保存执行与结算证据，节点 `metadata.deliveryReceipt` 按来源、输出、目标、交付意图与稳定资源身份去重，写前核对目标已持有资源。跨端回执键样例：`internal/shared/deliveryreceipt/testdata/receipt_cases.json` 由 Go 与 TS 共同校验；Agent 直接媒体写回同样生成回执，批量画布写入复用 `canvas_mutation_receipts` 原子幂等。

各份合同都只引用资源/版本/文档 revision 身份，不互相替代；任务、画布交付与账单结算分别核对，画布写回失败不改写已成立的任务交付事实。

## 当前存储位置

当前画布项目主要保存在浏览器本地 IndexedDB（统一经 `shared/lib/idb-store.ts` 的 `idb` 封装，每个逻辑 store 使用独立数据库 `<name>::<storeName>` 与 `kv` object store）。**硬切为账号隔离**（`scope` 为用户 ID 或 `guest`；团队功能不提供前端入口，不参与 scope 改写）。不兼容、不迁移旧 localforage 数据。

- 画布 / 素材 / 插件等 Zustand 状态：数据库 `mfncanvas::app_state`，经 `scopedIndexedDbStorage`，键形如 `mfncanvas:canvas_store:user:<scope>`。
- 图片 Blob：数据库 `mfncanvas::image_files`，键格式 `image:<scope>:<nanoid>`（亦作云端上传幂等键）。
- 视频/音频等媒体 Blob：数据库 `mfncanvas::media_files`，键格式 `<prefix>:<scope>:<nanoid>`（默认 `file:<scope>:<nanoid>`）。
- 云端真相源：`resource:{id}`（`/api/resources/{id}/file`）；用户上传与生成均硬切写入 Resource，不再新写 `server:`。
- 生图/生视频日志、工作流草稿、游客 Skill、图片预览：`mfncanvas::{image_generation_logs,image_generation_categories,video_generation_logs,creative_workflows,agent_skills,image_previews}`，经 `createScopedIdbStore` 以 `<scope>:<bareKey>` 前缀隔离。
- 画布 durable 文档（含 `tombstones`、pending mutation journal、确认基线）读写与跨标签串行写锁统一走 `features/canvas/services/local-document-store.ts` 与 `features/canvas/services/sync/*`（`idb` + `p-queue` + `navigator.locks` + epoch + 当前 `zod` schema 校验，scope 隔离 + 切号中止 + 损坏隔离备份）。
- **IDB 严格失败**：`idb-store` 的打开/读写/删除/事务失败一律抛出 `StorageError`，不再静默返回 `null`/假成功；仅显式可选 UI 偏好使用 `tryGet`/`trySet` 并由调用处提示降级。画布/素材持久化写入必须等待并传播错误：失败时保留 dirty/outbox 状态、不更新 `persisted` 基线并提示“本地保存失败/重试”；schema 解析失败保留恢复备份并可导出，不静默删除文档。

画布 JSON 不直接长期保存大体积 base64 图片或视频。图片节点、视频节点、助手图片和素材媒体只保存展示 URL、`storageKey` 和元信息，真实 Blob 通过 `storageKey` 读取。

## 本地优先、云端权威与同步语义

画布/素材采用**本地优先、云端权威**：本地写入先落盘成功，再以每账号 scope 的 outbox/journal 同步到云端；远端失败不回滚本地，本地未同步项必须可见、可重试、可撤销。

- **账号 scope 隔离**：IndexedDB 数据按 `guest` 或用户 ID 加前缀；切号前先刷出当前 scope 的防抖队列/持久化，旧账号队列保留在旧 scope，不与新账号合并；刷新页面按 scope 恢复本地草稿。
- **outbox / pending journal 与叶子路径字段级并发合并**：画布编辑记录为待同步 mutation（`mutationId`、`baseRevision`、叶子 ops、`prepared/localPrepared/rebaseSource` 基线、`repairCount/reconcileCount`），按账号串行执行。首次发送封存业务身份；未知结果（断线/超时/5xx）复用同一 `mutationId + baseRevision + operations` 重放，只刷新临时 `editProofs`；服务端明确拒绝并与远端重新合并产生不同请求时才换新 `mutationId/baseRevision`；409 `canvas_mutation_id_reused` 先核对云端结果再重新合并，不换键盲发。服务端 `PATCH /api/v1/canvas-projects/:id/operations` 升级为**叶子路径字段级并发合并**：非创建请求仍必填正整数 `baseRevision`，`patch_node` 强制要求完整 `Before` 基线校验，不再因 `baseRevision != currentRevision` 一刀切拒绝，而是在行锁保护下基于 `before/beforeValue` 将叶子补丁直接合并到最新文档——不同节点或同节点不同字段自动合并成功并递增 `revision`，仅同字段基线发生变化时才返回 `canvas_field_conflict`（旧 `canvas_revision_conflict` 客户端三路 rebase 逻辑保留兜底）。普通版本冲突自动合并有界（3 次），素材引用修复最多一次；只有不可合并、次数耗尽或落盘失败才 `conflict` 并保留原 journal 与 recovery 副本。回执只确认发送时的快照 A，期间新编辑 B 继续基于确认版本排队。页面文档（nodes/connections/chatSessions 等）以 `useCanvasStore` 为唯一事实来源，远端刷新/Agent 服务端写入直接驱动页面，不再由 React 局部副本回写覆盖 Store。
- **远删核实与恢复副本**：本地数值 `revision` 不代表已确认云端基线；远端快照列表缺项、无权限、单次 404 均不清理本地有内容项目。已确认基线项目缺项或 404 时必须再用 `GET /api/v1/canvas-projects/:id/sync-status` 核实，仅 `exists === false` 是明确远删事实；证据不足保留本地原稿、pending journal 与基线并标记 `conflict` 待核对。核实、备份与清理的异步回包每次返回后都重新校验账号 scope、会话 epoch 与令牌，并基于最新 store 项目、待同步 journal 与项目身份应用结果，禁止用请求前整包快照覆盖等待期间的新编辑、新项目或本地删除；缺项核实为存在/网络异常时保留原稿与 journal 待核对，本地已删除项目不复活。确认远删先可靠写入当前最新本地内容恢复副本（`mfncanvas:canvas-unverified-recovery:<id>` 及索引）和清理意图（`mfncanvas:canvas-remote-deletions`），全部写入成功并复核最新内容一致后才删除本地项目、journal 与基线；写失败禁止继续清理。真实 IndexedDB 使用单事务原子写恢复键与索引，非事务存储先写恢复键，索引写失败仍可经枚举恢复键发现并支持重试补齐索引；备份期间本地继续编辑时更新恢复副本但保留原稿与 journal 待核对，不用旧备份授权清理新内容。已确认远删的旧 ID 不自动复活；画布列表的“画布恢复副本”区域可导出压缩包或另存为新画布（新 ID）。
- **pending 可见**：画布列表/选择器只合并服务端当前分页结果 + 经同一关键词/排序过滤后的本地 pending 项，并显示“待同步”标记；不再把全部本地缓存无条件追加到列表。素材库与选择器登录后展示本地 pending 分组并支持重试；远端 total=0 时仍显示本地已保存素材，上传先 durable 写入 IDB 再更新列表，远端保存成功后才 invalidate 更新状态，失败保留本地并提示“本地已保存、云端同步失败”。
- **搜索/删除语义**：搜索/筛选只作用于服务端当前分页与经过相同条件的 pending 项，不把未命中本地缓存混入结果；批量删除只针对当前明确选中的可见 ID（或带确认的服务端 total 删除全部），不扩大删除范围；删除先写本地 tombstone/outbox，远端确认后再清理本地，失败保留可重试/撤销，不吞掉远端错误。
- **tombstone**：画布文档内的 `tombstones`（projects/nodes/connections/sessions/messages）保护已删除节点/连线不被三路合并复活；tombstones 必须显式存在，缺失或损坏视为旧/损坏文档直接拒绝恢复，按当前 schema 重建。
- **重连**：监听 `online` 与账号会话 ready 自动按指数退避重试待同步队列；`CanvasSyncPendingError` 表示本地已保存但云端待确认（死线约束调用方而非事务，不更改 mutation 身份、不提前解锁写者），界面提示“本地已保存、云端排队”而非失败回滚。
- **冲突恢复**：只有真实不可合并、自动修复/合并次数耗尽或本地落盘失败才保留 recovery 副本与差异提示，不允许以“最后写入覆盖”吞掉远端版本；只在确认无待同步 mutation 且 revision 匹配时更新本地已确认基线。普通 409 合并成功与媒体首次修复成功只排队/确认，不产生假冲突。

## 画布项目结构

每个画布项目是一个 `CanvasProject`（以 `web/src/shared/types/canvas.ts` 为准）：

```ts
type CanvasProject = {
  id: string;
  title: string;
  createdAt: string;
  updatedAt: string;
  revision?: number;
  remoteContentHash?: string;
  nodes: CanvasNodeData[];
  connections: CanvasConnection[];
  chatSessions: CanvasAssistantSession[];
  activeChatId: string | null;
  agentConfig: CanvasAgentConfig | null;
  autoTitlePending: boolean;
  pendingAgentRequest?: CanvasPendingAgentRequest;
  backgroundMode: "dots" | "lines" | "blank";
  connectionStyle?: "bezier" | "step" | "straight";
  showImageInfo: boolean;
  viewport: { x: number; y: number; k: number };
  sidePanel: { open: boolean; width: number };
  agentPanel: { open: boolean; width: number };
};
```

字段说明：

- `id`：画布项目 ID，当前前端生成。
- `title`：画布名称。
- `createdAt` / `updatedAt`：ISO 字符串。
- `revision`：云端版本；ops journal 的 `baseRevision` 来源。
- `remoteContentHash`：已核对的远端内容哈希，用于判断本地缓存是否干净。
- `nodes`：画布节点列表。
- `connections`：节点连线列表。
- `chatSessions` / `activeChatId`：右侧 Agent 会话与当前选中会话。
- `agentConfig` / `autoTitlePending` / `pendingAgentRequest`：Agent 配置、自动标题待办与待处理引用请求。
- `backgroundMode` / `connectionStyle` / `showImageInfo` / `viewport` / `sidePanel` / `agentPanel`：画布展示与面板状态（`connectionStyle` 为全栈一等字段，支持跨设备同步、公开分享保真与 `Ctrl+Z` 撤销/重做；`viewport` 仅本地视角，不触发脏内容版本递增）。
- **瞬态运行态分离与空白草稿延迟物化**：文件上传百分比（已彻底移除持久字段 `fileUploadProgress`）与在途生成任务轮询 `progress` 仅存在于前端纯内存按 `nodeId` 局部订阅 Store（不写入 `CanvasProject.nodes[]`、不触发 IndexedDB 与远端同步；后端 `document.go` 同步加装写前瞬态剥离守卫，并严格保留 `taskId`/`status`/`startedAt`/`taskUpdatedAt` 供刷新恢复与三方合并裁决）。空白新建画布走唯一 `createProject` 入口先进入纯内存草稿（10 条 LRU + 切号清理 + `history.state` 刷新防 404），首次产生实质编辑后原子物化入库并同步云端。
- **单节点错误隔离、按需同步故障浮层与全栈诊断上报**：每个画布节点由 `<CanvasNodeErrorBoundary>` 独立隔离（原位故障卡支持重试重建/删除坏节点且不吞 `isChunkLoadError`）；顶栏同步图标常态仅做不可点击的极简状态展示与 Hover 提示，仅在离线、保存/上传失败或云端冲突时允许点击展开紧凑故障浮层（`<CanvasSyncIssuePopoverContent>`），按需提供重试、冲突态「备份并采用云端最新」/ZIP 备份安全逃生及低调脱敏诊断上报入口（`POST /api/v1/diagnostics/client-reports` 落库 `client_diagnostic_reports` 表、计算故障聚合 `fingerprint`、7 天自动定时清理，管理员于 `/admin/logs`「客户端诊断」视图按指纹聚合排查）。

## 远端同步合同（L3）

登录后由 `user-data-sync` 按账号 scope 建立会话：`GET /api/v1/user-data/snapshot` 建基线；之后打开/刷新走 `GET /api/v1/canvas-projects/:id`（ETag/304）。编辑入 scoped journal/outbox；保存顺序为媒体 ensure → 素材 upsert → `PATCH /api/v1/canvas-projects/:id/operations`（行锁内叶子路径字段级并发合并 + 递增 `revision` + `mutationId` 幂等回执，仅同字段基线冲突返回 `canvas_field_conflict`）。`create_canvas.patch` 仅白名单字段，不含 `createdAt`/`updatedAt`，`viewport` 等纯展示字段不写云端。存在 pending journal 时打开/刷新画布仍会拉取远端并与本地编辑三路合并，不会用本地旧副本覆盖服务端新增节点。纯合并/最新候选与恢复内容一致性规则位于 `services/sync/hydrate.ts`；恢复副本与索引持久化位于 `services/sync/recovery.ts`；远删核实与清理意图位于 `services/sync/remote-delete.ts`；确认远删的统一备份/复核/清理流程位于 `services/sync/remote-delete-apply.ts`。

### 素材强删（`purge=true`）与画布自动断链修复

- 个人素材删除（`DELETE /api/v1/assets/:id`、`POST /api/v1/assets/batch-delete`）默认 `purge=false` 受 `AssetUseGuard` 画布/历史引用保护（命中返回 `asset_in_use`）；支持显式传入 **`purge=true` 二次确认强删**：跳过画布/历史引用拦截（仍严格保护官方素材、跨用户资源与在途生成任务），在配额锁 → 账号写锁 → 素材行 → 资源行单事务内立即删除素材与不再被非画布实体引用的 `resources` 行并投递物理删除 outbox，提交后失效容量缓存**秒级释放存储配额**。
- 画布加载`GET /api/v1/canvas-projects/:id` **不在内存改写 DB 原文**（已移除 `RepairPurgedCanvasMediaOnLoad`）；当素材被强删后，仅在画布保存/同步（`RepairPurgedCanvasMediaOnSave`）时自动温和检测已从 `resources` 彻底删除的断链媒体引用，剥离失效资源引用（含主媒体、`videoPreview`/`imageRotation`、`mediaVersions`）并重置受影响节点的任务绑定，既保证 `GET` 后的 `patch_node` 基于原文零 409 冲突，又确保保存时彻底清理断链。

### 媒体身份、素材登记与绑定

- **稳定资源身份**（`web/src/features/canvas/lib/canvas-node-asset.ts`）：媒体节点主身份优先取 `metadata.storageKey`、`metadata.resourceKey`，其次主内容 URL；`resource:<id>`、`/api/resources/<id>/file` 与本地待上传 key（`image:`/`file:`/`video:`/`audio:`/`asset-media:`/`generation-*:`）为稳定键；`http(s)` 地址移除签名/时效/凭证类易变 query 并排序其余参数，签名刷新或位置变化不改变身份、不触发换绑/重复登记；`blob:`/`data:` 仅为临时预览，不构成身份且不会登记为正式素材；文本节点正文不参与媒体身份解析。封面 `coverUrl` 不参与主媒体身份。
- **同任务多输出**：生成节点按 `taskId + outputIndex`（输出序号只读取交付回执/`imageLayer`/显式输出元数据，缺失按输出 0，不再解析节点 ID 的 `-result-<index>` 后缀）匹配或登记素材，不跨输出借用；生成路径（图片单图/多图/批量、视频、音频）会显式写入 `metadata.taskId` 与 `metadata.outputIndex`，登记草稿写入 `taskId`/`outputIndex`，资源键记录归一化身份。服务端按账号 + 规范主资源身份 + 任务/输出元数据幂等登记，节点 ID 后缀不参与身份，双标签并发只返回一份素材。
- **绑定策略**（`web/src/features/canvas/lib/canvas-media-asset-policy.ts`）：统一输出 `matched/unloaded/missing/mismatched/deleted/pending_materialization` 六类事实。显式 `assetId` 本地索引未加载时先返回 `unloaded` 等待核实（保留声明，不清空、不换绑、不登记）；按资源键复用既有素材；临时预览返回 `keep-unstable-preview`；墓碑（显式 ID、候选素材 ID、任务输出 ID、资源键或 `resource:<id>`）一律 `deleted` 阻断，不复活；登记与批量绑定共用同一策略结论。
- **同步/恢复预检**（`user-data-sync-pipeline.ts`、`user-data-sync-canvas.ts`）：同步、远端拉取与恢复在 `bindNodes` 前先收集显式素材 ID 与稳定资源键；显式 ID 经素材批量接口加载，资源键经 `POST /api/v1/assets/by-resource-keys` 批量精确查询（替代无上限串行分页扫描）并合并到当前账号素材索引，再由同一策略绑定；预检未完成的资源键禁止自动补建，避免重复 asset。服务端登记命中账号内既有规范素材时，本地改用服务端返回的规范素材并改写画布节点 `assetId`。仅本地新上传/手动/生成路径可直接补建素材，临时预览、远端恢复与同步不补建。恢复/拉取使用 `allowRegister: false` 仅表示禁止补建，匹配到既有素材仍会正常绑定。
- **账号隔离与幂等**：绑定服务墓碑缓存按账号 scope 隔离，切号后不读取其他账号墓碑；同账号切回原 scope 后原缓存不丢失。拖动位置变化、签名刷新、重复绑定均不重复登记或换绑。已移除无调用方的 `repairProjectMedia` 入口。

### 编辑租约（lease）

- 节点编辑租约按 `(owner_key, canvas_id, node_id)` 唯一持有，节点级同一时刻只有一条有效租约；同节点的标题、文本节点 `content/richText` 与提示词 `prompt/composerContent/generationSpec.prompt` 共享同一份租约，纯移动、尺寸、连线和任务进度不受文本租约阻塞。旧 `field` 维度列/主键/DTO 与字段级冲突函数已硬切删除，携带 `field` 的请求按未知字段拒绝。
- 申请/续期/释放租约在父画布写锁与账号锁（固定顺序 owner → canvas）内完成：acquire 新授予使用新 token，活跃租约只认可同一 `sessionId + token`，续期保持 token 并延长 30 秒；过期、错误持有者或同节点重复 editProofs 明确拒绝；写入 proof 先查已提交回执再校验租约与版本，临时凭证失效可按原业务身份重取重放。`sync-status` 列表只投影 `nodeId/sessionId/expiresAt`，凭证只返回给 acquire/renew 持有者。租约 API：`POST /api/v1/canvas-projects/:id/edit-lease`。
- 租约通知与锁成本：acquire 新建/接管与 release 在事务提交后立即广播 `invalidate`；纯 renew 与同持有者续期沿用 RPC 仅返回新 `expiresAt`，实时通知按房间合并为最多每 15 秒一次，不产生每次续期广播。租约事务不再对 `canvas_projects` 执行 `revision = revision` 空更新，PostgreSQL 保持 owner 事务级 advisory lock 与画布行锁。`sync-status`、实时房间心跳、画布访问校验与 `CanvasProjectExists` 只查询 `owner_key/id/revision/时间/删除标记` 轻量列，不读取 `project_data`。前端续期心跳仍保持约 5 秒（TTL 30 秒），续期已无广播与空更新放大。
- 素材反向引用守卫按目标 asset/resource 令牌启用保守快速路径：常见小批量安全 ASCII ID 且文档不含 `\u` 时，未命中目标令牌的有效文档只做 JSON 有效性校验并跳过完整解析；命中、含转义、非对象或损坏文档仍完整解析并 fail-closed；令牌不安全或超过 64 个时回退全量解析。画布保存校验 `CanvasMediaAssetReferences` 单次解析同时提取活动媒体引用与全文档资源 ID。
- `sync-status` 增加 `agent: {runId,status,cleanupPending} | null` 可选只读投影（无 Agent 模块或无活动时为 `null`，查询故障与空闲分离）；删除画布等高影响操作在服务端事务内重新检查活跃 Agent 活动并与 Agent 启动共享 owner→canvas 锁，命中返回 `canvas_agent_busy` 与活动摘要；动画/任务编辑不因活动状态被阻止。

### 限流

- 画布写路由（lease、operations、rename、delete、share 创建/轮换等）接入 Redis GCRA 限流，按 `owner + 路由族`（lease/write/rename/delete/share）分键并覆盖项目维度，避免跨画布绕过总量。
- 限流基础设施不可用时写接口 **fail-closed** 返回 503（读接口可选降级），不提供进程内兜底；429 响应统一设置 `Retry-After` 秒数头并符合顶层 `reason=rate_limited` 错误信封。

### 实时协作

- WebSocket 实时通道强制使用 Redis，房间键 `ownerKey+canvasId`；握手必须携带同源 `Origin`（拒绝空 Origin）；长连接在心跳/事件循环中复查会话是否已撤销/用户禁用，失效则主动关闭。
- 实时事件为可丢弃的协作提示，最终一致性仍由 ops 写入 + revision CAS 保证；多实例广播经 Redis，不依赖进程内状态。

### 公开分享

- 创建/轮换/停止分享：`POST|DELETE /api/v1/canvas-projects/:id/share`；分享记录保存 `token_hash` 与加密 `token_cipher`，`(owner_key, project_id)` 唯一，`enabled` 与 `expires_at` 同时校验。
- 匿名只读访问 `GET /api/public/canvas-shares/:token` 返回白名单投影（不含私有字段/凭据/编辑能力），失效/过期/轮换/删除后返回统一错误 reason；媒体经 `GET|HEAD /api/public/canvas-shares/:token/resources/:resourceId/file` 读取并带 `Referrer-Policy: no-referrer` 与 `nosniff`；资源按白名单校验归属分享画布引用的资源，不暴露任意用户资源。
- 团队功能仅保留后端 `internal/modules/billing/team` 骨架与单测，未挂载路由/前端入口。旧 `/api/v1/canvas/projects/...` 已硬切移除。

## 节点结构

每个节点是一个 `CanvasNodeData`：

```ts
type CanvasNodeData = {
  id: string;
  type:
    | "image"
    | "panorama"
    | "text"
    | "note"
    | "character"
    | "product"
    | "config"
    | "video"
    | "audio"
    | "director"
    | "group"
    | "colorgrade"
    | "media-conversion";
  title: string;
  position: { x: number; y: number };
  width: number;
  height: number;
  metadata?: CanvasNodeMetadata;
};
```

通用字段：

- `id`：节点 ID。
- `type`：13 类内置节点类型：`image`（图片）、`panorama`（全景图）、`text`（文本）、`note`（便笺）、`character`（角色卡）、`product`（商品卡）、`config`（生成配置）、`video`（视频）、`audio`（音频）、`director`（导演台）、`group`（分组/堆叠/图片组）、`colorgrade`（调色）、`media-conversion`（图像预处理）。
- `title`：节点标题。
- `position`：画布世界坐标，不是屏幕坐标。
- `width` / `height`：画布世界坐标下的节点尺寸。
- `metadata`：节点内容和业务状态，完整字段以 `CanvasNodeMetadata` 类型为准。

`metadata` 常用字段（按用途分组，完整字段见 `web/src/shared/types/canvas.ts`）：

- 展示与状态：`content`、`previewContent`、`richText`（Tiptap 结构化文档）、`textFormat`（`plain | markdown`，默认纯文本）、`prompt`、`status`（`idle | success | loading | stopping | stopped | error`）、`errorDetails`、`generationFailure`、`fontSize`、`locked`（布尔，锁定保护）。
- 生成配置与合同：`generationSpec`（规范生成合同，含版本/模式/提示词/模型/参数/引用绑定）、`inputSnapshot`、`generationMode`、`generationType`、`model`、`channelId`、`logicalModelId`、`size`、`quality`、`imageResolution`、`imageParameters`、`transparentBackground`、`imageOutputFormat`、`count`、`seconds`、`vquality`、`mode`、`negativePrompt`、`generateAudio`、`watermark`、`audioVoice`/`audioFormat`/`audioSpeed`/`audioInstructions`/`audioMode`/`audioVoiceBindings`、`references`、`firstFrameNodeId`/`lastFrameNodeId`、`videoReferenceMode`、`cameraControl`。
- 任务追踪与交付：`taskId` 是**唯一任务/结果 ID**（轮询、恢复与素材归属只读该字段）；`outputIndex`（显式输出序号，素材身份/物化按 `taskId + outputIndex` 精确匹配，不再从节点 ID 后缀推断）；`deliveryReceipt`（统一交付回执，按物化结果/目标/交付意图独立去重）；`clientTaskId` 为客户端占位 ID；`taskBackend` 为 `"account" | "workflow"`；另有 `startedAt`、`progress`、`taskUpdatedAt`、`generationEffectKeys`。
- 媒体与版本：`storageKey`、`mimeType`、`bytes`、`naturalWidth`/`naturalHeight`、`durationMs`、`hasAudio`、`waveform`、`imageRotation`、`mediaRecipe`（原件与本地/AI 配方步骤，AI 步骤只记录已保存产物）、`mediaVersions`（节点内最近 30 条版本展示投影）、`mediaVersionArchive`（本地裁剪超过 30 条时暂存的早期版本，版本弹窗登记到服务端后按服务端权威编号回写并清理暂存）、`currentMediaVersionId`、`currentMediaCandidateIndex`（版本候选当前下标）、`assetId`、`assetCategory`、`assetTags`、`originalFileName`。服务端版本表为完整历史权威来源；**媒体版本强归属前提**：`POST /api/v1/canvas-projects/:id/versions` 强制要求父 `canvas_projects`、目标节点与父版本均已存在且归属当前用户（否则直接返回 404/409 拒写且绝不落库、不扣配额，已彻底删除 `pending_reason` 列与 `canvas_version_pending` 状态；前端登记版本前先确保画布建库保存，再按父→子拓扑序提交）。
- 画布结构：`isBatchRoot`、`batchRootId`、`batchChildIds`、`primaryImageId`、`imageBatchExpanded`、`groupId`、`collapsed`（`group` 折叠态，折叠为 56px 紧凑卡片并隐藏子节点/连线，不删数据）、`accentColor`（`group` 7 色语义背板：`blue | green | violet | amber | rose | teal | slate`）、`expandedHeight`（折叠前展开高度）、`copiedFromNodeId`、`generationResultPlacement`。
- 其他领域：`directorProject`、`panoramaProjection`、`workflowKind`、`imageLayerGroup`/`imageLayer`、`mask`（区域标注持久化的蒙版 `storageKey`）、`videoDraft`/`videoDraftStage`（`draft_generating | draft_ready | final_generating | final_ready`）/`videoDraftSourceTaskId`/`videoDraftResolution`（样片升成片分辨率）/`videoDraftError`（升成片失败摘要）/`videoDraftReferenceOnly`（仅参考素材无提示词样片标记）等。

不同节点的使用方式：

- 图片节点：`content` 是当前可展示的图片 URL，通常是 `blob:` URL 或 `/api/resources/{id}/file`；`storageKey` 指向本地图片 Blob 或 `resource:{id}`；`naturalWidth/naturalHeight/bytes/mimeType` 保存原图信息。
- 视频节点：`content` 是当前可播放的视频 URL；`storageKey` 指向本地/云端媒体；`bytes/mimeType/durationMs/hasAudio` 保存文件信息；`videoDraft` 标记草稿样片，`videoDraftStage` 记录样片/成片生命周期阶段（`draft_generating | draft_ready | final_generating | final_ready`），`videoDraftSourceTaskId` 指向源样片任务，`videoDraftResolution` 记录升成片选定分辨率，`videoDraftError` 记录升成片失败回滚后的错误摘要，`videoDraftReferenceOnly` 标记仅参考素材样片模式。
- 文本节点：`content` 保存纯文本正文（权威文本）；`richText` 保存 Tiptap JSON 富文本结构，行内编辑、生成写回或 Agent 更新正文时清空；`textFormat` 为 `markdown` 时按 Markdown 排版展示；`fontSize` 保存字号基准并随节点尺寸缩放；`prompt/status/errorDetails` 保存生成状态。公开分享白名单保留 `content`、`richText`、`textFormat`、`fontSize`。
- 生成配置节点：`generationMode/model/size/count/references` 保存生成配置；`generationMode` 可选择文本、图片、视频或音频；上游输入通过 `connections` 计算。
- 图片组节点：根节点用 `isBatchRoot/batchChildIds/primaryImageId/imageBatchExpanded` 记录批量生成结果；子图节点用 `batchRootId` 指回根节点。

## 连线结构

每条连线是一个 `CanvasConnection`：

```ts
type CanvasConnection = {
  id: string;
  fromNodeId: string;
  toNodeId: string;
  referenceOrder?: number;
};
```

连线只保存节点 ID（可选 `referenceOrder` 表示参考顺序），不保存端口坐标。渲染时根据节点位置和尺寸计算路径。

删除节点时会同步删除以该节点为起点或终点的连线。删除图片组根节点时，会把对应子节点一起删除。

### 编辑删除、锁定、历史与依赖重算规则

- **删除命令与 UI 清理**：`CanvasEditor.deleteNodes`/删除工具返回实际删除集合（包含批次成员与组闭包）；键盘 `Delete/Backspace`、右键菜单、悬浮工具栏、选择工具栏与清空画布统一调用同一命令。成功提交后 UI 按实际删除集合清空选区、连线选择、所有关联浮层/预览/编辑/裁剪/区域标注/涂鸦标注/解码/视频处理/版本对话框与上下文菜单，并触发媒体引用回收；锁定、历史暂停或提交失败时返回空回执，不提前清理界面。
- **服务端文档规则**（`internal/modules/canvas/document/document.go`）：`metadata.locked` 必须是 JSON 布尔，损坏的非布尔值按锁定处理；锁定节点只允许仅将 `metadata.locked` 置为布尔 `false` 的解锁补丁，删除、普通字段补丁与任务回写都被 409 拒绝。删除引用时按整批操作后的最终删除节点集合判断依赖：同一批共同删除引用者与被引用者不受输入顺序影响，单删仍被节点引用契约任一删除保护字段（首尾帧、参考音频、参考列表、图层、生成绑定、配音绑定、截帧/派生来源、结构分组/批次、导演工程引用与提示词 `@[node:<id>]` 提及）引用的来源返回字段冲突；`copiedFromNodeId` 仅作溯源，不阻止删除（区域标注蒙版以节点自身的 `metadata.mask` 持久化，不再使用独立蒙版节点引用）。
- **节点引用契约**（`internal/modules/canvas/contract/node_references.go`，由 `go generate ./internal/modules/canvas/contract` 写入 `web/src/features/canvas/lib/generation-contract.generated.ts` 的 `NODE_REFERENCE_FIELDS`/`NODE_REFERENCE_MENTION_PATTERN`）：字段清单声明路径、形态与用途（`blocksDelete`/`dependsOn`），服务端删除校验与前端撤销/重做保护、依赖上游排序共用同一清单及 `internal/modules/canvas/contract/testdata/node_reference_cases.json` 跨端样例；覆盖单值引用（`firstFrameNodeId`/`lastFrameNodeId`/`referenceAudioNodeId`/`videoFrameSourceNodeId`/`groupId`/`batchRootId`/`primaryImageId`/`videoEnhance.sourceNodeId`/`videoDepth.sourceNodeId`/`layerDecomposition.sourceNodeId`/`imageLayerWorkflow.sourceNodeId`/`experimentalLayerPlan.sourceNodeId`）、列表引用（`references`/`batchChildIds`）、结构化对象引用（`imageLayerGroup.layers[].nodeId`、`generationSpec.referenceBindings[].nodeId`、`audioVoiceBindings[].characterNodeId/audioNodeId`、`experimentalLayerPlan.requests[].nodeId`）、提示词提及（`prompt`/`composerContent`/`generationSpec.prompt`）与导演工程 JSON 深引用（`directorProject`）。
- **交付保护**：已交付的媒体结果遇到目标锁定、换源（任务归属变化）或目标删除时，保留真实交付回执（`deliveryReceipt`）、媒体字段与物化事实作为可恢复结果，不覆盖目标节点、不新建任务、不重复扣费；解锁或恢复目标后可按原任务补写（Agent 写回与对账复用同一判断）。
- **配置/提示词历史**：作者提示词写入（含配置节点组装提示词）使用 `author-input` 来源按 `节点 ID + 字段` 分组，连续输入合并为一组撤销；任务、远端与 Agent 回写不污染作者历史。增量历史最多保留 50 组；新动作清空未来栈（包括连续输入抵消为无变化）；历史淘汰、未来栈清空、撤销/重做与页面卸载会复核资源键，当前节点、其他项目、素材库以及仍存在的前/后栈引用都受保护。
- **媒体替换**：上传替换与素材替换先清理旧 `taskId/clientTaskId/taskBackend`、`assetId`、`deliveryReceipt`、`generationEffectKeys`、`inputSnapshot`、预览/旋转/字幕/波形/视频处理/图层派生与批次字段等残留，再写入新媒体字段并按版本登记旧媒体；撤销替换可恢复旧媒体且新旧版本都不被提前清理。
- **依赖重算与失败重试**：`generationRunAdmission` 区分失败重试（仅 `error/stopped` 且可重试）与主动重算（成功节点可按当前输入重算），共用同一生成执行器。依赖重算只按真实任务回执统计提交、恢复、跳过、失败、取消；上游必须产生新的可用结果（新任务或新媒体）后才推进下游，配置/分组等非结果节点不作为阻断上游；环路、锁定、失败、取消与结果未就绪分别提示，不把被跳过的节点计入提交数。执行器原位替换清空当前 `content/storageKey` 前在运行内存保存旧媒体快照并保留版本历史（`mediaVersions`），失败、取消、停止及异步终态失败时恢复旧媒体可见（节点保留 `error/stopped` 状态与失败信息），用户仍可通过媒体版本回看或切换旧结果。
- **服务端整画布历史快照、复制与分享克隆**：
  - `canvas_snapshots` 表按画布保存定时历史快照（5 分钟节流、每画布最多保留 20 条，回滚与断链修复前强留 `before_restore` / `before_resource_repair` 前置快照，不占前端可见结构化配额，画布硬删时同事务级联清理）；对应接口 `GET /api/v1/canvas-projects/:id/history`、`GET /api/v1/canvas-projects/:id/history/:snapshotId` 与 `POST /api/v1/canvas-projects/:id/history/:snapshotId/restore`（要求 `expectedRevision` 乐观锁，回滚时自动调用 `RepairPurgedCanvasMediaOnSave` 剥离已强删断链媒体）。
  - 同账号复制项目走 `POST /api/v1/canvas-projects/:id/duplicate`（剥离在途运行态、共享同账号只读 `ready` 媒体引用）；公开分享跨账号深克隆走 `POST /api/v1/canvas-shares/:token/clone`（事务外将白名单媒体流式复制到接收方存储空间生成独立新 `resourceId`，失败零孤儿清理，重写全部 URL/`storageKey` 并剥离源账号敏感与运行态字段）。
  - 前后端确定性布局引擎统一为 `internal/shared/canvaslayout` 与 `web/src/features/canvas/lib/canvas-layout.ts`（支持 `auto/flow/byType/row/column/grid` 6 种模式），通过 `testdata/canvas-layout/golden_cases.json` 双端黄金用例防漂移。

## 助手会话结构

助手会话保存在画布项目内，按 `provider` 严格区分为 **API 模式** 与 **Codex 本地模式** 的判别联合类型（已彻底移除旧的 `protocolMessages`、`contextCheckpoint`、`questions` 与消息顶层 `reasoning` 等废弃字段；完整定义见 `web/src/shared/types/canvas.ts`）：

```ts
type CanvasAssistantSessionBase = {
  id: string;
  title: string;
  messages: CanvasAssistantMessage[];
  activeSkills?: CanvasAgentSkillSelection[];
  createdAt: string;
  updatedAt: string;
};

type ApiCanvasAssistantSession = CanvasAssistantSessionBase & {
  provider: "api";
  uiSchema: 2;
  runId?: string;
  lastEventSeq?: number;
  thinkingLevel?: string;
  contextUsage?: ApiCanvasAgentContextUsageState;
  retryContexts?: Record<string, CanvasAgentRetryContext>;
};

type CodexCanvasAssistantSession = CanvasAssistantSessionBase & {
  provider: "codex";
  codexThreadId?: string;
  codexServiceId?: string;
  codexModel?: string;
  codexEffort?: string;
  agentState?: CanvasAgentState;
  contextUsage?: CanvasAgentContextUsage;
};

type CanvasAssistantSession = ApiCanvasAssistantSession | CodexCanvasAssistantSession;
```

- 删除或清空助手会话后前端一律生成全新 UUID `id`（服务端永久保留已删会话墓碑并 409 拒绝复用旧 `conversation_id`）。
- API 模式的 `contextUsage` 是双范围用量快照状态：`{ modelInput?: { sequence, payload }, session?: { sequence, payload } }`，每个 `payload` 都使用 `schemaVersion=1` 的新契约（`model_input` 或 `session` 范围，`available` / `invalidated` 状态）；七类固定为 `system_prompt`、`skills`、`tools`、`conversation`、`canvas_context`、`memory`、`other`，损坏或旧格式字段在本地规范化时丢弃，不保留旧单段回退。Codex 本地会话仍使用自己的 `{ tokens, contextWindow?, threadId? }`，不与 API 快照混用。

消息结构（思考过程按事件顺序存储在 `activityTimeline` 片段中，结构化提问走独立的等待调用 `waitingCall`，不含旧 `questions` 或顶层 `reasoning` 字段）：

```ts
type CanvasAssistantMessage = {
  id: string;
  role: "user" | "assistant";
  text: string;
  suggestions?: string[];
  status?: "thinking" | "running" | "waiting" | "success" | "error";
  activity?: string;
  streamProgress?: Record<string, { text?: boolean; reasoning?: boolean }>;
  activityTimeline?: Array<
    | { kind: "reasoning"; id: string; text: string }
    | { kind: "tool"; id: string; callId: string }
  >;
  runId?: string;
  waitingCall?: CanvasAgentWaitingCall;
  references?: CanvasAssistantReference[];
  images?: CanvasAssistantImage[];
  skills?: CanvasAgentSkillSelection[];
  skillsSelected?: boolean;
  toolEvents?: CanvasAgentToolEvent[];
  memoryUpdates?: CanvasAgentMemoryUpdate[];
  protocolIssues?: CanvasAgentProtocolIssue[];
  diagnosticId?: string;
};

type CanvasAssistantImage = {
  id: string;
  dataUrl: string;
  storageKey?: string;
  prompt: string;
  source?: "asset" | "library";
};
```

图片引用和助手生成图片也遵循同一套图片存储规则：

- `dataUrl` 当前为 `blob:` URL 或云端资源地址；`storageKey` 存在时，以 `storageKey` 为准读取媒体 Blob。
- 发送到 AI 接口前，如果接口需要 base64，会通过 `imageToDataUrl` 临时把 Blob URL 转成 data URL。

## 图片写入流程

所有新增图片应通过 `uploadImage(input, options)` 写入（`web/src/shared/media/image-storage.ts`）：

1. 传入 `Blob` 或 data URL。
2. 内部转成 `Blob`。
3. 生成 `storageKey`，格式为 `image:<scope>:<nanoid>`（`scope` 为当前账号或 `guest`）。
4. 把 Blob 写入 `image_files`（随后可由账号同步上传为云端 Resource）。
5. 创建 `blob:` URL，并缓存在内存 `objectUrls`。
6. 读取图片宽高，返回：

```ts
type UploadedImage = {
  url: string;
  storageKey: string;
  width: number;
  height: number;
  bytes: number;
  mimeType: string;
};
```

图片节点会通过 `imageMetadata(image)` 写入：

```ts
{
  content: image.url,
  storageKey: image.storageKey,
  status: "success",
  naturalWidth: image.width,
  naturalHeight: image.height,
  bytes: image.bytes,
  mimeType: image.mimeType
}
```

因此，`content` 只适合当前浏览器会话展示，不能作为长期文件标识；长期标识是 `storageKey`（云端资源为 `resource:{id}`）。

## 图片读取与恢复

打开画布时按账号 scope 读取已有的媒体引用并补水：

- 图片节点/助手消息/素材有 `storageKey`：通过 `resolveImageUrl(storageKey, fallback)` 读取本地 Blob 或资源访问解析地址，生成可展示 URL；云端资源统一使用 `resource:{id}`。
- 云端资源地址通过 `shared/api/client.ts` 获取（Cookie 认证）或经 `/api/v1/resources/access` 批量解析签名地址。
- 本项目不迁移旧 localforage/旧 localStorage/旧无 scope 数据，也不保留旧字段回填兼容；开发环境或升级后按 [本地开发](local-development.md) 的五步流程重置数据库与浏览器站点数据。

## 图片移除和清理

图片不是在删除节点时立即按节点逐张删除，而是做引用清理：

1. 删除节点、清空画布、删除画布、删除素材、删除助手会话时，会触发引用清理（`cleanupUnusedImages` / `cleanupUnusedMedia`）。
2. 清理会收集当前仍被画布项目、素材和额外传入数据引用的所有 `storageKey`。
3. 遍历 `image_files` / `media_files` 中的全部记录。
4. 不在引用集合里的记录会被删除。
5. 删除时会同时 `URL.revokeObjectURL`，并从内存缓存 `objectUrls` 移除。

这套方式可以避免同一张图片被画布、素材或助手同时引用时误删。

### 画布立即物理硬删与媒体版本即时回收

- **立即物理硬删（无 7 天软删保留）**：单删与批量删除画布已硬切为统一入口 `deleteCanvasProjectsHard`，不再走 7 天软删除保留期。
- **单事务原子清理与配额即时释放**：删除在配额锁（`WithQuota`）→ 账号锁（`LockCanvasOwnerTx`）→ 画布行锁单事务内原子完成：
  1. 校验编辑租约与活跃 Agent 活动（命中活跃 Agent 返回 `canvas_agent_busy`），随后级联物理清理该画布的全部 Agent 数据；
  2. 提取画布文档正文与 `canvas_media_versions`（主媒体/候选/生成配置/输入快照/回执）中的全部资源候选；
  3. 物理删除该画布的 `canvas_media_versions`、`canvas_media_version_counters`、`canvas_projects` 及反向引用记录；
  4. 调用 `storage.ReleaseUnreferencedResourcesTx` 在同一事务复核其他画布、素材、任务与历史/候选引用：仅对确实无其他引用的原件立即软删资源行并投递 `resource_deletion_jobs` outbox（共享同一对象身份的其他资源行只释放本次引用，不重复登记对象删除）；任一步失败整体回滚。
- **账单与配额兜底**：对象字节由 storage 删除 worker 在事务外按退避重试清理。后台 `canvas-project-cleanup` 调度器仅保留用于清理历史遗留软删画布行以及定期清理过期归档素材。

## 13 基础节点与角色卡 / 商品卡 / 便笺 / 堆叠数据结构

画布节点已正式升级为 **13 基础节点**（`image`、`panorama`、`text`、`note`、`character`、`product`、`config`、`video`、`audio`、`colorgrade`、`media-conversion`、`director`、`group`），物理移除旧的 `text + workflowKind="character"` 变体双轨：

- **`note`（便笺节点，默认 `260×220`，双向禁连线 `CanSource=false`、`CanTarget=false`）**：`metadata.content` 保存纯文本、`metadata.accentColor` 保存 7 色双主题纸感语义色板（`amber` / `green` / `blue` / `rose` / `violet` / `teal` / `slate`，默认 `amber`）、`metadata.fontSize` 保存 4 档字号（`13` / `15`〔默认〕 / `18` / `22`），支持画布原地点击即写与一键无损升级为 `text` 节点。
- **`group`（分组与多节点堆叠）**：通过 `metadata.groupKind`（`"frame"` 默认逻辑分组 | `"stack"` 多节点堆叠）区分形态；堆叠容器继续复用既有 `metadata.groupId` 单源归属，成员使用 `metadata.stackOrder` 记录有序叠放序号，无需维护双轨 `children[]` 数组。公开分享（`canvas_share.go`）透传 `groupKind`、`stackOrder`、`groupFolderStyle` 供只读渲染。
- **`character`（角色卡，默认 `280×360`，纯源锚点 `CanTarget=false`）**：`metadata.characterCard` 持久化角色档案、多套服装定妆照（`outfits[]`，每套含 `storageKey`/`previewUrl`/`prompt`）、`selectedOutfitId` 与可选个人音色绑定（`voiceId`/`voiceSampleResourceKey`），连线至下游图片/全景/视频/导演台/配置/文本/调色/预处理/音频节点时同时注入当前服装参考图与编译锁定提示词（`pairedText`）。
- **`product`（商品卡，默认 `280×360`，纯源锚点 `CanTarget=false`，禁连音频）**：`metadata.productCard` 持久化 1–5 张多角度商品实拍图（含 `angle="cutout"` 透明主体槽位）、`activeImageIds`、`visualAnchor`、`verifiedSpecs`、`sellingPoints` 与 `avoidClaims`；连线至下游视觉/视频节点时按主图优先顺序注入勾选图与结构化锁定提示词，连线至文本节点时按需提供完整商品档案上下文。
- **卡库快照、分享脱敏与资源扫描**：节点经 `metadata.sourceCardId` / `sourceCardRevision` / `cardSyncPolicy`（默认 `pinned`）与 `character_cards`/`product_cards` 独立表弱关联；公开分享（`canvas_share.go`）剥离 `sourceCardId` 与全部嵌套 `storageKey`/`voiceSampleResourceKey`，仅投影公开分享访问 URL 供只读展示，跨账号克隆经 `RewriteResourceIDsInAny` 自动重绑并跳过单图断链；前端 `collectCanvasMediaReferenceSets` 完整扫描嵌套卡片图片与音色资源键。
