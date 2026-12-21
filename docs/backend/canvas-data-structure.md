---
title: 画布数据结构
description: 画布本地存储、节点结构、媒体文件与清理机制
---

# 画布数据结构

本文档说明当前画布在前端本地保存的数据结构、媒体文件存储与清理方式，以及账号同步的远端合同。类型定义归属 `web/src/shared/types/`（画布类型在 `web/src/shared/types/canvas.ts`）或对应 feature 类型目录（原游离 `web/src/types/` 已移除）。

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
- **outbox / pending journal**：画布编辑记录为待同步 mutation（`mutationId`、`baseRevision`、叶子 ops、`prepared/localPrepared/rebaseSource` 基线），按账号串行执行；同步请求重试复用同一 `mutationId`，同键不同参数返回 409 `idempotency_key_conflict` 时进入 `conflict` 状态并保留 recovery 副本，不静默丢弃。后端 revision 冲突（`canvas_revision_conflict`）按三路 rebase 后有限重放（250ms/600ms/1200ms），仍失败保留待同步并提示刷新/差异处理。
- **pending 可见**：画布列表/选择器只合并服务端当前分页结果 + 经同一关键词/排序过滤后的本地 pending 项，并显示“待同步”标记；不再把全部本地缓存无条件追加到列表。素材库与选择器登录后展示本地 pending 分组并支持重试；远端 total=0 时仍显示本地已保存素材，上传先 durable 写入 IDB 再更新列表，远端保存成功后才 invalidate 更新状态，失败保留本地并提示“本地已保存、云端同步失败”。
- **搜索/删除语义**：搜索/筛选只作用于服务端当前分页与经过相同条件的 pending 项，不把未命中本地缓存混入结果；批量删除只针对当前明确选中的可见 ID（或带确认的服务端 total 删除全部），不扩大删除范围；删除先写本地 tombstone/outbox，远端确认后再清理本地，失败保留可重试/撤销，不吞掉远端错误。
- **tombstone**：画布文档内的 `tombstones`（projects/nodes/connections/sessions/messages）保护已删除节点/连线不被三路合并复活；tombstones 必须显式存在，缺失或损坏视为旧/损坏文档直接拒绝恢复，按当前 schema 重建。
- **重连**：监听 `online` 与账号会话 ready 自动按指数退避重试待同步队列；`CanvasSyncPendingError` 表示本地已保存但云端待确认（死线约束调用方而非事务，不更改 mutation 身份、不提前解锁写者），界面提示“本地已保存、云端排队”而非失败回滚。
- **冲突恢复**：冲突保留 recovery 副本与差异提示，不允许以“最后写入覆盖”吞掉远端版本；只在确认无待同步 mutation 且 revision 匹配时更新本地已确认基线。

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
- `backgroundMode` / `showImageInfo` / `viewport` / `sidePanel` / `agentPanel`：画布展示与面板状态（`viewport` 仅本地，不进云端 ops）。

## 远端同步合同（L3）

登录后由 `user-data-sync` 按账号 scope 建立会话：`GET /api/v1/user-data/snapshot` 建基线；之后打开/刷新走 `GET /api/v1/canvas-projects/:id`（ETag/304）。编辑入 scoped journal/outbox；保存顺序为媒体 ensure → 素材 upsert → `PATCH /api/v1/canvas-projects/:id/operations`（叶子 ops 应用到服务端投影 + 行 revision CAS + `mutationId` 幂等回执）。`create_canvas.patch` 仅白名单字段，不含 `createdAt`/`updatedAt`，`viewport` 等纯展示字段不写云端。

### 编辑租约（lease）

- 节点编辑租约按 `(owner_key, canvas_id, node_id, field)` 持有；`field` 为空表示整节点租约，与非空字段租约互相冲突；非空字段仅与同字段/整节点冲突。
- 申请租约在事务内检查所有重叠租约并拒绝；写入 proof 中裸字段与 `metadata.` 路径归一化一致；租约 TTL 约 30 秒，需 acquire/renew/release，凭据命中才可写；续期失败/Redis 异常按 fail-closed 处理，不静默放行。租约 API：`POST /api/v1/canvas-projects/:id/edit-lease`。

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
  type: "image" | "panorama" | "text" | "config" | "video" | "audio" | "director" | "group";
  title: string;
  position: { x: number; y: number };
  width: number;
  height: number;
  metadata?: CanvasNodeMetadata;
};
```

通用字段：

- `id`：节点 ID。
- `type`：节点类型：`image`（图片）、`panorama`（全景图）、`text`（文本）、`config`（生成配置）、`video`（视频）、`audio`（音频）、`director`（导演台）、`group`（图片组）。
- `title`：节点标题。
- `position`：画布世界坐标，不是屏幕坐标。
- `width` / `height`：画布世界坐标下的节点尺寸。
- `metadata`：节点内容和业务状态，完整字段以 `CanvasNodeMetadata` 类型为准。

`metadata` 常用字段（按用途分组，完整字段见 `web/src/shared/types/canvas.ts`）：

- 展示与状态：`content`、`prompt`、`status`（`idle | success | loading | stopping | stopped | error`）、`errorDetails`、`fontSize`。
- 生成配置：`generationMode`、`model`、`channelId`、`logicalModelId`、`size`、`quality`、`imageResolution`、`imageParameters`、`transparentBackground`、`count`、`seconds`、`vquality`、`mode`、`negativePrompt`、`generateAudio`、`watermark`、`audioVoice`/`audioFormat`/`audioSpeed`/`audioInstructions`/`audioMode`、`references`、`firstFrameNodeId`/`lastFrameNodeId`、`videoReferenceMode`、`cameraControl`。
- 任务追踪：`taskId` 是**唯一任务/结果 ID**（轮询、恢复与素材归属只读该字段）；`clientTaskId` 为客户端占位 ID；`taskBackend` 为 `"account" | "workflow"`；另有 `startedAt`、`progress`、`taskUpdatedAt`、`generationEffectKeys`。
- 媒体与版本：`storageKey`、`mimeType`、`bytes`、`naturalWidth`/`naturalHeight`、`durationMs`、`hasAudio`、`waveform`、`imageRotation`、`mediaVersions`、`currentMediaVersionId`、`assetId`、`assetCategory`、`assetTags`、`originalFileName`。
- 画布结构：`isBatchRoot`、`batchRootId`、`batchChildIds`、`primaryImageId`、`imageBatchExpanded`、`groupId`、`versionOfNodeId`、`versionLabel`、`versionPrimary`、`copiedFromNodeId`、`generationResultPlacement`。
- 其他领域：`richText`、`waveform`、`directorProject`、`panoramaProjection`、`workflowKind`、`imageLayerGroup`/`imageLayer`、`regionMaskNodeId`/`regionBBox`、`videoDraft`/`videoDraftSourceTaskId` 等。

不同节点的使用方式：

- 图片节点：`content` 是当前可展示的图片 URL，通常是 `blob:` URL 或 `/api/resources/{id}/file`；`storageKey` 指向本地图片 Blob 或 `resource:{id}`；`naturalWidth/naturalHeight/bytes/mimeType` 保存原图信息。
- 视频节点：`content` 是当前可播放的视频 URL；`storageKey` 指向本地/云端媒体；`bytes/mimeType/durationMs/hasAudio` 保存文件信息；`videoDraft` 标记草稿样片，`videoDraftSourceTaskId` 指向源任务。
- 文本节点：`content` 保存文本内容；`fontSize` 保存字体大小；`prompt/status/errorDetails` 保存生成状态。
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

## 助手会话结构

助手会话保存在画布项目内：

```ts
type CanvasAssistantSession = {
  id: string;
  title: string;
  messages: CanvasAssistantMessage[];
  createdAt: string;
  updatedAt: string;
  provider?: "api" | "codex";
  codexThreadId?: string;
  codexServiceId?: string;
  agentState?: CanvasAgentState;
  protocolMessages?: CanvasAgentProtocolMessage[];
  activeSkills?: CanvasAgentSkillSelection[];
  contextCheckpoint?: string;
  contextUsage?: CanvasAgentContextUsage;
};
```

消息结构（完整字段含 `questions`、`status`、`activity`、`reasoning`、`skills`、`skillsSelected` 等，以类型定义为准）：

```ts
type CanvasAssistantMessage = {
  id: string;
  role: "user" | "assistant";
  text: string;
  references?: CanvasAssistantReference[];
  images?: CanvasAssistantImage[];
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
