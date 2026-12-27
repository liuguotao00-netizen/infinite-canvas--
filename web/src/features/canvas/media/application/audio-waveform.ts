import type { CanvasNodeMetadata } from "@/shared/types/canvas";
import { AUDIO_WAVEFORM_BARS, AUDIO_WAVEFORM_VERSION, isCurrentWaveform } from "../domain/audio-waveform";

export type AudioWaveformSource = {
    key: string;
    url: string;
    storageKey?: string;
    content?: string;
    mimeType?: string;
};

export type AudioWaveformResult = { peaks: number[]; durationMs?: number };

/** 每个会话缓存的有界波形条数：LRU 淘汰，避免长时间编辑大量音频后缓存无限增长。 */
export const AUDIO_WAVEFORM_CACHE_LIMIT = 32;

/** Web Audio 解码抽样由适配器实现；应用服务只负责契约校验、缓存与并发收敛。 */
export interface AudioWaveformPort {
    decode(source: AudioWaveformSource, signal?: AbortSignal): Promise<AudioWaveformResult>;
}

type PendingDecode = {
    job: Promise<AudioWaveformResult>;
    controller: AbortController;
    waiters: number;
};

function abortError(signal: AbortSignal): Error {
    if (signal.reason instanceof Error) return signal.reason;
    const error = new Error("音频波形解码已取消");
    error.name = "AbortError";
    return error;
}

/** 只取消当前调用方等待，不取消仍被其他调用方共享的解码任务。 */
function waitWithSignal<T>(job: Promise<T>, signal?: AbortSignal): Promise<T> {
    if (!signal) return job;
    if (signal.aborted) return Promise.reject(abortError(signal));
    return new Promise<T>((resolve, reject) => {
        const onAbort = () => reject(abortError(signal));
        signal.addEventListener("abort", onAbort, { once: true });
        job.then(
            (value) => {
                signal.removeEventListener("abort", onAbort);
                resolve(value);
            },
            (error: unknown) => {
                signal.removeEventListener("abort", onAbort);
                reject(error);
            },
        );
    });
}

/**
 * 波形应用服务：按会话实例持有有界 LRU 内存缓存，不建立模块级全局缓存或影子文档。
 * 节点已有当前版本波形时直接复用；同一来源的并发请求合并为一次解码；
 * 单个调用方取消只结束自己的等待，最后一个等待方取消时才中止底层解码。
 */
export function createAudioWaveformService(port: AudioWaveformPort) {
    const cache = new Map<string, AudioWaveformResult>();
    const pending = new Map<string, PendingDecode>();

    function cached(key: string): AudioWaveformResult | undefined {
        const value = cache.get(key);
        if (!value) return undefined;
        cache.delete(key);
        cache.set(key, value);
        return value;
    }

    function cacheResult(key: string, value: AudioWaveformResult) {
        cache.delete(key);
        cache.set(key, value);
        while (cache.size > AUDIO_WAVEFORM_CACHE_LIMIT) {
            const oldest = cache.keys().next().value;
            if (oldest === undefined) break;
            cache.delete(oldest);
        }
    }

    function fromMetadata(metadata?: CanvasNodeMetadata): AudioWaveformResult | null {
        if (!isCurrentWaveform(metadata?.waveform, metadata?.waveformVersion)) return null;
        const durationMs = metadata?.durationMs && Number.isFinite(metadata.durationMs) && metadata.durationMs > 0 ? Math.round(metadata.durationMs) : undefined;
        return { peaks: metadata.waveform.slice(), ...(durationMs ? { durationMs } : {}) };
    }

    async function awaitEntry(key: string, entry: PendingDecode, signal?: AbortSignal): Promise<AudioWaveformResult> {
        entry.waiters += 1;
        try {
            const result = await waitWithSignal(entry.job, signal);
            signal?.throwIfAborted();
            return result;
        } finally {
            entry.waiters -= 1;
            if (entry.waiters <= 0 && pending.get(key) === entry) {
                pending.delete(key);
                if (signal?.aborted) entry.controller.abort();
            }
        }
    }

    async function load(source: AudioWaveformSource, metadata?: CanvasNodeMetadata, signal?: AbortSignal): Promise<AudioWaveformResult> {
        signal?.throwIfAborted();
        const stored = fromMetadata(metadata);
        if (stored) return stored;
        const hit = cached(source.key);
        if (hit) return hit;
        const existing = pending.get(source.key);
        if (existing) return awaitEntry(source.key, existing, signal);
        const controller = new AbortController();
        const entry: PendingDecode = { job: Promise.resolve({ peaks: [] }), controller, waiters: 0 };
        entry.job = port
            .decode(source, controller.signal)
            .then((result) => {
                if (!isCurrentWaveform(result.peaks, AUDIO_WAVEFORM_VERSION)) throw new Error("音频波形数据无效");
                const durationMs = result.durationMs !== undefined && Number.isFinite(result.durationMs) && result.durationMs > 0 ? Math.round(result.durationMs) : undefined;
                const normalized: AudioWaveformResult = { peaks: result.peaks.slice(0, AUDIO_WAVEFORM_BARS), ...(durationMs ? { durationMs } : {}) };
                if (!controller.signal.aborted) cacheResult(source.key, normalized);
                return normalized;
            })
            .finally(() => {
                if (pending.get(source.key) === entry) pending.delete(source.key);
            });
        pending.set(source.key, entry);
        return awaitEntry(source.key, entry, signal);
    }

    return { load };
}

export type AudioWaveformService = ReturnType<typeof createAudioWaveformService>;
