---
title: 待测试
description: 当前版本已实现但仍需人工验证的变更项
---

# 待测试

## 管理端渠道模型（硬切影册）

- 模型管理「新建」：`POST /admin/channels/:id/models`，填写 `modelKey`；重复 modelKey 被拒
- 保存仅 `PATCH`；旧 `PUT /admin/channels/models/:id` 与 `saveAdminChannelModel` 应已不可用
- 标签仅 `text` + `color`（purple|blue|green|gold|orange|pink）；无 `label` 字段
- 删除 / 批量删除：被 logical_model_route 或进行中 task 占用时整批失败并提示
- 单模型试跑 `POST …/models/test` 返回 `durationMs`；无价档/无协议配置时失败；无库存行渠道测试按钮禁用
- 上游 `providerModelKey` 改名后，「跟随模型默认」价档自动级联
- 渠道编辑保存 `mediaTransport` 三列（protocol/url/base64）；空配置后模型 inherit 显示协议默认
- 退役 SKU 保存后 fetch/import 跳过该上游名，不删已有库存行
- 文本模型「输入素材」：识图/识视频 Checkbox 与 MB 上限写入 capabilityConfig
- Import 仍 catalog 严格；离目录模型只能手工新建

## 生成合同长期方向

- 单档视频：客户端传非合同分辨率时，选模仍能选到唯一价档；创建/报价经 `ValidateTaskCapability` 后 config 才写成合同档
- 选模路径不把 `ApplyFixedVideoResolution` / screen_spec 写回执行 config
- 画布/工作台媒体只认 `resultJson.media[]`；`outputs` 仅为指针（`providerArtifactRef` / `materializedAssetId`），不靠根级 `url` / `image_urls`
- 工作流回写与多图拆条必须保留对应的 `resultJson.media[]`，不得把 `resultJson` 置空后改写 `url` / `image_urls`

## 生成结果物化

- 图片生成成功后只显示已保存引用（http(s)、`/api/resources/` 或 `resource:` / `file:` / `video:` 等）；上传失败时结果变为失败，不再把 data URL / 本地 blob 当成成功
- 同一任务输出重复进入画布或工作台时只登记一次素材
- 任务 `result_json` 里不再出现 data URL 或大段 base64；只有内联结果且对象存储不可用时任务失败
- 导演截图、把画布 blob 加入素材、打开旧画布里的 data URL 仍走本地 `localOnly` 上传，不作为生成成功

## 鉴权收敛与画布卡片层

- 冷启动已登录：画布列表 hydrate 不再出现「未登录或权限不足」控制台红错；远端同步在会话引导完成后才发起
- 冷启动 token 失效：自动清本地会话为匿名，业务接口不再用过期 Authorization 重试刷屏
- 未登录访问 `/canvas`：可看卡片；点卡片或新建仅 toast「请先登录」，不跳登录页
- 未登录直链 `/canvas/[id]`：toast 后回到 `/canvas`
- 未登录首页提交进画布：仅 toast，不创建项目
- 未登录打开设置：toast，弹窗不打开
- 未登录生图/视频工作台：可进页，点生成提示请先登录
- 登录后默认可使用云端渠道创作与进入画布详情
- 用户未开启「本地直连」时：设置无本地模式切换；选本地生成提示未开放
- 管理端用户编辑开启「本地直连」后：该用户可切换本地渠道并配置 Key，生成走账号代理
- 管理员账号同样需要用户级「本地直连」开关，角色不豁免
- `POST /api/ai/autodl/workflows` 无 token 或无本地权限时拒绝
- 默认 / Compose 使用 PostgreSQL：无 `.env` 覆盖时能连上并完成迁移；改回 SQLite 仍可用
- 点击头像打开账户中心左右栏弹窗（概览 / 外观 / 版本 / 安全 / 账单 / 充值等）；工具栏无独立配置齿轮、主题、版本按钮
- 无本地直连权限：账户中心无「AI 与偏好」；`openConfigDialog` 仅 toast「云端渠道与默认由系统配置…」；选模池仅云端模型且不显示渠道名
- 有本地直连：工作台/画布选模池同时列出云端与本地；云端项不标渠道名，本地项显示渠道名；按所选渠道分流（云端 `X-Model-Channel-ID` / 本地 `X-User-Model-Channel-ID`），无模式分段器
- 有本地直连：「AI 与偏好」只配本地渠道 Key、默认模型与本地开关，不再强制全局 local
- 无本地直连：固定云端默认与生成开关；工作台仍可选模并记住上次选用
- 管理端公开配置可设默认音频模型、流式/Base64/Codex/视频音频、画布默认张数与节点再生成行为
- 画布快捷键可从账户中心目录进入
- 管理端存储设置无「允许用户配置 S3/WebDAV」；账户中心「AI 与偏好」无用户 S3/WebDAV 表单
- 账户中心概览显示「在线存储」已用容量（无云文件时为 0）
- 管理端「用户存储」仅配额/赠送；资源台账在「存储资源」，删除前检查引用并硬删 + 物理 outbox

## IndexedDB 账号隔离（硬切）

- 未登录写画布/素材/本地图后，换账号登录看不到上一账号或游客数据
- 账号 A 与账号 B 在同一浏览器交替登录，画布列表、我的素材、生图/生视频历史、RQ 缓存互不串号
- 本地图片键为 `image:<userId>:<id>`；次级日志/预览键为 `<scope>:<bareKey>`；云端新写入为 `resource:<id>`
- 登出回到游客后，只看到当前 guest scope 新数据（旧无 scope / 旧 `:user:` wrapper 键不再读取）
- 切号前会 flush 画布防抖写入；无快照 scope hydrate 后画布/插件为空
- `workspaceTeamId` 已预留（恒 undefined）；未接团队 UI 前个人空间行为不变

## 云端优先 / Resource 硬切

- 登录且系统云存储可用时，上传直传返回 `resource:`；工作台/画布无「同步到云端」按钮；FE/UI 无 `server:` 云端分支
- 直传瞬时失败：本机暂存 + `pendingRemoteUpload`；登录后后台重传同一幂等键
- 账户中心「在线存储」用量统计 resources（不再依赖 storage_objects 新写入）；playback 副本不计 `resources.size`
- 管理端无「全部素材云端同步」开关；行为恒为云端优先
- 管理端「存储资源」列表展示 `resource:`，预览走 `/api/resources/{id}/file`；删除硬删 resources 行并由 `resource_deletion_jobs` 清物理对象
- 无匿名/访客上传（已移除 `/api/anonymous/files` 与匿名公网上传 UI）
- 已移除公开 `GET /api/files/:id` / `/content`；读回只走 `/api/resources/:id/file`；用户侧删除走 `POST /api/v1/assets/batch-delete` 与管理端 `POST /api/admin/storage/objects/delete`
- 生成参考媒体由后端 PurposeProvider 签发过期签名 URL；本地 HEVC 视频可经 `?variant=playback` 取兼容副本
- OSS 失败落本地后出现 `resource_offload_jobs`；管理端按 resourceId 列表/取消
- 画布 Agent 历史受公开配置 `agentHistoryMB`（默认 256）约束

## L3 账号数据同步（user-data-sync）

- 登录后建立 sync 会话：`initializeRemoteUserDataSession` + **一次** snapshot 合并画布；素材只带 `assetRevisions`（id+updatedAt），列表走分页，不整包 payload；persist 只读本地；切号 `resetRemoteUserDataSync`
- 编辑画布：本地先写；云端走 journal ops（create/patch/remove node/connection、set_field）；`POST /canvas/projects` 与 `/sync` 已移除，只认 `/operations`
- `saveRemoteUserDataNow` 顺序：媒体 ensure → 素材 upsert → 画布 ops；断网恢复 / online 会退避重试
- revision 冲突（409）后拉 snapshot 重建基线，本地未保存 diff 可再入 journal
- 节点编辑租约：画布详情轮询 `sync-status` 并 `tick`/`input` 租约；提交 ops 可带 editProofs
- 管理端/配额仍认 resources；团队仍仅 `workspaceTeamId` 扩展口

## 我的素材（影策合同）

- 登录后 `/assets` 走 `GET /api/v1/assets` 分页（`status=active`），不是整包 snapshot 当列表真相；刷新后仍能看到已同步素材
- 生成图/视频/音频成功后由前端 `addGenerationAsset` 主写 `generation_${sha256(materialize:taskId:index)}`；后端 `registerGenerationAssets` 只在媒体恢复路径补登，API `outputs` 不再盖 `materializedAssetId`
- 同一任务输出重复进入画布/工作台只登记一次；用户删除后有 tombstone，物化不得复活
- 物化租约走 localForage + Web Locks（`mfncanvas:generation-effect:`）；多标签同时完成同一任务不重复落库
- 生成资源 `resource:` 会预热 blob 缓存；dataUrl 结果落入 generation artifact IndexedDB
- 画布成功节点带 `metadata.assetId`，从素材库挂节点；手动「加入我的素材」走 `ensureCanvasNodeAsset`，已有生成素材不另建一行
- Agent `generate_*` 等物化完成并走 `agent-resume:{taskId}:{continuationId}`
- Eagle `autoUploadGenerated` 开启时，物化后自动写回并记 `metadata.externalSync`
- 新生成档案清晰度/画幅/尺寸来自 Resource 规格（非 1×1）；`category` 为「素材」
- 无双轨：不读 `outputs.url` / 根 `image_urls`；物化内部直接读 `media[]`，不再投影 `{images,video,audio}`；表单分类固定为角色/场景/道具/素材/其他
- 本地 persist 为 `AssetStorageDocument`（revision + tombstone）；hydrate 失败或非法行跳过，不清空本地目录
- 素材变更走 `PUT /api/v1/assets/:id` upsert，不再 600ms 整包 POST 覆盖
- 文件夹：侧栏新建/重命名/删除；批量移入当前分类；未分类可筛
- 删除进回收站（`status=archived`），可恢复；永久删除走 `batch-delete` + 本地 tombstone
- 回收站页展示保留天数（`recycleBinRetentionDays`，按 `updated_at`）；到期后台清归档行
- 画布素材选择器「我的素材」走远端分页，排除回收站；远端空页才回退本地未同步项
- 未登录仍只用浏览器本地目录；登录后与账号 `assets` / `asset_folders` 合并（HTTP 仍 `/api/v1/assets`）
- `/assets` 封面走 `/api/resources/{id}/file`，不再因 IntersectionObserver + `display:contents` 一直停在「暂无封面」
- 画布节点右上角常驻规格（宽高/体积）；新画布默认打开「图片信息」
- `/assets` 支持 Shift 连选、上传图片到当前文件夹、导出选中、卡片重命名、自适应卡片宽度
- 素材详情展示基础规格：类型/分类/清晰度/画幅/尺寸/时长/大小/格式/存储/来源/创建更新
- 新生成/上传的视频：本机有 ffprobe 时清晰度/画幅/尺寸/时长来自入库探测；无 ffprobe 仍显示未知（旧素材不回填）
