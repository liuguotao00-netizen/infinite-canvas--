import { expect, test } from "vitest";
import {
    AUDIO_WAVEFORM_BARS,
    computeWaveformPeaks,
    createFallbackWaveform,
    isCurrentWaveform,
} from "./audio-waveform";

function mockBuffer(channels: Float32Array[]) {
    return {
        numberOfChannels: channels.length,
        length: channels[0]?.length ?? 0,
        getChannelData: (channel: number) => channels[channel],
    };
}

test("从解码采样提取归一化波形，动态包络可反映前后段能量差异", () => {
    const sampleRate = 44_100;
    const length = sampleRate * 2;
    const left = new Float32Array(length);
    const right = new Float32Array(length);
    for (let index = 0; index < length; index++) {
        const envelope = index < length / 2 ? index / (length / 2) : 1 - (index - length / 2) / (length / 2);
        const wave = Math.sin((index * 440 * 2 * Math.PI) / sampleRate);
        left[index] = wave * envelope;
        right[index] = wave * envelope * 0.8;
    }
    const peaks = computeWaveformPeaks(mockBuffer([left, right]), AUDIO_WAVEFORM_BARS);
    expect(peaks).toHaveLength(AUDIO_WAVEFORM_BARS);
    expect(Math.max(...peaks)).toBe(1);
    expect(Math.min(...peaks)).toBeGreaterThanOrEqual(0);
    expect(peaks[Math.floor(AUDIO_WAVEFORM_BARS / 2) - 1]).toBeGreaterThan(peaks[1]);
});

test("静音与空缓冲返回全零波形；占位波形稳定且范围有效", () => {
    const silent = computeWaveformPeaks(mockBuffer([new Float32Array(44_100)]), AUDIO_WAVEFORM_BARS);
    expect(silent).toEqual(Array(AUDIO_WAVEFORM_BARS).fill(0));
    const empty = computeWaveformPeaks({ numberOfChannels: 1, length: 0, getChannelData: () => new Float32Array(0) }, AUDIO_WAVEFORM_BARS);
    expect(empty).toEqual(Array(AUDIO_WAVEFORM_BARS).fill(0));
    const first = createFallbackWaveform("audio-node", AUDIO_WAVEFORM_BARS);
    expect(first).toEqual(createFallbackWaveform("audio-node", AUDIO_WAVEFORM_BARS));
    expect(first).toHaveLength(AUDIO_WAVEFORM_BARS);
    expect(first.every((value) => value >= 0 && value <= 1)).toBe(true);
});

test("仅版本匹配且完整合法的缓存波形可直接复用", () => {
    const valid = Array(AUDIO_WAVEFORM_BARS).fill(0.5);
    expect(isCurrentWaveform(valid, 2)).toBe(true);
    expect(isCurrentWaveform(valid, 1)).toBe(false);
    expect(isCurrentWaveform(valid.slice(0, 10), 2)).toBe(false);
    expect(isCurrentWaveform([...valid.slice(0, 63), 1.5], 2)).toBe(false);
    expect(isCurrentWaveform(undefined, 2)).toBe(false);
});
