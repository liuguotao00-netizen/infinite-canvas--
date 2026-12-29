# CHANGELOG

## Unreleased

+ [新增] 无限画布 10 节点视觉工具链、Agent 批量并发编排与重叠功能 5 项硬切补齐（v10）：① **画布 10 基础节点与 Studio 工具链**：`canvascap` 基础节点从 8 种扩充至 **10 种**（新增非破坏性实时调色 `colorgrade` 与浏览器端离线图像预处理 `media-conversion`，含一键下载 PNG 与多输入冲突阻断）；引入 Three.js 自研双投影（720° 球面 / 360° 柱面）全景图查看器（替换 `@photo-sphere-viewer/core`，支持零复制直连上游图预览与稳定同步四向截图）、3D 视角球与 AI 打光无暗罩侧边悬浮面板（含 8 套轻量 WebP 真实光影预设图，彻底删除旧居中 `<Modal>` 双轨）、端侧 MediaPipe 人脸表情工作台与人像质感微调、快捷宫格拆图、多版式不对称拼图工作台、裁剪精修与 FFmpeg WASM 复用多视频拼接；② **后端 Agent 9 子包单向 DAG 与可靠性加固**：`agent/application` 拆解为 5 零 DB 纯子包（`toolgate`/`tools`/`mediainspect`/`prompting`/`stuckguard`）+ 4 窄仓储子包（`payment`/`waiting`/`mediabatch`/`memory`）并由 `TestAgentSubdomainLayering` 与 `TestAgentApplicationServiceScaleGuard` 永久守卫；新增第 19 张 Agent 表 `agent_media_batches`（全库 **93 张业务表 + 1 张 `schema_meta` / 343 个索引**）、`waiting_media` 零轮询终态推送中枢与 **39 工具**规范源（新增 `generate_media_batch`/`media_batch_control`、`canvas_inspect_image`/`image_annotation_render`/`image_text_detect` 准备类视觉工具与 `skill_search` 按需技能检索，前端 `POST /api/v1/agent/runs` 硬切 `pinnedSkillIds`）；补齐多路线安全上下文预算交集、失败分类自适应退避、按 `toolName` 持久化参数纠偏双计数、崩溃历史配对修复与 5 分钟无进展静默卡死守卫；③ **前端 Agent 四层重组与 5 项重叠体验硬切**：前端 Agent 重构为 `primitives → core → hooks → ui` 四层架构并拆分 `web/scripts/boundaries/*.mjs`；活动任务面板补齐直接取消任务、实时耗时与预扣积分；Agent 审批卡「直改规格」彻底移除硬编码静态选项并三端接入共享权威能力面板（`ModelPicker`、`ImageSettingsPanel`、`ContractVideoSettingsPanel`、`ContractAudioSettingsPanel`）；提示词面板补齐点击参考卡片插 `@引用`、底边拖高、字号调节、智能引用（`Tab` 自动联想与一键全文补全）、放大弹窗直连生成与文本 1–15 份并发派生；右键菜单补齐单/多选 `复制节点 (⌘C)`、多选精确下载计数、`duplicateNode("copy" | "variant")` 双语义、文本「用文本生图」与「复制文本」
+ [调整] 全仓周边关联模块双轨与盲区彻底根治（v9）：① **画布运行态与安全闭环**：后端 `IsRuntimeTransientNodeMetadataKey`（`canvas/document/document.go`）与前端 ZIP 导入（`canvas-zip-import.ts`）补齐 6 个 `videoDraft*` 与 `taskBackend` 清洗（普通保存完整保留就绪样片，复制/回滚/撤销/强删/导入杜绝残留 `final_generating` 永久锁死）；`canvas_media_versions` 登记接口同源校验全部 5 个 JSON 字段内嵌 `resource:` 归属（防填他人资源 ID 阻断 GC）；公开分享白名单补全无敏感创作参数与只读 `draft_ready` 样片徽标，跨账号克隆自动清理悬空 `generationType: "edit"` 与 `videoDraft*`，分享页 `MediaBottomInfoOverlay` 隐藏「未上传」误报；ZIP 导入导出、媒体版本（`GENERATION_KEYS`/`RESTORE_CONFIG_KEYS`）、复制粘贴与冲突归类全面闭环 `metadata.mask` 与 `metadata.references`（跨账号断链自动剥离杜绝保存 409）；② **Agent 审批卡重报价与媒体工具根治**：`ReviseAction`（`action_edit.go`）以 `toolcatalog` Schema 为唯一白名单过滤空串占位并支持 `d.Selection.Media[mode]` 合并与显式置空回默认（同步升级审批卡前端 `QuoteEditor`），根治真实预检下修订媒体审批卡必报 400 的缺陷；`media_image.go` 补全 `reuseNodeID` 清理与 `vquality`/`videoOperation` 透传，`agent_media_command.go` 修复「1–2 张参考图 + 参考音频」推导为 `reference_to_video`；③ **逻辑模型投影、样片报价、帧率与管理端对齐**：`logicalModelToCatalogCost` 完整投影公开逻辑视频/图片模型全部 `options`/`inputs`/`processing`/`draft` 能力；打通 `ModelRequestIntent.videoDraft` + `useBillingQuote` 样片报价全链路（含 `.supported` 守卫）与视频工作台样片分辨率锁定；`ContractVideoSettingsPanel` 改读写精确整数 `fps` 并闭环 `CanvasNodeMetadata.fpsBand` → `buildGenerationConfig` → `backendGenerationTaskInput` 写入 `providerOptions[protocol].fps`，物理删除单层转发壳 `video-settings-panel.tsx`；移除后端 `capability_sku.go` 残留 `"video_to_video"`、`workflows`/`seedance-video.ts` 旧 `low`/`medium`/`high` 别名及 `volcengine-ark-seedance-25`/`haryai` 协议包 `providerOptions.*.draft` 死双轨（同步 `yingce-plugin-packages.lock.json` 129/129 一致）；打通 `PluginProviderCatalog` → `bindable-protocols` 透传 `videoDrafts`、逻辑模型能力预览投影 `videoDraft` 与管理端渠道模型/价档/逻辑模型表单校验对齐；④ **工作台/素材库解码器硬释放与体验收口**：修复 `AssetFormModal` 带封面视频/音频误挂 `<img>` 裂图；`ResourceVideo`/`ResourceAudio` 全线接入 `releaseMediaElementDecoder` 硬释放，新增 `ResourceVideoThumbnail` 截帧释放并落地至 `AssetMediaPreview`、`ReferenceVideoStrip` 与 `video-gallery.tsx` 单活跃槽位网格（恒定 ≤ 1 活跃 `<video>`）；修复生图/视频工作台存素材串用 `prompt`、历史载入漏 `imageResolution`/`imageParameters` 与退不出 `"draft"`、删日志误清在途 `pending`、工作流 `surface` 对齐，生图工作台 `maskEdit*` 全面升级为 `annotationEdit*` 并在 `ResultImageCard` 补齐入口；清理 `image-size-picker.css` 孤儿规则与未定义变量、补全 `file-storage.ts` 裸键 GC 收集并同步 3 份画布文档
+ [调整] 全仓前后端双轨代码与旧实现彻底硬切清零（v8）：① **后端安全/计费/契约单源根治**：`videoDraft` 硬切纯平铺单源解析（删除嵌套 map/struct 校验绕过 + 严格 `string` 校验），封堵 `metadata.providerOptions` 注入 `draft`/`draft_task_id` 旁路并深拷贝清洗；将样片分辨率单源归一化前置到选路与 `priceTierId` 绑定之前并打通逻辑模型目录投影/选路过滤 `video.Draft`（同步补齐前端 `PublicLogicalModel.videoDraft` 跨端接入与删除 `config.draft` 死字段）；全仓视频分辨率归一化统一收口至 `shared/billingrules.CanonicalVideoResolution`（删除 `billing_quote_context.go` 重复副本与多轨互掐、补全 Seedance 2.5 `"4k"` 预设、清理 `low`/`medium`/`high` 旧别名）；`CountBillingImageInputs` 统一优先统计顶层 `referenceImages` + 有效 `mask`（空 `"mask": {}` 清洗且不计费）；`video_processing.go` 移除 `duration_ms` 旧键回退并按执行/报价双态封堵 `fpsBand` 绕过 `FPSOptions`；删除 `DirectTextStepRequest.Input` 无类型兼容层、`DecodeCanvasOperationsReceipt` 旧回执回退、零前端引用的 `provider_style.go`、`regionMaskNodeId`/`versionOfNodeId` 僵尸合同及多处重复/纯转发包装，并修复 `task_create_entry.go` 事务内升成片绑定复核 TOCTOU；② **前端画布与工作台彻底单轨对齐**：`@` 提示词输入三轨合一（`CanvasConfigComposer` 迁入 `CanvasPromptChipInput`、`CanvasResourceMentionTextarea` 清死代码并修复丢失 `@`、`videoMentionIssue` 走权威 `extractReferencedMediaNodeIds`）；物理删除旧 `CanvasNodeMaskEditDialog` 与 `IMAGE_MASK_EDIT_PROMPT_PREFIX`，生图工作台与画布共用共享 `ImageAnnotationDialog`（画布组合根注入同源加载器零违分层），并彻底根治区域/涂鸦标注结果节点点击「重试」持久化 `storageKey`（参考图 + `mask`）；视频工作台对齐画布单轨（修复后端同步擦除 `task.draft`、补齐多分辨率成片选择与 `referenceOnly`、统一「样片/生成成片」文案），画布侧统一 `buildGenerationConfig` 裁决 `videoDraft: false` 不继承全局样片、补齐刷新停止/落盘失败回滚原样片（`status: "success"`）、4 个新 `videoDraft*` 全量清理与切模型保留合法 `mode`，删除 `executeGeneration` 废弃 `draftTaskId`/`retry` 参数；视频悬停速览接入权威 `AudioPlaybackService.hasActiveAudio()`、全仓消除直挂 `<ResourceVideo>` 与历史版本视频 `<img>` 裂图、主画布全屏预览卸载 `activeVideoNodeId`、全仓统一 `shared/lib/media-decoder.ts` 硬释放原语；恢复 `showImageInfo` 控制底部信息条并清 `NodeExternalHeader` 死代码、消除工具条与 `⋯` 菜单 `resize` 双轨及 7 组同义命令键、单源 `normalizeCameraControl` 与 `try` 内安全调用、重命名 `canvas-image-angle.ts`、清零 7 个僵尸 `CanvasNodeMetadata` 字段、修复 `canvas-file-upload.css` 8 个未定义 CSS 变量并清理全仓孤儿 CSS 选择器
+ [新增] 画布四项定点体验与 SD 2.5 视频样片全链路升级（v7.1）：① 可视化多框区域编辑弹窗（`CanvasNodeRegionEditDialog` + `media/domain/image-region-edit.ts` 纯域 + 组合根注入防 CORS 适配器），支持拖拽/缩放 `#2f7cf6` 编号框、撤销重做、`@区域N` 芯片提示词双向同步、模型/参数选择与能力自适应提交（双图蓝框参考图 + OpenAI 透明通道 `mask`），彻底移除旧 4 坐标 `regionBBox` 与黑白不透明 `regionMask`；② 新增 8 色自由涂鸦标注与单/多图自适应按标注改图弹窗（`ImageAnnotationDialog` / `CanvasNodeAnnotationDialog`，画笔/橡皮/笔刷滑杆/笔触撤销重做；`annotation` 合成 PNG 本地另存为新图，`annotationEdit` 提至主悬浮工具条并自动按模型参考图上限分流双图透明层或单图合成降级），彻底移除全仓旧单色涂抹 `maskEdit` / `CanvasNodeMaskEditDialog` 双轨；③ 统一升级画布 `@` 芯片输入框（`CanvasPromptChipInput`）为「`@标签` + `18×18` 内联缩略图预览胶囊 + 180ms 悬停大图浮层 + 点击全屏预览」，覆盖主画布提示词、Config 组装提示词、Agent 对话与区域标注弹窗；④ 摄像机控制（`CanvasCameraControl`）升级为居中 `Modal` 彻底根治图片浮动面板脱离 `[data-node-id]` 弹不出的现网 Bug，补齐草稿态确认应用、关闭开关保留参数、单源 `buildCameraPrompt`、配置摘要栏、一键复制提示词、重置参数与首尾循环切换；⑤ 视频节点在严守全画布恒定 ≤ 1 `<video>` 解码器、原始 `renderLOD === "full"` 与音频互斥红线下接入 350ms 延迟 / 3 秒静音悬停速览（自动覆盖主画布与公开分享页），并收口唯一浮动面板 `CanvasVideoDraftActions`（300px 精简多分辨率升成片卡片 + 原地升级与失败回滚 + 左上角只读样片徽标，硬删右上角旧写死 1080P 按钮与 5 层 `onConvertDraft` 透传），同步根治 SD 2.5 视频样片前后端 5 处真断链（修复前端 `referenceOnly` 误杀、透传 `finalizeResolution`、后端 `protocolRequestFromInput` 映射 `VideoDraft` 与字段裁剪、草稿能力校验、锁原渠道路由/协议绑定与禁止跨渠道切线）
+ [新增] 画布核心底盘 v6.0 三主轴硬切升级与全栈结构性根治：新建纯共享能力包 `internal/shared/canvascap`（8 节点 + `character` 变体、`director -> image/video` 与 `metadata.accentColor` 契约、`±1e6` 坐标硬上限、`SnapshotHash` 与语义快照分离）并接入 `archtest` 跨端双向门禁 `TestCanvasCapabilityCrossEndContract`；新增 `agent_canvas_mutations` 表（含 `undone_snapshot_hash` 保证断链/运行态清洗后 100% 幂等重放）与 `POST /api/v1/agent/runs/:id/undo` 事务内原子 `AgentBusy` 守卫 + 双哈希 CAS 单步精准撤销（硬切移除旧 `ReverseCanvas` 与 `actions/decide` 的 `decision="undo"` 双轨，撤销仅替换语义字段完整保留聊天/视口/面板，前端 `CanvasToolCall` 行内直接展示「撤销此步」与 `canvas_undone` 幂等同步）；`ApplyCanvasOperations` 事务解析压至 1~2 次、租约短路、消除多余 `SELECT *` 且常规快路径省略全量 `project` 响应体；公开分享页零双轨接入虚拟化/LOD/Leafer/单槽视频/预览弹窗；主画布连线改用精确控制点包络空间索引 + 数学几何命中（常态 0 连线 SVG DOM，Group 背板零遮挡）；小地图静态画布免重绘消除双视口框；`canvas_projects` 新增 `preview_thumbnails_json` 4 图封面列并点亮画布卡片多图拼贴封面（`h-40` 沉浸式底部黑渐变悬浮信息/操作层）；根治 ZIP 导入导出 4 项叠加 Bug 与远端上传失败状态码透传中止；智能对齐吸附全面补齐跨边吸附、缩放自由/等比吸附、三类等距自动吸附、Leafer 恒定屏幕字号洋红间距胶囊、`Alt` 实时关闭零回弹及缩放 60fps 连线实时联动；全仓统一 `shared/assets` 单源资源提取/重写/多 URL 文本精准剥离与文本节点反向守卫、`CloneSharedCanvasProject` 切换基于 `PublicCanvasProject` 白名单投影（含 `videoPreview` 与嵌套 `assetId` 清零）+ 零下载配额预检/原子记账 + 单节点断链宽容剥离、`RestoreCanvasHistory` 剥离顶层瞬态与 ID 长度校验、`canvaslayout` 前后端 `NaN`/`±Inf`/锁定组障碍对齐、统一单源 `getCanvasHiddenNodeIds` 闭环折叠分组 6 处交互、单实例视频就绪与截帧记忆回退、瞬态进度全链路 `projectId` 镜像同步与自动回收、xstate 抢占自动释放手势租约与唯一快捷键中枢、ADR 0008 冲突恢复无竞态持久化序、空白草稿全通道零远端 404/WS 泄露、客户端诊断独立无条件每日清理与最新事件优先指纹/截断
+ [调整] 管理端精简与审计分层治理：移除冗余全站算力流水页 `/admin/credit-logs` 与 `GET /api/admin/credit-logs` 接口（保留用户详情抽屉「算力流水」Tab 并精简列）；审计日志跨 10 张业务表名称水合与管理员用户名检索归口至顶层 `admin` 聚合模块（`internal/modules/admin/service/audit_hydrate.go`），`internal/platform/audit` 彻底回归纯单表基础设施零业务表耦合；媒体节点（图片/视频/全景图）尺寸与上传状态统一迁至内部底部黑色渐变悬浮条，音频迁入播放器顶栏，修正节点下载/云传文件名前缀重复与长标题编辑态滚动裁剪

+ [新增] 画布底层与全栈架构硬切升级：主画布单实例按需视频激活（恒定 ≤ 1 解码器 + 150ms 封面淡入 + 播放进度 LRU 续播 + 清零 5 处列表/徽章隐蔽 `<video>`）与远景展示级缩略图护栏；零派生防重渲染体系（5 个高频 Map 结构保引用 + 非几何变动跳过 R-tree 重建 + 50 字段 `areCanvasNodePropsEqual` + 精准 `useCanvasNode`）；唯一编译期声明式节点注册表（硬切删 `workspace/constants.ts`）与 `xstate` 9 态互斥交互模态状态机；瞬态上传/任务进度彻底迁出持久文档（删除 `fileUploadProgress` + 后端写前守卫保留 `taskUpdatedAt`）与单入口空白草稿延迟物化（10 条 LRU + `history.state` 刷新恢复）；单节点 `CanvasNodeErrorBoundary` 故障隔离与全栈客户端诊断闭环（`client_diagnostic_reports` 表 + `fingerprint` 聚合指纹 + 限流上报 + 7 天定时清理 + `/admin/logs` 视图）；物理删除旧同步 `<Popover>` 升级为唯一 `<CanvasSyncOutboxDrawer>`（含冲突态自动备份并采用云端最新安全逃生通道）；`CanvasProject.connectionStyle`（`bezier`/`step`/`straight`）全栈一等同步、公开分享分组/线型保真、三层共用几何引擎、唯一拖拽核心端点重连与贴边防重叠落点
+ [新增] 画布底座与基础体验硬切升级：服务端整画布定时历史快照与时空回滚（`canvas_snapshots` 表，5 分钟节流留存最近 20 份、回滚前强留前置快照、自动自愈已强删断链媒体）；前后端统一确定性布局引擎（`internal/shared/canvaslayout` 硬切替换 Agent 旧 4 列网格，8 组共享黄金用例双端对账）；同账号画布复制与公开分享页跨账号深克隆（事务外媒体独立拷贝与零孤儿回滚）；`group` 分组支持折叠/展开与 7 色语义背板；悬浮工具条优先级自动折叠；补齐 `Mod+F` 快捷搜索定位、`Shift+Mod+F` 专注模式、`Alt+L` 批量连线、参考栏拖放原地替换、右键复制图片 PNG 与选区批量下载、跨节点多图对比/拼图以及全景图当前视角与四向视图导出
+ [调整] 画布与 Agent 根治方案全量落地：本地优先同步冲突重放/远删核实与恢复副本、素材身份与媒体版本生命周期（强制父画布/节点/父版本均存在，彻底移除 `pending_reason`/`canvas_version_pending`；软删除 7 天保留回收）、`POST /api/v1/assets/by-resource-keys` 批量资源键回查、画布编辑历史/交付保护与依赖重算、账号生命周期与存储清理、支付对账明细补齐 `providerTradeNo`/`amountFen`/`currency` 与后台合同收口
+ [调整] 计费与授权：逻辑模型 `unified`/`channel` 双定价与独立供应商成本快照（参考视频按总秒数对齐计费口径）、统一 `billingrules` 数量/成本/结算口径、三档会话权限（`max_credits_microcredits`/`max_generation_tasks`/`max_video_seconds` 3 预算列）与逐笔授权、受控子任务与全链路同步无感自动切线（含本机+Redis 分布式熔断，已废除旧 C 端 15m 暂停确认态与 3 张图像拆层执行计划表）、可信轮次预算与金额语义/消费上限、媒体恢复 `refundedBilling="charge"` 同事务补扣与已退款按计费模式精确恢复
+ [调整] 画布 Agent：Go+Pi 持久化 Run 与跨轮上下文、同步流式 LLM Gateway（`ExecuteDirectTextStep`，脱离异步 `tasks`/`task_text_delta` 轮询，`billing-reconcile` 超时收敛滞留直连单为 `uncertain`）、热路径纯内存/Redis PubSub 直推 `event: agent_delta` + PG 检查点落库（`message_start`/`message_end`）、双 Runner 统一 5s 进程组关停与 `POST /v1/runs/:id/cancel` 优雅保末行、`agent-runtime/pi` 模块化拆分与 `typebox` 校验、进程级单一固定共享端口 Bridge 与不可变 `RunLeaseFence`、等待调用/审批/检查点续接、会话重命名与禁止复用已删除 `conversation_id`（永久墓碑索引 `ux_agent_conversation_deletions_scope`）、仅原生工具调用与逐调用参数纠偏（连续 3 批有界纠偏，无正文/JSON 回退）、Pi 跨进程恢复、内置 H3 与 `commerce-*` 技能同步适配真实 33 工具
+ [调整] 视频与生成输入：独立视频分析会话接口、真实 FFmpeg 解码与容器运行时、助手长视频分批分析与有限复查、画布与视频工作台统一有效输入与请求快照
+ [调整] 全栈模块化单体与数据库/部署升级：专一 PostgreSQL + 极薄 `Dialect` 方言接口与 Goose 原生 `migrations/postgres/00001_init.sql`（92 业务表 + 1 张 `schema_meta` / 339 索引，含 8 个部分索引 / 6 个部分唯一索引，新增 `canvas_snapshots`、`client_diagnostic_reports`、`agent_canvas_mutations`、`canvas_projects.preview_thumbnails_json`、`idx_users_phone_unique`、`idx_api_call_logs_health_7d`、`resource_references` 与 `canvas_projects` 标量列，移除 SQLite、`task_logs`/`tools`/`tool_favorites`、3 张拆层计划表及冗余索引；SHA-256 指纹只读预检 + 真实 PG 物理校验）；PG 连接池与超时保护 + 统一 `redis_rate` 分布式限流 + 全协程 `RecoverGoroutine` 与 `mfncanvas_goroutine_panics_total`（46 个业务指标）；后端 14 模块严分 `model/`/`dto/`、全仓非测试 Go `< 750` 行、`pluginruntime.Center` 两阶段原子切换移出 PG 事务、优雅关停 14s HTTP / 9s Agent / 12s Worker 独立分段预算；前后端零基线门禁（`TestNoUnmanagedGoroutines`/`TestRepositoryRequiresContext`/`TestNoDirectGormQueriesInApplication`/`TestNoDiscardedTxParam`/双向 `TestCrossEndStrictContracts`/`TestCanvasCapabilityCrossEndContract`/全仓 `deadcode` 零死代码；前端静态+动态环、零死文件、硬禁 `workbench → canvas`）；管理端 5 对称 `GET/POST` 设置子域硬切（删整包 `GET /api/admin/settings`）+ 单条渠道 CRUD 与 409 占用保护、匿名 `GET /api/settings` 固定 `modelChannel.channels: []` 零内部渠道泄露、短信厂商密钥加密落库、支付会员组删除源头行锁禁删 + `paid_anomaly` 兜底终态、存储模式硬切 `server_s3`、全仓 `@ant-design/icons` 迁至 `lucide-react`、清除 `"use client";` 与管理端单行路由壳、`routes.golden` 精确守卫 351 条路由；主镜像不含 Node、运行阶段内置 FFmpeg，生产使用独立 `agent-runner`（容器端口统一 3000，本地后端 8080）
+ [调整] 管理端、工作台与画布体验：前台模型入口随功能开关显示、工作台与文本节点编辑升级、生成/上传媒体规格探测、任务幂等与历史隐藏、AI 工作流草稿 24 小时取回、账单单条核查与批量审核/显式补扣免除、支付异常人工处理与支付渠道流水号部分唯一约束
+ [修复] Comfy Bridge 显式 4 态（`rejected`/`upstream_failed`/`result_persistence_failed`/`unknown`）防静默退款、RunningHub 提交后失败转 `uncertain`、任务派发 `sending/unknown` 回执核对与旧代次隔离、跨模块联合写入锁顺序与事务内复用 `tx` 防 PG 连接池自死锁、任务交付与计费一致性、人工核对消费上限、工作流后台收敛、支付/会员/兑换/对账并发与会员读取 fail-closed、Agent 权限/预算/等待时序、画布租约/限流/幂等/素材与跨账号隔离、本地持久化失败提示等稳定性问题

## v0.8.5 - 2026-12-02

+ [新增] 图片生成支持选择输出格式
+ [新增] 画布参考素材支持拖放排序
+ [新增] 画布右键支持复制节点配置信息
+ [新增] Agent 与 Codex MCP 支持视频读取分析
+ [新增] SD 2.5 样片生成与生成正片，支持自定传参转译
+ [新增] Agent 支持查看和保存会话上下文用量
+ [新增] Agent 支持查看思考过程
+ [新增] Agent 支持按需显示单个或多个选项
+ [修复] 修复 Codex Skill 切换异常和重复加载
+ [修复] 修复画布节点复制与系统剪贴板冲突
+ [修复] 修复 Gemini 误将思考图作为正式结果
+ [修复] 画布节点复制粘贴后保留批量分组和节点引用
+ [修复] 修复 Agent 视频音频请求默认沿用全局音频设置
+ [修复] 修复输入框和节点提示词框中拼音与占位文字重叠的问题
+ [修复] 修复 Grok2API 视频参考图 URL 强制被转换为 Base64
+ [优化] 优化 Agent 样式
+ [优化] Agent 的缓存命中率优化
+ [优化] Agent 支持运行中压缩上下文
+ [优化] Agent 引用 Skill 时加载逻辑优化
+ [优化] Codex Agent 支持 GPT-6.2 Sol 和 Astra

## v0.8.4 - 2026-11-03

+ [新增] S3 支持腾讯云 COS 和阿里云 OSS
+ [新增] S3 存储支持 Bucket 路径与子域名位置切换
+ [新增] 画布与我的素材支持匿名公网临时上传，链接 7 天有效
+ [调整] 图片和音频任务创建改用数据库插入
+ [修复] 本地视频云端存储状态误判
+ [修复] 修复内置/系统提示词未正确生效
+ [修复] 图片任务响应截断及结果重复入库
+ [修复] 生图历史同步失败后续记录停止同步
+ [修复] 后台 AI 日志重置查询条件未正确生效
+ [修复] 后端渠道缺少 API Key 时模型查询和测试异常
+ [修复] S3 上传改用文件 SHA-256 签名
+ [修复] 修复 MySQL 生成任务大内容保存失败导致任务卡住
+ [修复] 修复 MySQL 初始化时唯一索引建表及系统配置查询失败
+ [修复] 无图片的生成记录隐藏局部重绘入口，避免点击后页面崩溃
+ [优化] 画布连线按需渲染
+ [优化] 优化数据库短字符串字段类型
+ [优化] 优化生成任务轮询读写与数据库查询

## v0.8.3 - 2026-10-30

+ [新增] 支持 MiniMax TTS
+ [新增] 全局配置增加视频音频生成开关
+ [新增] 画布支持批量选择、拖拽上传素材
+ [新增] 画布节点拖动支持对齐吸附与辅助线
+ [修复] 修复画布提示词面板内容复制素材引用未还原 `@` 文本的问题
+ [修复] 修复画布图片素材加入素材后直接拖入画布后无法显示的问题
+ [修复] 修复 Agnes 2.5 Flash 图片和视频参数适配问题
+ [修复] 修复 Gemini 官方渠道生图比例与分辨率设置不生效的问题
+ [修复] 修复 WebDAV 特殊字符路径上传失败问题
+ [优化] 素材选择弹窗支持分类和标签筛选
+ [优化] 调整画布媒体节点提示词面板尺寸与底部控件布局
+ [优化] 视频参数面板的模型时长按钮改为滑杆并保留独立数值输入
+ [优化] 画布与生图工作台支持本地 WebP 缩略图缓存
+ [优化] 生图与视频工作台历史记录保存读取不再重复拉取完整历史

## v0.8.2 - 2026-10-23

+ [新增] 画布支持切换节点再生成方式，覆盖或者衍生
+ [新增] 后端 WebDAV 配置支持开启内网访问
+ [新增] 生图与视频工作台支持批量下载
+ [新增] 生图工作台支持局部重绘，沿用原配置并创建新任务
+ [调整] 画布节点提示词面板和双击菜单不再随画布缩放
+ [调整] TokenDance 参考素材改用默认处理链路
+ [修复] 修复视频工作台任务错误，完成，任务丢失的问题
+ [修复] 修复画布图片视频节点切换画面比例时尺寸异常缩小的问题
+ [修复] 修复画布生成图片和视频的节点比例与实际结果不一致的问题
+ [修复] 修复自定传参转译本地参考视频自动编码 Base64 写入的问题
+ [修复] 修复 ComfyUI 本地参考视频以完整 Base64 写入数据库的问题
+ [修复] 修复自定传参转译视频结果直接保存 Base64
+ [修复] 修复数据库提交失败后事务残留导致后续请求持续失败的问题
+ [修复] 修复画布自动保存请求重叠导致卡死的问题
+ [修复] 修复画布节点停止后提示词被清空不显示的问题
+ [修复] 修复自定传参转译的宽高比变量错误沿用像素尺寸的问题
+ [优化] 提高 AI 日志请求正文保留上限
+ [优化] ComfyUI Bridge 改为独立按需轮询

## v0.8.1 - 2026-10-11

+ [新增] 画布及视频工作台支持停止生成、停止失败重试和重新生成
+ [新增] 模型渠道支持自定传参转译
+ [新增] 新增 TokenDance 模型渠道，支持 OAuth 一键登录获取 Key
+ [调整] Codex Agent 禁用 Codex 内置图片生成，统一使用画布图片生成链路
+ [调整] 删除画布节点时不再立即删除任务记录，改为终态定时清理，补齐音频清理
+ [修复] 修复后台渠道配置尚未加载完成时可能以空数据覆盖原配置的问题
+ [修复] 修复停止，提交，轮询及工作流同步并发时，旧响应状态被旧结果覆盖的问题
+ [优化] 渠道拉取模型支持手动设置模型分类，未设置的模型沿用系统识别
+ [优化] Codex Agent 升级至 Codex CLI 0.159.2，更新 GPT-6.1 Sol 模型支持

## v0.8.0 - 2026-09-24

+ [新增] 新增 RunningHub 与 ComfyUI 工作流渠道
+ [新增] 工作流支持参数拉取、逐条启停、字段映射、拓扑与 API JSON
+ [新增] 新增 ComfyUI Bridge，支持设备注册、工作流发现、任务恢复和本机预览播放
+ [新增] Agent 设置支持文本请求切换流式响应
+ [新增] 我的素材增加分类，素材页面与画布侧栏支持按分类、标签筛选
+ [新增] 素材库侧栏支持分类、标签筛选，素材接口返回完整分类列表并支持查询
+ [修复] 修复 Agent 创建视频节点未按所选尺寸比例初始化问题
+ [修复] 修复画布提示词粘贴后带 `@` 的引用未正确还原为引用标签的问题
+ [修复] 修复方舟 Agent Plan 无法拉取模型列表的问题
+ [修复] 修复 Grok2API 视频轮询嵌套 `url` 未解析的问题
+ [修复] 修复画布文本节点内容无法使用滚轮浏览长文本的问题
+ [修复] 修复切换账号或停止，旧配置同步、任务轮询和上传结果回写当前页面的问题
+ [修复] 修复后台限制系统可用模型后，未开放模型仍可通过部分生成接口调用的问题
+ [优化] 提示词标签限制为四行滚动，并调整“我的素材”分页数量适配卡片布局
+ [优化] 手动添加图片 URL 时读取真实尺寸、文件大小和媒体类型
+ [优化] AI 日志仅记录任务请求和最终成功或失败结果
+ [优化] Codex Agent 升级至 Codex CLI 0.156.1

## v0.7.1 - 2026-09-12

+ [新增] Agent 与 Codex 历史记录支持标题重命名
+ [修复] 修复调整画布音频截取范围后试听未回到新起点的问题
+ [修复] 修复画布视频节点失选后仍继续播放的问题
+ [修复] 修复 WebDAV 自动同步 MP4 视频被保存为 `.bin` 或无扩展名文件的问题
+ [修复] 修复节点下方输入面板阻止空格平移和移动工具拖动画布的问题
+ [修复] 修复 Agent 点击节点引用未按输入框光标位置插入的问题
+ [调整] 火山方舟 Seedance 视频协议独立，支持标准 API、Agent Plan
+ [优化] Agent 回复的画布节点 ID 显示为实时节点摘要，并支持点击定位对应节点
+ [优化] 画布生成优先复用当前图片素材的远程 URL，避免重复下载并转为 Base64

## v0.7.0 - 2026-09-09

+ [新增] 新增 AutoDL ComfyUI 工作流
+ [新增] Agent 支持画布内 Codex 对话及外部 MCP、插件操控
+ [新增] 后台支持自动同步新增媒体与生成结果至云存储，同步失败保留原始素材
+ [新增] 画布视频节点新增播放进度条，支持点击和拖动定位
+ [新增] 画布视频节点支持分离音频，生成音频节点
+ [新增] 画布音频节点支持按时间截取
+ [新增] 首页 Agent 输入框支持选择 Skill，并在进入画布后继续执行所选 Skill
+ [新增] Agent 支持手动开启文本模型推理参数，在 Agent 设置中切换 Chat / Responses 接口
+ [修复] 修复画布撤销/重做历史释放或离开画布后，无引用云媒体未清理的问题
+ [修复] 修复 Seedance 2.5 在 Agent 与设置面板中被错误限制为 15 秒的问题
+ [修复] Agent 在原生 Tool Calling 不可用时依次逐级回退，并按会话记忆可用模式
+ [修复] Agent 修复可恢复的 JSON，拒绝执行未完成、根结构不完整或超量的工具批次
+ [修复] 完善 Agent 工具名称、参数类型与字段校验，避免异常空消息阻断纠错重试
+ [修复] 修复首页与画布 Agent 插入素材时额外换行的问题
+ [优化] Agent 激活指定 Skill 后优先遵循其创作规则，不再叠加内置流程与自动能力路由
+ [优化] 将模型渠道规则转为静态内置协议模块
+ [优化] 上游视频截帧失败时支持按需代理下载重试

## v0.6.0 - 2026-08-30

+ [新增] Agent 支持系统预设、用户 Skill 以及目录与引用文件按需读取
+ [新增] Agent 支持在 Chat 与 Responses 文本接口间切换
+ [新增] Agent 对话改用检查点压缩，并支持画布多节点按需查询
+ [新增] Agent 新增媒体自动生成开关，可先创建并配置好节点后手动提交生成
+ [新增] 画布节点提示词支持弹窗放大编辑和实时同步
+ [新增] 画布节点提示词新增参考内容，支持媒体悬浮预览、断开与从画布选择
+ [新增] 画布视频节点右键支持截取首尾帧和当前帧并生成图片节点
+ [新增] 画布视频节点支持放大预览，预览播放器
+ [新增] Agent 对话消息支持一键复制完整内容
+ [修复] 修复登录后生图 Base64 刷新后丢失的问题
+ [修复] 修复画布图片节点生成遗漏连线参考图及参考图顺序错误的问题
+ [修复] 修复画布视频节点复制、粘贴、删除等快捷键失效的问题
+ [修复] 修复画布 Agent 将媒体相关普通询问误判为工具调用失败的问题
+ [修复] 修复本地图片加入素材或删除后撤销时因 Blob 提前失效而丢图的问题
+ [调整] 文本节点与生成链路改为文本能力，流式生成
+ [优化] 重做画布视频节点控件，优化媒体焦点切换与交互
+ [优化] 画布左侧元素列表按组展示树形层级，组内节点支持展开和收起
+ [优化] 本地渠道支持新增选择模型，拉取全部渠道失败不影响其他正常渠道
+ [优化] 画布与首页 Agent 输入框支持内联素材缩略图和 `@` 节点引用
+ [优化] 优化 Agent 输入框自适应高度、临时引用状态
+ [优化] 精简文本节点操作入口与正文布局

## v0.5.5 - 2026-08-21

+ [新增] 新增 MiniMax-H3 官方传参协议
+ [新增] 新增 OpenAI 兼容 Chat Completions 生图模式
+ [新增] 新增 Gemini 原生文本、图片、视频和 TTS 协议支持
+ [修复] 修复 3D 导演台角色标签在系统显示缩放下位置偏移和尺寸异常的问题
+ [修复] 修复未登录生图结果使用 Base64 返回时刷新后图片丢失的问题
+ [修复] 修复画布媒体引用同步及节点删除后的文件清理问题
+ [修复] 修复 Grok2API TTS 协议为最新参数
+ [优化] 未登录可在后台允许时配置个人 S3/R2 和 WebDAV
+ [优化] API 模型渠道改为明确的渠道协议选择
+ [优化] 私有云存储媒体改为按需分段流式读取

## v0.5.4 - 2026-08-16

+ [新增] 新增智谱官方 GLM 文本/图片/视频/音频生成与独立参数面板支持
+ [新增] 3D 导演台加入运镜时间轴与关键帧速度曲线
+ [新增] 3D 导演台场景开关项增加网格显示控制
+ [修复] 完善 MiMo 文本模型的画布 Agent 多轮工具调用与图片理解支持
+ [修复] 修复 3D 导演台机位右侧面板“当前机位截图”误用导演视角的问题
+ [修复] 修复 3D 导演台垂直俯拍创建机位时方向偏转的问题
+ [优化] 优化图生图/参考文件 MIME 与扩展名的处理方式
+ [优化] 优化导演视角及方向球的全角度惯性与相机交互更新性能

## v0.5.3 - 2026-08-13

+ [新增] 未登录本地渠道复用后端参数转译，浏览器直接处理上传素材、创建和轮询
+ [修复] 修复 Grok2API 协议为最新参数
+ [修复] 修复视频设置中 2K、4K 清晰度摘要错误追加 p 的问题
+ [修复] 修复生图、视频创作台底部参数与完整设置面板预设不一致的问题
+ [优化] 通用视频设置切换清晰度时同步更新当前比例的实际尺寸
+ [优化] 画布新增选择与移动模式，支持 Control 或空格临时反转当前工具
+ [优化] 优化画布左侧节点列表间距，定位节点时自动缩放不超过 100%
+ [优化] 移除画布节点右上角的资源角标，引用统一通过提示词与对话面板的 `@` 选取

## v0.5.2 - 2026-08-09

+ [新增] 新增 MiMo 文本与 TTS 模型支持，覆盖预设音色、音色设计、声音复刻等
+ [新增] 新增 Seedance 2.5 等模型转译支持
+ [新增] 新增 Seedream 5 Pro 图层拆分模型，支持在画布中批量展示图层结果
+ [新增] 新增本地桌面客户端，默认账号密码见 `.env.example`
+ [修复] MiniMax-H3 首尾帧转译参数错误问题
+ [修复] 修复后台对象存储 S3/R2 与 WebDAV 配置开关启用互斥失效，同时启用的问题

## v0.5.1 - 2026-08-05

+ [新增] 恢复 WebDAV 云端媒体存储渠道
+ [修复] 修复开启流式传输后 Images 与 Responses 响应解析失败，导致无法获取生图结果的问题
+ [修复] 修复登录用户使用本地渠道时，渠道配置未同步导致生成任务创建失败的问题
- [修复] 修复画布参考节点生成时，节点标题作为素材文件名导致的 URL 路径异常
+ [优化] 视频尺寸自动匹配清晰度与比例预设

## v0.5.0 - 2026-08-01

+ [新增] 将画布助手删除重构为完整适配现有画布的 Agent
+ [新增] 重构首页，添加 Agent 直达画布入口
+ [新增] 新增 MiniMax-H3 转译支持
+ [修复] 修复生成的全景图因上游跨域限制无法在全景查看器中加载的问题
+ [修复] 修复图片比例换算宽高分别取整导致实际尺寸比例不准确的问题

## v0.4.5 - 2026-07-28

+ [新增] 画布支持通过 Ctrl/Cmd + G 将选中节点创建为组，支持拖动、缩放、拖入拖出、删除和复制粘贴
+ [修复] 修复未登录在画布使用本地渠道生成图片时任务创建失败，结果持续显示生成中的问题
+ [修复] 修复画布生成节点提示词框 @ 引用的菜单定位、缩略图显示和连续输入问题
+ [修复] 修复画布提示词库展开多个提示词源后拖动画布严重卡顿的问题
+ [修复] 修复连续鼠标操作后画布可能持续拖动的问题
+ [修复] 修复提示词详情显示 MD 原始文本的问题
+ [优化] 优化画布节点悬浮工具栏样式
+ [优化] 优化节点下方提示词框模型名太长按钮错位重叠

## v0.4.4 - 2026-07-23

+ [新增] 画布新增左侧面板，聚合节点、我的素材/素材库和提示词库，并支持素材拖入画布
+ [修复] 修复配置节点组装提示词粘贴多行文本时换行与空行丢失的问题
+ [修复] 修复未登录生成图片后 dataUrl 被清空导致不返图的问题
+ [修复] 修复画布提示词框点击其他地方提示词丢失和鼠标无法滚动的问题
+ [优化] 优化画布提示词框样式，改为透明背景无边框

## v0.4.3 - 2026-07-20

+ [修复] 画布新建数据表存储，避免多标签页、多设备同步时其他画布被旧数据覆盖，并提升多画布下的自动保存性能
+ [修复] 修复删除画布图片、音频节点或画布项目后，对应数据库任务记录未同步清理
+ [修复] 修复画布内删除当前画布时，其他画布项目会被一并删除或清理内容的问题

## v0.4.2 - 2026-07-18

+ [修复] 修复 Seedance 2.0 传递字段错误问题
+ [修复] 修复 Agnes 图片以及视频模型为最新参数
+ [优化] 优化画布配置节点

## v0.4.1 - 2026-07-17

+ [新增] 双击画布空白处打开添加节点菜单，可创建节点、上传资源或从素材库选择资源，并按双击位置插入
+ [新增] 画布节点支持显示和双击编辑名称
+ [新增] 全景图查看器，支持全景图 360° 环视、缩放及沉浸式查看
+ [优化] 优化画布节点的操作逻辑
+ [优化] 优化全景图节点全屏显示与多节点 WebGL 资源占用

## v0.4.0 - 2026-07-15

+ [新增] 新增 3D 导演台，支持本地模型上传，导演台数据跟随画布同步
+ [新增] 新增全景图节点，支持文生图、参考图生成、本地导入全景图
+ [新增] 新增摄像机控制，支持相机、镜头、焦距和光圈参数
+ [优化] 优化画布新增节点出现的位置逻辑
+ [优化] 优化云存储用户关系逻辑

## v0.3.13 - 2026-07-12

+ [新增] 新增 Seedream 5 Pro 文生图、图生图转译
+ [优化] 生图尺寸和质量关系逻辑

## v0.3.12 - 2026-07-10

+ [调整] 调整图片生成结果默认保存逻辑，支持手动同步

## v0.3.11 - 2026-07-03

+ [新增] 新增 Nano Banana 2 Lite 转译支持
+ [修复] 修复图片视频转译逻辑

## v0.3.10 - 2026-07-01

+ [新增] 管理后台提示词库新增全部同步按钮
+ [修复] 修复素材库选择图片逻辑，不再重复走上传
+ [修复] 修复远程提示词同步时日期格式混乱问题

## v0.3.9 - 2026-06-30

+ [新增] 新增 Kling v2.6 & v3 视频创作台专属配置面板
+ [调整] 完善 Kling 视频参数转译

## v0.3.8 - 2026-06-25

+ [新增] 提示词新增来源 Xianyu Awesome GPT Image 2 来源
+ [调整] 提示词来源换源

## v0.3.7 - 2026-06-24

+ [新增] 新增 Kling 3.0 Turbo、HappyHorse 1.1、Seedance 2.0 Mini 视频模型适配
+ [新增] 本地直连支持多渠道模型拉取、字段转译（登录用户）
+ [新增] 用户 S3/R2 存储配置接入全局配置，支持登录同步
+ [新增] 后台新增普通用户云端渠道权限开关，关闭后普通用户只能使用本地直连
+ [调整] 移除 WebDAV 所有相关代码及入口
+ [优化] 生图结果、工作流分类、模型渠道选择和历史删除同步逻辑

## v0.3.6 - 2026-06-23

+ [新增] 生图创作台，工作流任务持久化，刷新、关闭、切换页面、多设备恢复等能够持续进行并及时更新任务状态
+ [修复] 修复生图工作台卡片重试时未使用原卡片模型与渠道的问题

## v0.3.5 - 2026-06-21

+ [新增] 添加并完善 Apimart 等 API 中转站全部图片模型的兼容协议

## v0.3.4 - 2026-06-19

+ [修复] 修复视频创作台上游 POST 请求太长情况下，丢失任务保留占位的问题
+ [修复] 修复创作台历史记录数据库性能低下问题，增加批量删除接口，后端异步处理，按需读取
+ [修复] 修复视频创作台卡片重试时未使用原卡片模型与渠道的问题

## v0.3.3 - 2026-06-18

+ [新增] 视频创作台面板修改，增加首尾帧选项，是否生成音频选项，同步更新画布视频节点和配置节点
+ [新增] 视频创作台任务持久化，刷新、关闭、切换页面、多设备恢复等能够持续进行并及时更新任务状态，与画布兼容复用同一接口
+ [新增] 视频，图片创作台，历史数据表重构
+ [修复] 修复了针对同名模型不同渠道的选择 ChannelID 乱调用传参的情况

## v0.3.2 - 2026-06-15

+ [新增] 画布任务持久化，针对视频、图片、音频生成逻辑重做至后端持久化，刷新、关闭、切换页面等任务能够持续进行并恢复，不再依赖纯前端生成逻辑
+ [修复] 局部编辑遮罩逻辑修改，取消基于 `/images/edits` 标准协议 Mask 方式，修改成通用模型格式，所有图片模型均支持局部编辑
+ [优化] 局部编辑按钮添加生成中占位状态
+ [优化] 画布的放大功能增加全局 Loading 提示

## v0.3.1 - 2026-06-14

+ [新增] 添加并完善 Apimart 等 API 中转站全部视频模型的兼容协议

## v0.3.0 - 2026-06-10

+ [新增] 合并 HuFakai 版本的生图渠道模式，生图工作台，工作流，视频创作台等等以及一些后台管理设置，后端服务请求等
+ [修复] 修复 Agnes-Video 视频生成一直抓取不到结果地址，请求字段错误，卡片无限生成失败等问题

## v0.2.5 - 2026-06-08

+ [新增] 新增图片切图功能
+ [新增] 支持 Webdav 同步数据
+ [修复] 修复画布文字节点错误问题

## v0.2.4 - 2026-06-04

+ [新增] 新增图片反推提示词功能

## v0.2.3 - 2026-06-04

+ [新增] 新增图片蒙版局部修改功能
+ [优化] 优化配置节点@图片功能

## v0.2.2 - 2026-06-04

+ [新增] 新增图片放大工具
+ [优化] 优化图片工具条，增加自定义功能
+ [修复] 修复端口冲突问题、pg/mysql未初始化问题

## v0.2.1 - 2026-06-03

+ [新增] 新增文档站点页面
+ [优化] 优化画布连线交互
+ [优化] 优化模型选择用户偏好

## v0.2.0 - 2026-06-01

+ [新增] 支持通过火山方舟AgentPlan接入
+ [新增] 视频生成支持声音、水印及图片/视频/音频参考输入
+ [新增] 画布新增音频节点
+ [优化] 图片/视频素材支持 `图片1` 编号注入提示词

## v0.1.1 - 2026-05-30

+ [新增] 支持New API跳转并自动填入Base URL和API Key配置

## v0.1.0 - 2026-05-26

+ [优化] 优化我的画布、我的素材导出功能
+ [修复] 修复画布撤销，配置节点等bug问题

## v0.0.9 - 2026-05-26

+ [新增] 新增视频创作台页面
+ [修复] 修复图片节点size参数传递问题

## v0.0.8 - 2026-05-24

+ [新增] 新增用户账号与算力点体系，支持账号密码注册登录、Linux.do OAuth
+ [新增] 管理后台公开配置支持设置模型算力点、支持计费查询
+ [新增] 画布右上角展示用户算力点余额，生成按钮会展示本次预计消耗算力点
+ [新增] 新增视频生成节点

## v0.0.7 - 2026-05-23

+ [新增] 管理后台提示词管理支持多选批量删除
+ [新增] 新增定义拉取GitHub提示词源功能
+ [新增] 新增awesome-gpt-image2-prompts提示词来源
+ [优化] 优化模型下拉选择样式、优化生图编辑设置

## v0.0.6 - 2026-05-22

+ [新增] 管理后台支持配置模型渠道，前端当前无需鉴权即可直接使用后端渠道能力
+ [优化] 统一整理后端错误提示、AI 代理、图片节点生成与重试、参考图缺失处理等细节
+ [优化] 后端模型代理路径调整为 OpenAI 风格

## v0.0.5 - 2026-05-20

+ [新增] 右上角版本号支持点击查看版本更新弹窗，展示当前版本、最新版本和按时间线整理的更新日志
+ [新增] 设置弹窗支持配置系统提示词，AI 生图、编辑图和文本请求会自动携带

## v0.0.4 - 2026-05-20

+ [调整] Docker 运行入口改为 Next.js 对外提供页面，`/api/*` 由 Next.js 代理到内部 Go 服务
+ [修复] 文本复制在局域网 IP 访问时可能失败的问题

## v0.0.3 - 2026-05-19

+ [修复] 更新 nanoid 依赖并修改 ID 生成方式，防止其他ip无法使用crypto模块导致的ID生成失败问题

## v0.0.2 - 2026-05-19

+ [新增] 增加生图工作台功能，支持文生图、图生图、查看历史记录，并增加移动端适配
+ [修复] 画布生成尺寸控件支持选择更多常用比例，并可直接输入自定义比例
+ [修复] 生成配置节点恢复拖拽操作，避免面板控件拦截整块节点拖动
+ [文档] 增加 Render 部署说明

## v0.0.1 - 2026-05-19

+ [新增] 首次开源版本，包含没烦恼创作能力：多画布项目、节点拖拽缩放、连线、小地图、撤销重做、导入导出
+ [新增] AI 创作能力：支持 OpenAI 兼容接口的文生图、图生图、参考图编辑和文本问答
+ [新增] 画布助手能力：支持围绕选中节点和上游节点对话、生图，并把结果插回画布
+ [新增] 提示词库能力：抓取多个 GitHub 开源项目，按案例整理数百个图片提示词
