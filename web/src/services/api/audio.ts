import axios from "axios";

import { LOGIN_REQUIRED_MESSAGE, requireGenerationAuth, usesAccountProxy } from "@/lib/auth-gate";
import { audioMimeType } from "@/lib/audio-generation";
import { type GrokTtsVoice } from "@/lib/grok-tts";
import { type MiniMaxTtsVoice } from "@/lib/minimax-tts";
import { uploadMediaFile, uploadRemoteMediaToServer, type UploadedFile } from "@/services/file-storage";
import { autoSyncToCloud } from "@/services/image-storage";
import { isMimoVoiceCloneModel } from "@/lib/mimo-tts";
import { isDoubaoAudioModel } from "@/lib/model-selection";
import type { CanvasNodeMetadata } from "@/app/(user)/canvas/types";
import { channelIdForActiveModel, withResolvedChannelMode, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import type { ReferenceAudio } from "@/types/media";
import type { ReferenceImage } from "@/types/image";
import { mediaFromGenerationTask, type GenerationTask } from "@/services/api/generation-task";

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

export { generationTaskErrorMessage as canvasAudioTaskErrorMessage } from "@/lib/workbench-error";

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
export type CanvasAudioTaskOptions = {
    nodeId?: string;
    sourceId?: string;
    clientTaskId?: string;
    signal?: AbortSignal;
    onServerTask?: () => void;
    referenceImages?: ReferenceImage[];
    referenceAudios?: ReferenceAudio[];
    metadata?: Pick<CanvasNodeMetadata, "referenceAudioNodeId" | "mimoVoiceCloneAudioNodeId">;
};

type MiniMaxVoicesResponse = { code?: number; msg?: string; system_voice?: MiniMaxTtsVoice[]; base_resp?: { status_code?: number; status_msg?: string } };
const grokTtsVoiceRequests = new Map<string, Promise<GrokTtsVoice[]>>();
const miniMaxTtsVoiceRequests = new Map<string, Promise<MiniMaxTtsVoice[]>>();

function aiApiUrl(config: AiConfig, path: string) {
    requireGenerationAuth(withResolvedChannelMode(config));
    return `/api/v1${path}`;
}

function aiHeaders(config: AiConfig) {
    const resolved = withResolvedChannelMode(config);
    requireGenerationAuth(resolved);
    const token = useUserStore.getState().token!;
    return {
        Authorization: `Bearer ${token}`,
        ...(resolved.channelMode === "local"
            ? channelIdForActiveModel(resolved) ? { "X-User-Model-Channel-ID": channelIdForActiveModel(resolved) } : {}
            : channelIdForActiveModel(resolved) ? { "X-Model-Channel-ID": channelIdForActiveModel(resolved) } : {}),
        "Content-Type": "application/json",
    };
}

function refreshRemoteUser(config: AiConfig) {
    if (usesAccountProxy()) void useUserStore.getState().hydrateUser();
}

export function fetchGrokTtsVoices(config: AiConfig, model: string) {
    const requestConfig = { ...config, model, audioModel: model };
    const requestKey = `${aiApiUrl(requestConfig, "/tts/voices")}|${channelIdForActiveModel(requestConfig)}|${model}`;
    const existing = grokTtsVoiceRequests.get(requestKey);
    if (existing) return existing;

    const request = axios.get<{ voices?: GrokTtsVoice[] }>(aiApiUrl(requestConfig, "/tts/voices"), { headers: aiHeaders(requestConfig), params: { model } })
        .then((response) => Array.isArray(response.data.voices) ? response.data.voices.filter((voice) => Boolean(voice.voice_id)) : [])
        .finally(() => grokTtsVoiceRequests.delete(requestKey));
    grokTtsVoiceRequests.set(requestKey, request);
    return request;
}

export function fetchMiniMaxTtsVoices(config: AiConfig, model: string) {
    if (!usesAccountProxy()) throw new Error(LOGIN_REQUIRED_MESSAGE);
    const requestConfig = { ...config, model, audioModel: model };
    const url = "/api/v1/tts/voices";
    const requestKey = `${url}|${channelIdForActiveModel(requestConfig)}|${model}`;
    const existing = miniMaxTtsVoiceRequests.get(requestKey);
    if (existing) return existing;

    const request = axios.get<MiniMaxVoicesResponse>(url, { headers: aiHeaders(requestConfig), params: { model } })
        .then((response) => {
            if (response.data.code) throw new Error(response.data.msg || "MiniMax 音色读取失败");
            if (response.data.base_resp?.status_code) throw new Error(response.data.base_resp.status_msg || "MiniMax 音色读取失败");
            return Array.isArray(response.data.system_voice) ? response.data.system_voice.filter((voice) => Boolean(voice.voice_id?.trim())) : [];
        })
        .catch((error) => { miniMaxTtsVoiceRequests.delete(requestKey); throw error; });
    miniMaxTtsVoiceRequests.set(requestKey, request);
    return request;
}

export async function storeGeneratedAudio(blob: Blob, format = "mp3"): Promise<UploadedFile> {
    const audio = blob.type.startsWith("audio/") ? blob : new Blob([blob], { type: audioMimeType(format) });
    return uploadMediaFile(audio, "audio");
}

function taskMediaPayload(item: { url?: string; dataUrl?: string; storageKey?: string }) {
    return { url: item.url, dataUrl: item.dataUrl, storageKey: item.storageKey };
}

/** 与影策 canvasAudioTaskInput 一致的提示词整理（豆包参考音频 / 参考图片）。 */
export function canvasAudioSubmitPrompt(config: AiConfig, prompt: string, imageCount: number, audioCount: number) {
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
export function resolveCanvasAudioReferences(config: AiConfig, metadata: Pick<CanvasNodeMetadata, "referenceAudioNodeId" | "mimoVoiceCloneAudioNodeId"> | undefined, references: ReferenceAudio[]) {
    if (!references.length) return [];
    const model = (config.model || config.audioModel).trim();
    const selectedId = metadata?.referenceAudioNodeId || metadata?.mimoVoiceCloneAudioNodeId || "";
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
    const resolved = withResolvedChannelMode({ ...config, model });
    const { resolveChannelMode } = await import("@/stores/use-config-store");
    const channelMode = resolveChannelMode(resolved);
    options.signal?.throwIfAborted();
    options.onServerTask?.();
    const { backendProviderConfig, createGenerationTask } = await import("@/services/api/generation-task");
    const token = useUserStore.getState().token || "";
    let maxChargeMicrocredits: number | undefined;
    if (channelMode !== "local") {
        const { fetchBillingQuoteMicrocredits } = await import("@/hooks/use-billing-quote");
        maxChargeMicrocredits = await fetchBillingQuoteMicrocredits(token, {
            channelMode,
            config: resolved,
            capability: "audio",
            model,
            channelId: channelIdForActiveModel(resolved),
            count: 1,
        });
        if (maxChargeMicrocredits == null || maxChargeMicrocredits < 0) throw new Error("无法获取有效报价，请检查模型价档后重试");
    }
    const audioMode = resolved.audioMode || "tts";
    const referenceImages = (options.referenceImages || []).map(taskMediaPayload).filter((item) => item.storageKey || item.url || item.dataUrl);
    let referenceAudios = resolveCanvasAudioReferences(resolved, options.metadata, options.referenceAudios || []).map(taskMediaPayload).filter((item) => item.storageKey || item.url || item.dataUrl);
    if (audioMode === "tts") referenceAudios = [];
    const submitPrompt = canvasAudioSubmitPrompt(resolved, prompt, referenceImages.length, referenceAudios.length);
    const input: Record<string, unknown> = {
        mode: "audio",
        prompt: submitPrompt,
        config: backendProviderConfig(resolved, "audio"),
        ...(referenceImages.length ? { referenceImages } : {}),
        ...(referenceAudios.length ? { referenceAudios } : {}),
    };
    const created = await createGenerationTask({
        type: "canvas_audio",
        operation: "audio",
        prompt: submitPrompt,
        sourceId: options.sourceId || "",
        nodeId: options.nodeId || "",
        clientTaskId: options.clientTaskId || "",
        ...(maxChargeMicrocredits != null ? { maxChargeMicrocredits } : {}),
        input,
    });
    refreshRemoteUser(config);
    return syncGeneratedAudio(canvasAudioTaskFromGeneration(created.task));
}

export async function pollCanvasAudioTaskStatus(taskId: string, signal?: AbortSignal): Promise<CanvasAudioTask> {
    const token = useUserStore.getState().token;
    if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
    const { fetchGenerationTask } = await import("@/services/api/generation-task");
    const result = await fetchGenerationTask(taskId, token, signal);
    return syncGeneratedAudio(canvasAudioTaskFromGeneration(result.task));
}

function canvasAudioTaskFromGeneration(task: GenerationTask): CanvasAudioTask {
    const media = mediaFromGenerationTask(task, "audio");
    const outputs = task.outputs?.length
        ? task.outputs
        : media.urls.map((url, outputIndex) => ({
            outputIndex,
            mediaType: "audio" as const,
            url,
            storageKey: outputIndex === 0 ? media.storageKey : undefined,
            mimeType: outputIndex === 0 ? media.mimeType : undefined,
            bytes: outputIndex === 0 ? media.bytes : undefined,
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
    return media ? { ...task, url: media.url, storageKey: media.storageKey, bytes: media.bytes, mimeType: media.mimeType, outputs: [{ outputIndex: 0, mediaType: "audio" as const, url: media.url, storageKey: media.storageKey, mimeType: media.mimeType, bytes: media.bytes }] } : task;
}

/** 音频地址只来自 outputs / resultJson。url 只是 sync 写下的缓存。 */
function audioTaskURL(task: CanvasAudioTask) {
    return mediaFromGenerationTask({ outputs: task.outputs, resultJson: task.resultJson }, "audio").urls[0] || "";
}

function assertAudioConfig(config: AiConfig, model: string) {
    if (!model) throw new Error("请先配置音频模型");
}

