import assert from "node:assert/strict";
import { test } from "vitest";

import { buildCanvasConnectionIndex } from "./canvas-connection-index";
import type { CanvasConnection, CanvasNodeData } from "@/shared/types/canvas";

test("connection index returns nearby edges and skips collapsed batch children", () => {
    const nodes = [
        { id: "a", position: { x: 0, y: 0 }, width: 40, height: 40 },
        { id: "b", position: { x: 80, y: 0 }, width: 40, height: 40 },
        { id: "root", position: { x: 4000, y: 4000 }, width: 40, height: 40, metadata: { imageBatchExpanded: false } },
        { id: "child", position: { x: 4100, y: 4000 }, width: 40, height: 40, metadata: { batchRootId: "root" } },
    ] as CanvasNodeData[];
    const connections = [
        { id: "ab", fromNodeId: "a", toNodeId: "b" },
        { id: "far", fromNodeId: "root", toNodeId: "child" },
    ] as CanvasConnection[];
    const indexed = buildCanvasConnectionIndex(nodes, connections);
    assert.deepEqual(
        indexed.index.query({ left: -10, top: -10, right: 140, bottom: 60 }).map((item) => item.connection.id),
        ["ab"],
    );
    assert.equal(indexed.entriesById.has("far"), false);
});
