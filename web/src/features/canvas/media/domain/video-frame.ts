import type { CanvasNodeData } from "@/shared/types/canvas";

export type VideoFramePosition = "first" | "last" | "current";

export const MAX_VIDEO_FRAME_COUNT = 30;
const VIDEO_FRAME_NODE_MAX_SIZE = { width: 420, height: 420 } as const;

const LAST_FRAME_EPSILON_MS = 1;
const FRAME_NODE_GAP = 24;
const FRAME_NODE_OFFSET = 96;
const FRAME_GRID_MAX_COLUMNS = 3;

/** 统一把时间点收敛到 [0, duration-1ms] 并按毫秒去重排序；时长未知时返回空数组。 */
export function normalizeVideoFrameTimes(timesMs: readonly number[], durationMs: number): number[] {
    if (!Number.isFinite(durationMs) || durationMs <= 0) return [];
    const lastFrameMs = Math.max(0, Math.round(durationMs) - LAST_FRAME_EPSILON_MS);
    const normalized = timesMs
        .filter((value) => typeof value === "number" && Number.isFinite(value) && value >= 0)
        .map((value) => Math.min(lastFrameMs, Math.max(0, Math.round(value))));
    return Array.from(new Set(normalized)).sort((left, right) => left - right);
}

/**
 * 多帧提取纯规划：校验原始时间点合法性（有限非负数）、边界收敛、毫秒去重排序与单次上限。
 * durationMs 缺失时只做合法性校验与整数化去重，实际边界由视频适配器在读取时长后收敛。
 */
export function planVideoFrameExtraction(timesMs: readonly number[], options: { durationMs?: number; maxFrames?: number } = {}): number[] {
    if (!Array.isArray(timesMs) || !timesMs.length) throw new Error("请至少选择一个时间点");
    if (options.durationMs !== undefined && (!Number.isFinite(options.durationMs) || options.durationMs <= 0)) throw new Error("无法确定视频时长");
    for (const value of timesMs) {
        if (typeof value !== "number" || !Number.isFinite(value) || value < 0) throw new Error("视频时间点必须是有效的非负数值");
    }
    const maxFrames = options.maxFrames ?? MAX_VIDEO_FRAME_COUNT;
    if (!Number.isSafeInteger(maxFrames) || maxFrames <= 0) throw new Error("视频帧数上限无效");
    const normalized = options.durationMs === undefined
        ? Array.from(new Set(timesMs.map((value) => Math.round(value)))).sort((left, right) => left - right)
        : normalizeVideoFrameTimes(timesMs, options.durationMs);
    if (!normalized.length) throw new Error("请至少选择一个有效时间点");
    if (normalized.length > maxFrames) throw new Error(`单次最多提取 ${maxFrames} 帧，请减少时间点或分批提取`);
    return normalized;
}

export function clampVideoFrameTime(timeMs: number, durationMs: number) {
    if (!Number.isFinite(durationMs) || durationMs <= 0) throw new Error("无法确定视频时长");
    const lastFrameMs = Math.max(0, Math.round(durationMs) - LAST_FRAME_EPSILON_MS);
    const value = Number.isFinite(timeMs) ? Math.round(timeMs) : 0;
    return Math.min(lastFrameMs, Math.max(0, value));
}

/** 首帧/尾帧/当前帧统一时间解析：尾帧保留 1ms 安全边界，当前帧缺播放位置时直接拒绝。 */
export function resolveVideoFramePositionTime(position: VideoFramePosition, currentTimeMs: number | undefined, durationMs: number) {
    if (!Number.isFinite(durationMs) || durationMs <= 0) throw new Error("无法确定视频时长");
    if (position === "first") return 0;
    if (position === "last") return Math.max(0, Math.round(durationMs) - LAST_FRAME_EPSILON_MS);
    if (currentTimeMs === undefined || !Number.isFinite(currentTimeMs) || currentTimeMs < 0) throw new Error("无法获取当前播放位置");
    return clampVideoFrameTime(currentTimeMs, durationMs);
}

export function formatVideoFrameTime(timeMs: number) {
    const totalMs = Math.max(0, Math.round(Number.isFinite(timeMs) ? timeMs : 0));
    const hours = Math.floor(totalMs / 3_600_000);
    const minutes = Math.floor((totalMs % 3_600_000) / 60_000);
    const seconds = Math.floor((totalMs % 60_000) / 1000);
    const milliseconds = totalMs % 1000;
    const base = `${String(minutes).padStart(2, "0")}:${String(seconds).padStart(2, "0")}.${String(milliseconds).padStart(3, "0")}`;
    return hours > 0 ? `${hours}:${base}` : base;
}

function fitVideoFrameNodeSize(width: number, height: number, maxSize = VIDEO_FRAME_NODE_MAX_SIZE) {
    const safeWidth = Math.max(1, Number.isFinite(width) ? width : 1);
    const safeHeight = Math.max(1, Number.isFinite(height) ? height : 1);
    const scale = Math.min(1, maxSize.width / safeWidth, maxSize.height / safeHeight);
    return { width: safeWidth * scale, height: safeHeight * scale };
}

/** 多帧结果按源节点右侧三列网格排布，每格居中对齐，保证整组节点一次提交到画布。 */
export function planVideoFrameGridLayout(
    source: Pick<CanvasNodeData, "position" | "width" | "height">,
    frames: ReadonlyArray<{ width: number; height: number }>,
) {
    if (!frames.length) return [];
    const sizes = frames.map((frame) => fitVideoFrameNodeSize(frame.width, frame.height));
    const cellWidth = Math.max(...sizes.map((size) => size.width));
    const cellHeight = Math.max(...sizes.map((size) => size.height));
    const columns = Math.min(FRAME_GRID_MAX_COLUMNS, Math.max(1, Math.ceil(Math.sqrt(frames.length))));
    const startX = source.position.x + source.width + FRAME_NODE_OFFSET;
    return sizes.map((size, index) => {
        const column = index % columns;
        const row = Math.floor(index / columns);
        return {
            width: size.width,
            height: size.height,
            position: {
                x: startX + column * (cellWidth + FRAME_NODE_GAP) + (cellWidth - size.width) / 2,
                y: source.position.y + row * (cellHeight + FRAME_NODE_GAP) + (cellHeight - size.height) / 2,
            },
        };
    });
}
