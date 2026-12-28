import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { describe, test } from "vitest";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import { alignCanvasNodes, layoutCanvasAuto, layoutCanvasFlow, layoutCanvasNodes, spreadCanvasNodes } from "./canvas-layout";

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

type GoldenNodeSpec = {
    id: string;
    type: CanvasNodeType;
    x: number;
    y: number;
    width: number;
    height: number;
    locked?: boolean;
    groupId?: string;
};

type GoldenCase = {
    name: string;
    description: string;
    mode: "auto" | "flow" | "byType" | "row" | "column" | "grid";
    nodes: GoldenNodeSpec[];
    edges: Array<{ from: string; to: string }>;
    expected: Record<string, Position>;
};

type GoldenSuite = {
    version: number;
    tolerance: number;
    cases: GoldenCase[];
};

const goldenPath = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../../../../testdata/canvas-layout/golden_cases.json");
const goldenSuite: GoldenSuite = JSON.parse(fs.readFileSync(goldenPath, "utf8"));

function runGoldenCase(spec: GoldenCase): Map<string, Position> {
    const allNodes: CanvasNodeData[] = spec.nodes.map((item) => ({
        id: item.id,
        type: item.type,
        title: item.id,
        position: { x: item.x, y: item.y },
        width: item.width,
        height: item.height,
        metadata: {
            ...(item.locked ? { locked: true } : {}),
            ...(item.groupId ? { groupId: item.groupId } : {}),
        },
    }));
    const connections: CanvasConnection[] = spec.edges.map((edge, idx) => ({
        id: `e-${idx}`,
        fromNodeId: edge.from,
        toNodeId: edge.to,
    }));

    const movable = allNodes.filter((item) => !item.metadata?.locked && item.type !== CanvasNodeType.Group);
    const obstacles = allNodes.filter((item) => Boolean(item.metadata?.locked) || item.type === CanvasNodeType.Group);

    switch (spec.mode) {
        case "auto":
            return layoutCanvasAuto(allNodes, connections);
        case "flow":
            return layoutCanvasFlow(movable, connections, obstacles);
        case "byType":
            return layoutCanvasAuto(allNodes, []);
        case "row":
        case "column":
        case "grid":
            return layoutCanvasNodes(movable, spec.mode);
    }
}

describe("双端布局黄金用例对账（testdata/canvas-layout/golden_cases.json）", () => {
    const tolerance = goldenSuite.tolerance || 0.01;

    test("至少包含 8 组共享黄金用例", () => {
        assert.ok(goldenSuite.cases.length >= 8, `expected >= 8 golden cases, got ${goldenSuite.cases.length}`);
    });

    for (const goldenCase of goldenSuite.cases) {
        test(`黄金用例 [${goldenCase.name}] (${goldenCase.mode})：${goldenCase.description}`, () => {
            const actual = runGoldenCase(goldenCase);
            const expectedIds = Object.keys(goldenCase.expected);
            assert.equal(actual.size, expectedIds.length, `用例 ${goldenCase.name} 输出节点数不匹配`);
            for (const id of expectedIds) {
                const pos = actual.get(id);
                const exp = goldenCase.expected[id]!;
                assert.ok(pos, `用例 ${goldenCase.name} 缺少节点 ${id}`);
                assert.ok(
                    Math.abs(pos.x - exp.x) < tolerance,
                    `用例 ${goldenCase.name} 节点 ${id}.x 偏差过大: actual=${pos.x}, expected=${exp.x}`,
                );
                assert.ok(
                    Math.abs(pos.y - exp.y) < tolerance,
                    `用例 ${goldenCase.name} 节点 ${id}.y 偏差过大: actual=${pos.y}, expected=${exp.y}`,
                );
            }
        });
    }
});

describe("双端布局几何一致补强（含锁定子节点分组、局部 flow 避让与 NaN/Inf 防护）", () => {
    const OBSTACLE_GAP = 64;

    test("自由分组参与排布并带动未锁定子节点同步平移；含锁定子节点的分组固定原地并作为障碍避让", () => {
        const nodes: CanvasNodeData[] = [
            { id: "n1", type: CanvasNodeType.Text, title: "n1", position: { x: 120, y: 120 }, width: 240, height: 160 },
            { id: "gFree", type: CanvasNodeType.Group, title: "自由组", position: { x: 600, y: 100 }, width: 300, height: 220 },
            { id: "childFree", type: CanvasNodeType.Text, title: "自由子节点", position: { x: 630, y: 140 }, width: 180, height: 100, metadata: { groupId: "gFree" } },
            { id: "gLocked", type: CanvasNodeType.Group, title: "锁定组", position: { x: 100, y: 100 }, width: 400, height: 260 },
            { id: "childInLocked", type: CanvasNodeType.Text, title: "组内普通子", position: { x: 130, y: 130 }, width: 140, height: 100, metadata: { groupId: "gLocked" } },
            { id: "childLocked", type: CanvasNodeType.Image, title: "组内锁定子", position: { x: 300, y: 130 }, width: 160, height: 100, metadata: { groupId: "gLocked", locked: true } },
            { id: "lockedTop", type: CanvasNodeType.Text, title: "顶层锁定", position: { x: 100, y: 500 }, width: 200, height: 120, metadata: { locked: true } },
        ];

        const pos = layoutCanvasAuto(nodes, []);
        for (const fixedId of ["lockedTop", "gLocked", "childInLocked", "childLocked"]) {
            assert.equal(pos.has(fixedId), false, `固定节点或含锁定子节点的分组及其子节点不应移动: ${fixedId}`);
        }

        const groupPos = pos.get("gFree");
        const childPos = pos.get("childFree");
        assert.ok(groupPos, "不含锁定子节点的自由分组应参与排布");
        assert.ok(childPos, "自由分组内的未锁定子节点应随组同步平移");
        assert.ok(Math.abs((childPos.x - 630) - (groupPos.x - 600)) < 0.01);
        assert.ok(Math.abs((childPos.y - 140) - (groupPos.y - 100)) < 0.01);

        for (const moved of [
            { id: "n1", w: 240, h: 160 },
            { id: "gFree", w: 300, h: 220 },
        ]) {
            const p = pos.get(moved.id)!;
            const overlapX = p.x < 500 + OBSTACLE_GAP && 100 < p.x + moved.w + OBSTACLE_GAP;
            const overlapY = p.y < 360 + OBSTACLE_GAP && 100 < p.y + moved.h + OBSTACLE_GAP;
            assert.equal(overlapX && overlapY, false, `节点 ${moved.id} 不得压盖含锁定子节点的固定分组 gLocked`);
        }

        // 显式请求排布 n1 与含锁定子节点的 gLocked（其余作障碍）：仅 1 个可移动节点，返回空 Map
        const explicit = layoutCanvasAuto(
            [nodes[0]!, nodes[3]!],
            [],
            [nodes[4]!, nodes[5]!, nodes[6]!],
        );
        assert.equal(explicit.size, 0);
    });

    test("局部选中 layoutCanvasFlow 将未选中普通节点纳入真实障碍避让", () => {
        const a: CanvasNodeData = { id: "a", type: CanvasNodeType.Text, title: "a", position: { x: 100, y: 100 }, width: 200, height: 120 };
        const b: CanvasNodeData = { id: "b", type: CanvasNodeType.Image, title: "b", position: { x: 400, y: 100 }, width: 200, height: 120 };
        const unselected: CanvasNodeData = { id: "unselected", type: CanvasNodeType.Video, title: "unselected", position: { x: 100, y: 100 }, width: 220, height: 140 };
        const edges: CanvasConnection[] = [{ id: "e1", fromNodeId: "a", toNodeId: "b" }];

        const pos = layoutCanvasFlow([a, b], edges, [unselected]);
        assert.equal(pos.size, 2);
        assert.equal(pos.has("unselected"), false);
        for (const id of ["a", "b"]) {
            const p = pos.get(id)!;
            const overlapX = p.x < 320 + OBSTACLE_GAP && 100 < p.x + 200 + OBSTACLE_GAP;
            const overlapY = p.y < 240 + OBSTACLE_GAP && 100 < p.y + 120 + OBSTACLE_GAP;
            assert.equal(overlapX && overlapY, false, `flow 排布节点 ${id} 压盖了未选中普通节点 unselected`);
        }
    });

    test("入口安全防护：NaN/Infinity 坐标与非正宽高不产生 NaN 结果也不触发死循环", () => {
        const corrupt: CanvasNodeData[] = [
            { id: "bad1", type: CanvasNodeType.Text, title: "bad1", position: { x: Number.NaN, y: Number.POSITIVE_INFINITY }, width: Number.NaN, height: -10 },
            { id: "bad2", type: CanvasNodeType.Image, title: "bad2", position: { x: 1e12, y: -1e12 }, width: 2e6, height: Number.POSITIVE_INFINITY },
            { id: "good", type: CanvasNodeType.Video, title: "good", position: { x: 100, y: 100 }, width: 200, height: 120 },
        ];
        const obstacle: CanvasNodeData = {
            id: "obs",
            type: CanvasNodeType.Text,
            title: "obs",
            position: { x: Number.NaN, y: Number.NaN },
            width: 0,
            height: 0,
            metadata: { locked: true },
        };
        const edges: CanvasConnection[] = [{ id: "e", fromNodeId: "bad1", toNodeId: "bad2" }];

        for (const positions of [
            layoutCanvasAuto(corrupt, edges, [obstacle]),
            layoutCanvasFlow(corrupt, edges, [obstacle]),
            layoutCanvasNodes(corrupt, "row"),
            layoutCanvasNodes(corrupt, "column"),
            layoutCanvasNodes(corrupt, "grid"),
            alignCanvasNodes(corrupt, "distributeX"),
            spreadCanvasNodes(corrupt, { scale: Number.NaN, minGap: Number.POSITIVE_INFINITY }),
        ]) {
            assert.equal(positions.size, 3);
            for (const [id, p] of positions.entries()) {
                assert.ok(Number.isFinite(p.x) && Number.isFinite(p.y), `节点 ${id} 坐标必须为有限数: (${p.x}, ${p.y})`);
            }
        }
    });
});
