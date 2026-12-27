import { createDeliveryReceipt, stableResourceIdentity } from "@/shared/lib/delivery-receipt";
import type { CanvasDeliveryReceipt, CanvasNodeData, CanvasNodeMetadata } from "@/shared/types/canvas";

/** 画布节点级交付回执检查与盖戳规则；基础回执构造统一复用 @/shared/lib/delivery-receipt。 */

function nodeHasResource(node: CanvasNodeData, resourceKey?: string) {
    if (!resourceKey) return Boolean(node.metadata?.content?.trim() || node.metadata?.storageKey?.trim());
    const target = stableResourceIdentity(resourceKey) || resourceKey.split("?")[0];
    if (!target) return Boolean(node.metadata?.content?.trim() || node.metadata?.storageKey?.trim());
    return Boolean(node.metadata?.storageKey === target || node.metadata?.content === target || node.metadata?.content === resourceKey);
}

/**
 * 写入前核对目标是否已完成交付：
 * - 回执键一致且目标存在 → 已交付；
 * - 回执丢失但目标已持有同一资源身份 → 视为已交付（先核对目标，禁止重复追加）。
 */
export function deliveryAlreadyDelivered(nodes: readonly CanvasNodeData[], receipt: CanvasDeliveryReceipt): boolean {
    const target = nodes.find((node) => node.id === receipt.targetNodeId);
    if (!target) return false;
    if (target.metadata?.deliveryReceipt?.receiptKey === receipt.receiptKey) return true;
    return nodeHasResource(target, receipt.resourceKey);
}

/** 给目标节点盖回执；target 不存在时保持原集合，不隐式追加新节点。 */
export function stampDeliveryReceipt(nodes: readonly CanvasNodeData[], receipt: CanvasDeliveryReceipt): CanvasNodeData[] {
    let changed = false;
    const next = nodes.map((node) => {
        if (node.id !== receipt.targetNodeId) return node;
        if (node.metadata?.deliveryReceipt?.receiptKey === receipt.receiptKey) return node;
        changed = true;
        return { ...node, metadata: { ...node.metadata, deliveryReceipt: receipt } };
    });
    return changed ? next : [...nodes];
}


/** 派生媒体工具输出身份：优先任务/占位任务键，其次源节点+工具语义+时间/标题稳定槽位。 */
function derivedTargetSlot(source: CanvasNodeData, child: CanvasNodeData) {
    const metadata = child.metadata;
    const taskId = metadata?.taskId?.trim();
    const clientTaskId = metadata?.clientTaskId?.trim();
    if (taskId) return { sourceKind: "task" as const, taskId, stepId: "" };
    if (clientTaskId) return { sourceKind: "task" as const, taskId: clientTaskId, stepId: "" };
    const tool = metadata?.videoFrameSourceNodeId
        ? `frame:${metadata.videoFrameTimeMs ?? ""}`
        : metadata?.copiedFromNodeId
          ? "copy"
          : metadata?.videoEditOperation
            ? `video:${metadata.videoEditOperation}`
            : metadata?.imageLayer?.groupId
              ? `layer:${metadata.imageLayer.outputIndex ?? 0}`
              : "derived";
    return { sourceKind: "media-tool" as const, taskId: undefined, stepId: `${source.id}:${tool}:${child.title || child.id}` };
}

function derivedResourceKey(metadata: CanvasNodeMetadata | undefined) {
    const storageKey = metadata?.storageKey?.trim() || "";
    if (storageKey) return storageKey;
    const content = metadata?.content?.trim() || "";
    if (content && !content.startsWith("data:")) return content;
    return metadata?.assetId?.trim() || "";
}

/** 为媒体工具/Agent 派生节点生成并盖上交付回执；没有稳定资源或任务身份时保持原节点。 */
export function stampDerivedDeliveryReceipts(source: CanvasNodeData, children: readonly CanvasNodeData[], now?: string): CanvasNodeData[] {
    return children.map((child) => {
        if (child.metadata?.deliveryReceipt) return child;
        const resourceKey = derivedResourceKey(child.metadata);
        const metadata = child.metadata;
        if (!resourceKey && !metadata?.taskId && !metadata?.clientTaskId) return child;
        const slot = derivedTargetSlot(source, child);
        const receipt = createDeliveryReceipt({
            sourceKind: slot.sourceKind,
            ...(slot.taskId ? { taskId: slot.taskId } : {}),
            ...(slot.stepId ? { stepId: slot.stepId } : {}),
            outputIndex: metadata?.imageLayer?.outputIndex ?? metadata?.videoFrameTimeMs ?? 0,
            targetNodeId: child.id,
            intent: metadata?.videoFrameSourceNodeId || metadata?.layerDecomposition?.sourceNodeId ? "sidecar" : "append-node",
            ...(resourceKey ? { resourceKey } : {}),
            now,
        });
        return { ...child, metadata: { ...metadata, deliveryReceipt: receipt } };
    });
}

/** 同一物化输出是否已交付到画布：回执键或来源/输出/意图/资源身份已存在则跳过重复追加。 */
export function deliveryOutputAlreadyExists(nodes: readonly CanvasNodeData[], receipt: CanvasDeliveryReceipt | undefined): boolean {
    if (!receipt) return false;
    const outputKey = [receipt.sourceKind, receipt.taskId || receipt.stepId || "", receipt.outputIndex, receipt.intent, receipt.resourceKey || ""].join("|");
    return nodes.some((node) => {
        const existing = node.metadata?.deliveryReceipt;
        if (!existing) return false;
        if (existing.receiptKey === receipt.receiptKey) return true;
        return [existing.sourceKind, existing.taskId || existing.stepId || "", existing.outputIndex, existing.intent, existing.resourceKey || ""].join("|") === outputKey;
    });
}
