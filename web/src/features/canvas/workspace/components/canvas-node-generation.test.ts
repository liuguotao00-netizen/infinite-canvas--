import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "../../../../shared/types/canvas";
import { buildNodeGenerationContext } from "./canvas-node-generation";

function image(id: string): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: `/${id}`, storageKey: `resource:${id}`, composerContent: "" } };
}

test("uploaded image without @ mention sends no self reference", () => {
    const source = image("source");
    const context = buildNodeGenerationContext("source", [source], [], "一只猫");
    assert.deepEqual(context.referenceImages.map((item) => item.id), []);
});

test("@图片1 on a standalone image includes itself", () => {
    const source = image("source");
    const context = buildNodeGenerationContext("source", [source], [], "把 @图片1 改成夜景");
    assert.deepEqual(context.referenceImages.map((item) => item.id), ["source"]);
});

test("incoming logo+person with @图片2 only sends person", () => {
    const nodes = [image("logo"), image("person"), image("source")];
    const connections: CanvasConnection[] = [
        { id: "1", fromNodeId: "logo", toNodeId: "source" },
        { id: "2", fromNodeId: "person", toNodeId: "source" },
    ];
    const context = buildNodeGenerationContext("source", nodes, connections, "参考 @图片2");
    assert.deepEqual(context.referenceImages.map((item) => item.id), ["person"]);
});

test("bare 图片1 is not a mention", () => {
    const source = image("source");
    const context = buildNodeGenerationContext("source", [source], [], "图片1 一只猫");
    assert.deepEqual(context.referenceImages.map((item) => item.id), []);
});

test("unresolved @图片9 throws", () => {
    const source = image("source");
    assert.throws(() => buildNodeGenerationContext("source", [source], [], "参考 @图片9"), /@图片9/);
});

test("实际生成上下文按稳定资源身份去重，并区分首尾帧、蒙版与普通参考", () => {
    const mask: CanvasNodeData = {
        id: "mask",
        type: CanvasNodeType.Image,
        title: "蒙版",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "/mask", storageKey: "resource:mask-node" },
    };
    const duplicate: CanvasNodeData = {
        id: "duplicate",
        type: CanvasNodeType.Image,
        title: "重复源",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "/source-preview", storageKey: "resource:source" },
    };
    const source: CanvasNodeData = {
        ...image("source"),
            metadata: {
                ...image("source").metadata,
                generationSpec: {
                    version: 1,
                    mode: "image",
                    prompt: "按绑定生成",
                    options: {},
                    textInputMode: "prompt-only",
                    referenceBindings: [
                        { id: "frame", nodeId: "logo", mediaType: "image", role: "first-frame", order: 0, resolution: "latest" },
                        { id: "mask", nodeId: "mask", mediaType: "image", role: "mask", order: 1, resolution: "snapshot" },
                        { id: "ref", nodeId: "duplicate", mediaType: "image", role: "reference", order: 2, resolution: "latest" },
                    ],
                },
            },
        };
        const connections: CanvasConnection[] = [
            { id: "1", fromNodeId: "logo", toNodeId: "source" },
            { id: "2", fromNodeId: "mask", toNodeId: "source" },
            { id: "3", fromNodeId: "duplicate", toNodeId: "source" },
        ];
        const context = buildNodeGenerationContext("source", [source, image("logo"), mask, duplicate], connections, "按绑定生成");
        assert.deepEqual(context.referenceImages.map((item) => item.id), ["duplicate"]);
        assert.equal(context.firstFrame?.id, "logo");
        assert.equal(context.lastFrame, null);
        assert.equal(context.mask?.id, "mask");
        assert.equal(context.mask?.role, "mask");
        assert.equal(context.imageCount, 3);
    });

    test("无合同时同资源多连线只消费一次，标签与预览地址不重复计数", () => {
        const target = image("target");
        const duplicate: CanvasNodeData = {
            id: "duplicate",
            type: CanvasNodeType.Image,
            title: "重复源",
            position: { x: 0, y: 0 },
            width: 100,
            height: 100,
            metadata: { content: "/logo-preview.png", storageKey: "resource:logo" },
        };
        const connections: CanvasConnection[] = [
            { id: "1", fromNodeId: "logo", toNodeId: "target" },
            { id: "2", fromNodeId: "duplicate", toNodeId: "target" },
        ];
        const context = buildNodeGenerationContext("target", [image("logo"), duplicate, target], connections, "生成");
        assert.deepEqual(context.referenceImages.map((item) => item.id), ["logo"]);
        assert.equal(context.imageCount, 1);
    });

test("视频文生模式过滤媒体引用，首尾帧模式只保留帧与文本", () => {
    const textNode: CanvasNodeData = { id: "text", type: CanvasNodeType.Text, title: "提示", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: "镜头推进" } };
    const video = (metadata: CanvasNodeData["metadata"]): CanvasNodeData => ({ id: "video", type: CanvasNodeType.Video, title: "视频", position: { x: 0, y: 0 }, width: 100, height: 100, metadata });
    const nodes = [image("start"), image("end"), textNode, video({ videoReferenceMode: "text" })];
    const connections: CanvasConnection[] = [
        { id: "1", fromNodeId: "start", toNodeId: "video" },
        { id: "2", fromNodeId: "end", toNodeId: "video" },
        { id: "3", fromNodeId: "text", toNodeId: "video" },
    ];
    const textMode = buildNodeGenerationContext("video", [nodes[0], nodes[1], textNode, video({ videoReferenceMode: "text" })], connections, "生成");
    assert.deepEqual(textMode.referenceImages, []);
    assert.equal(textMode.textCount, 1);
    assert.match(textMode.prompt, /镜头推进/);
    const frameVideo = video({ videoReferenceMode: "frames", firstFrameNodeId: "start", lastFrameNodeId: "end" });
    const frameMode = buildNodeGenerationContext("video", [nodes[0], nodes[1], textNode, frameVideo], connections, "生成");
    assert.deepEqual(frameMode.referenceImages, []);
    assert.equal(frameMode.firstFrame?.id, "start");
    assert.equal(frameMode.lastFrame?.id, "end");
    assert.equal(frameMode.imageCount, 2);
});
