import { canvasNodeHasDurableGenerationResult } from "@/features/canvas/workspace/canvas-generation-task-sync";
import { interruptFileUpload } from "@/features/canvas/lib/canvas-file-upload";
import { isCanvasImageNodeType } from "./canvas-panorama";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const NODE_STATUS_SUCCESS = "success" as const;

export function resetInterruptedGeneration(nodes: CanvasNodeData[]) {
    return nodes.map((node) => {
        if (node.metadata?.fileUpload === "uploading") return interruptFileUpload(node);
        if (node.metadata?.status === "error" && canvasNodeHasDurableGenerationResult(node.metadata)) {
            return { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS, errorDetails: undefined } };
        }
        if (node.metadata?.status === "loading" && !node.metadata.clientTaskId && !canvasRecoverableTaskId(node)) {
            return { ...node, metadata: { ...node.metadata, status: "error" as const, errorDetails: "页面刷新后生成已中断，请重新生成。" } };
        }
        return node;
    });
}

function canvasRecoverableTaskId(node: CanvasNodeData) {
    if (node.type === CanvasNodeType.Video || isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Audio) return node.metadata?.taskId || "";
    return "";
}
