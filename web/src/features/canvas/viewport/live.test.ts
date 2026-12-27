import assert from "node:assert/strict";
import { test, vi } from "vitest";

import type { CanvasConnectionDraft } from "../connection/draft";
import {
    applyCanvasConnectionDraft,
    applyCanvasLiveViewport,
    applyCanvasNodeDragPreview,
    applyCanvasNodeSelectionPreview,
    applyCanvasSelectionPreview,
    getCanvasLiveViewport,
    registerCanvasScreenControl,
    subscribeCanvasConnectionDraft,
    subscribeCanvasNodeDragPreview,
    subscribeCanvasSelectionPreview,
    subscribeCanvasViewportPreview,
    type CanvasNodeSelectionPreviewDelta,
} from "./live";

test("拖动预览只写节点 DOM translate，缓存元素且清空后恢复", () => {
    const container = document.createElement("div");
    document.body.append(container);
    const node = document.createElement("div");
    node.dataset.nodeId = "n1";
    const other = document.createElement("div");
    other.dataset.nodeId = "n2";
    container.append(node, other);
    const received: Array<{ x: number; y: number; nodeIds: ReadonlySet<string> } | null> = [];
    const unsubscribe = subscribeCanvasNodeDragPreview(container, (preview) => received.push(preview));
    const stylePrototype = Object.getPrototypeOf(node.style) as CSSStyleDeclaration;
    const setProperty = vi.spyOn(stylePrototype, "setProperty");
    const removeProperty = vi.spyOn(stylePrototype, "removeProperty");

    applyCanvasNodeDragPreview(container, { x: 12, y: 18, nodeIds: new Set(["n1"]) });
    assert.ok(setProperty.mock.calls.some(([name, value]) => name === "translate" && value === "12px 18px"));
    assert.equal(container.dataset.canvasNodeDragging, "true");
    assert.equal(received.at(-1)?.x, 12);

    applyCanvasNodeDragPreview(container, { x: 24, y: 36, nodeIds: new Set(["n1"]) });
    assert.ok(setProperty.mock.calls.some(([name, value]) => name === "translate" && value === "24px 36px"));

    applyCanvasNodeDragPreview(container, null);
    assert.ok(removeProperty.mock.calls.some(([name]) => name === "translate"));
    assert.equal(container.dataset.canvasNodeDragging, undefined);
    assert.equal(received.at(-1), null);

    const selectionReceived: unknown[] = [];
    const unsubscribeSelection = subscribeCanvasSelectionPreview(container, (selection) => selectionReceived.push(selection));
    const selection = { startWorldX: 0, startWorldY: 0, currentWorldX: 10, currentWorldY: 20, strategy: "replace" as const, hitMode: "contain" as const, initialSelectedNodeIds: [] };
    applyCanvasSelectionPreview(container, selection);
    assert.equal(selectionReceived.at(-1), selection);
    applyCanvasSelectionPreview(container, null);
    assert.equal(selectionReceived.at(-1), null);
    unsubscribeSelection();

    const delta: CanvasNodeSelectionPreviewDelta = { includeNodeIds: new Set(["n1"]), removeNodeIds: new Set(["n2"]) };
    applyCanvasNodeSelectionPreview(container, delta);
    assert.equal(node.dataset.canvasSelectionPreview, "include");
    assert.equal(other.dataset.canvasSelectionPreview, "remove");
    applyCanvasNodeSelectionPreview(container, { includeNodeIds: new Set(["n2"]), removeNodeIds: new Set() });
    assert.equal(node.dataset.canvasSelectionPreview, undefined);
    assert.equal(other.dataset.canvasSelectionPreview, "include");
    applyCanvasNodeSelectionPreview(container, null);
    assert.equal(other.dataset.canvasSelectionPreview, undefined);

    applyCanvasLiveViewport(container, { x: 20, y: 30, k: 2 }, false);
    const control = document.createElement("button");
    const unregister = registerCanvasScreenControl(container, control);
    assert.equal(control.style.getPropertyValue("--canvas-control-inverse-scale"), "0.5");
    unregister();
    assert.equal(control.style.getPropertyValue("--canvas-control-inverse-scale"), "");

    const drafts: Array<CanvasConnectionDraft | null> = [];
    const unsubscribeDraft = subscribeCanvasConnectionDraft(container, (draft) => drafts.push(draft));
    const draft: CanvasConnectionDraft = { nodeId: "n1", handleType: "source", worldX: 10, worldY: 20, targetNodeId: null };
    applyCanvasConnectionDraft(container, draft);
    applyCanvasConnectionDraft(container, null);
    assert.deepEqual(drafts, [draft, null]);
    unsubscribeDraft();

    setProperty.mockRestore();
    removeProperty.mockRestore();
    unsubscribe();
    container.remove();
});

test("live viewport 通知按 notify 开关派发 preview/scroll，并缓存实时视口", () => {
    const container = document.createElement("div");
    document.body.append(container);
    let scrolls = 0;
    let previews = 0;
    container.addEventListener("scroll", () => scrolls++);
    const unsubscribe = subscribeCanvasViewportPreview(container, () => previews++);
    applyCanvasLiveViewport(container, { x: 1, y: 2, k: 0.8 }, false);
    assert.equal(scrolls, 0);
    assert.equal(previews, 0);
    assert.deepEqual(getCanvasLiveViewport(container), { x: 1, y: 2, k: 0.8 });
    applyCanvasLiveViewport(container, { x: 3, y: 4, k: 1.2 }, true);
    assert.equal(scrolls, 1);
    assert.equal(previews, 1);
    assert.deepEqual(getCanvasLiveViewport(container), { x: 3, y: 4, k: 1.2 });
    unsubscribe();
    container.remove();
});
