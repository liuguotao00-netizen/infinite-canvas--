import axios from "axios";
import { LOGIN_REQUIRED_MESSAGE, requireGenerationAuth, usesAccountProxy } from "@/lib/auth-gate";
import { isGeminiConfig } from "@/lib/gemini";
import { generationTaskErrorMessage as videoTaskErrorMessage } from "@/lib/workbench-error";
import { catalogVideoCapability, resolveVideoOperation, videoSupportsDraftFinalize } from "@/lib/catalog-capability";
import { uploadMediaFile, uploadRemoteMediaToServer } from "@/services/file-storage";
import { autoSyncToCloud } from "@/services/image-storage";
import { channelIdForActiveModel, localChannelForActiveModel, withResolvedChannelMode, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import type { ReferenceImage } from "@/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/types/media";
import { mediaFromGenerationTask, type GenerationTask } from "@/services/api/generation-task";

export type VideoResponse = {
    id: string;
    providerRequestId?: string;
    draft?: boolean;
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
export type VideoGenerationResult = { id: string; url: string; durationMs: number; width: number; height: number; bytes: number; mimeType: string; task: VideoResponse };
export type CreatedVideoGenerationTask = { task: VideoResponse; pollId: string; startedAt: number; requestBody: unknown };
export type VideoProgressHandler = (progress: number, task: VideoResponse) => void;
export type VideoTaskCreateOptions = {
    signal?: AbortSignal;
    onServerTask?: () => void;
    onRequest?: (body: string) => Promise<void>;
    clientTaskId?: string;
    source?: "video-workbench" | "canvas";
    sourceId?: string;
    nodeId?: string;
    draftTaskId?: string;
    videoStartFrameNodeId?: string;
    videoEndFrameNodeId?: string;
    videoEditOperation?: string;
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
    requireGenerationAuth(withResolvedChannelMode(config));
    return `/api/v1${path}`;
}

function videoReadHeaders(config: AiConfig, _model: string) {
    if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE);
    return aiHeaders(config);
}

async function pollUnifiedVideoTask(config: AiConfig, model: string, id: string, signal?: AbortSignal) {
    if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE);
    const { fetchGenerationTask } = await import("@/services/api/generation-task");
    const token = useUserStore.getState().token || "";
    const result = await fetchGenerationTask(id, token, signal);
    return videoFromGenerationTask(result.task);
}

function aiHeaders(config: AiConfig) {
    const resolved = withResolvedChannelMode(config);
    requireGenerationAuth(resolved);
    const token = useUserStore.getState().token!;
    if (resolved.channelMode === "local") {
        return { Authorization: `Bearer ${token}`, ...(channelIdForActiveModel(resolved) ? { "X-User-Model-Channel-ID": channelIdForActiveModel(resolved) } : {}) };
    }
    return { Authorization: `Bearer ${token}`, ...(channelIdForActiveModel(resolved) ? { "X-Model-Channel-ID": channelIdForActiveModel(resolved) } : {}) };
}

function refreshRemoteUser(config: AiConfig) {
    if (usesAccountProxy(config)) void useUserStore.getState().hydrateUser();
}

export type VideoReferenceInput = {
    references?: ReferenceImage[];
    videoReferences?: ReferenceVideo[];
    audioReferences?: ReferenceAudio[];
    firstFrame?: ReferenceImage | null;
    lastFrame?: ReferenceImage | null;
};

export async function requestVideoGeneration(config: AiConfig, prompt: string, references: VideoReferenceInput = {}, onProgress?: (progress: number) => void) {
    const created = await createVideoGenerationTask(config, prompt, references, onProgress);
    return pollCreatedVideoGenerationTask(config, created.task, { startedAt: created.startedAt, requestBody: created.requestBody, onProgress });
}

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
    const finalizeResolution = videoCapability?.draft?.finalResolutions?.[0] || normalizeVideoResolution(config.vquality);
    const startedAt = Date.now();
    let requestBody: unknown;
    try {
        if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE);
        createOptions.signal?.throwIfAborted();
        createOptions.onServerTask?.();
        const refs = normalizeVideoReferenceInput(references);
        const { backendGenerationTaskInput, createGenerationTask } = await import("@/services/api/generation-task");
        const { resolveChannelMode } = await import("@/stores/use-config-store");
        const resolvedConfig = { ...withResolvedChannelMode(config), model, videoModel: model };
        const channelMode = resolveChannelMode(resolvedConfig);
        const token = useUserStore.getState().token || "";
        const videoRefs = refs.videoReferences || [];
        const referenceVideoSeconds = videoRefs.reduce((sum, item) => {
            const ms = Number(item.durationMs);
            return sum + (Number.isFinite(ms) && ms > 0 ? Math.ceil(ms / 1000) : 0);
        }, 0);
        let maxChargeMicrocredits: number | undefined;
        if (channelMode !== "local") {
            const { fetchBillingQuoteMicrocredits } = await import("@/hooks/use-billing-quote");
            const channelId = channelIdForActiveModel(resolvedConfig);
            maxChargeMicrocredits = await fetchBillingQuoteMicrocredits(token, {
                channelMode,
                config: resolvedConfig,
                capability: "video",
                model,
                channelId,
                videoSeconds: resolvedConfig.videoSeconds,
                size: catalogVideoCapability(resolvedConfig, model, channelId)?.ratios?.length ? resolvedConfig.size : undefined,
                vquality: resolvedConfig.vquality,
                videoGenerateAudio: resolvedConfig.videoGenerateAudio,
                operation: resolveVideoOperation(
                    {
                        imageCount: (refs.references?.length || 0) + (refs.firstFrame ? 1 : 0) + (refs.lastFrame ? 1 : 0),
                        videoCount: videoRefs.length,
                        audioCount: refs.audioReferences?.length || 0,
                        characterCount: 0,
                    },
                    resolvedConfig.videoMode,
                ),
                referenceVideoCount: videoRefs.length,
                referenceVideoSeconds: referenceVideoSeconds || undefined,
            });
            if (maxChargeMicrocredits == null || maxChargeMicrocredits < 0) throw new VideoRequestError("无法获取有效报价，请检查模型价档后重试");
        }
        const taskBody = backendGenerationTaskInput(resolvedConfig, "video", fullPrompt, {
            type: createOptions.source === "canvas" ? "canvas_video" : "video",
            refs: {
                references: refs.references,
                videoReferences: refs.videoReferences,
                audioReferences: refs.audioReferences,
                firstFrame: refs.firstFrame,
                lastFrame: refs.lastFrame,
            },
            source: createOptions.source,
            sourceId: createOptions.sourceId,
            nodeId: createOptions.nodeId,
            clientTaskId: createOptions.clientTaskId,
            draft,
            draftTaskId: createOptions.draftTaskId,
            draftResolution,
            finalizeResolution,
            maxChargeMicrocredits,
            taskMetadata: {
                ...(createOptions.videoStartFrameNodeId ? { videoStartFrameNodeId: createOptions.videoStartFrameNodeId } : {}),
                ...(createOptions.videoEndFrameNodeId ? { videoEndFrameNodeId: createOptions.videoEndFrameNodeId } : {}),
                ...(createOptions.videoEditOperation ? { videoEditOperation: createOptions.videoEditOperation } : {}),
            },
        });
        requestBody = loggedTaskInput(taskBody.input);
        await createOptions.onRequest?.(JSON.stringify(requestBody));
        const createdTask = await createGenerationTask(taskBody);
        const created = videoFromGenerationTask(createdTask.task);
        if (!created.id) throw new Error("视频接口没有返回任务 ID");
        refreshRemoteUser(config);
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
    if (!config || typeof config !== "object" || Array.isArray(config) || !("apiKey" in config)) return input;
    return { ...record, config: { ...(config as Record<string, unknown>), apiKey: "" } };
}

export async function pollCreatedVideoGenerationTask(
    config: AiConfig,
    task: VideoResponse,
    { startedAt = Date.now(), requestBody, initialDelayMs = 0, onProgress, onPoll }: { startedAt?: number; requestBody?: unknown; initialDelayMs?: number; onProgress?: VideoProgressHandler; onPoll?: (task: VideoResponse) => void } = {},
) {
    const model = config.model || config.videoModel;
    const pollId = videoPollId(model, task);
    if (!pollId) throw new VideoRequestError("视频接口没有返回任务 ID", task);
    const pollOnce = async () => pollUnifiedVideoTask(config, model, pollId);
    let completed: VideoResponse | null = null;
    try {
        if (initialDelayMs > 0) await new Promise((resolve) => setTimeout(resolve, initialDelayMs));
        for (;;) {
            const polled: VideoResponse = await pollOnce();
            const video = await cacheProtectedVideo(config, model, await cacheProtectedGeminiVideo(config, model, polled));
            onPoll?.(video);
            if (isFailedVideoStatus(video.status)) throw new VideoRequestError(videoTaskErrorMessage(video) || "视频生成失败", video);
            if (typeof video.progress === "number") onProgress?.(video.progress, video);
            if (isCompletedVideoStatus(video.status) && videoTaskMediaURL(video)) {
                completed = video;
                break;
            }
            if (isCompletedVideoStatus(video.status)) throw new VideoRequestError("视频生成完成但没有返回视频地址", video);
            await new Promise((resolve) => setTimeout(resolve, VIDEO_POLL_INTERVAL_MS));
        }
        const videoUrl = completed ? videoTaskMediaURL(completed) : "";
        if (!videoUrl) throw new VideoRequestError("视频生成完成但没有返回视频地址", completed);
        const result = buildVideoGenerationResult(completed, videoUrl, Date.now() - startedAt);
        refreshRemoteUser(config);
        return result;
    } catch (error) {
        const { message, detail } = readAxiosError(error, "视频生成失败");
        throw new VideoRequestError(message, detail);
    }
}

export async function pollVideoGenerationTaskStatus(config: AiConfig, task: VideoResponse, signal?: AbortSignal) {
    const model = config.model || config.videoModel;
    const pollId = videoPollId(model, task);
    if (!pollId) throw new VideoRequestError("视频接口没有返回任务 ID", task);
    const result = await pollUnifiedVideoTask(config, model, pollId, signal);
    return syncGeneratedVideo(await cacheProtectedGeminiVideo(config, model, await cacheProtectedVideo(config, model, result)), config, true);
}

function videoSyncKey(config: AiConfig, task: VideoResponse) {
    const resolved = withResolvedChannelMode(config);
    const channelId = resolved.channelMode === "remote" ? channelIdForActiveModel(resolved) : localChannelForActiveModel(resolved)?.id;
    return `${resolved.channelMode}:${channelId || resolved.baseUrl}:${task.id}:${task.providerRequestId || ""}`;
}

async function syncGeneratedVideo(task: VideoResponse, config: AiConfig, contentResolved = false): Promise<VideoResponse> {
    const url = videoTaskMediaURL(task);
    if (task.storageKey || isFailedVideoStatus(task.status) || !isCompletedVideoStatus(task.status) || !url) return task;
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
        const { listGenerationTasks } = await import("@/services/api/generation-task");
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
        const { deleteGenerationTask } = await import("@/services/api/generation-task");
        await deleteGenerationTask(id);
    } catch (error) {
        const { message, detail } = readAxiosError(error, "删除视频任务失败");
        throw new VideoRequestError(message, detail);
    }
}

export async function cacheProtectedVideo(config: AiConfig, model: string, task: VideoResponse, contentRequest?: RequestInit, contentResponse?: Response) {
    const url = videoTaskMediaURL(task);
    const needsTaskContent = !url && "object" in task && task.object === "video";
    const contentPath = url ? (contentRequest ? new URL(url).pathname : url) : "";
    const needsContentURL = /\/videos\/[^/?]+\/content(?:[?#]|$)/.test(contentPath);
    if (!isCompletedVideoStatus(task.status) || task.storageKey || (!needsTaskContent && !needsContentURL)) return task;
    // 上游 content 下载用 providerRequestId（供应商请求 id）。没有时用我们的 task.id。轮询见 videoPollId，只用 task.id，不读 video_id。
    const upstreamContentId = task.providerRequestId || task.id || "";
    if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE, task);
    const contentUrl = `${aiApiUrl(config, `/videos/${encodeURIComponent(upstreamContentId)}/content`)}?model=${encodeURIComponent(model)}`;
    const response = contentResponse ?? (await fetch(contentRequest ? url : contentUrl, contentRequest || { headers: videoReadHeaders(config, model) }));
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

/** 视频地址只来自 outputs / resultJson。url 是 videoFromGenerationTask 写下的缓存，读取不走它。 */
export function videoTaskMediaURL(task: Pick<VideoResponse, "outputs" | "resultJson">) {
    return mediaFromGenerationTask(task, "video").urls[0] || "";
}

/** 轮询只用我们自己的任务 id。上游 content 下载才用 providerRequestId，不读 video_id。 */
function videoPollId(_model: string, task: VideoResponse) {
    return task.id || "";
}

function withStoredVideo(task: VideoResponse, media: { url: string; storageKey: string; bytes?: number; mimeType?: string }): VideoResponse {
    return {
        ...task,
        url: media.url,
        storageKey: media.storageKey,
        outputs: [{ outputIndex: 0, mediaType: "video", url: media.url, storageKey: media.storageKey, mimeType: media.mimeType || "video/mp4", bytes: media.bytes }],
    };
}

function videoFromGenerationTask(task: GenerationTask): VideoResponse {
    const media = mediaFromGenerationTask(task, "video");
    const outputs = task.outputs?.length
        ? task.outputs
        : media.urls.map((url, outputIndex) => ({
              outputIndex,
              mediaType: "video" as const,
              url,
              storageKey: outputIndex === 0 ? media.storageKey : undefined,
              mimeType: outputIndex === 0 ? media.mimeType : undefined,
              bytes: outputIndex === 0 ? media.bytes : undefined,
          }));
    return {
        id: task.id,
        providerRequestId: task.providerRequestId,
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
    if (/^\d+$/.test(resolution)) return `${resolution}p`;
    return resolution;
}

async function cacheProtectedGeminiVideo(config: AiConfig, model: string, task: VideoResponse) {
    const url = videoTaskMediaURL(task);
    if (!isGeminiConfig(config, model) || !isCompletedVideoStatus(task.status) || task.storageKey || !url) return task;
    if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE, task);
    // Gemini 内容下载走我们自己的任务 id。轮询也只用 task.id（videoPollId），不读上游 video_id。
    const localTaskId = task.id || "";
    const response = await fetch(`${aiApiUrl(config, `/videos/${encodeURIComponent(localTaskId)}/content`)}?model=${encodeURIComponent(model)}`, { headers: aiHeaders(config) });
    if (!response.ok) throw new VideoRequestError(`视频内容下载失败：${response.status}`, task);
    const media = await uploadMediaFile(await response.blob(), "generated-video", `video-content:${videoSyncKey(config, task)}`);
    return withStoredVideo(task, media);
}

function readAxiosError(error: unknown, fallback: string) {
    if (error instanceof VideoRequestError) return { message: error.message, detail: error.detail || error.stack || error.message };
    if (axios.isAxiosError<{ error?: { message?: string }; msg?: string; code?: number }>(error)) {
        const responseData = error.response?.data;
        return { message: responseData?.msg || responseData?.error?.message || (error.response?.status ? `${fallback}：${error.response.status}` : fallback), detail: responseData || error.message };
    }
    return { message: error instanceof Error ? error.message : fallback, detail: error instanceof Error ? error.stack || error.message : error };
}

function formatErrorDetail(detail: unknown) {
    if (detail == null) return "";
    if (typeof detail === "string") return detail;
    try {
        return JSON.stringify(detail, null, 2);
    } catch {
        return String(detail);
    }
}

function buildVideoGenerationResult(task: VideoResponse, url: string, durationMs: number): VideoGenerationResult {
    const size = parseVideoSize((task as Record<string, unknown>).size);
    return { id: task.id, url, durationMs, width: size.width, height: size.height, bytes: 0, mimeType: "video/mp4", task };
}

function parseVideoSize(value: unknown) {
    const match = typeof value === "string" ? value.match(/^(\d+)x(\d+)$/) : null;
    return { width: match ? Number(match[1]) : 1280, height: match ? Number(match[2]) : 720 };
}

function isCompletedVideoStatus(status?: string) {
    return ["completed", "complete", "done", "succeeded", "success"].includes((status || "").toLowerCase());
}

function isFailedVideoStatus(status?: string) {
    return ["failed", "fail", "error", "cancelled", "canceled"].includes((status || "").toLowerCase());
}
