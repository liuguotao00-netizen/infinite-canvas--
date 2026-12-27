import { canvasAgentToolPresentation } from "@/shared/lib/agent-tool-meta";
import { classifyCanvasAgentToolResult } from "@/features/canvas/lib/canvas-agent-tool-presentation";
import { projectCanvasAgentToolReceipt } from "@/features/canvas/lib/canvas-agent-tool-detail";
import { CANVAS_AGENT_TOOL_DEFERRED_CODES, CANVAS_AGENT_TOOL_OUTCOMES, type CanvasAgentToolDeferredCode, type CanvasAgentToolOutcome, type CanvasAgentToolPendingCode } from "@/shared/types/canvas-agent";
import { canvasAgentActionLabel, isCanvasAgentMediaAction, type CanvasAgentAction, type CanvasAgentToolResult } from "./canvas-agent-tools";
import { isRecord } from "./canvas-agent-action-values";
import type { CanvasAgentContext } from "./canvas-agent-context";
import type { CanvasAgentState, CanvasAgentToolEvent, CanvasAssistantMessageStatus, CanvasAssistantReference } from "@/shared/types/canvas";
import type { CanvasAgentContextUsage } from "@/shared/types/canvas";

type CanvasAgentRuntimeEvent = {
    status: CanvasAssistantMessageStatus;
    label: string;
    tool?: CanvasAgentToolEvent;
};

type CanvasAgentRuntimeConfig = {
    systemPrompt?: string;
    systemPrompts?: { text?: string };
    canvasId?: string;
};

export type RunCanvasAgentInput = {
    config: CanvasAgentRuntimeConfig;
    initialState: CanvasAgentState;
    userText: string;
    references: CanvasAssistantReference[];
    skillsSelected?: boolean;
    activeSkillContents?: Array<{ id: string; source: "system" | "user"; name: string; content: string; hasFiles?: boolean }>;
    enableVideoAnalysis?: boolean;
    getContext: (state: CanvasAgentState) => CanvasAgentContext;
    executeAction: (action: CanvasAgentAction, signal?: AbortSignal) => Promise<CanvasAgentToolResult>;
    onEvent?: (event: CanvasAgentRuntimeEvent) => void;
    onReasoning?: (delta: string) => void;
    onText?: (text: string) => void;
    onContextUsage?: (usage: CanvasAgentContextUsage) => void;
    onCheckpoint?: (checkpoint: { state: CanvasAgentState }) => void;
    signal?: AbortSignal;
};

export type RunCanvasAgentResult = {
    reply: string;
    suggestions?: string[];
    state: CanvasAgentState;
};

export function createCanvasAgentState(): CanvasAgentState {
    return {
        phase: "intake",
        approvedNodeIds: [],
        referenceNodeIds: [],
        pendingTaskIds: [],
        completedTaskIds: [],
    };
}

export function canvasAgentAllowsArrangement(userText: string) {
    return /整理|排列|排序|对齐|布局|排版|重新摆放/.test(userText) && !/(不要|别|无需|不用).{0,8}(整理|排列|排序|对齐|布局|排版|重新摆放)/.test(userText);
}

export function canvasAgentSystemPrompt(config: CanvasAgentRuntimeConfig, prompt: string) {
    const systemPrompts = config.systemPrompts as Record<string, string | undefined> | undefined;
    const configured = (systemPrompts?.text || config.systemPrompt || "").trim();
    return configured ? configured + "\n\n" + prompt : prompt;
}

export async function executeActions(
    actions: CanvasAgentAction[],
    initialState: CanvasAgentState,
    executeAction: (action: CanvasAgentAction) => Promise<CanvasAgentToolResult>,
    signal?: AbortSignal,
    onEvent?: (event: CanvasAgentRuntimeEvent) => void,
) {
    let state = initialState;
    const executeOne = async (action: CanvasAgentAction) => {
        throwIfAborted(signal);
        const presentation = canvasAgentToolPresentation(action.name);
        const emitToolEvent = (label: string, status: NonNullable<CanvasAgentToolEvent["status"]>, result?: CanvasAgentToolResult) => {
            if (action.name === "present_choices") return;
            const nodeId = result && typeof result.nodeId === "string" ? result.nodeId : undefined;
            const taskId = result && typeof result.taskId === "string" ? result.taskId : undefined;
            const diagnosticId = result && typeof result.diagnosticId === "string" ? result.diagnosticId : undefined;
            const rawCode = (result?.code || "").toLowerCase();
            const pendingCode = result?.pendingCode
                || (rawCode === "waiting_approval" ? "waiting_approval"
                    : rawCode === "waiting_input" ? "waiting_input"
                        : rawCode === "needs_review" || rawCode === "generation_uncertain" || rawCode === "task_unconfirmed" || rawCode === "result_unknown" ? "needs_review"
                            : rawCode === "interrupted" || rawCode === "tool_interrupted" ? "interrupted" : undefined);
            const deferredCode = result?.deferredCode
                || ((CANVAS_AGENT_TOOL_DEFERRED_CODES as readonly string[]).includes(rawCode) ? rawCode as CanvasAgentToolDeferredCode : undefined);
            const toolStatus: CanvasAgentToolEvent["status"] = deferredCode
                ? "deferred"
                : result?.pending || pendingCode
                    ? "pending"
                    : status === "running"
                        ? "running"
                        : result?.ok ? "completed" : "failed";
            const rawOutcome = result?.outcome;
            const outcome = toolStatus === "completed"
                ? (typeof rawOutcome === "string" && (CANVAS_AGENT_TOOL_OUTCOMES as readonly string[]).includes(rawOutcome)
                    ? rawOutcome as CanvasAgentToolOutcome
                    : result?.submitted === true && taskId ? "submitted" : "completed")
                : undefined;
            const waitingCallId = typeof result?.waitingCallId === "string" ? result.waitingCallId : undefined;
            const approvalId = typeof result?.approvalId === "string" ? result.approvalId : undefined;
            const groupId = typeof result?.groupId === "string" && result.groupId ? result.groupId : action.id;
            const attempt = typeof result?.attempt === "number" ? result.attempt : undefined;
            const maxAttempts = typeof result?.maxAttempts === "number" ? result.maxAttempts : undefined;
            const receipt = toolStatus === "completed" && result
                ? projectCanvasAgentToolReceipt(action.name, result, outcome)
                : undefined;
            onEvent?.({
                status: "running",
                label,
                tool: {
                    id: action.id,
                    groupId,
                    name: action.name,
                    status: toolStatus,
                    arguments: action.arguments,
                    ...(receipt ? { receipt } : {}),
                    summary: result?.message?.slice(0, 240) || (toolStatus === "failed" ? presentation.failureLabel : toolStatus === "running" ? presentation.runningLabel : undefined),
                    ...(outcome ? { outcome } : {}),
                    ...(pendingCode ? { pendingCode: pendingCode as CanvasAgentToolPendingCode } : {}),
                    ...(deferredCode ? { deferredCode, ...(deferredCode === "approval_deferred" || deferredCode === "superseded_by_node" ? { requiredAction: result?.requiredAction || "resend" as const } : {}) } : {}),
                    ...(result?.code ? { code: result.code } : {}),
                    ...(nodeId ? { nodeId } : {}),
                    ...(taskId ? { taskId } : {}),
                    ...(diagnosticId ? { diagnosticId } : {}),
                    ...(waitingCallId ? { waitingCallId } : {}),
                    ...(approvalId ? { approvalId } : {}),
                    ...(result?.errorClass ? { errorClass: result.errorClass } : {}),
                    ...(result?.errorClassLabel ? { errorClassLabel: result.errorClassLabel } : {}),
                    ...(result?.retryable !== undefined ? { retryable: result.retryable } : {}),
                    ...(result?.requiredAction ? { requiredAction: result.requiredAction } : {}),
                    ...(result?.correctionStatus ? { correctionStatus: result.correctionStatus } : {}),
                    ...(result?.field ? { field: result.field } : {}),
                    ...(result?.issue ? { issue: result.issue } : {}),
                    ...(result?.expected ? { expected: result.expected } : {}),
                    ...(result?.guidance ? { guidance: result.guidance } : {}),
                    ...(result?.exampleArguments ? { exampleArguments: result.exampleArguments } : {}),
                    ...(attempt !== undefined ? { attempt } : {}),
                    ...(maxAttempts !== undefined ? { maxAttempts } : {}),
                },
            });
        };
        emitToolEvent(canvasAgentActionLabel(action), "running");
        try {
            const result = classifyCanvasAgentToolResult(action.name, await executeAction(action));
            if (action.name === "set_agent_state" && result.ok) {
                const serverState = isRecord(result.state) ? result.state : undefined;
                state = applyAgentState(state, serverState ? { ...action.arguments, ...serverState } : action.arguments);
            } else state = applyTaskResult(state, result);
            const label = result.deferred || result.deferredCode || result.code === "approval_deferred"
                ? "调用未执行，可按原调用标识查询回执"
                : result.pending || result.pendingCode || result.code === "waiting_approval" || result.code === "waiting_input"
                    ? "等待用户确认、输入或结果核对"
                    : result.ok ? canvasAgentActionLabel(action) : presentation.failureLabel;
            emitToolEvent(label, result.ok ? "completed" : "failed", result);
            return { action, result };
        } catch (error) {
            const result = classifyCanvasAgentToolResult(action.name, {
                ok: false,
                code: "tool_execution_failed",
                errorClass: "unknown",
                requiredAction: "report_to_user",
                message: error instanceof Error ? error.message : "工具执行失败",
            } satisfies CanvasAgentToolResult);
            emitToolEvent(presentation.failureLabel, "failed", result);
            return { action, result };
        }
    };

    const items = actions.every((action) => action.name === "present_choices" || isCanvasAgentMediaAction(action))
        ? await Promise.all(actions.map(executeOne))
        : await actions.reduce<Promise<Array<{ action: CanvasAgentAction; result: CanvasAgentToolResult }>>>(
            async (pending, action) => [...(await pending), await executeOne(action)],
            Promise.resolve([]),
        );
    return { items, state };
}

function applyAgentState(state: CanvasAgentState, patch: Record<string, unknown>): CanvasAgentState {
    return {
        ...state,
        phase: typeof patch.phase === "string" ? (patch.phase as CanvasAgentState["phase"]) : state.phase,
        brief: typeof patch.brief === "string" ? patch.brief : state.brief,
        targetDurationSeconds: typeof patch.targetDurationSeconds === "number" ? patch.targetDurationSeconds : state.targetDurationSeconds,
        approvedPlan: typeof patch.approvedPlan === "string" ? patch.approvedPlan : state.approvedPlan,
        approvedNodeIds: Array.isArray(patch.approvedNodeIds) ? (patch.approvedNodeIds as string[]) : state.approvedNodeIds,
        referenceNodeIds: Array.isArray(patch.referenceNodeIds) ? (patch.referenceNodeIds as string[]) : state.referenceNodeIds,
    };
}

function applyTaskResult(state: CanvasAgentState, result: CanvasAgentToolResult): CanvasAgentState {
    const taskId = typeof result.taskId === "string" ? result.taskId : "";
    if (!taskId) return state;
    const completed = result.status === "success" || result.status === "completed";
    const terminal = completed || result.status === "error" || result.status === "failed";
    return {
        ...state,
        pendingTaskIds: terminal ? state.pendingTaskIds.filter((id) => id !== taskId) : [...new Set([...state.pendingTaskIds, taskId])],
        completedTaskIds: completed ? [...new Set([...state.completedTaskIds, taskId])] : state.completedTaskIds,
    };
}

function throwIfAborted(signal?: AbortSignal) {
    if (!signal?.aborted) return;
    const error = new Error("Agent 已停止");
    error.name = "AbortError";
    throw error;
}
