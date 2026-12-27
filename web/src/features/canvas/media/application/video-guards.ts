import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

/** 视频原件身份：storageKey 与临时 content 共同参与校验，任一变化都视为换源。 */
export function videoSourceIdentity(metadata: CanvasNodeData["metadata"] | undefined) {
    return JSON.stringify([metadata?.storageKey || "", metadata?.content || ""]);
}

/** 视频处理/派生前的统一可用性校验：类型、锁定、上传/生成中间态与原件存在性。 */
export function assertProcessableVideoNode(node: CanvasNodeData | undefined, sourceKey?: string): CanvasNodeData {
    if (!node || node.type !== CanvasNodeType.Video) throw new Error("需要可用的视频节点");
    if (node.metadata?.locked) throw new Error("源视频已锁定，请先解锁");
    if (node.metadata?.status === "loading" || node.metadata?.status === "stopping") throw new Error("源视频仍在生成中，请稍候");
    if (node.metadata?.fileUpload) throw new Error("源视频尚未上传完成");
    if (!node.metadata?.content?.trim() && !node.metadata?.storageKey?.trim()) throw new Error("找不到视频原件，请重新上传或生成视频");
    if (sourceKey !== undefined && videoSourceIdentity(node.metadata) !== sourceKey) throw new Error("源视频已变化，请重新操作");
    return node;
}
