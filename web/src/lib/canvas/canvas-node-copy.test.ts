import assert from "node:assert/strict";
import test from "node:test";

import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

import { isolateCopiedNodeMetadata, nextCopiedNodeTitle } from "./canvas-node-copy";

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