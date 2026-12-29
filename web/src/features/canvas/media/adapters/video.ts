import { createVideoGenerationTask, type VideoResponse } from "@/shared/api/video";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { downloadRemoteMedia, uploadMediaFile } from "@/shared/media/file-storage";
import { uploadImage, type UploadedImage } from "@/shared/media/image-storage";
import type { VideoFrameCaptureRequest, VideoFrameCaptureResult, VideoFrameImage, VideoFrameProgress } from "../application/video-frames";
import type { VideoSegmentProgress } from "../application/video-segment";
import type { VideoClipRange, VideoSegmentClip } from "../domain/video-clip";
import type { VideoProcessingPlan } from "../domain/video-processing";
import { captureVideoFrameBlobs } from "./video-frame";

function uploadedFrameImage(image: UploadedImage): VideoFrameImage {
    return {
        url: image.url,
        storageKey: image.storageKey,
        bytes: image.bytes,
        mimeType: image.mimeType,
        width: image.width || 0,
        height: image.height || 0,
    };
}

/** 视频画面提取适配器：统一截取后逐帧上传，单帧上传失败只记失败项不丢整批。 */
export async function captureAndUploadVideoFrames(
    source: string,
    request: VideoFrameCaptureRequest,
    signal: AbortSignal,
    onProgress?: (progress: VideoFrameProgress) => void,
): Promise<VideoFrameCaptureResult> {
    const captured = await captureVideoFrameBlobs(source, request, signal);
    const total = captured.frames.length;
    onProgress?.({ phase: "capturing", completed: total, total });
    const frames: VideoFrameCaptureResult["frames"] = [];
    const failures = [...captured.failures];
    for (const [index, frame] of captured.frames.entries()) {
        signal.throwIfAborted();
        try {
            const image = await uploadImage(frame.blob);
            frames.push({ timeMs: frame.timeMs, image: uploadedFrameImage(image) });
        } catch (error) {
            failures.push({ timeMs: frame.timeMs, error: error instanceof Error ? error.message : "画面保存失败" });
        }
        onProgress?.({ phase: "uploading", completed: index + 1, total });
    }
    return { durationMs: captured.durationMs, frames, failures };
}

/** 参考片段裁剪并上传：下载原件 → FFmpeg 裁剪 → 上传得到可复用视频资源。 */
export async function trimAndUploadVideoSegment(
    url: string,
    range: VideoClipRange,
    options: { filename: string; durationMs: number; signal: AbortSignal; onProgress?: (progress: VideoSegmentProgress) => void },
): Promise<VideoSegmentClip> {
    options.signal.throwIfAborted();
    options.onProgress?.({ phase: "loading", percent: 10 });
    const blob = await downloadRemoteMedia(url, { signal: options.signal });
    options.signal.throwIfAborted();
    options.onProgress?.({ phase: "reading", percent: 35 });
    const { trimVideoSegment } = await import("./ffmpeg");
    const trimmed = await trimVideoSegment(blob, range, options.signal, (percent) => options.onProgress?.({ phase: "encoding", percent }));
    options.signal.throwIfAborted();
    options.onProgress?.({ phase: "uploading", percent: 80 });
    const uploaded = await uploadMediaFile(trimmed, "video", undefined, undefined);
    options.signal.throwIfAborted();
    options.onProgress?.({ phase: "uploading", percent: 100 });
    return {
        url: uploaded.url,
        storageKey: uploaded.storageKey,
        bytes: uploaded.bytes,
        mimeType: uploaded.mimeType || "video/mp4",
        width: uploaded.width,
        height: uploaded.height,
        durationMs: uploaded.durationMs ?? range.endMs - range.startMs,
    };
}

type VideoProcessingGenerationInput = {
    config: AiConfig;
    plan: VideoProcessingPlan;
    projectId: string;
    nodeId: string;
    clientTaskId: string;
    signal: AbortSignal;
    onServerTask?: (backend?: "account" | "workflow") => void;
};

/** 视频处理任务提交适配器：复用统一视频生成任务接口，透传 videoEditOperation 与 providerOptions。 */
export async function submitVideoProcessingGeneration(input: VideoProcessingGenerationInput): Promise<VideoResponse> {
    const { task } = await createVideoGenerationTask(
        input.plan.config,
        input.plan.prompt,
        { videoReferences: [input.plan.source] },
        undefined,
        {
            signal: input.signal,
            onServerTask: input.onServerTask,
            clientTaskId: input.clientTaskId,
            source: "canvas",
            sourceId: input.projectId,
            nodeId: input.nodeId,
            videoEditOperation: input.plan.operation,
            providerOptions: input.plan.providerOptions,
        },
    );
    return task;
}

/** 多视频拼接适配器：按需动态载入 FFmpeg WASM 执行标准化与无缝合并。 */
export async function mergeCanvasVideoBlobs(
    blobs: readonly Blob[],
    options: { width: number; height: number; totalDurationMs?: number },
    signal: AbortSignal,
    onProgress?: (percent: number) => void,
): Promise<Blob> {
    const { mergeVideosToMp4 } = await import("./ffmpeg");
    return mergeVideosToMp4(blobs, options, signal, onProgress);
}
