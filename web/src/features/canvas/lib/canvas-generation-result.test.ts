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

test("已交付结果遇锁定、换源或目标删除不覆盖当前节点并保留任务中心可恢复结果", () => {
    const before = node();
    const result = node({ metadata: { status: "success", taskId: "task-1", content: "https://cdn.example/new.png", storageKey: "resource:new" } });
    const locked = node({ metadata: { status: "loading", taskId: "task-1", locked: true, content: "https://cdn.example/keep.png", storageKey: "resource:keep" } });
    assert.throws(() => commitCanvasGenerationResult([locked], before, result, "task-1"), /锁定.*任务中心/);
    assert.equal(locked.metadata?.content, "https://cdn.example/keep.png");
    assert.throws(() => commitCanvasGenerationResult([], before, result, "task-1"), /已删除.*任务中心/);
    const rebound = node({ metadata: { status: "loading", taskId: "task-2", content: "https://cdn.example/other.png" } });
    assert.throws(() => commitCanvasGenerationResult([rebound], before, result, "task-1"), /其他生成任务/);
    assert.equal(rebound.metadata?.content, "https://cdn.example/other.png");
});
