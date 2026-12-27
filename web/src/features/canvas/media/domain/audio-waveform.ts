/** 波形固定柱数：与影策元数据契约保持一致，节点只消费完整这一组柱高。 */
export const AUDIO_WAVEFORM_BARS = 64;
export const AUDIO_WAVEFORM_VERSION = 2;

type WaveformBufferLike = {
    numberOfChannels: number;
    length: number;
    getChannelData(channel: number): Float32Array;
};

/**
 * 从已解码 PCM 采样提取归一化波形峰值（静音为 0，有声范围 0.05 ~ 1.0）。
 * RMS 反映持续响度、Peak 捕捉瞬态；非线性展开压低底噪，便于在节点卡片上呈现真实声波轮廓。
 */
export function computeWaveformPeaks(buffer: WaveformBufferLike, barCount = AUDIO_WAVEFORM_BARS): number[] {
    if (barCount <= 0) return [];
    const length = buffer.length;
    if (length === 0) return Array(barCount).fill(0);
    const channelCount = buffer.numberOfChannels;
    const c0 = buffer.getChannelData(0);
    const c1 = channelCount > 1 ? buffer.getChannelData(1) : null;
    const blockSize = Math.max(1, Math.floor(length / barCount));
    const rawPeaks: number[] = [];

    for (let i = 0; i < barCount; i++) {
        const start = i * blockSize;
        const end = Math.min(start + blockSize, length);
        if (start >= length) {
            rawPeaks.push(0);
            continue;
        }
        let peak = 0;
        let sumSquares = 0;
        let sampleCount = 0;
        const step = Math.max(1, Math.floor((end - start) / 2000));
        for (let j = start; j < end; j += step) {
            const value = c1 ? (Math.abs(c0[j]) + Math.abs(c1[j])) * 0.5 : Math.abs(c0[j]);
            if (value > peak) peak = value;
            sumSquares += value * value;
            sampleCount++;
        }
        const rms = sampleCount > 0 ? Math.sqrt(sumSquares / sampleCount) : 0;
        rawPeaks.push(peak * 0.35 + rms * 0.65);
    }

    const maxPeak = Math.max(...rawPeaks, 0.0001);
    return rawPeaks.map((value) => {
        const ratio = value / maxPeak;
        const powered = Math.pow(Math.max(0, ratio), 1.8);
        if (powered < 0.015) return 0;
        return Math.round((0.05 + 0.95 * powered) * 1000) / 1000;
    });
}

/** 真实波形尚未解码时的稳定占位波，解码完成后由真实峰值替换。 */
export function createFallbackWaveform(seed: string, barCount = AUDIO_WAVEFORM_BARS): number[] {
    let hash = 2166136261;
    for (let index = 0; index < seed.length; index += 1) {
        hash ^= seed.charCodeAt(index);
        hash = Math.imul(hash, 16777619);
    }
    return Array.from({ length: barCount }, (_, index) => {
        hash = Math.imul(hash ^ index, 16777619);
        const normalized = ((hash >>> 0) % 100) / 100;
        if (normalized < 0.25) return 0;
        return 0.15 + normalized * 0.75;
    });
}

/** 仅版本与柱数都匹配当前契约的缓存波形才可直接复用，其余必须重新抽样。 */
export function isCurrentWaveform(waveform: number[] | undefined, version: number | undefined): waveform is number[] {
    return (
        version === AUDIO_WAVEFORM_VERSION &&
        Array.isArray(waveform) &&
        waveform.length === AUDIO_WAVEFORM_BARS &&
        waveform.every((value) => typeof value === "number" && Number.isFinite(value) && value >= 0 && value <= 1)
    );
}
