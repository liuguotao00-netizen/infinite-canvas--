import { describe, expect, test } from "vitest";

import { centeredAspectSelection, resizeSelection, selectAspect, translateSelection } from "./image-crop-selection";

describe("image-crop-selection domain", () => {
    test("translateSelection 严格钳位在 [0, 1] 图像边界内", () => {
        const rect = { x: 0.2, y: 0.2, width: 0.5, height: 0.4 };
        expect(translateSelection(rect, -0.5, 0.9)).toEqual({ x: 0, y: 0.6, width: 0.5, height: 0.4 });
    });

    test("selectAspect 按原图尺寸切到 3:2 并保持选框不越界", () => {
        const size = { width: 1200, height: 1200 };
        const next = selectAspect({ x: 0.1, y: 0.1, width: 0.6, height: 0.6 }, size, 3 / 2);
        expect(next.width / next.height).toBeCloseTo(1.5, 4);
        expect(next.x).toBeGreaterThanOrEqual(0);
        expect(next.x + next.width).toBeLessThanOrEqual(1);
        expect(next.y).toBeGreaterThanOrEqual(0);
        expect(next.y + next.height).toBeLessThanOrEqual(1);
    });

    test("resizeSelection 锁定比例贴边拖动时零宽高比漂移", () => {
        const initial = centeredAspectSelection({ width: 1600, height: 900 }, 16 / 9, 0.6);
        const targetRatio = initial.width / initial.height;
        const stretched = resizeSelection(initial, [1, 1], 0.8, 0.8, true);
        expect(stretched.x + stretched.width).toBeLessThanOrEqual(1 + 1e-6);
        expect(stretched.y + stretched.height).toBeLessThanOrEqual(1 + 1e-6);
        expect(stretched.width / stretched.height).toBeCloseTo(targetRatio, 4);
    });
});
