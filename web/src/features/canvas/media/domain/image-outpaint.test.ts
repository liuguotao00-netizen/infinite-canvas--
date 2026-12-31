import { describe, expect, test } from "vitest";

import { buildSharedRemoveBackgroundPrompt } from "@/shared/lib/image-reference-prompt";
import {
    buildOutpaintPrompt,
    computeOutpaintLayout,
    computePresetExpansionPcts,
} from "./image-outpaint";

describe("image-outpaint L1 纯域", () => {
    test("computePresetExpansionPcts 按目标画幅只扩不裁并对称留白", () => {
        // 1:1 扩为 16:9：左右对称扩展
        const wide = computePresetExpansionPcts(1000, 1000, "16:9");
        expect(wide.topPct).toBe(0);
        expect(wide.bottomPct).toBe(0);
        expect(wide.leftPct).toBe(wide.rightPct);
        expect(wide.leftPct).toBeGreaterThan(35);

        // 16:9 扩为 9:16：上下对称扩展
        const tall = computePresetExpansionPcts(1600, 900, "9:16");
        expect(tall.leftPct).toBe(0);
        expect(tall.rightPct).toBe(0);
        expect(tall.topPct).toBe(tall.bottomPct);
        expect(tall.topPct).toBeGreaterThan(50);
    });

    test("computeOutpaintLayout 严格限制最大边长不超过 2048px 且正确标记无扩展", () => {
        const empty = computeOutpaintLayout(1024, 1024, {
            preset: "free",
            topPct: 0,
            bottomPct: 0,
            leftPct: 0,
            rightPct: 0,
        });
        expect(empty.hasExpansion).toBe(false);

        const large = computeOutpaintLayout(2000, 2000, {
            preset: "free",
            topPct: 50,
            bottomPct: 50,
            leftPct: 50,
            rightPct: 50,
        });
        expect(large.hasExpansion).toBe(true);
        expect(Math.max(large.canvasWidth, large.canvasHeight)).toBeLessThanOrEqual(2048);
        expect(large.offsetX).toBeGreaterThan(0);
        expect(large.offsetY).toBeGreaterThan(0);
    });

    test("buildOutpaintPrompt 与 buildSharedRemoveBackgroundPrompt 输出规范中文指令", () => {
        const outpaintPrompt = buildOutpaintPrompt({
            preset: "16:9",
            topPct: 0,
            bottomPct: 0,
            leftPct: 30,
            rightPct: 30,
            prompt: "延展木质桌面",
        });
        expect(outpaintPrompt).toContain("左侧、右侧");
        expect(outpaintPrompt).toContain("延展木质桌面");

        const bgPrompt = buildSharedRemoveBackgroundPrompt();
        expect(bgPrompt).toContain("alpha=0");
        expect(bgPrompt).toContain("透明背景");
    });
});
