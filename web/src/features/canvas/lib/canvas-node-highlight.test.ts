import { test } from "vitest";
import assert from "node:assert/strict";

import { resolveCanvasNodeHighlight } from "./canvas-node-highlight";

const base = { isSelected: false, isRelated: false, isFocusRelated: false, isConnectionTarget: false, activeStroke: "#2f80ff" };

test("priority follows focus > target > selected > related > idle", () => {
    assert.equal(resolveCanvasNodeHighlight({ ...base, isSelected: true, isRelated: true, isConnectionTarget: true, isFocusRelated: true }).nodeState, "focus");
    assert.equal(resolveCanvasNodeHighlight({ ...base, isSelected: true, isRelated: true, isConnectionTarget: true }).nodeState, "target");
    assert.equal(resolveCanvasNodeHighlight({ ...base, isSelected: true, isRelated: true }).nodeState, "selected");
    assert.equal(resolveCanvasNodeHighlight({ ...base, isRelated: true }).nodeState, "related");
    assert.equal(resolveCanvasNodeHighlight(base).nodeState, "idle");
});

test("target and related expose highlight shadow while idle does not", () => {
    assert.match(resolveCanvasNodeHighlight({ ...base, isConnectionTarget: true }).highlightShadow || "", /0 0 0 2px/);
    assert.match(resolveCanvasNodeHighlight({ ...base, isRelated: true }).highlightShadow || "", /0 0 0 1px/);
    assert.equal(resolveCanvasNodeHighlight(base).highlightShadow, undefined);
});

test("explicit node status wins over derived data-state", () => {
    assert.equal(resolveCanvasNodeHighlight({ ...base, status: "running" }).dataState, "running");
    assert.equal(resolveCanvasNodeHighlight({ ...base, isSelected: true }).dataState, "active");
    assert.equal(resolveCanvasNodeHighlight({ ...base, isRelated: true }).dataState, "related");
    assert.equal(resolveCanvasNodeHighlight(base).dataState, "idle");
});
