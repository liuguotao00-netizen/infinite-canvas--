import { getActiveUserScope } from "@/shared/lib/user-scope";

/** 单实例视频播放进度记忆上限（LRU 淘汰最久未读/写条目）。 */
const PLAYBACK_TIME_CACHE_LIMIT = 128;

const videoTimeByKey = new Map<string, number>();

function playbackMemoryKey(nodeId: string, sourceKey: string): string {
    if (!nodeId || !sourceKey) return "";
    return `${getActiveUserScope()}:${nodeId}:${sourceKey}`;
}

function trimPlaybackTimeCache() {
    while (videoTimeByKey.size > PLAYBACK_TIME_CACHE_LIMIT) {
        const oldest = videoTimeByKey.keys().next().value;
        if (!oldest) break;
        videoTimeByKey.delete(oldest);
    }
}

/**
 * 记住视频节点卸载/切换前的播放进度（按当前账号隔离 + LRU 128 条上限）。
 * 传入 <= 0 或非有限数时清理该条记录，避免无效零值占用 LRU 槽位。
 */
export function rememberCanvasVideoTime(nodeId: string, sourceKey: string, seconds: number): void {
    const key = playbackMemoryKey(nodeId, sourceKey);
    if (!key || !Number.isFinite(seconds)) return;
    if (seconds <= 0) {
        videoTimeByKey.delete(key);
        return;
    }
    videoTimeByKey.delete(key);
    videoTimeByKey.set(key, seconds);
    trimPlaybackTimeCache();
}

/** 读取视频节点上次记住的播放秒数；命中后刷新 LRU 顺序，未命中返回 0。 */
export function readCanvasVideoTime(nodeId: string, sourceKey: string): number {
    const key = playbackMemoryKey(nodeId, sourceKey);
    if (!key) return 0;
    const saved = videoTimeByKey.get(key);
    if (saved === undefined) return 0;
    videoTimeByKey.delete(key);
    videoTimeByKey.set(key, saved);
    return saved;
}

/** 登出、切号或页面卸载时清空全部视频播放进度记忆，防止跨账号残留。 */
export function clearCanvasVideoTimeCache(): void {
    videoTimeByKey.clear();
}
