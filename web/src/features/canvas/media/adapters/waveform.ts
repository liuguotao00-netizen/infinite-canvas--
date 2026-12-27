import { requestResponse } from "@/shared/api/client";
import { getMediaBlob } from "@/shared/media/file-storage";
import { AUDIO_WAVEFORM_BARS, computeWaveformPeaks } from "../domain/audio-waveform";
import type { AudioWaveformPort, AudioWaveformResult, AudioWaveformSource } from "../application/audio-waveform";

function audioContextConstructor(): typeof AudioContext | undefined {
    if (typeof window === "undefined") return undefined;
    const candidate = window.AudioContext || (window as typeof window & { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    return candidate;
}

async function readAudioBytes(source: AudioWaveformSource, signal?: AbortSignal): Promise<ArrayBuffer> {
    signal?.throwIfAborted();
    if (source.storageKey) {
        try {
            const blob = await getMediaBlob(source.storageKey);
            if (blob) {
                signal?.throwIfAborted();
                return await blob.arrayBuffer();
            }
        } catch (error) {
            if (signal?.aborted) throw error;
        }
    }
    const url = source.url || source.content || "";
    if (!url) throw new Error("缺少音频播放地址");
    const response = await requestResponse(url, { signal });
    if (!response.ok) throw new Error(`音频读取失败（${response.status}）`);
    return response.arrayBuffer();
}

/** Web Audio 解码与抽样适配器：解码上下文用完立即关闭，纯计算由领域函数完成。 */
export function createBrowserAudioWaveformPort(): AudioWaveformPort {
    return {
        async decode(source, signal): Promise<AudioWaveformResult> {
            signal?.throwIfAborted();
            const bytes = await readAudioBytes(source, signal);
            signal?.throwIfAborted();
            const AudioContextClass = audioContextConstructor();
            if (!AudioContextClass) throw new Error("当前环境不支持 Web Audio API");
            const context = new AudioContextClass();
            try {
                const buffer = await new Promise<AudioBuffer>((resolve, reject) => {
                    try {
                        context.decodeAudioData(bytes.slice(0), resolve, reject);
                    } catch (error) {
                        reject(error);
                    }
                });
                signal?.throwIfAborted();
                const peaks = computeWaveformPeaks(buffer, AUDIO_WAVEFORM_BARS);
                const durationMs = Number.isFinite(buffer.duration) && buffer.duration > 0 ? Math.round(buffer.duration * 1000) : undefined;
                return { peaks, ...(durationMs ? { durationMs } : {}) };
            } finally {
                if (typeof context.close === "function") await context.close().catch(() => undefined);
            }
        },
    };
}
