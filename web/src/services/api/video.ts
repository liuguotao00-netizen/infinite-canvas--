import axios from "axios";
import { LOGIN_REQUIRED_MESSAGE, requireGenerationAuth, usesAccountProxy } from "@/lib/auth-gate";
import { isMiniMaxH3Config } from "@/lib/minimax-video";
import { geminiErrorMessage, isGeminiConfig, isGeminiVideoModel } from "@/lib/gemini";
import { catalogVideoCapability, resolveVideoOperation, videoSupportsDraftFinalize } from "@/lib/catalog-capability";
import { uploadMediaFile, uploadRemoteMediaToServer } from "@/services/file-storage";
import { autoSyncToCloud } from "@/services/image-storage";
import { channelIdForActiveModel, localChannelForActiveModel, withResolvedChannelMode, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import type { ReferenceImage } from "@/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/types/media";

export type VideoResponse = { id: string; task_id?: string; draft?: boolean; draft_task_id?: string; video_id?: string; source_id?: string; sourceId?: string; channelId?: string; userChannelId?: string; channelName?: string; channel_id?: string; user_channel_id?: string; channel_name?: string; status?: string; video_url?: string; url?: string; storageKey?: string; progress?: number; error?: { message?: string }; size?: string; seconds?: string; model?: string; created_at?: string | number; createdAt?: string | number; started_at?: string | number; startedAt?: string | number; request_body?: string };
type ApiVideoEnvelope = { code: number; data?: VideoResponse | VideoResponse[] | null; msg?: string; message?: string };
type ApiVideoResponse = VideoResponse | ApiVideoEnvelope;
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
    return unwrapVideoResponseForConfig(config, model, result.task as ApiVideoResponse);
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

export async function requestVideoGeneration(
    config: AiConfig,
    prompt: string,
    references: VideoReferenceInput = {},
    onProgress?: (progress: number) => void,
) {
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
                seconds: resolvedConfig.videoSeconds,
                size: catalogVideoCapability(resolvedConfig, model, channelId)?.ratios?.length ? resolvedConfig.size : undefined,
                vquality: resolvedConfig.vquality,
                resolution: resolvedConfig.vquality,
                videoGenerateAudio: resolvedConfig.videoGenerateAudio,
                operation: resolveVideoOperation({
                    imageCount: (refs.references?.length || 0) + (refs.firstFrame ? 1 : 0) + (refs.lastFrame ? 1 : 0),
                    videoCount: videoRefs.length,
                    audioCount: refs.audioReferences?.length || 0,
                    characterCount: 0,
                }, resolvedConfig.videoMode),
                referenceVideoCount: videoRefs.length,
                referenceVideoSeconds: referenceVideoSeconds || undefined,
            });
            if (maxChargeMicrocredits == null || maxChargeMicrocredits < 0) throw new VideoRequestError("无法获取有效报价，请检查模型价档后重试");
        }
        const taskBody = backendGenerationTaskInput(
            resolvedConfig,
            "video",
            fullPrompt,
            {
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
            },
        );
        requestBody = loggedTaskInput(taskBody.input);
        await createOptions.onRequest?.(JSON.stringify(requestBody));
        const createdTask = await createGenerationTask(taskBody);
        const created = unwrapVideoResponseForConfig(config, model, createdTask.task as ApiVideoResponse);
        if (!created.id && !created.video_id) throw new Error("视频接口没有返回任务 ID");
        refreshRemoteUser(config);
        const task = { ...await syncGeneratedVideo(created, config), draft, draft_task_id: draft ? created.task_id || created.id : undefined };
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

export async function pollCreatedVideoGenerationTask(config: AiConfig, task: VideoResponse, { startedAt = Date.now(), requestBody, initialDelayMs = 0, onProgress, onPoll }: { startedAt?: number; requestBody?: unknown; initialDelayMs?: number; onProgress?: VideoProgressHandler; onPoll?: (task: VideoResponse) => void } = {}) {
    const model = config.model || config.videoModel;
    const pollId = videoPollId(model, task);
    if (!pollId) throw new VideoRequestError("视频接口没有返回任务 ID", task);
    const pollOnce = async () => pollUnifiedVideoTask(config, model, pollId);
    let completed: VideoResponse | null = null;
    try {
        if (initialDelayMs > 0) await new Promise((resolve) => setTimeout(resolve, initialDelayMs));
        for (; ;) {
            const polled: VideoResponse = await pollOnce();
            const video = await cacheProtectedVideo(config, model, await cacheProtectedGeminiVideo(config, model, polled));
            onPoll?.(video);
            if (isFailedVideoStatus(video.status)) throw new VideoRequestError(video.error?.message || "视频生成失败", video);
            if (typeof video.progress === "number") onProgress?.(video.progress, video);
            if (isCompletedVideoStatus(video.status) || video.video_url || video.url) {
                completed = video;
                break;
            }
            await new Promise((resolve) => setTimeout(resolve, VIDEO_POLL_INTERVAL_MS));
        }
        const videoUrl = completed?.video_url || completed?.url || "";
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
    return `${resolved.channelMode}:${channelId || resolved.baseUrl}:${task.id}:${task.task_id || ""}:${task.video_id || ""}`;
}

async function syncGeneratedVideo(task: VideoResponse, config: AiConfig, contentResolved = false): Promise<VideoResponse> {
    const url = task.video_url || task.url || "";
    if (task.storageKey || isFailedVideoStatus(task.status) || (!isCompletedVideoStatus(task.status) && !url)) return task;
    const media = await autoSyncToCloud(`video:${videoSyncKey(config, task)}`, async () => {
            const model = config.model || config.videoModel;
            const cached = contentResolved ? task : await cacheProtectedGeminiVideo(config, model, await cacheProtectedVideo(config, model, task));
            if (cached.storageKey) return { url: cached.video_url || cached.url || url, storageKey: cached.storageKey };
            return url ? uploadRemoteMediaToServer(url, "video") : null;
    });
    return media ? { ...task, url: media.url, video_url: media.url, storageKey: media.storageKey } : task;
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
        return tasks.map(normalizeVideoResponse);
    } catch (error) {
        const { message, detail } = readAxiosError(error, "读取视频任务失败");
        throw new VideoRequestError(message, detail);
    }
}

export async function deleteVideoGenerationTask(config: AiConfig, task?: VideoResponse | null) {
    if (!usesAccountProxy(config) || !task) return;
    const id = task.id || task.task_id || task.video_id;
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
    const url = task.video_url || task.url || "";
    const needsTaskContent = !url && ("object" in task && task.object === "video");
    const needsContentURL = /\/videos\/[^/?]+\/content(?:[?#]|$)/.test(contentRequest ? new URL(url).pathname : url);
    if (!isCompletedVideoStatus(task.status) || task.storageKey || (!needsTaskContent && !needsContentURL)) return task;
    const taskId = task.task_id || task.id || task.video_id || "";
    if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE, task);
    const contentUrl = `${aiApiUrl(config, `/videos/${encodeURIComponent(taskId)}/content`)}?model=${encodeURIComponent(model)}`;
    const response = contentResponse ?? await fetch(contentRequest ? url : contentUrl, contentRequest || { headers: videoReadHeaders(config, model) });
    if (!response.ok) throw new VideoRequestError(`视频内容下载失败：${response.status}`, task);
    const blob = await response.blob();
    if (contentRequest && (!blob.size || /json|^text\//i.test(blob.type))) throw new VideoRequestError("视频内容接口没有返回媒体文件", task);
    const media = await uploadMediaFile(contentRequest && !blob.type.startsWith("video/") ? new Blob([blob], { type: "video/mp4" }) : blob, "generated-video", `video-content:${videoSyncKey(config, task)}`);
    return { ...task, url: media.url, video_url: media.url, storageKey: media.storageKey };
}

function normalizeVideoReferenceInput(input: ReferenceImage[] | VideoReferenceInput): Required<VideoReferenceInput> {
    if (Array.isArray(input)) return { references: input, videoReferences: [], audioReferences: [], firstFrame: null, lastFrame: null };
    return { references: input.references || [], videoReferences: input.videoReferences || [], audioReferences: input.audioReferences || [], firstFrame: input.firstFrame || null, lastFrame: input.lastFrame || null };
}

function videoPollId(_model: string, task: VideoResponse) {
    return task.id || task.task_id || task.video_id || "";
}

function normalizeVideoResolution(value: string) {
    if (value === "low") return "480p";
    if (value === "auto" || value === "high" || value === "medium") return "720p";
    const resolution = value.trim().replace(/p$/i, "") || "720";
    return /k$/i.test(resolution) ? resolution.toLowerCase() : `${resolution}p`;
}

function unwrapVideoResponse(payload: ApiVideoResponse): VideoResponse {
    if (!payload) throw new Error("接口没有返回视频任务");
    if (isVideoEnvelope(payload)) {
        if (payload.code !== 0) throw new VideoRequestError(payload.msg || payload.message || "请求失败", payload);
        if (!payload.data || Array.isArray(payload.data)) throw new Error("接口没有返回视频任务");
        return normalizeVideoResponse(payload.data);
    }
    const error = videoPayloadErrorMessage(payload);
    if (error) throw new VideoRequestError(error, payload);
    if (payload.error?.message) throw new VideoRequestError(payload.error.message, payload);
    return normalizeVideoResponse(payload);
}

function unwrapVideoResponseForConfig(config: AiConfig, model: string, payload: ApiVideoResponse) {
    const data = (payload as ApiVideoEnvelope).data;
    if (isGeminiVideoModel(model) && isGeminiConfig(config, model)) return normalizeGeminiVideoResponse(payload);
    if (isMiniMaxH3Config(config, model)) {
        const root = payload as unknown as Record<string, unknown>;
        const task = root.task && typeof root.task === "object" ? root.task as Record<string, unknown> : null;
        if (task) {
            const content = task.content && typeof task.content === "object" ? task.content as Record<string, unknown> : {};
            return normalizeVideoResponse({
                ...task,
                task_id: firstString(task.id),
                video_url: firstString(content.url, task.video_url),
                seconds: task.duration == null ? undefined : String(task.duration),
                size: firstString(task.resolution, task.size),
            });
        }
    }
    return unwrapVideoResponse(payload);
}

function normalizeGeminiVideoResponse(payload: ApiVideoResponse): VideoResponse {
    const root = payload as unknown as Record<string, unknown>;
    if (typeof root.code === "number") return unwrapVideoResponse(payload);
    const name = firstString(root.name);
    const error = root.error && typeof root.error === "object" ? root.error as Record<string, unknown> : {};
    const videoUrl = geminiVideoUri(root);
    const done = root.done === true;
    return normalizeVideoResponse({
        ...root,
        id: name,
        task_id: name,
        status: Object.keys(error).length ? "failed" : done && videoUrl ? "completed" : done ? "failed" : "processing",
        progress: done ? 100 : 0,
        video_url: videoUrl,
        error: Object.keys(error).length ? { message: geminiErrorMessage(root, "视频生成失败") } : done && !videoUrl ? { message: "Gemini Veo 任务完成但没有返回视频地址" } : undefined,
    });
}

function geminiVideoUri(value: unknown, depth = 0): string {
    if (depth > 8 || value == null) return "";
    if (typeof value === "string") return /^https?:\/\//.test(value) ? value : "";
    if (Array.isArray(value)) return value.map((item) => geminiVideoUri(item, depth + 1)).find(Boolean) || "";
    if (typeof value !== "object") return "";
    const record = value as Record<string, unknown>;
    const direct = firstString(record.uri, record.videoUri, record.video_url, record.url);
    if (/^https?:\/\//.test(direct)) return direct;
    for (const item of Object.values(record)) {
        const found = geminiVideoUri(item, depth + 1);
        if (found) return found;
    }
    return "";
}

async function cacheProtectedGeminiVideo(config: AiConfig, model: string, task: VideoResponse) {
    const url = task.video_url || task.url || "";
    if (!isGeminiConfig(config, model) || !isCompletedVideoStatus(task.status) || task.storageKey || !url) return task;
    if (!usesAccountProxy(config)) throw new VideoRequestError(LOGIN_REQUIRED_MESSAGE, task);
    const localTaskId = task.id || task.task_id || "";
    const response = await fetch(
        `${aiApiUrl(config, `/videos/${encodeURIComponent(localTaskId)}/content`)}?model=${encodeURIComponent(model)}`,
        { headers: aiHeaders(config) },
    );
    if (!response.ok) throw new VideoRequestError(`视频内容下载失败：${response.status}`, task);
    const media = await uploadMediaFile(await response.blob(), "generated-video", `video-content:${videoSyncKey(config, task)}`);
    return { ...task, url: media.url, video_url: media.url, storageKey: media.storageKey };
}

function isVideoEnvelope(payload: ApiVideoResponse): payload is ApiVideoEnvelope {
    return "code" in payload && typeof payload.code === "number";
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

function normalizeVideoResponse(value: unknown): VideoResponse {
    const record = typeof value === "object" && value !== null ? (value as Record<string, unknown>) : {};
    const id = firstString(record.id, record.request_id, record.task_id, record.video_id, firstTaskId(record));
    return {
        ...(record as VideoResponse),
        id,
        task_id: firstString(record.task_id, record.id),
        video_id: firstString(record.video_id),
        source_id: firstString(record.source_id, record.sourceId),
        sourceId: firstString(record.sourceId, record.source_id),
        channelId: firstString(record.channelId, record.channel_id),
        userChannelId: firstString(record.userChannelId, record.user_channel_id),
        channelName: firstString(record.channelName, record.channel_name),
        status: firstString(record.status, record.state, record.task_status),
        video_url: firstString(record.video_url, record.videoUrl, record.remixed_from_video_id, record.output_url, record.download_url, firstVideoUrl(record)),
        progress: typeof record.progress === "number" ? record.progress : (typeof record.progress === "string" ? parseFloat(record.progress) : undefined),
    };
}

function buildVideoGenerationResult(task: VideoResponse, url: string, durationMs: number): VideoGenerationResult {
    const size = parseVideoSize((task as Record<string, unknown>).size);
    return { id: task.id, url, durationMs, width: size.width, height: size.height, bytes: 0, mimeType: "video/mp4", task };
}

function parseVideoSize(value: unknown) {
    const match = typeof value === "string" ? value.match(/^(\d+)x(\d+)$/) : null;
    return { width: match ? Number(match[1]) : 1280, height: match ? Number(match[2]) : 720 };
}

function firstString(...values: unknown[]) {
    return values.find((value): value is string => typeof value === "string" && !!value.trim())?.trim() || "";
}

function isCompletedVideoStatus(status?: string) {
    return ["completed", "complete", "done", "succeeded", "success"].includes((status || "").toLowerCase());
}

function isFailedVideoStatus(status?: string) {
    return ["failed", "fail", "error", "cancelled", "canceled"].includes((status || "").toLowerCase());
}

function videoPayloadErrorMessage(value: unknown): string {
    const record = typeof value === "object" && value !== null ? (value as Record<string, unknown>) : {};
    if (typeof record.code === "number" && record.code !== 0) return firstString(record.msg, record.message, nestedMessage(record.error)) || "视频下载失败";
    if (typeof record.code === "string" && /fail|error/i.test(record.code)) return firstString(nestedMessage(record.error), record.msg, record.message, record.code);
    return firstString(nestedMessage(record.error));
}

function nestedMessage(value: unknown) {
    if (typeof value === "string") return value;
    if (!value || typeof value !== "object") return "";
    return firstString((value as Record<string, unknown>).message);
}

function firstVideoUrl(value: unknown, depth = 0): string {
    if (depth > 5 || value == null) return "";
    if (typeof value === "string") return /^https?:\/\//.test(value) ? value : "";
    if (Array.isArray(value)) {
        for (const item of value) {
            const found = firstVideoUrl(item, depth + 1);
            if (found) return found;
        }
        return "";
    }
    if (typeof value !== "object") return "";
    const record = value as Record<string, unknown>;
    const direct = firstString(record.video_url, record.videoUrl, record.url, record.remixed_from_video_id, record.output_url, record.download_url, record.file_url);
    if (/^https?:\/\//.test(direct)) return direct;
    for (const key of ["video_result", "video", "data", "output", "result", "content", "metadata"]) {
        const found = firstVideoUrl(record[key], depth + 1);
        if (found) return found;
    }
    return "";
}

function firstTaskId(value: unknown, depth = 0): string {
    if (depth > 4 || value == null) return "";
    if (Array.isArray(value)) {
        for (const item of value) {
            const found = firstTaskId(item, depth + 1);
            if (found) return found;
        }
        return "";
    }
    if (typeof value !== "object") return "";
    const record = value as Record<string, unknown>;
    const direct = firstString(record.id, record.request_id, record.task_id, record.video_id);
    if (direct) return direct;
    for (const key of ["data", "result", "output", "video"]) {
        const found = firstTaskId(record[key], depth + 1);
        if (found) return found;
    }
    return "";
}

