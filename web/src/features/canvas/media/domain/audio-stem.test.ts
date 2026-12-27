import { expect, test } from "vitest";
import {
    audioStemSelectionStems,
    audioStemSourceIdentity,
    evaluateAudioStemCapability,
    type SeparationResult,
    type StereoStem,
} from "./audio-stem";
import { encodeAudioStemWav, mixAudioStem } from "./audio-stem-wav";

const stereo = (values: number[]): StereoStem => ({ left: new Float32Array(values), right: new Float32Array(values.map((value) => -value)) });

test("人声直接取推理音轨，伴奏混合三轨且不修改原结果", () => {
    const result: SeparationResult = {
        vocals: stereo([0.1, 0.2]),
        drums: stereo([0.2, 0.3]),
        bass: stereo([0.1, 0.4]),
        other: stereo([0.3, 0.5]),
    };
    expect(mixAudioStem(result, "vocals")).toBe(result.vocals);
    const mix = mixAudioStem(result, "instrumental");
    expect(mix.left[0]).toBeCloseTo(0.6);
    expect(mix.right[1]).toBeCloseTo(-1.2);
    expect(result.drums.left[0]).toBeCloseTo(0.2);
    expect(() => mixAudioStem({ ...result, bass: stereo([]) }, "instrumental")).toThrow("声道长度");
});

test("输出标准双声道 44.1kHz 16-bit PCM WAV，过载整体衰减且不放大低电平", () => {
    const bytes = encodeAudioStemWav(stereo([2, 1, 0]));
    const view = new DataView(bytes.buffer);
    expect(new TextDecoder().decode(bytes.slice(0, 4))).toBe("RIFF");
    expect(view.getUint32(4, true)).toBe(bytes.byteLength - 8);
    expect(view.getUint16(22, true)).toBe(2);
    expect(view.getUint32(24, true)).toBe(44_100);
    expect(view.getUint16(34, true)).toBe(16);
    expect(view.getUint32(40, true)).toBe(12);
    expect(view.getInt16(44, true)).toBe(Math.round(0.95 * 32767));
    expect(view.getInt16(46, true)).toBe(Math.round(-0.95 * 32768));
    expect(view.getInt16(48, true)).toBe(Math.round(0.475 * 32767));
    const quiet = new DataView(encodeAudioStemWav(stereo([0.001])).buffer);
    expect(quiet.getInt16(44, true)).toBe(33);
    expect(() => encodeAudioStemWav(stereo([]))).toThrow();
    expect(() => encodeAudioStemWav(stereo([Number.NaN]))).toThrow();
    expect(() => encodeAudioStemWav({ left: new Float32Array(2), right: new Float32Array(1) })).toThrow();
});

test("能力判定按顺序给出明确不可用原因", () => {
    const ok = { secureContext: true, subtleCrypto: true, worker: true, audioContext: true, offlineAudioContext: true, webAssembly: true };
    expect(evaluateAudioStemCapability(ok)).toEqual({ available: true });
    expect(evaluateAudioStemCapability({ ...ok, secureContext: false })).toMatchObject({ available: false, reason: expect.stringContaining("HTTPS") });
    expect(evaluateAudioStemCapability({ ...ok, subtleCrypto: false })).toMatchObject({ available: false, reason: expect.stringContaining("完整性") });
    expect(evaluateAudioStemCapability({ ...ok, worker: false })).toMatchObject({ available: false, reason: expect.stringContaining("Worker") });
    expect(evaluateAudioStemCapability({ ...ok, audioContext: false })).toMatchObject({ available: false, reason: expect.stringContaining("Web Audio") });
    expect(evaluateAudioStemCapability({ ...ok, webAssembly: false })).toMatchObject({ available: false, reason: expect.stringContaining("WebAssembly") });
    expect(evaluateAudioStemCapability({ ...ok, modelUrlError: "分离模型下载源必须使用 HTTPS" })).toEqual({ available: false, reason: "分离模型下载源必须使用 HTTPS" });
});

test("来源身份包含 storageKey 与临时地址，选择映射保留双轨顺序", () => {
    expect(audioStemSourceIdentity({ storageKey: "resource:a", content: "blob:1" })).not.toBe(audioStemSourceIdentity({ storageKey: "resource:a", content: "blob:2" }));
    expect(audioStemSourceIdentity({ storageKey: "resource:a" })).toBe(audioStemSourceIdentity({ storageKey: "resource:a", content: "" }));
    expect(audioStemSelectionStems("both")).toEqual(["vocals", "instrumental"]);
    expect(audioStemSelectionStems("vocals")).toEqual(["vocals"]);
    expect(audioStemSelectionStems("instrumental")).toEqual(["instrumental"]);
});
