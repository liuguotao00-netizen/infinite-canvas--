import { expect, test } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { applyBatchPrimary } from "../../workspace/utils/canvas-node-helpers";

function child(id: string, content: string): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content, storageKey: `resource:${id}`, status: "success", batchRootId: "root" } };
}

test("批次候选指定为当前主图时只切换主图投影与主图指针", () => {
    const root: CanvasNodeData = {
        id: "root",
        type: CanvasNodeType.Image,
        title: "批次",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { isBatchRoot: true, batchChildIds: ["a", "b"], primaryImageId: "a", content: "/a", storageKey: "resource:a", status: "success" },
    };
    const promoted = applyBatchPrimary(root, child("b", "/b"));
    expect(promoted.metadata?.primaryImageId).toBe("b");
    expect(promoted.metadata?.content).toBe("/b");
    expect(promoted.metadata?.storageKey).toBe("resource:b");
    expect(promoted.metadata?.batchChildIds).toEqual(["a", "b"]);
});
