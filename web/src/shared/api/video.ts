import { requestResponse } from "@/shared/api/client";
import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { requireGenerationAuth, usesAccountProxy } from "@/shared/auth/auth-gate";
import { isGeminiConfig } from "@/shared/lib/gemini";
import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus } from "@/shared/lib/generation-task-status";
import { generationTaskErrorMessage as videoTaskErrorMessage } from "@/shared/lib/workbench-error";
import { catalogVideoCapability, videoSupportsDraftFinalize } from "@/shared/lib/catalog-capability";
import { uploadMediaFile, uploadRemoteMediaToServer } from "@/shared/media/file-storage";
import { autoSyncToCloud } from "@/shared/media/image-storage";
import { channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import { backendGenerationTaskInput, createGenerationTask, deleteGenerationTask, fetchGenerationTask, listGenerationTasks, mediaFromGenerationTask, type GenerationTask } from "@/shared/api/generation-task/generation-task";
import { prepareBackendVideoReferences } from "@/shared/api/generation-task/generation-task-input";
import { formatErrorDetail } from "./image-request";

export type VideoResponse = {
    id: string;
    providerRequestId?: string;
    draft?: boolean;
    prompt?: string;
    inputJson?: string;
    sourceId?: string;
    channelId?: string;
    userChannelId?: string;
    channelName?: string;
    object?: string;
    status?: string;
    url?: string;
    storageKey?: string;
    outputs?: GenerationTask["outputs"];
    resultJson?: string;
    progress?: number;
    error?: { message?: string };
    size?: string;
    videoSeconds?: string;
    model?: string;
    createdAt?: string | number;
    startedAt?: string | number;
};

export { videoTaskErrorMessage };

type CreatedVideoGenerationTask = { task: VideoResponse; pollId: string; startedAt: number; requestBody: unknown };
type VideoProgressHandler = (progress: number, task: VideoResponse) => void;
type VideoTaskCreateOptions = {
    signal?: AbortSignal;
    onServerTask?: () => void;
    onRequest?: (body: string) => Promise<void>;
    clientTaskId?: string;
    idempotencyKey?: string;
    source?: "video-workbench" | "canvas";
    sourceId?: string;
    nodeId?: string;
    draftTaskId?: string;
    /** 样片升成片时显式指定的目标分辨率；未传时回落模型声明的首个成片分辨率。 */
    finalizeResolution?: string;
    /** 创建样片且仅凭参考素材省略用户提示词时置 true，透传后端清空占位提示词。 */
    videoDraftReferenceOnly?: boolean;
    videoEditOperation?: string;
    providerOptions?: Record<string, Record<string, unknown>>;
};
export const VIDEO_POLL_INTERVAL_MS = 5000;

export class VideoRequestError extends Error {
    detail?: string;

    constructor(message: string, detail?: unknown) {
        super(message);
        this.name = "VideoRequestError";
        this.detail = formatErrorDetail(detail);
    }
}

function aiApiUrl(config: AiConfig, path: string) {
    requireGenerationAuth();
    return `/api/v1${path}`;
}

function videoReadHeaders(config: AiConfig, _model: string) {
    if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE);
    return aiHeaders(config);
}

async function pollUnifiedVideoTask(config: AiConfig, model: string, id: string, signal?: AbortSignal) {
    if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE);
    const result = await fetchGenerationTask(id, signal);
    return videoFromGenerationTask(result.task);
}

function aiHeaders(config: AiConfig) {
    requireGenerationAuth();
    return { ...(channelIdForActiveModel(config) ? { "X-Model-Channel-ID": channelIdForActiveModel(config) } : {}) };
}

type VideoReferenceInput = {
    references?: ReferenceImage[];
    videoReferences?: ReferenceVideo[];
    audioReferences?: ReferenceAudio[];
    firstFrame?: ReferenceImage | null;
    lastFrame?: ReferenceImage | null;
};



export async function createVideoGenerationTask(config: AiConfig, prompt: string, references: VideoReferenceInput = {}, onProgress?: VideoProgressHandler, options?: VideoTaskCreateOptions): Promise<CreatedVideoGenerationTask> {
    const model = config.model || config.videoModel;
    const systemPrompt = (config.systemPrompts.video || config.systemPrompt).trim();
    const fullPrompt = systemPrompt ? `${systemPrompt}\n\n${prompt}` : prompt;
    const videoCapability = catalogVideoCapability(config, model, config.videoChannelId || channelIdForActiveModel(config));
    const draftSupported = videoSupportsDraftFinalize(videoCapability);
    let createOptions = normalizeVideoTaskCreateOptions(options);
    if (!draftSupported && createOptions.draftTaskId) createOptions = { ...createOptions, draftTaskId: undefined };
    const draft = draftSupported && !createOptions.draftTaskId && config.videoMode === "draft";
    if (config.videoMode === "draft" && !draft) config = { ...config, videoMode: "" };
    const draftResolution = videoCapability?.draft?.resolution || "";
    const requestedFinalizeResolution = normalizeVideoResolution(createOptions.finalizeResolution || "");
    const finalizeResolution = requestedFinalizeResolution || videoCapability?.draft?.finalResolutions?.[0] || normalizeVideoResolution(config.vquality);
    const startedAt = Date.now();
    let requestBody: unknown;
    try {
        if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE);
        createOptions.signal?.throwIfAborted();
        createOptions.onServerTask?.();
        const refs = normalizeVideoReferenceInput(references);
        const preparedRefs = await prepareBackendVideoReferences({
            references: refs.references,
            videoReferences: refs.videoReferences,
            audioReferences: refs.audioReferences,
            firstFrame: refs.firstFrame,
            lastFrame: refs.lastFrame,
        });
        createOptions.signal?.throwIfAborted();
        const resolvedConfig = { ...config, model, videoModel: model };
        const taskBody = backendGenerationTaskInput(resolvedConfig, "video", fullPrompt, {
            type: createOptions.source === "canvas" ? "canvas_video" : "video",
            refs: preparedRefs,
            source: createOptions.source,
            sourceId: createOptions.sourceId,
            nodeId: createOptions.nodeId,
            clientTaskId: createOptions.clientTaskId,
            ...(createOptions.idempotencyKey ? { idempotencyKey: createOptions.idempotencyKey } : {}),
            draft,
            draftTaskId: createOptions.draftTaskId,
            draftResolution,
            finalizeResolution,
            videoDraftReferenceOnly: draft && createOptions.videoDraftReferenceOnly === true,
            taskMetadata: {
                ...(createOptions.videoEditOperation ? { videoEditOperation: createOptions.videoEditOperation } : {}),
                ...(createOptions.providerOptions && Object.keys(createOptions.providerOptions).length ? { providerOptions: createOptions.providerOptions } : {}),
            },
        });
        requestBody = loggedTaskInput(taskBody.input);
        await createOptions.onRequest?.(JSON.stringify(requestBody));
        const createdTask = await createGenerationTask({
            ...taskBody,
            ...(createOptions.idempotencyKey ? { idempotencyKey: createOptions.idempotencyKey } : {}),
        });
        const created = videoFromGenerationTask(createdTask.task);
        if (!created.id) throw new Error("视频接口没有返回任务 ID");
        const task = { ...(await syncGeneratedVideo(created, config)), draft };
        if (typeof task.progress === "number") onProgress?.(task.progress, task);
        return { task, pollId: videoPollId(model, task), startedAt, requestBody };
    } catch (error) {
        const { message, detail } = readAxiosError(error, "视频生成失败");
        throw new VideoRequestError(message, detail);
    }
}

function normalizeVideoTaskCreateOptions(options?: VideoTaskCreateOptions): VideoTaskCreateOptions {
    return options || {};
}

function loggedTaskInput(input: unknown) {
    if (!input || typeof input !== "object" || Array.isArray(input)) return input;
    const record = input as Record<string, unknown>;
    const config = record.config;
    if (!config || typeof config !== "object" || Array.isArray(config)) return input;
    const safeConfig = { ...(config as Record<string, unknown>) };
    for (const key of ["apiKey", "baseUrl", "secretKey", "headers", "interfaceType"]) delete safeConfig[key];
    return { ...record, config: safeConfig };
}



export async function pollVideoGenerationTaskStatus(config: AiConfig, task: VideoResponse, signal?: AbortSignal) {
    const model = config.model || config.videoModel;
    const pollId = videoPollId(model, task);
    if (!pollId) throw new VideoRequestError("视频接口没有返回任务 ID", task);
    const result = await pollUnifiedVideoTask(config, model, pollId, signal);
    return syncGeneratedVideo(await cacheProtectedGeminiVideo(config, model, await cacheProtectedVideo(config, model, result)), config, true);
}

function videoSyncKey(config: AiConfig, task: VideoResponse) {
    const channelId = channelIdForActiveModel(config);
    return `remote:${channelId}:${task.id}:${task.providerRequestId || ""}`;
}

async function syncGeneratedVideo(task: VideoResponse, config: AiConfig, contentResolved = false): Promise<VideoResponse> {
    const url = videoTaskMediaURL(task);
    if (task.storageKey || isFailedVideoStatus(task.status) || generationTaskStoppedStatus(task.status) || !isCompletedVideoStatus(task.status) || !url) return task;
    const media = await autoSyncToCloud(`video:${videoSyncKey(config, task)}`, async () => {
        const model = config.model || config.videoModel;
        const cached = contentResolved ? task : await cacheProtectedGeminiVideo(config, model, await cacheProtectedVideo(config, model, task));
        const resolved = videoTaskMediaURL(cached);
        if (cached.storageKey && resolved) return { url: resolved, storageKey: cached.storageKey };
        return resolved ? uploadRemoteMediaToServer(resolved, "video") : null;
    });
    return media ? withStoredVideo(task, media) : task;
}

export async function listVideoGenerationTasks(config: AiConfig) {
    if (!usesAccountProxy(config)) return [];
    try {
        const tasks = await listGenerationTasks({
            types: ["video", "canvas_video"],
            sources: ["video-workbench"],
            limit: 100,
        });
        return tasks.map(videoFromGenerationTask);
    } catch (error) {
        const { message, detail } = readAxiosError(error, "读取视频任务失败");
        throw new VideoRequestError(message, detail);
    }
}

export async function deleteVideoGenerationTask(config: AiConfig, task?: VideoResponse | null) {
    if (!usesAccountProxy(config) || !task) return;
    const id = task.id;
    if (!id) return;
    try {
        await deleteGenerationTask(id);
    } catch (error) {
        const { message, detail } = readAxiosError(error, "删除视频任务失败");
        throw new VideoRequestError(message, detail);
    }
}

async function cacheProtectedVideo(config: AiConfig, model: string, task: VideoResponse, contentRequest?: RequestInit, contentResponse?: Response) {
    const url = videoTaskMediaURL(task);
    const needsTaskContent = !url && "object" in task && task.object === "video";
    const contentPath = url ? (contentRequest ? new URL(url).pathname : url) : "";
    const needsContentURL = /\/videos\/[^/?]+\/content(?:[?#]|$)/.test(contentPath);
    if (!isCompletedVideoStatus(task.status) || task.storageKey || (!needsTaskContent && !needsContentURL)) return task;
    // 上游 content 下载用 providerRequestId（供应商请求 id），没有时用统一任务 task.id。
    const upstreamContentId = task.providerRequestId || task.id || "";
    if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE, task);
    const contentUrl = `${aiApiUrl(config, `/videos/${encodeURIComponent(upstreamContentId)}/content`)}?model=${encodeURIComponent(model)}`;
    const response = contentResponse ?? (await requestResponse(contentRequest ? url : contentUrl, contentRequest || { headers: videoReadHeaders(config, model) }));
    if (!response.ok) throw new VideoRequestError(`视频内容下载失败：${response.status}`, task);
    const blob = await response.blob();
    if (contentRequest && (!blob.size || /json|^text\//i.test(blob.type))) throw new VideoRequestError("视频内容接口没有返回媒体文件", task);
    const media = await uploadMediaFile(contentRequest && !blob.type.startsWith("video/") ? new Blob([blob], { type: "video/mp4" }) : blob, "generated-video", `video-content:${videoSyncKey(config, task)}`);
    return withStoredVideo(task, media);
}

function normalizeVideoReferenceInput(input: ReferenceImage[] | VideoReferenceInput): Required<VideoReferenceInput> {
    if (Array.isArray(input)) return { references: input, videoReferences: [], audioReferences: [], firstFrame: null, lastFrame: null };
    return { references: input.references || [], videoReferences: input.videoReferences || [], audioReferences: input.audioReferences || [], firstFrame: input.firstFrame || null, lastFrame: input.lastFrame || null };
}

/** 视频地址只认 resultJson.media[]。 */
export function videoTaskMediaURL(task: Pick<VideoResponse, "outputs" | "resultJson">) {
    return mediaFromGenerationTask(task, "video").urls[0] || "";
}

/** 轮询只用统一任务 id；上游 content 下载才使用 providerRequestId。 */
function videoPollId(_model: string, task: VideoResponse) {
    return task.id || "";
}

function withStoredVideo(task: VideoResponse, media: { url: string; storageKey: string; bytes?: number; mimeType?: string }): VideoResponse {
    // url 仅为展示缓存；outputs 保持指针，不回写媒体地址。
    return {
        ...task,
        url: media.url,
        storageKey: media.storageKey,
        outputs: task.outputs?.length
            ? task.outputs
            : [{ outputIndex: 0, mediaType: "video", providerArtifactRef: media.storageKey }],
    };
}

function asRecord(value: unknown): Record<string, unknown> | null {
    if (!value || typeof value !== "object" || Array.isArray(value)) return null;
    return value as Record<string, unknown>;
}

function parseTaskInputRecord(task: GenerationTask): Record<string, unknown> | null {
    const rawTask = task as unknown as Record<string, unknown>;
    const directInput = asRecord(rawTask.input);
    if (directInput) return directInput;
    if (typeof task.inputJson === "string" && task.inputJson.trim()) {
        try {
            return asRecord(JSON.parse(task.inputJson));
        } catch {
            return null;
        }
    }
    return null;
}

/**
 * 从统一任务响应解析样片身份（true=样片创建任务，false=升成片或明确非样片任务，undefined=服务端摘要未含输入元数据）。
 * 仅在服务端明确给出输入/元数据证据时下结论，避免摘要缺省字段在刷新同步时误覆写本地已确认的 draft 身份。
 */
function resolveGenerationTaskDraft(task: GenerationTask): boolean | undefined {
    const rawTask = task as unknown as Record<string, unknown>;
    const input = parseTaskInputRecord(task);
    const inputMetadata = asRecord(input?.metadata);
    const topMetadata = asRecord(rawTask.metadata);
    const metadata = inputMetadata || topMetadata;
    const config = asRecord(input?.config);

    if (typeof rawTask.draft === "boolean") return rawTask.draft;
    if (typeof rawTask.videoDraft === "boolean") return rawTask.videoDraft;

    const sourceDraftId =
        (typeof metadata?.videoDraftSourceTaskId === "string" && metadata.videoDraftSourceTaskId.trim()) ||
        (typeof metadata?.videoDraftProviderTaskId === "string" && metadata.videoDraftProviderTaskId.trim()) ||
        "";
    if (sourceDraftId) return false;

    if (metadata?.videoDraft === true) return true;
    if (metadata?.videoDraft === false) return false;

    if (config?.videoMode === "draft") return true;

    if (input || metadata) return false;
    return undefined;
}

function videoFromGenerationTask(task: GenerationTask): VideoResponse {
    const media = mediaFromGenerationTask(task, "video");
    const outputs = task.outputs?.length
        ? task.outputs
        : media.media.map((item, outputIndex) => ({
              outputIndex,
              mediaType: "video" as const,
              providerArtifactRef: item.storageKey,
          }));
    const resolvedDraft = resolveGenerationTaskDraft(task);
    const rawTask = task as unknown as Record<string, unknown>;
    const rawInput = asRecord(rawTask.input);
    const inputJson =
        typeof task.inputJson === "string" && task.inputJson.trim()
            ? task.inputJson
            : rawInput
              ? JSON.stringify(rawInput)
              : undefined;
    return {
        id: task.id,
        providerRequestId: task.providerRequestId,
        ...(resolvedDraft !== undefined ? { draft: resolvedDraft } : {}),
        ...(task.prompt ? { prompt: task.prompt } : {}),
        ...(inputJson ? { inputJson } : {}),
        sourceId: task.sourceId,
        status: task.status,
        url: media.urls[0] || "",
        storageKey: media.storageKey,
        outputs,
        resultJson: task.resultJson,
        progress: task.progress,
        error: task.error ? { message: task.error } : undefined,
        model: task.model,
        createdAt: task.createdAt,
        startedAt: task.startedAt,
    };
}

function normalizeVideoResolution(value: string) {
    const resolution = value.trim();
    if (!resolution || resolution.toLowerCase() === "auto") return resolution;
    if (/k$/i.test(resolution)) return resolution.toLowerCase();
    if (/^\d+p$/i.test(resolution)) return resolution.toLowerCase();
    return resolution;
}

async function cacheProtectedGeminiVideo(config: AiConfig, model: string, task: VideoResponse) {
    const url = videoTaskMediaURL(task);
    if (!isGeminiConfig(config, model) || !isCompletedVideoStatus(task.status) || task.storageKey || !url) return task;
    if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE, task);
    // Gemini 内容下载与轮询都只用统一任务 id。
    const localTaskId = task.id || "";
    const response = await requestResponse(`${aiApiUrl(config, `/videos/${encodeURIComponent(localTaskId)}/content`)}?model=${encodeURIComponent(model)}`, { headers: aiHeaders(config) });
    if (!response.ok) throw new VideoRequestError(`视频内容下载失败：${response.status}`, task);
    const media = await uploadMediaFile(await response.blob(), "generated-video", `video-content:${videoSyncKey(config, task)}`);
    return withStoredVideo(task, media);
}

function readAxiosError(error: unknown, fallback: string) {
    if (error instanceof VideoRequestError) return { message: error.message, detail: error.detail || error.stack || error.message };
    if (error instanceof Error && error.message) {
        return { message: error.message, detail: error.stack || error.message };
    }
    return { message: error instanceof Error ? error.message : fallback, detail: error instanceof Error ? error.stack || error.message : error };
}





function isCompletedVideoStatus(status?: string) {
    return generationTaskCompletedStatus(status);
}

function isFailedVideoStatus(status?: string) {
    return generationTaskFailedStatus(status);
}
