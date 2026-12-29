import { withResourceProxy } from "@/shared/api/resources";
import { downloadRemoteMedia } from "@/shared/media/file-storage";
import { releaseMediaElementDecoder } from "@/shared/lib/media-decoder";
import { planVideoFrameExtraction, resolveVideoFramePositionTime, type VideoFramePosition } from "../domain/video-frame";

const VIDEO_FRAME_TIMEOUT_MS = 20_000;

type CapturedVideoFrameBlob = {
    timeMs: number;
    blob: Blob;
    width: number;
    height: number;
};

type VideoFrameCaptureFailure = { timeMs: number; error: string };

type VideoFrameBlobResult = {
    durationMs: number;
    frames: CapturedVideoFrameBlob[];
    failures: VideoFrameCaptureFailure[];
};

type VideoFrameCaptureInput = {
    timesMs?: readonly number[];
    position?: VideoFramePosition;
    currentTimeMs?: number;
    durationMs?: number;
};

/** 视频帧截取统一实现：直读失败时仅对平台资源地址回退同源流式代理（绝不将视频送入仅支持图片的 /api/proxy-image）。 */
export async function captureVideoFrameBlobs(source: string, request: VideoFrameCaptureInput, signal?: AbortSignal): Promise<VideoFrameBlobResult> {
    try {
        return await captureFromSource(source, request, signal);
    } catch (error) {
        if (signal?.aborted) throw error;
        const proxied = withResourceProxy(source);
        if (proxied === source) throw error;
        const blob = await downloadRemoteMedia(proxied, { direct: true, signal });
        const localUrl = URL.createObjectURL(blob);
        try {
            return await captureFromSource(localUrl, request, signal);
        } finally {
            URL.revokeObjectURL(localUrl);
        }
    }
}

async function captureFromSource(source: string, request: VideoFrameCaptureInput, signal?: AbortSignal): Promise<VideoFrameBlobResult> {
    signal?.throwIfAborted();
    const video = document.createElement("video");
    video.crossOrigin = "anonymous";
    video.muted = true;
    video.playsInline = true;
    video.preload = "auto";
    try {
        const metadataLoaded = waitForVideo(video, "loadedmetadata", signal);
        video.src = source;
        video.load();
        await metadataLoaded;
        signal?.throwIfAborted();
        if (!Number.isFinite(video.duration) || video.duration <= 0) throw new Error("无法确定视频时长");
        if (!video.videoWidth || !video.videoHeight) throw new Error("无法读取视频画面尺寸");
        const durationMs = Math.round(video.duration * 1000);
        const plannedTimes = resolvePlannedTimes(request, durationMs);
        if (!plannedTimes.length) throw new Error("请至少选择一个有效时间点");
        const canvas = document.createElement("canvas");
        canvas.width = video.videoWidth;
        canvas.height = video.videoHeight;
        const context = canvas.getContext("2d");
        if (!context) throw new Error("浏览器无法创建图片画布");
        const frames: CapturedVideoFrameBlob[] = [];
        const failures: VideoFrameCaptureFailure[] = [];
        for (const timeMs of plannedTimes) {
            signal?.throwIfAborted();
            try {
                await seekVideo(video, timeMs / 1000, signal);
                signal?.throwIfAborted();
                context.drawImage(video, 0, 0, canvas.width, canvas.height);
                frames.push({ timeMs, blob: await canvasToPngBlob(canvas), width: canvas.width, height: canvas.height });
            } catch (error) {
                if (signal?.aborted) throw error;
                failures.push({ timeMs, error: error instanceof Error ? error.message : "画面提取失败" });
            }
        }
        if (!frames.length) throw new Error(failures[0]?.error || "画面提取失败");
        return { durationMs, frames, failures };
    } finally {
        releaseMediaElementDecoder(video);
    }
}

function resolvePlannedTimes(request: VideoFrameCaptureInput, durationMs: number) {
    if (request.position) return [resolveVideoFramePositionTime(request.position, request.currentTimeMs, durationMs)];
    return planVideoFrameExtraction(request.timesMs || [], { durationMs });
}

async function seekVideo(video: HTMLVideoElement, seconds: number, signal?: AbortSignal) {
    signal?.throwIfAborted();
    if (Math.abs(video.currentTime - seconds) <= 0.0005 && video.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA) return;
    const seeked = waitForVideo(video, "seeked", signal);
    video.currentTime = seconds;
    await seeked;
    if (video.readyState < HTMLMediaElement.HAVE_CURRENT_DATA) await waitForVideo(video, "loadeddata", signal);
}

function canvasToPngBlob(canvas: HTMLCanvasElement) {
    return new Promise<Blob>((resolve, reject) => canvas.toBlob((result) => (result ? resolve(result) : reject(new Error("画面图片编码失败"))), "image/png"));
}

function waitForVideo(video: HTMLVideoElement, eventName: "loadedmetadata" | "loadeddata" | "seeked", signal?: AbortSignal) {
    if (signal?.aborted) {
        return Promise.reject(signal.reason instanceof Error ? signal.reason : new DOMException("已取消读取视频帧", "AbortError"));
    }
    return new Promise<void>((resolve, reject) => {
        const cleanup = () => {
            clearTimeout(timer);
            video.removeEventListener(eventName, finish);
            video.removeEventListener("error", finish);
            signal?.removeEventListener("abort", onAbort);
        };
        const finish = (event?: Event) => {
            cleanup();
            if (event?.type === eventName) resolve();
            else reject(new Error("无法读取视频帧"));
        };
        const onAbort = () => {
            cleanup();
            reject(signal?.reason instanceof Error ? signal.reason : new DOMException("已取消读取视频帧", "AbortError"));
        };
        const timer = setTimeout(finish, VIDEO_FRAME_TIMEOUT_MS);
        video.addEventListener(eventName, finish);
        video.addEventListener("error", finish);
        signal?.addEventListener("abort", onAbort, { once: true });
    });
}
