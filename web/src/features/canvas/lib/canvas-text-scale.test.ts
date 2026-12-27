import { describe, expect, test } from "vitest";

import { canvasTextFontSize } from "./canvas-text-scale";

describe("canvasTextFontSize", () => {
    test("默认尺寸保持基准字号", () => {
        expect(canvasTextFontSize(340, 240, 14)).toBe(14);
    });

    test("宽高同时放大时按几何平均缩放", () => {
        expect(canvasTextFontSize(680, 480, 14)).toBeCloseTo(28);
    });

    test("单边变化时按宽高几何平均响应", () => {
        expect(canvasTextFontSize(680, 240, 14)).toBeCloseTo(14 * Math.sqrt(2));
    });

    test("支持自定义基准字号并限制极值", () => {
        expect(canvasTextFontSize(340, 240, 20)).toBe(20);
        expect(canvasTextFontSize(1, 1, 2)).toBe(8);
        expect(canvasTextFontSize(10_000, 10_000, 20)).toBe(72);
    });
});
