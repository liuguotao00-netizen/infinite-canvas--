---
title: 功能介绍
description: 当前项目已实现的主要功能与前端模块归属
---

# 功能介绍

本文档记录当前项目已经实现的功能范围，与代码和 [AGENTS.md](../../AGENTS.md) 的模块边界保持一致。

## 画布项目

- 支持创建多个画布项目；登录后画布项目与素材按账号同步，多设备按 revision/时间戳合并
- 支持项目重命名、删除；画布写路径统一为 `PATCH /api/v1/canvas-projects/:id/operations`（幂等回执 + 行 CAS），冲突返回顶层 `reason=canvas_revision_conflict` 与 `data.currentRevision`
- 支持单个画布项目导出为 JSON、从 JSON 导入画布（导入时保留聊天记录并清除原 Codex 会话编号与服务标识）
- 支持公开只读分享：创建/复制/轮换/停止分享入口，访客打开 `/share/canvas/:token` 无需登录即可只读查看，媒体经 `/api/public/canvas-shares/:token/resources/:resourceId/file` 读取
- 未登录可浏览画布卡片列表；进入画布详情、新建并进入画布、首页提交进入画布需登录；游客本地使用独立 guest scope，与账号数据隔离
- **本地优先同步**：画布/素材先落本地 IndexedDB 再异步同步云端；每账号 scope 维护 pending outbox/journal 与 tombstone，云端失败不回滚本地；画布列表/选择器只合并经同一搜索/筛选的本地 pending 项并标记“待同步”，素材库/选择器显示 pending 分组；删除先写 tombstone 且只作用于明确选中的可见 ID；普通 409 经三路 rebase 有限重放后只排队或确认，不产生假冲突；仅真实不可合并、修复/合并次数耗尽或本地落盘失败才保留 recovery 副本与差异提示（见 [ADR 0008](../adr/0008-frontend-local-first-sync.md)）
- 画布节点编辑支持节点级文本租约与乐观并发（`edit-lease` acquire/renew/release）：同节点作者文本共享一份租约；续期失败/Redis 异常按 fail-closed；写路由按 `owner+路由族` Redis 限流（故障写接口 fail-closed 503，429 带 `Retry-After`）
- 实时协作通道强制使用 Redis，房间键 `ownerKey+canvasId`；WebSocket 握手强制同源 Origin（拒绝空 Origin），心跳复查会话仍有效，失效主动断开

## 画布交互

- 支持拖动画布、滚轮缩放、缩放滑杆、触控板双指平移与 Ctrl/捏合缩放
- 支持小地图定位；支持点阵、网格线、空白三种背景；支持浅色与深色主题
- 支持框选、多选、全选、取消选择、删除选中；支持复制粘贴节点与节点间连线；支持从系统剪贴板粘贴文本、图片和视频文件
- 支持撤销和重做画布节点、连线、背景模式与图片信息展示（仅这 4 个画布字段，不含视口与助手会话）；删除媒体节点后的清理会保留仍被撤销历史或其他画布/素材引用的云文件
- 删除节点或清空画布后，撤销可恢复原任务及删除期间返回的结果
- 支持节点连线，并高亮当前节点相关的上下游节点与连线；分享只读页同样计算关联与连接目标高亮
- 支持快捷键与快捷操作：缩放（`Ctrl/Cmd + +/-/0/2/3`）、`Space + 拖动`/中键平移、框选、全选、分组（`Ctrl/Cmd + G`）、复制粘贴、撤销重做、删除、退出选择、双击空白添加节点以及拖入图片/视频/音频文件
- 画布缩放/节点渲染按视口裁剪与渐进挂载；视频预览缓存有上限与释放策略

## 节点类型

- **图片节点（`image`）**：展示上传图片、生成图片或素材库图片；支持等比/自由比例缩放、裁剪、本地多角度变换、替换、下载、保存到「我的素材」与失败重试
- **视频节点（`video`）**：支持拖入/上传本地视频或 AI 视频生成；内置原生播放器、帧提取、参考片段裁剪、字幕叠加、视频增强/深度处理与媒体版本管理
- **音频节点（`audio`）**：支持拖入/上传本地音频或 AI 语音/音频生成；内置波形可视化播放、裁剪试听与本机人声/伴奏分离
- **文本节点（`text`）**：保存提示词、说明文案与 AI 文字回答；支持行内编辑、放大编辑弹窗（富文本 / Markdown 预览）与流式文本任务
- **生成配置节点（`config`）**：汇总上游文本、图片、视频与音频输入，统一配置文本/图片/视频/音频模式、模型、比例、数量后发起生成
- **全景图节点（`panorama`）**：支持文生全景、参考图生成全景与本地上传；生成固定 2048×1024；生成结果可作为球形全景背景发送到导演台
- **导演台节点（`director`）**：独立 3D 场景，支持角色/群演/基础几何体/机位、全景背景、时间轴关键帧与截图/视频导出
- **分组 / 图片组节点（`group`）**：支持将多个节点组织为逻辑分组，也用于承载多图批量生成的结果组（叠卡预览、展开查看、主图切换与版本管理）
- **调色节点（`colorgrade`）**：接收上游图片做非破坏性实时调色预览（亮度/对比度/饱和度/色相），下游生成时自动烘焙为视觉参考
- **图像预处理节点（`media-conversion`）**：浏览器端本地离线转换上游视觉节点为灰度图、Canny 边缘线稿、白底线稿或 Sobel 素描底图（多输入冲突阻断，支持灵敏度与分辨率档位调节，结果支持一键下载 PNG）
- **便笺节点（`note`）**：轻量画布批注节点（默认 `260×220`，双向禁连线 `CanSource=false`/`CanTarget=false`），提供 7 色双主题纸感语义色板（`amber`/`green`/`blue`/`rose`/`violet`/`teal`/`slate`）与 4 档字号（`13`/`15`/`18`/`22`），支持原地即写与一键无损转为 `text` 节点
- **角色卡节点（`character`）**：跨画布角色/模特档案锚点（默认 `280×360`，仅作起点 `CanTarget=false`），支持最多 12 套服装定妆照与音色绑定
- **商品卡节点（`product`）**：跨画布商品/SKU 事实锚点（默认 `280×360`，仅作起点且禁连音频），支持 1–5 张多角度实拍图（含透明抠图槽位）与结构化卖点/约束锁词
- 以上共计 **13 类内置节点**，均支持拖拽移动与自动对齐吸附辅助线、四角缩放、查看基础信息和 JSON、锁定/解锁、删除/复制/粘贴（支持连线的节点通过左右连接点建立上下游关系）

### 摄像机

- 图片、视频与生成配置节点的图片/视频模式提供摄像机入口；支持开关摄像机提示词并选择相机、镜头、焦距、光圈
- 摄像机配置按节点保存，复制节点与生成结果可继承，刷新或重新打开项目后恢复

### 全景图与导演台

- 工具栏「导演台」左侧提供独立全景图节点；生成成功或导入的 2:1 全景图可作为导演台环境背景
- 导演台每个节点拥有独立 3D 场景数据，登录且账号同步可用时随画布项目同步
- 内置 8 种人物、20 种姿势；支持角色、群演、基础几何体与机位快速添加、群众阵列、场景树与属性面板
- 支持机位拍摄/截图记录、镜头管理、视口比例框、九宫格、平移/旋转/缩放与定格截图
- 底部时间轴支持角色/模型/群众组/机位轨道、位置/旋转/缩放/姿势/FOV 关键帧、速度曲线与 30/60 FPS 预览
- 当前活动机位可导出固定 1280×720 30 FPS H.264 MP4；截图与视频发送到画布时自动创建节点并连线
- 本地模型文件仅保存在原设备浏览器，缺失时标记并支持重新导入恢复布置；导演台截图列表默认仅保存在当前浏览器

## 生成与工作台

- 图、视频、音频、文本与工作流创作统一走 `POST /api/v1/tasks`；创建请求必须携带稳定 `idempotencyKey`（账号内唯一防重，同键同指纹返回原任务，同键不同请求指纹返回 409 `idempotency_key_conflict`，关闭计费时仍防重）；服务器生成 `task_`/`wf-<capability>-`/`draft_` 任务 ID，`clientTaskId` 仅作前端占位映射；`execution_kind` 区分用户任务、工作流任务与内部草稿，普通 worker 不领取工作流/草稿。任务查询/列表/批量/删除走 `/api/v1/tasks*`；文本流式走 `/api/v1/tasks/:id/text-events`（SSE，`textOptions.stream:false` 时同步返回全文）
- 任务状态机 `queued → running → succeeded | failed | cancelled`；任务成功先持久化结果与 `settlement_evidence_json` 证据快照并交付，再在同一事务尝试结算：业务性结算失败不回滚成功任务而将账单置 `uncertain` 等人工核对；失败/取消仅在确认未提交上游、无交付/媒体恢复/结果保存失败时退款，否则 `uncertain`；结果保存失败写 `failed` + `result_persistence_failed` + 账单 `uncertain`，绝不静默退款（见 [ADR 0007](../adr/0007-task-delivery-billing-reconciliation.md)）；工作流任务为短事务预建任务与不可变计划 + 事务后提交 + 真实上游请求号同事务绑定 + 补偿（见 [ADR 0006](../adr/0006-workflow-task-two-phase-commit.md)）
- **删除是从历史移除而非取消**：`DELETE /api/v1/tasks/:id` 只隐藏当前账号任务（重复隐藏幂等），不取消运行、不退款、不删除文件/素材；前端先确认“从历史移除（运行不会停止，仍可能继续计费）”，取消运行需单独操作。公开列表/详情/批量/取消与工作台恢复排除隐藏任务与内部草稿（`execution_kind=agent_draft`）；Agent 思考步改走同步流式 LLM Gateway（`ExecuteDirectTextStep`），不再写入异步 `tasks` 表或 `task_text_delta` 轮询；轮次生成任务数/视频秒数只统计媒体生成任务，不含对话或视频分析模型步。隐藏任务仍由后台收敛并在满足条件后回收正文，保留最小防重回执
- **AI 创建工作流草稿**：`POST /api/v1/workflows/agent-draft` 必填 `idempotencyKey`，处理中返回 `status=processing` 不返回空草稿；新增 `GET /api/v1/workflows/agent-drafts` 与 `GET /api/v1/workflows/agent-drafts/:id`，仅本人在成功完成后 24 小时内取回，读取不续期、过期不可读；草稿不进入任务历史、活跃统计或素材库，跟随全站计费开关（关闭时仍生成并记用量/日志、不预建账单不扣费）
- 后台收敛与人工复核：`billing-reconcile` worker 按游标收敛“任务终态但账单仍 reserved/running”；`billing-auto-refund` 默认关闭，开启后严格排除已交付/媒体恢复/结果保存失败/上游成功证据/`uncertain` 订单；新增独立 `workflow-result-convergence`（后台收敛已提交工作流任务，不依赖页面刷新）与 `task-content-cleanup`（清理到期草稿正文与可回收隐藏任务正文）worker。管理员通过 `GET /api/admin/billing-orders` 查看 `reviewVersion`/`allowedActions`，使用 `POST /api/admin/billing-orders/:id/reconcile`、`POST /api/admin/billing-orders/batch-review`（1–100 条，支持 `reconcile/settle/refund`，逐项返回结果）与 `settle-uncertain`/`refund-uncertain`/`restore-refunded`（全部校验版本、证据与备注，CAS+审计）处理待核对；活动任务只核查不改账，`restore-refunded` 以 `action=charge|waive` 显式补扣或免除，晚到成功不自动补扣；旧通用单条/批量核对入口已移除
- 任务支持停止（单条停止、并行任务互不影响）、失败重试、刷新/切页/重开恢复；视频任务由后端全局轮询并回写结果
- 生成结果物化：任务成功后由浏览器登记 `resource:` 资源与素材（每任务输出只登记一次）；结果不再包含 data URL/大段 base64，内联结果且对象存储不可用会失败
- 画布、工作台生成结果支持本地 WebP 缩略图缓存（后台最多并行两张），画布放大与大图查看使用原图
- 多图结果以图片组节点展示，支持叠卡预览、展开查看、主图切换与版本历史（切换、删除非当前版本、取出为独立节点）
- **生图工作台**：复用画布紧凑图像设置面板，支持尺寸/质量/生成张数/参考图、侧边或底部布局、分类筛选、历史同步与按原卡片配置重试
- **视频创作台**：本地记录、刷新恢复、失败详情、远程视频下载、登录后历史同步与按原模型/参数重试；支持 Seedance 等模型的分辨率/时长/参考音频视频约束；参考素材选择、模式切换、展示、报价与提交/重试共用规范有效输入（去重、顺序、模式与模型上限交集），未参与当前模式的引用保留草稿并提示，参考视频按实际使用资源与已知时长报价
- 前端生成运行时统一为 `web/src/shared/generation-runtime.ts` 单轨状态机（`xstate`），通过端口注入节点/素材/任务能力，工作台与画布共享；不再保留旧双轨执行器

## AI 渠道、计费与存储

- 云端渠道：模型目录/逻辑模型由 `channel_models`、`logical_models*`、`channel_model_price_tiers` 管理；选模硬切为 `logicalModelId` 或 `input.config`（系统 `channelId`+`model`），不再支持旧 `/api/v1/images/*`、`POST /api/v1/videos`、`/api/v1/audio/speech`、站内 `/chat/completions`、`/responses` 等端点
- 协议执行：统一声明式协议插件（`plugin-packages/*.yingce-plugin`）；未安装或未绑定可用协议时任务失败关闭，不回退手写 provider
- 渠道边界：本地/自定义渠道已全面下线，任务请求不再携带 `baseUrl`/`apiKey`/`secretKey`/`headers` 等渠道凭据；系统渠道凭据仅在服务端加密保存，任务输入只允许系统 `channelId`+`model` 或 `logicalModelId`
- 计费：算力账户/流水/预占/结算/退款/待核对/人工复核、充值商品与库存原子预留、兑换码（整数微积分 `amountMicrocredits`）、会员周期；管理端可配置积分策略、自动退款与销售开关；账本运算使用受检整数溢出保护。`creditsEnabled` 关闭时任务与工作流草稿仍可生成、记录用量/日志并保留任务级防重，但不预占、不创建账单、不扣费；开启时创建事务内预占
- 支付：支持支付宝网页支付与微信 Native 等 RPC 支付插件（`cmd/payment-alipay`、`cmd/payment-wechat` 与插件包）；配置字段单一来源（`siteOrigin`、支付宝必填 `sellerId`）、插件版本不匹配返回 `requiresReconfigure`；通知验签/大小上限/时间窗/幂等履约、事务内入账、过期关单、全量游标对账（详情真实分页 total）；`payment_orders.provider_trade_no` 部分唯一索引（空值除外）保证同一渠道流水号最多入账一笔订单
- 支付异常：关单后收到真实支付写 `payment_anomalies` 一等记录，管理端按状态/渠道/订单/时间列表与详情，处理 `open → resolved|ignored`（备注必填、可登记外部退款流水号、CAS+审计）；**不实现网关自动原路退款**
- 存储：对象存储 Provider 与位置快照归 storage 模块（公开存储配置唯一来源 `GET /api/storage/config`）；已接入 AWS SDK v2（S3/兼容 S3，含七牛 Kodo S3 兼容协议）、火山 TOS 官方 SDK、阿里云 OSS 官方 SDK、腾讯 COS SDK；云 SDK 请求统一注入 outbound 客户端并支持取消
- 资源：`resources` 为用户媒体与生成结果真相源（`resource:{id}`）；访问统一经访问策略与 `/api/v1/resources/access` 批量解析；写入先对象后 DB、删除走 `resource_deletion_jobs` outbox（独立超时 context、失败退避重试）；隐藏任务/到期草稿清理正文后自动回收不再被任务/素材/画布/历史/日志/创作工作流/用户生图历史引用的资源；离线上传走 `resource_offload_jobs`；PostgreSQL 并发同 `uploadKey` 幂等
- 上传与配额：支持普通上传分片与分片上传会话（`/api/v1/uploads`、`PUT /uploads/:id/chunks/:index`、`POST /uploads/:id/complete`）；`upload_reservations` 以 `reserved_bytes`/`status`/`expires_at` 在同一事务按 `used + active_reserved + size <= quota` 预留配额，完成/失败/过期结算或释放；分片合并失败保留分片可重试（仅成功消费/取消/过期清理删除目录）；同一 `uploadId` 并发/重复 `complete` 幂等
- 出站安全：统一 `platform/outbound` 处理 HostPort（默认端口/IPv6/host:port）、本地 DNS 解析与全地址校验、代理 IP 直连保留 SNI/Host、多 IP 失败切换；`MCP_ALLOWED_PRIVATE_HOSTS` 与 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` 相互独立；AI 视频代理写响应头前校验状态、`video/*` 内容类型与 Content-Length，超限返回 413 或中断响应，不伪装完整 200
- 管理端存储设置：连接测试票据（HMAC `testTicket`，不落库）、密钥加密与脱敏（仅返回 `hasSecretAccessKey`/`hasSessionToken`）、公网地址与私网代理默认关闭

## Agent 与本地连接（`mfn-bridge`）

- 画布内创作 Agent（Go+Pi 服务端持久化 Run）：支持文本问答、同步流式 LLM 思考步（零延迟直传 SSE，脱离异步 `tasks` 队列）、生成图片/视频/音频/文本、读取选中节点与上游引用、三档会话权限（`request_approval`/`read_only`/`auto`）与逐笔收费审批、持久等待表单与审批续接、确定性项目检查点、长期记忆/画像、原生工具调用与逐调用参数纠偏、历史会话重命名与不可复用墓碑删除、重试、插入画布、Skill 选择与七类上下文用量统计
- 视频分析：登录用户可通过视频引用/Skill 分析本地文件、已有 URL 与账号存储视频画面，服务端按来源解析并用 FFmpeg 取帧，按时间戳返回画面观察；模型不支持视觉时明确提示而不是假装已看图
- 一核双模本地连接（`mfn-bridge` & `mfn-bridge-desktop`，后台 `localBridgeEnabled` 总控开关默认关闭）：
  - **方式一（桌面客户端 + 反向 5 大本地创作能力 + 本地 MCP Host）**：Tauri 2 极薄桌面壳（WebView 零 `shell`/`fs` 权限）+ 零 CGO Go 核心，经 OAuth Device Code 与本机 Ed25519 密钥对（系统密钥库）建立 `WSS /api/bridge/v1/connect`，通过两阶段 30s `StartPermit` 安全门与网页/桌面双层审批安全调度本机 **5 大确定性创作能力**（本机 ComfyUI、剪映草稿工程导出、FFmpeg 音视频媒体质检、本地参考资料库 RAG、本地第三方 MCP 插件宿主，另含基础硬件探测；已彻底移除远程 Shell 与 `WorkspaceRoots`）；
  - **方式二（CLI + stdio MCP + 多文件 Skill Pack）**：短命令 `mfn` 与 `mfn mcp` 免浏览器直连 `/api/bridge/v1/*`，原生支持 13 类一等节点（含 `note` 便笺）画布读写编排、资源上传下载、模型 Schema 探查及服务端单源 `external` 全量工具调用，一键探测并无损武装 Claude Code、Codex CLI、Cursor、Antigravity、Windsurf、OpenClaw 6 大终端 Agent；
  - `mfn-bridge comfy-worker` 子命令统一承载管理后台系统级共享 ComfyUI 工作流渠道客户端轮询与恢复

## 提示词、素材与 Skill

- **提示词库**：前台按标题搜索、标签/来源筛选、查看详情/封面/结果图、复制、加入我的素材；管理端支持提示词与分类的增删改查维护
- **我的素材**：支持文本/图片素材新增、编辑、删除、搜索、类型筛选、分页、复制/下载；未登录保存在游客 IndexedDB scope，登录后同步到账号；云端优先返回 `resource:`；支持文件夹分类
- **服务器素材库**：按标题/类型/标签搜索筛选、查看详情、复制文本或图片链接、加入我的素材或插入画布；管理端可维护
- **Agent Skill**：系统 Skill、登录用户 Skill 与游客本地 Skill 统一选择（最多 5 个）；系统 Skill 支持目录与 Markdown/文本附属文件（全仓内置 Skill 均适配平台真实 49 工具，不含不可执行外部脚本）；单个根内容/附属文件最多 20000 Unicode 字符；全新数据库首次启动事务内 seed 内置 Skill

## 账号、认证与后台

- 认证：浏览器 HttpOnly Cookie（`mfncanvas_access` Path=/api，`mfncanvas_refresh` Path=/api/auth）+ CSRF 同源校验；机器 Bearer（`/api/auth/token*`）响应返回 token 且永不写 Cookie；认证双轨严格隔离、不回退
- 登录/注册/短信登录/找回密码/账号安全（设密、换绑手机、注销、会话管理）；图形验证码与短信频控；短信仅使用配置的一家厂商；生成操作键按账号 scope 持久化并在重试/刷新时复用；主动切号本地保存失败保持原账号并提示导出/重试，登录失效/登出强制隔离旧账号内容
- 管理后台：系统设置（公开/基础/短信/存储/渠道/功能开关/运行时配额/首页走马灯/常驻通知；设置分区保存事务内行锁并发安全、严格 JSON 解析）、提示词（全量无 500 截断）、素材库、用户/分组（管理端用户严格 DTO，只接受白名单字段，credits 为 typed 投影）、模型与渠道、逻辑模型、支付与账单（支付异常/对账分页/账单核查与批量审核/人工核结与显式补扣免除）、充值/兑换码（库存原子预留）、日志中心（排障/计费视图、CSV 全量账务、媒体查看，失败日志不写入强制滚动删除）、审计事件、插件管理、系统 Skill
- 日志与统计：`api_call_logs` 记录上游调用请求/响应快照（脱敏截断）、Token/媒体用量、计费与生成内容快照；管理端按保留策略手动/定时清理；运营总览核心指标失败返回错误、附加分区返回 `available:false` 与错误信息而不伪装 0，报表查询下推时间/状态过滤与 keyset 分页
- 运行时观测：structured slog（JSON/text，错误文本脱敏）、中间件顺序 `RequestID → AccessLog → Metrics → Recover → CORS → CSRF`、`/healthz`、`/readyz`、带 token 鉴权的 `/metrics`；worker 统一接收 ctx、可取消、可等待并纳入优雅关闭（`Lifecycle` 并发安全、调度器关停超时）

## 前端模块（`web/src/features/*`）

| Feature | 职责 |
| --- | --- |
| `auth` | 登录/注册/短信/找回表单与认证 API、会话 store、协议与验证码组件 |
| `account` | 独立个人中心（`/account/*`）：安全、账单、充值、偏好设置、长期记忆与更新日志 |
| `canvas` | 画布工作区（`workspace/[id]` 页面私有结构、`components/` 可复用组件、`connection/`、`editor/`、`generation/`、`interaction/`、`lib/`、`media/`、`services/`、`stores/`、`viewport/`）、生成运行时接入、同步/租约/实时 |
| `workbench` | 生图工作台、视频创作台、模型/媒体设置与选择器 |
| `assets` / `asset-state` | 素材与服务器素材库 UI；`asset-state` 承载素材持久化 store 公共入口 |
| `prompts` | 提示词库展示、详情与复用 |
| `workflows` | 创作工作流列表、编辑、变量表单与执行 |
| `inspiration` | 灵感/案例内容浏览 |
| `plugins` | 插件中心与用户插件状态 |
| `bridge` | 本地连接中心（`/bridge`、`/bridge/pair`）：双模式接入引导、防钓鱼配对确认、设备/本地 MCP/运行记录/人工核对管理、Skill `.zip` 动态打包与画布底栏连接胶囊 |
| `layout` | 顶栏、侧栏、账号弹窗、全局初始化与主题 |
| `runtime` | 运行时组合根：显式构造并安装具名强类型端口（session/canvas/assets/generation）、绑定账号会话协调与状态端口适配；无字符串注册表 |
| `admin` | 管理后台全部页面与管理端 API/表单 |

边界规则：feature 之间只经对方 `index.ts` 或 `web/src/shared/` 交互；请求层唯一为 `web/src/shared/api/client.ts`；类型统一位于 `web/src/shared/types/` 或对应 feature 类型目录（不再保留游离的 `web/src/types/` 目录）。

## 当前限制

- 团队功能未上线：仅保留 `internal/modules/billing/team` 的模型、仓储与单测骨架，以及 `teams`/`team_memberships`/`credit_transfers` 表；不挂载团队路由、无前端团队入口，画布与素材按个人空间处理
- 画布更适合桌面端使用，移动端触控体验尚未系统完善
- 火山方舟参考视频/音频等需要公网 URL 的场景，浏览器 `blob:`、localhost 与内网地址无法直接使用
- 外部模型渠道、真实支付与云存储的完整联调仍依赖独立环境配置；支付/协议/存储由契约、mock 与本地服务覆盖；Docker 与 PostgreSQL 16 已在本机隔离环境验证，托管 CI 仍需提交后实跑。
- **明确不做**：不兼容旧数据库/旧浏览器持久化；不实现支付网关自动原路退款（`payment_anomalies` 仅登记人工处理结果，后续需要自动退款须扩展支付插件协议并单独审计）；不保留本地/自定义渠道或旧兼容字段

## 收口状态

- 后端按 17 个业务模块（`settings/knowledge/poselibrary/logs/users/auth/storage/billing/channels/payment/generation/canvas/workflows/bridge/agent/analytics/admin`）与前端按 14 个 feature 组织；旧 `internal/service`、`internal/handler`、`internal/repository`、`internal/model` 不再参与构建，数据表归属与公开 DTO 约定见 [ADR 0001](../adr/0001-modular-monolith-dag.md) 与 [数据库说明](../backend/backend-database.md)。
- 本版本已落地任务幂等/执行归属/隐藏与正文清理/后台收敛、AI 工作流草稿 24 小时取回与全站计费开关、账单核查/批量审核/显式补扣免除与只读查单接入、支付渠道流水号部分唯一索引、前端具名强类型运行时端口/稳定操作键/历史移除与账号隔离；用户可见行为与接口以上文及 [接口响应约定](../backend/api-response.md) 为准。
- 真实切换/发版前的生产窗口、在途数据核对与回滚演练按计划需单独授权；当前未执行部署或清库。
- 当前可测项、实际执行过的验证命令结果、已知待人工确认项与未验证环境（真实支付/云存储凭据、托管 CI、生产切换等）统一记录在 [待测试](../progress/pending-test.md) 与 [TODO](../progress/todo.md)。
