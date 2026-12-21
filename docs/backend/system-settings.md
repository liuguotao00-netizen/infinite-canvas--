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
| `agent-skills-initialized` | 系统 Skill 首次 seed 标记 |
| `creative-workflows-official-initialized` | 官方创作工作流首次 seed 标记 |

- `runtime-policy` 由 `private.runtime` 持久化，管理端通过 `/api/admin/runtime-policy` 读取、保存与重置。
- 独立表 `banner_announcements` 存常驻通知；`storage_settings`/`storage_locations` 存对象存储配置与位置快照（归 storage 模块）；渠道级参考素材发送方式持久化在 `model_channels.media_transport_json`（归 channels 模块）；`settings` 表只保留 settings 域自身键，不承载跨模块任意 KV。
- **并发保存**：所有设置保存走事务内 `GetSettingsLocked` 读取当前行 → 应用本次分区 patch → 保存并写管理员审计（同一事务）。PostgreSQL 使用 `SELECT ... FOR UPDATE`，SQLite 在事务开始先执行取得 immediate 写锁；不同分区/同分区并发保存不会互相覆盖。
- **严格解析**：`settings` 行 JSON 为空或解析失败时显式返回错误（`解析设置 <key> 失败`），不静默当作零值；功能开关 JSON 无效同样返回错误。
- 原始值校验先于默认化：例如 `apiLog.cleanup` 的非正数保留天数、非法 cron 表达式直接拒绝，不被默认值掩盖。

## 2. 公开配置（`GET /api/settings`）

```json
{
  "modelChannel": {
    "channels": [
      { "id": "ch_xxx", "apiFormat": "openai", "name": "默认渠道", "baseUrl": "https://api.example.com", "models": ["gpt-image-2"], "timeout": 600, "enabled": true, "remark": "" }
    ],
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
    "systemPluginsVisibleToUsers": true
  }
}
```

> 公开设置不再包含 `storage` 字段（已删除）；前端/客户端存储模式请读取 `GET /api/storage/config`（返回 `{mode, agentHistoryMB}` 等公开投影，不暴露凭据）。

### modelChannel

渠道模型目录公开投影与系统提示词；`channels` 只输出启用、已配置 BaseURL 且有模型的渠道公开字段，不包含密钥。默认模型、画布默认张数、流式/Base64/Codex CLI 兼容和视频音频默认值不再在公开配置中维护。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `channels` | object[] | 公开渠道投影（`id`/`apiFormat`/`name`/`baseUrl`/`models`/`timeout`/`enabled`/`remark`） |
| `systemPrompt` / `systemPrompts` | string / object | 总览与分能力系统提示词（image/video/text/workflow/workflowAgent） |

执行协议、能力合同与价档的唯一真相源是 `channel_models`（配 `channel_model_price_tiers`、`logical_model*`），在管理端「模型管理」维护；`public.modelChannel.channels` 与 `channel_models` 的关系由后端投影，不再支持渠道级 `protocol`、`availableWorkflows`、渠道级 `workflows`、`parameterTranslation` 等旧字段。

### auth / site / features

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `auth.allowRegister` | bool | 是否允许注册；关闭后注册接口拒绝新用户 |
| `auth.sms.enabled` | bool | 是否开启短信登录（受 `private.auth.sms` 配置完整性约束） |
| `auth.legal.termsUrl` / `privacyUrl` | string | 用户协议与隐私政策链接 |
| `site.homeBanners` | object[] | 首页走马灯 `{imageUrl, videoUrl, linkUrl, alt, enabled}`；显式空数组表示清空 |
| `features` | object | 由 `feature_availability` 行实时拼装，不写入 `public` 行 |

功能开关字段固定为四个：`creditsEnabled`、`frontendModelsEnabled`、`pluginCenterEnabled`、`systemPluginsVisibleToUsers`。默认值：`creditsEnabled=true`、`frontendModelsEnabled=false`、`pluginCenterEnabled=false`、`systemPluginsVisibleToUsers=true`。管理端使用 `PUT /api/admin/settings/features` **增量 patch**（只覆盖传入字段；未知字段名返回错误），`GET /api/admin/settings/features` 读取当前值。本地/自定义渠道已整体下线，不再提供对应功能开关。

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
      "agentHistoryGlobalMB": 8192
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
| `payment` | 销售开关、默认币种与美元兑人民币结算汇率、会员/存储商品配置；支付渠道密钥与配置存 `payment_provider_configs`，不在此处 |
| `runtime` | 全局运行时配额与对象存储传输策略，管理端可重置为默认值；各模块运行时读取失败必须显式报错，不得静默回退默认策略 |
| `channels` | **管理端聚合视图**中的渠道列表来自 `model_channels`/`channel_models` 实时投影，不落 `settings.private` JSON |
| `storage` | **配置真相不在 settings**：对象存储 Provider、容量检测、服务器公开地址、私网代理开关与连接测试票据由 `internal/modules/storage` 管理并加密存入 `storage_settings`/`storage_locations`，settings 行不持久化存储 Provider 配置；管理端聚合视图 `private.storage` 是 storage 模块的脱敏投影；公开存储配置只经 `GET /api/storage/config` 获取 |

## 4. 管理端接口

| 方法与路径 | 说明 |
| --- | --- |
| `GET /api/admin/settings` | 完整脱敏设置视图（public + private，包含渠道/存储投影） |
| `POST /api/admin/settings/public` | 保存公开配置页负责字段（模型默认值/提示词/流式等；用户访问开关与站点展示保持原样；写审计） |
| `POST /api/admin/settings/basic` | 保存注册/法务与 API 日志清理配置（先校验原始值；写审计） |
| `POST /api/admin/settings/sms` | 保存短信登录配置（密钥留空保留；写审计） |
| `GET|POST /api/admin/settings/storage` | 读取/保存存储配置（由 storage 模块实现；启用 Provider 需有效测试票据；写审计） |
| `POST /api/admin/settings/channels` | 管理端聚合渠道投影保存（真相写 `model_channels`，与设置行同事务，忽略表单 `models` 避免覆盖库存；由 channels 模块实现） |
| `POST /api/admin/settings/payment` | 支付销售开关/币种汇率/商品配置保存（校验汇率格式；写审计） |
| `GET|POST /api/admin/settings/billing-auto-refund` | 账单自动退款配置（billing 模块实现；默认关闭，仅开启时自动退款 worker 生效；已退款后晚到作品不自动补扣，需管理员显式恢复） |
| `GET|PUT /api/admin/runtime-policy`、`POST /api/admin/runtime-policy/reset` | 运行时配额读取/保存/重置 |
| `GET /api/admin/site`、`POST /api/admin/site` | 首页走马灯读取/保存 |
| `GET /api/admin/settings/features`、`PUT /api/admin/settings/features` | 功能开关读取/增量保存（`feature_availability` 行，写审计） |
| `GET /api/admin/settings/storage`、`POST /api/admin/storage/*` | 存储设置与测试/容量/对象维护由 storage 模块 handler 提供 |
| `GET|POST|PUT|DELETE /api/admin/banner-announcements*` | 常驻通知管理（`banner_announcements` 表） |
| `GET|POST /api/admin/credit-policy` | 积分策略（billing/admin 归属） |
| `GET /api/storage/config` | **公开存储配置唯一来源**（`{mode, agentHistoryMB}` 等；前端不再从 `/api/settings` 读取 `storage`） |

## 5. 已移除的旧字段与变量

- settings 旧字段：`aiLog`、`nodeRegenerateBehavior`、`allowPrivateNetwork`、公开配置 `publicBaseUrl`、公开设置中的 `storage` 投影、存储 provider `testedAt` / `testedDigest`、已下线的自定义渠道功能开关及旧 `settings_normalize` 兼容分支。
- 支付插件配置字段统一为 **`siteOrigin`**（用于拼接支付回调地址 `/api/payments/notify/:providerId/:configId`）；旧 `publicBaseUrl` 字段名已删除，不保留兼容别名；支付宝必填 `sellerId`。
- 旧环境变量：`CANVAS_PUBLIC_BASE_URL`（改 `PUBLIC_BASE_URL`）、`CANVAS_ALLOW_PRIVATE_UPSTREAMS`（删除，改 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS`）、`CANVAS_MCP_ALLOWED_PRIVATE_HOSTS`（删除，改为独立的 `MCP_ALLOWED_PRIVATE_HOSTS`，仅作用于 MCP 出站）、`PROMPT_DATA_DIR`、`JWT_EXPIRE_HOURS`。
- 保留项：`vquality`、`videoSize` 为当前有效的生成参数，不是旧字段。
