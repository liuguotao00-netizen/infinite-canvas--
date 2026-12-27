import { describe, expect, it } from "vitest";

import { tierCostReady, tierSalePriceReady } from "./channel-model-billing";

describe("channel model tier sale/cost readiness", () => {
    it("allows explicit zero sale price but requires complete sale fields", () => {
        expect(tierSalePriceReady("fixed_request", false, { unitPrice: 0 })).toBe(true);
        expect(tierSalePriceReady("fixed_request", false, {})).toBe(false);
        expect(tierSalePriceReady("token", false, { inputTokenPrice: 1, outputTokenPrice: 2 })).toBe(true);
        expect(tierSalePriceReady("token", false, { inputTokenPrice: 1 })).toBe(false);
        expect(tierSalePriceReady("token", true, { outputTokenPrice: 2 })).toBe(true);
    });

    it("requires configured positive cost fields for each billing mode", () => {
        expect(tierCostReady("fixed_request", false, { costConfigured: false, costUnitPrice: 5 })).toBe(false);
        expect(tierCostReady("fixed_request", false, { costConfigured: true, costUnitPrice: 0 })).toBe(false);
        expect(tierCostReady("fixed_request", false, { costConfigured: true, costUnitPrice: 5 })).toBe(true);
        expect(tierCostReady("per_second", true, { costConfigured: true, costUnitPrice: 2 })).toBe(true);
        expect(tierCostReady("token", false, { costConfigured: true, costInputTokenPrice: 1, costOutputTokenPrice: 0 })).toBe(true);
        expect(tierCostReady("token", false, { costConfigured: true, costInputTokenPrice: 0, costOutputTokenPrice: 0 })).toBe(false);
        expect(tierCostReady("token", true, { costConfigured: true, costInputTokenPrice: 1 })).toBe(false);
        expect(
            tierCostReady("image_usage", false, {
                costConfigured: true,
                costImageInputPrice: 0,
                costImageOutputTiers: [{ maxPixels: 1024 * 1024, unitPrice: 1 }],
            }),
        ).toBe(true);
        expect(
            tierCostReady("image_usage", false, {
                costConfigured: true,
                costImageInputPrice: 0,
                costImageOutputTiers: [{ maxPixels: 1024 * 1024, unitPrice: 0 }],
            }),
        ).toBe(false);
    });

    it("cost-only tier is ready even without channel sale price", () => {
        const tier = { costConfigured: true, costUnitPrice: 0.4, unitPrice: 0 };
        expect(tierSalePriceReady("fixed_request", false, tier)).toBe(true);
        expect(tierCostReady("fixed_request", false, tier)).toBe(true);
        const missingSale = { costConfigured: true, costUnitPrice: 0.4 };
        expect(tierSalePriceReady("fixed_request", false, missingSale)).toBe(false);
        expect(tierCostReady("fixed_request", false, missingSale)).toBe(true);
    });
});
