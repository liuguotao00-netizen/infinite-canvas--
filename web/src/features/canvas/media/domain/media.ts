import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

export type AudioClip = { start: number; end: number };
export type ImageCropRect = { x: number; y: number; width: number; height: number };
export type ImageSplitParams = { horizontalLines: number[]; verticalLines: number[] };
export type ImageUpscaleAlgorithm = "nearest" | "bilinear" | "high";
export type ImageUpscaleParams = { targetLongEdge: number; algorithm: ImageUpscaleAlgorithm };
export const MAX_UPSCALE_LONG_EDGE = 4096;

export function resolveUpscaleSize(width: number, height: number, targetLongEdge: number) {
    const scale = Math.min(MAX_UPSCALE_LONG_EDGE, Math.max(1, Math.round(targetLongEdge))) / Math.max(1, width, height);
    return { width: Math.max(1, Math.round(width * scale)), height: Math.max(1, Math.round(height * scale)) };
}

function isImageMediaNode(node: CanvasNodeData): boolean {
    if (
        node.type === CanvasNodeType.Image ||
        node.type === CanvasNodeType.Panorama ||
        node.type === CanvasNodeType.MediaConversion
    ) {
        return true;
    }
    if (node.type === CanvasNodeType.ColorGrade) {
        const extra = (node.metadata || {}) as Record<string, unknown>;
        return Boolean(
            node.metadata?.storageKey?.trim() ||
                node.metadata?.content?.trim() ||
                (typeof extra.resultDataUrl === "string" && extra.resultDataUrl.trim()),
        );
    }
    return false;
}

/** 原件标识与临时显示地址分开传递，不将短期地址回写画布。 */
export function mediaSource(node: CanvasNodeData) {
    const storageKey = node.metadata?.storageKey?.trim();
    const extra = (node.metadata || {}) as Record<string, unknown>;
    const content =
        node.metadata?.content?.trim() ||
        (node.type === CanvasNodeType.ColorGrade && typeof extra.resultDataUrl === "string" ? extra.resultDataUrl.trim() : "");
    const kind = isImageMediaNode(node) ? CanvasNodeType.Image : node.type;
    if ((!storageKey && !content) || (kind !== CanvasNodeType.Image && kind !== CanvasNodeType.Video && kind !== CanvasNodeType.Audio)) throw new Error("节点没有可读取的媒体");
    return { kind, storageKey, content, mimeType: node.metadata?.mimeType };
}

export type MediaSource = ReturnType<typeof mediaSource>;

/** 节点是否有可供预览/操作引用的媒体载荷：图片/视频允许纯 previewContent，音频必须有可播放原件。 */
export function nodeMediaPayload(node: CanvasNodeData): boolean {
    const kind = isImageMediaNode(node) ? CanvasNodeType.Image : node.type;
    const metadata = node.metadata;
    if (kind === CanvasNodeType.Image || kind === CanvasNodeType.Video) {
        const extra = (metadata || {}) as Record<string, unknown>;
        return Boolean(
            metadata?.content?.trim() ||
                metadata?.storageKey?.trim() ||
                metadata?.previewContent?.trim() ||
                (node.type === CanvasNodeType.ColorGrade && typeof extra.resultDataUrl === "string" && extra.resultDataUrl.trim()),
        );
    }
    if (kind === CanvasNodeType.Audio) return Boolean(metadata?.content?.trim() || metadata?.storageKey?.trim());
    return false;
}

/** 生成下载与云传共用的画布媒体文件基础名（不含扩展名），若节点 ID 已含类型前缀则不再重复叠加。 */
export function canvasMediaBaseName(node: Pick<CanvasNodeData, "id" | "type">): string {
    const id = node.id.trim();
    if (id.startsWith("canvas-")) return id;
    const typePrefix = `${node.type}-`;
    if (id.startsWith(typePrefix) || (node.type === CanvasNodeType.Panorama && id.startsWith("image-"))) {
        return `canvas-${id}`;
    }
    return `canvas-${node.type}-${id}`;
}

export function validateClip(clip: AudioClip, duration?: number) {
    if (!Number.isFinite(clip.start) || !Number.isFinite(clip.end) || clip.start < 0 || Math.round((clip.end - clip.start) * 100) < 50) throw new Error("请填写有效的起止时间，至少保留 0.5 秒");
    if (duration !== undefined && clip.end > duration) throw new Error("结束时间不能超过音频时长");
}
