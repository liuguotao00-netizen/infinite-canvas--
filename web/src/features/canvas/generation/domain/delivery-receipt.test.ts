import { expect, test } from "vitest";
import { createDeliveryReceipt } from "@/shared/lib/delivery-receipt";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { deliveryAlreadyDelivered, stampDeliveryReceipt } from "./delivery-receipt";

function imageNode(id: string, content: string, storageKey = ""): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content, ...(storageKey ? { storageKey } : {}), status: "success" } };
}

test("写入前先核对目标：已有回执或目标持有同一资源即视为已交付，盖回执幂等", () => {
    const receipt = createDeliveryReceipt({ sourceKind: "task", taskId: "task-1", outputIndex: 0, targetNodeId: "node-a", intent: "replace", resourceKey: "resource:r1" });
    const delivered = stampDeliveryReceipt([imageNode("node-a", "https://cdn.example/a.png?sig=1", "resource:r1")], receipt);
    expect(delivered[0].metadata?.deliveryReceipt?.receiptKey).toBe(receipt.receiptKey);
    expect(deliveryAlreadyDelivered(delivered, receipt)).toBe(true);
    // 回执丢失但目标已持有同一资源：先核对目标，不重复追加。
    const withoutReceipt = [imageNode("node-a", "https://cdn.example/a.png", "resource:r1")];
    expect(deliveryAlreadyDelivered(withoutReceipt, receipt)).toBe(true);
    // 目标持有其他资源：需要交付。
    expect(deliveryAlreadyDelivered([imageNode("node-a", "https://cdn.example/old.png", "resource:old")], receipt)).toBe(false);
    // 目标不存在不隐式创建。
    expect(deliveryAlreadyDelivered([], receipt)).toBe(false);
    expect(stampDeliveryReceipt([imageNode("node-b", "https://cdn.example/b.png")], receipt)[0].metadata?.deliveryReceipt).toBeUndefined();
    expect(stampDeliveryReceipt(delivered, receipt)[0]).toBe(delivered[0]);
});
