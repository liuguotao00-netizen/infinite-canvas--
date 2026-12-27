import { describe, expect, it } from "vitest";

import {
    logicalModelBillingModeOptions,
    logicalModelPriceFormError,
    logicalModelPricePayload,
    logicalModelPriceSummary,
    logicalModelPriceToForm,
} from "@/features/admin/workspace/logical-models/logical-model-pricing";

describe("logical-model-pricing", () => {
    it("round-trips unified fixed price without switching to channel", () => {
        const form = logicalModelPriceToForm({
            pricePolicy: "unified",
            billingMode: "fixed_request",
            unitPriceMicrocredits: 10_000_000,
        });
        expect(form.pricePolicy).toBe("unified");
        expect(form.unitPrice).toBe(10);
        const payload = logicalModelPricePayload(form, "text");
        expect(payload.pricePolicy).toBe("unified");
        expect(payload.billingMode).toBe("fixed_request");
        expect(payload.unitPriceMicrocredits).toBe(10_000_000);
        expect(payload.referenceVideoBilling).toBe(false);
        expect(payload.imagePricing).toBeNull();
    });

    it("defaults missing policy to unified and clears residual fields for channel policy", () => {
        const form = logicalModelPriceToForm(null);
        expect(form.pricePolicy).toBe("unified");
        const channel = logicalModelPricePayload(
            {
                ...form,
                pricePolicy: "channel",
                billingMode: "token",
                unitPrice: 99,
                outputTokenPrice: 12,
                referenceVideoBilling: true,
                referenceVideoUnitPrice: 5,
            },
            "video",
        );
        expect(channel.pricePolicy).toBe("channel");
        expect(channel.billingMode).toBe("fixed_request");
        expect(channel.unitPriceMicrocredits).toBe(0);
        expect(channel.outputPriceMicrocredits).toBe(0);
        expect(channel.referenceVideoBilling).toBe(false);
        expect(channel.referenceVideoUnitPriceMicrocredits).toBe(0);
        expect(channel.imagePricing).toBeNull();
    });

    it("builds per-second reference video, token and image usage payloads separately", () => {
        const base = logicalModelPriceToForm(null);
        const perSecond = logicalModelPricePayload(
            {
                ...base,
                billingMode: "per_second",
                unitPrice: 2,
                referenceVideoBilling: true,
                referenceVideoUnitPrice: 3,
            },
            "video",
        );
        expect(perSecond.unitPriceMicrocredits).toBe(2_000_000);
        expect(perSecond.referenceVideoBilling).toBe(true);
        expect(perSecond.referenceVideoUnitPriceMicrocredits).toBe(3_000_000);
        expect(perSecond.referenceVideoOutputTokenPriceMicrocredits).toBe(0);

        const token = logicalModelPricePayload(
            {
                ...base,
                billingMode: "token",
                inputTokenPrice: 1,
                outputTokenPrice: 4,
                cachedTokenPrice: 2,
                cacheWriteTokenPrice: 3,
                referenceVideoBilling: true,
                referenceVideoOutputTokenPrice: 6,
            },
            "video",
        );
        expect(token.inputPriceMicrocredits).toBe(0);
        expect(token.outputPriceMicrocredits).toBe(4_000_000);
        expect(token.referenceVideoOutputTokenPriceMicrocredits).toBe(6_000_000);
        expect(token.unitPriceMicrocredits).toBe(0);
        expect(token.imagePricing).toBeNull();

        const image = logicalModelPricePayload(
            {
                ...base,
                billingMode: "image_usage",
                imageInputPrice: 0.5,
                imageFreeInputs: 1,
                imageOutputTiers: [
                    { maxPixels: 1024 * 1024, unitPrice: 2 },
                    { maxPixels: 0, unitPrice: 4 },
                ],
            },
            "image",
        );
        expect(image.imagePricing).toEqual({
            inputPriceMicrocredits: 500_000,
            freeInputImages: 1,
            outputTiers: [
                { maxPixels: 1024 * 1024, unitPriceMicrocredits: 2_000_000 },
                { maxPixels: 0, unitPriceMicrocredits: 4_000_000 },
            ],
        });
        expect(image.unitPriceMicrocredits).toBe(0);
    });

    it("does not offer Token billing for audio which backend unified pricing rejects", () => {
        const audioModes = logicalModelBillingModeOptions("audio").map((item) => item.value);
        expect(audioModes).toEqual(["fixed_request", "per_second"]);
        expect(audioModes).not.toContain("token");
        expect(logicalModelBillingModeOptions("text").map((item) => item.value)).toContain("token");
        expect(logicalModelBillingModeOptions("video").map((item) => item.value)).toContain("token");
        expect(logicalModelBillingModeOptions("image").map((item) => item.value)).toContain("image_usage");
        expect(logicalModelBillingModeOptions("image").map((item) => item.value)).not.toContain("token");
        const base = logicalModelPriceToForm(null);
        expect(logicalModelPriceFormError({ ...base, billingMode: "token", outputTokenPrice: 1 }, "audio")).toContain("不支持 Token");
    });

    it("validates required unified price fields and displays both policies", () => {
        const base = logicalModelPriceToForm(null);
        expect(logicalModelPriceFormError({ ...base, unitPrice: 0 }, "text")).toContain("每次售价");
        expect(logicalModelPriceFormError({ ...base, billingMode: "token" }, "text")).toContain("Token 售价");
        expect(
            logicalModelPriceFormError(
                {
                    ...base,
                    billingMode: "image_usage",
                    imageOutputTiers: [
                        { maxPixels: 100, unitPrice: 1 },
                        { maxPixels: 100, unitPrice: 2 },
                    ],
                },
                "image",
            ),
        ).toContain("递增");
        expect(
            logicalModelPriceFormError(
                { ...base, pricePolicy: "channel", billingMode: "token", unitPrice: 0 },
                "text",
            ),
        ).toBeNull();

        expect(
            logicalModelPriceSummary({
                pricePolicy: "channel",
                billingMode: "fixed_request",
                priceLabel: "按渠道规格计费",
            }),
        ).toBe("渠道价 · 按渠道规格计费");
        expect(
            logicalModelPriceSummary({
                pricePolicy: "unified",
                billingMode: "fixed_request",
                displayPrice: 10_000_000,
            }),
        ).toContain("10 积分/次");
    });
});
