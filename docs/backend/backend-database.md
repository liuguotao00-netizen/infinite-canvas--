---
title: 数据库说明
description: 当前后端主要数据表与字段说明
---

# 数据库说明

本文档只记录后端当前已经使用的主要数据表。

## 数据库

后端使用 GORM 管理数据库连接和表结构迁移。

模型中的短字符串字段通过 `gorm:"size:N"` 明确最大长度，在 MySQL、PostgreSQL 中使用对应的 `varchar`；SQLite 仍使用 `text`。正文、JSON、URL 等长内容继续使用文本类型。

支持的存储驱动（默认 `postgres` / `postgresql`）：

- `postgres` / `postgresql`
- `mysql`
- `sqlite`

当前启动时执行 `AutoMigrate`，自动维护以下表（与 `repository/db.go` 一致；**已不再迁移** `video_tasks`、`canvas_image_tasks`、`canvas_audio_tasks` 等分表）：

- `users`、`user_sessions`、`login_logs`、`risk_events`、`sms_send_records`
- `credit_ledger_entries`、`credit_accounts`
- `logical_models`、`logical_model_revisions`、`logical_model_routes`、`model_price_tiers`
- `model_channels`、`channel_models`（`protocol` 存注册表 **providerId**）、`channel_model_price_tiers`、`channel_catalog_snapshots`、`channel_protocol_selections`
- `model_capability_templates`
- **`tasks`**、**`route_attempts`**、**`task_logs`**、**`task_text_deltas`**（统一运行态：图/视/音/文）
- `billing_orders`、`payment_orders`、`payment_notifications`、`payment_provider_configs`、`payment_reconciliation_runs`、`payment_reconciliation_items`
- `video_generation_logs`、`image_generation_logs`（创作台成果历史，非轮询表）
- `canvas_projects`、`canvas_edit_leases`、`canvas_mutation_receipts`、`canvas_shares`、`user_configs`、`assets`、`asset_folders`、`official_assets`
- **`resources`**（媒体真相源）及存储/配额相关表（遗留 `storage_objects` 表若仍存在于库中则忽略，代码已不再迁移/读写）
- `comfy_bridges`、`comfy_bridge_requests`
- `prompts`、`prompt_categories`、`agent_skills`、`agent_skill_files`、`creative_workflows`
- `settings`、`banner_announcements`、`admin_audit_events`、`teams`、`user_groups` 等

完整列表以 `repository/db.go` 中 `AutoMigrate(...)` 为准。

后续新增表时再同步补充本文档，未实际使用的规划表不提前写入。

### users

系统用户表。用户基础信息、角色、算力点余额和第三方登录标识放在该表中。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键 |
| `username` | string | 昵称（登录名），2～32 字符，最长 64 字符存储，唯一索引 |
| `password` | string | 密码哈希 |
| `avatar_url` | string | 头像地址 |
| `role` | string | 角色：`user`、`admin` |
| `credits` | decimal(20,2) | 算力点余额 |
| `allow_custom_channel` | bool | 是否允许该用户使用本地直连渠道，默认 `false`；管理员也不豁免 |
| `phone` | string | 手机号（加密存储），唯一索引 |
| `password_updated_at` | string | 密码最近更新时间 |
| `github_id` | string | GitHub 用户 ID |
| `wechat_id` | string | 微信用户 ID |
| `status` | string | 用户状态：`active`、`ban` |
| `last_login_at` | string | 最近登录时间 |
| `extra` | json | 扩展信息，第三方资料按平台命名空间保存，如 `linuxDo` |
| `created_at` | string | 创建时间 |
| `updated_at` | string | 更新时间 |

### user_configs

用户级配置和同步数据表。每个用户一行，模型配置及其他同步数据保存在 text 字段中。已不再支持用户自配 S3/WebDAV。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `user_id` | string | 用户 ID，主键 |
| `model_config` | 大文本 | 模型与偏好配置 JSON |
| `storage_provider` | text | 遗留字段，当前业务不再读写 |
| `image_history` | text | 用户图片历史同步数据 |
| `created_at` | string | 创建时间 |
| `updated_at` | string | 更新时间 |

### assets

用户素材目录（个人库）。完整客户端 Asset JSON 在 `payload`。回收站是 `status=archived`，不是独立表。生成任务成功后由前端 `addGenerationAsset` 写入 `generation_`+sha256 行；后端 `registerGenerationAssets` 只在媒体恢复路径补登。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键 |
| `user_id` | string | 所属用户 |
| `folder_id` | string | 自定义文件夹，空为未分类 |
| `kind` | string | text / image / video / audio |
| `title` | string | 标题 |
| `cover_url` | string | 封面 |
| `category` | string | 业务分类（生成默认 material） |
| `status` | string | confirmed 默认；archived 为回收站 |
| `tags` | json | 标签 |
| `payload` | text | 客户端 Asset JSON |
| `created_at` | string | 创建时间 |
| `updated_at` | string | 更新时间；进回收站时刷新，用于到期清理 |

### asset_folders

用户素材库一层自定义文件夹。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键 |
| `user_id` | string | 所属用户 |
| `name` | string | 显示名 |
| `name_key` | string | 同用户小写唯一 |
| `position` | int | 排序 |
| `created_at` | string | 创建时间 |
| `updated_at` | string | 更新时间 |

### resources

用户媒体与生成结果的云端真相源（硬切）。前端键为 `resource:{id}`，经 `/api/resources/{id}/file` 取回；配额 `usedBytes` 汇总本表 `status=ready` 的 `size`。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 资源 ID |
| `user_id` | string | 所属用户 |
| `kind` | string | image / video / audio / file 等 |
| `status` | string | pending / ready / failed / deleted |
| `provider` | string | local 或云厂商 |
| `endpoint` / `bucket` | string | 写入时的对象存储位置 |
| `storage_setting_id` | string | 写入时的 `storage_locations` 快照 ID；云资源读取/删除/预签名按它解析凭据 |
| `object_key` | string | 对象路径 |
| `mime_type` | string | MIME |
| `size` | number | 字节数（配额） |
| `upload_key` | string\|null | 幂等键（`X-Idempotency-Key`） |
| `created_at` / `updated_at` | time | 时间戳 |

### storage_locations

平台对象存储位置快照与连接测试凭证。按 `scope + owner_id + provider + location_digest` 唯一；`value_json` 里的访问密钥与 Session Token 以 `enc:v1:` 加密保存。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键 |
| `scope` / `owner_id` | string | 当前为 `platform` / 空 |
| `provider` | string | 云厂商 |
| `location_digest` | string | 位置摘要（厂商/Endpoint/Bucket/Region/PathStyle/PathPrefix） |
| `value_json` | text | 加密后的 provider 配置快照 |
| `tested_digest` / `tested_at` | string | 连接测试通过时的测试摘要与时间；保存配置前要求与当前 provider 测试摘要一致 |
| `active` | boolean | 是否为激活快照 |
| `created_at` / `updated_at` | string | 时间戳 |

### storage_objects（已下线）

遗留媒体索引表；**硬切后不再 AutoMigrate / 读写**。管理端列表、用量与删除只认 `resources` + `resource_deletion_jobs`。库中旧表可手工丢弃。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 历史文件 ID；旧前端键曾用 `server:<id>` |
| `provider_id` | string | 创建文件时使用的 S3/R2 或 WebDAV Provider ID |
| `bucket` | string | S3/R2 Bucket；WebDAV 为空 |
| `object_key` | string | Provider 内相对对象路径，格式一般为 `{pathPrefix}/{userId}/{yyyy/mm/dd}/{id}{ext}`；用户占用统计与管理端展示均以此为准 |
| `public_url` | string | 历史字段；新媒体读回走 `/api/resources/:id/file` |
| `mime_type` | string | 媒体 MIME 类型 |
| `bytes` | number | 文件字节数；用户在线占用 = 按 `created_by` 对未删除记录求和 |
| `width` | number | 预留字段，当前上传链路未写入，默认 `0` |
| `height` | number | 预留字段，当前上传链路未写入，默认 `0` |
| `sha256` | string | 文件内容摘要 |
| `direct` | boolean | 遗留字段，浏览器直传 WebDAV 已移除 |
| `created_by` | string | 创建用户 ID |
| `created_at` | string | 创建时间 |
| `deleted_at` | string | 预留字段；当前删除链路直接删除索引记录 |

### prompts

提示词表。用于保存公开提示词、内置 GitHub 系统提示词、分类和预览内容。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键 |
| `title` | string | 标题 |
| `cover_url` | string | 封面图 |
| `prompt` | string | 提示词内容 |
| `tags` | json | 标签列表 |
| `category` | string | 分类标识 |
| `preview` | text | Markdown 展示内容，可包含文本、图片、视频链接等 |
| `created_at` | string | 创建时间 |
| `updated_at` | string | 更新时间 |

`github_url` 仅用于接口返回，不写入数据库。

### agent_skills

画布 Agent 可选择 Skill 表。系统预设与登录用户上传的 Skill 使用同一张表，通过来源和所有者隔离；未登录用户的 Skill 只保存在浏览器 `localforage`，不写入该表。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键 |
| `owner_user_id` | string | 用户 Skill 的所有者 ID；系统预设为空 |
| `source` | string | 来源：`system`、`user` |
| `name` | string | Skill 名称 |
| `description` | string | Skill 简介 |
| `cover_url` | text | Skill 封面图片地址 |
| `cover_storage_key` | string | 现有图片存储系统中的对象标识；直接填写图片链接时为空 |
| `content` | text | 完整 Markdown 或文本内容，最多 20000 字 |
| `enabled` | boolean | 是否启用；停用的系统预设不向画布返回 |
| `sort` | number | 系统预设排序值 |
| `created_at` | string | 创建时间 |
| `updated_at` | string | 更新时间 |

用户接口只能读写和删除当前账号自己的 `source=user` 记录；管理员 Skill 页面只维护 `source=system` 记录。Skill 编辑后直接使用最新内容，不保存历史版本。

### agent_skill_files

系统预设 Skill 的附属目录和文件表。根 `SKILL.md` 不在本表重复保存，仍以 `agent_skills.content` 为唯一内容来源。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `skill_id` | string | 所属系统 Skill ID，与 `path` 组成联合主键 |
| `path` | string | Skill 包内安全相对路径 |
| `kind` | string | `folder` 或 `file` |
| `content` | text | 文件正文；文件夹为空，每个文件最多 20000 字 |
| `sort` | number | 同一目录内的显示顺序 |
| `created_at` | string | 创建时间 |
| `updated_at` | string | 更新时间 |

后台保存系统 Skill 时会在同一数据库事务中替换该 Skill 的附属目录记录；普通用户 Skill 仍然只允许单文件内容，不写入本表。Agent 只在当前激活的系统 Skill 明确引用附属文件时按路径读取，不会把整个目录每轮注入模型上下文。

### official_assets

管理端公开素材库（原表名 `assets` 已让给个人库）。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键 |
| `title` | string | 标题 |
| `type` | string | 素材类型：`text`、`image` 等 |
| `cover_url` | string | 封面图 |
| `tags` | json | 标签列表 |
| `category` | string | 分类标识 |
| `description` | string | 描述 |
| `content` | text | 文本或 Markdown 内容 |
| `url` | string | 图片等媒体地址 |
| `created_at` | string | 创建时间 |
| `updated_at` | string | 更新时间 |

### tasks

统一生成任务表（`model.Task`）。图片、视频、音频、画布节点、文本等运行态均写此表；`TaskWorker` 通过租约领取任务，并按协议声明式回查更新进度与结果。`type` 区分业务（如画布图片、视频协议类型等）。

主要字段见 `model/task.go`：`id`、`user_id`、`project_id`、`type`、`status`、`stage`、`progress`、`prompt`、`operation`、`model`、`logical_model_id`、`logical_model_revision_id`、`route_id`、`channel_model_id`、`provider_request_id`、`input_json`、`result_json`、`error`、`attempts`、`lease_owner`、`lease_expires_at`、`next_poll_at`、`billing_order_id`、`created_at`、`updated_at` 等。

对外统一任务 JSON（工作台轮询、画布任务查询等）使用 **`id`** 表示本系统任务主键，上游回执 ID 写在 **`providerRequestId`**；**不再**对外暴露 `task_id` 或 `errorDetail`。协议层与供应商原始 JSON 中的 `task_id` 仅在解析/回查时使用。

下文成果历史表、Bridge 队列表里的列名 **`task_id`** 是数据库外键列，值对应 **`tasks.id`**（本系统任务），不是对外 API 字段名。

关联表：`route_attempts`（供应换路尝试快照）、`task_logs`（执行日志）、`task_text_deltas`（流式文本增量）。

### video_generation_logs

视频创作台成果历史表。该表保存用户视频生成成果卡片的完整 JSON，并用独立字段做多设备去重、软删除和查询；**不是**运行态轮询表，运行态由 **`tasks`** 负责。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键，对应前端生成记录 ID |
| `user_id` | string | 用户 ID，多用户数据隔离 |
| `task_id` | string | 关联的 `tasks.id`（运行态任务主键），非对外 JSON 字段 |
| `video_id` | string | 上游视频 ID 或生成结果 ID |
| `status` | string | 记录状态：`生成中`、`成功`、`失败` |
| `payload_json` | text | 完整成果卡片 JSON。删除记录会清空该字段 |
| `created_at` | string | 创建时间 |
| `updated_at` | string | 更新时间 |
| `deleted_at` | string | 软删除时间，空字符串表示未删除 |

删除成果记录时只软删除当前用户对应记录，并清空该行 `payload_json`；软删除记录保留 7 天用于阻止旧浏览器缓存把已删除记录恢复回来。

入库解析 `task_id` / `video_id` / `image_id` 列时只读 `payload_json` 内嵌的 `task.id`、`task.video_id`、`video.id`、`image.*`；不再读取根级 `taskId` / `videoId` / `imageId`。

### image_generation_logs

生图工作台成果历史表。当前先提供后端表和接口，前端生图工作台后续再接入；字段设计和软删除策略与 `video_generation_logs` 一致。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键，对应前端生成记录 ID |
| `user_id` | string | 用户 ID，多用户数据隔离 |
| `task_id` | string | 关联的 `tasks.id`，可为空 |
| `image_id` | string | 图片结果 ID、存储 key 或 URL |
| `status` | string | 记录状态 |
| `payload_json` | text | 完整成果卡片 JSON。删除记录会清空该字段 |
| `created_at` | string | 创建时间 |
| `updated_at` | string | 更新时间 |
| `deleted_at` | string | 软删除时间，空字符串表示未删除 |

### comfy_bridges

ComfyUI Bridge 设备表。每台可访问一处 ComfyUI 的独立程序注册一条设备；工作流配置仍保存在系统设置或用户模型配置 JSON 中，不在此表重复保存。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | Bridge ID，主键 |
| `owner_scope` | string | `system` 或 `personal` |
| `owner_id` | string | 系统设备为 `system`，个人设备为用户 ID |
| `name` | string | 设备显示名称 |
| `token_hash` | string | 专用 Token 的 SHA-256 摘要，唯一索引；不保存明文 Token |
| `enabled` | boolean | Token 有效标记；删除设备时整行移除 |
| `last_seen_at` | datetime | 最近一次心跳时间，用于判断在线状态 |
| `capabilities_json` | 大文本 | ComfyUI 地址、工作流目录及发现的工作流 ID/标题清单 |
| `created_at` | datetime | 创建时间 |
| `updated_at` | datetime | 更新时间 |

索引：`idx_comfy_bridges_owner (owner_scope, owner_id)`。

### comfy_bridge_requests

Bridge 持久化请求队列表。普通执行请求由服务端按设备分配，Bridge 通过短租约领取和续租；ComfyUI 媒体只回传本机结果地址等小型元数据，服务端结算关联业务任务，删除设备或超过一小时硬截止的未完成请求标记失败，Bridge 确认不再需要重传后进入十分钟清理等待期。`inspect_workflow` 检查请求的硬截止为三十秒，调用方读取结果后立即删除；服务异常中断遗留的已完成检查请求由现有后台循环在三十秒后清理。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 请求 ID，主键 |
| `bridge_id` | string | 目标 Bridge ID |
| `owner_scope` | string | `system` 或 `personal` |
| `owner_id` | string | 系统或用户归属 ID |
| `task_id` | string | 对应 `tasks.id`；`inspect_workflow` 检查请求为空 |
| `kind` | string | 输出用途：`image`、`video`、`audio`，或按需读取工作流的 `inspect_workflow` |
| `status` | string | `pending`、`claimed`、`succeeded`、`failed` |
| `payload_json` | 大文本 | 执行请求的工作流、字段覆盖及媒体输入，或检查请求的工作流 ID/JSON |
| `result_json` | 大文本 | Bridge 回传的本机结果地址、文件名、MIME 等小型媒体元数据，或按需检查得到的工作流 JSON、字段和拓扑 |
| `error` | text | 失败原因 |
| `claimed_at` | datetime | 领取或重新领取时间 |
| `lease_token` | string | 当前领取者的租约令牌；续租、检查点和结果回传必须匹配 |
| `lease_expires_at` | datetime | 短租约到期时间；到期的 `claimed` 请求可以重新领取 |
| `checkpoint_json` | text | Bridge 已持久化的执行检查点，包括提交中状态与 ComfyUI `prompt_id`；提交状态不明确时按失败退款处理，不重复提交 |
| `completed_at` | datetime | 完成或失败时间 |
| `cleanup_ready_at` | datetime | 普通执行请求在业务任务完成结算且 Bridge 已确认结果后写入，超过十分钟由后台循环物理删除；检查请求完成时写入，正常由调用方立即删除，服务异常中断遗留记录在三十秒后由后台循环清理 |
| `expires_at` | datetime | 普通执行请求为一小时硬截止，`inspect_workflow` 为三十秒硬截止，均不因续租延长 |
| `created_at` | datetime | 创建时间 |
| `updated_at` | datetime | 更新时间 |

索引：`idx_comfy_bridge_queue (bridge_id, status)`、`task_id`、`lease_expires_at`、`cleanup_ready_at`、`expires_at`。

### canvas_projects

画布项目表。一条画布项目对应一行，完整项目 JSON 保存在 `project_data`，包含节点、连线、聊天会话、画布设置和视口；不拆节点表。  
**写入真相路径**：`PATCH /api/v1/canvas-projects/:id/operations`（个人）或 `PATCH /api/v1/teams/:teamId/workspace/canvas-projects/:id/operations`（团队，`user_id=t:{teamId}`）。journal ops 先 TryCreate 回执再 Finalize；应用行投影；行 CAS。旧 `/api/v1/canvas/projects/...` 已硬切移除。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `user_id` | string | 归属键：个人为用户 ID，团队为 `t:{teamId}`，与 `id` 组成主键 |
| `id` | string | 画布项目 ID |
| `project_data` | text | 完整 `CanvasProject` JSON |
| `revision` | int64 | 云端版本；ops 冲突检测用，默认 `1` |
| `created_at` | string | 项目创建时间 |
| `updated_at` | string | 项目更新时间 |
| `deleted_at` | string | 软删除时间，空字符串表示未删除；超过 7 天由启动时和每天定时任务物理清理 |

索引：`idx_canvas_projects_user_deleted_updated (user_id, deleted_at, updated_at)`、`idx_canvas_projects_deleted_at (deleted_at)`

### canvas_edit_leases

节点级编辑租约（影策同构）。`POST .../edit-lease` 获取/续期/释放；提交 ops 可附带 `editProofs`。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `user_id` | string | 主键之一 |
| `canvas_id` | string | 画布 ID |
| `node_id` | string | 节点 ID |
| `session_id` | string | 浏览器会话 |
| `token` | string | 租约令牌 |
| `expires_at` | time | 过期时间 |

### canvas_mutation_receipts

ops `mutationId` 幂等回执；相同 mutation 重放返回缓存结果，不二次改文档。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键 |
| `user_id` / `canvas_id` / `mutation_id` | string | 唯一身份 |
| `payload_digest` | string | 请求摘要 |
| `result_json` | text | 成功响应缓存 |
| `revision` | int64 | 落库后 revision |
| `created_at` | time | 创建时间 |

### canvas_shares

画布公开分享。同一用户同一画布最多一条；令牌只存哈希与密文。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键 |
| `user_id` / `project_id` | string | 所属用户与画布，唯一 |
| `token_hash` | string | 分享令牌 SHA-256，唯一 |
| `token_cipher` | text | 加密后的分享令牌，供所有者再次复制链接 |
| `enabled` | bool | 是否公开 |
| `expires_at` | time | 过期时间，空表示长期有效 |
| `created_at` / `updated_at` | time | 创建与更新时间 |

### settings

系统配置表。`public` 放前端可读取的公开配置，`private` 放仅后端和管理员可读取的私有配置；`agent-skills-initialized` 是默认 Skill 首次初始化标记，避免管理员删除后被启动流程重新创建。配置值都用 JSON。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `key` | string | 主键：`public`、`private`、`agent-skills-initialized` |
| `value` | json | 配置内容 |
| `created_at` | string | 创建时间 |
| `updated_at` | string | 更新时间 |

`public.value` 常放前端展示和可公开读取的配置，例如模型列表、登录开关等。  
`private.value` 常放渠道密钥、登录密钥、后台内部开关等。
用户媒体与生成结果硬切以表 `resources`（`resource:{id}`）为真相源；配额 `usedBytes` 汇总 `resources.size`（playback 副本不计）。`storage_objects` / `server:` 不再作为新写入路径。补传队列为 `resource_offload_jobs`。原 `autoSyncAllAssets` 配置项废弃（前端恒云端优先）。无匿名上传。

当前系统设置接口会按后端结构体序列化和反序列化已知字段；数据库 JSON 中额外存在的旧字段会被忽略。

`public.value` 当前字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `modelChannel` | object | 模型渠道公开配置组 |
| `auth` | object | 公开登录配置 |

`modelChannel` 当前字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `defaultModel` | string | 默认模型 |
| `defaultImageModel` | string | 默认图片模型 |
| `defaultVideoModel` | string | 默认视频模型 |
| `defaultTextModel` | string | 默认文本模型 |
| `systemPrompt` | string | 系统提示词 |

渠道模型计价真相源为 `channel_models` + `channel_model_price_tiers`（管理端「模型管理」；报价走 `POST /api/v1/model-catalog/quote`）。**硬切**：快照 `channel_catalog_snapshots.models_json` 仅 `[]string`；旧 object 格式须管理员重新拉目录。

### logical_models（前台模型）

产品模型家族：用户只见 `logicalModelId`，供应线路在 `logical_model_routes` 指向系统 `channel_models`。表：`logical_models`（当前 revision 指针）、`logical_model_revisions`（不可变 `capabilitySpec` / `defaultOptions`）、`logical_model_routes`（priority/weight）。**不含** `legacyModelIdsJson`。

功能开关 `feature_availability.frontendModelsEnabled`（默认关）：开时远程 CreateTask 须 `logicalModelId` 且 `GET /api/v1/models` 与 catalog 合并展示；关时禁止 `logicalModelId`。公开 catalog 形状不变，逻辑目录仅经合并层注入虚拟渠道 `logical`。

报价：`POST /api/v1/models/:id/quote`（逻辑）与 `model-catalog/quote`（系统渠道）两路。画布 `generationSpec.modelSelection` 为 `logical` 或 `channel` 互斥；不读旧 metadata 推断。

`auth.linuxDo` 当前字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `enabled` | bool | 是否开启 Linux.do 登录 |

`private.value` 当前字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `channels` | object[] | 模型渠道配置列表 |
| `auth` | object | 私有登录配置 |

`channels` 每项字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `protocol` | string | 协议；原模型协议保持不变，另支持 `runninghub`、`comfyui` 工作流渠道 |
| `name` | string | 渠道名称 |
| `baseUrl` | string | 渠道接口地址 |
| `apiKey` | string | 渠道密钥 |
| `models` | string[] | 已启用 `channel_models.modelKey` 的缓存列表，由后端在启停/保存渠道模型后回写 |
| `weight` | number | 渠道权重，同一模型命中多个渠道时按权重随机 |
| `enabled` | bool | 是否启用 |
| `remark` | string | 备注 |
| `uploadApiKey` | string | RunningHub 企业级素材上传 Key，仅私有设置保存 |
| `bridgeId` | string | ComfyUI 渠道绑定的 Bridge 设备 ID |
| `comfyUrl` | string | 生成 Bridge 启动命令时使用的 ComfyUI 地址，仅在私有设置保存 |
| `workflowDir` | string | 生成 Bridge 启动命令时使用的工作流目录，仅在私有设置保存 |
| `workflows` | object[] | 工作流条目、逐条启停、字段映射及 API JSON；只在私有设置保存完整内容 |

`auth.linuxDo` 当前字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `clientId` | string | Linux.do OAuth App Client ID |
| `clientSecret` | string | Linux.do OAuth App Client Secret，后台返回时隐藏 |

后端请求模型时，先按模型名筛选启用且包含该模型的渠道，再按 `weight` 加权随机选择一个渠道。

RunningHub/ComfyUI 工作流是 `channel_models` 行，由 CreateTask 提交，不加入上述按模型名加权筛选。公开目录只包含已启用工作流的名称、模型 ID 和用途，不会公开密钥、Bridge Token、字段映射或完整工作流 JSON。

### credit_logs

用户算力点变更流水表。当前记录后台手动调整、模型调用预扣和模型调用失败返还。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 主键 |
| `user_id` | string | 关联用户 ID |
| `type` | string | 类型：`admin_adjust`、`ai_consume`、`ai_refund` |
| `amount` | decimal(20,2) | 本次变动数量，增加为正，扣减为负 |
| `balance` | decimal(20,2) | 变动后的用户算力点余额 |
| `related_id` | string | 关联业务 ID，可为空 |
| `remark` | string | 备注 |
| `extra` | json | 扩展信息 |
| `created_at` | string | 创建时间 |

`type` 当前取值：

| 值 | 说明 |
| --- | --- |
| `admin_adjust` | 后台手动调整 |
| `ai_consume` | 调用后端模型接口消费 |
| `ai_refund` | 后端模型接口调用失败返还 |
