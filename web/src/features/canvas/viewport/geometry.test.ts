import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { getCanvasNodesBounds, interpolateViewport, unobscuredCanvasArea, viewportAtScale, viewportForBounds, type CanvasViewportSize } from "./geometry";

function node(id: string, x: number, y: number, width = 100, height = 80): CanvasNodeData {
    return { id, type: CanvasNodeType.Text, title: id, position: { x, y }, width, height };
}

test("节点包围框与视口适配计算", () => {
    assert.equal(getCanvasNodesBounds([]), null);
    const bounds = getCanvasNodesBounds([node("a", 0, 0), node("b", 200, 100)]);
    assert.deepEqual(bounds, { left: 0, top: 0, right: 300, bottom: 180 });
    const size: CanvasViewportSize = { width: 1000, height: 800 };
    const fitted = viewportForBounds(bounds!, size, { padding: 100, maxScale: 1 });
    assert.ok(fitted.k > 0 && fitted.k <= 1);
    assert.ok(Math.abs((bounds!.left + bounds!.right) / 2 * fitted.k + fitted.x - 500) < 1e-6);
    const scaled = viewportAtScale({ x: 100, y: 50, k: 1 }, size, 2);
    assert.equal(scaled.k, 2);
    const mid = interpolateViewport({ x: 0, y: 0, k: 1 }, { x: 100, y: 100, k: 2 }, 0.5);
    assert.ok(mid.x > 50 && mid.x < 100);
    assert.ok(mid.k > 1 && mid.k < 2);
});

test("obscured 区域选择最大可用矩形", () => {
    const area = unobscuredCanvasArea({ width: 1200, height: 800 }, { left: 800, top: 0, right: 1200, bottom: 800 });
    assert.deepEqual(area, { left: 0, top: 0, right: 800, bottom: 800 });
    assert.deepEqual(unobscuredCanvasArea({ width: 400, height: 300 }), { left: 0, top: 0, right: 400, bottom: 300 });
});
