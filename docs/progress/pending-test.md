---
title: 待测试
description: 当前版本已实现但仍需人工验证的变更项
---

# 待测试

## 影策缺口收口与画布分享

- 工作流任务完成后公开 `GET /api/v1/tasks/:id` 的 `resultJson.media[]` 有媒体，根级不再依赖 `url` / `urls` / `image_urls`
- Eagle 插件启用后，`/api/plugins/eagle/library|items|items/:itemId/file|items/:itemId/thumbnail` 与写入文件夹接口可代理本机 Eagle
- 画布保存时媒体节点必须同时有本人就绪 Resource 与匹配 `assetId`，否则返回 `canvas_media_assets_pending`；引用缺失资源返回 `canvas_resources_missing`
- 删除画布时若仍有未过期编辑租约则拒绝；删除成功后清掉该画布租约与分享
- 音频与工作流创建任务走 `ValidateTaskCapability`，能力或协议不匹配时拒绝
- 画布失败节点重试时，若任务 `canRecoverMedia` 则走 `POST /api/v1/tasks/:id/recover-media`，不再直接重新生成
- 登出不再使用裸 `fetch`；`check:boundaries` 可通过
- 前端生成结果只认 `resultJson.media[]`，不再回退 `outputs` / `image_urls`
- 画布顶栏可创建/复制/轮换/停止公开分享；访客打开 `/share/canvas/:token` 无需登录即可只读查看，媒体走 `/api/public/canvas-shares/:token/resources/:id/file`

## 画布生成落点与版本历史对齐影策

- 空图片/视频/音频节点、已生成结果、复制节点再点生成时写回当前节点；上传或导入且已有画面的素材会在旁边新建结果节点
- 一次出多张仍新建一组；文字和配置节点仍在旁边新建结果
- 原位再生成后，图片右上角出现 `V当前/总数` 角标；点击可打开版本历史，切换、删除非当前版本，或取出为独立节点
- 提示词面板「参考内容」缩略图上显示 1、2、3… 序号
- 版本历史弹窗改为大图、右侧详情、底部缩略条；悬停预览，方向键浏览，图片可与当前版本对比
- 新建图片结果时，参考连线按来源入边顺序接到新节点；仅当提交图集含当前节点时才接上来源自身
- 提示词 `@图片N` / `@[node:id]` 驱动提交图集；无 `@` 的「图片1」当普通文字
- 手改节点标题后原位生成仍保留标题（`manualTitle`）
- 已有成片再出样片会并列新建；视频/音频已有内容新建结果复制入边，不接成下游
- 鼠标滚轮缩放，触控板双指平移，Ctrl/捏合缩放
- 管理端与用户偏好不再出现「已有内容的节点再次生成时」
- 放大节点或画布时，原图加载完成前继续显示已有预览，避免画面空掉
- 悬浮和选中不再给节点加描边；节点名称与尺寸显示在节点左缘正上方（与影策外部标题栏一致，近景保持屏幕字号）

## 存储服务对齐影策

- 存储配置拆出 `internal/storage`（S3/火山 TOS 走 aws-sdk-go、腾讯 COS SDK、七牛 SDK、阿里云 OSS V1 签名；统一预签名与错误分类）与 `internal/assets`（Purpose/Variant/Delivery 访问策略），`service` 只做编排
- 存储凭据与 `storage_locations` 快照中的密钥以 `enc:v1:` 加密落盘；管理端读取不再返回 `SecretAccessKey` 与 `SessionToken`，只返回 `hasSecretAccessKey` / `hasSessionToken`
- 本地存储必须填写「服务器访问地址」（`CANVAS_PUBLIC_BASE_URL` 仅作回退，取地址优先存储设置）；拒绝带认证信息的地址；管理端提供「使用当前地址」按钮
- 对象存储保存校验：厂商白名单、`s3Preset` 白名单、Endpoint 必须为服务根 URL；HTTP Endpoint 仅允许 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` 白名单主机；私网/自托管 S3 可通过白名单访问
- 连接测试只测不保存：写入探针 → `Range: bytes=0-3` 校验 → 删除，期间加并发锁；测试凭证只写入 `storage_locations`，不再自动保存或启用 provider
- 资源访问：公网源站对象存储返回预签名直链（展示地址按时间窗对齐并带 immutable 缓存头，下载带 `response-content-disposition=attachment`），本地资源走平台签名代理；`proxy=1` 强制后端流式代理；非内联文件类型自动走代理附件；变体仅支持 `original` / `playback`；`/api/resources/{id}/file` 必须登录并按归属读取
- 资源访问新增 `POST /api/v1/resources/access` 批量解析接口（1–100 项，逐项错误），前端 `getResourceAccess` / `useResourceAccessUrl` 自动批量解析并缓存对象存储签名直链，画布图片/视频/音频节点、附件预览、参考栏与输入框引用缩略图、生图工作台结果/历史/分类/参考图、视频创作台结果/参考素材、素材库封面与详情、素材编辑弹窗、侧栏缩略图的媒体 `src` 直接为 OSS 签名地址；未登录或解析失败时回退同源 API 地址
- 删除、离线下沉、读取统一按资源写入时的 `storage_locations` 快照解析 provider；`resources.public_url` 与 provider `publicBaseUrl` 字段已移除，不再做 PublicURL 兜底
- 存储设置默认路径前缀改为 `mfncanvas`，对象存储卡片提供「使用品牌标识」按钮（`BRAND_SLUG`）
- 存储设置页支持脏检查、撤销调整、刷新状态、离开确认（路由拦截 + beforeunload）与保存响应比对；内网源站代理开关 `allowPrivateProxy` 可配置
- 前端读字节/取像素链路（blob 缓存、画布导出/抽帧、识图预览、图层合成）统一追加 `proxy=1` 走后端流式代理；管理端「存储资源」页统一下载地址

## 电商营销 Skill 吸收

- 系统 Skill 默认目录新增 6 个电商营销技能（`commerce-product-image`、`commerce-three-second-hook`、`commerce-selling-storyboard`、`commerce-product-shots`、`commerce-unboxing-review`、`commerce-live-clips`），正文与 `references/`、`scripts/` 与原技能包一致
- 系统 Skill 附属文件允许 `.py`：管理端可创建/重命名 `.py` 文件并随 Skill 包保存；Agent `read_skill_file` 可读取带 `scripts/` 的 Skill
- 全新数据库首次启动自动写入 6 个电商 Skill；已有数据库需清空 `agent-skills-initialized` 与系统 Skill 后重启才会重新 seed
- 画布 Skill 弹窗「通用」页可见 6 个电商 Skill，选中后 Agent 可读取其 `references/` 与 `scripts/` 文件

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
- 管理端公开配置可设默认音频模型、流式/Base64/Codex/视频音频、画布默认张数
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
- `/teams/:teamId/canvas` 下 `currentWorkspaceTeamId` 生效，画布 API 走 `/api/v1/teams/:teamId/workspace/canvas-projects`，ownerKey=`t:{teamId}`；素材/任务仍未对团队开放

## 云端优先 / Resource 硬切

- 登录且系统云存储可用时，上传直传返回 `resource:`；工作台/画布无「同步到云端」按钮；FE/UI 无 `server:` 云端分支
- 直传瞬时失败：本机暂存 + `pendingRemoteUpload`；登录后后台重传同一幂等键
- 账户中心「在线存储」用量统计 resources（不再依赖 storage_objects 新写入）；playback 副本不计 `resources.size`
- 管理端无「全部素材云端同步」开关；行为恒为云端优先
- 管理端「存储资源」列表展示 `resource:`，预览走 `/api/resources/{id}/file`；删除硬删 resources 行并由 `resource_deletion_jobs` 清物理对象
- 无匿名/访客上传（已移除 `/api/anonymous/files` 与匿名公网上传 UI）
- 已移除公开 `GET /api/files/:id` / `/content`；读回只走 `/api/resources/:id/file`；用户侧删除走 `POST /api/v1/assets/batch-delete` 与管理端 `POST /api/admin/storage/objects/delete`
- 生成参考媒体由后端 PurposeProvider 签发过期签名 URL；本地 HEVC 视频可经 `?variant=playback` 取兼容副本
- 需要公网素材 URL 的协议缺少站点根地址时，任务错误会带出具体原因（如未配置 `CANVAS_PUBLIC_BASE_URL` / 站点根地址）
- OSS 失败落本地后出现 `resource_offload_jobs`；管理端按 resourceId 列表/取消
- 画布 Agent 历史受公开配置 `agentHistoryMB`（默认 256）约束

## L3 账号数据同步（user-data-sync）

- 登录后建立 sync 会话：`initializeRemoteUserDataSession` + **一次** snapshot 合并画布；素材只带 `assetRevisions`（id+updatedAt），列表走分页，不整包 payload；persist 只读本地；切号 `resetRemoteUserDataSync`
- 编辑画布：本地先写；云端走 journal ops（create/patch/remove node/connection、set_field）；只认 `PATCH /api/v1/canvas-projects/:id/operations`
- 打开/刷新：`GET /api/v1/canvas-projects/:id` + ETag；实时通道 invalidate 唤醒，WS 连通时 30 秒兜底轮询，断开后 2 秒
- `saveRemoteUserDataNow` 顺序：媒体 ensure → 素材 upsert → 画布 ops；断网恢复 / online 会退避重试
- revision 冲突（409）后拉单画布重建基线，本地未保存 diff 可再入 journal
- 节点编辑租约：画布详情轮询 `sync-status` 并 `tick`/`input` 租约；提交 ops 可带 editProofs；改标题/正文/prompt 前先申请租约
- 管理端/配额仍认 resources（配额打在当前登录用户）
- 两人共编硬切：房间 `ownerKey+canvasId`；WS Origin 同源；租约 acquire/renew/release 凭据命中；ops 先 TryCreate 回执再 Finalize；应用 GET 投影；行 CAS；叶子 patch；服务端 `DiffCanvasDocuments` + `TrustedServerMutation` 跳过媒体校验；`set_field` 白名单；`create_canvas.patch` 不含 createdAt/updatedAt
- 团队历史快照仍未做；团队素材/任务路由仍未挂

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

## 生成引擎单轨与契约收口

- 生成统一走声明式协议插件：已删除手写 provider（image / video / audio / text 执行、调度、轮询与相关选项），协议未安装或未绑定可用协议时任务失败关闭，不再回退手写客户端
- 管理端设置接口与落盘 `model.Settings` 分离：读取/保存使用 `AdminSettingsView`、`AdminSettingsInput` 及各分项 `Admin*Input` DTO，前端交互 JSON 字段保持不变
- 管理端请求明细支持按浏览器时区筛选与趋势分桶、手动按天清理旧日志（`DELETE /api/admin/api-logs?olderThanDays=N`）、短信记录 Tab 与今日短信统计始终可见；日志详情含任务 ID、计费/扣点/账单单号列与音频预览
- 管理端接口响应改为显式结构体（列表、详情、用量、授权、审计、存储删除等），handler 不再用 `map[string]any` 拼装响应；Comfy Bridge 上游透传的 `capabilities` / `checkpoint` / `result` / `payload` 保持原样
- 前端裸 `fetch` 只允许出现在 `services/api/request.ts`，边界检查脚本新增裸 `fetch` 违规扫描并接入 `check:boundaries`
- `services/external-asset-sources.ts`、`services/generation-task-assets.ts`、`services/user-data-sync.ts` 不再直接静态依赖 zustand stores，改为通过 `services/store-bridge.ts` 注册的窄接口读写状态

## 画布硬切影策（并发写 / 标题 / 空白卡 / 复制）

- 双窗口同画布编辑：保存冲突走 `canvas_concurrent_write` 重放与本地 rebase，不再提示整页刷新或 `canvas_revision_conflict`
- 空白画布显示「自由空白画布」引导卡，可通过 + 新建节点、上传或打开素材库
- 浏览器标签标题为「{画布名} · {品牌名}」
- 复制节点/粘贴：标题为 `{原名}_copyN`，副本不带 `mediaVersions`、任务 ID 与批处理身份
- 画布助手首条会话标题与提示词摘要把 `@[skill:…]` 显示为「技能包」；发送 wire 文本含技能令牌
- 生成完成 toast **未做**（按产品决定保持现状）
- 双窗同节点：A 持租约编辑 prompt，B 同节点生图（允许开跑）；B 画布有图、素材库有 asset，刷新仍在
- ACK / 上云失败时节点保持成片，`CanvasGenerationDurableAckError` 不把节点打成 error
- 租约过期「编辑权限已过期，草稿已保留」后保存成功，草稿与后续生成最终上云
- 协作生图硬切：`journal` 的 `localPrepared` / `rebaseSource` 在远端 `remoteContentHash` 变化后仍能重放成片字段；`canvas_edit_lease_conflict` 会先 `invalidate` 再 reconcile
