import assert from "node:assert/strict";
import { test } from "vitest";

import { calculateCanvasPreviewTransform, sameCanvasViewport, shouldRebaseCanvasRaster } from "./canvas-leafer-viewport";

test("raster preview 将旧 backing store 映射到实时视口", () => {
    const raster = { x: 100, y: 50, k: 1 };
    const preview = calculateCanvasPreviewTransform({ x: 80, y: 70, k: 1.2 }, raster);
    assert.ok(Math.abs(preview.ratio - 1.2) < 1e-9);
    assert.equal(preview.x, 80 - 100 * 1.2);
    assert.equal(preview.y, 70 - 50 * 1.2);
});

test("rebase 阈值 0.85~1.25", () => {
    const raster = { x: 0, y: 0, k: 1 };
    assert.equal(shouldRebaseCanvasRaster({ x: 0, y: 0, k: 0.86 }, raster), false);
    assert.equal(shouldRebaseCanvasRaster({ x: 0, y: 0, k: 1.24 }, raster), false);
    assert.equal(shouldRebaseCanvasRaster({ x: 0, y: 0, k: 0.84 }, raster), true);
    assert.equal(shouldRebaseCanvasRaster({ x: 0, y: 0, k: 1.26 }, raster), true);
});

test("视口相等判断", () => {
    assert.equal(sameCanvasViewport({ x: 1, y: 2, k: 3 }, { x: 1, y: 2, k: 3 }), true);
    assert.equal(sameCanvasViewport({ x: 1, y: 2, k: 3 }, { x: 1, y: 2, k: 4 }), false);
});
