import assert from "node:assert/strict";
import { test } from "vitest";

import { commitCanvasGenerationResult } from "./canvas-generation-result";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

function node(partial: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return {
        id: "node-1",
        type: CanvasNodeType.Image,
        title: "图",
        position: { x: 0, y: 0 },
        width: 100,
        height: 80,
        metadata: { status: "loading", taskId: "task-1" },
        ...partial,
    };
}

test("generation commit keeps live geometry edits", () => {
    const before = node();
    const live = node({ width: 140, height: 90, position: { x: 12, y: 8 }, metadata: { status: "loading", taskId: "task-1", freeResize: true } });
    const result = node({ width: 200, height: 100, metadata: { status: "success", taskId: "task-1", content: "https://cdn.example/a.png", storageKey: "resource:a" } });
    const committed = commitCanvasGenerationResult([live], before, result, "task-1");
    assert.equal(committed[0]?.width, 140);
    assert.equal(committed[0]?.height, 90);
    assert.equal(committed[0]?.position.x, 12);
    assert.equal(committed[0]?.metadata?.content, "https://cdn.example/a.png");
});

test("generation commit rejects a node rebound to another task", () => {
    const before = node();
    const live = node({ metadata: { status: "loading", taskId: "task-2" } });
    const result = node({ metadata: { status: "success", taskId: "task-1", content: "https://cdn.example/a.png" } });
    assert.throws(() => commitCanvasGenerationResult([live], before, result, "task-1"));
});
