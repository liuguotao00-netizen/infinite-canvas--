import { FFmpeg } from "@ffmpeg/ffmpeg";
import worker from "@ffmpeg/ffmpeg/worker?worker&url";
import core from "@ffmpeg/core?url";
import wasm from "@ffmpeg/core/wasm?url";
import PQueue from "p-queue";

import type { AudioClip } from "../domain/media";
import { buildVideoSegmentTrimArgs, VIDEO_SEGMENT_INPUT_NAME, VIDEO_SEGMENT_OUTPUT_NAME, type VideoClipRange } from "../domain/video-clip";
import { resolveFfmpegOperationTimeoutMs } from "../domain/video-merge";

const FFMPEG_INPUT_NAME = "input";
const FFMPEG_IDLE_MS = 30_000;

/**
 * FFmpeg WASM 进程级单队列管理器（复用成熟库 p-queue 串行独占虚拟文件系统）：
 * - 连续操作复用已加载实例免重复冷启；
 * - 30 秒空闲自动 terminate() 释放 Worker 与 WASM 堆内存；
 * - 遇取消信号、动态超时熔断或内部异常立即销毁并重置实例，保证下次任务干净执行。
 */
const ffmpegQueue = new PQueue({ concurrency: 1 });
let sharedInstance: FFmpeg | null = null;
/** 正在冷启加载中的 FFmpeg 实例；用于在 load 尚未完成时被取消/超时立即 terminate，防 Worker 泄漏。 */
let loadingInstance: FFmpeg | null = null;
let idleTimer: ReturnType<typeof setTimeout> | null = null;

function clearIdleTimer() {
    if (idleTimer !== null) {
        clearTimeout(idleTimer);
        idleTimer = null;
    }
}

function terminateSafely(instance: FFmpeg | null) {
    if (!instance) return;
    try {
        instance.terminate();
    } catch {
        // 忽略已终止实例的清理异常
    }
}

function resetFFmpeg() {
    clearIdleTimer();
    const active = sharedInstance;
    const loading = loadingInstance;
    sharedInstance = null;
    loadingInstance = null;
    terminateSafely(active);
    if (loading && loading !== active) {
        terminateSafely(loading);
    }
}

function scheduleIdleRelease() {
    clearIdleTimer();
    if (!sharedInstance || ffmpegQueue.size > 0 || ffmpegQueue.pending > 0) return;
    idleTimer = setTimeout(() => {
        idleTimer = null;
        if (ffmpegQueue.size === 0 && ffmpegQueue.pending === 0) {
            resetFFmpeg();
        }
    }, FFMPEG_IDLE_MS);
}

async function ensureFFmpegLoaded(signal: AbortSignal): Promise<FFmpeg> {
    signal.throwIfAborted();
    if (sharedInstance) return sharedInstance;
    const ffmpeg = new FFmpeg();
    // 在调用 load 之前登记为 loadingInstance，确保冷启期间中止或超时会无条件 terminate 该 Worker。
    loadingInstance = ffmpeg;
    try {
        await ffmpeg.load({
            classWorkerURL: new URL(worker, location.href).href,
            coreURL: new URL(core, location.href).href,
            wasmURL: new URL(wasm, location.href).href,
        });
        if (signal.aborted || loadingInstance !== ffmpeg) {
            if (loadingInstance === ffmpeg) {
                loadingInstance = null;
                terminateSafely(ffmpeg);
            }
            signal.throwIfAborted();
            throw new Error("媒体处理引擎已重置");
        }
        loadingInstance = null;
        sharedInstance = ffmpeg;
        return ffmpeg;
    } catch (error) {
        if (loadingInstance === ffmpeg) {
            loadingInstance = null;
            terminateSafely(ffmpeg);
        }
        throw error;
    }
}

async function runWithFFmpeg<T>(signal: AbortSignal, timeoutMs: number, run: (ffmpeg: FFmpeg) => Promise<T>): Promise<T> {
    signal.throwIfAborted();
    try {
        return (await ffmpegQueue.add(async () => {
            signal.throwIfAborted();
            clearIdleTimer();
            let timedOut = false;
            let finished = false;
            const onAbort = () => {
                if (!finished) resetFFmpeg();
            };
            signal.addEventListener("abort", onAbort, { once: true });
            const timeoutId = setTimeout(() => {
                if (!finished) {
                    timedOut = true;
                    resetFFmpeg();
                }
            }, timeoutMs);
            try {
                const ffmpeg = await ensureFFmpegLoaded(signal);
                const result = await run(ffmpeg);
                if (timedOut) throw new Error("媒体处理超时，已自动重置编解码引擎");
                signal.throwIfAborted();
                return result;
            } catch (error) {
                resetFFmpeg();
                if (timedOut) throw new Error("媒体处理超时，请缩短视频时长或分段处理");
                throw error;
            } finally {
                finished = true;
                clearTimeout(timeoutId);
                signal.removeEventListener("abort", onAbort);
            }
        })) as T;
    } finally {
        if (sharedInstance && !signal.aborted) {
            scheduleIdleRelease();
        }
    }
}

/** 提取音频或按区间截取 WAV；复用单队列 FFmpeg 实例并在 30 秒空闲后自动回收。 */
export async function extractWav(blob: Blob, name: string, signal: AbortSignal, clip?: AudioClip) {
    const clipDurationMs = clip ? Math.max(1000, (clip.end - clip.start) * 1000) : undefined;
    return runWithFFmpeg(signal, resolveFfmpegOperationTimeoutMs(clipDurationMs), async (ffmpeg) => {
        try {
            await ffmpeg.writeFile(FFMPEG_INPUT_NAME, new Uint8Array(await blob.arrayBuffer()));
            const trim = clip ? ["-ss", String(clip.start), "-t", String(clip.end - clip.start)] : [];
            const code = await ffmpeg.exec(["-i", FFMPEG_INPUT_NAME, ...trim, "-map", "0:a:0", "-vn", "-c:a", "pcm_s16le", "output.wav"]);
            if (code !== 0) throw new Error("没有可读取的音轨或音频解码失败");
            const result = await ffmpeg.readFile("output.wav");
            if (typeof result === "string" || result.length <= 44) throw new Error("未能提取有效音频");
            return new File([result.slice()], name, { type: "audio/wav" });
        } finally {
            await Promise.all([FFMPEG_INPUT_NAME, "output.wav"].map((file) => ffmpeg.deleteFile(file).catch(() => undefined)));
        }
    });
}

/** 按参考片段范围裁剪视频：输出统一重编码 MP4，使用输出 seek 保证切点帧精确。 */
export async function trimVideoSegment(blob: Blob, range: VideoClipRange, signal: AbortSignal, onProgress?: (percent: number) => void) {
    const timeoutMs = resolveFfmpegOperationTimeoutMs(range.endMs - range.startMs);
    return runWithFFmpeg(signal, timeoutMs, async (ffmpeg) => {
        try {
            await ffmpeg.writeFile(VIDEO_SEGMENT_INPUT_NAME, new Uint8Array(await blob.arrayBuffer()));
            signal.throwIfAborted();
            onProgress?.(55);
            const startSec = String(range.startMs / 1000);
            const durationSec = String((range.endMs - range.startMs) / 1000);
            const code = await ffmpeg.exec(["-y", ...buildVideoSegmentTrimArgs(startSec, durationSec)]);
            signal.throwIfAborted();
            if (code !== 0) throw new Error("媒体处理失败，请确认视频编码格式兼容");
            const output = await ffmpeg.readFile(VIDEO_SEGMENT_OUTPUT_NAME);
            signal.throwIfAborted();
            if (typeof output === "string" || !output.length) throw new Error("未能生成有效视频片段");
            onProgress?.(100);
            return new Blob([output.slice()], { type: "video/mp4" });
        } finally {
            await Promise.all([VIDEO_SEGMENT_INPUT_NAME, VIDEO_SEGMENT_OUTPUT_NAME].map((file) => ffmpeg.deleteFile(file).catch(() => undefined)));
        }
    });
}

/**
 * 探测输入视频是否包含音频流（零重编码显式流映射探测）：
 * - `-map 0:a:0` 在输入无音轨时必然返回非 0，避免标准化转码时 FFmpeg 自动跳过音轨却仍返回 0；
 * - 有音轨时 `-t 0 -c:a copy -f null -` 不解码即刻成功返回 0。
 */
async function probeHasAudioStream(ffmpeg: FFmpeg, inputFile: string): Promise<boolean> {
    const code = await ffmpeg.exec(["-i", inputFile, "-map", "0:a:0", "-t", "0", "-c:a", "copy", "-f", "null", "-"]);
    return code === 0;
}

/**
 * 将多段视频标准化为一致分辨率与 H.264/AAC 参数后无缝拼接为单个 MP4：
 * 异分辨率视频自动等比缩放并居中黑边填充，每段标准化前先准确探测是否含音轨，
 * 有音轨走显式 `-map 0:v:0 -map 0:a:0`，无音轨则显式合成 44.1kHz 双声道静音 AAC 轨道，
 * 保证全部标准化分段 100% 拥有统一的视频流 + 44.1kHz 双声道 AAC 音轨。
 */
export async function mergeVideosToMp4(
    blobs: readonly Blob[],
    options: { width: number; height: number; totalDurationMs?: number },
    signal: AbortSignal,
    onProgress?: (percent: number) => void,
): Promise<Blob> {
    if (blobs.length < 2) throw new Error("至少需要 2 个视频才能拼接");
    const timeoutMs = resolveFfmpegOperationTimeoutMs(options.totalDurationMs);
    const vf = `scale=${options.width}:${options.height}:force_original_aspect_ratio=decrease,pad=${options.width}:${options.height}:(ow-iw)/2:(oh-ih)/2:black,setsar=1,fps=30,format=yuv420p`;

    return runWithFFmpeg(signal, timeoutMs, async (ffmpeg) => {
        const tempFiles: string[] = [];
        const normalizedFiles: string[] = [];
        const listFile = "merge_concat_list.txt";
        const outputFile = "merge_output.mp4";
        tempFiles.push(listFile, outputFile);

        try {
            for (let i = 0; i < blobs.length; i += 1) {
                signal.throwIfAborted();
                const inFile = `merge_in_${i}.mp4`;
                const normFile = `merge_norm_${i}.mp4`;
                tempFiles.push(inFile, normFile);
                await ffmpeg.writeFile(inFile, new Uint8Array(await blobs[i]!.arrayBuffer()));
                signal.throwIfAborted();

                const hasAudio = await probeHasAudioStream(ffmpeg, inFile);
                signal.throwIfAborted();

                const normalizeArgs = hasAudio
                    ? [
                          "-y",
                          "-i",
                          inFile,
                          "-map",
                          "0:v:0",
                          "-map",
                          "0:a:0",
                          "-vf",
                          vf,
                          "-c:v",
                          "libx264",
                          "-preset",
                          "veryfast",
                          "-crf",
                          "23",
                          "-c:a",
                          "aac",
                          "-ar",
                          "44100",
                          "-ac",
                          "2",
                          "-shortest",
                          normFile,
                      ]
                    : [
                          "-y",
                          "-i",
                          inFile,
                          "-f",
                          "lavfi",
                          "-i",
                          "anullsrc=channel_layout=stereo:sample_rate=44100",
                          "-map",
                          "0:v:0",
                          "-map",
                          "1:a:0",
                          "-vf",
                          vf,
                          "-c:v",
                          "libx264",
                          "-preset",
                          "veryfast",
                          "-crf",
                          "23",
                          "-c:a",
                          "aac",
                          "-ar",
                          "44100",
                          "-ac",
                          "2",
                          "-shortest",
                          normFile,
                      ];
                const code = await ffmpeg.exec(normalizeArgs);
                if (code !== 0) {
                    throw new Error(`第 ${i + 1} 段视频转码失败，请确认编码格式兼容`);
                }
                normalizedFiles.push(normFile);
                await ffmpeg.deleteFile(inFile).catch(() => undefined);
                onProgress?.(Math.min(82, Math.round(((i + 1) / blobs.length) * 80)));
            }

            const concatList = normalizedFiles.map((name) => `file '${name}'`).join("\n");
            await ffmpeg.writeFile(listFile, new TextEncoder().encode(concatList));
            signal.throwIfAborted();

            const mergeCode = await ffmpeg.exec([
                "-y",
                "-f",
                "concat",
                "-safe",
                "0",
                "-i",
                listFile,
                "-c",
                "copy",
                "-movflags",
                "+faststart",
                outputFile,
            ]);
            signal.throwIfAborted();
            if (mergeCode !== 0) {
                throw new Error("多视频合并失败，请重试或减少分段数");
            }
            const output = await ffmpeg.readFile(outputFile);
            signal.throwIfAborted();
            if (typeof output === "string" || !output.length) {
                throw new Error("未能生成有效的合并视频");
            }
            onProgress?.(100);
            return new Blob([output.slice()], { type: "video/mp4" });
        } finally {
            await Promise.all(tempFiles.map((file) => ffmpeg.deleteFile(file).catch(() => undefined)));
        }
    });
}
