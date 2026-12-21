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
