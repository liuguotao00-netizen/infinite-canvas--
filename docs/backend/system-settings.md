---
title: 系统配置数据结构
description: settings 表中 public 和 private 配置结构说明
---

# 系统配置数据结构

系统配置保存在 `settings` 表中，目前只使用两行：

| key | 说明 |
| --- | --- |
| `public` | 公开配置，前端可以读取 |
| `private` | 私有配置，只给后端和管理员使用 |

## public.value

```json
{
  "modelChannel": {
    "defaultModel": "gpt-image-2",
    "defaultImageModel": "gpt-image-2",
    "defaultVideoModel": "seedance-2.0",
    "defaultTextModel": "gpt-5.5",
    "defaultAudioModel": "gpt-4o-mini-tts",
    "streamImages": false,
    "responseFormatB64Json": false,
    "codexCli": false,
    "videoGenerateAudio": true,
    "canvasImageCount": "1",
    "nodeRegenerateBehavior": "new-node",
    "systemPrompt": "",
    "systemPrompts": {
      "image": "",
      "video": "",
      "text": "",
      "workflow": "",
      "workflowAgent": ""
    }
  },
  "auth": {
    "allowRegister": true,
    "sms": { "enabled": false },
    "legal": { "termsUrl": "", "privacyUrl": "" }
  }
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `modelChannel` | object | 模型渠道公开配置组 |
| `auth` | object | 认证相关公开配置 |

`modelChannel` 字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `defaultModel` | string | 默认模型 key；须与 `channel_models.model_key` **完全一致**（含大小写），且落在 model-catalog 已发布行，否则前台会回退到目录首项 |
| `defaultImageModel` | string | 默认图片模型 key（同上，例如渠道为 `GPT-Image-2` 时勿填 `gpt-image-2`） |
| `defaultVideoModel` | string | 默认视频模型 key（同上） |
| `defaultTextModel` | string | 默认文本模型 key（同上） |
| `defaultAudioModel` | string | 默认音频模型 key（同上） |
| `streamImages` | bool | 云端生图是否默认流式传输 |
| `responseFormatB64Json` | bool | 云端 Image API 是否默认返回 Base64 |
| `codexCli` | bool | 云端是否默认开启 Codex CLI 兼容 |
| `videoGenerateAudio` | bool | 云端视频是否默认生成同步音频 |
| `canvasImageCount` | string | 云端画布默认生图张数，1–15 |
| `nodeRegenerateBehavior` | string | 云端节点再生成：`new-node` 新建衍生 / `overwrite` 覆盖当前 |
| `systemPrompt` / `systemPrompts` | string / object | 系统提示词（总览与分能力） |

渠道内模型的协议、能力合同与价档在管理端 **模型管理**（`channel_models`、`channel_model_price_tiers`）维护。`channels[].models` 仅为该渠道已启用模型 key 的反规范化缓存，真相源是 `channel_models`。

### 模型目录硬切（影策同构）

| 场景 | 行为 |
| --- | --- |
| 管理端拉目录 | `POST /api/admin/channels/:id/models/fetch` → 快照 `channel_catalog_snapshots.models_json` 仅存 **`[]string` 模型 ID** |
| 管理端导入 | 新 `channel_models` 行：`display_name=未分类`，`capability` 为空；能力/协议/价档仅在 **模型管理** 配置 |
| 用户本地渠道拉目录 | 仅 `POST /api/v1/ai/models`（后端代拉，需登录且 `allow_custom_channel`）；前端 **不** 直连上游 `/models` |
| 用户 merge | `mergeFetchedChannelModelCosts` 写入 `modelCosts` 的 `capability` / `displayName` / `capabilityConfig`；**不** 自动写 `protocol`（用户手选执行协议） |
| 前台模型开关开 | `GET /api/v1/models` 合并为虚拟渠道 `logical`；`CreateTask` 远程须 `logicalModelId`（无 `input.config.channelId`） |
| 前台模型开关关 | 仅系统 `GET /api/v1/model-catalog`；带 `logicalModelId` 的 CreateTask 返回目录不匹配 |
| 用户能力筛选 | 只读 `modelCosts[].capability`；不再使用 `modelCapabilities` map |
| 画布合同 | 只认 `generationSpec`（`modelSelection` 为 `logical` \| `channel`）；无 spec 不推断 |
| 目录插件 | 环境变量 `ENABLE_PROVIDER_PLUGINS=true` 时启用百炼等 enrich（见 `.env.example`） |

用户侧请求模式：

| 模式 | 说明 |
| --- | --- |
| 云端渠道 | 登录后默认可用；图/视频/音频/文本/工作流创作走 `POST /api/v1/tasks`（选模：`logicalModelId` 或 `input.config`，禁止顶层 `channelId`/`modelKey`），由 CreateTask 按供应图或渠道模型行协议/合同/价档准入 |
| 本地直连 | 须用户表 `allow_custom_channel` 为真；本地渠道连接经用户配置，未登录可直连上游 Base URL；登录后账号创作仍走 CreateTask |

`auth` 字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `allowRegister` | boolean | 是否允许用户注册，默认允许；关闭后注册入口隐藏，注册接口拒绝新用户 |
| `sms.enabled` | boolean | 是否开启短信登录 |
| `legal.*` | string | 条款 / 隐私链接 |

## private.value

系统渠道连接已硬切到表 `model_channels`（不再以 settings JSON 为真相源）。管理端读写渠道连接信息时仍可能经 settings API 投影；执行协议 **不** 写在渠道行上。

渠道连接字段要点：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `apiFormat` | string | 拉上游目录格式（如 openai / gemini）；**不是**执行协议 |
| `protocol` | string | **已废弃**；保存时清空，不参与执行 |
| `name` / `baseUrl` / `apiKey` | string | 连接名与鉴权 |
| `models` | string[] | 缓存：该渠道在 `channel_models` 中已启用的 `modelKey` |
| `bridgeId` / `comfyUrl` / `uploadApiKey` / `workflowDir` | string | 连接属性（Comfy / RunningHub 上传等） |
| `enabled` | boolean | 是否启用 |
| `remark` | string | 备注 |

执行协议、能力合同、价档只在 `channel_models`：

- `protocol` / `protocolRelease`：注册表 provider id（或 `runninghub-workflow-*` / `comfyui-workflow-*`）与插件发行版 SHA；空 digest 绑定当前发行版
- `capabilityConfig`：合同（audio 强制空；text/image/video 须有对应分支；工作流协议须含 `workflow`）
- `priceTiers`：价档（含 TokenPriceRules、ImagePricing 多档、CostPricing、可选 ReferenceVideo 价）；「可供用户使用」同时控制 enabled+priceConfigured；启用前至少一个有效档
- `referenceVideoBilling`：仅 video；开启后报价/预扣按参考视频加价
- `catalogModelKey`：目录导入溯源；不进公有 model-catalog

已删除：`availableWorkflows`、渠道级 `workflows` 库存、`parameterTranslation` / 参数转译公开字段。工作流与图/视频一样经 model-catalog 选型与 CreateTask 创建。
