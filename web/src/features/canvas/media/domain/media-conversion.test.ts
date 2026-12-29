import { describe, expect, test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { colorGradeCssFilter, DEFAULT_COLOR_GRADE, isNeutralColorGrade, normalizeColorGrade } from "./color-grade";
import { mediaConversionSourceFingerprint, transformMediaPixels } from "./media-conversion";

function makeStepImage(width: number, height: number) {
    const data = new Uint8ClampedArray(width * height * 4);
    for (let y = 0; y < height; y += 1) {
        for (let x = 0; x < width; x += 1) {
            const idx = (y * width + x) * 4;
            const bright = x >= width / 2;
            data[idx] = bright ? 240 : 20;
            data[idx + 1] = bright ? 120 : 20;
            data[idx + 2] = bright ? 60 : 20;
            data[idx + 3] = 255;
        }
    }
    return data;
}

describe("color-grade & media-conversion 纯域模块", () => {
    test("调色参数规范化、中性判断与 CSS filter 拼装一致", () => {
        expect(isNeutralColorGrade(DEFAULT_COLOR_GRADE)).toBe(true);
        const normalized = normalizeColorGrade({ brightness: 260, contrast: 90, saturate: -10, hueRotate: 45 });
        expect(normalized).toEqual({ brightness: 200, contrast: 90, saturate: 0, hueRotate: 45 });
        expect(isNeutralColorGrade(normalized)).toBe(false);
        expect(colorGradeCssFilter(normalized)).toBe("brightness(200%) contrast(90%) saturate(0%) hue-rotate(45deg)");
    });

    test("四种本地像素预处理算法正确输出且可识别源图指纹变化", () => {
        const src = makeStepImage(16, 16);
        const gray = transformMediaPixels(src, 16, 16, "grayscale");
        expect(gray[0]).toBe(gray[1]);
        expect(gray[1]).toBe(gray[2]);

        const canny = transformMediaPixels(src, 16, 16, "edge-canny");
        const inverted = transformMediaPixels(src, 16, 16, "invert-edge");
        // 中缝处应存在明显边缘响应，且白底线稿与黑底 Canny 互为反色
        const centerOffset = (8 * 16 + 8) * 4;
        expect(canny[centerOffset] + inverted[centerOffset]).toBe(255);

        const sobel = transformMediaPixels(src, 16, 16, "sobel");
        expect(sobel.length).toBe(src.length);

        const nodeA: CanvasNodeData = {
            id: "img-1",
            type: CanvasNodeType.Image,
            title: "图1",
            position: { x: 0, y: 0 },
            width: 300,
            height: 300,
            metadata: { content: "https://a.test/1.png", storageKey: "resource:1" },
        };
        const nodeB: CanvasNodeData = {
            ...nodeA,
            metadata: { content: "https://a.test/2.png", storageKey: "resource:2" },
        };
        expect(mediaConversionSourceFingerprint(nodeA)).not.toBe(mediaConversionSourceFingerprint(nodeB));
    });
});
