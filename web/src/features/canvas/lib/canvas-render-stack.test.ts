import assert from "node:assert/strict";
import { test } from "vitest";

import { canvasOverviewMode, resolveCanvasNodeLOD } from "./canvas-node-lod";
import { buildCanvasSpatialIndex, canvasNodeBounds } from "./canvas-spatial-index";
import { selectCanvasVisibleNodes } from "./canvas-node-visibility";
import type { CanvasNodeData } from "@/shared/types/canvas";

test("LOD uses overview hysteresis and keeps editing nodes full", () => {
    assert.equal(canvasOverviewMode(0.2, false), true);
    assert.equal(canvasOverviewMode(0.25, true), true);
    assert.equal(canvasOverviewMode(0.28, true), false);
    assert.equal(resolveCanvasNodeLOD(true, true, true, false), "preview");
    assert.equal(resolveCanvasNodeLOD(false, true, true, false), "full");
    assert.equal(resolveCanvasNodeLOD(true, true, true, true), "full");
    assert.equal(resolveCanvasNodeLOD(false, false, true, false), "preview");
    assert.equal(resolveCanvasNodeLOD(false, false, false, false), "shell");
});

test("spatial index returns nearby nodes and visibility keeps in-view nodes", () => {
    const near = { id: "near", position: { x: 10, y: 10 }, width: 40, height: 40 } as CanvasNodeData;
    const far = { id: "far", position: { x: 4000, y: 4000 }, width: 40, height: 40 } as CanvasNodeData;
    const index = buildCanvasSpatialIndex([near, far].map((node) => ({ id: node.id, bounds: canvasNodeBounds(node), value: node.id })));
    assert.deepEqual(index.query({ left: 0, top: 0, right: 100, bottom: 100 }), ["near"]);
    const visible = selectCanvasVisibleNodes({
        index,
        nodeById: new Map([[near.id, near], [far.id, far]]),
        view: { left: 0, top: 0, right: 100, bottom: 100 },
        enter: { left: -20, top: -20, right: 120, bottom: 120 },
        retain: { left: -40, top: -40, right: 140, bottom: 140 },
        hiddenIds: new Set(),
        retainedIds: new Set(),
        forcedIds: new Set(),
        budget: 10,
    });
    assert.deepEqual(visible.map((node) => node.id), ["near"]);
});
