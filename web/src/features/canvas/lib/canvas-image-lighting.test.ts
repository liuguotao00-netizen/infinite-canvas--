import { describe, expect, test } from "vitest";

import {
    buildLightingLabel,
    buildLightingPrompt,
    DEFAULT_LIGHTING_OPTIONS,
    LIGHTING_STYLE_PRESETS,
    type CanvasImageLightingOptions,
} from "@/features/canvas/lib/canvas-image-lighting";

describe("canvas-image-lighting", () => {
    test("包含完整 8 套影视级光影预设，每套均带非空 prompt 与轻量 WebP 真实光影缩略图路径", () => {
        expect(LIGHTING_STYLE_PRESETS).toHaveLength(8);
        const ids = new Set(LIGHTING_STYLE_PRESETS.map((item) => item.id));
        expect(ids.size).toBe(8);
        for (const preset of LIGHTING_STYLE_PRESETS) {
            expect(preset.name.trim().length).toBeGreaterThan(0);
            expect(preset.prompt.trim().length).toBeGreaterThan(10);
            expect(preset.previewImage).toMatch(/^\/lighting-presets\/[a-z-]+\.webp$/);
        }
    });

    test("buildLightingLabel 根据预设、快捷方位、自定义角度、亮度、轮廓光与光色生成准确标题", () => {
        expect(buildLightingLabel(DEFAULT_LIGHTING_OPTIONS)).toBe("AI 打光：主光前方");

        expect(
            buildLightingLabel({
                ...DEFAULT_LIGHTING_OPTIONS,
                azimuth: 270,
                elevation: 0,
                brightness: 80,
                rimLight: true,
                lightColor: "#ffb86c",
            }),
        ).toBe("AI 打光：主光左侧，亮度 80%，轮廓光，光色 #ffb86c");

        expect(
            buildLightingLabel({
                ...DEFAULT_LIGHTING_OPTIONS,
                azimuth: 135,
                elevation: 35,
            }),
        ).toBe("AI 打光：主光 135°/35°");

        expect(
            buildLightingLabel({
                ...DEFAULT_LIGHTING_OPTIONS,
                stylePreset: "rembrandt",
                rimLight: true,
            }),
        ).toBe("AI 打光：伦勃朗光，轮廓光");
    });

    test("buildLightingPrompt 编译防灯具穿帮一致性约束、光向、亮度、轮廓光、光色、智能描述与元标记", () => {
        const options: CanvasImageLightingOptions = {
            azimuth: 180,
            elevation: 0,
            brightness: 20,
            rimLight: true,
            stylePreset: "blueBacklight",
            smartMode: true,
            lightColor: "#22d3ee",
        };
        const prompt = buildLightingPrompt(options, "柔和电影雾气");
        expect(prompt).toContain("this is a lighting-only edit of the reference image");
        expect(prompt).toContain("do not add any lamp, spotlight");
        expect(prompt).toContain("dramatic backlighting, blue rim light");
        expect(prompt).toContain("柔和电影雾气");
        expect(prompt).toContain("coming from directly behind the subject, strong backlight and silhouette");
        expect(prompt).toContain("low-key, dim and moody scene");
        expect(prompt).toContain("add clear rim light and edge highlight");
        expect(prompt).toContain("key light color temperature tinted toward #22d3ee");
        expect(prompt).toContain("[lighting azimuth:180° elevation:0° brightness:20% rim:on]");
    });

    test("关闭 smartMode 时忽略智能描述；自定义模板遗漏 {{consistencyPrompt}} 时自动补齐", () => {
        const disabledSmart = buildLightingPrompt(
            { ...DEFAULT_LIGHTING_OPTIONS, smartMode: false, elevation: 80, brightness: 85 },
            "不应被拼入",
            "{{presetPrompt}}, {{lightDirectionPrompt}}, {{brightnessPrompt}}",
        );
        expect(disabledSmart).not.toContain("不应被拼入");
        expect(disabledSmart).toContain("this is a lighting-only edit of the reference image");
        expect(disabledSmart).toContain("strong top-down key light from directly above");
        expect(disabledSmart).toContain("high-key, bright and well-lit scene");
    });
});
