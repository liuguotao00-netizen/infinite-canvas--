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

test("prepareCanvasNodeForClipboard preserves persisted media result while stripping task, batch and transient blob", () => {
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
            content: "/api/resources/img-1/file",
            storageKey: "resource:img-1",
            naturalWidth: 1024,
            naturalHeight: 1024,
            generationEffectKeys: ["task-1:img-1"],
            batchRootId: "batch-1",
        },
    };
    const copied = prepareCanvasNodeForClipboard(node);
    assert.equal(copied.metadata?.status, "success");
    assert.equal(copied.metadata?.prompt, "保留提示词");
    assert.equal(copied.metadata?.content, "/api/resources/img-1/file");
    assert.equal(copied.metadata?.storageKey, "resource:img-1");
    assert.equal(copied.metadata?.naturalWidth, 1024);
    assert.equal(copied.metadata?.generationEffectKeys, undefined);
    assert.equal(copied.metadata?.batchRootId, undefined);
    assert.equal(copied.metadata?.copiedFromNodeId, "img-1");
    // 原节点不被修改
    assert.equal(node.metadata?.content, "/api/resources/img-1/file");

    // 仅有未落库的瞬态 blob: URL（无 storageKey）时清空防跨会话裂图
    const transientBlob: CanvasNodeData = {
        ...node,
        id: "img-blob",
        metadata: { status: "success", content: "blob:http://localhost/temp-1" },
    };
    const copiedBlob = prepareCanvasNodeForClipboard(transientBlob);
    assert.equal(copiedBlob.metadata?.content, undefined);
    assert.equal(copiedBlob.metadata?.status, "idle");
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

test("clearMediaResult 为 true 时清空媒体与蒙版；剪贴板复制保留成品图但剥离 mask、references 与悬空 generationType=edit", () => {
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
    assert.equal(cleared.content, undefined);
    assert.equal(cleared.storageKey, undefined);
    assert.equal(cleared.mask, undefined);
    assert.equal(cleared.references, undefined);
    assert.equal(cleared.generationType, undefined);
    assert.equal(cleared.prompt, "把帽子改成红色");

    // 剪贴板复制保留成品图，但剥离区域编辑蒙版与悬空 edit 状态
    const clipboard = prepareCanvasNodeForClipboard(regionEditNode);
    assert.equal(clipboard.metadata?.content, "https://cdn.example/edited.png");
    assert.equal(clipboard.metadata?.storageKey, "resource:edited-1");
    assert.equal(clipboard.metadata?.mask, undefined);
    assert.equal(clipboard.metadata?.references, undefined);
    assert.equal(clipboard.metadata?.generationType, undefined);
    assert.equal(clipboard.metadata?.prompt, "把帽子改成红色");

    // 非 edit 的普通 generationType 与持久化全景图内容均保留
    const genNode: CanvasNodeData = {
        ...regionEditNode,
        type: CanvasNodeType.Panorama,
        metadata: {
            ...regionEditNode.metadata,
            generationType: "generation",
        },
    };
    const copiedPanorama = prepareCanvasNodeForClipboard(genNode);
    assert.equal(copiedPanorama.metadata?.content, "https://cdn.example/edited.png");
    assert.equal(copiedPanorama.metadata?.storageKey, "resource:edited-1");
    assert.equal(copiedPanorama.metadata?.mask, undefined);
    assert.equal(copiedPanorama.metadata?.references, undefined);
    assert.equal(copiedPanorama.metadata?.generationType, "generation");
});
