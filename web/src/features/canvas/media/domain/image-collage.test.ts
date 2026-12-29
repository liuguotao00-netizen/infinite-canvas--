import { describe, expect, test } from "vitest";

import {
    clampCollageOffset,
    computeCollagePlan,
    createInitialCollageSlots,
    getCollageLayoutsForCount,
    isStitchLayout,
    resetCollageSlots,
    shuffleCollageSlots,
    swapCollageSlots,
    zoomCollageSlot,
    type CanvasCollageImageItem,
} from "./image-collage";

const sampleItems: CanvasCollageImageItem[] = [
    { id: "a", title: "图A", src: "a.png", width: 1600, height: 900 },
    { id: "b", title: "图B", src: "b.png", width: 800, height: 1200 },
    { id: "c", title: "图C", src: "c.png", width: 1000, height: 1000 },
];

describe("image-collage domain", () => {
    test("3 张图提供杂志不对称模板与横/竖长图无缝拼接", () => {
        const layouts = getCollageLayoutsForCount(3);
        expect(layouts.some((item) => item.id === "3-left-hero")).toBe(true);
        expect(layouts.some((item) => item.id === "stitch-vertical" && isStitchLayout(item))).toBe(true);
        expect(layouts.some((item) => item.id === "stitch-horizontal" && isStitchLayout(item))).toBe(true);
    });

    test("竖向长图按每张自然比例无缝累加高度并遵守最大长边封顶", () => {
        const slots = createInitialCollageSlots(sampleItems);
        const byId = new Map(sampleItems.map((item) => [item.id, item]));
        const stitchVertical = getCollageLayoutsForCount(3).find((item) => item.id === "stitch-vertical")!;

        const plan = computeCollagePlan(slots, byId, {
            layout: stitchVertical,
            aspectRatio: "1:1",
            padding: 20,
            gap: 10,
            baseWidth: 1040,
            maxLongEdge: 2000,
        });
        expect(plan.slots).toHaveLength(3);
        expect(Math.max(plan.width, plan.height)).toBeLessThanOrEqual(2000);
        // 竖向长图中后续槽位 y 坐标严格递增
        expect(plan.slots[1]!.y).toBeGreaterThan(plan.slots[0]!.y + plan.slots[0]!.height - 1);
        expect(plan.slots[2]!.y).toBeGreaterThan(plan.slots[1]!.y + plan.slots[1]!.height - 1);
    });

    test("单格平移钳位、缩放、交换、洗牌与复位保持纯函数不可变语义", () => {
        const slots = createInitialCollageSlots(sampleItems);
        expect(clampCollageOffset(2.5)).toBe(1);
        expect(clampCollageOffset(-3)).toBe(-1);

        const zoomed = zoomCollageSlot(slots[0]!, 4.2);
        expect(zoomed.zoom).toBe(3);

        const swapped = swapCollageSlots(slots, 0, 2);
        expect(swapped.map((item) => item.itemId)).toEqual(["c", "b", "a"]);

        const shuffled = shuffleCollageSlots(slots, () => 0.99);
        expect(shuffled).toHaveLength(3);
        expect(shuffled.map((item) => item.itemId)).not.toEqual(slots.map((item) => item.itemId));

        const reset = resetCollageSlots([{ itemId: "a", offsetX: 0.6, offsetY: -0.4, zoom: 2.2 }]);
        expect(reset[0]).toEqual({ itemId: "a", offsetX: 0, offsetY: 0, zoom: 1 });
    });
});
