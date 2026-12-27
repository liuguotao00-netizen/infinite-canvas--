type AudioPlaybackPhase = "idle" | "loading" | "playing" | "paused" | "ended" | "error";

export type AudioPlaybackSnapshot = {
    nodeId: string | null;
    phase: AudioPlaybackPhase;
    currentTimeMs: number;
    durationMs: number;
    error?: string;
};

/** 播放只认原件标识与已解析的目标地址；previewContent 不得作为音频源进入这里。 */
export type AudioPlaybackSource = {
    nodeId: string;
    url: string;
    storageKey?: string;
    content?: string;
    mimeType?: string;
    durationMs?: number;
};

export function emptyAudioPlaybackSnapshot(nodeId: string): AudioPlaybackSnapshot {
    return { nodeId, phase: "idle", currentTimeMs: 0, durationMs: 0 };
}

export function sameAudioPlaybackSource(left: AudioPlaybackSource, right: AudioPlaybackSource) {
    if (left.nodeId !== right.nodeId || left.mimeType !== right.mimeType) return false;
    // storageKey 代表不可变原件，解析地址会随签名刷新变化，不应因此重载播放。
    if (left.storageKey || right.storageKey) return left.storageKey === right.storageKey;
    return left.content === right.content && left.url === right.url;
}

export function audioPlaybackSnapshotEqual(left: AudioPlaybackSnapshot, right: AudioPlaybackSnapshot) {
    return left.phase === right.phase && left.currentTimeMs === right.currentTimeMs && left.durationMs === right.durationMs && left.error === right.error;
}

export function clampAudioTimeMs(timeMs: number, durationMs: number) {
    const safeDuration = Math.max(0, Number.isFinite(durationMs) ? durationMs : 0);
    const safeTime = Math.max(0, Number.isFinite(timeMs) ? timeMs : 0);
    return safeDuration > 0 ? Math.min(safeDuration, safeTime) : safeTime;
}

/** 波形播放器时间显示：mm:ss（超过一小时显示 h:mm:ss）。 */
export function formatAudioPlaybackTime(timeMs: number) {
    const totalSeconds = Math.max(0, Math.floor((Number.isFinite(timeMs) ? timeMs : 0) / 1000));
    const hours = Math.floor(totalSeconds / 3600);
    const minutes = Math.floor((totalSeconds % 3600) / 60);
    const seconds = totalSeconds % 60;
    const pad = (value: number) => value.toString().padStart(2, "0");
    return hours > 0 ? `${hours}:${pad(minutes)}:${pad(seconds)}` : `${pad(minutes)}:${pad(seconds)}`;
}
