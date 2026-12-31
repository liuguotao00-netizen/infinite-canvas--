import { describe, expect, it } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    isCanvasViewportEmpty,
    nearestCanvasNodeToViewport,
    nextCanvasEmptyViewportNoticeState,
} from "./canvas-empty-viewport";

function makeNode(id: string, x: number, y: number, width = 200, height = 160): CanvasNodeData {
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

describe("canvas-empty-viewport 空视图判定与最近节点定位", () => {
    const size = { width: 1000, height: 800 };

    it("画布本身无节点时不触发空视图提醒，且最近节点返回 null", () => {
        expect(isCanvasViewportEmpty([], { x: 0, y: 0, k: 1 }, size)).toBe(false);
        expect(nearestCanvasNodeToViewport([], { x: 0, y: 0, k: 1 }, size)).toBeNull();
    });

    it("只要有任意节点与视口相交即不算空视图，全部移出视口外后判定为空视图", () => {
        const nodes = [makeNode("a", 100, 100), makeNode("b", 1500, 1200)];
        expect(isCanvasViewportEmpty(nodes, { x: 0, y: 0, k: 1 }, size)).toBe(false);
        // 平移视口到 (3000, 3000) 附近，两个节点均在视口外
        expect(isCanvasViewportEmpty(nodes, { x: -3000, y: -3000, k: 1 }, size)).toBe(true);
    });

    it("返回最近节点按节点几何中心到视口中心的距离选择", () => {
        const nodes = [makeNode("far", 0, 0), makeNode("near", 2600, 2400)];
        const nearest = nearestCanvasNodeToViewport(nodes, { x: -3000, y: -3000, k: 1 }, size);
        expect(nearest?.id).toBe("near");
    });

    it("状态机遵守 pending -> shown -> dismissed -> hidden -> pending 流转", () => {
        expect(nextCanvasEmptyViewportNoticeState("hidden", true, false)).toBe("pending");
        expect(nextCanvasEmptyViewportNoticeState("pending", true, true)).toBe("shown");
        expect(nextCanvasEmptyViewportNoticeState("shown", true, false)).toBe("shown");
        expect(nextCanvasEmptyViewportNoticeState("dismissed", true, true)).toBe("dismissed");
        expect(nextCanvasEmptyViewportNoticeState("dismissed", false, false)).toBe("hidden");
        expect(nextCanvasEmptyViewportNoticeState("hidden", true, false)).toBe("pending");
    });
});
