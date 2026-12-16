import {
    catalogVideoCapability,
    resolveVideoCapabilityRatio,
    resolveVideoOperation,
    videoGenerateAudioSupported,
    videoProfileForOperation,
} from "@/lib/catalog-capability";
import { withPreservedImageConfig } from "@/lib/image-config-preserve";
import { imageParameterRequest } from "@/lib/image-parameters";
import { catalogImageProfile } from "@/lib/model-image-capability";
import { boolConfig } from "@/lib/seedance-video";
import { apiDelete, apiGet, apiPost, type ApiParams } from "@/services/api/request";
import { consumeTaskTextStream, createTaskTextStreamParser, type TaskTextStreamEvent } from "@/services/api/task-text-stream";
import { AUTH_TOKEN_KEY } from "@/services/api/auth";
import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import {
    catalogModelCostFor,
    catalogProtocol,
    channelIdForActiveModel,
    localChannelForActiveModel,
    logicalModelIDForConfig,
    resolveChannelMode,
    type AiConfig,
} from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

/** 选模只进 input.config：系统渠道 channelId + model，本地直连凭证 + model。 */
export type CreateTaskBody = {
    type: "canvas_image" | "canvas_video" | "video" | "canvas_audio" | "canvas_text";
    operation?: string;
    prompt?: string;
    logicalModelId?: string;
    input?: Record<string, unknown>;
    source?: string;
    sourceId?: string;
    nodeId?: string;
    clientTaskId?: string;
    idempotencyKey?: string;
    maxChargeMicrocredits?: number;
};

export type BackendGenerationMode = "image" | "video" | "audio";

export type BackendMediaRef = {
    url?: string;
    storageKey?: string;
    dataUrl?: string;
};

export type BackendVideoRefs = {
    references?: BackendMediaRef[];
    videoReferences?: BackendMediaRef[];
    audioReferences?: BackendMediaRef[];
    firstFrame?: BackendMediaRef | null;
    lastFrame?: BackendMediaRef | null;
};

export type GenerationTaskStatus = "queued" | "running" | "succeeded" | "failed" | "cancelled";
export type GenerationTaskResultState = "NOT_AVAILABLE" | "PENDING_MATERIALIZATION" | "MATERIALIZING" | "READY" | "FAILED_RETRYABLE" | "FAILED_PERMANENT";

export type GenerationTaskOutput = {
    outputIndex: number;
    mediaType: "image" | "video" | "audio" | string;
    providerArtifactRef?: string;
    materializedAssetId?: string;
};

export type GenerationMediaRef = {
    mediaType?: string;
    dataUrl?: string;
    storageKey?: string;
    width?: number;
    height?: number;
    durationMs?: number;
    bytes?: number;
    mimeType?: string;
};

export type BackendGenerationResult = {
    mode?: "image" | "video" | "audio" | "text" | string;
    media?: GenerationMediaRef[];
    text?: string;
};

export type GenerationTaskBilling = {
    amountMicrocredits: number;
    reservedMicrocredits: number;
    chargedMicrocredits?: number;
    refundedMicrocredits: number;
    status: "reserved" | "running" | "settled" | "refunded" | "uncertain" | string;
};

export type GenerationTaskClientContext = {
    nodeId?: string;
    batchId?: string;
    batchIndex?: number;
    batchCount?: number;
    conversationId?: string;
    messageId?: string;
    assetTitle?: string;
};

/** 与 TaskSummary 对齐。媒体只在 resultJson.media[]；outputs 为指针。 */
export type GenerationTask = {
    id: string;
    projectId?: string;
    type?: string;
    status: GenerationTaskStatus | string;
    stage?: string;
    mediaStage?: string;
    canRecoverMedia?: boolean;
    progress?: number;
    prompt?: string;
    operation?: string;
    provider?: string;
    model?: string;
    providerRequestId?: string;
    error?: string;
    source?: string;
    sourceId?: string;
    text?: string;
    resultJson?: string;
    resultState?: GenerationTaskResultState;
    outputs?: GenerationTaskOutput[];
    attempts?: number;
    startedAt?: string;
    completedAt?: string;
    createdAt?: string;
    updatedAt?: string;
    billing?: GenerationTaskBilling;
    clientContext?: GenerationTaskClientContext;
};

export type CreateTaskResult = {
    type: string;
    task: GenerationTask;
};

/** 只认 resultJson.media[]；不读 outputs.url / 根散键 / images 备用。 */
export function parseBackendGenerationResult(task: Pick<GenerationTask, "resultJson" | "text">): BackendGenerationResult {
    let text = typeof task.text === "string" ? task.text : "";
    if (!task.resultJson?.trim()) {
        return text ? { text, mode: "text" } : {};
    }
    try {
        const parsed = JSON.parse(task.resultJson) as BackendGenerationResult;
        if (!text && typeof parsed.text === "string") text = parsed.text;
        const media = Array.isArray(parsed.media) ? parsed.media.filter((item) => item && typeof item === "object") : [];
        return { ...(parsed.mode ? { mode: parsed.mode } : {}), media, text: text || parsed.text };
    } catch {
        return text ? { text, mode: "text" } : {};
    }
}

export function isDurableGenerationMediaUrl(url: string) {
    const value = url.trim();
    if (!value || value.startsWith("blob:") || value.startsWith("data:")) return false;
    return /^(https?:)?\/\//i.test(value) || value.startsWith("/api/resources/");
}

export function stringifyGenerationResultJson(result: Pick<BackendGenerationResult, "media" | "mode" | "text">): string {
    return JSON.stringify({
        ...(result.mode ? { mode: result.mode } : {}),
        ...(result.text ? { text: result.text } : {}),
        media: result.media || [],
    });
}

export function generationMediaItem(
    mediaType: string,
    stored: { storageKey?: string; url?: string; dataUrl?: string; width?: number; height?: number; bytes?: number; mimeType?: string; durationMs?: number },
): GenerationMediaRef {
    const url = (stored.dataUrl || stored.url || "").trim();
    return {
        mediaType,
        ...(stored.storageKey ? { storageKey: stored.storageKey } : {}),
        ...(url && isDurableGenerationMediaUrl(url) ? { dataUrl: url } : {}),
        ...(typeof stored.width === "number" ? { width: stored.width } : {}),
        ...(typeof stored.height === "number" ? { height: stored.height } : {}),
        ...(typeof stored.bytes === "number" ? { bytes: stored.bytes } : {}),
        ...(stored.mimeType ? { mimeType: stored.mimeType } : {}),
        ...(typeof stored.durationMs === "number" ? { durationMs: stored.durationMs } : {}),
    };
}

export function sliceGenerationResultJson(resultJson: string | undefined, index: number, kind?: "image" | "video" | "audio"): string | undefined {
    const parsed = parseBackendGenerationResult({ resultJson, text: undefined });
    const media = (parsed.media || []).filter((item) => !kind || item.mediaType === kind || !item.mediaType);
    const item = media[index];
    if (!item) return undefined;
    return stringifyGenerationResultJson({ media: [item], mode: parsed.mode, text: parsed.text });
}

function mediaDisplayUrl(item: GenerationMediaRef) {
    const dataUrl = String(item.dataUrl || "").trim();
    if (dataUrl) return dataUrl;
    const key = String(item.storageKey || "").trim();
    if (key.startsWith("resource:")) {
        const id = key.slice("resource:".length).trim();
        if (id) return `/api/resources/${id}/file`;
    }
    return "";
}

/** 从 resultJson.media[] 取展示地址与规格。 */
export function mediaFromGenerationTask(task: Pick<GenerationTask, "outputs" | "resultJson" | "text">, kind?: "image" | "video" | "audio") {
    const parsed = parseBackendGenerationResult(task);
    const media = (parsed.media || []).filter((item) => !kind || item.mediaType === kind);
    const urls: string[] = [];
    for (const item of media) {
        const url = mediaDisplayUrl(item);
        if (url && !urls.includes(url)) urls.push(url);
    }
    const first = media[0];
    return {
        urls,
        media,
        mimeType: first?.mimeType,
        bytes: typeof first?.bytes === "number" && first.bytes > 0 ? first.bytes : undefined,
        storageKey: first?.storageKey,
        width: typeof first?.width === "number" ? first.width : undefined,
        height: typeof first?.height === "number" ? first.height : undefined,
        durationMs: typeof first?.durationMs === "number" ? first.durationMs : undefined,
        text: typeof parsed.text === "string" ? parsed.text : typeof task.text === "string" ? task.text : "",
    };
}

function resolveToken(token?: string) {
    return token || useUserStore.getState().token || (typeof localStorage !== "undefined" ? localStorage.getItem(AUTH_TOKEN_KEY) : "") || "";
}

export async function createGenerationTask(body: CreateTaskBody, token?: string) {
    return apiPost<CreateTaskResult>("/api/v1/tasks", body, resolveToken(token));
}

export async function getGenerationTask(id: string, token?: string) {
    return apiGet<CreateTaskResult>(`/api/v1/tasks/${encodeURIComponent(id)}`, undefined, resolveToken(token));
}

export type ListGenerationTasksParams = {
    types?: Array<CreateTaskBody["type"] | string>;
    sources?: string[];
    limit?: number;
};

/** 列出当前用户统一任务；可选 type/source 过滤。 */
export async function listGenerationTasks(params: ListGenerationTasksParams = {}, token?: string) {
    const query: ApiParams = {
        type: params.types,
        source: params.sources,
        limit: params.limit,
    };
    return apiGet<GenerationTask[]>("/api/v1/tasks", query, resolveToken(token));
}

/** 按 ID 批量读取统一任务公开响应。 */
export async function batchGenerationTasks(ids: string[], token?: string) {
    const taskIds = Array.from(new Set(ids.map((id) => id.trim()).filter(Boolean)));
    if (!taskIds.length) return [] as GenerationTask[];
    return apiPost<GenerationTask[]>("/api/v1/tasks/status", { ids: taskIds }, resolveToken(token));
}

/** 删除当前用户统一任务记录。 */
export async function deleteGenerationTask(id: string, token?: string) {
    const taskId = id.trim();
    if (!taskId) return;
    return apiDelete<{ deleted?: boolean }>(`/api/v1/tasks/${encodeURIComponent(taskId)}`, resolveToken(token));
}

/** 支持 AbortSignal 的单任务读取（轮询用）。 */
export async function fetchGenerationTask(id: string, token?: string, signal?: AbortSignal) {
    const auth = resolveToken(token);
    const response = await fetch(`/api/v1/tasks/${encodeURIComponent(id)}`, {
        signal,
        headers: auth ? { Authorization: `Bearer ${auth}` } : undefined,
    });
    if (!response.ok) {
        const text = await response.text().catch(() => "");
        throw new Error(text.trim() || `读取任务失败：${response.status}`);
    }
    const payload = (await response.json()) as { code?: number; msg?: string; data?: CreateTaskResult };
    if (payload.code !== 0 || !payload.data?.task) throw new Error(payload.msg || "读取任务失败");
    return payload.data;
}

const terminalGenerationStatus = new Set(["succeeded", "failed", "cancelled", "canceled"]);

export type WaitGenerationTaskOptions = {
    signal?: AbortSignal;
    /** 累计正文。每次 SSE 增量后传入当前全文。 */
    onTextDelta?: (text: string) => void;
};

export async function waitGenerationTask(created: CreateTaskResult, token?: string, options?: WaitGenerationTaskOptions) {
    const initial = String(created.task?.status || "");
    if (terminalGenerationStatus.has(initial)) return created;
    const taskId = String(created.task?.id || "");
    if (!taskId) return created;
    const taskType = String(created.type || created.task?.type || "");
    if (taskType === "canvas_text") {
        return waitCanvasTextTaskWithEvents(taskId, created, token || resolveToken(), options?.signal, options?.onTextDelta);
    }
    return pollGenerationTask(taskId, created, token, options?.signal, 120);
}

async function pollGenerationTask(taskId: string, created: CreateTaskResult, token?: string, signal?: AbortSignal, attempts = 120) {
    for (let attempt = 0; attempt < attempts; attempt += 1) {
        if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
        const current = await getGenerationTask(taskId, token);
        const status = String(current.task?.status || "");
        if (terminalGenerationStatus.has(status)) return current;
        await delay(2000, signal);
    }
    return created;
}

export type CanvasTextTaskRequest = {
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
    const channelMode = resolveChannelMode(resolved);
    const token = resolveToken();
    const stream = input.stream !== false;
    let maxChargeMicrocredits: number | undefined;
    if (channelMode !== "local") {
        const { fetchBillingQuoteMicrocredits } = await import("@/hooks/use-billing-quote");
        maxChargeMicrocredits = await fetchBillingQuoteMicrocredits(token, {
            channelMode,
            config: resolved,
            capability: "text",
            model,
            channelId: channelIdForActiveModel(resolved),
            count: 1,
        });
        if (maxChargeMicrocredits == null || maxChargeMicrocredits < 0) throw new Error("无法获取有效报价，请检查模型价档后重试");
    }
    const generation: Record<string, unknown> = {};
    if (input.systemPrompt?.trim()) generation.systemPrompt = input.systemPrompt.trim();
    const logicalModelId = logicalModelIDForConfig(resolved, model);
    const created = await createGenerationTask({
        type: "canvas_text",
        operation: "text",
        prompt: input.prompt,
        ...(logicalModelId ? { logicalModelId } : {}),
        ...(maxChargeMicrocredits != null ? { maxChargeMicrocredits } : {}),
        ...(input.source ? { source: input.source } : {}),
        ...(input.sourceId ? { sourceId: input.sourceId } : {}),
        ...(input.nodeId ? { nodeId: input.nodeId } : {}),
        ...(input.clientTaskId ? { clientTaskId: input.clientTaskId } : {}),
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
    }, token);
    input.signal?.throwIfAborted();
    const finished = await waitGenerationTask(created, token, {
        signal: input.signal,
        ...(stream ? { onTextDelta: input.onTextDelta } : {}),
    });
    const status = String(finished.task?.status || "");
    if (status === "failed" || status === "cancelled" || status === "canceled") {
        throw new Error(finished.task?.error || "文本生成失败");
    }
    return finished.task;
}

async function waitCanvasTextTaskWithEvents(
    taskId: string,
    created: CreateTaskResult,
    token: string,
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
            const result = await pollGenerationTask(taskId, created, token, pollSignal, 450);
            const status = String(result.task?.status || "");
            if (!terminalGenerationStatus.has(status)) {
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
            const response = await fetch(`/api/v1/tasks/${encodeURIComponent(taskId)}/text-events${lastSeq > 0 ? `?after=${lastSeq}` : ""}`, {
                headers: {
                    Accept: "text/event-stream",
                    ...(token ? { Authorization: `Bearer ${token}` } : {}),
                },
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
                    if (terminalGenerationStatus.has(status)) {
                        void getGenerationTask(taskId, token).then(finish).catch(() => finish({ type: "canvas_text", task: payload as GenerationTask }));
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

function delay(ms: number, signal?: AbortSignal) {
    return new Promise<void>((resolve, reject) => {
        if (signal?.aborted) {
            reject(new DOMException("Aborted", "AbortError"));
            return;
        }
        const timer = setTimeout(resolve, ms);
        signal?.addEventListener("abort", () => {
            clearTimeout(timer);
            reject(new DOMException("Aborted", "AbortError"));
        }, { once: true });
    });
}

function normalizeVideoResolution(value: string | undefined) {
    const resolution = String(value || "").trim();
    if (!resolution || resolution.toLowerCase() === "auto") return resolution;
    if (/k$/i.test(resolution)) return resolution.toLowerCase();
    if (/^\d+p$/i.test(resolution)) return resolution.toLowerCase();
    if (/^\d+$/.test(resolution)) return `${resolution}p`;
    return resolution;
}

function activeModel(config: AiConfig, mode: BackendGenerationMode) {
    if (mode === "video") return config.model || config.videoModel;
    if (mode === "image") return config.model || config.imageModel;
    return config.model || config.audioModel;
}

function localApiFormat(channel: { apiFormat?: string }, interfaceType: string): "openai" | "gemini" {
    if (channel.apiFormat === "gemini" || interfaceType === "gemini" || interfaceType.startsWith("gemini-")) return "gemini";
    return "openai";
}

/**
 * 供应商字段只进 input.config。
 * 系统渠道：channelId + model + 创作参数。
 * 本地直连：baseUrl / apiKey / apiFormat / interfaceType + model + 创作参数，不带 channelId。
 */
export function withTaskProvider(config: AiConfig, model: string, generation: Record<string, unknown> = {}): Record<string, unknown> {
    const name = model.trim();
    if (resolveChannelMode(config) === "local") {
        const channel = localChannelForActiveModel(config);
        const baseUrl = channel?.baseUrl?.trim() || "";
        const apiKey = channel?.apiKey?.trim() || "";
        if (!channel || !baseUrl || !apiKey) throw new Error("本地渠道配置不完整");
        const interfaceType = catalogProtocol(channel, name);
        const cost = catalogModelCostFor(config, name, channel.id);
        const options = { ...generation };
        delete options.channelId;
        return {
            ...options,
            baseUrl,
            apiKey,
            apiFormat: localApiFormat(channel, interfaceType),
            interfaceType,
            model: name,
            ...(cost?.capabilityConfig ? { capabilityConfig: cost.capabilityConfig } : {}),
        };
    }
    const channelId = channelIdForActiveModel(config);
    const cost = catalogModelCostFor(config, name, channelId);
    const logicalModelId = cost?.logicalModelId?.trim() || logicalModelIDForConfig(config, name, channelId);
    if (logicalModelId) {
        return {
            ...generation,
            ...(cost?.capabilityConfig ? { capabilityConfig: cost.capabilityConfig } : {}),
        };
    }
    if (!channelId) throw new Error("缺少模型渠道");
    return {
        ...generation,
        channelId,
        model: name,
        ...(cost?.capabilityConfig ? { capabilityConfig: cost.capabilityConfig } : {}),
    };
}

function logicalCapabilityOptions(config: AiConfig, mode: BackendGenerationMode) {
    const channelId = channelIdForActiveModel(config);
    const cost = catalogModelCostFor(config, config.model, channelId);
    const spec = cost?.logicalCapabilitySpec as { options?: Record<string, unknown> } | undefined;
    if (mode === "image") {
        const values = imageParameterRequest(modelCapabilityConfigFor(config, config.model, channelId).image!, config, true);
        if (values) return values;
    }
    const candidates: Record<string, unknown> =
        mode === "image"
            ? { size: config.size, quality: omittedImageQuality(config.quality), transparentBackground: config.transparentBackground === "true", count: Number(config.count) }
            : mode === "video"
              ? { size: config.size, videoSeconds: Number(config.videoSeconds), vquality: config.vquality, videoGenerateAudio: config.videoGenerateAudio === "true", videoWatermark: config.videoWatermark === "true" }
              : mode === "audio"
                ? { audioVoice: config.audioVoice, audioFormat: config.audioFormat, audioSpeed: Number(config.audioSpeed), audioLanguage: config.audioLanguage, audioDialect: config.audioDialect }
                : {};
    return Object.fromEntries(Object.entries(candidates).filter(([key]) => Boolean(spec?.options?.[key])));
}

/** 创作参数。调用方把它放进 input.config，不单独作为 CreateTask 顶层。 */
function generationOptions(config: AiConfig, mode: BackendGenerationMode, refs: BackendVideoRefs = {}): Record<string, unknown> {
    if (mode === "video") {
        const model = config.model || config.videoModel;
        const baseVideo = catalogVideoCapability(config, model, config.videoChannelId || config.activeChannelId);
        const imageCount = (refs.references?.length || 0) + (refs.firstFrame ? 1 : 0) + (refs.lastFrame ? 1 : 0);
        const operation = resolveVideoOperation(
            {
                imageCount,
                videoCount: refs.videoReferences?.length || 0,
                audioCount: refs.audioReferences?.length || 0,
                characterCount: 0,
            },
            config.videoMode,
        );
        const video = videoProfileForOperation(baseVideo, operation) || baseVideo;
        const ratios = video?.ratios || [];
        const size = ratios.length ? resolveVideoCapabilityRatio(video, config.size) : undefined;
        const resolution = normalizeVideoResolution(config.vquality);
        const input: Record<string, unknown> = {
            videoSeconds: config.videoSeconds ?? "",
            vquality: resolution,
            operation,
        };
        if (size) input.size = size;
        if (videoGenerateAudioSupported(video)) input.videoGenerateAudio = String(boolConfig(config.videoGenerateAudio, false));
        if (video?.watermark?.supported) input.videoWatermark = String(boolConfig(config.videoWatermark, false));
        if (config.videoNegativePrompt?.trim()) input.videoNegativePrompt = config.videoNegativePrompt.trim();
        return input;
    }

    if (mode === "image") {
        const resolved = withPreservedImageConfig(config);
        const model = resolved.model || resolved.imageModel;
        const profile = catalogImageProfile(resolved, model, resolved.imageChannelId);
        const input: Record<string, unknown> = {
            count: String(Math.max(1, Math.floor(Math.abs(Number(resolved.count)) || 1))),
        };
        if (profile?.size.parameter !== "none" && resolved.size) input.size = resolved.size;
        const quality = omittedImageQuality(resolved.quality);
        if (quality) input.quality = quality;
        const imageResolution = omittedImageQuality(resolved.imageResolution);
        if (imageResolution) input.imageResolution = imageResolution;
        if (resolved.imageOutputFormat) input.imageOutputFormat = resolved.imageOutputFormat;
        if (profile?.transparentBackground.supported && resolved.imageParameters?.transparentBackground) {
            input.transparentBackground = resolved.imageParameters.transparentBackground;
        }
        const imageParameters = profile?.parameters
            ? imageParameterRequest(
                  profile,
                  {
                      size: resolved.size,
                      quality: resolved.quality,
                      imageResolution: resolved.imageResolution,
                      count: resolved.count,
                      transparentBackground: resolved.imageParameters?.transparentBackground,
                      imageParameters: JSON.stringify(resolved.imageParameters || {}),
                  },
                  true,
              )
            : undefined;
        if (imageParameters && Object.keys(imageParameters).length) input.imageParameters = imageParameters;
        return input;
    }

    return {
        audioMode: config.audioMode || "tts",
        audioVoice: config.audioVoice,
        audioFormat: config.audioFormat,
        audioSpeed: config.audioSpeed,
        audioInstructions: config.audioInstructions,
        audioLanguage: config.audioLanguage,
        audioDialect: config.audioDialect,
        systemPrompt: config.systemPrompt || undefined,
    };
}

function inputMediaPayload(item: BackendMediaRef, role?: string) {
    const payload: Record<string, unknown> = {};
    const storageKey = String(item.storageKey || "").trim();
    const url = String(item.url || item.dataUrl || "").trim();
    if (storageKey) payload.storageKey = storageKey;
    if (url) payload.url = url;
    if (role) payload.role = role;
    return payload;
}

function videoTaskReferencePayload(refs: BackendVideoRefs = {}) {
    const referenceImages = [
        ...(refs.references || []).map((item) => inputMediaPayload(item)),
        ...(refs.firstFrame ? [inputMediaPayload(refs.firstFrame, "first_frame")] : []),
        ...(refs.lastFrame ? [inputMediaPayload(refs.lastFrame, "last_frame")] : []),
    ].filter((item) => item.storageKey || item.url);
    const referenceVideos = (refs.videoReferences || []).map((item) => inputMediaPayload(item)).filter((item) => item.storageKey || item.url);
    const referenceAudios = (refs.audioReferences || []).map((item) => inputMediaPayload(item)).filter((item) => item.storageKey || item.url);
    return { referenceImages, referenceVideos, referenceAudios };
}

function omittedImageQuality(value: string | undefined) {
    const normalized = String(value || "").trim().toLowerCase();
    return !normalized || normalized === "auto" || normalized === "any" ? undefined : value;
}

/** input.config：系统渠道或本地直连凭证，加上当前模式的创作参数。 */
export function backendProviderConfig(config: AiConfig, mode: BackendGenerationMode, refs: BackendVideoRefs = {}): Record<string, unknown> {
    return withTaskProvider(config, activeModel(config, mode), generationOptions(config, mode, refs));
}

export function backendGenerationTaskInput(
    config: AiConfig,
    mode: BackendGenerationMode,
    prompt: string,
    options: {
        type: CreateTaskBody["type"];
        refs?: BackendVideoRefs;
        source?: string;
        sourceId?: string;
        nodeId?: string;
        clientTaskId?: string;
        draft?: boolean;
        draftTaskId?: string;
        draftResolution?: string;
        finalizeResolution?: string;
        maxChargeMicrocredits?: number;
        taskMetadata?: Record<string, unknown>;
    },
): CreateTaskBody {
    const model = activeModel(config, mode);
    let generation: Record<string, unknown>;
    if (options.draftTaskId) {
        generation = {
            vquality: options.finalizeResolution || normalizeVideoResolution(config.vquality),
            videoSeconds: config.videoSeconds,
            videoWatermark: String(boolConfig(config.videoWatermark, false)),
        };
    } else {
        generation = generationOptions(config, mode, options.refs);
        if (options.draft) {
            generation.draft = true;
            if (options.draftResolution) {
                generation.vquality = options.draftResolution;
            }
        }
    }
    const operation = mode === "video" ? String(generation.operation || "video") : mode;
    const metadata: Record<string, unknown> = {};
    if (mode === "video" && options.draft) metadata.videoDraft = true;
    if (mode === "video" && options.draftTaskId) metadata.videoDraftSourceTaskId = options.draftTaskId;
    if (mode === "video") metadata.videoEditOperation = operation;
    if (options.taskMetadata) Object.assign(metadata, options.taskMetadata);
    const media =
        mode === "video"
            ? videoTaskReferencePayload(options.refs)
            : mode === "image"
              ? { referenceImages: [], referenceVideos: [], referenceAudios: [] }
              : { referenceImages: [], referenceVideos: [], referenceAudios: [] };
    const logicalModelId = logicalModelIDForConfig(config, model);
    return {
        type: options.type,
        operation,
        prompt,
        ...(logicalModelId ? { logicalModelId } : {}),
        source: options.source,
        sourceId: options.sourceId,
        nodeId: options.nodeId,
        clientTaskId: options.clientTaskId,
        ...(options.maxChargeMicrocredits != null && options.maxChargeMicrocredits >= 0 ? { maxChargeMicrocredits: options.maxChargeMicrocredits } : {}),
        input: {
            mode,
            prompt,
            config: withTaskProvider(config, model, generation),
            ...(logicalModelId ? { capabilityOptions: logicalCapabilityOptions(config, mode) } : {}),
            ...media,
            ...(Object.keys(metadata).length ? { metadata } : {}),
        },
    };
}
