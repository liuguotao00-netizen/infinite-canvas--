---
name: 电商多模型镜头提示词
description: "多模型镜头提示词适配指南：将电商带货分镜表转化为适配画布可用视频模型的结构化中英双语提示词（文生视频 / 首帧图生视频 / 首尾帧 / 主体参考），内置商品外观锁定（PRODUCT LOCK）、运镜词表、正负向约束与画布 list_models / preflight_media / generate_video 衔接流程，严禁编造模型价格或规格上限。Use when the user wants shot prompts adapted for Seedance, 可灵 Kling, Veo, Hailuo/海螺, Wan/通义万相, MiniMax H3 or any video model, asks 怎么写视频提示词, camera movement terms, or a model returns deformed products."
---

# 电商多模型镜头提示词

同一个带货分镜，不同视频模型对动作、运镜与参考图的理解偏好不同。本技能提供一套**模型中立的通用镜头骨架 + 输入模式适配规则**，并与当前画布的真实模型查询、预检和视频生成工具无缝衔接。

> **参数真实性红线**：严禁凭记忆编造任何视频模型的价格、时长上限、分辨率或帧率。需要核实当前可用视频模型与真实规格时，必须先调用 `get_generation_config`、`list_models` 与 `preflight_media` 读取平台实时数据。

## 平台工具与协作流程

- **读取分镜与参考图**：先调用 `get_canvas_summary`、`get_selected_nodes`、`query_canvas_nodes`、`get_node` 或 `get_upstream_nodes` 读取画布中的分镜文本节点和商品参考图节点，确认真实 `nodeId`。
- **查询真实模型与规格**：
  - 调用 `get_generation_config` 读取当前默认视频模型配置；
  - 调用 `list_models`（传 `mode: "video"`，必要时传 `referenceNodeIds`）查看平台真实可用的视频模型、支持模式、规格与价格摘要；
  - 确定目标模型与画幅/时长后，调用 `preflight_media`（`mode: "video"`）校验 `size`、`seconds` 与 `sourceNodeIds` 是否合法。
- **沉淀提示词节点**：使用 `create_text_node` 或 `apply_canvas_batch` 将逐镜提示词落盘到画布文本节点，通过 `create_connection` 连接对应分镜与商品参考图节点，多镜头使用 `create_group` 归组整理。
- **生成视频（须经用户确认）**：用户确认逐镜提示词与目标模型后，再调用 `generate_video`（显式传入真实 `sourceNodeIds` 及核验过的 `logicalModelId` 或 `channelId`+`modelKey`、`size`、`seconds`），并通过 `get_media_task_status` / `get_generation_task` 跟踪任务进度；未经用户明确确认不得批量发起付费视频生成。

## 输入信息

- 逐镜分镜表（来自画布文本节点或用户消息）
- 目标视频模型（从 `list_models` 获取或先输出「通用适配版」）
- 每镜输入模式：文生视频 / 首帧图生视频 / 首尾帧 / 主体参考
- **PRODUCT LOCK（商品外观锁定描述）**：基于真实商品图提炼的不可变外形、主色、材质、结构件与 Logo 特征

## 通用镜头骨架

```text
{主体 + PRODUCT LOCK} , {单一主体动作} , {环境/场景} , {单一运镜} , {景别/角度} , {光线/色调} , {质感与节奏}
约束：{保持商品外观与 Logo 不变} {不生成乱码文字} {不出现无关品牌与多余手指}
```

### 六条跨模型黄金原则

1. **用具体物理动词替代抽象形容词**：写「冰块从上方落入透明杯口，激起细小水花」而非「展示极致清凉保冰体验」。
2. **一镜一个动作、一个运镜**：同时叠加推进 + 横移 + 环绕极易导致商品穿模或结构崩坏。
3. **固定运镜词位置**：将明确运镜短语放在固定位置（必要时置前），避免与其他镜头修饰词打架。
4. **商品描述克制且具象**：用「品类 + 颜色 + 材质 + 标志性结构」锁定外观，避免堆砌空泛修饰词。
5. **图生视频只写变化**：传入真实商品图作首帧或参考图时，不要在提示词里重复重写整张背景与外形细节，只写「接下来发生的动作 + 运镜 + 保真约束」，避免模型重画商品。
6. **默认输出中英双语**：国产中文模型可直接用中文版，海外模型优先英文版，同时交付两者便于用户按需切换。

## 标准运镜词表

| 中文运镜 | English Term | 适用电商镜头 |
| --- | --- | --- |
| 缓慢推近 | slow push-in / dolly in | 商品主视觉亮相、核心卖点聚焦 |
| 缓慢拉远 | slow pull-out / dolly out | 从材质微距过渡到使用全景、结尾收束 |
| 水平横移 | smooth truck left / right | 桌面陈列、多色系/配件依次展示 |
| 轻幅环绕 | gentle 30° orbit around the product | 展示立体廓形、瓶身/机身光泽 |
| 俯拍下降 | top-down crane down | 开箱平铺、桌面操作视角 |
| 手部跟拍 | tracking shot following the hand | 拧盖、按压、涂抹、拿取等真实使用动作 |
| 固定机位 | locked-off static camera | 前后对比测试、需要后期压字的画面 |
| 微距特写 | macro close-up, shallow depth of field | 织物纤维、金属拉丝、接缝工艺、液体质地 |
| 快速推近 | quick punch-in | 前 3 秒视觉钩子、关键细节突显 |

## 输入模式适配规则

| 输入模式 | 提示词写法要点 | 画布 `sourceNodeIds` 建议 |
| --- | --- | --- |
| 文生视频 | 完整骨架 + 详细 PRODUCT LOCK；适合纯氛围空镜或痛点情景，不建议用于高保真商品特写 | 传空数组 `[]` |
| 首帧图生视频 | 删去静态外观与背景复述，只保留「单一动作 + 单一运镜 + 光影联动 + 保真约束」 | 传入真实首帧商品图/锚定图节点 ID |
| 首尾帧 | 明确描述从首帧状态到尾帧状态的平滑过渡路径、动作先后与运镜，不塞入多余转场 | 按顺序传入首帧与尾帧图片节点 ID |
| 多图主体参考 | 明确「图片1为主体商品，图片2为场景/细节参考」，提示词写明严格保持参考图商品轮廓、配色与标识 | 按编号顺序传入真实参考图节点 ID |
| 不支持独立负词的模型 | 将约束写成自然正向句：`the product keeps the exact same shape, color, material, and logo; clean image without extra text or watermark` | — |
| 支持负词的模型 | 可补充简洁负词：`deformed product, changed logo, warped text, extra fingers, flicker, watermark` | — |

## 逐镜交付模板

```text
### 镜头 3 · 卖点：长效保冰（首帧图生视频）
绑定来源节点：sourceNodeIds = ["<商品首帧图 nodeId>"]
目标规格：9:16，5s（实际可用值以 preflight_media 为准）
中文提示词：晶莹冰块从画面上方轻落入杯中，溅起细小清澈水花，杯壁保持干爽无水珠；镜头缓慢推近；明亮柔和棚拍光，画面稳定清晰；严格保持参考图杯体造型、配色与标志不变，不生成任何画面文字或水印。
English Prompt: Clear ice cubes drop gently into the bottle from above with a crisp small splash while the exterior stays dry; slow dolly push-in; bright soft studio lighting. Keep the exact product shape, color, matte texture, and logo from the reference image. Clean frame with no on-screen text or watermark.
负向约束（如模型支持）：deformed product, changed logo, warped text, extra fingers, flicker, watermark
稳妥备选运镜：若动态落冰偶发穿模，改为「固定机位 + 极轻微蒸汽/反光流动 + 缓慢推近」
```

## 交付检查清单

- [ ] 每镜仅包含 1 个核心动作与 1 个清晰运镜
- [ ] 图生视频镜头只写动态变化与保真约束，未重复改写参考图外观
- [ ] 提供中英双语提示词，且包含正向自然语言保真约束
- [ ] 未编造任何未经 `list_models` / `preflight_media` 核实的模型价格、时长或分辨率
- [ ] 每镜都标明对应的真实参考图节点（或标注待补首帧图）与稳妥备选运镜

## 常见翻车诊断与修复

| 翻车现象 | 根因与修复办法 |
| --- | --- |
| 模型把商品「重画」变形或改 Logo | 图生视频删掉冗长外观描写，改用高质量锚定图作首帧并强调保持参考图外形、颜色与标志 |
| 运镜指令没有生效 | 仅保留一个运镜短语并将其提前至动作后紧跟位置，去掉相互冲突的镜头动词 |
| 动作过于夸张、手部畸形 | 加上 `subtle, gentle, controlled natural movement`，缩短单镜复杂交互，必要时拆成两镜 |
| 跨镜头色调与质感割裂 | 全片共用同一段光影色调基线句（色温、主光方向、背景材质），多镜头先出锚定首帧图再统一生视频 |
