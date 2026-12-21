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

### 4. outbox、三路 rebase、冲突与墓碑
- 画布编辑形成待同步 mutation（`projectId`、`mutationId`、`baseRevision`、叶子 ops、`baseline/prepared/localPrepared/rebaseSource`、创建时间），按 scope 串行执行；重试复用同一 `mutationId`。
- 服务端 `canvas_revision_conflict` 时做三路 rebase（base/local/durable，含节点/连线/会话/消息 tombstone）后有限重放（250ms/600ms/1200ms）；仍失败标记 `conflict`，保留 recovery 副本与差异提示，不直接覆盖远端。
- 同幂等键不同指纹返回 409 `idempotency_key_conflict` 时进入冲突保留副本；409/网络失败不吞错误，支持重试/撤销。
- 删除先写本地 tombstone + outbox，远端确认后再清除本地；tombstones 必须显式存在，防止三路合并复活已删除节点/连线。

### 5. pending 可见、搜索与删除语义
- 画布列表/选择器只合并服务端当前分页结果 + 经**同一关键词/排序/筛选**过滤的本地 pending 项，并显示“待同步”标记；不把全部本地缓存无条件追加到结果，也不会在远端为空时隐藏本地 pending。
- 素材库与选择器登录后显示本地 pending 分组与重试入口；上传流程先 durable 写入 IDB 并更新本地列表（显示“本地已保存/云端同步中”），远端保存成功后再 invalidate 并更新状态；失败保留本地并显示“本地已保存、云端同步失败”。素材重命名/归档/删除失败回滚或保持 pending。
- 批量删除只作用于当前明确选中的可见 ID（或用户确认后的服务端 total 删除全部），不把搜索/筛选范围外的本地缓存一并删除。

### 6. 重连与待确认状态
- 联网恢复（`online`）且账号会话 ready 时自动按指数退避重试待同步队列；离线时继续允许本地编辑。
- 使用 `CanvasSyncPendingError` 区分“本地已保存但云端待确认”：调用方等待同步有超时上限，但超时只约束调用方而不终止/重试事务本身、不更改 mutation 身份、不提前解除写者锁。
- 账号切换、登出与本地会话失效不会删除本地未同步数据；切回原 scope 后可继续同步或恢复。

### 7. 具名强类型运行时端口与显式装配
- 组合根 `web/src/features/runtime/services/client-runtime.ts` 显式构造 `ClientRuntimePorts`（`session`/`canvas`/`assets`/`generation` 四组具名强类型端口）；`web/src/app/main.tsx` 只构造一次，调用 `installClientRuntime(ports)`、`bindAccountSession(sync)` 并在路由根提供 `ClientRuntimeProvider`，不依赖模块加载时的副作用寄存器。
- `web/src/shared/runtime-bridge.ts` 只保留类型化端口定义、React Context/hook 与具名函数；已删除字符串注册表、`RuntimeBridgeFunction`、`call<T>`、`registerRuntimeBridge`、索引签名与无约束 `any[]`。未安装运行时或重复安装不同实例直接抛错，缺失能力在类型检查或初始化时失败，不另建全局服务定位器。
- 业务 feature 通过具名端口或公开 `index.ts` 协作；生成运行时仍为 `web/src/shared/generation-runtime.ts` 单轨状态机，API 层只解析与传输，素材物化与余额刷新由运行时用例协调。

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

## 结果
- 本地编辑不会因网络/云端错误丢失或出现假成功；pending 项在画布、素材与选择器可见且可重试；搜索/删除不会误伤未匹配或未选中数据；冲突可恢复、删除不复活。
- 前端运行时无字符串服务定位，缺失/重复安装可立即发现；切号/会话失效不串号，本地保存失败可见并可导出/重试；生成重试不产生重复任务；历史移除与取消运行语义分离，24h 草稿可跨设备按账号取回且不污染历史与素材。
- 相关测试见 `web/src/shared/runtime-bridge.test.ts`、`web/src/features/runtime/services/account-session.test.ts`、`web/src/shared/lib/generation-operation-keys.test.ts`、`web/src/shared/lib/generation-history-tombstones.test.ts`、`web/src/features/workbench/services/generation-history/image-history-hide.test.ts`、`web/src/shared/lib/idb-store.test.ts` 及画布同步/合并/选择器与素材测试；后端对应提供 revision CAS、`mutationId` 幂等回执、任务幂等与 `idempotency_key_conflict` 语义（见 [ADR 0006](0006-workflow-task-two-phase-commit.md)、[ADR 0007](0007-task-delivery-billing-reconciliation.md) 与 [画布数据结构](../backend/canvas-data-structure.md)）。
