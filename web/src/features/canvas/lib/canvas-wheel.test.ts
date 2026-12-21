import assert from "node:assert/strict";
import { test } from "vitest";

import { isDiscreteCanvasWheel } from "./canvas-wheel";

test("isDiscreteCanvasWheel treats 120px steps as mouse wheel", () => {
    assert.equal(isDiscreteCanvasWheel(120, 0), true);
    assert.equal(isDiscreteCanvasWheel(-120, 0), true);
    assert.equal(isDiscreteCanvasWheel(100, 0), true);
    assert.equal(isDiscreteCanvasWheel(125, 0), true);
});

test("isDiscreteCanvasWheel treats line/page modes as discrete", () => {
    assert.equal(isDiscreteCanvasWheel(3, 1), true);
});

test("isDiscreteCanvasWheel treats small trackpad deltas as pan", () => {
    assert.equal(isDiscreteCanvasWheel(8.4, 0), false);
    assert.equal(isDiscreteCanvasWheel(1.2, 0), false);
    assert.equal(isDiscreteCanvasWheel(0, 0), false);
});
