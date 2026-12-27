import { currentAccountId } from "@/shared/auth/session-snapshot";
import { parseApiEnvelope, requestResponse, serializeApiParams } from "@/shared/api/client";

import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { requireGenerationAuth, usesAccountProxy } from "@/shared/auth/auth-gate";

import { type GrokTtsVoice } from "@/shared/lib/grok-tts";
import { type MiniMaxTtsVoice } from "@/shared/lib/minimax-tts";
import { uploadRemoteMediaToServer } from "@/shared/media/file-storage";
import { autoSyncToCloud } from "@/shared/media/image-storage";
import { isMimoVoiceCloneModel } from "@/shared/lib/mimo-tts";
import { isDoubaoAudioModel } from "@/shared/lib/model-selection";
import type { CanvasNodeMetadata } from "@/shared/types/canvas";
import { channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import type { ReferenceAudio } from "@/shared/types/media";
import type { ReferenceImage } from "@/shared/types/image";
import { backendGenerationTaskInput, createGenerationTask, fetchGenerationTask, mediaFromGenerationTask, type GenerationTask } from "@/shared/api/generation-task/generation-task";

export type CanvasAudioTask = {
    id: string;
    status: "queued" | "processing" | "completed" | "failed" | string;
    progress?: number;
    url?: string;
    storageKey?: string;
    outputs?: GenerationTask["outputs"];
    resultJson?: string;
    mimeType?: string;
    bytes?: number;
    startedAt?: string;
    createdAt?: string;
    completedAt?: string;
    error?: { message?: string } | string;
};



function canvasAudioTaskError(record: Record<string, unknown>): CanvasAudioTask["error"] | undefined {
    const raw = record.error;
    if (typeof raw === "string" && raw.trim()) return { message: raw.trim() };
    if (raw && typeof raw === "object") return raw as CanvasAudioTask["error"];
    return undefined;
}

function normalizeCanvasAudioTask(task: CanvasAudioTask): CanvasAudioTask {
    const record = task as unknown as Record<string, unknown>;
    const error = canvasAudioTaskError(record);
    if (!error) return task;
    return { ...task, error };
}
type CanvasAudioTaskOptions = {
    nodeId?: string;
    sourceId?: string;
    clientTaskId?: string;
    idempotencyKey?: string;
    signal?: AbortSignal;
    onServerTask?: () => void;
    referenceImages?: ReferenceImage[];
    referenceAudios?: ReferenceAudio[];
    metadata?: Pick<CanvasNodeMetadata, "referenceAudioNodeId">;
};

type MiniMaxVoicesResponse = { code?: number; msg?: string; system_voice?: MiniMaxTtsVoice[]; base_resp?: { status_code?: number; status_msg?: string } };
const TTS_VOICE_CACHE_TTL_MS = 5 * 60_000;
type TtsVoiceCacheEntry<T> = { account: string; expiresAt: number; request: Promise<T> };
const grokTtsVoiceRequests = new Map<string, TtsVoiceCacheEntry<GrokTtsVoice[]>>();
const miniMaxTtsVoiceRequests = new Map<string, TtsVoiceCacheEntry<MiniMaxTtsVoice[]>>();

/** 音色请求按账号隔离并带 TTL：过期或切换账号时清理旧条目，避免跨账号复用与无限增长。 */
function cachedTtsVoiceRequest<T>(cache: Map<string, TtsVoiceCacheEntry<T>>, key: string, load: () => Promise<T>): Promise<T> {
    const account = getActiveUserScope();
    const now = Date.now();
    for (const [entryKey, entry] of cache) {
        if (entry.expiresAt <= now || entry.account !== account) cache.delete(entryKey);
    }
    const fullKey = `${account}|${key}`;
    const existing = cache.get(fullKey);
    if (existing) return existing.request;
    const request = load();
    cache.set(fullKey, { account, expiresAt: now + TTS_VOICE_CACHE_TTL_MS, request });
    void request.catch(() => {
        if (cache.get(fullKey)?.request === request) cache.delete(fullKey);
    });
    return request;
}

function aiApiUrl(config: AiConfig, path: string) {
    requireGenerationAuth();
    return `/api/v1${path}`;
}

function aiHeaders(config: AiConfig) {
    requireGenerationAuth();
    return {
        ...(channelIdForActiveModel(config) ? { "X-Model-Channel-ID": channelIdForActiveModel(config) } : {}),
        "Content-Type": "application/json",
    };
}

async function fetchRawEnvelope<T>(url: string, params: Record<string, string>, headers: Record<string, string>): Promise<T> {
    const query = serializeApiParams(params).toString();
    const target = query ? `${url}${url.includes("?") ? "&" : "?"}${query}` : url;
    const response = await requestResponse(target, { headers });
    // 统一解析标准信封（顶层 reason / data），不再手写 payload.code 分支。
    return parseApiEnvelope<T>(response);
}

export function fetchGrokTtsVoices(config: AiConfig, model: string) {
    const requestConfig = { ...config, model, audioModel: model };
    const requestKey = `${aiApiUrl(requestConfig, "/tts/voices")}|${channelIdForActiveModel(requestConfig)}|${model}`;
    return cachedTtsVoiceRequest(grokTtsVoiceRequests, requestKey, () =>
        fetchRawEnvelope<{ voices?: GrokTtsVoice[] }>(aiApiUrl(requestConfig, "/tts/voices"), { model }, aiHeaders(requestConfig))
            .then((payload) => Array.isArray(payload.voices) ? payload.voices.filter((voice) => Boolean(voice.voice_id)) : []),
    );
}

export function fetchMiniMaxTtsVoices(config: AiConfig, model: string) {
    if (!usesAccountProxy()) throw new Error(LOGIN_REQUIRED_MESSAGE);
    const requestConfig = { ...config, model, audioModel: model };
    const url = "/api/v1/tts/voices";
    const requestKey = `${url}|${channelIdForActiveModel(requestConfig)}|${model}`;
    return cachedTtsVoiceRequest(miniMaxTtsVoiceRequests, requestKey, () =>
        fetchRawEnvelope<MiniMaxVoicesResponse>(url, { model }, aiHeaders(requestConfig)).then((payload) => {
            if (payload.base_resp?.status_code) throw new Error(payload.base_resp.status_msg || "MiniMax 音色读取失败");
            return Array.isArray(payload.system_voice) ? payload.system_voice.filter((voice) => Boolean(voice.voice_id?.trim())) : [];
        }),
    );
}



function taskMediaPayload(item: { url?: string; dataUrl?: string; storageKey?: string }) {
    return { url: item.url, dataUrl: item.dataUrl, storageKey: item.storageKey };
}

/** 与影策 canvasAudioTaskInput 一致的提示词整理（豆包参考音频 / 参考图片）。 */
function canvasAudioSubmitPrompt(config: AiConfig, prompt: string, imageCount: number, audioCount: number) {
    if ((config.audioMode || "tts") === "tts") return prompt;
    const model = (config.model || config.audioModel).trim();
    if (!isDoubaoAudioModel(config, model)) return prompt;
    if (imageCount > 0) {
        return prompt
            .replace(/@(图片|音频|视频|绘图|角色|文本)\d+/g, " ")
            .replace(/[ \t]{2,}/g, " ")
            .trim();
    }
    if (audioCount <= 0) return prompt;
    const next = prompt.replace(/@音频(\d+)/g, "@Audio$1");
    const missing = Array.from({ length: audioCount }, (_, index) => `@Audio${index + 1}`).filter((marker) => !next.includes(marker));
    return missing.length ? `${missing.join(" ")} ${next}` : next;
}

/** 多路参考时按节点 metadata 选定；MiMo 克隆仅允许一路参考。 */
function resolveCanvasAudioReferences(config: AiConfig, metadata: Pick<CanvasNodeMetadata, "referenceAudioNodeId"> | undefined, references: ReferenceAudio[]) {
    if (!references.length) return [];
    const model = (config.model || config.audioModel).trim();
    const selectedId = metadata?.referenceAudioNodeId || "";
    if (selectedId) {
        const selected = references.find((item) => item.id === selectedId);
        if (selected) return [selected];
    }
    if (references.length === 1) return references;
    if (isMimoVoiceCloneModel(model)) {
        if (!references.length) throw new Error("请连接参考音频节点");
        throw new Error("已连接多个音频节点，请在音频设置中选择参考音频");
    }
    return references;
}

export async function createCanvasAudioTask(config: AiConfig, prompt: string, options: CanvasAudioTaskOptions = {}): Promise<CanvasAudioTask> {
    const model = (config.model || config.audioModel).trim();
    if (!usesAccountProxy()) throw new Error(LOGIN_REQUIRED_MESSAGE);
    assertAudioConfig(config, model);
    const resolved = { ...config, model, audioModel: model };
    options.signal?.throwIfAborted();
    options.onServerTask?.();
    const audioMode = resolved.audioMode || "tts";
    const referenceImages = (options.referenceImages || []).map(taskMediaPayload).filter((item) => item.storageKey || item.url || item.dataUrl);
    let referenceAudios = resolveCanvasAudioReferences(resolved, options.metadata, options.referenceAudios || []).map(taskMediaPayload).filter((item) => item.storageKey || item.url || item.dataUrl);
    if (audioMode === "tts") referenceAudios = [];
    const submitPrompt = canvasAudioSubmitPrompt(resolved, prompt, referenceImages.length, referenceAudios.length);
    const taskBody = backendGenerationTaskInput(resolved, "audio", submitPrompt, {
        type: "canvas_audio",
        sourceId: options.sourceId || "",
        nodeId: options.nodeId || "",
        clientTaskId: options.clientTaskId || "",
        ...(options.idempotencyKey ? { idempotencyKey: options.idempotencyKey } : {}),
    });
    const input: Record<string, unknown> = {
        ...taskBody.input,
        ...(referenceImages.length ? { referenceImages } : {}),
        ...(referenceAudios.length ? { referenceAudios } : {}),
    };
    if (!referenceImages.length) delete input.referenceImages;
    if (!referenceAudios.length) delete input.referenceAudios;
    delete input.referenceVideos;
    const created = await createGenerationTask({
        ...taskBody,
        input,
    });
    return syncGeneratedAudio(canvasAudioTaskFromGeneration(created.task));
}

export async function pollCanvasAudioTaskStatus(taskId: string, signal?: AbortSignal): Promise<CanvasAudioTask> {
    const token = currentAccountId();
    if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
    const result = await fetchGenerationTask(taskId, signal);
    return syncGeneratedAudio(canvasAudioTaskFromGeneration(result.task));
}

function canvasAudioTaskFromGeneration(task: GenerationTask): CanvasAudioTask {
    const media = mediaFromGenerationTask(task, "audio");
    const outputs = task.outputs?.length
        ? task.outputs
        : media.media.map((item, outputIndex) => ({
            outputIndex,
            mediaType: "audio" as const,
            providerArtifactRef: item.storageKey,
        }));
    return {
        id: task.id,
        status: task.status,
        progress: task.progress,
        url: media.urls[0] || "",
        storageKey: media.storageKey,
        outputs,
        resultJson: task.resultJson,
        mimeType: media.mimeType,
        bytes: media.bytes,
        startedAt: task.startedAt,
        createdAt: task.createdAt,
        completedAt: task.completedAt,
        error: task.error,
    };
}

async function syncGeneratedAudio(task: CanvasAudioTask, resultId = task.startedAt): Promise<CanvasAudioTask> {
    task = normalizeCanvasAudioTask(task);
    const url = audioTaskURL(task);
    if (!["succeeded", "completed", "complete", "done", "success"].includes((task.status || "").toLowerCase()) || !url || task.storageKey) return task;
    const media = await autoSyncToCloud(`audio:${task.id}:${resultId}`, () => uploadRemoteMediaToServer(url, "media"));
    // url 仅为展示缓存；不得把地址写回 outputs。
    return media
        ? {
              ...task,
              url: media.url,
              storageKey: media.storageKey,
              bytes: media.bytes,
              mimeType: media.mimeType,
              outputs: task.outputs?.length ? task.outputs : [{ outputIndex: 0, mediaType: "audio" as const, providerArtifactRef: media.storageKey }],
          }
        : task;
}

/** 音频地址只认 resultJson.media[]。 */
function audioTaskURL(task: CanvasAudioTask) {
    return mediaFromGenerationTask({ outputs: task.outputs, resultJson: task.resultJson }, "audio").urls[0] || "";
}

function assertAudioConfig(config: AiConfig, model: string) {
    if (!model) throw new Error("请先配置音频模型");
}

