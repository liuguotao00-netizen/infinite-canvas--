import { expect, test, vi } from "vitest";
import type { CanvasNodeMetadata } from "@/shared/types/canvas";
import { AUDIO_WAVEFORM_BARS } from "../domain/audio-waveform";
import { AUDIO_WAVEFORM_CACHE_LIMIT, createAudioWaveformService } from "./audio-waveform";

const source = { key: "resource:a", url: "/api/resources/a/file" };
const peaks = (value: number) => Array(AUDIO_WAVEFORM_BARS).fill(value);

test("已有当前版本的元数据波形时不再解码", async () => {
    const decode = vi.fn(async () => ({ peaks: peaks(0.2) }));
    const service = createAudioWaveformService({ decode });
    const metadata: CanvasNodeMetadata = { waveform: peaks(0.5), waveformVersion: 2, durationMs: 3200 };
    const result = await service.load(source, metadata);
    expect(result).toEqual({ peaks: peaks(0.5), durationMs: 3200 });
    expect(decode).not.toHaveBeenCalled();
});

test("同一来源并发请求只解码一次并缓存，非法波形结果被拒绝", async () => {
    let release!: (value: { peaks: number[]; durationMs?: number }) => void;
    const decode = vi.fn(() => new Promise<{ peaks: number[]; durationMs?: number }>((resolve) => { release = resolve; }));
    const service = createAudioWaveformService({ decode });
    const first = service.load(source);
    const second = service.load(source);
    await vi.waitFor(() => expect(decode).toHaveBeenCalledOnce());
    release({ peaks: peaks(0.4), durationMs: 1500.4 });
    const [a, b] = await Promise.all([first, second]);
    expect(a).toEqual({ peaks: peaks(0.4), durationMs: 1500 });
    expect(b).toBe(a);
    expect(await service.load(source)).toBe(a);
    expect(decode).toHaveBeenCalledOnce();

    const invalid = createAudioWaveformService({ decode: vi.fn(async () => ({ peaks: [1, 2] })) });
    await expect(invalid.load({ key: "b", url: "/b" })).rejects.toThrow("波形数据无效");
});

test("取消信号阻止继续解码或返回过期结果", async () => {
    const controller = new AbortController();
    controller.abort();
    const decode = vi.fn(async () => ({ peaks: peaks(0.2) }));
    const service = createAudioWaveformService({ decode });
    await expect(service.load({ key: "c", url: "/c" }, undefined, controller.signal)).rejects.toHaveProperty("name", "AbortError");
    expect(decode).not.toHaveBeenCalled();
});

test("波形缓存有界并按 LRU 淘汰，重新请求已淘汰来源才再次解码", async () => {
    const decoded: string[] = [];
    const decode = vi.fn(async (item: { key: string }) => {
        decoded.push(item.key);
        return { peaks: peaks(0.3) };
    });
    const service = createAudioWaveformService({ decode });
    for (let index = 0; index < AUDIO_WAVEFORM_CACHE_LIMIT + 4; index += 1) {
        await service.load({ key: `key-${index}`, url: `/audio/${index}` });
    }
    expect(decode).toHaveBeenCalledTimes(AUDIO_WAVEFORM_CACHE_LIMIT + 4);
    // 最早来源已被淘汰；最近来源仍在缓存中。
    await service.load({ key: "key-0", url: "/audio/0" });
    expect(decode).toHaveBeenCalledTimes(AUDIO_WAVEFORM_CACHE_LIMIT + 5);
    await service.load({ key: `key-${AUDIO_WAVEFORM_CACHE_LIMIT + 3}`, url: "/audio/latest" });
    expect(decode).toHaveBeenCalledTimes(AUDIO_WAVEFORM_CACHE_LIMIT + 5);
    expect(decoded.filter((key) => key === "key-0")).toHaveLength(2);
});

test("共享解码时单个调用方取消不影响其他等待方，最后一个取消才中止底层解码", async () => {
    let release!: (value: { peaks: number[]; durationMs?: number }) => void;
    let decodeSignal: AbortSignal | undefined;
    const decode = vi.fn((_source: { key: string }, signal?: AbortSignal) => {
        decodeSignal = signal;
        return new Promise<{ peaks: number[]; durationMs?: number }>((resolve) => { release = resolve; });
    });
    const service = createAudioWaveformService({ decode });
    const firstController = new AbortController();
    const secondController = new AbortController();
    const first = service.load({ key: "shared", url: "/shared" }, undefined, firstController.signal);
    const second = service.load({ key: "shared", url: "/shared" }, undefined, secondController.signal);
    await vi.waitFor(() => expect(decode).toHaveBeenCalledOnce());
    firstController.abort();
    await expect(first).rejects.toHaveProperty("name", "AbortError");
    expect(decodeSignal?.aborted).toBe(false);
    release({ peaks: peaks(0.6), durationMs: 900 });
    await expect(second).resolves.toEqual({ peaks: peaks(0.6), durationMs: 900 });
    expect(decode).toHaveBeenCalledOnce();

    // 另一个共享来源：两个调用方都取消时中止底层解码且不写入缓存。
    let releaseAborted!: (value: { peaks: number[] }) => void;
    const abortDecode = vi.fn((_source: { key: string }, signal?: AbortSignal) => {
        decodeSignal = signal;
        return new Promise<{ peaks: number[] }>((resolve, reject) => {
            releaseAborted = resolve;
            signal?.addEventListener("abort", () => {
                const error = new Error("aborted");
                error.name = "AbortError";
                reject(error);
            }, { once: true });
        });
    });
    const cancelService = createAudioWaveformService({ decode: abortDecode });
    const left = new AbortController();
    const right = new AbortController();
    const leftLoad = cancelService.load({ key: "cancel-all", url: "/cancel-all" }, undefined, left.signal);
    const rightLoad = cancelService.load({ key: "cancel-all", url: "/cancel-all" }, undefined, right.signal);
    await vi.waitFor(() => expect(abortDecode).toHaveBeenCalledOnce());
    left.abort();
    await expect(leftLoad).rejects.toHaveProperty("name", "AbortError");
    expect(decodeSignal?.aborted).toBe(false);
    right.abort();
    await expect(rightLoad).rejects.toHaveProperty("name", "AbortError");
    expect(decodeSignal?.aborted).toBe(true);
    releaseAborted({ peaks: peaks(0.9) });
    // 取消后等待方离开 pending，下一次请求应重新解码。
    abortDecode.mockImplementationOnce(async () => ({ peaks: peaks(0.7) }));
    await expect(cancelService.load({ key: "cancel-all", url: "/cancel-all" })).resolves.toEqual({ peaks: peaks(0.7) });
    expect(abortDecode).toHaveBeenCalledTimes(2);
});
