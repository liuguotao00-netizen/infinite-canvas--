import {
    audioPlaybackSnapshotEqual,
    clampAudioTimeMs,
    emptyAudioPlaybackSnapshot,
    sameAudioPlaybackSource,
    type AudioPlaybackSnapshot,
    type AudioPlaybackSource,
} from "../domain/audio-playback";

export type AudioPlaybackChannelEvent =
    | { type: "loaded"; durationMs: number }
    | { type: "time"; currentTimeMs: number }
    | { type: "playing" }
    | { type: "paused" }
    | { type: "ended"; durationMs: number }
    | { type: "error"; message: string };

/** 单例音频通道端口：浏览器适配器用一个 HTMLAudioElement 实现，测试可注入假通道。 */
export interface AudioPlaybackChannelPort {
    subscribe(listener: (event: AudioPlaybackChannelEvent) => void): () => void;
    load(url: string): void;
    play(): Promise<void>;
    pause(): void;
    stop(): void;
    seek(timeMs: number): void;
    currentTimeMs(): number;
}

function mediaErrorMessage(error: unknown) {
    if (error instanceof Error && error.message.trim()) return error.message;
    return "音频播放失败";
}

function isAbortError(error: unknown) {
    return typeof error === "object" && error !== null && (error as { name?: unknown }).name === "AbortError";
}

/**
 * 画布播放仲裁：
 * - 每个项目会话只装配一个服务实例和一个音频通道，同一时间只允许一个音频或视频继续播放；
 * - 音频播放/跳转前暂停全部已登记的视频元素，视频开始播放时释放正在播放的音频；
 * - 快照按节点订阅，未激活节点保持 idle，不建立第二文档 Store。
 */
export function createAudioPlaybackService(channel: AudioPlaybackChannelPort) {
    const snapshots = new Map<string, AudioPlaybackSnapshot>();
    const listeners = new Map<string, Set<() => void>>();
    const externalPauseHandlers = new Map<string, () => void>();
    let activeSource: AudioPlaybackSource | null = null;
    let activeOwner: string | null = null;
    let generation = 0;
    let pendingSeekMs: number | null = null;
    let autoplayToken: number | null = null;
    let loaded = false;

    const audioOwner = (nodeId: string) => `audio:${nodeId}`;

    function getSnapshot(nodeId: string): AudioPlaybackSnapshot {
        const existing = snapshots.get(nodeId);
        if (existing) return existing;
        const snapshot = emptyAudioPlaybackSnapshot(nodeId);
        snapshots.set(nodeId, snapshot);
        return snapshot;
    }

    function update(nodeId: string, patch: Partial<AudioPlaybackSnapshot>) {
        const previous = getSnapshot(nodeId);
        const next: AudioPlaybackSnapshot = { ...previous, ...patch, nodeId };
        if (audioPlaybackSnapshotEqual(previous, next)) return;
        snapshots.set(nodeId, next);
        listeners.get(nodeId)?.forEach((listener) => listener());
    }

    function subscribe(nodeId: string, listener: () => void) {
        let nodeListeners = listeners.get(nodeId);
        if (!nodeListeners) {
            nodeListeners = new Set();
            listeners.set(nodeId, nodeListeners);
        }
        nodeListeners.add(listener);
        return () => {
            nodeListeners?.delete(listener);
            if (nodeListeners && nodeListeners.size === 0) listeners.delete(nodeId);
        };
    }

    function pauseExternal(exceptOwner?: string) {
        for (const [owner, pause] of [...externalPauseHandlers.entries()]) {
            if (owner === exceptOwner) continue;
            try {
                pause();
            } catch {
                // 单个视频元素卸载竞态不应阻断播放仲裁。
            }
        }
    }

    function releaseActiveAudio(resetSnapshot = true) {
        if (!activeSource) return;
        const source = activeSource;
        const previousDuration = getSnapshot(source.nodeId).durationMs || source.durationMs || 0;
        generation += 1;
        activeSource = null;
        pendingSeekMs = null;
        autoplayToken = null;
        loaded = false;
        channel.stop();
        if (resetSnapshot) update(source.nodeId, { phase: "idle", currentTimeMs: 0, durationMs: previousDuration, error: undefined });
    }

    const unsubscribeChannel = channel.subscribe((event) => {
        const source = activeSource;
        if (!source) return;
        const nodeId = source.nodeId;
        switch (event.type) {
            case "loaded": {
                loaded = true;
                if (pendingSeekMs !== null) {
                    const durationMs = Math.max(0, Math.round(event.durationMs || 0)) || source.durationMs || 0;
                    const nextTimeMs = clampAudioTimeMs(pendingSeekMs, durationMs);
                    pendingSeekMs = null;
                    try {
                        channel.seek(nextTimeMs);
                    } catch {
                        // 部分浏览器在元数据就绪边缘会拒绝 currentTime 赋值，保留快照时间即可。
                    }
                    const phase = autoplayToken === null ? "paused" : getSnapshot(nodeId).phase;
                    update(nodeId, { currentTimeMs: nextTimeMs, durationMs, ...(phase === "paused" || phase === "loading" ? { phase } : {}) });
                    return;
                }
                const durationMs = Math.max(0, Math.round(event.durationMs || 0)) || source.durationMs || 0;
                update(nodeId, { durationMs });
                return;
            }
            case "time":
                update(nodeId, { currentTimeMs: Math.max(0, Math.round(event.currentTimeMs)) });
                return;
            case "playing":
                // 加载中被暂停/取消后，迟到的 playing 事件不能把快照改回播放。
                if (autoplayToken === null && getSnapshot(nodeId).phase === "paused") return;
                loaded = true;
                activeOwner = audioOwner(nodeId);
                update(nodeId, { phase: "playing", error: undefined });
                return;
            case "paused":
                if (getSnapshot(nodeId).phase !== "ended") update(nodeId, { phase: "paused" });
                return;
            case "ended": {
                const durationMs = Math.max(0, Math.round(event.durationMs || 0)) || getSnapshot(nodeId).durationMs || source.durationMs || 0;
                if (activeOwner === audioOwner(nodeId)) activeOwner = null;
                update(nodeId, { phase: "ended", currentTimeMs: durationMs, durationMs });
                return;
            }
            case "error":
                update(nodeId, { phase: "error", error: event.message || "音频加载失败" });
                return;
            default:
                return;
        }
    });

    async function playActive(token: number) {
        const source = activeSource;
        if (!source || token !== generation) return;
        try {
            await channel.play();
            // 暂停或停止会清空 autoplayToken / 递增 generation；迟到完成不得覆盖取消后的状态。
            if (activeSource?.nodeId === source.nodeId && token === generation && autoplayToken === token) {
                update(source.nodeId, { phase: "playing", error: undefined });
            }
        } catch (error) {
            if (activeSource?.nodeId !== source.nodeId || token !== generation) return;
            if (isAbortError(error) && (getSnapshot(source.nodeId).phase === "paused" || autoplayToken === null)) return;
            update(source.nodeId, { phase: "error", error: mediaErrorMessage(error) });
        }
    }

    async function begin(source: AudioPlaybackSource, autoplay = true, seekTimeMs?: number) {
        if (!source.url) {
            if (activeSource) {
                releaseActiveAudio();
                if (activeOwner?.startsWith("audio:")) activeOwner = null;
            }
            update(source.nodeId, { phase: "error", error: "找不到音频原件", currentTimeMs: 0, durationMs: source.durationMs || 0 });
            return;
        }
        if (activeSource) releaseActiveAudio();
        pauseExternal();
        const token = ++generation;
        activeSource = source;
        activeOwner = audioOwner(source.nodeId);
        loaded = false;
        pendingSeekMs = seekTimeMs !== undefined ? clampAudioTimeMs(seekTimeMs, source.durationMs || 0) : null;
        autoplayToken = autoplay ? token : null;
        update(source.nodeId, {
            phase: "loading",
            currentTimeMs: pendingSeekMs ?? 0,
            durationMs: source.durationMs || 0,
            error: undefined,
        });
        try {
            channel.load(source.url);
        } catch (error) {
            if (token !== generation) return;
            update(source.nodeId, { phase: "error", error: mediaErrorMessage(error) });
            return;
        }
        if (autoplay && autoplayToken === token) await playActive(token);
    }

    async function toggle(source: AudioPlaybackSource) {
        const active = activeSource;
        const snapshot = getSnapshot(source.nodeId);
        if (active && sameAudioPlaybackSource(active, source)) {
            if (snapshot.phase === "playing") {
                autoplayToken = null;
                channel.pause();
                return;
            }
            if (snapshot.phase === "loading") {
                if (autoplayToken === null) {
                    autoplayToken = generation;
                    await playActive(generation);
                } else {
                    stop(source.nodeId);
                }
                return;
            }
            if (snapshot.phase === "paused" && loaded) {
                autoplayToken = generation;
                await playActive(generation);
                return;
            }
        }
        await begin(source, true);
    }

    function pause(nodeId?: string) {
        const source = activeSource;
        if (!source || (nodeId && source.nodeId !== nodeId)) return;
        autoplayToken = null;
        channel.pause();
        const snapshot = getSnapshot(source.nodeId);
        if (snapshot.phase === "playing" || snapshot.phase === "loading") update(source.nodeId, { phase: "paused" });
    }

    function stop(nodeId?: string) {
        const source = activeSource;
        if (!source || (nodeId && source.nodeId !== nodeId)) return;
        releaseActiveAudio();
        if (activeOwner === audioOwner(source.nodeId)) activeOwner = null;
    }

    async function seek(nodeId: string, timeMs: number, source?: AudioPlaybackSource) {
        if (!activeSource || activeSource.nodeId !== nodeId || (source && !sameAudioPlaybackSource(activeSource, source))) {
            if (source) {
                if (activeSource) releaseActiveAudio();
                await begin(source, false, timeMs);
            }
            return;
        }
        const snapshot = getSnapshot(nodeId);
        const durationMs = snapshot.durationMs || activeSource.durationMs || 0;
        const nextTimeMs = clampAudioTimeMs(timeMs, durationMs);
        if (!loaded || snapshot.phase === "loading") {
            pendingSeekMs = nextTimeMs;
            update(nodeId, { currentTimeMs: nextTimeMs });
            return;
        }
        try {
            channel.seek(nextTimeMs);
        } catch {
            return;
        }
        update(nodeId, snapshot.phase === "ended" ? { currentTimeMs: nextTimeMs, phase: "paused" } : { currentTimeMs: nextTimeMs });
    }

    function getCurrentTimeMs(nodeId: string): number {
        if (activeSource?.nodeId === nodeId && loaded) {
            return Math.max(0, Math.round(channel.currentTimeMs()));
        }
        return getSnapshot(nodeId).currentTimeMs;
    }

    /** 视频等外部播放元素登记暂停回调；开始播放前调用 claimExternal 抢占唯一播放权。 */
    function registerExternal(ownerId: string, pauseHandler: () => void) {
        externalPauseHandlers.set(ownerId, pauseHandler);
        return () => {
            if (externalPauseHandlers.get(ownerId) === pauseHandler) externalPauseHandlers.delete(ownerId);
            if (activeOwner === ownerId) activeOwner = null;
        };
    }

    function claimExternal(ownerId: string) {
        if (activeOwner === ownerId) return;
        if (activeSource) releaseActiveAudio();
        pauseExternal(ownerId);
        activeOwner = ownerId;
    }

    /** 判定画布音频通道是否正处于播放或加载起播状态（供视频悬停速览单源互斥）。 */
    function hasActiveAudio(): boolean {
        if (!activeSource) return false;
        const phase = getSnapshot(activeSource.nodeId).phase;
        return phase === "playing" || phase === "loading";
    }

    function dispose() {
        releaseActiveAudio();
        pauseExternal();
        activeOwner = null;
        externalPauseHandlers.clear();
        unsubscribeChannel();
    }

    return {
        getSnapshot,
        subscribe,
        toggle,
        pause,
        stop,
        seek,
        getCurrentTimeMs,
        hasActiveAudio,
        registerExternal,
        claimExternal,
        dispose,
    };
}

export type AudioPlaybackService = ReturnType<typeof createAudioPlaybackService>;
