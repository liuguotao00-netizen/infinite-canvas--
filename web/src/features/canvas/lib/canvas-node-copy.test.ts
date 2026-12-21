import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

import { isolateCopiedNodeMetadata, nextCopiedNodeTitle, prepareCanvasNodeForClipboard } from "./canvas-node-copy";

test("nextCopiedNodeTitle increments _copy suffix", () => {
    const titles = ["节点A", "节点A_copy1", "节点A_copy3"];
    assert.equal(nextCopiedNodeTitle("节点A", titles), "节点A_copy4");
    assert.equal(nextCopiedNodeTitle("节点A Copy", titles), "节点A_copy4");
});

test("isolateCopiedNodeMetadata strips versions and task fields", () => {
    const node: CanvasNodeData = {
        id: "img-1",
        type: CanvasNodeType.Image,
        title: "源图",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: {
            status: "success",
            taskId: "task-old",
            content: "https://cdn.example/a.png",
            mediaVersions: [{ id: "v1", number: 1, createdAt: "2020-01-01T00:00:00.000Z", source: "upload", media: { content: "x" } }],
            currentMediaVersionId: "v1",
            batchRootId: "batch-1",
            isBatchRoot: true,
        },
    };
    const metadata = isolateCopiedNodeMetadata(node, new Map([["img-1", "img-2"]]));
    assert.equal(metadata.taskId, undefined);
    assert.equal(metadata.mediaVersions, undefined);
    assert.equal(metadata.currentMediaVersionId, undefined);
    assert.equal(metadata.batchRootId, undefined);
    assert.equal(metadata.isBatchRoot, undefined);
    assert.equal(metadata.copiedFromNodeId, "img-1");
    assert.equal(metadata.generationResultPlacement, "replace-node");
    assert.equal(metadata.content, "https://cdn.example/a.png");
});

test("prepareCanvasNodeForClipboard clears generated media result for media nodes", () => {
    const node: CanvasNodeData = {
        id: "img-1",
        type: CanvasNodeType.Image,
        title: "源图",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: {
            status: "success",
            prompt: "保留提示词",
            content: "https://cdn.example/a.png",
            storageKey: "resource:img-1",
            generationEffectKeys: ["task-1:img-1"],
            batchRootId: "batch-1",
        },
    };
    const copied = prepareCanvasNodeForClipboard(node);
    assert.equal(copied.metadata?.status, "idle");
    assert.equal(copied.metadata?.prompt, "保留提示词");
    assert.equal(copied.metadata?.content, undefined);
    assert.equal(copied.metadata?.storageKey, undefined);
    assert.equal(copied.metadata?.generationEffectKeys, undefined);
    assert.equal(copied.metadata?.copiedFromNodeId, "img-1");
    // 原节点不被修改
    assert.equal(node.metadata?.content, "https://cdn.example/a.png");
});
