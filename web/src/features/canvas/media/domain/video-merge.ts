import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

export type CanvasVideoMergeItem = {
    id: string;
    title: string;
    storageKey?: string;
    content?: string;
    previewContent?: string;
    durationMs?: number;
    width?: number;
    height?: number;
    position: { x: number; y: number };
};

const MIN_MERGE_VIDEO_COUNT = 2;
const MAX_MERGE_VIDEO_COUNT = 12;

const MIN_FFMPEG_TIMEOUT_MS = 45_000;
const MAX_FFMPEG_TIMEOUT_MS = 300_000;
const MAX_MERGE_WIDTH = 1280;
const MAX_MERGE_HEIGHT = 1280;

export function isMergeableVideoNode(node: CanvasNodeData): boolean {
    return (
        node.type === CanvasNodeType.Video &&
        Boolean(node.metadata?.storageKey?.trim() || node.metadata?.content?.trim()) &&
        node.metadata?.status !== "loading" &&
        node.metadata?.status !== "stopping"
    );
}

/** 按画布空间顺序（同排容差 120px 按从上到下、从左到右）生成多视频默认拼接顺序。 */
export function sortVideoNodesForMerge(nodes: readonly CanvasNodeData[]): CanvasVideoMergeItem[] {
    const ROW_TOLERANCE_PX = 120;
    const valid = nodes.filter(isMergeableVideoNode);
    const sorted = [...valid].sort((left, right) => {
        if (Math.abs(left.position.y - right.position.y) > ROW_TOLERANCE_PX) {
            return left.position.y - right.position.y;
        }
        return left.position.x - right.position.x;
    });
    return sorted.map((node) => ({
        id: node.id,
        title: node.title?.trim() || "未命名视频",
        storageKey: node.metadata?.storageKey,
        content: node.metadata?.content,
        previewContent: node.metadata?.previewContent,
        durationMs: node.metadata?.durationMs,
        width: node.metadata?.naturalWidth,
        height: node.metadata?.naturalHeight,
        position: { x: node.position.x, y: node.position.y },
    }));
}

export function reorderMergeItems(items: readonly CanvasVideoMergeItem[], fromIndex: number, toIndex: number): CanvasVideoMergeItem[] {
    if (fromIndex === toIndex || fromIndex < 0 || toIndex < 0 || fromIndex >= items.length || toIndex >= items.length) {
        return [...items];
    }
    const next = [...items];
    const [moved] = next.splice(fromIndex, 1);
    if (!moved) return [...items];
    next.splice(toIndex, 0, moved);
    return next;
}

export function validateMergeItems(items: readonly CanvasVideoMergeItem[]): string | null {
    if (items.length < MIN_MERGE_VIDEO_COUNT) {
        return `至少需要选择 ${MIN_MERGE_VIDEO_COUNT} 个有效视频节点才能拼接`;
    }
    if (items.length > MAX_MERGE_VIDEO_COUNT) {
        return `单次最多支持拼接 ${MAX_MERGE_VIDEO_COUNT} 个视频节点`;
    }
    if (items.some((item) => !item.storageKey?.trim() && !item.content?.trim())) {
        return "所选视频中存在缺少原件地址的节点，无法拼接";
    }
    return null;
}

function toEven(value: number, fallback: number): number {
    const rounded = Math.max(2, Math.round(Number.isFinite(value) && value > 0 ? value : fallback));
    return rounded % 2 === 0 ? rounded : rounded - 1;
}

/** 根据首段视频分辨率推导安全偶数输出宽高，限制最大边防浏览器 WASM 内存溢出。 */
export function resolveVideoMergeOutputDimensions(items: readonly CanvasVideoMergeItem[]): { width: number; height: number } {
    const first = items.find((item) => item.width && item.height && item.width > 0 && item.height > 0);
    const rawW = first?.width ?? 1280;
    const rawH = first?.height ?? 720;
    const scale = Math.min(1, MAX_MERGE_WIDTH / Math.max(1, rawW), MAX_MERGE_HEIGHT / Math.max(1, rawH));
    return {
        width: toEven(rawW * scale, 1280),
        height: toEven(rawH * scale, 720),
    };
}

/** 按视频总时长估算 FFmpeg WASM 动态超时熔断阈值（45s–300s），避免异常编码视频永久挂死。 */
export function resolveFfmpegOperationTimeoutMs(totalDurationMs?: number): number {
    const durationSec = totalDurationMs && Number.isFinite(totalDurationMs) && totalDurationMs > 0 ? totalDurationMs / 1000 : 15;
    const estimated = Math.round(durationSec * 4000 + 30_000);
    return Math.max(MIN_FFMPEG_TIMEOUT_MS, Math.min(MAX_FFMPEG_TIMEOUT_MS, estimated));
}
