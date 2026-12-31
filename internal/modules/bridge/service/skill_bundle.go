package service

import (
	"fmt"
	"strings"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
)

// BridgeSkillVersion 是当前 mfn-bridge 多文件技能包语义版本号。
const BridgeSkillVersion = "2.1.0"

// RenderSkillMarkdown 生成动态注入站点域名的 mfn-bridge 主入口 SKILL.md。
func RenderSkillMarkdown(serverOrigin string) string {
	origin := normalizeSkillOrigin(serverOrigin)
	return fmt.Sprintf(`---
name: mfn-bridge
version: %s
description: 通过 mfn-bridge CLI（短别名 mfn）与 mfncanvas MCP 免浏览器操作没烦恼无限画布工作台（账号余额、13 节点画布读写与编排、单源平台工具检索/知识库/角色商品卡/受控媒体生成提案、资源库与模型 Schema 探查）及本机受控协同。
---

# mfn-bridge 创作与本地连接技能（v%s）

本技能用于让本地 Agent（Claude Code、Codex CLI、Cursor、Antigravity、Windsurf、OpenClaw 等）免打开浏览器标签页，以结构化、可审计的方式操作没烦恼在线工作台（%s），并与本机 ComfyUI / 剪映 / FFmpeg / 本地素材库无缝协同。

## 1. 六大执行铁律（必须遵守）

1. **先查身份与余额，再做写/收费调用**：开工前先运行 `+"`mfn account whoami --json`"+` 与 `+"`mfn account balance --json`"+`，涉及收费媒体生成前确认余额、并发准入与当前会话权限。
2. **先探模型 Schema，严禁盲猜参数**：涉及生图/生视频/音频模型、画幅、时长、分辨率、参考图上限时，先执行 `+"`mfn model list --json`"+` 与 `+"`mfn model schema <modelId> --json`"+`。
3. **修改画布必带乐观锁**：改画布前先拉取最新 `+"`revision`"+`；若返回 `+"`409`"+` 版本冲突，必须重新 `+"`mfn canvas get --summary --json`"+` 核对合并后再重试，禁止盲目覆盖。
4. **长文本严禁直接拼进 Shell 引号**：剧本、分镜、多行提示词必须通过 `+"`--content-file <path>`"+` 或 stdin `+"`--content -`"+` 传入，防止引号或换行转义损坏。
5. **13 类节点与单源平台工具零退化调用**：快捷画布/大文件上传下载优先走 CLI（`+"`mfn canvas ...`"+` / `+"`mfn resource ...`"+`）；知识库检索、角色卡/商品卡放置、生图/生视频与批量生成统一走 `+"`mfn tools list|query|propose|work`"+` 或 `+"`mfncanvas`"+` stdio MCP。
6. **绝不索要密码或 Cookie**：未绑定时仅提示运行 `+"`mfn-bridge login --server %s`"+` 在浏览器独立授权页一键确认绑定；遇到 `+"`outcome_unknown`"+` / `+"`reconciling`"+` 本地任务绝不盲目重跑。

## 2. 本机 5 大确定性创作能力（无远程 Shell）

本地守护进程专注提供 5 项确定性零风险创作协同能力，不提供远程 Shell 命令执行：
1. 本机 ComfyUI（`+"`comfyui.run_workflow`"+`）
2. 剪映草稿工程导出（`+"`jianying.create_draft`"+`）
3. FFmpeg 音视频媒体质检（`+"`media.inspect`"+`）
4. 本地参考资料库 RAG（`+"`rag.search`"+` / `+"`rag.ingest`"+`）
5. 本地第三方 MCP 插件宿主（`+"`mcp.list_tools`"+` / `+"`mcp.call_tool`"+`）

## 3. 高频命令速查（短命令 `+"`mfn`"+` 等价于 `+"`mfn-bridge`"+`）

### 账号、余额与默认上下文
`+"```bash"+`
mfn account whoami --json
mfn account balance --json
mfn context show --json
mfn canvas use <canvasId>
`+"```"+`

### 13 节点画布创建、按需读取与原子编排
支持全部 13 类一等基础节点：`+"`text`"+`、`+"`note`"+`、`+"`image`"+`、`+"`panorama`"+`、`+"`video`"+`、`+"`audio`"+`、`+"`config`"+`、`+"`colorgrade`"+`、`+"`media-conversion`"+`、`+"`director`"+`、`+"`group`"+`、`+"`character`"+`、`+"`product`"+`。
`+"```bash"+`
mfn canvas list [--search 关键词] --json
mfn canvas create --title "主视觉分镜画布" --use --json
mfn canvas get [canvasId] --summary --json
mfn canvas get [canvasId] --full --out ./canvas.json
mfn canvas node get [canvasId] <nodeId> --json
mfn canvas node add [canvasId] --type text --title "镜01脚本" --content-file ./shot1.txt --json
mfn canvas node add [canvasId] --type image --title "主角定妆" --upload ./hero.png --connect-from <prevNodeId> --json
mfn canvas connect [canvasId] <fromNodeId> <toNodeId> --json
mfn canvas disconnect [canvasId] <fromNodeId> <toNodeId> --json
mfn canvas batch [canvasId] --file ./ops.json --json
`+"```"+`

### 单源平台工具（知识库 / 角色商品卡 / 受控媒体提案）
`+"```bash"+`
mfn tools list --json
mfn tools query --canvas <canvasId> --name knowledge_search --args '{"query":"美妆主图构图规范"}' --json
mfn tools query --canvas <canvasId> --name anchor_card_search --args '{"kind":"all"}' --json
mfn tools propose --canvas <canvasId> --name place_anchor_card --args '{"kind":"character","cardId":"card_xxx"}' --json
mfn tools propose --canvas <canvasId> --name generate_image --args-file ./gen.json --json
mfn tools work --canvas <canvasId> --json
`+"```"+`

### 资源库、模型探查与任务跟踪
`+"```bash"+`
mfn resource list [--kind image|video|audio] --json
mfn resource get <resourceId> --json
mfn resource download <resourceId> --out ./downloads/
mfn resource upload ./local.png --json

mfn model list --capability video --json
mfn model schema <modelId> --json
mfn task get <taskId> --wait --json
`+"```"+`

## 4. MCP 接入（服务名 `+"`mfncanvas`"+`）
- Codex：`+"`codex mcp add mfncanvas -- mfn-bridge mcp`"+`
- Claude Code：`+"`claude mcp add --scope user --transport stdio mfncanvas -- mfn-bridge mcp`"+`
- 本地受控 HTTP MCP：`+"`mfn-bridge mcp --transport http --addr 127.0.0.1:8765`"+`（自动启用 Bearer Token 与纯 IP 回环零信任防线）
- 一键自动武装：`+"`mfn-bridge skill install --target all`"+`

## 5. 按需查阅专题手册（Progressive Disclosure）

- `+"`references/cli-reference.md`"+` — 全量命令参数、JSON 输出字段与退出码
- `+"`references/canvas-12-nodes-playbook.md`"+` — 13 类一等节点能力矩阵、连线规则与批量自动排布 SOP
- `+"`references/platform-tools-playbook.md`"+` — 单源 external 平台工具（知识库、角色/商品卡、受控生图生视频审批）SOP
- `+"`references/hybrid-local-workflow.md`"+` — 本地 ComfyUI / 剪映 / FFmpeg 与没烦恼云端画布混合协同流程
- `+"`references/guardrails-and-troubleshooting.md`"+` — 费用审批边界、409 冲突处理、Token 续期与故障排查
`, BridgeSkillVersion, BridgeSkillVersion, origin, origin)
}

// BuildSkillBundle 构造完整的 mfn-bridge 多文件技能包。
func BuildSkillBundle(serverOrigin string) bridgedto.SkillBundlePayload {
	origin := normalizeSkillOrigin(serverOrigin)
	return bridgedto.SkillBundlePayload{
		Name:         "mfn-bridge",
		Version:      BridgeSkillVersion,
		ServerOrigin: origin,
		Files: []bridgedto.SkillFile{
			{Path: "SKILL.md", Content: RenderSkillMarkdown(origin)},
			{Path: "references/cli-reference.md", Content: renderSkillCLIReference(origin)},
			{Path: "references/canvas-12-nodes-playbook.md", Content: renderSkillCanvasPlaybook()},
			{Path: "references/platform-tools-playbook.md", Content: renderSkillPlatformToolsPlaybook()},
			{Path: "references/hybrid-local-workflow.md", Content: renderSkillHybridWorkflow()},
			{Path: "references/guardrails-and-troubleshooting.md", Content: renderSkillGuardrails(origin)},
		},
	}
}

func normalizeSkillOrigin(serverOrigin string) string {
	origin := strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	if origin == "" {
		return "https://your-mfncanvas-domain"
	}
	return origin
}

func renderSkillCLIReference(origin string) string {
	return fmt.Sprintf(`# mfn-bridge CLI 全量命令参考

站点：%s

## 全局选项与退出码
- `+"`--json`"+`：输出结构化 JSON（供 Agent 解析）
- `+"`-q / --quiet`"+`：仅输出核心 ID（适合 shell 变量捕获，例如 `+"`CID=$(mfn canvas create --title \"新画布\" -q)`"+`）
- 退出码：`+"`0`"+` 成功 | `+"`1`"+` 常规错误 | `+"`2`"+` 参数错误 | `+"`3`"+` 未绑定/凭证失效 | `+"`4`"+` 409 版本冲突

## 命令一览

| 域 | 命令 | 说明 |
| --- | --- | --- |
| 账号 | `+"`account whoami`"+` | 当前绑定账号信息、设备信息、算力余额与站点功能开关 |
| 账号 | `+"`account balance`"+` | 可用积分、预占冻结积分与计费状态 |
| 画布 | `+"`canvas list / create / use / get`"+` | 检索、新建、绑定默认画布，支持 `+"`--summary`"+` 与 `+"`--full`"+` |
| 节点 | `+"`canvas node get / add / update / delete`"+`、`+"`canvas connect / disconnect`"+`、`+"`canvas batch`"+` | 支持全部 13 类节点的单点、连线/断连与原子批量编排 |
| 平台工具 | `+"`tools list / query / propose / work`"+` | 零退化调用服务端单源 external 工具（知识库、角色/商品卡、受控生成提案） |
| 资源 | `+"`resource list / get / download / upload`"+` | 浏览、查询、下载云端资源或上传本地文件并登记 |
| 素材 | `+"`asset list [--limit 20]`"+` | 列出当前账号素材库摘要 |
| 模型 | `+"`model list / schema <modelId>`"+` | 动态检索当前账号可用逻辑模型与能力参数边界 |
| 任务 | `+"`task get <taskId> [--wait]`"+` | 查询或轮询等待云端异步生成任务终态 |
| 技能与 MCP | `+"`mcp`"+`、`+"`skill install --target <claude|codex|cursor|antigravity|windsurf|openclaw|all>`"+` | 启动 `+"`mfncanvas`"+` stdio MCP 或一键武装本地终端 Agent |
| 升级与自检 | `+"`update [--check]`"+`、`+"`doctor`"+`、`+"`status`"+` | 检查新版本并经 SHA256SUMS 强校验原地升级，或探测本机创作引擎环境 |
`, origin)
}

func renderSkillCanvasPlaybook() string {
	return `# 13 类画布节点编排 Playbook（Canvas-as-Code）

## 1. 13 类一等基础节点与连线矩阵
- **生成与内容节点**：` + "`text`" + `（脚本/提示词）、` + "`image`" + `（图片）、` + "`panorama`" + `（2:1 球形全景图）、` + "`video`" + `（视频）、` + "`audio`" + `（配音/音乐）、` + "`config`" + `（生成配置，禁止两个 ` + "`config`" + ` 互连）。
- **非破坏性与机位节点**：` + "`colorgrade`" + `（图片调色）、` + "`media-conversion`" + `（Canny/线稿预处理）、` + "`director`" + `（3D 导演台：仅接受 ` + "`image/panorama/character/product`" + ` 输入，仅输出到 ` + "`image/panorama/video`" + `）。
- **资产锚点、批注与容器节点**：` + "`character`" + `（角色卡，仅作起点）、` + "`product`" + `（商品卡，仅作起点且禁连 ` + "`audio`" + `）、` + "`note`" + `（便笺批注，不参与连线）、` + "`group`" + `（区域分组容器，不参与任何连线）。

## 2. 原子批量落镜示例
` + "```json" + `
{
  "ops": [
    { "type": "add_node", "nodeId": "n_script", "nodeType": "text", "title": "分镜脚本", "content": "清晨阳光洒在咖啡馆桌面..." },
    { "type": "add_node", "nodeId": "n_ref", "nodeType": "image", "title": "商品参考图", "resourceId": "res_xxx", "afterNodeId": "n_script", "connectFrom": "n_script" }
  ]
}
` + "```" + `
提交命令：` + "`mfn canvas batch <canvasId> --file ./ops.json --json`" + `。

## 3. 省 Token 读取与 409 冲突恢复
- 优先使用 ` + "`mfn canvas get <id> --summary --json`" + ` 与 ` + "`mfn canvas node get <id> <nodeId> --json`" + `。
- 遇到 ` + "`409`" + ` 冲突时，重新拉取最新 ` + "`revision`" + ` 合并后再提交增量操作。
`
}

func renderSkillPlatformToolsPlaybook() string {
	return `# 单源平台工具调用 Playbook（知识库 / 角色商品卡 / 媒体生成提案）

` + "`mfn-bridge`" + ` 直接对接后端单源 ` + "`toolcatalog`" + ` 中全部支持 ` + "`external`" + ` 环境的工具，无需打开浏览器中继即可完成高级工作流：

1. **查看当前启用工具 Schema**：
   ` + "```bash" + `
   mfn tools list --json
   ` + "```" + `
2. **只读查询类工具（` + "`tools query`" + `）**：
   - 检索画布概要或系统/私有知识库：` + "`get_canvas_summary`" + `、` + "`knowledge_search`" + `
   - 检索跨画布角色卡/商品卡库：` + "`anchor_card_search`" + `
   - 探查可用生图/生视频/生音频模型与预检：` + "`list_models`" + `、` + "`preflight_media`" + `
3. **画布写入与媒体生成（` + "`tools propose`" + `）**：
   - 放置已有角色卡/商品卡或新建更新资产卡节点：` + "`place_anchor_card`" + `、` + "`upsert_character_card_node`" + `、` + "`upsert_product_card_node`" + `
   - 提交单次或批量生图/生视频/音频任务：` + "`generate_image`" + `、` + "`generate_video`" + `、` + "`generate_audio`" + `、` + "`generate_media_batch`" + `
   - 说明：若用户针对会话显式设置了 ` + "`read_only`" + ` 或 ` + "`request_approval`" + ` 则严格遵守；未设置显式限制的外部直通创作通道可在账号余额与并发准入边界内直接提交异步生成并静默回写画布节点。
`
}

func renderSkillHybridWorkflow() string {
	return `# 本机与云端混合工作流 Playbook

1. **本地 ComfyUI / FFmpeg 产出 → 一键上云端画布**：
   ` + "```bash" + `
   mfn canvas node add <canvasId> --type image --title "镜03精修" --upload ./out/shot03.png --connect-from n_shot02 --json
   ` + "```" + `
2. **云端生成成片 → 下载至本机剪映 / 调色 → 回传归档**：
   ` + "```bash" + `
   mfn resource download <resourceId> --out ./work/raw.mp4
   mfn resource upload ./work/final.mp4 --kind video --json
   ` + "```" + `
`
}

func renderSkillGuardrails(origin string) string {
	return fmt.Sprintf(`# 安全守卫与故障排查手册

- **凭证存储与静默续期**：设备 Ed25519 私钥与令牌保存在系统密钥库，AccessToken（`+"`mfba_`"+`）过期时自动通过 `+"`/api/bridge/device-tokens/refresh`"+` 续期。
- **凭证失效重绑**：若退出码为 `+"`3`"+`（设备被吊销或 RefreshToken 过期），提示用户运行：
  `+"```bash"+`
  mfn-bridge login --server %s
  `+"```"+`
- **未知态防重跑铁律**：本地任务处于 `+"`outcome_unknown`"+` 或 `+"`reconciling`"+` 时，必须先检查本机实际产出并由人工核对，严禁自动重跑引发重复副作用。
`, origin)
}
