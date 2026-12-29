import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const ffmpegMocks = vi.hoisted(() => {
    const instances: Array<{
        load: ReturnType<typeof vi.fn>;
        writeFile: ReturnType<typeof vi.fn>;
        exec: ReturnType<typeof vi.fn>;
        readFile: ReturnType<typeof vi.fn>;
        deleteFile: ReturnType<typeof vi.fn>;
        terminate: ReturnType<typeof vi.fn>;
    }> = [];
    let execHandler: (args: string[]) => Promise<number> | number = () => 0;
    let loadHandler: () => Promise<void> = async () => undefined;

    class MockFFmpeg {
        load = vi.fn(async () => loadHandler());
        writeFile = vi.fn(async () => undefined);
        exec = vi.fn(async (args: string[]) => execHandler(args));
        readFile = vi.fn(async () => new Uint8Array(64).fill(1));
        deleteFile = vi.fn(async () => undefined);
        terminate = vi.fn();

        constructor() {
            instances.push(this);
        }
    }

    return {
        instances,
        setNextExecCode(code: number) {
            execHandler = () => code;
        },
        setExecHandler(handler: (args: string[]) => Promise<number> | number) {
            execHandler = handler;
        },
        setLoadHandler(handler: () => Promise<void>) {
            loadHandler = handler;
        },
        resetHandlers() {
            execHandler = () => 0;
            loadHandler = async () => undefined;
        },
        MockFFmpeg,
    };
});

vi.mock("@ffmpeg/ffmpeg", () => ({ FFmpeg: ffmpegMocks.MockFFmpeg }));
vi.mock("@ffmpeg/ffmpeg/worker?worker&url", () => ({ default: "https://localhost/ffmpeg-worker.js" }));
vi.mock("@ffmpeg/core?url", () => ({ default: "https://localhost/ffmpeg-core.js" }));
vi.mock("@ffmpeg/core/wasm?url", () => ({ default: "https://localhost/ffmpeg-core.wasm" }));

import { extractWav, mergeVideosToMp4 } from "./ffmpeg";

describe("FFmpeg WASM 复用、30s 空闲回收与异常自愈重置", () => {
    beforeEach(() => {
        vi.useFakeTimers();
        ffmpegMocks.instances.length = 0;
        ffmpegMocks.resetHandlers();
    });

    afterEach(async () => {
        await vi.advanceTimersByTimeAsync(35_000);
        vi.useRealTimers();
    });

    test("连续两次操作复用同一 FFmpeg 实例，空闲 30 秒后自动 terminate 回收", async () => {
        const controller = new AbortController();
        const blob = new Blob([new Uint8Array(16)], { type: "video/mp4" });

        await extractWav(blob, "a.wav", controller.signal);
        await extractWav(blob, "b.wav", controller.signal);

        expect(ffmpegMocks.instances).toHaveLength(1);
        expect(ffmpegMocks.instances[0]!.load).toHaveBeenCalledTimes(1);
        expect(ffmpegMocks.instances[0]!.terminate).not.toHaveBeenCalled();

        await vi.advanceTimersByTimeAsync(30_000);
        expect(ffmpegMocks.instances[0]!.terminate).toHaveBeenCalledTimes(1);
    });

    test("执行异常时立即销毁实例，下一次操作重建干净实例", async () => {
        const controller = new AbortController();
        const blob = new Blob([new Uint8Array(16)], { type: "video/mp4" });

        ffmpegMocks.setNextExecCode(1);
        await expect(extractWav(blob, "bad.wav", controller.signal)).rejects.toThrow("没有可读取的音轨");
        expect(ffmpegMocks.instances).toHaveLength(1);
        expect(ffmpegMocks.instances[0]!.terminate).toHaveBeenCalledTimes(1);

        ffmpegMocks.setNextExecCode(0);
        await extractWav(blob, "good.wav", controller.signal);
        expect(ffmpegMocks.instances).toHaveLength(2);
    });

    test("mergeVideosToMp4 有声与无声混拼时先探测音轨，无声段自动合成 44.1kHz 双声道静音 AAC 轨道", async () => {
        const controller = new AbortController();
        const withAudioBlob = new Blob([new Uint8Array(16)], { type: "video/mp4" });
        const silentBlob = new Blob([new Uint8Array(16)], { type: "video/mp4" });
        const execCalls: string[][] = [];

        ffmpegMocks.setExecHandler((args) => {
            execCalls.push(args);
            // 模拟第 1 段有音轨、第 2 段无音轨（显式 -map 0:a:0 探测返回 1）
            if (args.includes("-f") && args.includes("null")) {
                return args.includes("merge_in_1.mp4") ? 1 : 0;
            }
            return 0;
        });

        const merged = await mergeVideosToMp4(
            [withAudioBlob, silentBlob],
            { width: 1280, height: 720, totalDurationMs: 10_000 },
            controller.signal,
        );
        expect(merged.type).toBe("video/mp4");

        // 段 0：先探测音轨 -> 有音轨走显式 -map 0:v:0 -map 0:a:0
        expect(execCalls[0]).toEqual(["-i", "merge_in_0.mp4", "-map", "0:a:0", "-t", "0", "-c:a", "copy", "-f", "null", "-"]);
        expect(execCalls[1]).toContain("merge_in_0.mp4");
        expect(execCalls[1]).toContain("0:v:0");
        expect(execCalls[1]).toContain("0:a:0");
        expect(execCalls[1]).not.toContain("anullsrc=channel_layout=stereo:sample_rate=44100");

        // 段 1：先探测音轨 -> 无音轨显式合成 anullsrc 44.1kHz stereo AAC
        expect(execCalls[2]).toEqual(["-i", "merge_in_1.mp4", "-map", "0:a:0", "-t", "0", "-c:a", "copy", "-f", "null", "-"]);
        expect(execCalls[3]).toContain("merge_in_1.mp4");
        expect(execCalls[3]).toContain("anullsrc=channel_layout=stereo:sample_rate=44100");
        expect(execCalls[3]).toContain("0:v:0");
        expect(execCalls[3]).toContain("1:a:0");
        expect(execCalls[3]).toContain("-ar");
        expect(execCalls[3]).toContain("44100");
        expect(execCalls[3]).toContain("-ac");
        expect(execCalls[3]).toContain("2");
        expect(execCalls[3]).toContain("-shortest");

        // 最后执行无损 concat
        expect(execCalls[4]).toContain("concat");
        expect(execCalls[4]).toContain("merge_output.mp4");
    });

    test("冷启 load 尚未完成时触发 AbortSignal，立即 terminate 加载中实例不泄漏 Worker", async () => {
        const controller = new AbortController();
        const blob = new Blob([new Uint8Array(16)], { type: "video/mp4" });
        let resolveLoad!: () => void;

        ffmpegMocks.setLoadHandler(
            () =>
                new Promise<void>((resolve) => {
                    resolveLoad = resolve;
                }),
        );

        const pendingTask = extractWav(blob, "aborted.wav", controller.signal);
        // 等待队列进入 ensureFFmpegLoaded 并开始 load
        await Promise.resolve();
        await Promise.resolve();

        expect(ffmpegMocks.instances).toHaveLength(1);
        expect(ffmpegMocks.instances[0]!.load).toHaveBeenCalledTimes(1);
        expect(ffmpegMocks.instances[0]!.terminate).not.toHaveBeenCalled();

        // 在冷启完成前取消任务，应立刻 terminate 正在加载的实例
        controller.abort(new DOMException("Aborted", "AbortError"));
        expect(ffmpegMocks.instances[0]!.terminate).toHaveBeenCalledTimes(1);

        resolveLoad();
        await expect(pendingTask).rejects.toThrow();
        // 已终止实例不会重复 terminate，也不会被缓存为 sharedInstance
        expect(ffmpegMocks.instances[0]!.terminate).toHaveBeenCalledTimes(1);

        // 下一次正常请求必须新建干净实例
        ffmpegMocks.resetHandlers();
        const nextController = new AbortController();
        await extractWav(blob, "fresh.wav", nextController.signal);
        expect(ffmpegMocks.instances).toHaveLength(2);
    });
});
