import assert from "node:assert/strict";
import { test } from "vitest";

import { canvasConnectionTilt, latchCanvasConnectionApproach } from "./canvas-connection-tilt";

test("连接接近点只在目标节点切换时更新", () => {
    const first = latchCanvasConnectionApproach(null, "n1", { x: 10, y: 20 });
    assert.deepEqual(first, { nodeId: "n1", point: { x: 10, y: 20 } });
    const second = latchCanvasConnectionApproach(first, "n1", { x: 80, y: 90 });
    assert.equal(second, first);
    const third = latchCanvasConnectionApproach(second, "n2", { x: 30, y: 40 });
    assert.deepEqual(third, { nodeId: "n2", point: { x: 30, y: 40 } });
    assert.equal(latchCanvasConnectionApproach(third, null, { x: 0, y: 0 }), null);
});

test("节点内指针位置换算透视角度与高光百分比", () => {
    const node = { position: { x: 100, y: 200 }, width: 200, height: 100 };
    const center = canvasConnectionTilt(node, { x: 200, y: 250 });
    assert.deepEqual(center, { rotateX: 0, rotateY: 0, glareX: "50%", glareY: "50%" });
    const corner = canvasConnectionTilt(node, { x: 300, y: 300 });
    assert.deepEqual(corner, { rotateX: -8, rotateY: 8, glareX: "100%", glareY: "100%" });
    assert.equal(canvasConnectionTilt(node, null), undefined);
    assert.equal(canvasConnectionTilt({ position: { x: 0, y: 0 }, width: 0, height: 10 }, { x: 0, y: 0 }), undefined);
});
