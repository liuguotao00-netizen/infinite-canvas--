import { catalogVideoCapability, videoDurationHint, videoSecondsAllowed } from "@/lib/catalog-capability";
import { canvasNodePrompt } from "./canvas-resource-references";
import { canvasNodeHasDurableGenerationResult } from "@/app/(user)/canvas/canvas-generation-task-sync";
import { interruptFileUpload } from "@/lib/canvas/canvas-file-upload";
import { canvasVideoTaskId } from "@/app/(user)/canvas/canvas-generation-task-sync";
import { isCanvasImageNodeType } from "./canvas-panorama";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import type { AiConfig } from "@/lib/model-config-pure";

const NODE_STATUS_SUCCESS = "success" as const;

export function canvasAgentNodeSummary(node: CanvasNodeData) {
    const content = node.metadata?.content || "";
    const isText = node.type === CanvasNodeType.Text;
    return {
        id: node.id,
        type: node.type,
        title: node.title,
        text: isText ? content.slice(0, 4000) : undefined,
        mediaUrl: !isText && content && !content.startsWith("data:") ? content : undefined,
        hasMedia: !isText ? Boolean(content) : undefined,
        status: node.metadata?.status || "idle",
        prompt: canvasNodePrompt(node).slice(0, 4000),
        model: node.metadata?.model,
        size: node.metadata?.size,
        seconds: node.metadata?.seconds,
        generateAudio: node.metadata?.generateAudio,
        taskId: canvasRecoverableTaskId(node) || undefined,
        progress: node.metadata?.progress,
        error: node.metadata?.errorDetails,
        groupId: node.metadata?.groupId,
    };
}

export function canvasAgentTaskSummary(node: CanvasNodeData) {
    const content = node.metadata?.content || "";
    return {
        type: node.type,
        status: node.metadata?.status || "idle",
        taskId: canvasRecoverableTaskId(node) || undefined,
        assetId: node.metadata?.assetId,
        progress: node.metadata?.progress,
        error: node.metadata?.errorDetails,
        mediaUrl: content && !content.startsWith("data:") ? content : undefined,
    };
}

export function canvasAgentVideoDurationHint(config: AiConfig, modelName: string) {
    return videoDurationHint(catalogVideoCapability(config, modelName, config.videoChannelId || config.activeChannelId));
}

export function validateCanvasAgentVideoSeconds(config: AiConfig, modelName: string, seconds: number) {
    if (!Number.isInteger(seconds)) return "视频总时长必须为整数秒";
    const video = catalogVideoCapability(config, modelName, config.videoChannelId || config.activeChannelId);
    if (videoSecondsAllowed(video, seconds)) return "";
    return `当前模型仅支持 ${videoDurationHint(video).range}`;
}

export function resetInterruptedGeneration(nodes: CanvasNodeData[]) {
    return nodes.map((node) => {
        if (node.metadata?.fileUpload === "uploading") return interruptFileUpload(node);
        if (node.metadata?.status === "error" && canvasNodeHasDurableGenerationResult(node.metadata)) {
            return { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS, errorDetails: undefined } };
        }
        if (node.metadata?.status === "loading" && !canvasRecoverableTaskId(node)) {
            return { ...node, metadata: { ...node.metadata, status: "error" as const, errorDetails: "页面刷新后生成已中断，请重新生成。" } };
        }
        return node;
    });
}

export function canvasRecoverableTaskId(node: CanvasNodeData) {
    if (node.type === CanvasNodeType.Video) return canvasVideoTaskId(node.metadata);
    if (isCanvasImageNodeType(node.type)) return node.metadata?.imageTaskId || "";
    if (node.type === CanvasNodeType.Audio) return node.metadata?.audioTaskId || "";
    return "";
}
