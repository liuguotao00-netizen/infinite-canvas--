import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import {
    agentCanvasFocusTargets,
    agentFocusDuration,
    canvasNodesVisibleInArea,
    interpolateCameraViewport,
    viewportForAgentNodes,
} from "./canvas-agent-focus";
import { getCanvasNodesBounds, unobscuredCanvasArea, type CanvasViewportSize } from "../viewport/geometry";

function node(id: string, x: number, y: number, extra: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return { id, type: CanvasNodeType.Text, title: id, position: { x, y }, width: 200, height: 120, metadata: {}, ...extra };
}
const connection = (id: string, fromNodeId: string, toNodeId: string): CanvasConnection => ({ id, fromNodeId, toNodeId });

test("Agent 聚焦目标：新建节点优先、实质变更节点、新连线两端", () => {
    const a = node("a", 0, 0);
    const b = node("b", 400, 0);
    const created = node("c", 800, 0);
    const focus = agentCanvasFocusTargets({ nodes: [a, b], connections: [] }, { nodes: [a, b, created], connections: [] });
    assert.equal(focus?.created, true);
    assert.deepEqual(focus?.nodes.map((item) => item.id), ["c"]);

    const movedB = { ...b, position: { x: 500, y: 20 } };
    const moved = agentCanvasFocusTargets({ nodes: [a, b], connections: [] }, { nodes: [a, movedB], connections: [] });
    assert.equal(moved?.created, false);
    assert.deepEqual(moved?.nodes.map((item) => item.id), ["b"]);

    const linked = agentCanvasFocusTargets({ nodes: [a, b], connections: [] }, { nodes: [a, b], connections: [connection("e1", "a", "b")] });
    assert.deepEqual(linked?.nodes.map((item) => item.id).sort(), ["a", "b"]);
    assert.equal(agentCanvasFocusTargets(undefined, { nodes: [a], connections: [] }), null);
});

test("进度/阶段/计时等易变 metadata 不触发镜头", () => {
    const before = node("a", 0, 0, { metadata: { status: "loading", taskProgress: 10, taskStage: "排队", taskUpdatedAt: "1" } as CanvasNodeData["metadata"] });
    const after = node("a", 0, 0, { metadata: { status: "loading", taskProgress: 90, taskStage: "生成中", taskUpdatedAt: "2" } as CanvasNodeData["metadata"] });
    assert.equal(agentCanvasFocusTargets({ nodes: [before], connections: [] }, { nodes: [after], connections: [] }), null);
});

test("可见性判断：完整落在区域留白内才算可见", () => {
    const n = node("a", 0, 0);
    const area = { left: 0, top: 0, right: 1000, bottom: 800 };
    assert.equal(canvasNodesVisibleInArea([n], { x: 100, y: 100, k: 1 }, area), true);
    assert.equal(canvasNodesVisibleInArea([n], { x: 0, y: 0, k: 1 }, area), false);
    assert.deepEqual(getCanvasNodesBounds([n]), { left: 0, top: 0, right: 200, bottom: 120 });
    assert.equal(getCanvasNodesBounds([]), null);
});

test("镜头插值：对数缩放、中心锚定、时长范围与区域避让", () => {
    const size: CanvasViewportSize = { width: 1200, height: 800 };
    const from = { x: 0, y: 0, k: 1 };
    const to = { x: 200, y: 100, k: 2 };
    const duration = agentFocusDuration(from, to, size);
    assert.ok(duration >= 420 && duration <= 900);
    const mid = interpolateCameraViewport(from, to, 0.5, { x: 600, y: 400 }, size);
    assert.ok(mid.k > 1 && mid.k < 2);
    assert.deepEqual(interpolateCameraViewport(from, to, 1, { x: 600, y: 400 }, size), to);

    const area = unobscuredCanvasArea(size, { left: 800, top: 0, right: 1200, bottom: 800 });
    assert.deepEqual(area, { left: 0, top: 0, right: 800, bottom: 800 });
    const target = viewportForAgentNodes([node("a", 0, 0), node("b", 400, 0)], from, area);
    assert.ok(target);
    assert.ok(target!.k <= 1);
});
