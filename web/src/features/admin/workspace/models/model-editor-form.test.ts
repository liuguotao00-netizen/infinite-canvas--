import { describe, expect, it } from "vitest";

import type { AdminChannelModelDetail } from "@/features/admin/services/channel-models";

import { detailToForm, emptyTier, serializeEditorFormSnapshot, tierToPayload } from "./model-editor-form";

describe("channel model cost-only tier save round-trip", () => {
    it("keeps enabled cost-only tier without channel sale price", () => {
        const detail = {
            id: "cm-cost-only",
            channelId: "ch-1",
            modelKey: "tts-cost-only",
            displayName: "仅成本线路",
            capability: "audio",
            protocol: "openai-audio",
            enabled: true,
            priceCurrency: "credits",
            billingMode: "fixed_request",
            priceTiers: [
                {
                    id: "tier-cost",
                    name: "成本档",
                    selector: {},
                    billingMode: "fixed_request",
                    unitPriceMicrocredits: 0,
                    enabled: true,
                    priceConfigured: false,
                    costPricing: {
                        configured: true,
                        unitPriceMicrocredits: 400_000,
                    },
                },
            ],
        } as AdminChannelModelDetail;
        const form = detailToForm(detail);
        expect(form.tiers).toHaveLength(1);
        const tier = form.tiers[0];
        expect(tier.enabled).toBe(true);
        expect(tier.priceConfigured).toBe(false);
        expect(tier.costConfigured).toBe(true);
        const payload = tierToPayload(tier, 0, form.billingMode);
        expect(payload.enabled).toBe(true);
        expect(payload.priceConfigured).toBe(false);
        expect(payload.costPricing?.configured).toBe(true);
        expect(payload.costPricing?.unitPriceMicrocredits).toBe(400_000);
    });
});

describe("channel model token rules, currency and video selector round-trip", () => {
    it("preserves token price rules, token prices and USD currency across two saves", () => {
        const detail = {
            id: "cm-token-rules",
            channelId: "ch-1",
            modelKey: "gpt-5",
            displayName: "Token 模型",
            capability: "text",
            protocol: "chat-completion",
            enabled: true,
            priceCurrency: "USD",
            billingMode: "token",
            priceTiers: [
                {
                    id: "tier-token",
                    name: "Token 档",
                    selector: {},
                    billingMode: "token",
                    unitPriceMicrocredits: 0,
                    inputTokenPriceMicrocredits: 1_000_000,
                    outputTokenPriceMicrocredits: 2_000_000,
                    cachedTokenPriceMicrocredits: 500_000,
                    cacheWriteTokenPriceMicrocredits: 750_000,
                    tokenPriceRulesEnabled: true,
                    tokenPriceRules: [
                        {
                            enabled: true,
                            weekdays: [1, 2, 3, 4, 5],
                            start: "09:00",
                            end: "18:00",
                            minInputTokens: 0,
                            maxInputTokens: 0,
                            inputTokenPriceMicrocredits: 800_000,
                            outputTokenPriceMicrocredits: 1_800_000,
                            cachedTokenPriceMicrocredits: 400_000,
                            cacheWriteTokenPriceMicrocredits: 600_000,
                        },
                    ],
                    costPricing: {
                        configured: true,
                        inputTokenPriceMicrocredits: 400_000,
                        outputTokenPriceMicrocredits: 900_000,
                    },
                    enabled: true,
                    priceConfigured: true,
                },
            ],
        } as AdminChannelModelDetail;
        const firstForm = detailToForm(detail);
        expect(firstForm.priceCurrency).toBe("USD");
        const firstPayload = tierToPayload(firstForm.tiers[0], 0, firstForm.billingMode);
        expect(firstPayload.tokenPriceRulesEnabled).toBe(true);
        expect(firstPayload.tokenPriceRules).toHaveLength(1);
        expect(firstPayload.tokenPriceRules?.[0]).toMatchObject({
            start: "09:00",
            end: "18:00",
            weekdays: [1, 2, 3, 4, 5],
            inputTokenPriceMicrocredits: 800_000,
            outputTokenPriceMicrocredits: 1_800_000,
            cachedTokenPriceMicrocredits: 400_000,
            cacheWriteTokenPriceMicrocredits: 600_000,
        });
        // 用第一次保存结果回读后再次保存，确保分时规则与币种不丢失。
        const secondForm = detailToForm({ ...detail, priceTiers: [{ ...detail.priceTiers![0], ...firstPayload }] } as AdminChannelModelDetail);
        const secondPayload = tierToPayload(secondForm.tiers[0], 0, secondForm.billingMode);
        expect(secondForm.priceCurrency).toBe("USD");
        expect(secondPayload.tokenPriceRulesEnabled).toBe(true);
        expect(secondPayload.tokenPriceRules).toEqual(firstPayload.tokenPriceRules);
    });

    it("preserves video duration and fps selector across two saves with CNY currency", () => {
        const detail = {
            id: "cm-video-selector",
            channelId: "ch-1",
            modelKey: "veo-3",
            displayName: "视频模型",
            capability: "video",
            protocol: "gemini-veo",
            enabled: true,
            priceCurrency: "CNY",
            billingMode: "per_second",
            priceTiers: [
                {
                    id: "tier-video-1",
                    name: "5 秒 30fps",
                    selector: { videoSeconds: "5", fpsBand: "le30" },
                    billingMode: "per_second",
                    unitPriceMicrocredits: 2_000_000,
                    enabled: true,
                    priceConfigured: true,
                    costPricing: { configured: true, unitPriceMicrocredits: 500_000 },
                },
                {
                    id: "tier-video-2",
                    name: "10 秒 60fps",
                    selector: { videoSeconds: "10", fpsBand: "le60" },
                    billingMode: "per_second",
                    unitPriceMicrocredits: 3_000_000,
                    enabled: true,
                    priceConfigured: true,
                    costPricing: { configured: true, unitPriceMicrocredits: 700_000 },
                },
            ],
        } as AdminChannelModelDetail;
        const form = detailToForm(detail);
        expect(form.priceCurrency).toBe("CNY");
        const first = form.tiers.map((tier, index) => tierToPayload(tier, index, form.billingMode));
        expect(first[0].selector).toEqual({ videoSeconds: "5", fpsBand: "le30" });
        expect(first[1].selector).toEqual({ videoSeconds: "10", fpsBand: "le60" });
        const secondForm = detailToForm({
            ...detail,
            priceTiers: detail.priceTiers!.map((tier, index) => ({ ...tier, ...first[index] })),
        } as AdminChannelModelDetail);
        const second = secondForm.tiers.map((tier, index) => tierToPayload(tier, index, secondForm.billingMode));
        expect(second[0].selector).toEqual(first[0].selector);
        expect(second[1].selector).toEqual(first[1].selector);
    });

    it("serializeEditorFormSnapshot produces deterministic snapshots independent of JSON key ordering", () => {
        const snapA = serializeEditorFormSnapshot({
            channelId: "ch-1",
            modelKey: "seedream-4.5",
            displayName: "Seedream",
            capability: "image",
            protocol: "ark-images",
            billingMode: "fixed_request",
            priceCurrency: "credits",
            capabilityConfigText: '{"b":2,"a":1}',
            tiers: [{ ...emptyTier("fixed_request"), unitPrice: 5 }],
        });
        const snapB = serializeEditorFormSnapshot({
            channelId: " ch-1 ",
            modelKey: "seedream-4.5",
            displayName: "Seedream ",
            capability: "image",
            protocol: "ark-images",
            billingMode: "fixed_request",
            priceCurrency: "credits",
            capabilityConfigText: '{\n  "a": 1,\n  "b": 2\n}',
            tiers: [{ ...emptyTier("fixed_request"), unitPrice: 5 }],
        });
        const snapDirty = serializeEditorFormSnapshot({
            channelId: "ch-1",
            modelKey: "seedream-4.5",
            displayName: "Seedream Pro",
            capability: "image",
            protocol: "ark-images",
            billingMode: "fixed_request",
            priceCurrency: "credits",
            capabilityConfigText: '{"a":1,"b":2}',
            tiers: [{ ...emptyTier("fixed_request"), unitPrice: 5 }],
        });
        expect(snapA).toBe(snapB);
        expect(snapA).not.toBe(snapDirty);
    });
});
