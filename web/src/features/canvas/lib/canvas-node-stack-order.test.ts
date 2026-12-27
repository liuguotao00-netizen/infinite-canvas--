import assert from "node:assert/strict";
import { test } from "vitest";

import { bringCanvasNodeToFront, sortCanvasNodesByStackOrder } from "./canvas-node-stack-order";

test("交互节点置顶且重复交互保持幂等", () => {
    assert.deepEqual(bringCanvasNodeToFront([], "a"), ["a"]);
    assert.deepEqual(bringCanvasNodeToFront(["a", "b"], "a"), ["b", "a"]);
    const same = bringCanvasNodeToFront(["b", "a"], "a");
    assert.deepEqual(same, ["b", "a"]);
});

test("按堆叠顺序排序时保留未交互节点的相对顺序", () => {
    const nodes = [{ id: "a" }, { id: "b" }, { id: "c" }, { id: "d" }];
    assert.deepEqual(sortCanvasNodesByStackOrder(nodes, ["c", "a"]).map((node) => node.id), ["b", "d", "c", "a"]);
    assert.equal(sortCanvasNodesByStackOrder(nodes, []), nodes);
});
