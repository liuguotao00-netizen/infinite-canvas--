import axios from "axios";

import { LOGIN_REQUIRED_MESSAGE, requireGenerationAuth, usesAccountProxy } from "@/lib/auth-gate";
import { audioMimeType } from "@/lib/audio-generation";
import { type GrokTtsVoice } from "@/lib/grok-tts";
import { isMimoVoiceCloneModel, isMimoVoiceDesignModel } from "@/lib/mimo-tts";
import { type MiniMaxTtsVoice } from "@/lib/minimax-tts";
import { resolveMediaUrl, uploadMediaFile, uploadRemoteMediaToServer, type UploadedFile } from "@/services/file-storage";
import { autoSyncToCloud } from "@/services/image-storage";
import { channelIdForActiveModel, withResolvedChannelMode, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import type { ReferenceAudio } from "@/types/media";

export type CanvasAudioTask = {
    id: string;
    status: "queued" | "processing" | "completed" | "failed" | string;
    progress?: number;
    url?: string;
    audio_url?: string;
    storageKey?: string;
    mimeType?: string;
    bytes?: number;
    started_at?: string;
    startedAt?: string;
    created_at?: string;
    createdAt?: string;
    completed_at?: string;
    error?: { message?: string };
    error_detail?: string;
};
export type CanvasAudioTaskOptions = { nodeId?: string; sourceId?: string; clientTaskId?: string; signal?: AbortSignal; onServerTask?: () => void };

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

export async function createCanvasAudioTask(config: AiConfig, prompt: string, options: CanvasAudioTaskOptions = {}, referenceAudio?: ReferenceAudio): Promise<CanvasAudioTask> {
    const model = (config.model || config.audioModel).trim();
    if (!usesAccountProxy()) throw new Error(LOGIN_REQUIRED_MESSAGE);
    assertAudioConfig(config, model);
    const resolved = withResolvedChannelMode({ ...config, model });
    const { resolveChannelMode } = await import("@/stores/use-config-store");
    const channelMode = resolveChannelMode(resolved);
    options.signal?.throwIfAborted();
    options.onServerTask?.();
    const { backendProviderConfig, createGenerationTask, logicalModelIdForConfig } = await import("@/services/api/generation-task");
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
    // 朗读文本留在 input 顶层；供应商凭证与音色参数在 input.config。
    const input: Record<string, unknown> = {
        input: prompt,
        config: backendProviderConfig(resolved, "audio"),
    };
    if (isMimoVoiceCloneModel(model)) {
        input.mimo_voice_clone_audio = await referenceAudioDataUrl(referenceAudio);
    }
    if (isMimoVoiceDesignModel(model) && resolved.mimoVoiceDesignPrompt?.trim()) {
        input.mimo_voice_design_prompt = resolved.mimoVoiceDesignPrompt.trim();
    }
    const logicalModelId = logicalModelIdForConfig(resolved, model);
    const created = await createGenerationTask({
        type: "canvas_audio",
        operation: "audio",
        ...(logicalModelId ? { logicalModelId } : {}),
        prompt,
        sourceId: options.sourceId || "",
        nodeId: options.nodeId || "",
        clientTaskId: options.clientTaskId || "",
        ...(maxChargeMicrocredits != null ? { maxChargeMicrocredits } : {}),
        input,
    });
    refreshRemoteUser(config);
    return syncGeneratedAudio(created.task as CanvasAudioTask);
}

export async function pollCanvasAudioTaskStatus(taskId: string, signal?: AbortSignal): Promise<CanvasAudioTask> {
    const token = useUserStore.getState().token;
    if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
    const { fetchGenerationTask } = await import("@/services/api/generation-task");
    const result = await fetchGenerationTask(taskId, token, signal);
    return syncGeneratedAudio(result.task as CanvasAudioTask);
}

async function syncGeneratedAudio(task: CanvasAudioTask, resultId = task.started_at): Promise<CanvasAudioTask> {
    const url = task.audio_url || task.url || "";
    if (task.status !== "completed" || !url || task.storageKey) return task;
    const media = await autoSyncToCloud(`audio:${task.id}:${resultId}`, () => uploadRemoteMediaToServer(url, "media"));
    return media ? { ...task, url: media.url, audio_url: media.url, storageKey: media.storageKey, bytes: media.bytes, mimeType: media.mimeType } : task;
}

async function referenceAudioDataUrl(referenceAudio?: ReferenceAudio) {
    if (!referenceAudio) throw new Error("请连接并选择参考音频节点");
    const url = await resolveMediaUrl(referenceAudio.storageKey, referenceAudio.url);
    if (!url) throw new Error("参考音频不可用");
    const response = await fetch(url);
    if (!response.ok) throw new Error(`读取参考音频失败（${response.status}）`);
    const blob = await response.blob();
    const mimeType = normalizeCloneMimeType(blob.type) || normalizeCloneMimeType(referenceAudio.type);
    if (!mimeType) throw new Error("参考音频仅支持 MP3 或 WAV");
    const base64 = await blobToBase64(blob);
    if (base64.length > 10 * 1024 * 1024) throw new Error("参考音频 Base64 编码后不能超过 10MB");
    return `data:${mimeType};base64,${base64}`;
}

function normalizeCloneMimeType(value: string) {
    const type = value.trim().toLowerCase().split(";")[0];
    if (type === "audio/mpeg" || type === "audio/mp3") return "audio/mpeg";
    if (type === "audio/wav" || type === "audio/x-wav" || type === "audio/wave") return "audio/wav";
    return "";
}

function blobToBase64(blob: Blob) {
    return new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onerror = () => reject(new Error("读取参考音频失败"));
        reader.onload = () => {
            const value = typeof reader.result === "string" ? reader.result : "";
            const separator = value.indexOf(",");
            resolve(separator >= 0 ? value.slice(separator + 1) : value);
        };
        reader.readAsDataURL(blob);
    });
}

function assertAudioConfig(config: AiConfig, model: string) {
    if (!model) throw new Error("请先配置音频模型");
}

