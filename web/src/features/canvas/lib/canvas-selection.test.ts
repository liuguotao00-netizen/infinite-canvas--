import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasNodeData, type SelectionBox } from "@/shared/types/canvas";
import {
    applyCanvasSelectionStrategy,
    canvasSelectionHitsBounds,
    createCanvasSelectionBounds,
    createCanvasSelectionSpatialIndexCache,
    offsetSelectedNodeBounds,
    resolveCanvasPointerIntent,
    resolveCanvasSelectionHitMode,
    resolveCanvasSelectionPreviewDelta,
    resolveCanvasSelectionStrategy,
    selectedNodesWorldBounds,
    type CanvasPointerIntent,
    type CanvasSelectionSpatialIndexCache,
} from "./canvas-selection";

function node(id: string, x: number, y: number, extra: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return { id, type: CanvasNodeType.Text, title: id, position: { x, y }, width: 100, height: 80, ...extra };
}

test("选择策略：默认 replace、Shift add、Ctrl/Meta toggle、Alt subtract", () => {
    assert.equal(resolveCanvasSelectionStrategy({ altKey: false, ctrlKey: false, metaKey: false, shiftKey: false }), "replace");
    assert.equal(resolveCanvasSelectionStrategy({ altKey: false, ctrlKey: false, metaKey: false, shiftKey: true }), "add");
    assert.equal(resolveCanvasSelectionStrategy({ altKey: false, ctrlKey: true, metaKey: false, shiftKey: false }), "toggle");
    assert.equal(resolveCanvasSelectionStrategy({ altKey: false, ctrlKey: false, metaKey: true, shiftKey: false }), "toggle");
    assert.equal(resolveCanvasSelectionStrategy({ altKey: true, ctrlKey: false, metaKey: false, shiftKey: true }), "subtract");

    assert.deepEqual([...applyCanvasSelectionStrategy(["a"], ["b"], "replace")], ["b"]);
    assert.deepEqual([...applyCanvasSelectionStrategy(["a"], ["b"], "add")].sort(), ["a", "b"]);
    assert.deepEqual([...applyCanvasSelectionStrategy(["a", "b"], ["b"], "subtract")], ["a"]);
    assert.deepEqual([...applyCanvasSelectionStrategy(["a"], ["a", "b"], "toggle")].sort(), ["b"]);
});

test("框选方向与命中模式：左拖 contain、右拖 intersect", () => {
    assert.equal(resolveCanvasSelectionHitMode(10, 100), "contain");
    assert.equal(resolveCanvasSelectionHitMode(100, 10), "intersect");
    const bounds = createCanvasSelectionBounds(100, 100, 10, 20);
    assert.deepEqual(bounds, { left: 10, top: 20, right: 100, bottom: 100 });
    const nodeBounds = { left: 50, top: 40, right: 160, bottom: 120 };
    assert.equal(canvasSelectionHitsBounds({ left: 0, top: 0, right: 100, bottom: 100 }, nodeBounds, "contain"), false);
    assert.equal(canvasSelectionHitsBounds({ left: 0, top: 0, right: 100, bottom: 100 }, nodeBounds, "intersect"), true);
    assert.equal(canvasSelectionHitsBounds({ left: 40, top: 30, right: 180, bottom: 140 }, nodeBounds, "contain"), true);
});

test("预览增量只标记相对初始选择的变化", () => {
    assert.deepEqual(resolveCanvasSelectionPreviewDelta(new Set(["a"]), new Set(["a", "b"]), "add"), { includeNodeIds: new Set(["b"]), removeNodeIds: new Set() });
    const toggle = resolveCanvasSelectionPreviewDelta(new Set(["a"]), new Set(["a", "b"]), "toggle");
    assert.deepEqual(toggle.includeNodeIds, new Set(["b"]));
    assert.deepEqual(toggle.removeNodeIds, new Set(["a"]));
    const replace = resolveCanvasSelectionPreviewDelta(new Set(["a"]), new Set(["b"]), "replace");
    assert.deepEqual(replace.includeNodeIds, new Set(["b"]));
    assert.deepEqual(replace.removeNodeIds, new Set(["a"]));
});

test("选择空间索引缓存复用未变数组并过滤折叠批次子节点与折叠分组子节点", () => {
    const cache: CanvasSelectionSpatialIndexCache = createCanvasSelectionSpatialIndexCache();
    const root = node("root", 0, 0, { metadata: { isBatchRoot: true, imageBatchExpanded: false } });
    const hidden = node("hidden", 10, 10, { metadata: { batchRootId: "root" } });
    const collapsedGroup = node("group-1", 0, 400, { type: CanvasNodeType.Group, width: 300, height: 56, metadata: { collapsed: true } });
    const hiddenGroupChild = node("group-child", 20, 460, { metadata: { groupId: "group-1" } });
    const visible = node("visible", 300, 300);
    const nodes = [root, hidden, collapsedGroup, hiddenGroupChild, visible];
    const index = cache.get(nodes);
    assert.equal(cache.get(nodes), index);
    assert.deepEqual(index.query({ left: 0, top: 0, right: 200, bottom: 200 }).map((item) => item.id), ["root"]);
    assert.deepEqual(index.query({ left: 0, top: 380, right: 320, bottom: 600 }).map((item) => item.id), ["group-1"]);
    assert.deepEqual(index.query({ left: 250, top: 250, right: 500, bottom: 390 }).map((item) => item.id), ["visible"]);
});

test("多选包围框与拖动偏移", () => {
    const bounds = selectedNodesWorldBounds([node("a", 0, 0), node("b", 200, 100)]);
    assert.deepEqual(bounds, { left: 0, top: 0, width: 300, height: 180, count: 2 });
    assert.equal(selectedNodesWorldBounds([node("a", 0, 0)]), null);
    assert.deepEqual(offsetSelectedNodeBounds(bounds!, { x: 10, y: -5 }), { left: 10, top: -5, width: 300, height: 180, count: 2 });
    assert.equal(offsetSelectedNodeBounds(bounds!, null), bounds);
});

test("指针意图：触摸平移、空格/中键/背景平移、修饰键框选", () => {
    const base = { altKey: false, boxSelectEnabled: true, button: 0, ctrlKey: false, metaKey: false, pointerType: "mouse", shiftKey: false, spacePressed: false };
    const intents: CanvasPointerIntent[] = [
        resolveCanvasPointerIntent({ ...base, background: true }),
        resolveCanvasPointerIntent({ ...base, background: true, boxSelectEnabled: false }),
        resolveCanvasPointerIntent({ ...base, background: false, spacePressed: true }),
        resolveCanvasPointerIntent({ ...base, background: true, pointerType: "touch" }),
        resolveCanvasPointerIntent({ ...base, background: false, pointerType: "touch" }),
    ];
    assert.deepEqual(intents, ["select", "pan", "pan", "pan", "ignore"]);
});

test("SelectionBox 使用 strategy 与 hitMode 字段", () => {
    const box: SelectionBox = { startWorldX: 0, startWorldY: 0, currentWorldX: 1, currentWorldY: 2, strategy: "replace", hitMode: "contain", initialSelectedNodeIds: [] };
    assert.equal(box.strategy, "replace");
    assert.equal(box.hitMode, "contain");
});
