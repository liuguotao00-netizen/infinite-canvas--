import { metadataFromConfig } from "../../lib/generation-contract";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import {
    fitVideoSegmentNodeSize,
    planVideoSegmentRegenerate,
    type VideoClipRange,
    type VideoSegmentClip,
    type VideoSegmentRegeneratePlan,
} from "../domain/video-clip";
import { assertProcessableVideoNode, videoSourceIdentity } from "./video-guards";

export type VideoSegmentProgress = { phase: "loading" | "reading" | "encoding" | "uploading"; percent: number };

export type VideoSegmentPorts = {
    resolve(node: CanvasNodeData): Promise<string>;
    trimAndUpload(
        url: string,
        range: VideoClipRange,
        options: {
            filename: string;
            durationMs: number;
            signal: AbortSignal;
            onProgress?: (progress: VideoSegmentProgress) => void;
        },
    ): Promise<VideoSegmentClip>;
    readCurrentNode(nodeId: string): CanvasNodeData | undefined;
    commitDerived(source: CanvasNodeData, children: CanvasNodeData[], edges?: Array<{ fromId: string; toId: string }>): boolean;
    newId(): string;
};

export type VideoSegmentRequest = {
    range: VideoClipRange;
    model: string;
    operation: string;
    prompt?: string;
    durationMs?: number;
};

type VideoSegmentRunResult = {
    clipNodeId: string;
    targetNodeId: string;
    plan: VideoSegmentRegeneratePlan;
    detail: string;
};

const TARGET_NODE_SIZE = { width: 420, height: 236 } as const;

/**
 * 参考片段再生成应用服务：
 * 裁剪并上传片段 → 复核源视频身份 → 构造片段节点与待生成目标节点（带生成合同）→ 一次事务提交节点与连线。
 * 只准备待提交节点，不自动发起付费生成。
 */
export function createVideoSegmentService(ports: VideoSegmentPorts) {
    async function createSegment(source: CanvasNodeData, config: AiConfig, request: VideoSegmentRequest, options: { signal: AbortSignal; onProgress?: (progress: VideoSegmentProgress) => void }): Promise<VideoSegmentRunResult> {
        const sourceKey = videoSourceIdentity(source.metadata);
        const initial = assertProcessableVideoNode(ports.readCurrentNode(source.id) ?? source, sourceKey);
        const durationMs = request.durationMs ?? initial.metadata?.durationMs;
        if (!durationMs || !Number.isFinite(durationMs) || durationMs <= 0) throw new Error("无法读取视频时长，无法截取参考片段");
        const plan = planVideoSegmentRegenerate({
            config,
            source: initial,
            range: request.range,
            durationMs,
            model: request.model,
            operation: request.operation,
            prompt: request.prompt,
        });
        options.signal.throwIfAborted();
        const url = await ports.resolve(initial);
        if (!url) throw new Error("找不到视频原件");
        const clip = await ports.trimAndUpload(url, plan.range, {
            filename: `${(initial.title || "视频").replace(/[\\/:*?"<>|]+/g, "-")}-片段.mp4`,
            durationMs,
            signal: options.signal,
            onProgress: options.onProgress,
        });
        options.signal.throwIfAborted();
        const latest = assertProcessableVideoNode(ports.readCurrentNode(initial.id), sourceKey);
        const clipSize = fitVideoSegmentNodeSize(clip.width, clip.height);
        const clipNodeId = ports.newId();
        const targetNodeId = ports.newId();
        const clipPosition = { x: latest.position.x + latest.width + 96, y: latest.position.y };
        const clipNode: CanvasNodeData = {
            id: clipNodeId,
            type: CanvasNodeType.Video,
            title: plan.clipTitle,
            position: clipPosition,
            width: clipSize.width,
            height: clipSize.height,
            metadata: {
                content: clip.url,
                storageKey: clip.storageKey,
                status: "success",
                naturalWidth: clip.width,
                naturalHeight: clip.height,
                bytes: clip.bytes,
                mimeType: clip.mimeType || "video/mp4",
                durationMs: clip.durationMs ?? plan.range.endMs - plan.range.startMs,
                prompt: plan.clipPrompt,
            },
        };
        const targetMetadata = metadataFromConfig("video", plan.prompt, plan.config);
        const targetNode: CanvasNodeData = {
            id: targetNodeId,
            type: CanvasNodeType.Video,
            title: plan.targetTitle,
            position: {
                x: clipPosition.x + clipSize.width + 96,
                y: clipPosition.y + (clipSize.height - TARGET_NODE_SIZE.height) / 2,
            },
            width: TARGET_NODE_SIZE.width,
            height: TARGET_NODE_SIZE.height,
            metadata: {
                ...targetMetadata,
                generationMode: "video",
                status: "idle",
                prompt: plan.prompt,
                composerContent: plan.prompt,
                model: plan.model,
                ...(plan.config.videoChannelId ? { channelId: plan.config.videoChannelId } : {}),
                seconds: plan.seconds,
                size: plan.size,
                videoEditOperation: plan.operation,
                ...(plan.operation === "reference_to_video" ? { videoReferenceMode: "all" as const } : {}),
            },
        };
        if (!ports.commitDerived(latest, [clipNode, targetNode], [{ fromId: clipNodeId, toId: targetNodeId }, { fromId: latest.id, toId: clipNodeId }])) {
            throw new Error("源视频已变化或已锁定，无法写入参考片段");
        }
        return {
            clipNodeId,
            targetNodeId,
            plan,
            detail: `已截取参考片段并创建待生成节点（${plan.range.startMs / 1000}s - ${plan.range.endMs / 1000}s），确认后手动提交生成`,
        };
    }

    return { createSegment };
}

export type VideoSegmentService = ReturnType<typeof createVideoSegmentService>;
