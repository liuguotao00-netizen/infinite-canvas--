import { FFmpeg } from "@ffmpeg/ffmpeg";
import worker from "@ffmpeg/ffmpeg/worker?worker&url";
import core from "@ffmpeg/core?url";
import wasm from "@ffmpeg/core/wasm?url";
import type { AudioClip } from "../domain/media";
import { buildVideoSegmentTrimArgs, VIDEO_SEGMENT_INPUT_NAME, VIDEO_SEGMENT_OUTPUT_NAME, type VideoClipRange } from "../domain/video-clip";

const FFMPEG_INPUT_NAME = "input";

async function withFFmpeg<T>(signal: AbortSignal, run: (ffmpeg: FFmpeg) => Promise<T>): Promise<T> {
    signal.throwIfAborted();
    const ffmpeg = new FFmpeg();
    const stop = () => ffmpeg.terminate();
    signal.addEventListener("abort", stop, { once: true });
    try {
        await ffmpeg.load({ classWorkerURL: new URL(worker, location.href).href, coreURL: new URL(core, location.href).href, wasmURL: new URL(wasm, location.href).href });
        signal.throwIfAborted();
        return await run(ffmpeg);
    } finally {
        signal.removeEventListener("abort", stop);
        if (!signal.aborted) stop();
    }
}

/** 整个模块只在提音频/裁剪片段时加载。单次独占 worker 与内存文件系统，失败也释放。 */
export async function extractWav(blob: Blob, name: string, signal: AbortSignal, clip?: AudioClip) {
    return withFFmpeg(signal, async (ffmpeg) => {
        await ffmpeg.writeFile(FFMPEG_INPUT_NAME, new Uint8Array(await blob.arrayBuffer()));
        const trim = clip ? ["-ss", String(clip.start), "-t", String(clip.end - clip.start)] : [];
        const code = await ffmpeg.exec(["-i", FFMPEG_INPUT_NAME, ...trim, "-map", "0:a:0", "-vn", "-c:a", "pcm_s16le", "output.wav"]);
        if (code !== 0) throw new Error("没有可读取的音轨或音频解码失败");
        const result = await ffmpeg.readFile("output.wav");
        if (typeof result === "string" || result.length <= 44) throw new Error("未能提取有效音频");
        return new File([result.slice()], name, { type: "audio/wav" });
    });
}

/** 按参考片段范围裁剪视频：输出统一重编码 MP4，使用输出 seek 保证切点帧精确。 */
export async function trimVideoSegment(blob: Blob, range: VideoClipRange, signal: AbortSignal, onProgress?: (percent: number) => void) {
    return withFFmpeg(signal, async (ffmpeg) => {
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
