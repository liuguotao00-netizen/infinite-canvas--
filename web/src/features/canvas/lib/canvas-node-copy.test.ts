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

test("isolateCopiedNodeMetadata 与 prepareCanvasNodeForClipboard 彻底清除全部 videoDraft* 字段", () => {
    const draftNode: CanvasNodeData = {
        id: "vid-1",
        type: CanvasNodeType.Video,
        title: "样片节点",
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata: {
            status: "success",
            content: "https://cdn.example/draft.mp4",
            storageKey: "resource:draft-1",
            taskId: "task-draft-1",
            videoDraft: true,
            videoDraftStage: "draft_ready",
            videoDraftSourceTaskId: "task-draft-1",
            videoDraftResolution: "1080p",
            videoDraftError: "升级超时",
            videoDraftReferenceOnly: true,
        },
    };
    const duplicated = isolateCopiedNodeMetadata(draftNode, new Map([["vid-1", "vid-2"]]));
    const clipboard = prepareCanvasNodeForClipboard(draftNode);
    for (const meta of [duplicated, clipboard.metadata!]) {
        assert.equal(meta.videoDraft, undefined);
        assert.equal(meta.videoDraftStage, undefined);
        assert.equal(meta.videoDraftSourceTaskId, undefined);
        assert.equal(meta.videoDraftResolution, undefined);
        assert.equal(meta.videoDraftError, undefined);
        assert.equal(meta.videoDraftReferenceOnly, undefined);
    }
});

test("clearMediaResult 为 true 时同步删除 mask、references 与悬空 generationType=edit，保留原媒体复制则原样保留", () => {
    const regionEditNode: CanvasNodeData = {
        id: "img-edit-1",
        type: CanvasNodeType.Image,
        title: "局部编辑图",
        position: { x: 0, y: 0 },
        width: 240,
        height: 240,
        metadata: {
            status: "success",
            prompt: "把帽子改成红色",
            content: "https://cdn.example/edited.png",
            storageKey: "resource:edited-1",
            generationType: "edit",
            mask: "resource:mask-1",
            references: ["resource:ref-1"],
        },
    };

    const duplicatedWithMedia = isolateCopiedNodeMetadata(regionEditNode, new Map([["img-edit-1", "img-edit-2"]]));
    assert.equal(duplicatedWithMedia.mask, "resource:mask-1");
    assert.deepEqual(duplicatedWithMedia.references, ["resource:ref-1"]);
    assert.equal(duplicatedWithMedia.generationType, "edit");

    const cleared = isolateCopiedNodeMetadata(regionEditNode, new Map([["img-edit-1", "img-edit-3"]]), { clearMediaResult: true });
    const clipboard = prepareCanvasNodeForClipboard(regionEditNode);
    for (const meta of [cleared, clipboard.metadata!]) {
        assert.equal(meta.content, undefined);
        assert.equal(meta.storageKey, undefined);
        assert.equal(meta.mask, undefined);
        assert.equal(meta.references, undefined);
        assert.equal(meta.generationType, undefined);
        assert.equal(meta.prompt, "把帽子改成红色");
    }

    // 非 edit 的普通 generationType 仍正常保留
    const genNode: CanvasNodeData = {
        ...regionEditNode,
        type: CanvasNodeType.Panorama,
        metadata: {
            ...regionEditNode.metadata,
            generationType: "generation",
        },
    };
    const copiedPanorama = prepareCanvasNodeForClipboard(genNode);
    assert.equal(copiedPanorama.metadata?.content, undefined);
    assert.equal(copiedPanorama.metadata?.storageKey, undefined);
    assert.equal(copiedPanorama.metadata?.mask, undefined);
    assert.equal(copiedPanorama.metadata?.references, undefined);
    assert.equal(copiedPanorama.metadata?.generationType, "generation");
});
