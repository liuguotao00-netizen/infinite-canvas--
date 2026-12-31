---
title: 系统配置数据结构
description: settings 模块公开/私有配置字段、功能开关、并发保存与存储配置归属
---

# 系统配置数据结构

系统配置由 `internal/modules/settings` 模块统一读取、归一化、校验并持久化到 `settings` 表；配置字段使用显式结构体与 DTO，**不使用旧字段兼容读取**。存储 Provider 配置与资源表归属 `internal/modules/storage`（公开存储配置唯一来源为 `GET /api/storage/config`，见 [ADR 0004](../adr/0004-storage-consistency.md)），渠道连接与模型归属 `internal/modules/channels`，支付渠道密钥归属 `payment_provider_configs`，均不以 settings JSON 为真相源。

## 1. 存储位置与键

`settings` 表为键值表（`key` 主键，`value` JSON，`created_at` / `updated_at`）：

| key | 说明 |
| --- | --- |
| `public` | 公开配置（前端可读、管理端可编辑）；不包含存储与功能开关 |
| `private` | 私有配置（仅后端与管理端可见；管理端响应强制脱敏） |
| `feature_availability` | 功能开放开关（单独一行；不写入 `public` 行） |
| `credit_policy` | 积分/计费策略（billing 模块读取） |
| `billing_auto_refund` | 账单自动退款配置（billing 模块读取；默认关闭，仅开启时 `billing-auto-refund` worker 才会处理符合条件订单） |
| `agent_tool_policy` | Agent 平台工具治理策略配置（agent 模块读取） |
| `model_group_order_v1` | 模型管理页分组排序持久化（channels 模块读取） |
| `agent-skills-initialized` | 系统 Skill 首次 seed 标记 |
| `creative-workflows-official-initialized` | 官方创作工作流首次 seed 标记 |

- `runtime-policy` 由 `private.runtime` 持久化，管理端通过 `/api/admin/runtime-policy` 读取、保存与重置。
- 独立表 `banner_announcements` 存常驻通知；`storage_settings`/`storage_locations` 存对象存储配置与位置快照（归 storage 模块）；渠道级参考素材发送方式持久化在 `model_channels.media_transport_json`、渠道路由亲和性与容错熔断策略持久化在 `channel_route_policies`（均归 channels 模块，`GET/PUT /api/admin/channels/route-policy`）；生成前置内容合规审核与参考图内存压缩策略持久化在 `generation_policies`（归 generation 模块自治，`GET/PUT /api/admin/generation-policy`）；`settings` 表只保留 settings 域自身键，不承载跨模块任意 KV。
- **并发保存**：所有设置保存走事务内 `GetSettingsLocked`（PostgreSQL `SELECT ... FOR UPDATE`）读取当前行 → 应用本次分区 patch → 保存并写管理员审计（同一事务）；不同分区/同分区并发保存不会互相覆盖。
- **严格解析**：`settings` 行 JSON 为空或解析失败时显式返回错误（`解析设置 <key> 失败`），不静默当作零值；功能开关 JSON 无效同样返回错误。
- 原始值校验先于默认化：例如 `apiLog.cleanup` 的非正数保留天数、非法 cron 表达式直接拒绝，不被默认值掩盖。

## 2. 公开配置（`GET /api/settings`）

前台 `GET /api/settings` 返回 5 键结构 `PublicSetting`（`modelChannel` / `auth` / `site` / `features` / `generationPolicy`）；其中匿名接口的 `modelChannel.channels` 固定返回 `[]`（永不暴露内部渠道信息），`generationPolicy` 为来自 `generation_policies` 表的只读派生投影（不写入 `settings.public` 行）。管理端 `GET/POST /api/admin/settings/public` 保持纯粹 4 键对称契约 `AdminPublicSettingsPayload`（`modelChannel` / `auth` / `site` / `features`），不包含 `generationPolicy`。

```json
{
  "modelChannel": {
    "channels": [],
    "systemPrompt": "",
    "systemPrompts": { "image": "", "video": "", "text": "", "workflow": "", "workflowAgent": "" }
  },
  "auth": {
    "allowRegister": true,
    "sms": { "enabled": false },
    "legal": { "termsUrl": "", "privacyUrl": "" }
  },
  "site": { "homeBanners": [] },
  "features": {
    "creditsEnabled": true,
    "frontendModelsEnabled": false,
    "pluginCenterEnabled": false,
    "systemPluginsVisibleToUsers": true,
    "localBridgeEnabled": false
  },
  "generationPolicy": {
    "imageCompressEnabled": false
  }
}
```

> 公开设置不再包含 `storage` 字段（已删除）；前端/客户端存储模式请读取 `GET /api/storage/config`（返回 `{mode, agentHistoryMB}` 等公开投影，不暴露凭据）。

### modelChannel

系统提示词与公开占位投影；匿名 `GET /api/settings` 与 `GET /api/admin/settings/public` 的 `modelChannel.channels` 固定返回 `[]`（创作模型以 `channel_models` 与登录态前台目录为准，不通过公开设置暴露渠道列表或密钥）。默认模型、画布默认张数、流式/Base64/Codex CLI 兼容和视频音频默认值不再在公开配置中维护。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `channels` | object[] | 固定返回 `[]`（渠道管理完全归口 `/api/admin/channels`，公开接口永不下发内部渠道信息） |
| `systemPrompt` / `systemPrompts` | string / object | 总览与分能力系统提示词（image/video/text/workflow/workflowAgent） |

执行协议、能力合同与价档的唯一真相源是 `channel_models`（配 `channel_model_price_tiers`、`logical_model*`），在管理端「模型管理」维护；`public.modelChannel.channels` 与 `channel_models` 的关系由后端投影，不再支持渠道级 `protocol`、`availableWorkflows`、渠道级 `workflows`、`parameterTranslation` 等旧字段。

图片能力合同 `capabilityConfig.image.responseFormat` 与 `outputFormat` 使用 `{ supported, default }` 对象（`responseFormat.default` 仅允许 `auto`/`url`/`b64_json`；`supported=false` 时规范化为 `default=auto`），管理端图片参数面板按对象读写并回显默认值，不再以字符串读写该字段。

### 渠道模型计价与能力合同（管理端）

- **计价货币**：`priceCurrency` 保存时统一规范化并校验，仅接受 `credits`（或中文别名，规范化为 `credits`）、`USD`、`CNY`；非法币种返回 400 且不落库。单模型保存与批量模板更新共用同一规范化入口。
- **分时 Token 价档**：文本模型的 Token 价档可启用 `tokenPriceRulesEnabled` 并配置最多 48 条 `tokenPriceRules`（星期 1–7、北京时间 `HH:MM` 不跨零点、上下文 Token 上下限、四类 Token 单价）；仅允许文本模型 + Token 计费档，保存/回读/二次保存保持规则不丢失。
- **视频价档选择器**：视频价档 `selector` 支持 `vquality/size/operation/videoGenerateAudio/videoSeconds/imageCount/fpsBand`（`fpsBand` 仅 `le30/le60/le120`），管理端价格档编辑器提供视频时长与帧率档选择；保存后回读及二次保存不丢失。
- **统一价 Token 范围**：逻辑模型统一价 `billingMode=token` 仅支持文本与视频前台模型（视频仅输出 Token 单价），音频统一价仅支持按次/按秒，管理端编辑器不向音频提供 Token 选项，后端对音频 Token 统一价保存明确拒绝。
- **运行时策略与功能开关**：`GET/PUT /api/admin/runtime-policy` 读取/保存/重置运行时配额，越界/缺失值由服务端按边界归一化（Agent 输出/超时越界收敛到最大有界值，不静默退化为 0 不限制），管理端保存后回显实际值并在被修正时提示；`PUT /api/admin/settings/features` 增量 patch 四个开关，读取失败与「已关闭」区分，关闭 `frontendModelsEnabled` 隐藏前台模型入口并保留配置，关闭 `creditsEnabled` 不追溯改写历史任务账单。

### auth / site / features

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `auth.allowRegister` | bool | 是否允许注册；关闭后注册接口拒绝新用户 |
| `auth.sms.enabled` | bool | 是否开启短信登录（受 `private.auth.sms` 配置完整性约束） |
| `auth.legal.termsUrl` / `privacyUrl` | string | 用户协议与隐私政策链接 |
| `site.homeBanners` | object[] | 首页走马灯 `{imageUrl, videoUrl, linkUrl, alt, enabled}`；显式空数组表示清空 |
| `features` | object | 由 `feature_availability` 行实时拼装，不写入 `public` 行 |
| `generationPolicy` | object | 仅前台 `GET /api/settings` 附带的只读派生投影（`{imageCompressEnabled}`），源自 `generation_policies` 表，不写入 `public` 行，亦不包含在 `/api/admin/settings/public` 中 |

功能开关字段固定为五个：`creditsEnabled`、`frontendModelsEnabled`、`pluginCenterEnabled`、`systemPluginsVisibleToUsers`、`localBridgeEnabled`。默认值：`creditsEnabled=true`、`frontendModelsEnabled=false`、`pluginCenterEnabled=false`、`systemPluginsVisibleToUsers=true`、`localBridgeEnabled=false`。管理端使用 `PUT /api/admin/settings/features` **增量 patch**（只覆盖传入字段；未知字段名返回错误），`GET /api/admin/settings/features` 读取当前值。本地/自定义渠道已整体下线，不再提供对应功能开关。管理端功能开关读取失败与「已关闭」明确区分：失败时管理布局保留全部入口、提示「功能开关读取失败」且不重定向，功能开放页展示读取失败与重试入口；明确关闭时才隐藏对应入口。

`frontendModelsEnabled`（前台模型目录开关）的实际行为：
- 开启后管理端侧栏显示「前台模型」、功能开放页显示「配置前台模型」链接，可进入 `/admin/logical-models`。
- 关闭后隐藏上述入口，直接访问 `/admin/logical-models` 会回到 `/admin/features`；已保存的前台模型配置保留，重新开启后可继续使用。

`creditsEnabled`（算力计费开关）的实际行为：
- 生成任务创建与 AI 工作流草稿请求都会读取该开关（读取失败显式报错，不把错误当作关闭）；关闭时仍允许生成/工作流草稿、继续记录用量与请求日志、任务级幂等校验照常生效，但不创建 `billing_orders`、不预占、不扣费，响应中无账单或 `billingStatus=unbilled`。
- 开启时在创建事务内完成计费预占，成功/失败终态按 [ADR 0007](../adr/0007-task-delivery-billing-reconciliation.md) 统一结算/退款/待核对；配置在创建时读取一次，运行中切换开关不追溯改写已创建任务/草稿的计费路径，不产生补扣。
- 列表现有任务账单状态仍按各自创建时的实际账单返回；关闭开关不会隐藏历史账单或停止后台 `billing-reconcile` 对这些账单的收敛。

## 3. 私有配置（管理端脱敏视图）

```json
{
  "apiLog": {
    "cleanup": { "enabled": false, "retentionDays": 14, "cron": "0 3 * * *" }
  },
  "auth": {
    "sms": {
      "provider": "aliyun",
      "codeTtlSeconds": 300,
      "sendIntervalSeconds": 60,
      "phoneHourlyLimit": 5,
      "phoneDailyLimit": 10,
      "ipHourlyLimit": 20,
      "ipDailyLimit": 50,
      "globalDailyLimit": 1000,
      "phoneBlacklist": [],
      "ipBlacklist": [],
      "aliyun": { "accessKeyId": "", "accessKeySecret": "", "region": "", "sdkAppId": "", "signName": "", "templates": { "login": "", "register": "", "resetPassword": "", "bind": "" } },
      "tencent": { "accessKeyId": "", "accessKeySecret": "", "region": "", "sdkAppId": "", "signName": "", "templates": { "login": "", "register": "", "resetPassword": "", "bind": "" } }
    }
  },
  "payment": {
    "defaultCurrency": "CNY",
    "usdCnyRate": "7.25",
    "membership": { "...": "会员销售开关与价格配置" },
    "storage": { "...": "存储容量商品配置" }
  },
  "storage": {
    "...": "storage 模块投影的脱敏存储配置（mode/serverPublicBaseUrl/allowPrivateProxy/providers/capacityCheck 等），详情见 storage 模块 DTO"
  },
  "runtime": {
    "resource": {
      "resourceUploadMB": 50,
      "generatedFileMB": 64,
      "dailyUploadMB": 2048,
      "storedFileGB": 20,
      "structuredDataMB": 256,
      "taskDataGB": 1,
      "assetCount": 2000,
      "canvasCount": 1000,
      "taskCount": 20000,
      "apiCallLogCount": 100000,
      "recycleBinRetentionDays": 30,
      "agentHistoryMB": 256,
      "agentHistoryGlobalMB": 8192,
      "agentStepMaxOutputTokens": 0,
      "agentStepTimeoutSeconds": 0
    },
    "storage": {
      "transferTimeoutSeconds": 120,
      "accessURLTTLSeconds": 14400,
      "providerAccessURLTTLSeconds": 14400,
      "nonSeekableBufferMB": 64,
      "errorBodyKB": 1
    }
  }
}
```

| 字段 | 说明 |
| --- | --- |
| `apiLog.cleanup` | API 调用日志自动清理策略（开关、保留天数、cron 表达式）；保存后刷新清理调度器；失败日志与成功日志使用同一显式保留策略，不再在写入路径强制滚动删除失败日志 |
| `auth.sms` | 短信登录唯一厂商与频控/黑名单配置；`provider` 指定启用厂商，不启用备用切换；厂商密钥保存时留空沿用旧值，管理端响应隐藏密钥 |
| `payment` | 销售开关、默认币种与美元兑人民币结算汇率、会员/存储商品配置；支付渠道密钥与配置存 `payment_provider_configs`，不在此处；支付订单插件版本钉住、订单期限、活跃五单上限、会员续期与对账规则见 [算力充值、支付与对账](credit-recharge.md) |
| `runtime` | 全局运行时配额与对象存储传输策略，管理端可重置为默认值；服务端按允许边界归一化（越界/缺失自动夹紧），管理端保存后回显实际值并在被修正时提示，各模块运行时读取失败必须显式报错，不得静默回退默认策略 |
| `channels` | **管理端聚合视图**中的渠道列表来自 `model_channels`/`channel_models` 实时投影，不落 `settings.private` JSON |
| `storage` | **配置真相不在 settings**：对象存储 Provider、容量检测、服务器公开地址、私网代理开关与连接测试票据由 `internal/modules/storage` 管理并加密存入 `storage_settings`/`storage_locations`，settings 行不持久化存储 Provider 配置；管理端聚合视图 `private.storage` 是 storage 模块的脱敏投影；公开存储配置只经 `GET /api/storage/config` 获取 |

## 4. 管理端接口（5 个设置子域、单条渠道 CRUD、对象存储与支付插件）

管理端保留 **5 个设置子域**（`basic`、`storage`、`payment`、`sms`、`public`）实行完全对称的 **`GET/POST` 最小 DTO 双硬切**，已彻底删除整包 `GET /api/admin/settings`（`AdminSettings`）以及旧全量覆写渠道配置接口 `GET/POST /api/admin/settings/channels`（`ReplaceModelChannels`）：每个子域仅收、仅返本域最小脱敏 DTO，所有写操作强制校验非空操作者（缺失返回 403）并落管理员审计（定义见 `internal/modules/admin/handler/configuration/contracts.go` 与 `internal/modules/storage/handler/storage_settings.go`）。存储模式枚举硬切为 `server_s3`（已移除 `server_sqlite_s3`）。

| 方法与路径 | 请求与响应契约说明 |
| --- | --- |
| `GET|POST /api/admin/settings/public` | 纯粹 4 键对称契约 `AdminPublicSettingsPayload`（`modelChannel` / `auth` / `site` / `features`，不含前台 `GET /api/settings` 附带的只读 `generationPolicy`）：读取/保存公开配置页负责字段，仅读写 `modelChannel.systemPrompt` 与 `systemPrompts`（`image/video/text/workflow/workflowAgent`）；`modelChannel.channels` 固定返回 `[]`（渠道管理完全归口 `/api/admin/channels`，匿名 `GET /api/settings` 永不暴露内部渠道 `baseUrl`/`remark`/`id`/`models`），`auth`/`site`/`features` 不由此入口覆盖；写操作强制审计 |
| `GET|POST /api/admin/settings/basic` | 最小 DTO `AdminBasicSettingsPayload`（`{auth, apiLog}`）：读取/保存注册/法务与 API 日志清理配置（先校验原始值；写审计），响应仅返回规范化后的 `{auth, apiLog}` |
| `GET|POST /api/admin/settings/sms` | 最小 DTO `AdminSmsSettingsPayload`（`{enabled, sms}`）：读取/保存短信登录开关与厂商配置（密钥留空沿用旧值；写审计），响应仅返回脱敏后的 `{enabled, sms}` |
| `GET|POST /api/admin/settings/storage`、`POST /api/admin/storage/*` | 由 storage 模块提供；读写平铺最小存储 DTO（`{mode, serverPublicBaseUrl, allowPrivateProxy, localOffloadBudgetBytes, offloadEnabled, providers, capacityCheck, capacityLimitBytes}`，其中 `mode` 为 `server_s3` 等现行枚举），写审计并仅返回 storage 模块自有的脱敏存储配置视图 |
| `GET|POST /api/admin/settings/payment` | 最小 DTO `PrivatePaymentSetting`（`{defaultCurrency, usdCnyRate, membership, storage}`）：读取/保存支付销售开关/币种汇率/商品配置（校验汇率格式；写审计），响应仅返回规范化后的 `PrivatePaymentSetting` |
| `GET|POST /api/admin/settings/billing-auto-refund` | 账单自动退款配置（billing 模块实现；默认关闭，仅开启时自动退款 worker 生效；已退款后晚到作品不自动补扣，需管理员显式恢复） |
| `GET|PUT /api/admin/runtime-policy`、`POST /api/admin/runtime-policy/reset` | 运行时配额读取/保存/重置 |
| `GET /api/admin/site`、`POST /api/admin/site` | 首页走马灯读取/保存 |
| `GET /api/admin/settings/features`、`PUT /api/admin/settings/features` | 功能开关读取/增量保存（`feature_availability` 行，写审计） |
| `GET|POST|PUT|DELETE /api/admin/banner-announcements*` | 常驻通知管理（`banner_announcements` 表） |
| `GET|POST /api/admin/credit-policy` | 积分策略（billing/admin 归属） |
| `GET /api/storage/config` | **公开存储配置唯一来源**（`{mode, agentHistoryMB}` 等；前端不再从 `/api/settings` 读取 `storage`） |

### 单条渠道 CRUD、乐观锁与分组排序（替代旧 `/api/admin/settings/channels`）

渠道管理已硬切为单条 CRUD 与显式分组排序接口（彻底下线全量覆写 `ReplaceModelChannels`），全部写操作同事务写管理审计并失效渠道目录缓存：

| 方法与路径 | 说明 |
| --- | --- |
| `GET /api/admin/channels`、`POST /api/admin/channels` | 列表查询（返回脱敏视图及模型库存统计）与单条创建 |
| `PATCH /api/admin/channels/:id` | 单条更新：**强校验 `expectedUpdatedAt` 乐观锁**（并发修改返回 409 `conflict`）；保留未传入的 `bridgeId`；**安全约束**：若修改 `baseUrl`，严禁沿用旧加密密钥（`apiKey`/`uploadApiKey`），必须显式提供新密钥或置 `clearApiKey=true` |
| `DELETE /api/admin/channels/:id` | 单条软删（**409 强保护**）：先校验旗下模型不被活跃逻辑模型或在途任务占用（占用则返回 409 `conflict` 并在 `data` 列出 `blockingLogicalModels` / `activeTaskCount` 阻塞清单）；校验通过后同事务清空加密密钥（`api_key`/`upload_api_key`），仅软删本渠道下 `channel_models` 与 `channel_model_price_tiers` 价档（受 `WHERE deleted_at IS NULL` 部分唯一索引保护）；失效路线仅单条标红，绝不清空健康备线 |
| `POST /api/admin/channels/:id/duplicate` | 深拷贝渠道及旗下全部 `channel_models` 与价档配置；安全起见不复制敏感密钥（`apiKey`/`uploadApiKey` 置空）且默认停用副本 |
| `POST /api/admin/channels/export`、`POST /api/admin/channels/import` | 渠道配置脱敏导出与批量导入 |
| `GET|PUT /api/admin/channels/model-group-order` | 读取/保存后台模型管理页分组排序（不影响前台 `displayGroupOrder`） |
| `PUT /api/admin/channels/display-group-order` | 保存前台选模器一级聚合模型排序（不影响后台 `modelGroupOrder`） |

### 对象存储硬切规则

- **七牛云 Kodo 统一走 AWS SDK v2 S3 兼容协议**：已拔除 `github.com/qiniu/go-sdk/v7`，七牛云与其他 S3 兼容存储统一经 AWS SDK v2 `s3Driver` 访问（自动归一化 `z0/z1` 等旧区域代号与默认 Endpoint `https://s3.<region>.qiniucs.com`，并校验公网 HTTPS 或私网白名单）。
- **STS 临时凭据支持**：阿里云 OSS、腾讯云 COS（以及 S3 兼容 / 火山 TOS）均支持配置 `sessionToken`（STS 临时安全令牌），管理端脱敏视图仅回显 `hasSessionToken`，严禁明文下发。
- **只读容量统计与超限告警（绝不禁用生产 S3）**：容量测算对未保存草稿只读执行绝不落库；对已保存 provider 在行锁事务内复核连接未并发修改后，**仅局部更新 `CapacityBytes`、`CapacityCheckedAt`、`CapacityExceeded` 三个观测字段**（不覆写其他字段、不丢 `SessionToken`）。默认容量阈值 `capacityLimitBytes = 0`（不限）；实测超限时仅标记 `CapacityExceeded=true` 告警并上报 `mfncanvas_storage_capacity_exceeded=1` 指标，**绝不自动禁用启用中的对象存储**。
- **连接变化才要求 `TestTicket`**：保存存储配置仅在 Provider 的连接地址、桶、区域、凭据或 PathStyle 发生实质变化（`!storageProviderConnectionEqual`）时，才强制要求 15 分钟无状态 HMAC `testTicket`；仅调整非连接属性无需重测。
- **无状态 S3 Multipart 与大视频流式化**：云存储分片上传全链路走无状态对象存储 Multipart（`CreateMultipartUpload`/`UploadPart`/`CompleteMultipartUpload`/`AbortMultipartUpload`，状态持久化于 `upload_reservations` 的 4 列 S3 Multipart 字段，多实例无本地粘性）；大视频上传/转存/探测全链路走受控临时文件流式化，避免全量入内存 OOM。

### 支付配置与插件安全规则

- **生产禁止 HTTP 上传可执行插件**：生产环境（及未显式开启 `PAYMENT_PLUGIN_DEV_BUILD=true` 时）禁止通过 HTTP 上传含支付能力或可执行载荷的插件包（仅随镜像只读交付）；HTTP 插件管理仅放行声明式协议 JSON 插件，且禁止覆盖宿主内置插件。
- **动态表单与易支付 `payTypes`**：管理端支付渠道配置表单按插件 `manifest.Configuration.Fields` 动态渲染，支持 `MethodsFromConfig` 优先读取插件 Descriptor 声明的支付方式字段（如易支付 `payTypes`，兼容数组与逗号分隔字符串）。
- **已付款冻结快照履约与 32 MiB 日对账**：已付款会员订单严格按订单冻结快照履约（不再比对可变商品表 `updated_at`；仅目标用户组被删时写入 `payment_anomalies` 异常 `membership_group_missing`）；日对账 RPC 单次输出上限 32 MiB（2 分钟超时）并按游标分批读取本地已入账订单，详见 [算力充值、支付与对账](credit-recharge.md)。
- **多实例插件权威存储与热同步**：声明式插件持久化至 PG 权威表（`plugin_registry_entries` / `plugin_package_blobs`），本机按不可变内容寻址目录 `unpacked/<sha256>/` 缓存，并通过 Redis 广播（`plugin-cluster-sync`）全集群热同步。

## 5. 逻辑模型双定价与成本快照

逻辑模型的用户售价策略由 `logical_models.price_policy` 决定（`unified` 统一价 / `channel` 跟随渠道价），管理端 `GET/POST/PATCH /api/admin/logical-models` 明确读写，默认 `unified`，再次保存不会把已选策略改回 `channel`；来源同步（`SourceChannelModelID`）只在请求未显式选择策略时默认 `channel`，不会覆写已选 `unified` 与统一价字段。逻辑模型的能力并集/交集边界统一由后端单源纯函数 `LogicalCapabilityBounds`（`internal/modules/channels/service/logical_capability_bounds.go`）与管理端接口 `POST /api/admin/logical-models/capability-preview` 输出，与保存校验共用同一口径，禁止前端重复推导。

- **`unified`（统一售价）**：用户售价只读取逻辑模型自身规则（`billing_mode` 支持 `fixed_request`/`per_second`/`token`/`image_usage`、`unit_price_microcredits`、Token 四价、`image_pricing`、视频参考单价 `reference_video_*`），按用户分组倍率/汇率与分组模型覆盖换算，不叠加渠道销售价档。实际执行线路允许**只配置成本档、没有渠道销售价**，但必须存在启用且满足当前计费模式必需字段的成本价档（`channel_model_price_tiers.cost_*`，`cost_configured=true`）；否则保存/选路/报价明确失败，不按 0 默许。管理端启用统一价模型时，至少一条启用线路必须具备可结算成本价档；只成本档的渠道模型也允许保存并启用，但不会出现在按渠道销售价展示的直连目录中。
- **`channel`（跟随渠道价）**：用户售价读取选中线路的有效销售价档与 `price_version`；供应商成本读取同一价档的独立 `cost_*` 快照。该策略下线路必须同时具备有效销售价档与按计费模式完整的必需成本价档；缺必需成本时保存启用、目录可用性（后台线路 `available`/`availabilityError`、公开目录与选路）、报价均明确拒绝，不按 0 记录成本。
- **唯一计费数量规则**（`internal/shared/billingrules/charge.go`，由 `billing/service` 与 `channels/application` 报价共用）：`fixed_request` 下视频/音频每个实际计费请求数量固定为 1（秒数只作为业务用量保留），图片/文本按规范化请求次数/张数（`RequestCount`，至少 1，图片为业务张数）；`per_second` 使用生成秒数，并在视频开启参考视频计费且存在参考视频时累加参考秒数；`token` 区分估算与实际分类 Token（视频按公式/实际输出 Token，普通文本区分普通输入、缓存读、缓存写与输出，视频预占按公式 Token 额外 10% 缓冲）；`image_usage` 使用输入图片张数与输出图片数量/像素档。业务用量（生成秒数、请求/张数等）与计费用量分开保留：`BillingUsage`/`QuotedPrice` 同时保存 `quantity`（计费数量）与业务用量，任务/预算继续按规范输入秒数统计，成本用业务/实际用量独立计算。
- **独立成本与结算**：`billing_orders` 保存用户售价快照（`price_policy`、`tier_id`、`price_version`、`billing_mode`、单价/Token 价、倍率、`quantity`、`business_quantity`、`reference_video_billed`、`reference_video_seconds`、图片定价/用量）与金额字段（`amount_microcredits` 报价预计、`reserved_amount_microcredits` 实际冻结、`authorized_hold_limit_microcredits` 授权冻结上限、`charge_limit_set`/`charge_limit_microcredits` 可设消费上限、`uncapped_amount_microcredits` 超限前未截断金额、`actual_amount_microcredits` 实收）和独立成本快照（`cost_*`，含 `cost_billing_mode`、`cost_quantity`、`cost_amount_microcredits`，仅内部核算/管理端统计可见，不进入公开目录与用户报价）。成本按成本价档与成本计费模式独立计算，不把用户计费数量直接赋给成本数量：固定按次成本数量为 1；按秒使用生成秒数×普通成本单价 + 计入的参考秒数×参考成本单价（保留普通与参考单价并存）；Token 按百万单位与输入/输出/缓存读/缓存写分别计价，视频参考视频计费使用参考输出 Token 成本单价；图片按成本像素档与实际输入/输出计算；不乘用户分组倍率。人工核对结算与恢复补扣按订单持久化的 `business_quantity`/`reference_video_seconds`/`reference_video_billed` 重算成本，与正常终态结算同口径。统一价与渠道价共用 `internal/shared/billingrules` 与 `billing/service` 的整数微积分计算、倍率、汇率、参考视频、图片用量、舍入与 Token 规则。
- **终态结算与核对**：任务终态证据 `settlement_evidence_json` 记录生成秒数、参考视频秒数、音频时长、Token 分类用量与图片实际用量；`billing/service` 终态结算按与报价相同的数量/参考视频/图片像素规则计算实收与独立成本。普通 `canvas_image` 成功结算前固化真实图片用量（复用 `RecordImageBillingUsage`），缺失/无效证据转 `uncertain`；实际金额超过账单冻结的 `charge_limit_microcredits`（按秒/Token/图片等）不静默截断或补扣，统一按业务性结算失败置 `uncertain` 等待人工核对。
- **同步无感自动切线与分布式熔断**：已彻底移除旧 C 端 15 分钟暂停确认态（`tasks.route_switch_*` / `POST /api/v1/tasks/:id/route-switch` / `route-switch-expiry` worker）与拆层执行计划表。上游返回明确 HTTP 错误时写入进程内缓存 + Redis 分布式熔断器（`RouteCircuitBreaker`）：`401/403` 熔断渠道 10 分钟（`channel:<channelID>`）、`404` 熔断渠道模型 10 分钟（`channel-model:<channelModelID>`）、`429` 熔断渠道 30 秒（若上游提供合理 `Retry-After` 按其时长，上限 10 分钟），选路自动跳过已熔断线路。仅当任务运行中、未取得上游任务号且提交状态仍为未提交（`provider_dispatch_state` 为空或 `pending`）时，事务外按排除已试与已熔断线路探测最多 4 条备用候选（不持有行锁），随后在唯一数据库事务内严格按全局锁序先锁活跃用户行（`LockUserActiveTx`）→ 算力账户 → 任务 → 账单并在当前 `tx` 内复核依次尝试直切：`unified` 模式锁定用户售价与版本不变，仅更新供应商成本快照、路由/协议绑定与尝试；`channel` 模式按原订单创建时间重算备用线路价格并在账户余额、原 `ChargeLimit` 与轮次预算内原子补扣或退回预占差额（超原 `ChargeLimit`、余额不足或轮次预算不足跳过该候选）；全部候选不可直切时直接终止切线并保留原失败全额退款，绝不进入人工暂停确认态。`sending/accepted/unknown` 一律不自动切线：恢复时按原提交键查询回执，已受理转回查、明确未受理才条件回退 `pending` 换键重试/切线、未知保留 `uncertain`。历史订单始终按成交快照解释，不被后续配置改动重算。

## 6. 已移除的旧字段与变量

- settings 旧字段：`aiLog`、`nodeRegenerateBehavior`、`allowPrivateNetwork`、公开配置 `publicBaseUrl`、公开设置中的 `storage` 投影、存储 provider `testedAt` / `testedDigest`、已下线的自定义渠道功能开关及旧 `settings_normalize` 兼容分支。
- 支付插件配置字段统一为 **`siteOrigin`**（用于拼接支付回调地址 `/api/payments/notify/:providerId/:configId`）；旧 `publicBaseUrl` 字段名已删除，不保留兼容别名；支付宝必填 `sellerId`。
- 旧环境变量：`CANVAS_PUBLIC_BASE_URL`（改 `PUBLIC_BASE_URL`）、`CANVAS_ALLOW_PRIVATE_UPSTREAMS`（删除，改 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS`）、`CANVAS_MCP_ALLOWED_PRIVATE_HOSTS`（删除，改为独立的 `MCP_ALLOWED_PRIVATE_HOSTS`，仅作用于 MCP 出站）、`PROMPT_DATA_DIR`、`JWT_EXPIRE_HOURS`。
- 保留项：`vquality`、`videoSize` 为当前有效的生成参数，不是旧字段。
