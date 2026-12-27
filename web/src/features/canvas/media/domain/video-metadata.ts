import type { CanvasVideoDepthSettings, CanvasVideoEnhanceSettings } from "@/shared/types/canvas";

const VIDEO_EDIT_OPERATIONS = new Set([
    "text_to_video",
    "image_to_video",
    "reference_to_video",
    "audio_to_video",
    "extend",
    "inpaint",
    "replace_element",
    "camera_motion",
    "style_transfer",
    "compare_versions",
    "concat",
    "enhance",
    "depth",
]);
const BITRATE_LEVELS = new Set<string>(["low", "medium", "high"]);

function isRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

function nonEmptyString(value: unknown): string | undefined {
    return typeof value === "string" && value.trim() ? value.trim() : undefined;
}

function positiveNumber(value: unknown): number | undefined {
    return typeof value === "number" && Number.isFinite(value) && value > 0 ? value : undefined;
}

/** 视频编辑模式元数据规范化：只保留已声明模式，非法/空值移除。 */
export function normalizeVideoEditOperation(value: unknown): string | undefined {
    const text = nonEmptyString(value);
    return text && VIDEO_EDIT_OPERATIONS.has(text) ? text : undefined;
}

export function normalizeVideoEnhance(value: unknown): CanvasVideoEnhanceSettings | undefined {
    if (!isRecord(value)) return undefined;
    const sourceNodeId = nonEmptyString(value.sourceNodeId);
    const model = nonEmptyString(value.model);
    const resolution = nonEmptyString(value.resolution);
    if (!sourceNodeId || !model || !resolution) return undefined;
    const fps = positiveNumber(value.fps);
    const bitrateLevel = typeof value.bitrateLevel === "string" && BITRATE_LEVELS.has(value.bitrateLevel)
        ? (value.bitrateLevel as CanvasVideoEnhanceSettings["bitrateLevel"])
        : undefined;
    const bitrate = positiveNumber(value.bitrate);
    return {
        sourceNodeId,
        model,
        resolution,
        ...(fps !== undefined ? { fps } : {}),
        ...(bitrateLevel ? { bitrateLevel } : {}),
        ...(bitrate !== undefined ? { bitrate } : {}),
    };
}

export function normalizeVideoDepth(value: unknown): CanvasVideoDepthSettings | undefined {
    if (!isRecord(value)) return undefined;
    const sourceNodeId = nonEmptyString(value.sourceNodeId);
    const model = nonEmptyString(value.model);
    return sourceNodeId && model ? { sourceNodeId, model } : undefined;
}
