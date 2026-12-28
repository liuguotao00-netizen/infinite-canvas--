import { describe, expect, test } from "vitest";

import { buildCanvasConnectionIndex } from "./canvas-connection-index";
import {
    buildCanvasConnectionPathD,
    buildStepConnectionPoints,
    CANVAS_CONNECTION_HIT_TOLERANCE_PX,
    CANVAS_CONNECTION_STYLE_OPTIONS,
    connectionGeometryBounds,
    hitTestCanvasConnections,
    normalizeCanvasConnectionStyle,
} from "./canvas-connection-geometry";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import { applyCanvasHistoryPatch, createCanvasHistoryPatch } from "./canvas-history";
import { applyCanvasOperationsToProject, buildCanvasOperations } from "./canvas-operations";

function makeProject(partial: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id: "c-geo",
        title: "连线测试画布",
        revision: 1,
        createdAt: "2026-12-27T00:00:00Z",
        updatedAt: "2026-12-27T00:00:00Z",
        nodes: [],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "lines",
        showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: false, width: 390 },
        ...partial,
    };
}

describe("canvas-connection-geometry 唯一连线几何引擎", () => {
    test("样式选项与 normalizeCanvasConnectionStyle 兜底逻辑", () => {
        expect(CANVAS_CONNECTION_STYLE_OPTIONS.map((item) => item.value)).toEqual(["bezier", "step", "straight"]);
        expect(normalizeCanvasConnectionStyle("bezier")).toBe("bezier");
        expect(normalizeCanvasConnectionStyle("step")).toBe("step");
        expect(normalizeCanvasConnectionStyle("straight")).toBe("straight");
        expect(normalizeCanvasConnectionStyle(undefined)).toBe("bezier");
        expect(normalizeCanvasConnectionStyle("unknown")).toBe("bezier");
    });

    test("bezier 与 straight 路径几何准确", () => {
        expect(buildCanvasConnectionPathD(100, 50, 300, 150)).toBe("M 100 50 C 200 50, 200 150, 300 150");
        expect(buildCanvasConnectionPathD(100, 50, 120, 150, "bezier")).toBe("M 100 50 C 150 50, 70 150, 120 150");
        expect(buildCanvasConnectionPathD(100, 50, 300, 150, "straight")).toBe("M 100 50 L 300 150");
    });

    test("step 正向输出 8px 圆角正交折线，水平直连不产生多余拐角", () => {
        const horizontal = buildCanvasConnectionPathD(100, 50, 300, 50, "step");
        expect(horizontal).toBe("M 100 50 L 300 50");

        const forward = buildCanvasConnectionPathD(100, 50, 300, 150, "step");
        expect(forward).toBe("M 100 50 L 192 50 Q 200 50 200 58 L 200 142 Q 200 150 208 150 L 300 150");
    });

    test("step 反向回连自动从外侧绕行避开节点本体，含 4 个圆角拐点", () => {
        // 目标节点在源节点左侧且同高度：必须绕开本体走外侧通道（+72px）
        const loopbackSameRow = buildCanvasConnectionPathD(400, 100, 100, 100, "step");
        expect(loopbackSameRow).toContain("Q 428 100");
        expect(loopbackSameRow).toContain("Q 428 172");
        expect(loopbackSameRow).toContain("Q 72 172");
        expect(loopbackSameRow).toContain("Q 72 100");
        expect(loopbackSameRow.endsWith("L 100 100")).toBe(true);

        // 目标节点在源节点左上方且垂直距离充足：走中间垂直通道
        const loopbackWide = buildCanvasConnectionPathD(400, 300, 100, 0, "step");
        expect(loopbackWide).toContain("Q 428 150");
        expect(loopbackWide).toContain("Q 72 150");
    });

    test("connectionStyle 一等字段支持增量操作 set_field 与 Undo/Redo 完整往返（含初始缺省态）", () => {
        const initial = makeProject();
        const switched = makeProject({ connectionStyle: "step" });
        const straight = makeProject({ connectionStyle: "straight" });

        // 1. 前端增量 ops 生成与重放
        const ops = buildCanvasOperations(initial, switched);
        expect(ops).toEqual([{ type: "set_field", field: "connectionStyle", value: "step", beforeValue: null }]);
        const replayed = applyCanvasOperationsToProject(initial, ops, 2);
        expect(replayed.connectionStyle).toBe("step");

        // 2. 历史补丁：从 undefined -> step 的撤销与重做零冲突
        const patch1 = createCanvasHistoryPatch(initial, switched);
        const undone1 = applyCanvasHistoryPatch(switched, patch1, "undo");
        expect(undone1.ok).toBe(true);
        if (undone1.ok) {
            expect(undone1.project.connectionStyle).toBeUndefined();
            const redone1 = applyCanvasHistoryPatch(undone1.project, patch1, "redo");
            expect(redone1.ok).toBe(true);
            if (redone1.ok) expect(redone1.project.connectionStyle).toBe("step");
        }

        // 3. step -> straight 的撤销与重做
        const patch2 = createCanvasHistoryPatch(switched, straight);
        const undone2 = applyCanvasHistoryPatch(straight, patch2, "undo");
        expect(undone2.ok).toBe(true);
        if (undone2.ok) expect(undone2.project.connectionStyle).toBe("step");
    });

    test("buildStepConnectionPoints 产出与路径渲染一致的折点序列", () => {
        expect(buildStepConnectionPoints(100, 50, 300, 50)).toEqual([
            { x: 100, y: 50 },
            { x: 300, y: 50 },
        ]);
        expect(buildStepConnectionPoints(100, 50, 300, 150)).toEqual([
            { x: 100, y: 50 },
            { x: 200, y: 50 },
            { x: 200, y: 150 },
            { x: 300, y: 150 },
        ]);
        expect(buildStepConnectionPoints(400, 100, 100, 100)).toEqual([
            { x: 400, y: 100 },
            { x: 428, y: 100 },
            { x: 428, y: 172 },
            { x: 72, y: 172 },
            { x: 72, y: 100 },
            { x: 100, y: 100 },
        ]);
    });
});

function makeNode(id: string, x: number, y: number, width = 200, height = 100): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: id,
        position: { x, y },
        width,
        height,
        metadata: {},
    };
}

describe("hitTestCanvasConnections 连线纯数学几何命中", () => {
    test("straight 直线精确命中、容差边界与空命中", () => {
        const a = makeNode("a", 0, 0); // start: (200, 50)
        const b = makeNode("b", 400, 200); // end: (400, 250) -> 45 度对角线 y = x - 150
        const nodes = [a, b];
        const connections: CanvasConnection[] = [{ id: "e1", fromNodeId: "a", toNodeId: "b" }];
        const { index } = buildCanvasConnectionIndex(nodes, connections);
        const nodeById = new Map(nodes.map((node) => [node.id, node]));
        const connectionsById = new Map(connections.map((conn) => [conn.id, conn]));

        // 中点 (300, 150) 距离 0 -> 必命中
        expect(
            hitTestCanvasConnections({
                point: { x: 300, y: 150 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "straight",
            }),
        ).toBe("e1");

        // 垂直偏移 5px (< 8px) -> 命中；垂直偏移 15px (> 8px) -> 空命中
        expect(
            hitTestCanvasConnections({
                point: { x: 300, y: 155 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "straight",
            }),
        ).toBe("e1");
        expect(
            hitTestCanvasConnections({
                point: { x: 300, y: 170 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "straight",
            }),
        ).toBeNull();
    });

    test("step 正向折线各段命中与反向回连外绕通道命中", () => {
        const a = makeNode("a", 0, 0); // start: (200, 50)
        const b = makeNode("b", 400, 200); // end: (400, 250) -> midX = 300
        const c = makeNode("c", 500, 500); // start: (700, 550)
        const d = makeNode("d", 100, 500); // end: (100, 550) -> 反向回连，外绕通道 y = 622，超出节点底边 600
        const nodes = [a, b, c, d];
        const connections: CanvasConnection[] = [
            { id: "forward", fromNodeId: "a", toNodeId: "b" },
            { id: "loopback", fromNodeId: "c", toNodeId: "d" },
        ];
        const { index } = buildCanvasConnectionIndex(nodes, connections);
        const nodeById = new Map(nodes.map((node) => [node.id, node]));
        const connectionsById = new Map(connections.map((conn) => [conn.id, conn]));

        // 正向折线竖直中段 (300, 150) 命中，斜对角空隙 (240, 200) 未命中
        expect(
            hitTestCanvasConnections({
                point: { x: 300, y: 150 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "step",
            }),
        ).toBe("forward");
        expect(
            hitTestCanvasConnections({
                point: { x: 240, y: 200 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "step",
            }),
        ).toBeNull();

        // 反向回连外绕水平通道 (400, 622) 即使超出 [500, 600] 节点垂直包围盒也能准确命中
        expect(
            hitTestCanvasConnections({
                point: { x: 400, y: 622 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "step",
            }),
        ).toBe("loopback");
        // 反向回连起点外伸短臂 (728, 590) 同样准确命中
        expect(
            hitTestCanvasConnections({
                point: { x: 728, y: 590 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "step",
            }),
        ).toBe("loopback");
    });

    test("bezier 曲线精确采样命中与凸包外空命中", () => {
        const a = makeNode("a", 0, 0); // start: (200, 50)
        const b = makeNode("b", 400, 200); // end: (400, 250), curvature = 100, cp1=(300,50), cp2=(300,250)
        // t=0.25 处解析点：x = 200*(27/64)+3*300*(9/64)+3*300*(3/64)+400*(1/64) = (5400+8100+2700+400)/64 = 259.375
        // y = 50*(27/64)+3*50*(9/64)+3*250*(3/64)+250*(1/64) = (1350+1350+2250+250)/64 = 81.25
        const nodes = [a, b];
        const connections: CanvasConnection[] = [{ id: "curve", fromNodeId: "a", toNodeId: "b" }];
        const { index } = buildCanvasConnectionIndex(nodes, connections);
        const nodeById = new Map(nodes.map((node) => [node.id, node]));
        const connectionsById = new Map(connections.map((conn) => [conn.id, conn]));

        expect(
            hitTestCanvasConnections({
                point: { x: 259.4, y: 81.25 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "bezier",
            }),
        ).toBe("curve");

        // 远离曲线的角点 (210, 240) 落空
        expect(
            hitTestCanvasConnections({
                point: { x: 210, y: 240 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "bezier",
            }),
        ).toBeNull();
    });

    test("多条邻近连线按最近距离仲裁，并支持缩放容差与隐藏连线过滤", () => {
        const a1 = makeNode("a1", 0, 0); // start: (200, 50)
        const b1 = makeNode("b1", 400, 0); // end: (400, 50) -> 水平线 y = 50
        const a2 = makeNode("a2", 0, 12); // start: (200, 62)
        const b2 = makeNode("b2", 400, 12); // end: (400, 62) -> 水平线 y = 62
        const nodes = [a1, b1, a2, b2];
        const connections: CanvasConnection[] = [
            { id: "top", fromNodeId: "a1", toNodeId: "b1" },
            { id: "bottom", fromNodeId: "a2", toNodeId: "b2" },
        ];
        const { index } = buildCanvasConnectionIndex(nodes, connections);
        const nodeById = new Map(nodes.map((node) => [node.id, node]));
        const connectionsById = new Map(connections.map((conn) => [conn.id, conn]));

        // y=53 距 top=3、距 bottom=9 -> 仲裁命中 top
        expect(
            hitTestCanvasConnections({
                point: { x: 300, y: 53 },
                tolerance: 10,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "straight",
            }),
        ).toBe("top");

        // y=59 距 top=9、距 bottom=3 -> 仲裁命中 bottom
        expect(
            hitTestCanvasConnections({
                point: { x: 300, y: 59 },
                tolerance: 10,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "straight",
            }),
        ).toBe("bottom");

        // 缩放容差：k=0.25 -> tolerance = 8 / 0.25 = 32，距 top 25px 命中；k=2 -> tolerance = 4，距 top 6px 落空
        expect(
            hitTestCanvasConnections({
                point: { x: 300, y: 25 },
                tolerance: CANVAS_CONNECTION_HIT_TOLERANCE_PX / 0.25,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "straight",
            }),
        ).toBe("top");
        expect(
            hitTestCanvasConnections({
                point: { x: 300, y: 44 },
                tolerance: CANVAS_CONNECTION_HIT_TOLERANCE_PX / 2,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "straight",
            }),
        ).toBeNull();

        // 仅保留 bottom 在可见连线集合中：top 被跳过，y=53 在容差 10 内命中 bottom
        const onlyBottom = new Map<string, CanvasConnection>([["bottom", connections[1]!]]);
        expect(
            hitTestCanvasConnections({
                point: { x: 300, y: 53 },
                tolerance: 10,
                connectionSpatialIndex: index,
                connectionsById: onlyBottom,
                nodeById,
                connectionStyle: "straight",
            }),
        ).toBe("bottom");

        // 非法坐标与非正容差安全返回 null
        expect(
            hitTestCanvasConnections({
                point: { x: Number.NaN, y: 50 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "straight",
            }),
        ).toBeNull();
        expect(
            hitTestCanvasConnections({
                point: { x: 300, y: 50 },
                tolerance: 0,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "straight",
            }),
        ).toBeNull();
    });

    test("connectionGeometryBounds 精确计算控制点/折点包络，大跨度（>2000px）反向回连外凸段 100% 必中零漏判", () => {
        // from 在右侧 (2200, 0) -> start=(2400, 50)；to 在左侧 (0, 200) -> end=(0, 250)
        // bezier curvature = 1200 -> cp1=(3600, 50), cp2=(-1200, 250)，外凸段远超端点框 >400px（远大于旧 180px 补丁）
        const rightNode = makeNode("right", 2200, 0, 200, 100);
        const leftNode = makeNode("left", 0, 200, 200, 100);

        const bezierBounds = connectionGeometryBounds(rightNode, leftNode, "bezier");
        expect(bezierBounds).toEqual({ left: -1200, top: 50, right: 3600, bottom: 250 });

        const stepBounds = connectionGeometryBounds(rightNode, leftNode, "step");
        expect(stepBounds.left).toBe(-28);
        expect(stepBounds.right).toBe(2428);

        const straightBounds = connectionGeometryBounds(rightNode, leftNode, "straight");
        expect(straightBounds).toEqual({ left: 0, top: 50, right: 2400, bottom: 250 });

        // 计算 bezier t=0.2 处外凸点：
        // x(0.2) = 0.512*2400 + 3*0.64*0.2*3600 + 3*0.8*0.04*(-1200) + 0.008*0 = 1228.8 + 1382.4 - 115.2 = 2496（超出起点 x=2400，若更宽跨度 4000px 则超出 >250px）
        const farRight = makeNode("far-right", 4000, 0, 200, 100); // start=(4200, 50), end=(0, 250), curvature=2100, cp1=6300, cp2=-2100
        // t=0.18: u=0.82, u3=0.551368, 3*u2*t=0.363096, 3*u*t2=0.079704
        // x(0.18) = 0.551368*4200 + 0.363096*6300 + 0.079704*(-2100) = 2315.7456 + 2287.5048 - 167.3784 = 4435.872（超出节点右缘 235.87px > 180px！）
        // y(0.18) = 0.551368*50 + 0.363096*50 + 0.079704*250 + 0.005832*250 = 27.5684 + 18.1548 + 19.926 + 1.458 = 67.1072
        const farNodes = [farRight, leftNode];
        const farConns: CanvasConnection[] = [{ id: "ultra-wide-loop", fromNodeId: "far-right", toNodeId: "left" }];
        const { index } = buildCanvasConnectionIndex(farNodes, farConns);
        const nodeById = new Map(farNodes.map((n) => [n.id, n]));
        const connectionsById = new Map(farConns.map((c) => [c.id, c]));

        expect(
            hitTestCanvasConnections({
                point: { x: 4435.9, y: 67.1 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "bezier",
            }),
        ).toBe("ultra-wide-loop");

        // 同理 t=0.82 左侧外凸段：x(0.82) = 4200 - 4435.872 = -235.872, y(0.82) = 300 - 67.1072 = 232.8928
        expect(
            hitTestCanvasConnections({
                point: { x: -235.9, y: 232.9 },
                tolerance: 8,
                connectionSpatialIndex: index,
                connectionsById,
                nodeById,
                connectionStyle: "bezier",
            }),
        ).toBe("ultra-wide-loop");
    });
});
