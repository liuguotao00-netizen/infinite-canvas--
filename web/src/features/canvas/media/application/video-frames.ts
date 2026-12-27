import type { CanvasNodeData } from "@/shared/types/canvas";
import { planVideoFrameExtraction, resolveVideoFramePositionTime, type VideoFramePosition } from "../domain/video-frame";
import { assertProcessableVideoNode, videoSourceIdentity } from "./video-guards";

export type VideoFrameImage = {
    url: string;
    storageKey?: string;
    bytes?: number;
    mimeType?: string;
    width: number;
    height: number;
};

export type CapturedVideoFrame = { timeMs: number; image: VideoFrameImage };
type VideoFrameFailure = { timeMs: number; error: string };
export type VideoFrameCaptureResult = { durationMs?: number; frames: CapturedVideoFrame[]; failures: VideoFrameFailure[] };
export type VideoFrameProgress = { phase: "capturing" | "uploading"; completed: number; total: number };

export type VideoFrameCaptureRequest = {
    timesMs?: readonly number[];
    position?: VideoFramePosition;
    currentTimeMs?: number;
    durationMs?: number;
};

/**
 * 多帧/单帧提取端口：编解码、逐帧上传、结果节点构造与文档原子提交全部由组合根注入；
 * 应用层只负责时间规划、来源身份复核与事务边界。
 */
export type VideoFramePorts = {
    resolve(node: CanvasNodeData): Promise<string>;
    capture(
        url: string,
        request: VideoFrameCaptureRequest,
        signal: AbortSignal,
        onProgress?: (progress: VideoFrameProgress) => void,
    ): Promise<VideoFrameCaptureResult>;
    createNodes(source: CanvasNodeData, frames: CapturedVideoFrame[]): CanvasNodeData[];
    readCurrentNode(nodeId: string): CanvasNodeData | undefined;
    commitDerived(source: CanvasNodeData, children: CanvasNodeData[]): boolean;
};

type VideoFrameRunOptions = {
    signal: AbortSignal;
    onProgress?: (progress: VideoFrameProgress) => void;
};

type VideoFrameRunResult = {
    nodeIds: string[];
    failures: VideoFrameFailure[];
    durationMs?: number;
    detail: string;
};

/** 视频画面提取应用服务：首帧/尾帧/当前帧与任意多时间点共用同一规划、适配器与一次事务提交。 */
export function createVideoFrameService(ports: VideoFramePorts) {
    async function run(
        source: CanvasNodeData,
        request: VideoFrameCaptureRequest,
        options: VideoFrameRunOptions,
    ): Promise<VideoFrameRunResult> {
        const sourceKey = videoSourceIdentity(source.metadata);
        const initial = assertProcessableVideoNode(ports.readCurrentNode(source.id) ?? source, sourceKey);
        const durationMs = initial.metadata?.durationMs && initial.metadata.durationMs > 0 ? initial.metadata.durationMs : undefined;
        let plannedRequest: VideoFrameCaptureRequest;
        if (request.position) {
            if (request.position === "current" && (request.currentTimeMs === undefined || !Number.isFinite(request.currentTimeMs) || request.currentTimeMs < 0)) {
                throw new Error("无法获取当前播放位置");
            }
            if (durationMs !== undefined) {
                const plannedTime = resolveVideoFramePositionTime(request.position, request.currentTimeMs, durationMs);
                plannedRequest = { timesMs: [plannedTime], durationMs };
            } else {
                plannedRequest = { ...request, durationMs };
            }
        } else {
            const times = planVideoFrameExtraction(request.timesMs || [], { durationMs });
            plannedRequest = { timesMs: times, durationMs };
        }
        options.signal.throwIfAborted();
        const url = await ports.resolve(initial);
        if (!url) throw new Error("找不到视频原件");
        options.signal.throwIfAborted();
        const captured = await ports.capture(url, plannedRequest, options.signal, options.onProgress);
        options.signal.throwIfAborted();
        if (!captured.frames.length) throw new Error(captured.failures[0]?.error || "画面提取失败");
        const latest = assertProcessableVideoNode(ports.readCurrentNode(initial.id), sourceKey);
        const children = ports.createNodes(latest, captured.frames);
        if (!children.length) throw new Error("画面节点创建失败");
        if (!ports.commitDerived(latest, children)) throw new Error("源视频已变化或已锁定，无法写入画面节点");
        const failedCount = captured.failures.length;
        const detail = failedCount
            ? `已提取 ${children.length} 帧，${failedCount} 帧未成功`
            : `已提取 ${children.length} 帧，可在右侧查看`;
        return {
            nodeIds: children.map((node) => node.id),
            failures: captured.failures,
            durationMs: captured.durationMs,
            detail,
        };
    }

    return {
        extractFrames(source: CanvasNodeData, timesMs: readonly number[], options: VideoFrameRunOptions) {
            return run(source, { timesMs }, options);
        },
        captureFrame(source: CanvasNodeData, position: VideoFramePosition, options: VideoFrameRunOptions & { currentTimeMs?: number }) {
            return run(source, { position, currentTimeMs: options.currentTimeMs }, options);
        },
    };
}

export type VideoFrameService = ReturnType<typeof createVideoFrameService>;
