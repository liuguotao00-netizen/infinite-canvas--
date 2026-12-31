import { ADMIN_CREDIT_SCALE } from "@/features/admin";
import {
    CHANNEL_MODEL_TAG_COLORS,
    type AdminChannelModelDetail,
    type AdminChannelModelPriceTier,
    type SaveAdminChannelModelBody,
} from "@/features/admin/services/channel-models";

import type { EditorForm, ImageOutputTierForm, TierForm, TokenRuleForm } from "@/features/admin/types/admin-model-editor";

const defaultImageOutputTier = (): ImageOutputTierForm => ({ maxPixels: 1024 * 1024, unitPrice: 0 });

function normalizeTierSelector(selector?: Record<string, string>): Record<string, string> {
    const out: Record<string, string> = {};
    for (const [key, value] of Object.entries(selector || {})) {
        const text = String(value ?? "").trim();
        if (text && text !== "*") out[key] = text;
    }
    return out;
}

function imageOutputTiersFromPricing(
    tiers: { maxPixels?: number; unitPriceMicrocredits?: number }[] | undefined,
    fallbackUnitPrice = 0,
): ImageOutputTierForm[] {
    const mapped = (tiers || []).map((tier) => ({
        maxPixels: tier.maxPixels || 1024 * 1024,
        unitPrice: (tier.unitPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
    }));
    return mapped.length ? mapped : [{ ...defaultImageOutputTier(), unitPrice: fallbackUnitPrice }];
}

function imageOutputTiersToPayload(tiers: ImageOutputTierForm[] | undefined) {
    const list = tiers?.length ? tiers : [defaultImageOutputTier()];
    return list.map((tier) => ({
        maxPixels: Math.round(Number(tier.maxPixels) || 1024 * 1024),
        unitPriceMicrocredits: Math.round((Number(tier.unitPrice) || 0) * ADMIN_CREDIT_SCALE),
    }));
}

export function emptyTier(billingMode = "fixed_request"): TierForm {
    return {
        name: "默认",
        selector: {},
        providerModelKey: "",
        billingMode,
        unitPrice: 0,
        inputTokenPrice: 0,
        outputTokenPrice: 0,
        cachedTokenPrice: 0,
        cacheWriteTokenPrice: 0,
        referenceVideoUnitPrice: 0,
        referenceVideoOutputTokenPrice: 0,
        imageInputPrice: 0,
        imageFreeInputs: 0,
        imageOutputTiers: [defaultImageOutputTier()],
        costUnitPrice: 0,
        costInputTokenPrice: 0,
        costOutputTokenPrice: 0,
        costCachedTokenPrice: 0,
        costCacheWriteTokenPrice: 0,
        costReferenceVideoUnitPrice: 0,
        costReferenceVideoOutputTokenPrice: 0,
        costImageInputPrice: 0,
        costImageOutputTiers: [defaultImageOutputTier()],
        costConfigured: false,
        tokenPriceRulesEnabled: false,
        tokenPriceRules: [],
        enabled: true,
        priceConfigured: true,
    };
}

export function emptyCapabilityConfig(): Record<string, unknown> {
    return { version: 1 };
}

function tierFromDetail(tier: AdminChannelModelPriceTier, defaultBilling: string): TierForm {
    const billingMode = tier.billingMode || defaultBilling;
    const cost = tier.costPricing;
    return {
        id: tier.id,
        name: tier.name || "默认",
        selector: normalizeTierSelector(tier.selector),
        providerModelKey: tier.providerModelKey || "",
        billingMode,
        unitPrice: (tier.unitPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        inputTokenPrice: (tier.inputTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        outputTokenPrice: (tier.outputTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        cachedTokenPrice: (tier.cachedTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        cacheWriteTokenPrice: (tier.cacheWriteTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        referenceVideoUnitPrice: (tier.referenceVideoUnitPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        referenceVideoOutputTokenPrice: (tier.referenceVideoOutputTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        imageInputPrice: (tier.imagePricing?.inputPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        imageFreeInputs: tier.imagePricing?.freeInputImages || 0,
        imageOutputTiers: imageOutputTiersFromPricing(tier.imagePricing?.outputTiers),
        costUnitPrice: (cost?.unitPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        costInputTokenPrice: (cost?.inputTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        costOutputTokenPrice: (cost?.outputTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        costCachedTokenPrice: (cost?.cachedTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        costCacheWriteTokenPrice: (cost?.cacheWriteTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        costReferenceVideoUnitPrice: (cost?.referenceVideoUnitPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        costReferenceVideoOutputTokenPrice: (cost?.referenceVideoOutputTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        costImageInputPrice: (cost?.imagePricing?.inputPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        costImageOutputTiers: imageOutputTiersFromPricing(cost?.imagePricing?.outputTiers),
        costConfigured: cost?.configured === true,
        tokenPriceRulesEnabled: tier.tokenPriceRulesEnabled === true,
        tokenPriceRules: (tier.tokenPriceRules || []).map(ruleToForm),
        enabled: tier.enabled !== false,
        priceConfigured: tier.priceConfigured === true,
    };
}

function ruleToForm(rule: NonNullable<AdminChannelModelPriceTier["tokenPriceRules"]>[number]): TokenRuleForm {
    return {
        enabled: rule.enabled !== false,
        weekdays: rule.weekdays || [],
        start: rule.start || "00:00",
        end: rule.end || "24:00",
        minInputTokens: Number(rule.minInputTokens) || 0,
        maxInputTokens: Number(rule.maxInputTokens) || 0,
        inputTokenPrice: (rule.inputTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        outputTokenPrice: (rule.outputTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        cachedTokenPrice: (rule.cachedTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
        cacheWriteTokenPrice: (rule.cacheWriteTokenPriceMicrocredits || 0) / ADMIN_CREDIT_SCALE,
    };
}

export function detailToForm(detail: AdminChannelModelDetail): EditorForm {
    const billingMode = detail.billingMode || "fixed_request";
    const config =
        detail.capabilityConfig && typeof detail.capabilityConfig === "object"
            ? detail.capabilityConfig
            : emptyCapabilityConfig();
    return {
        displayName: detail.displayName?.trim() || "未分类",
        description: detail.description || "",
        providerModelKey: detail.providerModelKey || "",
        channelLabel: detail.channelLabel || "",
        icon: detail.icon || "",
        sortOrder: detail.sortOrder ?? 0,
        tagLabels: (detail.tags || []).map((tag) => tag.text || "").filter(Boolean),
        tagColor: detail.tags?.[0]?.color || "blue",
        capability: detail.capability || "text",
        protocol: detail.protocol || "",
        protocolRelease: detail.protocolRelease || "",
        enabled: detail.enabled !== false,
        referenceVideoBilling: detail.referenceVideoBilling === true,
        priceCurrency: detail.priceCurrency || "credits",
        billingMode,
        capabilityConfigText: JSON.stringify(config, null, 2),
        tiers: (detail.priceTiers || []).map((tier) => tierFromDetail(tier, billingMode)),
    };
}

export function tierToPayload(tier: TierForm, index: number, defaultBilling: string): AdminChannelModelPriceTier {
    const billingMode = tier.billingMode || defaultBilling;
    const item: AdminChannelModelPriceTier = {
        ...(tier.id ? { id: tier.id } : {}),
        name: (tier.name || "默认").trim(),
        selector: normalizeTierSelector(tier.selector),
        providerModelKey: (tier.providerModelKey || "").trim(),
        billingMode,
        unitPriceMicrocredits: Math.round((Number(tier.unitPrice) || 0) * ADMIN_CREDIT_SCALE),
        inputTokenPriceMicrocredits: Math.round((Number(tier.inputTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
        outputTokenPriceMicrocredits: Math.round((Number(tier.outputTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
        cachedTokenPriceMicrocredits: Math.round((Number(tier.cachedTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
        cacheWriteTokenPriceMicrocredits: Math.round((Number(tier.cacheWriteTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
        referenceVideoUnitPriceMicrocredits: Math.round((Number(tier.referenceVideoUnitPrice) || 0) * ADMIN_CREDIT_SCALE),
        referenceVideoOutputTokenPriceMicrocredits: Math.round((Number(tier.referenceVideoOutputTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
        tokenPriceRulesEnabled: tier.tokenPriceRulesEnabled === true,
        tokenPriceRules: (tier.tokenPriceRules || []).map((rule) => ({
            enabled: rule.enabled !== false,
            weekdays: rule.weekdays || [],
            start: rule.start || "",
            end: rule.end || "",
            minInputTokens: Math.round(Number(rule.minInputTokens) || 0),
            maxInputTokens: Math.round(Number(rule.maxInputTokens) || 0),
            inputTokenPriceMicrocredits: Math.round((Number(rule.inputTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
            outputTokenPriceMicrocredits: Math.round((Number(rule.outputTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
            cachedTokenPriceMicrocredits: Math.round((Number(rule.cachedTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
            cacheWriteTokenPriceMicrocredits: Math.round((Number(rule.cacheWriteTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
        })),
        costPricing: {
            configured: tier.costConfigured === true,
            unitPriceMicrocredits: Math.round((Number(tier.costUnitPrice) || 0) * ADMIN_CREDIT_SCALE),
            inputTokenPriceMicrocredits: Math.round((Number(tier.costInputTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
            outputTokenPriceMicrocredits: Math.round((Number(tier.costOutputTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
            cachedTokenPriceMicrocredits: Math.round((Number(tier.costCachedTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
            cacheWriteTokenPriceMicrocredits: Math.round((Number(tier.costCacheWriteTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
            referenceVideoUnitPriceMicrocredits: Math.round((Number(tier.costReferenceVideoUnitPrice) || 0) * ADMIN_CREDIT_SCALE),
            referenceVideoOutputTokenPriceMicrocredits: Math.round((Number(tier.costReferenceVideoOutputTokenPrice) || 0) * ADMIN_CREDIT_SCALE),
        },
        enabled: tier.enabled !== false,
        priceConfigured: tier.priceConfigured === true,
        sortOrder: index,
    };
    if (billingMode === "image_usage") {
        item.imagePricing = {
            inputPriceMicrocredits: Math.round((Number(tier.imageInputPrice) || 0) * ADMIN_CREDIT_SCALE),
            freeInputImages: Math.round(Number(tier.imageFreeInputs) || 0),
            outputTiers: imageOutputTiersToPayload(tier.imageOutputTiers),
        };
        if (tier.costConfigured) {
            item.costPricing = {
                ...item.costPricing,
                imagePricing: {
                    inputPriceMicrocredits: Math.round((Number(tier.costImageInputPrice) || 0) * ADMIN_CREDIT_SCALE),
                    freeInputImages: 0,
                    outputTiers: imageOutputTiersToPayload(tier.costImageOutputTiers),
                },
            };
        }
    }
    return item;
}

/** 将模型编辑表单值组装为后端保存/测试请求体。 */
export function buildSaveBody(
    values: EditorForm,
    capabilityConfig: Record<string, unknown> | null,
    priceTiers: SaveAdminChannelModelBody["priceTiers"],
): SaveAdminChannelModelBody {
    const tagColor = CHANNEL_MODEL_TAG_COLORS.includes((values.tagColor || "blue") as (typeof CHANNEL_MODEL_TAG_COLORS)[number])
        ? values.tagColor || "blue"
        : "blue";
    const tags = (values.tagLabels || [])
        .map((text) => text.trim())
        .filter(Boolean)
        .slice(0, 5)
        .map((text) => ({ text, color: tagColor }));
    return {
        ...(values.modelKey?.trim() ? { modelKey: values.modelKey.trim() } : {}),
        displayName: values.displayName,
        description: values.description,
        providerModelKey: values.providerModelKey,
        channelLabel: values.channelLabel,
        icon: values.icon,
        sortOrder: Number(values.sortOrder) || 0,
        tags,
        capability: values.capability,
        protocol: values.protocol,
        protocolRelease: values.protocolRelease,
        enabled: values.enabled,
        referenceVideoBilling: values.capability === "video" && values.referenceVideoBilling === true,
        priceCurrency: values.priceCurrency,
        billingMode: values.billingMode,
        capabilityConfig,
        priceTiers,
    };
}

function stableSortValue(value: unknown): unknown {
    if (Array.isArray(value)) return value.map(stableSortValue);
    if (value && typeof value === "object") {
        const sorted: Record<string, unknown> = {};
        for (const key of Object.keys(value as Record<string, unknown>).sort()) {
            const v = (value as Record<string, unknown>)[key];
            if (v !== undefined) sorted[key] = stableSortValue(v);
        }
        return sorted;
    }
    return value;
}

/**
 * 将模型编辑表单全量规范化为稳定序列化快照，用于真实 isDirty 脏检（修改后还原可准确归零）。
 */
export function serializeEditorFormSnapshot(values: Partial<EditorForm> | undefined): string {
    const safe = values || {};
    const billingMode = safe.billingMode || "fixed_request";
    let normalizedCapConfig: unknown = (safe.capabilityConfigText || "").trim();
    try {
        normalizedCapConfig = stableSortValue(JSON.parse(safe.capabilityConfigText || "{}"));
    } catch {
        // 保留原始文本以便非法 JSON 编辑也能触发脏态。
    }
    const normalizedTiers = (Array.isArray(safe.tiers) ? safe.tiers : []).map((tier, idx) =>
        stableSortValue(tierToPayload(tier, idx, billingMode)),
    );
    const snapshot = {
        channelId: String(safe.channelId || "").trim(),
        modelKey: String(safe.modelKey || "").trim(),
        displayName: String(safe.displayName || "").trim(),
        description: String(safe.description || "").trim(),
        providerModelKey: String(safe.providerModelKey || "").trim(),
        channelLabel: String(safe.channelLabel || "").trim(),
        icon: String(safe.icon || "").trim(),
        sortOrder: Number(safe.sortOrder) || 0,
        tagLabels: (Array.isArray(safe.tagLabels) ? safe.tagLabels : []).map((s) => String(s).trim()).filter(Boolean),
        tagColor: String(safe.tagColor || "blue").trim(),
        capability: String(safe.capability || "text").trim(),
        protocol: String(safe.protocol || "").trim(),
        protocolRelease: String(safe.protocolRelease || "").trim(),
        enabled: safe.enabled === true,
        referenceVideoBilling: safe.capability === "video" && safe.referenceVideoBilling === true,
        priceCurrency: String(safe.priceCurrency || "credits").trim(),
        billingMode,
        capabilityConfig: normalizedCapConfig,
        tiers: normalizedTiers,
    };
    return JSON.stringify(snapshot);
}