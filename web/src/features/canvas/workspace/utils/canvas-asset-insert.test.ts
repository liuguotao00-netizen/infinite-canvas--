import { expect, test } from "vitest";
import { CanvasNodeType, type CanvasNodeData, type InsertAssetPayload } from "@/shared/types/canvas";
import { applyCanvasAssetPayload } from "./canvas-asset-insert";

function mediaNode(): CanvasNodeData {
    return {
        id: "node-1",
        type: CanvasNodeType.Image,
        title: "旧图",
        position: { x: 100, y: 80 },
        width: 320,
        height: 240,
        metadata: { content: "resource:old", storageKey: "resource:old", status: "success", naturalWidth: 800, naturalHeight: 600, taskId: "old-task" },
    };
}

test("素材选择器插入媒体节点一次构造完整节点并按中心定位", () => {
    const payload: InsertAssetPayload = { kind: "video", url: "/api/resources/v1/file", storageKey: "resource:v1", title: "视频素材", width: 1280, height: 720, assetId: "asset-v1", source: "asset" };
    const result = applyCanvasAssetPayload([], payload, { id: "video-1", center: { x: 500, y: 400 } });
    expect(result?.replaced).toBe(false);
    expect(result?.nodeId).toBe("video-1");
    expect(result?.nodes).toHaveLength(1);
    expect(result?.nodes[0]).toMatchObject({ id: "video-1", type: CanvasNodeType.Video, title: "视频素材", metadata: { content: "/api/resources/v1/file", storageKey: "resource:v1", assetId: "asset-v1", status: "success" } });
    const node = result!.nodes[0];
    expect(node.position.x + node.width / 2).toBeCloseTo(500, 0);
    expect(node.position.y + node.height / 2).toBeCloseTo(400, 0);
});

test("同 ID 原子替换保留位置并将旧媒体登记为版本，锁定节点拒绝替换", () => {
    const payload: InsertAssetPayload = { kind: "image", dataUrl: "resource:new", storageKey: "resource:new", title: "新图", width: 1024, height: 768, assetId: "asset-new", source: "asset" };
    const result = applyCanvasAssetPayload([mediaNode()], payload, { center: { x: 0, y: 0 }, replaceNodeId: "node-1", metadata: { prompt: "保留提示" } });
    expect(result?.replaced).toBe(true);
    expect(result?.nodes).toHaveLength(1);
    const next = result!.nodes[0];
    expect(next.position).toEqual({ x: 100, y: 80 });
    expect(next.metadata?.storageKey).toBe("resource:new");
    expect(next.metadata?.assetId).toBe("asset-new");
    expect(next.metadata?.prompt).toBe("保留提示");
    expect(next.metadata?.taskId).toBeUndefined();
    expect(next.metadata?.mediaVersions?.map((version) => version.media.storageKey)).toEqual(["resource:old", "resource:new"]);
    const locked = { ...mediaNode(), metadata: { ...mediaNode().metadata, locked: true } };
    expect(applyCanvasAssetPayload([locked], payload, { center: { x: 0, y: 0 }, replaceNodeId: "node-1" })).toBeNull();
});

test("无新素材 ID 的替换会清除旧资产绑定与任务/回执/派生残留", () => {
    const existing: CanvasNodeData = {
        ...mediaNode(),
        metadata: {
            ...mediaNode().metadata,
            assetId: "asset-old",
            clientTaskId: "client-old",
            taskBackend: "workflow",
            deliveryReceipt: { receiptKey: "old", sourceKind: "task", outputIndex: 0, targetNodeId: "node-1", intent: "replace", createdAt: "2026-01-01T00:00:00Z" },
            generationEffectKeys: ["old:node-1"],
            videoDraft: true,
            isBatchRoot: true,
            batchChildIds: ["child"],
            previewContent: "https://cdn.example/old-preview.png",
            imageRotation: { quarterTurns: 1, original: { content: "x", width: 10, height: 10 } },
        },
    };
    const payload: InsertAssetPayload = { kind: "image", dataUrl: "resource:new", storageKey: "resource:new", title: "新图", width: 1024, height: 768, source: "asset" };
    const next = applyCanvasAssetPayload([existing], payload, { center: { x: 0, y: 0 }, replaceNodeId: "node-1" })!.nodes[0];
    expect(next.metadata).toMatchObject({ content: "resource:new", storageKey: "resource:new", status: "success" });
    for (const key of ["assetId", "clientTaskId", "taskBackend", "deliveryReceipt", "generationEffectKeys", "videoDraft", "isBatchRoot", "batchChildIds", "previewContent", "imageRotation"] as const) {
        expect(next.metadata?.[key], key).toBeUndefined();
    }
});
