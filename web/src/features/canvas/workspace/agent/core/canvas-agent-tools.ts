import { nanoid } from "nanoid";

import type { CanvasAgentPhase } from "@/shared/types/canvas";
import { CANVAS_AGENT_ACTION_NAMES, type CanvasAgentAction, type CanvasAgentActionName, type CanvasAgentToolDefinition } from "@/shared/types/canvas-agent";
import { canvasAgentToolPresentation } from "@/shared/lib/agent-tool-meta";
import { CANVAS_AGENT_GENERATED_TOOL_SCHEMAS } from "../canvas-agent-tool-schemas.generated";
export type { CanvasAgentAction, CanvasAgentToolResult } from "@/shared/types/canvas-agent";

const GENERATED_TOOL_SCHEMAS = CANVAS_AGENT_GENERATED_TOOL_SCHEMAS as unknown as CanvasAgentToolDefinition[];
const PHASES: CanvasAgentPhase[] = ["intake", "concept", "script", "breakdown", "references", "storyboard", "video", "audio", "review", "complete"];
const NODE_TYPES = ["image", "panorama", "text", "config", "video", "audio", "director", "group"];
const ACTION_NAME_SET = new Set<string>(CANVAS_AGENT_ACTION_NAMES);

function toolSchema(name: CanvasAgentActionName | string): CanvasAgentToolDefinition {
    const schema = GENERATED_TOOL_SCHEMAS.find((item) => item.function.name === name);
    if (!schema) throw new Error(`缺少工具规范：${name}`);
    return schema;
}

const CODEX_EXCLUDED_TOOLS = new Set(["skill_search", "read_skill_file", "analyze_video", "memory_update", "memory_search", "agent_profile_read"]);
export const CANVAS_AGENT_SKILL_FILE_TOOL = toolSchema("read_skill_file");
export const CANVAS_AGENT_TOOLS: CanvasAgentToolDefinition[] = GENERATED_TOOL_SCHEMAS.filter((tool) => !CODEX_EXCLUDED_TOOLS.has(tool.function.name));

export function normalizeCanvasAgentAction(name: unknown, args: unknown, id = nanoid()): CanvasAgentAction {
    if (typeof name !== "string" || !ACTION_NAME_SET.has(name)) throw new Error("模型返回了不允许的工具");
    if (isRecord(args) && ((name === "present_choices" && Array.isArray(args.fields)) || (name === "set_agent_state" && Array.isArray(args.steps)))) {
        if (name === "present_choices") {
            const fields = args.fields;
            if (!Array.isArray(fields) || !fields.length || fields.length > 16) throw new Error("present_choices.fields 需要 1 到 16 个字段");
            if (typeof args.workVersion !== "number" || !Number.isSafeInteger(args.workVersion) || args.workVersion < 0) throw new Error("present_choices.workVersion 必须是非负整数");
            return { id, name, arguments: { fields, workVersion: args.workVersion } };
        }
        return { id, name, arguments: { phase: args.phase, steps: args.steps, workVersion: args.workVersion } };
    }
    if (name === "present_choices") throw new Error("present_choices 必须提供 fields 和 workVersion");
    if (args !== undefined && !isRecord(args)) throw new Error(name + " 的 arguments 必须是对象");
    const input = isRecord(args) ? args : {};
    const definition = canvasAgentToolDefinition(name);
    const { properties, required = [] } = definition.function.parameters;
    const unknownKeys = Object.keys(input).filter((key) => !Object.prototype.hasOwnProperty.call(properties, key));
    if (unknownKeys.length) throw new Error(name + " 不支持参数：" + unknownKeys.join("、"));
    const missingKeys = required.filter((key) => input[key] === undefined);
    if (missingKeys.length) throw new Error(name + " 的 arguments 缺少必填参数：" + missingKeys.join("、"));
    const actionName = name as CanvasAgentActionName;
    let normalized: Record<string, unknown> = {};

    switch (actionName) {
        case "get_canvas_summary":
        case "get_selected_nodes":
        case "get_generation_config":
            break;
        case "list_models": {
            const mode = requiredString(input.mode, "mode");
            if (!["image", "video", "audio"].includes(mode)) throw new Error("mode 必须是 image/video/audio");
            normalized = {
                mode,
                ...(optionalString(input.query) ? { query: optionalString(input.query) } : {}),
                ...(optionalString(input.videoOperation) ? { videoOperation: optionalString(input.videoOperation) } : {}),
                ...(input.referenceNodeIds !== undefined ? { referenceNodeIds: stringArray(input.referenceNodeIds) } : {}),
            };
            break;
        }
        case "preflight_media": {
            const mode = requiredString(input.mode, "mode");
            if (!["image", "video", "audio"].includes(mode)) throw new Error("mode 必须是 image/video/audio");
            const selection = normalizedModelSelection(input);
            const sourceNodeIds = optionalStringArray(input.sourceNodeIds, "sourceNodeIds");
            const count = boundedInteger(input.count, 1, 15);
            const seconds = boundedInteger(input.seconds, -1, 30);
            if (input.generateAudio !== undefined && typeof input.generateAudio !== "boolean") throw new Error("generateAudio 必须是布尔值");
            normalized = {
                mode,
                ...selection,
                ...(optionalString(input.prompt) ? { prompt: optionalString(input.prompt) } : {}),
                ...(optionalString(input.title) ? { title: optionalString(input.title) } : {}),
                ...(sourceNodeIds ? { sourceNodeIds } : {}),
                ...(optionalString(input.size) ? { size: optionalString(input.size) } : {}),
                ...(count !== undefined ? { count } : {}),
                ...(seconds !== undefined ? { seconds } : {}),
                ...(typeof input.generateAudio === "boolean" ? { generateAudio: input.generateAudio } : {}),
                ...(optionalString(input.voice) ? { voice: optionalString(input.voice) } : {}),
                ...(optionalString(input.instructions) ? { instructions: optionalString(input.instructions) } : {}),
            };
            break;
        }
        case "query_canvas_nodes": {
            const nodeType = optionalString(input.type);
            if (nodeType && !NODE_TYPES.includes(nodeType)) throw new Error("无效的节点类型");
            normalized = {
                ...(optionalString(input.nodeId) ? { nodeId: optionalString(input.nodeId) } : {}),
                ...(optionalString(input.keyword) ? { keyword: optionalString(input.keyword) } : {}),
                ...(nodeType ? { type: nodeType } : {}),
                page: boundedInteger(input.page, 1, Number.MAX_SAFE_INTEGER) || 1,
                pageSize: boundedInteger(input.pageSize, 1, 50) || 20,
            };
            break;
        }
        case "get_node":
        case "get_upstream_nodes":
        case "get_downstream_nodes":
        case "get_connected_nodes":
        case "get_generation_task":
        case "get_media_task_status":
        case "delete_node":
            normalized = { nodeId: requiredString(input.nodeId, "nodeId") };
            break;
        case "skill_search": {
            const limit = boundedInteger(input.limit, 1, 20);
            normalized = {
                ...(optionalString(input.query) ? { query: optionalString(input.query) } : {}),
                ...(limit !== undefined ? { limit } : {}),
            };
            break;
        }
        case "read_skill_file":
            normalized = {
                skillId: requiredString(input.skillId, "skillId"),
                ...(optionalString(input.path) ? { path: optionalString(input.path) } : {}),
            };
            break;
        case "analyze_video": {
            const { startMs, endMs, detailed } = input;
            if (detailed !== undefined && typeof detailed !== "boolean") throw new Error("detailed 必须是布尔值");
            if ((startMs !== undefined || endMs !== undefined) && (
                typeof startMs !== "number" || typeof endMs !== "number" ||
                !Number.isSafeInteger(startMs) || !Number.isSafeInteger(endMs) || startMs < 0 || endMs <= startMs
            )) {
                throw new Error("请提供有效的视频起止时间");
            }
            normalized = {
                nodeId: requiredString(input.nodeId, "nodeId"),
                question: requiredString(input.question, "question"),
                ...(detailed === true ? { detailed } : {}),
                ...(startMs !== undefined ? { startMs, endMs } : {}),
            };
            break;
        }
        case "delete_connection":
            normalized = { connectionId: requiredString(input.connectionId, "connectionId") };
            break;
        case "create_connection":
            normalized = {
                fromNodeId: requiredString(input.fromNodeId, "fromNodeId"),
                toNodeId: requiredString(input.toNodeId, "toNodeId"),
            };
            break;
        case "create_primary_script_node":
            normalized = {
                title: requiredString(input.title, "title"),
                content: requiredString(input.content, "content"),
                sourceNodeIds: stringArray(input.sourceNodeIds),
                projectTitle: requiredString(input.projectTitle, "projectTitle"),
            };
            break;
        case "create_text_node":
            normalized = {
                title: requiredString(input.title, "title"),
                content: requiredString(input.content, "content"),
                sourceNodeIds: stringArray(input.sourceNodeIds),
            };
            break;
        case "update_text_node":
            normalized = {
                nodeId: requiredString(input.nodeId, "nodeId"),
                ...(optionalString(input.title) ? { title: optionalString(input.title) } : {}),
                ...(optionalString(input.content) ? { content: optionalString(input.content) } : {}),
            };
            if (!normalized.title && !normalized.content) throw new Error("update_text_node 缺少 title 或 content");
            break;
        case "update_node":
            normalized = { nodeId: requiredString(input.nodeId, "nodeId"), title: requiredString(input.title, "title") };
            break;
        case "set_agent_state": {
            const phase = requiredString(input.phase, "phase") as CanvasAgentPhase;
            if (!PHASES.includes(phase)) throw new Error("无效的 Agent 创作阶段");
            const targetDurationSeconds = positiveNumber(input.targetDurationSeconds);
            const workVersion = typeof input.workVersion === "number" && Number.isSafeInteger(input.workVersion) && input.workVersion >= 0 ? input.workVersion : undefined;
            normalized = {
                phase,
                ...(optionalString(input.brief) ? { brief: optionalString(input.brief) } : {}),
                ...(targetDurationSeconds !== undefined ? { targetDurationSeconds } : {}),
                ...(optionalString(input.approvedPlan) ? { approvedPlan: optionalString(input.approvedPlan) } : {}),
                ...(input.approvedNodeIds !== undefined ? { approvedNodeIds: stringArray(input.approvedNodeIds) } : {}),
                ...(input.referenceNodeIds !== undefined ? { referenceNodeIds: stringArray(input.referenceNodeIds) } : {}),
                ...(workVersion !== undefined ? { workVersion } : {}),
            };
            break;
        }
        case "create_group": {
            const nodeIds = stringArray(input.nodeIds);
            if (nodeIds.length < 2) throw new Error("create_group 至少需要两个节点");
            normalized = { nodeIds, ...(optionalString(input.title) ? { title: optionalString(input.title) } : {}) };
            break;
        }
        case "arrange_nodes":
            normalized = { nodeIds: stringArray(input.nodeIds) };
            break;
        case "apply_canvas_batch": {
            const actions = Array.isArray(input.actions) ? input.actions : [];
            if (!actions.length || actions.length > 12) throw new Error("apply_canvas_batch 需要 1 到 12 个动作");
            normalized = {
                actions: actions.map((raw) => {
                    if (!isRecord(raw) || typeof raw.tool !== "string" || !isRecord(raw.arguments)) throw new Error("apply_canvas_batch 动作格式无效");
                    return {
                        tool: raw.tool,
                        arguments: raw.arguments,
                        ...(optionalString(raw.ref) ? { ref: optionalString(raw.ref) } : {}),
                    };
                }),
            };
            break;
        }
        case "generate_image":
        case "edit_image":
        case "generate_video":
        case "generate_audio": {
            // 所有媒体工具使用生成的属性定义校验和投影，禁止单独枚举字段导致 nodeId 等被吞掉。
            normalizedModelSelection(input);
            for (const [key,value] of Object.entries(input)) {
                const spec = properties[key] as {type:string;minimum?:number;maximum?:number;maxItems?:number};
                if (spec.type === "array") {
                    const ids = optionalStringArray(value,key);
                    if (!ids || ids.length > (spec.maxItems ?? Infinity)) throw new Error(`${key} 无效`);
                    normalized[key] = ids;
                } else if(spec.type === "integer") {
                    if (typeof value !== "number" || !Number.isSafeInteger(value) || value < (spec.minimum ?? -Infinity) || value > (spec.maximum ?? Infinity)) throw new Error(`${key} 超出允许范围`);
                    normalized[key] = value;
                } else if(spec.type === "boolean" && typeof value === "boolean") normalized[key]=value;
                else if(spec.type === "string") normalized[key]=requiredString(value,key);
                else throw new Error(`${key} 类型无效`);
            }
            if (actionName === "edit_image" && !(normalized.sourceNodeIds as string[])?.length) throw new Error("edit_image 缺少图片来源节点");
            break;
        }
    }

    return { id, name: actionName, arguments: normalized };
}

function normalizedModelSelection(input: Record<string, unknown>) {
    const logicalModelId = optionalString(input.logicalModelId);
    const channelId = optionalString(input.channelId);
    const modelKey = optionalString(input.modelKey);
    if (logicalModelId && (channelId || modelKey)) throw new Error("logicalModelId 与 channelId/modelKey 不能同时提供");
    if ((channelId && !modelKey) || (!channelId && modelKey)) throw new Error("channelId 与 modelKey 必须同时提供");
    return {
        ...(logicalModelId ? { logicalModelId } : {}),
        ...(channelId && modelKey ? { channelId, modelKey } : {}),
    };
}

function canvasAgentToolDefinition(name: string) {
    return toolSchema(name);
}

export function canvasAgentActionLabel(action: CanvasAgentAction) {
    return canvasAgentToolPresentation(action.name).runningLabel;
}

export function isCanvasAgentMediaAction(action: CanvasAgentAction) {
    return action.name === "generate_image" || action.name === "edit_image" || action.name === "generate_video" || action.name === "generate_audio";
}

import { boundedInteger, isRecord, optionalString, optionalStringArray, positiveNumber, requiredString, stringArray } from "./canvas-agent-action-values";

