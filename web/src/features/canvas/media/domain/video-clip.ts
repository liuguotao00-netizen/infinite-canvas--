import { catalogVideoCapability, videoDurationOptions, videoSecondsAllowed } from "@/shared/lib/catalog-capability";
import { selectableModelsByCapability, type AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasNodeData } from "@/shared/types/canvas";

const MIN_VIDEO_CLIP_MS = 100;
export const VIDEO_SEGMENT_INPUT_NAME = "segment-input.mp4";
export const VIDEO_SEGMENT_OUTPUT_NAME = "segment-output.mp4";
const DEFAULT_VIDEO_SEGMENT_PROMPT = "保持画面主体与镜头，重新生成这一段视频";

export type VideoClipRange = { startMs: number; endMs: number };

const VIDEO_SEGMENT_OPERATIONS = ["reference_to_video", "extend", "inpaint", "replace_element", "camera_motion", "style_transfer"] as const;
export type VideoSegmentOperation = (typeof VIDEO_SEGMENT_OPERATIONS)[number];

export const VIDEO_SEGMENT_OPERATION_LABELS: Record<VideoSegmentOperation, string> = {
    reference_to_video: "参考视频生成",
    extend: "视频续写",
    inpaint: "局部修改",
    replace_element: "元素替换",
    camera_motion: "运镜调整",
    style_transfer: "风格迁移",
};

export function validateVideoClipRange(range: VideoClipRange, durationMs?: number): VideoClipRange {
    if (!Number.isFinite(range.startMs) || !Number.isFinite(range.endMs)) throw new Error("片段时间必须是有效数值");
    const startMs = Math.round(range.startMs);
    const endMs = Math.round(range.endMs);
    if (startMs < 0) throw new Error("片段开始时间不能小于 0");
    if (endMs <= startMs) throw new Error("片段结束时间必须晚于开始时间");
    if (endMs - startMs < MIN_VIDEO_CLIP_MS) throw new Error("片段时长至少需要 0.1 秒");
    if (durationMs !== undefined) {
        if (!Number.isFinite(durationMs) || durationMs <= 0) throw new Error("无法确定视频时长");
        if (endMs > Math.round(durationMs)) throw new Error("片段结束时间超过视频时长");
    }
    return { startMs, endMs };
}

/** 片段裁切 FFmpeg 参数：输出 seek 保证切点帧精确，统一重编码 MP4。 */
export function buildVideoSegmentTrimArgs(startSec: string, durationSec: string): string[] {
    return ["-i", VIDEO_SEGMENT_INPUT_NAME, "-ss", startSec, "-t", durationSec, "-c:v", "libx264", "-preset", "veryfast", "-crf", "20", "-c:a", "aac", "-movflags", "+faststart", VIDEO_SEGMENT_OUTPUT_NAME];
}

function videoCapability(config: AiConfig, model: string) {
    return catalogVideoCapability(config, model) || null;
}

/** 可用参考片段模型：必须支持参考视频输入与至少一个片段可用的生成模式。 */
export function videoSegmentModels(config: AiConfig): string[] {
    return selectableModelsByCapability(config, "video").filter((model) => {
        const profile = videoCapability(config, model);
        if (!profile || Number(profile.references?.maxVideos || 0) < 1) return false;
        const channelId = findModelChannelId(config, model);
        const channel = (config.publicChannels || []).find((item) => item.id === channelId);
        if (!channelId || !channel || channel.enabled === false) return false;
        return (profile.operations || []).some((operation) => (VIDEO_SEGMENT_OPERATIONS as readonly string[]).includes(operation));
    });
}

export function videoSegmentOperations(config: AiConfig, model: string): VideoSegmentOperation[] {
    const profile = videoCapability(config, model);
    if (!profile || Number(profile.references?.maxVideos || 0) < 1) return [];
    return VIDEO_SEGMENT_OPERATIONS.filter((operation) => (profile.operations || []).includes(operation));
}

function resolveSegmentSeconds(profile: NonNullable<ReturnType<typeof videoCapability>>, durationMs: number) {
    const seconds = Math.max(1, Math.round(durationMs / 1000));
    if (profile.durationSupported === false) return String(seconds);
    if (videoSecondsAllowed(profile, seconds)) return String(seconds);
    const options = videoDurationOptions(profile);
    if (options.length) return String(options.reduce((best, value) => (Math.abs(value - seconds) < Math.abs(best - seconds) ? value : best), options[0]));
    const fallback = profile.duration?.default;
    return typeof fallback === "number" && fallback > 0 ? String(fallback) : String(seconds);
}

export type VideoSegmentRegeneratePlan = {
    range: VideoClipRange;
    model: string;
    operation: VideoSegmentOperation;
    prompt: string;
    seconds: string;
    size: string;
    clipTitle: string;
    targetTitle: string;
    clipPrompt: string;
    config: AiConfig;
};

/**
 * 参考片段再生成纯规划：校验片段边界、模型参考视频能力与所选模式，并生成待生成节点的参数。
 * 仅准备待提交节点，不在规划内伪造完成任务。
 */
export function planVideoSegmentRegenerate(input: {
    config: AiConfig;
    source: Pick<CanvasNodeData, "id" | "title" | "metadata">;
    range: VideoClipRange;
    durationMs: number;
    model: string;
    operation: string;
    prompt?: string;
}): VideoSegmentRegeneratePlan {
    const model = input.model.trim();
    if (!model) throw new Error("请选择支持参考视频的模型");
    const profile = videoCapability(input.config, model);
    if (!profile || Number(profile.references?.maxVideos || 0) < 1) throw new Error("当前模型不支持参考视频，请选择支持参考视频的模型");
    const operations = videoSegmentOperations(input.config, model);
    if (!operations.length) throw new Error("当前模型没有可用的视频生成模式");
    if (!(VIDEO_SEGMENT_OPERATIONS as readonly string[]).includes(input.operation) || !operations.includes(input.operation as VideoSegmentOperation)) {
        throw new Error("当前模型不支持所选生成模式");
    }
    const range = validateVideoClipRange(input.range, input.durationMs);
    const operation = input.operation as VideoSegmentOperation;
    const prompt = input.prompt?.trim() || DEFAULT_VIDEO_SEGMENT_PROMPT;
    const seconds = resolveSegmentSeconds(profile, range.endMs - range.startMs);
    const size = profile.defaultRatio || input.config.videoSize || input.config.size || "";
    const sourceTitle = input.source.title || "视频";
    const channelId = findModelChannelId(input.config, model);
    const resolved = { ...input.config, model, videoModel: model, videoMode: operation, videoSeconds: seconds, size, ...(channelId ? { videoChannelId: channelId, activeChannelId: channelId } : {}) };
    return {
        range,
        model,
        operation,
        prompt,
        seconds,
        size,
        clipTitle: `${sourceTitle} 片段`,
        targetTitle: `${sourceTitle} · ${VIDEO_SEGMENT_OPERATION_LABELS[operation]}`,
        clipPrompt: `从「${sourceTitle}」截取的参考片段`,
        config: resolved,
    };
}

function findModelChannelId(config: AiConfig, model: string) {
    const channels = config.publicChannels || [];
    const preferred = config.videoChannelId ? channels.find((channel) => channel.id === config.videoChannelId) : undefined;
    const ordered = preferred ? [preferred, ...channels.filter((channel) => channel !== preferred)] : channels;
    return ordered.find((channel) => channel.id && (channel.models || []).includes(model))?.id || "";
}

export type VideoSegmentClip = {
    url: string;
    storageKey: string;
    bytes?: number;
    mimeType?: string;
    width?: number;
    height?: number;
    durationMs?: number;
};

export function fitVideoSegmentNodeSize(width?: number, height?: number) {
    const safeWidth = width && width > 0 ? width : 1280;
    const safeHeight = height && height > 0 ? height : 720;
    const scale = Math.min(1, 420 / safeWidth, 420 / safeHeight);
    return { width: safeWidth * scale, height: safeHeight * scale };
}