import assert from "node:assert/strict";
import { test } from "vitest";

import { buildCanvasConnectionIndex } from "./canvas-connection-index";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";

test("connection index returns nearby edges and skips collapsed batch and collapsed group children", () => {
    const nodes = [
        { id: "a", type: CanvasNodeType.Image, position: { x: 0, y: 0 }, width: 40, height: 40 },
        { id: "b", type: CanvasNodeType.Image, position: { x: 80, y: 0 }, width: 40, height: 40 },
        { id: "root", type: CanvasNodeType.Image, position: { x: 4000, y: 4000 }, width: 40, height: 40, metadata: { imageBatchExpanded: false } },
        { id: "child", type: CanvasNodeType.Image, position: { x: 4100, y: 4000 }, width: 40, height: 40, metadata: { batchRootId: "root" } },
        { id: "g1", type: CanvasNodeType.Group, position: { x: 0, y: 200 }, width: 300, height: 56, metadata: { collapsed: true } },
        { id: "gc1", type: CanvasNodeType.Image, position: { x: 20, y: 240 }, width: 40, height: 40, metadata: { groupId: "g1" } },
    ] as CanvasNodeData[];
    const connections = [
        { id: "ab", fromNodeId: "a", toNodeId: "b" },
        { id: "far", fromNodeId: "root", toNodeId: "child" },
        { id: "collapsed-group-edge", fromNodeId: "a", toNodeId: "gc1" },
    ] as CanvasConnection[];
    const indexed = buildCanvasConnectionIndex(nodes, connections);
    assert.deepEqual(
        indexed.index.query({ left: -10, top: -10, right: 140, bottom: 60 }).map((item) => item.connection.id),
        ["ab"],
    );
    assert.equal(indexed.entriesById.has("far"), false);
    assert.equal(indexed.entriesById.has("collapsed-group-edge"), false);
});
