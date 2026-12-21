




import { apiDelete, apiGet, apiPost, type ApiParams, requestResponse } from "@/shared/api/client";
import { consumeTaskTextStream, createTaskTextStreamParser, type TaskTextStreamEvent } from "@/shared/api/generation-task/task-text-stream";

import { logicalModelIDForConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { generationTaskFailedStatus, generationTaskStoppedStatus, generationTaskTerminalStatus, pollTaskUntilTerminal } from "@/shared/generation-runtime";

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
};

async function waitGenerationTask(created: CreateTaskResult, options?: WaitGenerationTaskOptions) {
    const initial = String(created.task?.status || "");
    if (generationTaskTerminalStatus(initial)) return created;
    const taskId = String(created.task?.id || "");
    if (!taskId) return created;
    const taskType = String(created.type || created.task?.type || "");
    if (taskType === "canvas_text") {
        return waitCanvasTextTaskWithEvents(taskId, created, options?.signal, options?.onTextDelta);
    }
    return pollGenerationTask(taskId, created, options?.signal, 120);
}

/** 轮询生成任务：循环/退避/超时/取消统一委托 shared/generation-runtime 的单轨实现。 */
async function pollGenerationTask(taskId: string, _created: CreateTaskResult, signal?: AbortSignal, attempts = 120) {
    return pollTaskUntilTerminal<CreateTaskResult>({
        taskId,
        fetchTask: (id, pollSignal) => getGenerationTask(id, pollSignal),
        status: (result) => String(result.task?.status || ""),
        signal,
        attempts,
        intervalMs: 2000,
    });
}

type CanvasTextTaskRequest = {
    config: AiConfig;
    model?: string;
    prompt: string;
    textHistory?: unknown[];
    referenceImages?: Array<{ url?: string; dataUrl?: string; storageKey?: string }>;
    referenceVideos?: Array<{ url?: string; dataUrl?: string; storageKey?: string }>;
    agentRequests?: Record<string, unknown>;
    thinkingLevel?: string;
    systemPrompt?: string;
    source?: string;
    sourceId?: string;
    nodeId?: string;
    clientTaskId?: string;
    idempotencyKey?: string;
    signal?: AbortSignal;
    /** 累计正文。每次文本增量后传入当前全文。 */
    onTextDelta?: (text: string) => void;
    /** false 时走同步 CreateTask，不订阅 text-events。默认 true。 */
    stream?: boolean;
};

/** 文本生成：默认异步 + SSE text-events；stream=false 时同步返回全文。 */
export async function runCanvasTextTask(input: CanvasTextTaskRequest) {
    input.signal?.throwIfAborted();
    const model = (input.model || input.config.textModel || input.config.model).trim();
    const resolved = { ...input.config, model };
    const stream = input.stream !== false;
    const generation: Record<string, unknown> = {};
    if (input.systemPrompt?.trim()) generation.systemPrompt = input.systemPrompt.trim();
    const logicalModelId = logicalModelIDForConfig(resolved, model);
    const created = await createGenerationTask({
        type: "canvas_text",
        operation: "text",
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
            ...(input.textHistory ? { textHistory: input.textHistory } : {}),
            ...(input.referenceImages?.length ? { referenceImages: input.referenceImages } : {}),
            ...(input.referenceVideos?.length ? { referenceVideos: input.referenceVideos } : {}),
            ...(input.agentRequests ? { agentRequests: input.agentRequests } : {}),
            textOptions: {
                stream,
                ...(input.thinkingLevel ? { thinkingLevel: input.thinkingLevel } : {}),
            },
            config: withTaskProvider(resolved, model, generation),
        },
    });
    input.signal?.throwIfAborted();
    const finished = await waitGenerationTask(created, {
        signal: input.signal,
        ...(stream ? { onTextDelta: input.onTextDelta } : {}),
    });
    const status = String(finished.task?.status || "");
    if (generationTaskFailedStatus(status)) {
        throw new Error(finished.task?.error || "文本生成失败");
    }
    if (generationTaskStoppedStatus(status)) {
        throw new Error(finished.task?.error || "文本生成已停止");
    }
    return finished.task;
}

async function waitCanvasTextTaskWithEvents(
    taskId: string,
    created: CreateTaskResult,
    signal?: AbortSignal,
    onTextDelta?: (text: string) => void,
) {
    let fullText = "";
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
        const text = mediaFromGenerationTask(result.task).text;
        if (text && text !== fullText) {
            fullText = text;
            onTextDelta?.(fullText);
        }
        resolveTerminal(result);
    };
    const sseAbort = new AbortController();
    const pollAbort = new AbortController();
    const pollSignal = signal ? AbortSignal.any([signal, pollAbort.signal]) : pollAbort.signal;
    const onUserAbort = () => sseAbort.abort();
    signal?.addEventListener("abort", onUserAbort);

    const poll = (async () => {
        try {
            const result = await pollGenerationTask(taskId, created, pollSignal, 450);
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
            const response = await requestResponse(`/api/v1/tasks/${encodeURIComponent(taskId)}/text-events${lastSeq > 0 ? `?after=${lastSeq}` : ""}`, {
                headers: { Accept: "text/event-stream" },
                signal: sseAbort.signal,
            });
            if (!response.ok || !response.body) return;
            const reader = response.body.getReader();
            const decoder = new TextDecoder();
            const parser = createTaskTextStreamParser();
            const onEvent = (event: TaskTextStreamEvent) => {
                const payload = event.data && typeof event.data === "object" && !Array.isArray(event.data) ? event.data as Record<string, unknown> : {};
                if (event.event === "delta") {
                    const sequence = Number(payload.sequence) || event.id || 0;
                    if (sequence && sequence <= lastSeq) return;
                    if (sequence) lastSeq = sequence;
                    const content = typeof payload.content === "string" ? payload.content : "";
                    if (!content) return;
                    fullText += content;
                    onTextDelta?.(fullText);
                    return;
                }
                if (event.event === "done" || event.event === "task") {
                    const status = String(payload.status || "");
                    if (generationTaskTerminalStatus(status)) {
                        void getGenerationTask(taskId).then(finish).catch(() => finish({ type: "canvas_text", task: payload as GenerationTask }));
                    }
                }
            };
            for (;;) {
                const { done, value } = await reader.read();
                if (done) {
                    consumeTaskTextStream(parser, decoder.decode(), onEvent, true);
                    break;
                }
                consumeTaskTextStream(parser, decoder.decode(value, { stream: true }), onEvent);
            }
        } catch {
            // 文本流中断时由任务轮询收终态。
        }
    })();

    try {
        return await terminal;
    } finally {
        pollAbort.abort();
        sseAbort.abort();
        signal?.removeEventListener("abort", onUserAbort);
        await Promise.allSettled([poll, readEvents]);
    }
}

