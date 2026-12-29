




import { apiDelete, apiGet, apiPost, type ApiParams } from "@/shared/api/client";
import { streamTaskTextEvents, type TaskTextStreamEvent } from "@/shared/api/generation-task/task-text-stream";
import { createLinkedAbortSignal } from "@/shared/lib/abort";

import { logicalModelIDForConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { generationTaskFailedStatus, generationTaskStoppedStatus, generationTaskTerminalStatus } from "@/shared/lib/generation-task-status";
import { pollTaskUntilTerminal } from "@/shared/lib/task-polling";

/** 选模只进 input.config：系统渠道 channelId + model，本地直连凭证 + model。 */

import type { CreateTaskBody, CreateTaskResult, GenerationTask } from "@/shared/api/generation-task/generation-task-types";
import { mediaFromGenerationTask } from "@/shared/api/generation-task/generation-task-media";
import { withTaskProvider } from "@/shared/api/generation-task/generation-task-input";
import { resolveGenerationOperationKeys } from "@/shared/lib/generation-operation-keys";
import { assertAccountOperationsAccepted } from "@/shared/lib/user-scope";

export type { CreateTaskBody, GenerationTask, CreateTaskResult } from "@/shared/api/generation-task/generation-task-types";
export { stringifyGenerationResultJson, generationMediaItem, sliceGenerationResultJson, mediaFromGenerationTask } from "@/shared/api/generation-task/generation-task-media";
export { withTaskProvider, backendProviderConfig, backendGenerationTaskInput } from "@/shared/api/generation-task/generation-task-input";

export async function createGenerationTask(body: CreateTaskBody, signal?: AbortSignal) {
    assertAccountOperationsAccepted();
    const keys = await resolveGenerationOperationKeys({ clientTaskId: body.clientTaskId, idempotencyKey: body.idempotencyKey });
    return apiPost<CreateTaskResult>("/api/v1/tasks", { ...body, clientTaskId: keys.clientTaskId, idempotencyKey: keys.idempotencyKey }, signal);
}

export async function getGenerationTask(id: string, signal?: AbortSignal) {
    return apiGet<CreateTaskResult>(`/api/v1/tasks/${encodeURIComponent(id)}`, undefined, signal);
}

type ListGenerationTasksParams = {
    types?: Array<CreateTaskBody["type"] | string>;
    sources?: string[];
    /** 服务端状态过滤（与 activeOnly 取交集；由后端统一校验状态值）。 */
    statuses?: string[];
    /** 仅返回进行中任务，由服务端按活动状态集合过滤（前端不再客户端截断过滤）。 */
    activeOnly?: boolean;
    limit?: number;
    /** 服务端项目过滤参数（按画布项目归属筛选任务，前端不再截断式过滤）。 */
    projectId?: string;
};

/** 列出当前用户统一任务；可选 type/source 过滤，透传 AbortSignal 供轮询/切页取消。 */
export async function listGenerationTasks(params: ListGenerationTasksParams = {}, signal?: AbortSignal) {
    const query: ApiParams = {
        type: params.types,
        source: params.sources,
        status: params.statuses,
        activeOnly: params.activeOnly,
        limit: params.limit,
        projectId: params.projectId,
    };
    return apiGet<GenerationTask[]>("/api/v1/tasks", query, signal);
}

/** 按 ID 批量读取统一任务公开响应。 */
export async function batchGenerationTasks(ids: string[]) {
    const taskIds = Array.from(new Set(ids.map((id) => id.trim()).filter(Boolean)));
    if (!taskIds.length) return [] as GenerationTask[];
    return apiPost<GenerationTask[]>("/api/v1/tasks/status", { ids: taskIds });
}

/** 把保存失败且仍有地址检查点的任务重新排队下载。 */
export async function recoverGenerationTaskMedia(id: string) {
    const result = await apiPost<CreateTaskResult>(`/api/v1/tasks/${encodeURIComponent(id)}/recover-media`, {});
    return result.task;
}

/** 取消排队中或运行中的当前用户统一生成任务（后端幂等处理终态任务）。 */
export async function cancelGenerationTask(id: string) {
    const taskId = id.trim();
    if (!taskId) throw new Error("任务 ID 不能为空");
    const result = await apiPost<CreateTaskResult>(`/api/v1/tasks/${encodeURIComponent(taskId)}/cancel`, {});
    return result.task;
}

/** 删除当前用户统一任务记录。 */
export async function deleteGenerationTask(id: string) {
    const taskId = id.trim();
    if (!taskId) return;
    return apiDelete<{ deleted?: boolean }>(`/api/v1/tasks/${encodeURIComponent(taskId)}`);
}

/** 支持 AbortSignal 的单任务读取（轮询用）；统一走 apiGet 解析顶层 reason 信封。 */
export async function fetchGenerationTask(id: string, signal?: AbortSignal) {
    const payload = await apiGet<CreateTaskResult>(`/api/v1/tasks/${encodeURIComponent(id)}`, undefined, signal);
    if (!payload?.task) throw new Error("读取任务失败");
    return payload;
}

type WaitGenerationTaskOptions = {
    signal?: AbortSignal;
    /** 累计正文。每次 SSE 增量后传入当前全文。 */
    onTextDelta?: (text: string) => void;
    /** 累计思考内容。每次 SSE 增量后传入当前全文。 */
    onReasoningDelta?: (reasoning: string) => void;
    /** 每次任务轮询拿到最新任务摘要时回调。 */
    onProgress?: (task: GenerationTask) => void;
};

type PollGenerationTaskOptions = {
    signal?: AbortSignal;
    attempts?: number;
    intervalMs?: number;
    /** 每次轮询拿到最新任务摘要时回调给调用方。 */
    onProgress?: (task: GenerationTask) => void;
};

async function waitGenerationTask(created: CreateTaskResult, options?: WaitGenerationTaskOptions) {
    const initial = String(created.task?.status || "");
    if (generationTaskTerminalStatus(initial)) return created;
    const taskId = String(created.task?.id || "");
    if (!taskId) return created;
    const taskType = String(created.type || created.task?.type || "");
    if (taskType === "canvas_text") {
        return waitCanvasTextTaskWithEvents(taskId, created, options?.signal, options?.onTextDelta, options?.onReasoningDelta, options?.onProgress);
    }
    return pollGenerationTask(taskId, created, { signal: options?.signal, attempts: 120, onProgress: options?.onProgress });
}

/** 轮询生成任务：循环/退避/超时/取消统一委托 shared/lib/task-polling 的单轨实现。 */
export async function pollGenerationTask(
    taskId: string,
    _created?: CreateTaskResult,
    optionsOrSignal?: AbortSignal | PollGenerationTaskOptions,
    attempts = 120,
) {
    const options: PollGenerationTaskOptions =
        optionsOrSignal instanceof AbortSignal ? { signal: optionsOrSignal, attempts } : { attempts, ...optionsOrSignal };
    return pollTaskUntilTerminal<CreateTaskResult>({
        taskId,
        fetchTask: (id, pollSignal) => getGenerationTask(id, pollSignal),
        status: (result) => String(result.task?.status || ""),
        onPoll: (result) => {
            if (result.task) options.onProgress?.(result.task);
        },
        signal: options.signal,
        attempts: options.attempts ?? attempts,
        intervalMs: options.intervalMs ?? 2000,
    });
}

class GenerationTaskError extends Error {
    status?: number;
    code?: string;
    retryable?: boolean;

    constructor(message: string, options?: { status?: number; code?: string; retryable?: boolean }) {
        super(message);
        this.name = "GenerationTaskError";
        this.status = options?.status;
        this.code = options?.code;
        this.retryable = options?.retryable;
    }
}

type CanvasTextTaskRequest = {
    config: AiConfig;
    model?: string;
    prompt: string;
    /** 协议无关的结构化消息，支持多模态 parts、工具调用与 responseItems。 */
    messages: unknown[];
    systemPrompt?: string;
    tools?: unknown[];
    toolChoice?: unknown;
    responseFormat?: Record<string, unknown>;
    promptCacheKey?: string;
    operation?: string;
    agentTurn?: { turnId: string; maxCredits?: number };
    thinkingLevel?: string;
    source?: string;
    sourceId?: string;
    nodeId?: string;
    clientTaskId?: string;
    idempotencyKey?: string;
    signal?: AbortSignal;
    /** 任务创建后立即回调，用于取消、进度追踪和防止旧任务回写。 */
    onTaskCreated?: (taskId: string) => void;
    /** 累计正文。每次文本增量后传入当前全文。 */
    onTextDelta?: (text: string) => void;
    /** 累计思考内容。每次思考增量后传入当前全文。 */
    onReasoningDelta?: (reasoning: string) => void;
    /** 轮询任务进展回调。 */
    onProgress?: (task: GenerationTask) => void;
};

/** 文本生成：统一异步任务 + SSE text-events，后端决定协议与流式。 */
export async function runCanvasTextTask(input: CanvasTextTaskRequest) {
    input.signal?.throwIfAborted();
    const model = (input.model || input.config.textModel || input.config.model).trim();
    const resolved = { ...input.config, model };
    const generation: Record<string, unknown> = {};
    if (input.systemPrompt?.trim()) generation.systemPrompt = input.systemPrompt.trim();
    const logicalModelId = logicalModelIDForConfig(resolved, model);
    const created = await createGenerationTask({
        type: "canvas_text",
        operation: input.operation || "text",
        prompt: input.prompt,
        ...(logicalModelId ? { logicalModelId } : {}),
        ...(input.source ? { source: input.source } : {}),
        ...(input.sourceId ? { sourceId: input.sourceId } : {}),
        ...(input.nodeId ? { nodeId: input.nodeId } : {}),
        ...(input.clientTaskId ? { clientTaskId: input.clientTaskId } : {}),
        ...(input.idempotencyKey ? { idempotencyKey: input.idempotencyKey } : {}),
        input: {
            mode: "text",
            prompt: input.prompt,
            messages: input.messages,
            ...(input.systemPrompt?.trim() ? { systemPrompt: input.systemPrompt.trim() } : {}),
            ...(input.tools?.length ? { tools: input.tools } : {}),
            ...(input.toolChoice !== undefined ? { toolChoice: input.toolChoice } : {}),
            ...(input.responseFormat ? { responseFormat: input.responseFormat } : {}),
            ...(input.promptCacheKey ? { promptCacheKey: input.promptCacheKey } : {}),
            ...(input.agentTurn ? { agentTurn: input.agentTurn } : {}),
            textOptions: {
                ...(input.thinkingLevel ? { thinkingLevel: input.thinkingLevel } : {}),
            },
            config: withTaskProvider(resolved, model, generation),
        },
    });
    if (created.task?.id) input.onTaskCreated?.(created.task.id);
    input.signal?.throwIfAborted();
    const finished = await waitGenerationTask(created, {
        signal: input.signal,
        onTextDelta: input.onTextDelta,
        onReasoningDelta: input.onReasoningDelta,
        onProgress: input.onProgress,
    });
    const status = String(finished.task?.status || "");
    if (generationTaskFailedStatus(status)) {
        throw new GenerationTaskError(finished.task?.error || "文本生成失败", {
            status: 502,
            code: finished.task?.taskFacts?.code,
            retryable: finished.task?.taskFacts?.canRetry,
        });
    }
    if (generationTaskStoppedStatus(status)) {
        throw new GenerationTaskError(finished.task?.error || "文本生成已停止", { status: 499, code: "stopped" });
    }
    return finished.task;
}

function canvasTextResultParts(task: GenerationTask | undefined) {
    let result: Record<string, unknown> = {};
    if (task?.resultJson?.trim()) {
        try {
            const parsed = JSON.parse(task.resultJson);
            if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) result = parsed as Record<string, unknown>;
        } catch {
            result = {};
        }
    }
    const text = typeof result.text === "string" && result.text ? result.text : task ? mediaFromGenerationTask(task).text : "";
    const reasoning = typeof result.reasoning === "string" ? result.reasoning : "";
    return { text, reasoning };
}

async function waitCanvasTextTaskWithEvents(
    taskId: string,
    created: CreateTaskResult,
    signal?: AbortSignal,
    onTextDelta?: (text: string) => void,
    onReasoningDelta?: (reasoning: string) => void,
    onProgress?: (task: GenerationTask) => void,
) {
    let fullText = "";
    let fullReasoning = "";
    let lastSeq = 0;
    let settled = false;
    let resolveTerminal: (result: CreateTaskResult) => void = () => undefined;
    let rejectTerminal: (error: unknown) => void = () => undefined;
    const terminal = new Promise<CreateTaskResult>((resolve, reject) => {
        resolveTerminal = resolve;
        rejectTerminal = reject;
    });
    const finish = (result: CreateTaskResult) => {
        if (settled) return;
        settled = true;
        const parts = canvasTextResultParts(result.task);
        if (parts.text && parts.text !== fullText) {
            fullText = parts.text;
            onTextDelta?.(fullText);
        }
        if (parts.reasoning && parts.reasoning !== fullReasoning) {
            fullReasoning = parts.reasoning;
            onReasoningDelta?.(fullReasoning);
        }
        resolveTerminal(result);
    };
    const sseAbort = new AbortController();
    const pollAbort = new AbortController();
    const linkedPoll = createLinkedAbortSignal([signal, pollAbort.signal]);
    const onUserAbort = () => sseAbort.abort();
    signal?.addEventListener("abort", onUserAbort);

    const poll = (async () => {
        try {
            const result = await pollGenerationTask(taskId, created, { signal: linkedPoll.signal, attempts: 450, onProgress });
            const status = String(result.task?.status || "");
            if (!generationTaskTerminalStatus(status)) {
                rejectTerminal(new Error("文本生成超时"));
                return;
            }
            finish(result);
        } catch (error) {
            if (!settled) rejectTerminal(error);
        }
    })();

    const readEvents = (async () => {
        try {
            const onEvent = (event: TaskTextStreamEvent) => {
                const payload = event.data && typeof event.data === "object" && !Array.isArray(event.data) ? event.data as Record<string, unknown> : {};
                if (event.event === "delta") {
                    const sequence = Number(payload.sequence) || event.id || 0;
                    if (sequence && sequence <= lastSeq) return;
                    if (sequence) lastSeq = sequence;
                    const content = typeof payload.content === "string" ? payload.content : "";
                    if (!content) return;
                    const kind = typeof payload.kind === "string" ? payload.kind : "text";
                    if (kind === "reasoning") {
                        fullReasoning += content;
                        onReasoningDelta?.(fullReasoning);
                    } else {
                        fullText += content;
                        onTextDelta?.(fullText);
                    }
                    return;
                }
                if (event.event === "done" || event.event === "task") {
                    const status = String(payload.status || "");
                    if (generationTaskTerminalStatus(status)) {
                        void getGenerationTask(taskId).then(finish).catch(() => finish({ type: "canvas_text", task: payload as GenerationTask }));
                    }
                }
            };
            await streamTaskTextEvents(`/api/v1/tasks/${encodeURIComponent(taskId)}/text-events${lastSeq > 0 ? `?after=${lastSeq}` : ""}`, {
                signal: sseAbort.signal,
                shouldStop: () => settled,
                onEvent,
            });
        } catch {
            // 文本流中断时由任务轮询收终态。
        }
    })();

    try {
        return await terminal;
    } finally {
        pollAbort.abort();
        sseAbort.abort();
        linkedPoll.dispose();
        signal?.removeEventListener("abort", onUserAbort);
        await Promise.allSettled([poll, readEvents]);
    }
}

