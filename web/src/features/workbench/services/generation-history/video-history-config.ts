import { nanoid } from "nanoid";
import { normalizeVideoResolutionValue, buildVideoConfig, normalizeCharacterOrientation, normalizeKlingElementList, normalizeKlingMultiPrompts } from "@/shared/lib/video-settings-pure";
import type { VideoResponse } from "@/shared/api/video";
import type { AiConfig, VideoElementItem, VideoElementReference } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";

import type { GeneratedVideo, GenerationLog, GenerationLogConfig } from "./video-workbench-types";
import { generationTaskChannelId, resolveGenerationChannelId } from "@/shared/lib/generation-history-core";
import { fieldString, parseJsonRecord, parseRecord } from "./video-history-parse";

export { buildVideoConfig, normalizeCharacterOrientation, defaultKlingElementList, normalizeKlingElementList, normalizeKlingMultiPrompts, normalizeVideoCount } from "@/shared/lib/video-settings-pure";

/** 视频配置归一化、Kling 多镜头/元素列表与续跑配置：纯规则，不访问存储。 */

export function parseBackendVideoRequest(value?: string, _task?: VideoResponse) {
    const parsed = parseJsonRecord(value);
    const config = parseRecord(parsed.config) || {};
    const pick = (key: string) => fieldString(config[key] !== undefined ? config[key] : parsed[key]);
    const metadata = parseRecord(parsed.metadata);
    const sourceDraftId = fieldString(metadata?.videoDraftSourceTaskId);
    return {
        draft: !sourceDraftId && (metadata?.videoDraft === true || (metadata?.videoDraft !== false && fieldString(config.videoMode) === "draft")),
        sourceDraftId,
        prompt: pick("prompt"),
        model: pick("model") || pick("videoModel"),
        size: pick("size"),
        vquality: normalizeResolution(pick("vquality")),
        videoSeconds: pick("videoSeconds"),
        videoMode: pick("videoMode"),
        negativePrompt: pick("videoNegativePrompt"),
        characterOrientation: pick("videoCharacterOrientation"),
        promptExtend: pick("videoPromptExtend"),
        outputFormat: pick("videoOutputFormat"),
        cameraFixed: pick("videoCameraFixed"),
        returnLastFrame: pick("videoReturnLastFrame"),
        multiShot: pick("videoMultiShot"),
        shotType: pick("videoShotType"),
        multiPrompt: parseRequestMultiPrompt(config.videoMultiPrompt ?? parsed.videoMultiPrompt),
        elementList: parseRequestElementList(config.videoElementList ?? parsed.videoElementList),
    };
}

export function normalizeLogConfig(log: Partial<GenerationLog>): GenerationLogConfig {
    const taskChannelId = videoTaskChannelId(log.task);
    return {
        activeChannelId: taskChannelId || log.config?.activeChannelId || log.config?.videoChannelId || "",
        videoChannelId: taskChannelId || log.config?.videoChannelId || log.config?.activeChannelId || "",
        model: log.config?.model || log.model || "",
        videoModel: log.config?.videoModel || log.model || "",
        size: log.config?.size || "",
        vquality: normalizeResolution(log.config?.vquality || ""),
        videoSeconds: log.config?.videoSeconds || "",
        videoMode: log.config?.videoMode || "",
        videoNegativePrompt: log.config?.videoNegativePrompt || "",
        videoMultiShot: log.config?.videoMultiShot || "false",
        videoShotType: log.config?.videoShotType || "intelligence",
        videoMultiPrompt: normalizeKlingMultiPrompts(log.config?.videoMultiPrompt),
        videoElementList: normalizeKlingElementList(log.config?.videoElementList),
        videoGenerateAudio: log.config?.videoGenerateAudio || "false",
        videoWatermark: log.config?.videoWatermark || "false",
        videoPromptExtend: log.config?.videoPromptExtend || "",
        videoOutputFormat: log.config?.videoOutputFormat || "",
        videoCameraFixed: log.config?.videoCameraFixed || "",
        videoReturnLastFrame: log.config?.videoReturnLastFrame || "",
        videoCharacterOrientation: normalizeCharacterOrientation(log.config?.videoCharacterOrientation),
    };
}

export function buildLog({
    prompt,
    model,
    config,
    references,
    firstFrame,
    lastFrame,
    videoReferences,
    audioReferences,
    taskCount,
    durationMs,
    status,
    task,
    video,
    error,
    errorDiagnostics,
    lastPolledAt,
}: {
    prompt: string;
    model: string;
    config: AiConfig;
    references: ReferenceImage[];
    firstFrame?: ReferenceImage | null;
    lastFrame?: ReferenceImage | null;
    videoReferences: ReferenceVideo[];
    audioReferences: ReferenceAudio[];
    taskCount?: number;
    durationMs: number;
    status: GenerationLog["status"];
    task?: VideoResponse;
    video?: GeneratedVideo;
    error?: string;
    errorDiagnostics?: string;
    lastPolledAt?: number;
}): GenerationLog {
    const logConfig = {
        activeChannelId: config.activeChannelId,
        videoChannelId: config.videoChannelId,
        model: config.model,
        videoModel: config.videoModel,
        size: config.size,
        vquality: normalizeResolution(config.vquality),
        videoSeconds: config.videoSeconds,
        videoMode: config.videoMode,
        videoNegativePrompt: config.videoNegativePrompt,
        videoMultiShot: config.videoMultiShot,
        videoShotType: config.videoShotType,
        videoMultiPrompt: normalizeKlingMultiPrompts(config.videoMultiPrompt),
        videoElementList: config.videoElementList,
        videoGenerateAudio: config.videoGenerateAudio,
        videoWatermark: config.videoWatermark,
        videoPromptExtend: config.videoPromptExtend,
        videoOutputFormat: config.videoOutputFormat,
        videoCameraFixed: config.videoCameraFixed,
        videoReturnLastFrame: config.videoReturnLastFrame,
        videoCharacterOrientation: normalizeCharacterOrientation(config.videoCharacterOrientation),
    };
    return {
        id: nanoid(),
        createdAt: Date.now(),
        title: prompt.slice(0, 12) || "未命名",
        prompt,
        time: new Date().toLocaleString("zh-CN", { hour12: false }),
        model,
        config: logConfig,
        references,
        firstFrame: firstFrame || null,
        lastFrame: lastFrame || null,
        videoReferences,
        audioReferences,
        taskCount,
        durationMs,
        status,
        task,
        video,
        error,
        errorDiagnostics,
        lastPolledAt,
    };
}

export function videoTaskChannelId(task?: VideoResponse | null) {
    return generationTaskChannelId(task);
}

export function resolveVideoChannelId(config: AiConfig, model: string, ...preferredIds: Array<string | undefined>) {
    return resolveGenerationChannelId(config, model, ...preferredIds);
}

function parseRequestElementList(value: unknown): VideoElementItem[] {
    const source = typeof value === "string" ? safeParseArray(value) : value;
    if (!Array.isArray(source)) return [];
    return source.map((item) => {
        const record = item && typeof item === "object" ? (item as Record<string, unknown>) : {};
        const urls = Array.isArray(record.element_input_urls) ? record.element_input_urls : [];
        const audioUrls = Array.isArray(record.element_input_audio_urls) ? record.element_input_audio_urls : [];
        return {
            name: fieldString(record.name),
            description: fieldString(record.description),
            references: [
                ...urls.map((url, index) => ({ id: nanoid(), kind: elementReferenceKind(String(url)), name: `element-${index + 1}`, type: "", url: String(url) })),
                ...audioUrls.map((url, index) => ({ id: nanoid(), kind: "audio" as const, name: `element-audio-${index + 1}`, type: "", url: String(url) })),
            ],
        };
    });
}

export function serializeKlingElementList(value: VideoElementItem[] | undefined): VideoElementItem[] {
    return normalizeKlingElementList(value).map((item) => ({
        ...item,
        references: item.references.map((reference) => (reference.storageKey ? { ...reference, dataUrl: "", url: reference.kind === "image" ? "" : reference.url || "" } : reference)),
    }));
}

function elementReferenceKind(value: string): VideoElementReference["kind"] {
    const lower = value.toLowerCase();
    if (/\.(mp4|mov|webm)(\?|$)/.test(lower) || lower.startsWith("data:video/")) return "video";
    if (/\.(mp3|wav|m4a)(\?|$)/.test(lower) || lower.startsWith("data:audio/")) return "audio";
    return "image";
}

function safeParseArray(value: string) {
    try {
        const parsed = JSON.parse(value);
        return Array.isArray(parsed) ? parsed : [];
    } catch {
        return [];
    }
}

function parseRequestMultiPrompt(value: unknown) {
    const source = Array.isArray(value) ? value[0] : value;
    if (!source) return [];
    if (Array.isArray(source)) return normalizeKlingMultiPrompts(source as AiConfig["videoMultiPrompt"]);
    if (typeof source === "string") {
        try {
            const parsed = JSON.parse(source);
            return Array.isArray(parsed) ? normalizeKlingMultiPrompts(parsed as AiConfig["videoMultiPrompt"]) : [];
        } catch {
            return [];
        }
    }
    return [];
}

export function normalizeResolution(value: string) {
    return normalizeVideoResolutionValue(value);
}

export function buildResumeVideoConfig(config: AiConfig, log: GenerationLog): AiConfig {
    return buildVideoConfig({ ...config, ...log.config, model: log.model, videoModel: log.model }, log.model);
}

export function videoLogTaskId(log: GenerationLog) {
    return log.task?.id || "";
}
