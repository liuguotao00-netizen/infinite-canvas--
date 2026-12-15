import { defineAppTool } from "@qwenwork/app-sdk/main"
import { emptyInput, objectInput, toolResult } from "./schemas.js"
import { invokeCanvasTool } from "./invoke.js"

export const CANVAS_TOOL_CATALOG = [
  { name: "get_canvas_summary", description: "读取当前画布摘要、节点、连线和任务状态。", hasInput: false, kind: "read" },
  { name: "get_selected_nodes", description: "读取用户当前选中的真实画布节点。", hasInput: false, kind: "read" },
  { name: "query_canvas_nodes", description: "按 ID、关键词或类型只读查询画布节点。", hasInput: true, kind: "read" },
  { name: "get_node", description: "按真实节点 ID 读取节点。", hasInput: true, kind: "read" },
  { name: "get_upstream_nodes", description: "读取指定节点的所有直接上游节点。", hasInput: true, kind: "read" },
  { name: "get_downstream_nodes", description: "读取指定节点的所有直接下游节点。", hasInput: true, kind: "read" },
  { name: "get_connected_nodes", description: "读取指定节点直接连接的上下游节点。", hasInput: true, kind: "read" },
  { name: "get_generation_config", description: "读取全局模型和画布 Agent 独立保存的生成配置。", hasInput: false, kind: "read" },
  { name: "get_generation_task", description: "读取指定媒体节点的真实生成任务状态。", hasInput: true, kind: "read" },
  { name: "get_media_task_status", description: "读取图片、视频或音频节点的生成状态。", hasInput: true, kind: "read" },
  { name: "set_agent_state", description: "保存当前创作阶段、已确认方案和正式参考。", hasInput: true, kind: "write" },
  { name: "create_primary_script_node", description: "仅用于新创作流程首次创建正式主剧本或总制作稿。", hasInput: true, kind: "write" },
  { name: "create_text_node", description: "创建镜头、角色、产品、场景、声音说明和其他普通文本节点。", hasInput: true, kind: "write" },
  { name: "update_text_node", description: "更新现有文本节点的标题或正文。", hasInput: true, kind: "write" },
  { name: "update_node", description: "只更新现有节点标题。", hasInput: true, kind: "write" },
  { name: "delete_node", description: "使用画布现有删除链路删除节点及关联连线。", hasInput: true, kind: "write" },
  { name: "create_connection", description: "在两个真实节点之间创建来源连线。", hasInput: true, kind: "write" },
  { name: "delete_connection", description: "删除指定真实连线。", hasInput: true, kind: "write" },
  { name: "create_group", description: "把两个或更多节点放进本项目 group 节点。", hasInput: true, kind: "write" },
  { name: "arrange_nodes", description: "整理指定节点；不传 nodeIds 时整理当前画布顶层节点。", hasInput: true, kind: "write" },
  { name: "generate_image", description: "创建图片节点；独立生成只需 prompt，sourceNodeIds 可省略或传 []。", hasInput: true, kind: "generate" },
  { name: "edit_image", description: "创建图片编辑节点；必须提供至少一个真实图片来源节点。", hasInput: true, kind: "generate" },
  { name: "generate_video", description: "创建视频节点并按自动生成设置决定是否提交视频任务。", hasInput: true, kind: "generate" },
  { name: "generate_audio", description: "创建音频节点并按自动生成设置决定是否提交音频任务。", hasInput: true, kind: "generate" },
  { name: "analyze_video", description: "分析真实视频节点的画面。", hasInput: true, kind: "generate" },
] as const

export type CanvasToolKind = (typeof CANVAS_TOOL_CATALOG)[number]["kind"]

export const canvasTools = CANVAS_TOOL_CATALOG.map(item => defineAppTool({
  name: item.name,
  description: item.description,
  input: item.hasInput ? objectInput : emptyInput,
  output: toolResult,
  visibility: ["app"],
  async handler(input, context) {
    return invokeCanvasTool(item.name, item.hasInput ? input : {}, item.kind, context)
  },
}))
