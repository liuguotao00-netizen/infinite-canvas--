import { describe, expect, it } from "vitest";

import type { TierForm } from "@/features/admin/types/admin-model-editor";

import { applyReferencePricingDiff, buildReferencePricingDiffRows } from "./reference-pricing-utils";

describe("reference-pricing-utils", () => {
    it("对 Token 模型仅同步成本价时不修改现有算力售价", () => {
        const current: TierForm[] = [
            {
                name: "默认",
                selector: {},
                billingMode: "token",
                unitPrice: 0,
                inputTokenPrice: 30,
                outputTokenPrice: 120,
                enabled: true,
                priceConfigured: true,
            },
        ];
        const diff = buildReferencePricingDiffRows({
            currentTiers: current,
            referenceTiers: [
                {
                    name: "Token 计费",
                    selector: {},
                    billingMode: "per_token",
                    currency: "USD",
                    inputTokenCost: 3,
                    outputTokenCost: 15,
                    cachedTokenCost: 0.3,
                },
            ],
            currencyFactor: 7.2,
            marginMultiplier: 1.5,
        });
        expect(diff).toHaveLength(1);
        expect(diff[0].action).toBe("update");
        expect(diff[0].convertedInputCost).toBe(21.6);
        expect(diff[0].convertedOutputCost).toBe(108);

        const next = applyReferencePricingDiff({ currentTiers: current, diffRows: diff, applyMode: "cost_only" });
        expect(next[0].costConfigured).toBe(true);
        expect(next[0].costInputTokenPrice).toBe(21.6);
        expect(next[0].costOutputTokenPrice).toBe(108);
        expect(next[0].inputTokenPrice).toBe(30);
        expect(next[0].outputTokenPrice).toBe(120);
    });

    it("对多模态 SKU 模型按 selector 精准对齐并按系数换算售价", () => {
        const current: TierForm[] = [
            {
                name: "720p 无声",
                selector: { resolution: "720p", generateAudio: "false" },
                billingMode: "per_second",
                unitPrice: 5,
                enabled: true,
                priceConfigured: true,
            },
        ];
        const diff = buildReferencePricingDiffRows({
            currentTiers: current,
            referenceTiers: [
                {
                    name: "720p · 无声",
                    selector: { generateAudio: "false", resolution: "720p" },
                    billingMode: "per_second",
                    currency: "CNY",
                    unitCost: 0.45,
                },
                {
                    name: "1080p · 有声",
                    selector: { resolution: "1080p", generateAudio: "true" },
                    billingMode: "per_second",
                    currency: "CNY",
                    unitCost: 1.44,
                },
            ],
            currencyFactor: 10,
            marginMultiplier: 1.5,
        });
        expect(diff[0].action).toBe("update");
        expect(diff[1].action).toBe("append");

        const next = applyReferencePricingDiff({ currentTiers: current, diffRows: diff, applyMode: "cost_and_price" });
        expect(next).toHaveLength(2);
        expect(next[0].costUnitPrice).toBe(4.5);
        expect(next[0].unitPrice).toBe(6.75);
        expect(next[1].name).toBe("1080p · 有声");
        expect(next[1].costUnitPrice).toBe(14.4);
        expect(next[1].unitPrice).toBe(21.6);
    });

    it("外币售价场景下彻底分离成本折算系数（原币->算力点）与售价汇率系数（原币->外币售价）", () => {
        const current: TierForm[] = [
            {
                name: "默认",
                selector: {},
                billingMode: "token",
                unitPrice: 0,
                inputTokenPrice: 0,
                outputTokenPrice: 0,
                enabled: true,
                priceConfigured: true,
            },
        ];
        // 官方原价 USD 3 / 15；表单售价币种为 USD（saleFactor=1, margin=1.5），后端成本以算力点计（costFactor=72）。
        const diff = buildReferencePricingDiffRows({
            currentTiers: current,
            referenceTiers: [
                {
                    name: "Token 计费",
                    selector: {},
                    billingMode: "per_token",
                    currency: "USD",
                    inputTokenCost: 3,
                    outputTokenCost: 15,
                },
            ],
            currencyFactor: 72,
            saleFactor: 1,
            marginMultiplier: 1.5,
        });
        expect(diff[0]!.convertedInputCost).toBe(216);
        expect(diff[0]!.convertedOutputCost).toBe(1080);
        expect(diff[0]!.convertedInputSale).toBe(4.5);
        expect(diff[0]!.convertedOutputSale).toBe(22.5);
    });
});
