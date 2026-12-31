import { describe, expect, test } from "vitest";

import { priceSelectorIssueMessages } from "@/features/admin/lib/channel-model-price-selector";

import type { TierForm } from "@/features/admin/types/admin-model-editor";
import { emptyTier } from "./model-editor-form";
import {
    applyBillingModeToTiers,
    buildPricingCatalogPlan,
    classifyPricingTiers,
    compilePricingEditorState,
    extractPricingSkuDims,
    inferPricingMode,
    parsePricingEditorState,
    syncPricingTiersForActiveDims,
    transformPricingEditorDims,
} from "./pricing-sku-utils";

describe("pricing-sku-utils 自适应正交 SKU 矩阵、画幅联动与特例覆盖", () => {
    test("从视频能力配置提取分辨率、声音、画幅、方式与时长维度，并按 modeLimits 自动过滤非法画幅组合", () => {
        const cap = {
            video: {
                resolutions: ["720p", "1080p"],
                ratios: ["16:9", "9:16", "21:9"],
                generateAudio: { supported: true },
                operations: ["text_to_video", "image_to_video"],
                modeLimits: {
                    image_to_video: { ratios: ["16:9", "9:16"] },
                },
                duration: { selection: "enum", values: [5, 10] },
            },
        };
        const plan = buildPricingCatalogPlan("video", cap);
        expect(plan.dims.map((d) => d.key)).toEqual(["vquality", "videoGenerateAudio", "size", "operation", "videoSeconds"]);

        const synced = syncPricingTiersForActiveDims({
            capability: "video",
            capabilityConfig: cap,
            plan,
            activeDimKeys: ["operation", "size"],
            existingTiers: [emptyTier("per_second")],
            defaultBillingMode: "per_second",
        });
        // text_to_video 支持 3 种画幅，image_to_video 受 modeLimits 限制只支持 2 种，共 5 行而非 6 行
        expect(synced).toHaveLength(5);
        expect(priceSelectorIssueMessages({ capability: "video", capabilityConfig: cap, tiers: synced })).toEqual([]);
    });

    test("K 档像素图片勾选「画幅 / 尺寸」时按真实启用 presets 展开，绝不与分辨率瞎乘产生死组合", () => {
        const cap = {
            image: {
                parameters: [
                    { name: "imageResolution", label: "分辨率", type: "string", values: ["1k", "2k"], pricing: true, enabled: true },
                    {
                        name: "size",
                        label: "尺寸",
                        type: "string",
                        encoding: "pixels",
                        values: ["1024x1024", "1824x1024", "2048x2048"],
                        pricing: true,
                        enabled: true,
                    },
                ],
                resolution: { supported: true, values: ["1k", "2k"], default: "1k" },
                size: {
                    parameter: "size",
                    values: ["1024x1024", "1824x1024", "2048x2048"],
                    presets: [
                        { tier: "1k", ratio: "1:1", width: 1024, height: 1024, size: "1024x1024" },
                        { tier: "1k", ratio: "16:9", width: 1824, height: 1024, size: "1824x1024" },
                        { tier: "2k", ratio: "1:1", width: 2048, height: 2048, size: "2048x2048" },
                    ],
                },
            },
        };
        const plan = buildPricingCatalogPlan("image", cap);
        expect(plan.coupledSizePresets).toHaveLength(3);

        // 即使同时传入 imageResolution + size + operation，也只会按 3 个真实像素预设 × 2 种方式 = 6 行展开（而非 2 × 3 × 2 = 12 行）
        const synced = syncPricingTiersForActiveDims({
            capability: "image",
            capabilityConfig: cap,
            plan,
            activeDimKeys: ["imageResolution", "size", "operation"],
            existingTiers: [emptyTier("fixed_request")],
            defaultBillingMode: "fixed_request",
        });
        expect(synced).toHaveLength(6);
        // 参数声明型图片模型带 operation 条件可通过保存校验（零报错）
        expect(priceSelectorIssueMessages({ capability: "image", capabilityConfig: cap, tiers: synced })).toEqual([]);
    });

    test("保留高优先级特例覆盖行与默认兜底档，且三层分类清晰无冲突", () => {
        const cap = {
            image: {
                resolution: { supported: true, values: ["1k", "2k", "4k"] },
                size: { parameter: "size", values: ["1024x1024", "2048x2048", "3808x1632"] },
            },
        };
        const plan = buildPricingCatalogPlan("image", cap);
        const existing: TierForm[] = [
            { ...emptyTier("fixed_request"), id: "t-1k", selector: { imageResolution: "1k" }, unitPrice: 2 },
            { ...emptyTier("fixed_request"), id: "t-4k", selector: { imageResolution: "4k" }, unitPrice: 8, providerModelKey: "img-4k" },
            // 2 个条件的高优先级特例行（4K · 3808x1632 卖 10）
            { ...emptyTier("fixed_request"), id: "t-ex", name: "4K 超宽", selector: { imageResolution: "4k", size: "3808x1632" }, unitPrice: 10 },
            // 0 个条件的默认兜底档
            { ...emptyTier("fixed_request"), id: "t-fb", name: "默认兜底", selector: {}, unitPrice: 3 },
        ];

        const inferred = inferPricingMode("image", existing);
        expect(inferred).toEqual({ mode: "sku", activeDimKeys: ["imageResolution"] });

        const synced = syncPricingTiersForActiveDims({
            capability: "image",
            capabilityConfig: cap,
            plan,
            activeDimKeys: ["imageResolution"],
            existingTiers: existing,
            defaultBillingMode: "fixed_request",
        });
        // 3 条主矩阵（1K/2K/4K）+ 1 条高优先级特例 + 1 条默认兜底 = 5 条
        expect(synced).toHaveLength(5);
        expect(priceSelectorIssueMessages({ capability: "image", capabilityConfig: cap, tiers: synced })).toEqual([]);

        const classified = classifyPricingTiers("image", cap, plan, ["imageResolution"], synced);
        expect(classified.matrixItems).toHaveLength(3);
        expect(classified.exceptionItems).toHaveLength(1);
        expect(classified.exceptionItems[0]!.tier.unitPrice).toBe(10);
        expect(classified.fallbackItem?.tier.unitPrice).toBe(3);
    });

    test("音频模型支持按语音合成 / 音色设计 / 音色复刻细分定价并通过校验", () => {
        const dims = extractPricingSkuDims("audio", null);
        expect(dims).toHaveLength(1);
        expect(dims[0]!.options.map((o) => o.value)).toEqual(["text_to_speech", "voice_design", "voice_clone"]);

        const plan = buildPricingCatalogPlan("audio", null);
        const synced = syncPricingTiersForActiveDims({
            capability: "audio",
            capabilityConfig: null,
            plan,
            activeDimKeys: ["operation"],
            existingTiers: [emptyTier("fixed_request")],
            defaultBillingMode: "fixed_request",
            keepFallback: true,
        });
        expect(synced).toHaveLength(4);
        expect(priceSelectorIssueMessages({ capability: "audio", capabilityConfig: null, tiers: synced })).toEqual([]);
    });

    test("显式正交状态机：扩维按父子集继承价格与上游 ID、缩维干净收敛绝不造假特例、取消最后维度自动收敛回一口价", () => {
        const cap = {
            video: {
                resolutions: ["720p", "1080p"],
                generateAudio: { supported: true },
                operations: ["text_to_video", "image_to_video"],
            },
        };
        const plan = buildPricingCatalogPlan("video", cap);
        const initialTiers: TierForm[] = [
            { ...emptyTier("per_second"), id: "t-720", selector: { vquality: "720p" }, unitPrice: 5, costConfigured: true, costUnitPrice: 2, providerModelKey: "vid-720" },
            { ...emptyTier("per_second"), id: "t-1080", selector: { vquality: "1080p" }, unitPrice: 12, costConfigured: true, costUnitPrice: 5, providerModelKey: "vid-1080" },
            { ...emptyTier("per_second"), id: "t-fb", name: "默认兜底", selector: {}, unitPrice: 6 },
        ];

        // 1. 解析初始 1 维状态（vquality）
        const state1 = parsePricingEditorState({
            capability: "video",
            capabilityConfig: cap,
            plan,
            billingMode: "per_second",
            priceCurrency: "credits",
            tiers: initialTiers,
        });
        expect(state1.mode).toBe("sku");
        expect(state1.activeDims).toEqual(["vquality"]);
        expect(state1.exceptions).toHaveLength(0);

        // 2. 扩维：vquality -> [vquality, videoGenerateAudio]，按父子集精确继承各自价格、成本和上游 ID
        const state2 = transformPricingEditorDims({
            state: state1,
            capability: "video",
            capabilityConfig: cap,
            plan,
            nextDims: ["vquality", "videoGenerateAudio"],
        });
        expect(state2.mode).toBe("sku");
        expect(state2.exceptions).toHaveLength(0);
        const compiled2 = compilePricingEditorState(state2, { capability: "video", capabilityConfig: cap, plan });
        // 4 条主矩阵 + 1 条兜底 = 5 条
        expect(compiled2).toHaveLength(5);
        const row720Silent = compiled2.find((t) => t.selector?.vquality === "720p" && t.selector?.videoGenerateAudio === "false");
        const row720Audio = compiled2.find((t) => t.selector?.vquality === "720p" && t.selector?.videoGenerateAudio === "true");
        const row1080Audio = compiled2.find((t) => t.selector?.vquality === "1080p" && t.selector?.videoGenerateAudio === "true");
        expect(row720Silent?.unitPrice).toBe(5);
        expect(row720Silent?.costUnitPrice).toBe(2);
        expect(row720Silent?.providerModelKey).toBe("vid-720");
        expect(row720Audio?.unitPrice).toBe(5);
        expect(row1080Audio?.unitPrice).toBe(12);
        expect(row1080Audio?.providerModelKey).toBe("vid-1080");

        // 3. 缩维：[vquality, videoGenerateAudio] -> [vquality]，干净收敛绝不把 2 维主矩阵行误转为假特例
        const state3 = transformPricingEditorDims({
            state: state2,
            capability: "video",
            capabilityConfig: cap,
            plan,
            nextDims: ["vquality"],
        });
        expect(state3.exceptions).toHaveLength(0);
        const compiled3 = compilePricingEditorState(state3, { capability: "video", capabilityConfig: cap, plan });
        // 2 条主矩阵 + 1 条兜底 = 3 条（无假特例）
        expect(compiled3).toHaveLength(3);
        expect(compiled3.find((t) => t.selector?.vquality === "720p")?.unitPrice).toBe(5);
        expect(compiled3.find((t) => t.selector?.vquality === "1080p")?.unitPrice).toBe(12);

        // 4. 取消最后一个维度：自动收敛回一口价基础定价
        const state4 = transformPricingEditorDims({
            state: state3,
            capability: "video",
            capabilityConfig: cap,
            plan,
            nextDims: [],
        });
        expect(state4.mode).toBe("flat");
        expect(state4.activeDims).toEqual([]);
        const compiled4 = compilePricingEditorState(state4, { capability: "video", capabilityConfig: cap, plan });
        expect(compiled4).toHaveLength(1);
        expect(compiled4[0]!.selector).toEqual({});
        expect(compiled4[0]!.unitPrice).toBe(6);

        // 5. 顶层计费方式全局同步所有档位（根治 P0-8）
        const switched = applyBillingModeToTiers(compiled2, "token");
        expect(switched.every((t) => t.billingMode === "token")).toBe(true);
    });
});
