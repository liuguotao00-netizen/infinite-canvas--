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

test("all interaction states use a single screen-pixel stroke without glow", () => {
    const ring = "0 0 0 calc(1px * var(--canvas-live-inverse-scale, 1))";
    const baseStroke = "#e4e4e7";
    for (const [state, color] of [
        [{}, baseStroke],
        [{ isHovered: true }, `color-mix(in srgb, ${base.activeStroke} 28%, transparent)`],
        [{ isRelated: true }, `color-mix(in srgb, ${base.activeStroke} 46%, transparent)`],
        [{ isSelected: true }, `color-mix(in srgb, ${base.activeStroke} 84%, transparent)`],
        [{ isConnectionTarget: true }, base.activeStroke],
        [{ isFocusRelated: true }, base.activeStroke],
        [{ isGroupDropTarget: true }, base.activeStroke],
    ] as const) {
        assert.equal(resolveCanvasNodeHighlight({ ...base, baseStroke, ...state }).highlightShadow, `${ring} ${color}`);
    }
    assert.equal(resolveCanvasNodeHighlight(base).highlightShadow, undefined);
});

test("hover preserves selection and does not activate an idle node", () => {
    const selected = { ...base, isSelected: true };
    assert.deepEqual(resolveCanvasNodeHighlight({ ...selected, isHovered: true }), resolveCanvasNodeHighlight(selected));
    assert.equal(resolveCanvasNodeHighlight({ ...base, isHovered: true }).dataState, "idle");
    assert.equal(resolveCanvasNodeHighlight({ ...base, isGroupDropTarget: true }).nodeState, "idle");
});

test("explicit node status wins over derived data-state", () => {
    assert.equal(resolveCanvasNodeHighlight({ ...base, status: "running" }).dataState, "running");
    assert.equal(resolveCanvasNodeHighlight({ ...base, isSelected: true }).dataState, "active");
    assert.equal(resolveCanvasNodeHighlight({ ...base, isRelated: true }).dataState, "related");
    assert.equal(resolveCanvasNodeHighlight(base).dataState, "idle");
});
