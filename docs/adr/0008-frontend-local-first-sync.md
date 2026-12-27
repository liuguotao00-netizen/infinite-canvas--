# ADR 0008：前端本地优先同步与待同步可见性

## 背景
画布与素材是高频本地创作数据。原先远端分页数据直接灌入全局缓存、本地缓存与远端列表混用、云端失败会丢失本地状态或假成功、上传先刷新再保存产生竞态、删除范围可能扩大，用户无法区分“本地已保存”与“云端已确认”。同时前端运行时通过字符串桥隐式注册服务，生成操作缺少稳定键，切号失败可能假装成功，工作台删除历史会把“隐藏任务”和“取消运行”混为一谈，AI 创建工作流草稿缺少可跨设备取回的期限。需要建立本地优先但云端可收敛的同步语义，并保证未同步内容可见、可重试、可恢复，且各域边界与账号隔离明确。

## 决策

### 1. 本地优先、云端权威
- 所有画布/素材写入先 durable 落本地 IndexedDB，成功后才更新 UI；随后在后台通过每账号 scope 的 outbox/journal 同步云端。云端失败不回滚本地，保留待同步队列并明确提示“本地已保存、云端排队/同步失败”。
- 云端是跨设备权威版本：以 `revision`/`mutationId` 与服务端 CAS 收敛；本地已确认基线只在云端确认且无待同步 mutation 时更新。`viewport` 等纯展示字段只存本地，不写云端。

### 2. 账号 scope 隔离与硬切
- IndexedDB 所有键按 `scope`（`guest` 或用户 ID）隔离；切号前先 flush 当前 scope 防抖队列与持久化，旧账号队列保留在旧 scope，不与新账号合并；刷新页面按 scope 恢复草稿。
- 不兼容旧 localForage/旧 metadata/旧模型配置字段：直接按当前 `zod` schema 重建；schema 无效或 journal 损坏时写入恢复备份并可导出，不静默迁移或删除唯一副本。

### 3. IDB 严格失败
- `shared/lib/idb-store.ts` 的 open/put/delete/transaction 失败一律抛出 `StorageError`，不再 fallback 返回 `null` 或假成功。
- 画布文档、素材、生成历史、pending journal 的写入必须等待并传播错误：保持 dirty/outbox，不更新 `persisted` 基线，界面显示“本地保存失败/重试”。
- 仅显式可选 UI 偏好允许 `tryGet`/`trySet` 并在调用处上报降级。

### 4. outbox、请求身份、三路 rebase、远删核实与墓碑
- 画布编辑形成待同步 mutation（`projectId`、`mutationId`、`baseRevision`、叶子 ops、`baseline/prepared/localPrepared/rebaseSource`、`repairCount`/`reconcileCount`、创建时间），按 scope 串行执行。首次发送前封存业务身份；未知提交结果（断线/超时/5xx）必须复用原 `mutationId + baseRevision + operations` 重放，只刷新临时 `editProofs`。服务端明确拒绝且与远端重新合并后产生不同请求时，才生成新 `mutationId` 与新 `baseRevision`；同键异参返回 409 `canvas_mutation_id_reused` 时先核对云端状态并重新合并，不换键盲发。回执只确认发送时快照 A，发送期间的新编辑 B 基于确认版本继续排队为新 mutation。
- 同步结果明确区分“已确认/已排队重提/真实冲突/落盘阻断”：普通 `canvas_revision_conflict` 等可对齐拒绝拉取远端并对 base/local/remote 做三路 rebase（含节点/连线/会话/消息 tombstone），成功后只排队或确认，不进入 `conflict`、不抛阻断；普通版本冲突自动合并有界（3 次），素材引用修复最多自动一次。只有真实不可合并、修复/合并次数耗尽或本地落盘失败才标记 `conflict`，保留原 journal 与 recovery 副本并阻断自动重试，不直接覆盖远端。
- 同幂等键不同指纹返回 409 `idempotency_key_conflict` 时进入冲突保留副本；409/网络失败不吞错误，支持重试/撤销。
- **远删核实与恢复副本**：本地数值 `revision` 不等于已确认云端基线；会话初始化只读取持久化确认基线与待同步基线，不把本地缓存补成已确认基线。云端快照列表缺项、无权限、单次 404/网络异常均不足以清理本地；只有同账号同项目且已确认基线存在时，以 `GET /api/v1/canvas-projects/:id/sync-status` 明确返回 `exists === false` 作为远删事实。证据不足时保留原稿、待同步 journal 与基线并标记 `conflict` 待核对。
- **异步结果基于最新状态应用**：快照合并、缺项核实、确认远删、恢复备份与清理都是异步步骤；每次等待返回后必须重新校验账号 scope、会话 epoch、请求令牌，并重新读取当前 store 项目、新项目和待同步 journal 编辑队列，禁止把请求前取得的整包快照/候选写回覆盖等待期间的新编辑、新项目或本地删除。缺项核实为 `exists` 或网络异常时把最新本地内容补入 journal 并保留待核对状态；核实期间本地删除的项目不复活，新建项目继续入队。
- 确认远删时按顺序执行：先把**当前最新**本地内容（含 journal 中比 store 更新的编辑）可靠写入恢复副本，再写持久清理意图（远端删除记录），两者都成功后才清理本地项目、pending journal 与确认基线；任一步写入失败立即停止，不继续清理。远删清理后的 journal/baseline 持久化必须捕获并固定本次确认的账号 scope/storage 与令牌，写前/写后复核账号 scope 与会话令牌；等待写入期间切号或初始化新账号时旧操作中止，绝不把旧操作的内存状态或空数组写入新账号 journal/baseline，旧账号记录保持原 scope。真实 IndexedDB 路径用单事务原子写恢复键与可发现索引；不支持事务的存储先写恢复键，索引写失败时恢复记录仍可经枚举恢复键发现并可重试补齐索引。备份或写清理意图期间本地继续编辑（例如 B→C）时，不得用旧备份授权清理新内容：刷新恢复副本为最新内容但保留原稿与 journal，标记 `conflict` 待核对，清理前再次核对最新内容一致才继续；启动按清理意图收尾（`sweepConfirmedRemoteDeletions`）复用同一流程，先备份最新内容并核对一致后才清理。已确认远删的旧 ID 写入清理意图并阻止自动重建复活；恢复副本在当前账号 scope 的画布列表中可见，可导出压缩包或另存为新画布（使用新 ID），不会覆盖或复活原项目。
- 删除先写本地 tombstone + outbox，远端确认后再清除本地；tombstones 必须显式存在，防止三路合并复活已删除节点/连线。
- **租约与同步状态轮询**：`sync-status` 只返回 `revision/exists/leases/agent` 元数据，服务端轻量查询不读取/解析 `project_data`；租约 acquire/release/所有权变化立即广播 `invalidate`，纯 renew 合并为最多每 15 秒一次（续期不改变所有权，客户端仍按单飞轮询收敛），写校验始终以服务端租约与 revision CAS 为准。
- **素材身份、登记与绑定**：画布媒体节点身份统一由 `features/canvas/lib/canvas-node-asset.ts` 归一化：`resource:<id>`、`/api/resources/<id>/file` 与本地待上传 key（`image:`/`file:`/`video:`/`audio:`/`asset-media:`/`generation-*:`）构成稳定键；`http(s)` 媒体地址去掉签名/时效/凭证类易变 query 并排序剩余参数，签名刷新不改变身份；`blob:`/`data:` 临时预览不构成身份、绝不登记为正式素材；文本节点正文不参与媒体身份解析。生成结果按 `taskId + outputIndex` 匹配或登记输出，输出序号只读取交付回执/`imageLayer`/显式输出元数据（缺失按输出 0，不从节点 ID 后缀推断，生成路径写回显式 `outputIndex`），不跨输出借用；同一资源键复用既有素材，位置变化或签名刷新不重复登记/换绑；显式 `assetId` 本地未加载必须先核实，不得跳过核实直接登记或清空；素材 ID、任务输出、资源键及 `resource:<id>` 墓碑一律阻断，不复活已删除素材。服务端登记按账号 + 规范资源身份幂等并在账号锁内串行，双标签并发转用同一规范素材。
- **同步/恢复预检与账号隔离**：同步、远端拉取与恢复在批量绑定前先收集显式素材 ID 与稳定资源键：显式 ID 经批量素材接口核实加载，资源键在当前账号远端素材列表按精确主媒体身份逐页匹配（覆盖首页之后的结果）并写入当前账号素材索引（不覆盖本地已有修改），再以同一策略执行批量绑定；预检失败禁止自动补建素材，避免重复 asset。仅本地新上传/手动/生成路径可直接补建；临时预览、远端恢复与同步不补建。登记与批量绑定共用同一策略结论；墓碑缓存按账号 scope 隔离且切回原 scope 不丢失。无真实调用方的重复媒体修复入口已移除。

### 5. pending 可见、搜索与删除语义
- 画布列表/选择器只合并服务端当前分页结果 + 经**同一关键词/排序/筛选**过滤的本地 pending 项，并显示“待同步”标记；不把全部本地缓存无条件追加到结果，也不会在远端为空时隐藏本地 pending。
- 素材库与选择器登录后显示本地 pending 分组与重试入口；上传流程先 durable 写入 IDB 并更新本地列表（显示“本地已保存/云端同步中”），远端保存成功后再 invalidate 并更新状态；失败保留本地并显示“本地已保存、云端同步失败”。素材重命名/归档/删除失败回滚或保持 pending。
- 批量删除只作用于当前明确选中的可见 ID（或用户确认后的服务端 total 删除全部），不把搜索/筛选范围外的本地缓存一并删除。

### 6. 重连与待确认状态
- 联网恢复（`online`）且账号会话 ready 时自动按指数退避重试待同步队列；离线时继续允许本地编辑。
- 使用 `CanvasSyncPendingError` 区分“本地已保存但云端待确认”：调用方等待同步有超时上限，但超时只约束调用方而不终止/重试事务本身、不更改 mutation 身份、不提前解除写者锁。
- 账号切换、登出与本地会话失效不会删除本地未同步数据；切回原 scope 后可继续同步或恢复。每次异步回写与远删核实都校验原账号 scope、会话 epoch 与请求令牌，切号后的迟到回包不得清理或写入任何账号数据。

### 7. 具名强类型运行时端口与显式装配
- 组合根 `web/src/features/runtime/services/client-runtime.ts` 显式构造 `ClientRuntimePorts`（`session`/`canvas`/`assets`/`generation` 四组具名强类型端口）；`web/src/app/main.tsx` 只构造一次，调用 `installClientRuntime(ports)`、`bindAccountSession(sync)` 并在路由根提供 `ClientRuntimeProvider`，不依赖模块加载时的副作用寄存器。
- `web/src/shared/runtime-bridge.ts` 只保留类型化端口定义、React Context/hook 与具名函数；已删除字符串注册表、`RuntimeBridgeFunction`、`call<T>`、`registerRuntimeBridge`、索引签名与无约束 `any[]`。未安装运行时或重复安装不同实例直接抛错，缺失能力在类型检查或初始化时失败，不另建全局服务定位器。
- 业务 feature 通过具名端口或公开 `index.ts` 协作；生成运行时仍为 `web/src/shared/generation-runtime.ts` 单轨状态机，API 层只解析与传输，素材物化与余额刷新由运行时用例协调。
- **会话媒体解码缓存与取消**：画布音频波形服务按会话实例维护有界 LRU 缓存（32 条，LRU 淘汰，不建立模块级全局缓存），同一来源并发请求只解码一次；单个调用方取消只结束自身等待，最后一个等待方取消时才中止底层 Web Audio 解码且不写入缓存。

### 8. 账号切换与本地保存失败隔离
- 切号顺序固定：停止接受旧会话新操作与生成消费 → 用旧 scope 排空并持久保存画布/素材 → 成功后清理旧账号内存缓存与对象 URL、切换 scope/epoch → 重新 hydrate 并恢复同步；每个异步回写检查原 scope 与 generation。
- 用户主动切号遇到本地保存失败：不假装切换成功，保持原账号界面与数据，派发 `mfncanvas:storage-persistence-failed`；页面弹窗提示“切换账号前本地保存失败”，提供“导出本地数据”或“稍后重试”，不会把旧账号未保存内容写入访客或新账号。
- 登录失效（`expired`）或登出（`logout`）强制隔离旧账号内容并清理运行时状态；即使本地保存失败也不维持旧身份；离线与会话失效分开处理，网络错误不清本地作品。
- 同账号刷新只更新会话投影，不重复 rehydrate；并发 401 只触发一次刷新；刷新/切号后旧请求迟到不得写入新账号。

### 9. 稳定操作键与重放
- 每次生成操作（含画布批处理、工作台、文本/音频/视频、工作流系列每个独立输出）使用稳定操作键：`shared/lib/generation-operation-keys.ts` 按当前账号 scope 在 IndexedDB 持久化 `{clientTaskId, idempotencyKey}`，内存映射切号时清空但不删原 scope 持久化记录；同一 `clientTaskId` 的网络重试、401 重放与刷新恢复复用同一对键，调用方显式指定不一致的键时直接报错，只有用户明确重新生成时才由调用方传新的 `clientTaskId`。
- `createGenerationTask` 统一补齐 `clientTaskId`/`idempotencyKey` 后调用 `POST /api/v1/tasks`；AI 创建工作流弹窗为一次草稿请求保留同一 `idempotencyKey`，处理中不重发，断连后按 `draftId` 重查。服务端任务级幂等语义见 [ADR 0006](0006-workflow-task-two-phase-commit.md)。

### 10. 历史移除、24h 草稿与素材库边界
- **删除任务是从历史移除，不是取消**：工作台图片/视频与画布活动任务面板均先确认“从历史移除（运行不会停止，仍可能继续计费；如需停止请使用取消）”，再独立确认删除生成历史；任一步取消则不执行。`DELETE /api/v1/tasks/:id` 只隐藏任务，不取消、不退款；随后写入当前账号 scope 的历史墓碑（`generation-history-tombstones.ts`），迟到的轮询/同步合并不复活已移除记录。隐藏与服务端取消动作分离，删除历史失败不吞错（汇总展示错误），只作用于所选可见项。
- **24 小时草稿取回**：AI 创建工作流草稿成功后由服务端按 `completed_at + 24h` 计算 `expiresAt`；弹窗“最近草稿”通过 `GET /api/v1/workflows/agent-drafts` 与 `GET /api/v1/workflows/agent-drafts/:id` 取回并展示服务器时间，读取不续期；处理中返回 `status=processing`（不把空 `draft` 交给规范化器），过期/非本人/不存在不返回正文。草稿不进入任务中心、作品历史与素材库；保存为个人/官方工作流是独立快照，不因草稿过期删除正式工作流。
- **生成历史不等于素材库**：任务历史、工作台历史、服务端生成日志与素材库/画布素材分别投影但共享完成协议；生成输出仍按 `scope + taskId + outputIndex` 只物化一次，历史隐藏/删除不取消运行，也不删除已保存到素材库的素材或云端文件；工作台删除历史仅清理本次选中且无引用的本地缓存。

### 11. 编辑器删除、增量历史、媒体替换与依赖重算
- **统一删除命令**：`CanvasEditor` 删除命令返回实际删除节点集合（含批次/组闭包），键盘 `Delete/Backspace`、菜单、选择工具栏、清空画布全部走同一命令与同一 UI 清理入口；UI 只按成功回执中的实际删除集合关闭选区、连线选择、悬浮工具栏、上下文菜单、全部预览/编辑/裁剪/蒙版/角度/拆层/视频处理/版本对话框，并触发无引用资源回收；锁定或命令失败不得提前清理任何界面状态。服务端删除校验与前端历史保护、依赖分析共用统一节点引用契约（`internal/modules/canvas/contract/node_references.go` 与生成的 `NODE_REFERENCE_FIELDS`）：单删被结构化引用/提示词提及等引用的节点返回字段冲突，同批共同删除按最终节点集合顺序无关。
- **作者历史与分组**：历史是本地增量栈，仅 `author-input`/`local-structure` 进入；配置节点组装提示词与节点提示词、正文、标题均按 `作者节点/字段` 分组，连续输入合并为一组撤销，不再逐字符入栈。任务、远端、Agent、恢复、预览、资产修复回写不进入作者历史，且会封口当前作者输入组；生成结果与运行中任务仍不可被普通撤销覆盖。连续输入合并时祖先/后代字段（例如首次新增 `generationSpec` 后继续改 `generationSpec.prompt`）折回祖先对象，避免撤销整组冲突。
- **历史资源与未来栈**：增量历史最多 50 个动作组；任何新的本地动作（包括连续输入刚好抵消为无变化）都清空未来栈；历史淘汰、清空未来栈、撤销/重做后异步复核资源引用。资源键收集器递归读取节点、历史前后值、任务结果与剪贴板中的 `storageKey`/`image:`/`resource:` 字符串；卸载页面会清理仅历史/任务引用而当前节点不再引用的本地图片键，仍被当前画布、其他项目或素材库保护的键不删除。
- **媒体替换清理**：上传替换与素材替换统一清除旧任务身份、交付回执、生成效果标记、输入快照、派生缓存/图层组/字幕/视频处理/旋转/预览与旧素材绑定等残留字段后再写入新媒体字段并登记历史版本；替换后可正常撤销回旧媒体，撤销时旧媒体与新版本均受未来栈保护。
- **失败重试与主动重算分离**：`generationRunAdmission` 区分 `retry`（仅失败/已停止且可重试）与 `recompute`（成功节点可在输入变化后按当前输入重算）；两者共用同一执行器。依赖影响面板仅按真实执行回执统计提交、恢复原件、跳过、失败与取消；上游必须产生新的可用结果（新任务或新媒体）才推进下游，仅拿到提交回执不虚报下游提交；配置等非结果节点不作为阻断上游；环路、锁定、失败、取消、未就绪均给出明确提示。执行器清空当前媒体前保存运行内旧媒体快照并保留版本历史，失败/取消/停止/异步终态失败恢复旧媒体可见；前端历史保护与依赖分析共用生成契约的 `NODE_REFERENCE_FIELDS` 与跨端引用样例。
- **任务交付保护**：已交付结果写入画布/Agent 节点前核对锁定、换源与目标存在性；目标锁定、绑定其他任务或已删除时保留真实交付回执和可恢复媒体结果（任务中心/对账回执或工具尝试回执），不覆盖当前节点、不重新建单或重复扣费。

## 结果
- 本地编辑不会因网络/云端错误丢失或出现假成功；pending 项在画布、素材与选择器可见且可重试；搜索/删除不会误伤未匹配或未选中数据；冲突可恢复、删除不复活。
- 前端运行时无字符串服务定位，缺失/重复安装可立即发现；切号/会话失效不串号，本地保存失败可见并可导出/重试；生成重试不产生重复任务；历史移除与取消运行语义分离，24h 草稿可跨设备按账号取回且不污染历史与素材。
- 相关测试见 `web/src/shared/runtime-bridge.test.ts`、`web/src/features/runtime/services/account-session.test.ts`、`web/src/shared/lib/generation-operation-keys.test.ts`、`web/src/shared/lib/generation-history-tombstones.test.ts`、`web/src/features/workbench/services/generation-history/image-history-hide.test.ts`、`web/src/shared/lib/idb-store.test.ts` 及画布同步/合并/选择器与素材测试；后端对应提供 revision CAS、`mutationId` 幂等回执、任务幂等与 `idempotency_key_conflict` 语义（见 [ADR 0006](0006-workflow-task-two-phase-commit.md)、[ADR 0007](0007-task-delivery-billing-reconciliation.md) 与 [画布数据结构](../backend/canvas-data-structure.md)）。

保存请求第一次发送即封存。journal v2 记录当前批、剩余操作与自动修复/合并计数，断线重放相同请求；回执用发送快照、最新本地状态和已确认云端结果三方合并。更新以确认版本和新 ID 入队，创建除外。已确认远删先写恢复副本（`mfncanvas:canvas-unverified-recovery:<id>` 与可发现索引）和清理意图（`mfncanvas:canvas-remote-deletions`）再清理本地状态；恢复副本与清理意图的持久化由 `services/sync/recovery.ts`、`services/sync/remote-delete.ts` 适配层负责，确认清理顺序由 `services/sync/remote-delete-apply.ts` 统一协调，纯合并/最新候选规则位于 `services/sync/hydrate.ts`。旧 journal 隔离，不回填。
