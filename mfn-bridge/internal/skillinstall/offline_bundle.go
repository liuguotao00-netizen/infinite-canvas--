package skillinstall

import (
	"fmt"

	"mfncanvas/bridge/internal/cloudapi"
)

func offlineSkillBundle(origin string) *cloudapi.SkillBundle {
	return &cloudapi.SkillBundle{
		Version:      BundleVersion,
		Name:         SkillPackName,
		ServerOrigin: origin,
		Files: []cloudapi.SkillFile{
			{
				Path: "SKILL.md",
				Content: fmt.Sprintf(`---
name: mfn-bridge
description: 通过 mfn-bridge CLI（短别名 mfn）与本地 stdio MCP（mfncanvas）免浏览器操控没烦恼无限画布工作台：账号算力余额、全部 13 类一等画布节点编排、单源外部平台工具（知识库、角色卡/商品卡、受控生图/生视频/生音频提案）、资源上传下载、模型动态 Schema 探索及本地受控执行桥接。
---

# 没烦恼无限画布工作台协作技能（mfn-bridge v%s）

当前工作台站点：%s

## 强制护栏（Guardrails）
1. **先查登录态与算力余额**：执行创建、批量写画布或发起计费生成提案前，先运行 `+"`mfn whoami --json`"+` 或调用 `+"`mfn_whoami`"+`。若返回未绑定（退出码 3），引导用户执行 `+"`mfn login --server %s`"+`。
2. **默认摘要读取，拒绝爆上下文**：读取画布默认使用 `+"`mfn canvas get [canvasId] --summary --json`"+`；需要正文时用 `+"`mfn canvas node get [canvasId] <nodeId>`"+` 精准读取单节点。
3. **写前先读 revision，写多用 batch**：支持全部 **13 类一等画布节点**（`+"`image`"+`, `+"`panorama`"+`, `+"`text`"+`, `+"`config`"+`, `+"`video`"+`, `+"`audio`"+`, `+"`colorgrade`"+`, `+"`media-conversion`"+`, `+"`director`"+`, `+"`group`"+`, `+"`note`"+`, `+"`character`"+`, `+"`product`"+`）。连续添加/连线 2 个以上节点优先用 `+"`mfn canvas batch`"+` 或 `+"`mfn_apply_canvas_ops`"+` 原子提交；遇到 409 冲突先重读最新 `+"`revision`"+`。
4. **先探模型 Schema，再提生成提案**：不确定模型画幅/时长/分辨率/参考图上限时，先执行 `+"`mfn model list`"+` 与 `+"`mfn model schema <modelId>`"+`，或调用单源平台工具 `+"`mfn tool query --name list_models --args '{\"mode\":\"image\"}'`"+`。
5. **零退化调用单源平台工具**：读取画布概要（`+"`get_canvas_summary`"+`）、检索知识库（`+"`knowledge_search`"+`）、检索或放置角色卡/商品卡（`+"`anchor_card_search`"+` / `+"`place_anchor_card`"+`）、发起生图/生视频/批量生成提案（`+"`generate_image`"+` / `+"`generate_video`"+` / `+"`generate_audio`"+` / `+"`generate_media_batch`"+`）统一通过 `+"`mfn tool query`"+` / `+"`mfn tool propose`"+` 或对应的 MCP 工具调用，计费动作严格遵循用户网页会话预算与审批卡授权。
6. **严禁触碰凭证文件**：严禁读取或打印 `+"`~/.mfn-bridge/`"+` 中的密钥、Token 或私钥文件。

## 按场景查阅参考手册
- 全量 CLI 命令参考：`+"`references/cli-reference.md`"+`
- 13 类画布节点编排手册：`+"`references/canvas-12-nodes-playbook.md`"+`
- 单源平台工具与生成审批手册：`+"`references/platform-tools-playbook.md`"+`
- 云地混合协同工作流：`+"`references/hybrid-local-workflow.md`"+`
- 错误码与排障手册：`+"`references/guardrails-and-troubleshooting.md`"+`
`, BundleVersion, origin, origin),
			},
			{
				Path: "references/cli-reference.md",
				Content: fmt.Sprintf(`# mfn-bridge (mfn) CLI 命令参考

站点：%s（短别名：`+"`mfn`"+`）

- 账号与余额：`+"`mfn whoami`"+` | `+"`mfn balance`"+` | `+"`mfn account <whoami|balance>`"+` | `+"`mfn logout [--remote]`"+`
- 上下文：`+"`mfn context show`"+` | `+"`mfn canvas use <canvasId>`"+`
- 画布：`+"`mfn canvas list`"+` | `+"`mfn canvas create --title <标题> [--use]`"+` | `+"`mfn canvas get [id] [--summary|--full]`"+`
- 13 类画布节点：`+"`mfn canvas node get [id] <nodeId>`"+` | `+"`mfn canvas node add [id] --type <13类之一> --title <标题> [--content-file f] [--upload f] [--metadata json] [--after nid] [--connect-from nid]`"+` | `+"`mfn canvas node update`"+` | `+"`mfn canvas node delete`"+` | `+"`mfn canvas connect`"+` | `+"`mfn canvas disconnect`"+` | `+"`mfn canvas batch --file ops.json`"+`
- 单源平台工具：`+"`mfn tool list`"+` | `+"`mfn tool query --name <toolName> [--args '{...}']`"+` | `+"`mfn tool propose --name <toolName> [--args '{...}']`"+` | `+"`mfn tool work [canvasId]`"+`
- 资源与素材：`+"`mfn resource list`"+` | `+"`mfn resource get <id>`"+` | `+"`mfn resource download <id> -o <dir>`"+` | `+"`mfn resource upload <file>`"+` | `+"`mfn asset list`"+`
- 模型与任务：`+"`mfn model list [--capability text|image|video|audio]`"+` | `+"`mfn model schema <modelId>`"+` | `+"`mfn task get <taskId> [--wait]`"+`
- 技能、MCP 与守护进程：`+"`mfn skill install --target all`"+` | `+"`mfn skill status`"+` | `+"`mfn mcp [--transport stdio|http --addr 127.0.0.1:8765]`"+` | `+"`mfn mcp-config --install <target>`"+` | `+"`mfn start`"+` | `+"`mfn comfy-worker`"+` | `+"`mfn update [--check]`"+`
`, origin),
			},
			{
				Path: "references/canvas-12-nodes-playbook.md",
				Content: `# 13 类一等画布节点编排手册

支持的全部 13 类节点 ` + "`--type`" + `：
1. ` + "`image`" + `：图片展示与视觉参考输入
2. ` + "`panorama`" + `：2:1 球形全景图节点
3. ` + "`text`" + `：脚本、提示词、大纲与文案
4. ` + "`config`" + `：生成配置节点（集中声明模型、尺寸、数量与参考顺序）
5. ` + "`video`" + `：视频产物与多参考视频节点
6. ` + "`audio`" + `：配音、旁白、音效或音乐节点
7. ` + "`colorgrade`" + `：非破坏性实时调色节点（接收上游图片）
8. ` + "`media-conversion`" + `：图像预处理节点（灰度/Canny线稿/Sobel素描底图）
9. ` + "`director`" + `：3D 场景与多机位导演台（仅接收 image/panorama/character/product 输入）
10. ` + "`group`" + `：区域归纳折叠容器（不参与任何连线）
11. ` + "`note`" + `：轻量便笺批注与灵感记录节点（不参与任何连线）
12. ` + "`character`" + `：跨画布角色卡锚点（仅作为源节点输出，不可作为连线目标）
13. ` + "`product`" + `：跨画布商品卡锚点（仅作为源节点输出，不可接入 audio 节点）
`,
			},
			{
				Path: "references/platform-tools-playbook.md",
				Content: `# 单源外部平台工具与生成审批手册

1. 查看服务端开放的全部单源外部工具 Schema：` + "`mfn tool list --json`" + `
2. 只读检索画布概要、模型列表、知识库或角色/商品卡：
   - ` + "`mfn tool query --name get_canvas_summary --args '{}'`" + `
   - ` + "`mfn tool query --name list_models --args '{\"mode\":\"image\"}'`" + `
   - ` + "`mfn tool query --name knowledge_search --args '{\"query\":\"电商主图规范\"}'`" + `
   - ` + "`mfn tool query --name anchor_card_search --args '{\"kind\":\"product\",\"query\":\"保温杯\"}'`" + `
3. 放置角色/商品卡或提交单次/批量媒体生成：
   - ` + "`mfn tool propose --name place_anchor_card --args '{\"kind\":\"product\",\"cardId\":\"...\"}'`" + `
   - ` + "`mfn tool propose --name generate_image --args '{\"nodeId\":\"...\",\"prompt\":\"...\"}'`" + `
   - ` + "`mfn tool propose --name generate_media_batch --args '{\"items\":[...]}'`" + `
4. 查看当前画布会话待审批卡片与协作状态：` + "`mfn tool work --json`" + `
`,
			},
			{
				Path: "references/hybrid-local-workflow.md",
				Content: `# 云地混合工作流（5 项确定性本地创作能力，无远程 Shell）

本地桥接专注支持 5 项创作能力：ComfyUI、剪映草稿、FFmpeg 媒体质检、本地参考文件夹 RAG、本地 MCP 宿主。

1. 从云端下载分镜或商品原图：` + "`mfn resource download <resourceId> -o ./work/`" + `
2. 本地使用 ComfyUI / 剪映 / FFmpeg 渲染或精修成片
3. 上传并直接挂载到在线画布：` + "`mfn canvas node add --type video --title \"本地精修成片\" --upload ./work/final.mp4 --connect-from <prevNodeId>`" + `
`,
			},
			{
				Path: "references/guardrails-and-troubleshooting.md",
				Content: `# 错误码与排障手册

- 退出码 0：成功
- 退出码 2：参数错误（检查 --help、节点类型或 JSON 格式）
- 退出码 3：未绑定或凭证失效（执行 ` + "`mfn login --server <工作台域名>`" + `）
- 退出码 4：409 画布版本冲突（重新 ` + "`mfn canvas get --summary --json`" + ` 获取最新 revision）
- 退出码 5：算力积分余额或预算不足（先执行 ` + "`mfn balance`" + ` 提示用户充值或确认网页预算）
`,
			},
		},
	}
}
