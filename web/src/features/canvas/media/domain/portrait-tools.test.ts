import { describe, expect, test } from "vitest";

import {
    blendEmotionPixels,
    buildPortraitEmotionPrompt,
    emotionBlendshapes,
    emotionEditEllipse,
    emotionGenerationAspectRatio,
    NEUTRAL_EMOTION_PRESET,
    PORTRAIT_EMOTION_PRESETS,
    resolveEmotionEditRegion,
    sampleEdgeColorGains,
} from "./portrait-emotion";
import { buildPortraitTexturePrompt, DEFAULT_PORTRAIT_TEXTURE_SETTINGS, normalizePortraitTextureSettings } from "./portrait-texture";

describe("人像表情精调与质感微调纯域模块", () => {
    test("人像质感参数自动回退非法值并生成完整五维提示词", () => {
        const normalized = normalizePortraitTextureSettings({ skin: "invalid", sharpness: "high" });
        expect(normalized).toEqual({
            ...DEFAULT_PORTRAIT_TEXTURE_SETTINGS,
            sharpness: "high",
        });
        const prompt = buildPortraitTexturePrompt("保留胶片氛围", normalized);
        expect(prompt).toContain("保留胶片氛围");
        expect(prompt).toContain("锐度（高清锐化）");
        expect(prompt).toContain("人景融合（深度融合）");
    });

    test("25 格情绪矩阵完整，Blendshapes 随情绪变化，局部裁切提示词包含精确相对坐标", () => {
        expect(PORTRAIT_EMOTION_PRESETS).toHaveLength(25);
        expect(emotionBlendshapes(NEUTRAL_EMOTION_PRESET)).toEqual({});

        const joyful = PORTRAIT_EMOTION_PRESETS[0]!;
        expect(joyful.label).toBe("欣喜若狂");
        const shapes = emotionBlendshapes(joyful);
        expect(shapes.mouthSmile_L).toBeGreaterThan(0.5);
        expect(shapes.cheekSquint_L).toBeGreaterThan(0.2);

        const faceBox = { id: "f1", x: 300, y: 120, width: 200, height: 220, source: "detected" as const };
        const editRegion = resolveEmotionEditRegion(faceBox, 1000, 1000);
        expect(editRegion.x).toBeLessThan(faceBox.x);
        expect(editRegion.y).toBeLessThan(faceBox.y);
        expect(editRegion.width).toBeGreaterThan(faceBox.width);
        expect(editRegion.height).toBeGreaterThan(faceBox.height);
        expect(["1:1", "2:3", "3:2"]).toContain(emotionGenerationAspectRatio(editRegion));

        const prompt = buildPortraitEmotionPrompt(joyful, {
            characterName: "人物 1",
            faceBox,
            editRegion,
        });
        expect(prompt).toContain("人物 1");
        expect(prompt).toContain("目标情绪：欣喜若狂");
        expect(prompt).toContain("最终仅将该人脸周围的椭圆区域融合回原图");
    });

    test("边缘 RGB 色彩增益校准与羽化椭圆融合保持椭圆外原图像素 100% 不动", () => {
        const width = 40;
        const height = 40;
        const faceBox = { id: "f2", x: 14, y: 14, width: 12, height: 12, source: "manual" as const };
        const region = { x: 0, y: 0, width, height };
        const ellipse = emotionEditEllipse(faceBox, region);

        const source = new Uint8ClampedArray(width * height * 4);
        const generated = new Uint8ClampedArray(width * height * 4);
        for (let index = 0; index < width * height; index += 1) {
            const offset = index * 4;
            // 原图偏亮 (120, 100, 80)，生成图整体暗一些 (100, 100, 100)
            source[offset] = 120;
            source[offset + 1] = 100;
            source[offset + 2] = 80;
            source[offset + 3] = 255;

            generated[offset] = 100;
            generated[offset + 1] = 100;
            generated[offset + 2] = 100;
            generated[offset + 3] = 255;
        }
        // 在中心替换明显不同的目标色
        const centerOffset = (20 * width + 20) * 4;
        generated[centerOffset] = 200;
        generated[centerOffset + 1] = 50;
        generated[centerOffset + 2] = 50;

        const gains = sampleEdgeColorGains(source, generated, width, height, ellipse);
        expect(gains[0]).toBeGreaterThan(1.1);
        expect(gains[2]).toBeLessThan(0.9);

        blendEmotionPixels(source, generated, width, height, ellipse, gains);
        // 角落（椭圆外）必须保持原图 (120, 100, 80) 零改动
        expect([source[0], source[1], source[2], source[3]]).toEqual([120, 100, 80, 255]);
        // 中心（椭圆内）已被融合更新
        expect(source[centerOffset]).toBeGreaterThan(180);
        expect(source[centerOffset + 1]).toBeLessThan(80);
    });
});
