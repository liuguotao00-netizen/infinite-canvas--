import type { MutableRefObject } from "react";

import { resolveCanvasAgentTextSelection } from "@/features/canvas/lib/canvas-agent-config";
import { fetchSystemAgentSkillFile } from "@/shared/api/agent-skills";
import { downloadRemoteMedia, resolveMediaUrl } from "@/shared/media/file-storage";
import { useUserStore } from "@/shared/stores/use-user-store";
import { CanvasNodeType, type CanvasAgentConfig, type CanvasNodeData } from "@/shared/types/canvas";

import {
    createAgentWork,
    proposePlatformAction,
    queryPlatformAction,
    updateAgentWorkState,
    type CanvasAgentWork,
} from "../agent/core/canvas-agent-work";
import type { CanvasAgentAction, CanvasAgentToolResult } from "../agent/core/canvas-agent-tools";
import {
    buildAgentMediaSelection,
    syncCanvasBeforeAgentAction,
    type EffectiveAgentConfig,
} from "./use-assistant-session-state";

const PLATFORM_MUTATION_TOOLS = new Set([
    "generate_image",
    "edit_image",
    "generate_video",
    "generate_audio",
    "create_primary_script_node",
    "create_text_node",
    "update_text_node",
    "update_node",
    "delete_node",
    "create_connection",
    "delete_connection",
    "create_group",
    "arrange_nodes",
    "apply_canvas_batch",
]);

const PLATFORM_CANVAS_READ_TOOLS = new Set([
    "get_canvas_summary",
    "get_selected_nodes",
    "query_canvas_nodes",
    "get_node",
    "get_upstream_nodes",
    "get_downstream_nodes",
    "get_connected_nodes",
    "preflight_media",
    "get_generation_task",
    "get_media_task_status",
]);

/** 外部 Codex 通道严禁沿用本地 API 预算与三维度上限，统一清零由服务端权限配置裁决。 */
const CODEX_ZERO_BUDGET = {
    budget: 0,
    maxSteps: 0,
    maxGenerationTasks: 0,
    maxVideoSeconds: 0,
} as const;

type ExecuteCodexPlatformActionEnv = {
    canvasId: string;
    agentConfig: CanvasAgentConfig;
    effectiveConfig: EffectiveAgentConfig;
    selectedNodeIds: Set<string>;
};

type ExecuteCodexPlatformActionContext = {
    sessionId: string;
    assistantId: string;
    work: CanvasAgentWork;
    referenceNodeIds: string[];
    onWork?: (work: CanvasAgentWork) => void;
};

/**
 * Codex/外部 MCP 平台工具桥：
 * 画布写操作、媒体生成与只读查询先同步画布到服务端，再走统一授权与审计入口；
 * 外部预算及三维度上限显式清零，仅由服务端权限 API 确认的会话配置生效。
 */
export async function executeCodexPlatformAction(
    env: ExecuteCodexPlatformActionEnv,
    action: CanvasAgentAction,
    signal: AbortSignal,
    ctx: ExecuteCodexPlatformActionContext,
): Promise<CanvasAgentToolResult> {
    const { canvasId, agentConfig, effectiveConfig, selectedNodeIds } = env;
    if (action.name === "read_skill_file") {
        signal.throwIfAborted();
        const skillId = typeof action.arguments.skillId === "string" ? action.arguments.skillId : "";
        const filePath = typeof action.arguments.path === "string" ? action.arguments.path : "";
        try {
            const file = await fetchSystemAgentSkillFile(skillId, filePath);
            return { ok: true, skillId, path: file.path, content: file.content };
        } catch (error) {
            return { ok: false, code: "skill_file_not_found", message: error instanceof Error ? error.message : "Skill 文件读取失败" };
        }
    }
    if (action.name === "present_choices") {
        signal.throwIfAborted();
        const next = await createAgentWork({
            projectId: canvasId,
            conversationId: ctx.sessionId,
            version: typeof action.arguments.workVersion === "number" ? action.arguments.workVersion : ctx.work.version,
            fields: action.arguments.fields,
            runtime: "external",
            execution: ctx.assistantId,
            callId: action.id,
        }, signal);
        ctx.onWork?.(next);
        if (!next.waiting || !next.form) return { ok: false, code: "invalid_arguments", message: "等待表单状态异常，请重试" };
        return {
            ok: false,
            code: "waiting_input",
            pending: true,
            pendingCode: "waiting_input",
            requiredAction: "review",
            retryable: false,
            waitingCallId: next.waiting.id,
            formId: next.form.id,
            formVersion: next.form.version,
            workVersion: next.version,
            kind: "form",
            message: "等待用户回答，提交后自动继续原调用",
        };
    }
    if (action.name === "set_agent_state") {
        // 无 steps 的状态更新也走受工作版本控制的会话更新用例，校验节点归属并避免落入只读查询报错。
        const version = typeof action.arguments.workVersion === "number" ? action.arguments.workVersion : ctx.work.version;
        if (Array.isArray(action.arguments.steps)) {
            const next = await createAgentWork({
                projectId: canvasId,
                conversationId: ctx.sessionId,
                version,
                steps: action.arguments.steps,
            }, signal);
            ctx.onWork?.(next);
            return { ok: true, workVersion: next.version, ...(next.agentState ? { state: next.agentState } : {}), message: `交互版本 ${next.version} 已保存` };
        }
        const next = await updateAgentWorkState({
            projectId: canvasId,
            conversationId: ctx.sessionId,
            version,
            agentState: {
                phase: action.arguments.phase,
                ...(action.arguments.brief !== undefined ? { brief: action.arguments.brief } : {}),
                ...(action.arguments.targetDurationSeconds !== undefined ? { targetDurationSeconds: action.arguments.targetDurationSeconds } : {}),
                ...(action.arguments.approvedPlan !== undefined ? { approvedPlan: action.arguments.approvedPlan } : {}),
                ...(action.arguments.approvedNodeIds !== undefined ? { approvedNodeIds: action.arguments.approvedNodeIds } : {}),
                ...(action.arguments.referenceNodeIds !== undefined ? { referenceNodeIds: action.arguments.referenceNodeIds } : {}),
            },
        }, signal);
        ctx.onWork?.(next);
        return { ok: true, workVersion: next.version, ...(next.agentState ? { state: next.agentState } : {}), message: `会话状态已保存（版本 ${next.version}）` };
    }
    if (PLATFORM_MUTATION_TOOLS.has(action.name)) {
        await syncCanvasBeforeAgentAction(canvasId, true);
        signal.throwIfAborted();
        const card = await proposePlatformAction({
            projectId: canvasId,
            conversationId: ctx.sessionId,
            execution: ctx.assistantId,
            callId: action.id,
            name: action.name,
            args: action.arguments,
            // 外部预算与三维度上限只能来自服务端权限 API 确认的会话配置；清空本地 API 设置避免静默降级或隐式收紧。
            selection: { media: buildAgentMediaSelection(effectiveConfig, agentConfig) },
            ...CODEX_ZERO_BUDGET,
        }, signal);
        if (card.attempt.state === "completed") return { ok: true, message: "已执行，重新读取画布确认结果" };
        if (card.attempt.state === "closed") {
            const approvalState = String(card.approval.state || "");
            const deferredCode = approvalState === "rejected"
                ? "approval_rejected" as const
                : approvalState === "expired"
                    ? "approval_expired" as const
                    : approvalState === "invalidated"
                        ? "approval_invalidated" as const
                        : approvalState === "superseded_by_node"
                            ? "superseded_by_node" as const
                            : "approval_deferred" as const;
            const receiptUserTaskId = extractReceiptString(card.attempt.receipt, "userTaskId");
            if (deferredCode === "superseded_by_node" && !receiptUserTaskId) {
                return {
                    ok: false,
                    code: "needs_review",
                    pending: true,
                    pendingCode: "needs_review",
                    retryable: false,
                    requiredAction: "review",
                    approvalId: card.approval.approvalId,
                    message: "原审批已被同节点手动任务替换但缺少关联任务编号，请核对画布与任务状态",
                };
            }
            return {
                ok: false,
                code: deferredCode,
                deferred: true,
                deferredCode,
                retryable: false,
                requiredAction: deferredCode === "approval_deferred" || deferredCode === "superseded_by_node" ? "resend" : "review",
                approvalId: card.approval.approvalId,
                ...(receiptUserTaskId ? { userTaskId: receiptUserTaskId } : {}),
                message: "审批已关闭，本次操作未执行；可按原调用标识查询回执，不构成新的付费授权",
            };
        }
        return {
            ok: false,
            code: "waiting_approval",
            pending: true,
            pendingCode: "waiting_approval",
            retryable: false,
            requiredAction: "review",
            approvalId: card.approval.approvalId,
            message: "请等待用户在画布中确认本次操作；可按原调用标识查询处理结果，勿重复申请",
        };
    }
    if (PLATFORM_CANVAS_READ_TOOLS.has(action.name)) {
        await syncCanvasBeforeAgentAction(canvasId, true);
    }
    signal.throwIfAborted();
    const textSelection = resolveCanvasAgentTextSelection(agentConfig, effectiveConfig);
    return queryPlatformAction({
        projectId: canvasId,
        conversationId: ctx.sessionId,
        execution: ctx.assistantId,
        callId: action.id,
        name: action.name,
        args: action.arguments,
        selection: { ...textSelection, media: buildAgentMediaSelection(effectiveConfig, agentConfig) },
        selectedNodeIds: Array.from(selectedNodeIds),
        ...CODEX_ZERO_BUDGET,
    }, signal);
}

/** 读取当前画布视频节点供 Codex 本地视频分析，期间校验登录态未被切换。 */
export async function readCodexCanvasVideo(
    videoNodesRef: MutableRefObject<Map<string, CanvasNodeData>>,
    nodeId: string,
    signal: AbortSignal,
) {
    const node = videoNodesRef.current.get(nodeId);
    const metadata = node?.metadata;
    if (node?.type !== CanvasNodeType.Video || (!metadata?.content && !metadata?.storageKey)) {
        throw new Error("请选择当前画布上已有视频的节点");
    }
    const token = useUserStore.getState().user?.id ?? "";
    const source = await resolveMediaUrl(metadata.storageKey, metadata.content || "", metadata.mimeType || "video/mp4");
    signal.throwIfAborted();
    if (!source) throw new Error("找不到原视频");
    const video = await downloadRemoteMedia(source, { signal, direct: true }).catch((error) => {
        const url = new URL(source, location.href);
        if (
            signal.aborted
            || !(error instanceof TypeError)
            || !["http:", "https:"].includes(url.protocol)
            || url.origin === location.origin
        ) {
            throw error;
        }
        return url.href;
    });
    if ((useUserStore.getState().user?.id ?? "") !== token) throw new Error("登录状态已变化，请重新发起视频分析");
    return video;
}

function extractReceiptString(receipt: string | undefined, key: string): string {
    if (!receipt || !receipt.trim()) return "";
    try {
        const parsed = JSON.parse(receipt) as Record<string, unknown>;
        const value = parsed?.[key];
        return typeof value === "string" ? value.trim() : "";
    } catch {
        return "";
    }
}
