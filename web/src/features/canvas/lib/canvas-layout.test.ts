import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { alignCanvasNodes, layoutCanvasFlow, layoutCanvasNodes, spreadCanvasNodes } from "./canvas-layout";

function node(id: string, x: number, y: number, width = 100, height = 80): CanvasNodeData {
    return { id, type: CanvasNodeType.Text, title: id, position: { x, y }, width, height };
}

test("选区对齐：左/居中/右/顶/居中/底与等距分布", () => {
    const nodes = [node("a", 0, 0, 100, 80), node("b", 200, 120, 60, 40), node("c", 400, 260, 80, 100)];
    assert.deepEqual([...alignCanvasNodes(nodes, "left").values()].map((pos) => pos.x), [0, 0, 0]);
    assert.deepEqual([...alignCanvasNodes(nodes, "right").values()].map((pos) => pos.x), [380, 420, 400]);
    assert.equal(alignCanvasNodes(nodes, "centerX").get("a")?.x, 190);
    assert.equal(alignCanvasNodes(nodes, "top").get("b")?.y, 0);
    assert.equal(alignCanvasNodes(nodes, "bottom").get("a")?.y, 280);
    assert.equal(alignCanvasNodes(nodes, "centerY").get("a")?.y, 140);
    const distributed = alignCanvasNodes(nodes, "distributeX");
    assert.equal(distributed.get("a")?.x, 0);
    assert.equal(distributed.get("c")?.x, 400);
    assert.equal(alignCanvasNodes([nodes[0]], "left").size, 0);
});

test("排列：横向/纵向/宫格/按连线整理与扩距", () => {
    const nodes = [node("a", 10, 20), node("b", 300, 100), node("c", 0, 400), node("d", 500, 500)];
    const row = layoutCanvasNodes(nodes, "row");
    assert.equal(row.get("a")?.x, 0);
    assert.equal(row.get("b")?.x, 132);
    const column = layoutCanvasNodes(nodes, "column");
    assert.equal(column.get("a")?.x, 0);
    assert.equal(column.get("b")?.y, 132);
    const grid = layoutCanvasNodes(nodes, "grid");
    assert.equal(grid.size, 4);
    const connections: CanvasConnection[] = [{ id: "c1", fromNodeId: "a", toNodeId: "b" }, { id: "c2", fromNodeId: "b", toNodeId: "c" }];
    const flow = layoutCanvasFlow(nodes.slice(0, 3), connections);
    assert.equal(flow.size, 3);
    assert.ok(flow.get("b")!.x > flow.get("a")!.x);
    assert.ok(flow.get("c")!.x > flow.get("b")!.x);

    const overlapping = [node("a", 0, 0), node("b", 20, 0)];
    const spread = spreadCanvasNodes(overlapping);
    assert.ok(spread.get("a")!.x < spread.get("b")!.x);
    assert.ok(spread.get("b")!.x - (spread.get("a")!.x + 100) >= 55);
});
