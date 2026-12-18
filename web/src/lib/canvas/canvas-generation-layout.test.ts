import assert from "node:assert/strict";
import test from "node:test";

import { CanvasNodeType, type CanvasNodeData } from "../../types/canvas";
import { canGenerateImageInPlace, canGenerateMediaInPlace } from "./canvas-generation-layout";

function node(partial: Partial<CanvasNodeData> & Pick<CanvasNodeData, "type">): CanvasNodeData {
    return { id: "n", title: "节点", position: { x: 0, y: 0 }, width: 100, height: 100, ...partial };
}

test("generation placement follows yingce media result rules", () => {
    const generated = node({ type: CanvasNodeType.Image, metadata: { content: "/api/resources/a/file", generationType: "edit", imageTaskId: "task-1" } });
    const upload = node({ type: CanvasNodeType.Image, metadata: { content: "/api/resources/b/file", originalFileName: "photo.png" } });
    const stored = node({ type: CanvasNodeType.Image, metadata: { storageKey: "resource:image" } });
    const empty = node({ type: CanvasNodeType.Image, metadata: {} });
    const copy = node({ type: CanvasNodeType.Image, metadata: { content: "/api/resources/c/file", generationResultPlacement: "replace-node" } });
    assert.equal(canGenerateImageInPlace(generated), true);
    assert.equal(canGenerateImageInPlace(generated, 4), false);
    assert.equal(canGenerateImageInPlace(upload), false);
    assert.equal(canGenerateImageInPlace(stored), false);
    assert.equal(canGenerateImageInPlace(empty), true);
    assert.equal(canGenerateImageInPlace(copy), true);
    assert.equal(canGenerateMediaInPlace(node({ type: CanvasNodeType.Video, metadata: { content: "/v", videoTaskId: "v1" } }), CanvasNodeType.Video), true);
    assert.equal(canGenerateMediaInPlace(node({ type: CanvasNodeType.Video, metadata: { storageKey: "resource:video" } }), CanvasNodeType.Video), false);
    assert.equal(canGenerateMediaInPlace(node({ type: CanvasNodeType.Text, metadata: { content: "提示词" } }), CanvasNodeType.Image), false);
    assert.equal(canGenerateImageInPlace(node({ type: CanvasNodeType.Image, metadata: { content: "/a", isBatchRoot: true, generationType: "generation" } })), false);
});
