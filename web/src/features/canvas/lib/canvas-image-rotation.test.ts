import assert from "node:assert/strict";
import { test } from "vitest";

import { currentMediaVersion } from "./canvas-media-versions";
import { applyCanvasImageRotation, canRotateCanvasImage, commitCanvasImageRotation, currentImageRotation, imageRotationSourceKey, nextImageQuarterTurns } from "./canvas-image-rotation";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

function imageNode(partial: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return {
        id: "image-1",
        type: CanvasNodeType.Image,
        title: "图",
        position: { x: 10, y: 20 },
        width: 200,
        height: 100,
        metadata: { content: "https://cdn.example/a.png", storageKey: "resource:a", status: "success", naturalWidth: 200, naturalHeight: 100 },
        ...partial,
    };
}

test("quarter turns wrap and restore", () => {
    assert.equal(nextImageQuarterTurns(0, 1), 1);
    assert.equal(nextImageQuarterTurns(3, 1), 0);
    assert.equal(nextImageQuarterTurns(0, -1), 3);
    assert.equal(nextImageQuarterTurns(2, 0), 0);
});

test("rotation swaps node size around the same center", () => {
    const node = imageNode();
    const rotated = applyCanvasImageRotation(node, {
        quarterTurns: 1,
        original: { content: "https://cdn.example/a.png", storageKey: "resource:a", width: 200, height: 100 },
        variants: { 1: { content: "https://cdn.example/b.png", storageKey: "resource:b", width: 100, height: 200, bytes: 12, mimeType: "image/png" } },
    });
    assert.equal(rotated.width, 100);
    assert.equal(rotated.height, 200);
    assert.equal(rotated.position.x, 60);
    assert.equal(rotated.position.y, -30);
    assert.equal(rotated.metadata?.storageKey, "resource:b");
    assert.equal(currentImageRotation(rotated)?.quarterTurns, 1);
    // 旋转后当前版本必须指向旋转后的资源。
    assert.equal(currentMediaVersion(rotated)?.media.storageKey, "resource:b");
    assert.equal(rotated.metadata?.mediaVersions?.length, 2);
    assert.equal(rotated.metadata?.mediaRecipe?.steps[0]?.kind, "rotate");
    assert.equal(rotated.metadata?.mediaRecipe?.steps[0]?.kind === "rotate" ? rotated.metadata.mediaRecipe.steps[0].quarterTurns : 0, 1);
    assert.equal(rotated.metadata?.mediaRecipe?.source.resourceId, "resource:a");
});

test("replacing the image drops the saved rotation identity", () => {
    const rotated = applyCanvasImageRotation(imageNode(), {
        quarterTurns: 1,
        original: { content: "https://cdn.example/a.png", storageKey: "resource:a", width: 200, height: 100 },
        variants: { 1: { content: "https://cdn.example/b.png", storageKey: "resource:b", width: 100, height: 200, bytes: 12, mimeType: "image/png" } },
    });
    const replaced = { ...rotated, metadata: { ...rotated.metadata, content: "https://cdn.example/c.png", storageKey: "resource:c" } };
    assert.equal(currentImageRotation(replaced), undefined);
});

test("commit ignores a stale source key", () => {
    const node = imageNode();
    const rotation = {
        quarterTurns: 1 as const,
        original: { content: "https://cdn.example/a.png", storageKey: "resource:a", width: 200, height: 100 },
        variants: { 1: { content: "https://cdn.example/b.png", storageKey: "resource:b", width: 100, height: 200, bytes: 12, mimeType: "image/png" } },
    };
    const next = commitCanvasImageRotation([node], node.id, "stale", rotation);
    assert.equal(next[0], node);
    assert.equal(canRotateCanvasImage(node), true);
    assert.equal(imageRotationSourceKey(node).endsWith(":0"), true);
});
