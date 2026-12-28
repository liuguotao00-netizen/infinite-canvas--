import { describe, expect, test } from "vitest";

import { buildCanvasSpatialIndex, canvasNodeBounds } from "@/features/canvas/lib/canvas-spatial-index";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    MAX_ALIGNMENT_TARGETS,
    calculateCanvasAlignment,
    calculateResizeAlignment,
    createCanvasAlignmentContext,
    type CanvasAlignmentContextOptions,
    type CanvasAlignmentGuideLine,
    type CanvasSpacingGuide,
} from "./canvas-alignment";

function makeNode(
    id: string,
    x: number,
    y: number,
    width = 100,
    height = 100,
    type = CanvasNodeType.Text,
    metadata: CanvasNodeData["metadata"] = {},
): CanvasNodeData {
    return {
        id,
        type,
        title: id,
        position: { x, y },
        width,
        height,
        metadata,
    };
}

describe("canvas-alignment 纯对齐几何引擎", () => {
    describe("createCanvasAlignmentContext 裁剪与隐藏节点过滤", () => {
        test("排除折叠分组的隐藏子节点与未展开批量图子节点（即使未传 hiddenIds）", () => {
            const moving = makeNode("m", 0, 0, 100, 100);
            const collapsedGroup = makeNode("g1", 300, 0, 200, 56, CanvasNodeType.Group, { collapsed: true });
            const collapsedChild = makeNode("gc1", 320, 220, 100, 100, CanvasNodeType.Text, { groupId: "g1" });
            const expandedGroup = makeNode("g2", 600, 0, 200, 200, CanvasNodeType.Group, { collapsed: false });
            const visibleChild = makeNode("gc2", 620, 40, 100, 100, CanvasNodeType.Text, { groupId: "g2" });
            const batchRoot = makeNode("br", 0, 300, 120, 120, CanvasNodeType.Image, {
                isBatchRoot: true,
                batchChildIds: ["bc1"],
                imageBatchExpanded: false,
            });
            const hiddenBatchChild = makeNode("bc1", 150, 300, 120, 120, CanvasNodeType.Image, { batchRootId: "br" });

            const nodes = [moving, collapsedGroup, collapsedChild, expandedGroup, visibleChild, batchRoot, hiddenBatchChild];
            const ctx = createCanvasAlignmentContext(nodes, new Set(["m"]));

            expect(ctx).not.toBeNull();
            const targetIds = new Set(ctx!.targets.map((t) => t.id));
            expect(targetIds.has("g1")).toBe(true);
            expect(targetIds.has("gc1")).toBe(false);
            expect(targetIds.has("g2")).toBe(true);
            expect(targetIds.has("gc2")).toBe(true);
            expect(targetIds.has("br")).toBe(true);
            expect(targetIds.has("bc1")).toBe(false);
        });

        test("拖拽折叠分组时 movingBounds 排除组内隐藏子节点，不被隐藏子节点高度污染", () => {
            const collapsedGroup = makeNode("g1", 100, 100, 240, 56, CanvasNodeType.Group, { collapsed: true });
            const hiddenChild = makeNode("gc1", 120, 400, 100, 200, CanvasNodeType.Text, { groupId: "g1" });
            const neighbor = makeNode("n1", 500, 100, 100, 100);

            const ctx = createCanvasAlignmentContext([collapsedGroup, hiddenChild, neighbor], new Set(["g1", "gc1"]));
            expect(ctx).not.toBeNull();
            expect(ctx!.movingBounds).toEqual({ left: 100, top: 100, right: 340, bottom: 156 });
            expect(ctx!.targets.map((t) => t.id)).toEqual(["n1"]);
        });

        test("使用 spatialIndex 按扩展视口与活跃包围盒并集裁剪，超过 120 个按中心距离截断最近 120 个", () => {
            const moving = makeNode("m", 0, 0, 100, 100);
            const nearNodes = Array.from({ length: 140 }, (_, i) => makeNode(`near-${i}`, 120 + (i % 10) * 20, Math.floor(i / 10) * 20, 15, 15));
            const farNode = makeNode("far", 5000, 5000, 100, 100);
            const nodes = [moving, ...nearNodes, farNode];
            const nodeById = new Map(nodes.map((n) => [n.id, n]));
            const spatialIndex = buildCanvasSpatialIndex(nodes.map((n) => ({ id: n.id, bounds: canvasNodeBounds(n), value: n.id })));

            const contextOptions: CanvasAlignmentContextOptions = {
                spatialIndex,
                nodeById,
                viewport: { x: 0, y: 0, k: 1 },
                viewportSize: { width: 800, height: 600 },
            };
            const ctx = createCanvasAlignmentContext(nodes, new Set(["m"]), contextOptions);

            expect(ctx).not.toBeNull();
            expect(ctx!.targets).toHaveLength(MAX_ALIGNMENT_TARGETS);
            expect(ctx!.targets.some((t) => t.id === "far")).toBe(false);
            // 最靠近移动节点中心 (50, 50) 的是第 2 行第 0 列 near-20 (中心 127.5, 47.5)
            expect(ctx!.targets[0]?.id).toBe("near-20");
        });
    });

    describe("calculateCanvasAlignment 拖拽跨边与等距吸附", () => {
        test("支持 X/Y 跨边吸附（left↔right、right↔left、center↔center）并输出精准区间线与接触锚点", () => {
            const moving = makeNode("m", 0, 0, 100, 80);
            const targetA = makeNode("a", 200, 200, 100, 100); // right=300, top=200
            const ctx = createCanvasAlignmentContext([moving, targetA], new Set(["m"]));

            // 1. moving.left (304) 贴 targetA.right (300)，deltaX = -4；moving.bottom (197) 贴 targetA.top (200)，deltaY = +3
            const res = calculateCanvasAlignment({ left: 304, top: 117, right: 404, bottom: 197 }, ctx, 1);
            expect(res.delta).toEqual({ x: -4, y: 3 });
            expect(res.snappedBounds).toEqual({ left: 300, top: 120, right: 400, bottom: 200 });

            const vLine: CanvasAlignmentGuideLine | undefined = res.overlay.lines.find((line) => line.orientation === "vertical");
            const hLine: CanvasAlignmentGuideLine | undefined = res.overlay.lines.find((line) => line.orientation === "horizontal");
            expect(vLine).toBeDefined();
            expect(vLine!.position).toBe(300);
            // 精准区间：从 snapped.top (120) 到 targetA.bottom (300)，绝不贯穿全屏
            expect(vLine!.start).toBe(120);
            expect(vLine!.end).toBe(300);
            expect(vLine!.anchors).toEqual(
                expect.arrayContaining([
                    { x: 300, y: 120 },
                    { x: 300, y: 200 },
                    { x: 300, y: 300 },
                ]),
            );

            expect(hLine).toBeDefined();
            expect(hLine!.position).toBe(200);
            expect(hLine!.start).toBe(200);
            expect(hLine!.end).toBe(400);
        });

        test("同宽双边同时对齐时二次扫描输出全部误差 <= 0.5px 的对齐线", () => {
            const moving = makeNode("m", 0, 0, 120, 80);
            const peer = makeNode("p", 100, 220, 120, 80);
            const ctx = createCanvasAlignmentContext([moving, peer], new Set(["m"]));

            const res = calculateCanvasAlignment({ left: 103, top: 20, right: 223, bottom: 100 }, ctx, 1);
            expect(res.delta.x).toBe(-3);
            const verticals = res.overlay.lines.filter((l) => l.orientation === "vertical").map((l) => l.position).sort((a, b) => a - b);
            // left=100, centerX=160, right=220 三条精准对齐线全部收集
            expect(verticals).toEqual([100, 160, 220]);
        });

        test("阈值随缩放比例 scale 线性缩放（7 / Math.max(scale, 0.05)）", () => {
            const moving = makeNode("m", 0, 0, 100, 100);
            const peer = makeNode("p", 200, 200, 100, 100);
            const ctx = createCanvasAlignmentContext([moving, peer], new Set(["m"]));

            // scale=2 时阈值为 3.5px，偏移 5px 不吸附
            expect(calculateCanvasAlignment({ left: 205, top: 0, right: 305, bottom: 100 }, ctx, 2).delta.x).toBe(0);
            // scale=0.5 时阈值为 14px，偏移 12px 正常吸附
            expect(calculateCanvasAlignment({ left: 212, top: 0, right: 312, bottom: 100 }, ctx, 0.5).delta.x).toBe(-12);
        });

        test("等距吸附 1：水平居中夹缝 L - [M] - R 并展开左右连续等距链", () => {
            const l0 = makeNode("l0", 0, 0, 100, 100); // 0..100
            const l1 = makeNode("l1", 150, 0, 100, 100); // 150..250 (gap=50)
            const m = makeNode("m", 300, 0, 100, 100);
            const r1 = makeNode("r1", 450, 0, 100, 100); // 450..550
            const r2 = makeNode("r2", 600, 0, 100, 100); // 600..700 (gap=50)
            const ctx = createCanvasAlignmentContext([l0, l1, m, r1, r2], new Set(["m"]));

            // 居中期望 m.left = 300，当前偏到 304（差 4px <= 7px）
            const res = calculateCanvasAlignment({ left: 304, top: 0, right: 404, bottom: 100 }, ctx, 1);
            expect(res.delta.x).toBe(-4);
            expect(res.snappedBounds.left).toBe(300);

            const hSpacings: CanvasSpacingGuide[] = res.overlay.spacings.filter((s) => s.orientation === "horizontal").sort((a, b) => a.start - b.start);
            expect(hSpacings).toHaveLength(4);
            expect(hSpacings.map((s) => [s.start, s.end, s.gap])).toEqual([
                [100, 150, 50],
                [250, 300, 50],
                [400, 450, 50],
                [550, 600, 50],
            ]);
            expect(hSpacings[0]?.cross).toBe(50);
        });

        test("等距吸附 2 & 3：向右延续 A - B - [M] 与向左延续 [M] - A - B 及垂直对称", () => {
            const a = makeNode("a", 0, 0, 100, 100);
            const b = makeNode("b", 140, 0, 100, 100); // gap = 40
            const m = makeNode("m", 0, 0, 100, 100);
            const ctx = createCanvasAlignmentContext([a, b, m], new Set(["m"]));

            // 向右延续：期望 left = 240 + 40 = 280，当前 283
            const rightRes = calculateCanvasAlignment({ left: 283, top: 0, right: 383, bottom: 100 }, ctx, 1);
            expect(rightRes.delta.x).toBe(-3);
            expect(rightRes.overlay.spacings.map((s) => [s.start, s.end, s.gap]).sort((x, y) => x[0] - y[0])).toEqual([
                [100, 140, 40],
                [240, 280, 40],
            ]);

            // 向左延续：期望 right = 0 - 40 = -40 => left = -140，当前 -144
            const leftRes = calculateCanvasAlignment({ left: -144, top: 0, right: -44, bottom: 100 }, ctx, 1);
            expect(leftRes.delta.x).toBe(4);
            expect(leftRes.overlay.spacings.map((s) => [s.start, s.end, s.gap]).sort((x, y) => x[0] - y[0])).toEqual([
                [-40, 0, 40],
                [100, 140, 40],
            ]);

            // 垂直向下延续：V1 (y=0..100), V2 (y=130..230, gap=30), M 期望 y=260
            const v1 = makeNode("v1", 0, 0, 100, 100);
            const v2 = makeNode("v2", 0, 130, 100, 100);
            const vCtx = createCanvasAlignmentContext([v1, v2, m], new Set(["m"]));
            const vRes = calculateCanvasAlignment({ left: 0, top: 263, right: 100, bottom: 363 }, vCtx, 1);
            expect(vRes.delta.y).toBe(-3);
            const vSpacings = vRes.overlay.spacings.filter((s) => s.orientation === "vertical").sort((x, y) => x.start - y.start);
            expect(vSpacings.map((s) => [s.start, s.end, s.gap])).toEqual([
                [100, 130, 30],
                [230, 260, 30],
            ]);
        });

        test("边对齐与等距同在阈值内取 |delta| 更小者", () => {
            const a = makeNode("a", 0, 0, 100, 100);
            const b = makeNode("b", 140, 0, 100, 100); // 等距延续期望 m.left = 280
            const edgePeer = makeNode("e", 285, 220, 100, 100); // 边对齐期望 m.left = 285
            const m = makeNode("m", 0, 0, 100, 100);
            const ctx = createCanvasAlignmentContext([a, b, edgePeer, m], new Set(["m"]));

            // 当前 m.left = 281：距等距(280) 1px，距边对齐(285) 4px => 选等距 (-1)
            expect(calculateCanvasAlignment({ left: 281, top: 0, right: 381, bottom: 100 }, ctx, 1).delta.x).toBe(-1);
            // 当前 m.left = 284：距等距(280) 4px，距边对齐(285) 1px => 选边对齐 (+1)
            expect(calculateCanvasAlignment({ left: 284, top: 0, right: 384, bottom: 100 }, ctx, 1).delta.x).toBe(1);
        });
    });

    describe("calculateResizeAlignment 缩放期自由与等比吸附", () => {
        test("自由缩放仅吸附当前手柄活动边，对角固定锚点绝对不动", () => {
            const active = makeNode("m", 100, 100, 220, 160);
            const rightPeer = makeNode("rp", 400, 100, 100, 160); // left=400
            const leftPeer = makeNode("lp", 50, 320, 100, 100); // left=50
            const ctx = createCanvasAlignmentContext([active, rightPeer, leftPeer], new Set(["m"]));

            // bottom-right：固定左上角 (100, 100)，拖动 right 到 397（距 400 差 3px）
            const br = calculateResizeAlignment(
                { position: { x: 100, y: 100 }, width: 297, height: 180 },
                "bottom-right",
                ctx,
                1,
            );
            expect(br.rect.position).toEqual({ x: 100, y: 100 });
            expect(br.rect.width).toBe(300);
            expect(br.rect.height).toBe(180);
            expect(br.overlay.lines.some((l) => l.orientation === "vertical" && l.position === 400)).toBe(true);

            // top-left：固定右下角 (320, 260)，拖动 left 到 53（距 50 差 3px）
            const tl = calculateResizeAlignment(
                { position: { x: 53, y: 90 }, width: 267, height: 170 },
                "top-left",
                ctx,
                1,
            );
            expect(tl.rect.position.x).toBe(50);
            expect(tl.rect.position.x + tl.rect.width).toBe(320); // 右固定锚点绝对不动
            expect(tl.rect.position.y + tl.rect.height).toBe(260); // 下固定锚点绝对不动

            // top-right：固定左下角 (100, 260)，拖动 right 到 397（贴 400）与 top 到 103（贴 rightPeer.top=100）
            const tr = calculateResizeAlignment(
                { position: { x: 100, y: 103 }, width: 297, height: 157 },
                "top-right",
                ctx,
                1,
                undefined,
                220,
                150,
            );
            expect(tr.rect.position).toEqual({ x: 100, y: 100 });
            expect(tr.rect.width).toBe(300);
            expect(tr.rect.position.y + tr.rect.height).toBe(260);

            // bottom-left：固定右上角 (320, 100)，拖动 left 到 53（贴 50）与 bottom 到 317（贴 leftPeer.top=320）
            const bl = calculateResizeAlignment(
                { position: { x: 53, y: 100 }, width: 267, height: 217 },
                "bottom-left",
                ctx,
                1,
            );
            expect(bl.rect.position).toEqual({ x: 50, y: 100 });
            expect(bl.rect.position.x + bl.rect.width).toBe(320);
            expect(bl.rect.height).toBe(220);
        });

        test("缩放支持中线反推活动边与活动边等距吸附", () => {
            const active = makeNode("m", 100, 0, 220, 160);
            // 中线反推：固定 left=100，邻居 centerX=250 => 期望 right = 400 (width=300)
            const centerPeer = makeNode("cp", 200, 240, 100, 100);
            const ctxCenter = createCanvasAlignmentContext([active, centerPeer], new Set(["m"]));
            const midRes = calculateResizeAlignment(
                { position: { x: 100, y: 0 }, width: 296, height: 160 },
                "bottom-right",
                ctxCenter,
                1,
            );
            expect(midRes.rect.width).toBe(300);
            expect(midRes.overlay.lines.some((l) => l.orientation === "vertical" && l.position === 250)).toBe(true);

            // 活动边等距：L(0..60) -> gap=40 -> M(left=100, right 拉伸至距 R(left=440) 为 40 => right=400, width=300)
            const leftNeighbor = makeNode("ln", 0, 0, 60, 160);
            const rightNeighbor = makeNode("rn", 440, 0, 100, 160);
            const ctxSpacing = createCanvasAlignmentContext([active, leftNeighbor, rightNeighbor], new Set(["m"]));
            const spacingRes = calculateResizeAlignment(
                { position: { x: 100, y: 0 }, width: 297, height: 160 },
                "bottom-right",
                ctxSpacing,
                1,
            );
            expect(spacingRes.rect.width).toBe(300);
            expect(spacingRes.overlay.spacings.map((s) => [s.start, s.end, s.gap]).sort((a, b) => a[0] - b[0])).toEqual([
                [60, 100, 40],
                [400, 440, 40],
            ]);
        });

        test("等比缩放择尺寸偏差更小的合法候选，拒绝低于最小尺寸的候选，并合并双轴命中参考线", () => {
            const active = makeNode("m", 0, 0, 320, 160); // ratio = 2
            // 候选 X：right 贴 400 => width=400, height=200（偏差更小）
            // 候选 Y：bottom 贴 204 => height=204, width=408（偏差更大）
            // 同时放置一个 bottom=200 的参照节点验证等比联算后双轴命中合并
            const xPeer = makeNode("xp", 400, 300, 100, 100);
            const yCoincident = makeNode("yc", 600, 100, 100, 100); // bottom=200
            const yPeer = makeNode("yp", 800, 104, 100, 100); // bottom=204
            const ctx = createCanvasAlignmentContext([active, xPeer, yCoincident, yPeer], new Set(["m"]));

            const res = calculateResizeAlignment(
                { position: { x: 0, y: 0 }, width: 398, height: 199 },
                "bottom-right",
                ctx,
                1,
                2,
                220,
                160,
            );
            expect(res.rect).toEqual({ position: { x: 0, y: 0 }, width: 400, height: 200 });
            expect(res.overlay.lines.some((l) => l.orientation === "vertical" && l.position === 400)).toBe(true);
            expect(res.overlay.lines.some((l) => l.orientation === "horizontal" && l.position === 200)).toBe(true);

            // 非法最小尺寸拦截：若 X 吸附后联算 height < minHeight(160) 必须被丢弃
            const tooSmallXPeer = makeNode("small-x", 300, 300, 100, 100); // width=300 => height=150 < 160
            const ctxMin = createCanvasAlignmentContext([active, tooSmallXPeer], new Set(["m"]));
            const rawMin = { position: { x: 0, y: 0 }, width: 304, height: 160 };
            const minRes = calculateResizeAlignment(rawMin, "bottom-right", ctxMin, 1, 2, 220, 160);
            expect(minRes.rect).toEqual(rawMin);
        });
    });
});
