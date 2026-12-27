import { ADMIN_CREDIT_SCALE } from "@/features/admin";
import type { LogicalImagePricing, LogicalModelMutation, PublicLogicalModel } from "@/shared/api/logical-models";
import { formatMicroCredits } from "@/shared/lib/credit-ledger";

export type LogicalModelPricePolicy = "channel" | "unified";

type LogicalModelImageOutputTierForm = {
    maxPixels: number;
    unitPrice: number;
};

export type LogicalModelPriceFormValues = {
    pricePolicy: LogicalModelPricePolicy;
    billingMode: string;
    unitPrice: number;
    inputTokenPrice: number;
    outputTokenPrice: number;
    cachedTokenPrice: number;
    cacheWriteTokenPrice: number;
    referenceVideoBilling: boolean;
    referenceVideoUnitPrice: number;
    referenceVideoOutputTokenPrice: number;
    imageInputPrice: number;
    imageFreeInputs: number;
    imageOutputTiers: LogicalModelImageOutputTierForm[];
};

type LogicalModelPricingPayload = Pick<
    LogicalModelMutation,
    | "pricePolicy"
    | "billingMode"
    | "unitPriceMicrocredits"
    | "inputPriceMicrocredits"
    | "outputPriceMicrocredits"
    | "cachedPriceMicrocredits"
    | "cacheWritePriceMicrocredits"
    | "referenceVideoBilling"
    | "referenceVideoUnitPriceMicrocredits"
    | "referenceVideoOutputTokenPriceMicrocredits"
    | "imagePricing"
>;

const DEFAULT_IMAGE_OUTPUT_TIER: LogicalModelImageOutputTierForm = { maxPixels: 1024 * 1024, unitPrice: 0 };

function microToPrice(micro?: number | null): number {
    return Number(micro || 0) / ADMIN_CREDIT_SCALE;
}

function priceToMicro(value: unknown): number {
    const numeric = Number(value);
    return Number.isFinite(numeric) && numeric > 0 ? Math.round(numeric * ADMIN_CREDIT_SCALE) : 0;
}

export function logicalModelBillingModeOptions(capability?: string): Array<{ label: string; value: string }> {
    const options = [{ label: "按次", value: "fixed_request" }];
    if (capability === "image") options.push({ label: "图片用量", value: "image_usage" });
    if (capability === "video" || capability === "audio") options.push({ label: "按秒", value: "per_second" });
    // 后端统一价 Token 仅支持文本与视频前台模型（audio 路由不支持 Token 计费），编辑器不得向音频提供该选项。
    if (capability === "text" || capability === "video") {
        options.push({ label: capability === "video" ? "视频 Token" : "Token", value: "token" });
    }
    return options;
}

export function logicalModelPriceToForm(model?: Partial<PublicLogicalModel> | null): LogicalModelPriceFormValues {
    const policy: LogicalModelPricePolicy = model?.pricePolicy === "channel" ? "channel" : "unified";
    const imagePricing = model?.imagePricing;
    const outputTiers = (imagePricing?.outputTiers || []).map((tier) => ({
        maxPixels: Number(tier.maxPixels) || 0,
        unitPrice: microToPrice(tier.unitPriceMicrocredits),
    }));
    return {
        pricePolicy: policy,
        billingMode: model?.billingMode || "fixed_request",
        unitPrice: microToPrice(model?.unitPriceMicrocredits),
        inputTokenPrice: microToPrice(model?.inputPriceMicrocredits),
        outputTokenPrice: microToPrice(model?.outputPriceMicrocredits),
        cachedTokenPrice: microToPrice(model?.cachedPriceMicrocredits),
        cacheWriteTokenPrice: microToPrice(model?.cacheWritePriceMicrocredits),
        referenceVideoBilling: model?.referenceVideoBilling === true,
        referenceVideoUnitPrice: microToPrice(model?.referenceVideoUnitPriceMicrocredits),
        referenceVideoOutputTokenPrice: microToPrice(model?.referenceVideoOutputTokenPriceMicrocredits),
        imageInputPrice: microToPrice(imagePricing?.inputPriceMicrocredits),
        imageFreeInputs: Number(imagePricing?.freeInputImages) || 0,
        imageOutputTiers: outputTiers.length ? outputTiers : [{ ...DEFAULT_IMAGE_OUTPUT_TIER }],
    };
}

function normalizeImagePricing(values: LogicalModelPriceFormValues): LogicalImagePricing {
    const tiers = (values.imageOutputTiers || []).length ? values.imageOutputTiers : [DEFAULT_IMAGE_OUTPUT_TIER];
    return {
        inputPriceMicrocredits: priceToMicro(values.imageInputPrice),
        freeInputImages: Math.max(0, Math.round(Number(values.imageFreeInputs) || 0)),
        outputTiers: tiers.map((tier) => ({
            maxPixels: Math.max(0, Math.round(Number(tier.maxPixels) || 0)),
            unitPriceMicrocredits: priceToMicro(tier.unitPrice),
        })),
    };
}

export function logicalModelPricePayload(
    values: LogicalModelPriceFormValues,
    capability?: string,
): LogicalModelPricingPayload {
    if (values.pricePolicy === "channel") {
        return {
            pricePolicy: "channel",
            billingMode: "fixed_request",
            unitPriceMicrocredits: 0,
            inputPriceMicrocredits: 0,
            outputPriceMicrocredits: 0,
            cachedPriceMicrocredits: 0,
            cacheWritePriceMicrocredits: 0,
            referenceVideoBilling: false,
            referenceVideoUnitPriceMicrocredits: 0,
            referenceVideoOutputTokenPriceMicrocredits: 0,
            imagePricing: null,
        };
    }
    const billingMode = values.billingMode || "fixed_request";
    const isVideo = capability === "video";
    const referenceEligible = isVideo && (billingMode === "per_second" || billingMode === "token");
    const referenceVideoBilling = referenceEligible && values.referenceVideoBilling === true;
    const outputTokenPrice = priceToMicro(values.outputTokenPrice);
    const payload: LogicalModelPricingPayload = {
        pricePolicy: "unified",
        billingMode,
        unitPriceMicrocredits: billingMode === "fixed_request" || billingMode === "per_second" ? priceToMicro(values.unitPrice) : 0,
        inputPriceMicrocredits: billingMode === "token" && !isVideo ? priceToMicro(values.inputTokenPrice) : 0,
        outputPriceMicrocredits: billingMode === "token" ? outputTokenPrice : 0,
        cachedPriceMicrocredits: billingMode === "token" && !isVideo ? priceToMicro(values.cachedTokenPrice) : 0,
        cacheWritePriceMicrocredits: billingMode === "token" && !isVideo ? priceToMicro(values.cacheWriteTokenPrice) : 0,
        referenceVideoBilling,
        referenceVideoUnitPriceMicrocredits:
            referenceVideoBilling && billingMode === "per_second" ? priceToMicro(values.referenceVideoUnitPrice) : 0,
        referenceVideoOutputTokenPriceMicrocredits:
            referenceVideoBilling && billingMode === "token" ? priceToMicro(values.referenceVideoOutputTokenPrice) : 0,
        imagePricing: billingMode === "image_usage" ? normalizeImagePricing(values) : null,
    };
    return payload;
}

export function logicalModelPriceFormError(
    values: LogicalModelPriceFormValues,
    capability?: string,
): string | null {
    if (values.pricePolicy === "channel") return null;
    const mode = values.billingMode || "fixed_request";
    const isVideo = capability === "video";
    if (mode === "token" && capability !== "text" && capability !== "video") {
        return "当前能力不支持 Token 计费，请选择按次或按秒";
    }
    if (mode === "fixed_request" || mode === "per_second") {
        if (!(Number(values.unitPrice) > 0)) return mode === "per_second" ? "请填写有效的每秒售价" : "请填写有效的每次售价";
    } else if (mode === "token") {
        if (isVideo) {
            if (!(Number(values.outputTokenPrice) > 0)) return "请填写有效的视频 Token 售价";
        } else if (!(Number(values.inputTokenPrice) > 0) && !(Number(values.outputTokenPrice) > 0)) {
            return "请填写有效的输入或输出 Token 售价";
        }
    } else if (mode === "image_usage") {
        const tiers = values.imageOutputTiers || [];
        if (!tiers.length) return "至少配置一个图片输出价格档";
        let previous = 0;
        for (let index = 0; index < tiers.length; index += 1) {
            const tier = tiers[index];
            const maxPixels = Number(tier.maxPixels) || 0;
            if (maxPixels < 0 || (maxPixels === 0 && index !== tiers.length - 1) || (maxPixels > 0 && maxPixels <= previous)) {
                return "图片输出像素上限必须递增，0 仅可用于最后一个不限像素档";
            }
            if (maxPixels > 0) previous = maxPixels;
            if (!(Number(tier.unitPrice) >= 0)) return "图片输出价格不能小于 0";
        }
    }
    const referenceEligible = isVideo && (mode === "per_second" || mode === "token");
    if (referenceEligible && values.referenceVideoBilling === true) {
        if (mode === "per_second" && !(Number(values.referenceVideoUnitPrice) > 0)) return "请填写带参考视频的每秒售价";
        if (mode === "token" && !(Number(values.referenceVideoOutputTokenPrice) > 0)) return "请填写带参考视频的视频 Token 售价";
    }
    return null;
}

export function logicalModelPriceSummary(
    model: Pick<
        PublicLogicalModel,
        "pricePolicy" | "billingMode" | "displayPrice" | "priceLabel" | "unitPriceMicrocredits" | "inputPriceMicrocredits" | "outputPriceMicrocredits"
    >,
): string {
    if (model.pricePolicy === "channel") {
        if (model.displayPrice && model.displayPrice > 0) return `渠道价 · ${formatMicroCredits(model.displayPrice)} 积分`;
        return model.priceLabel && model.priceLabel !== "未配置" ? `渠道价 · ${model.priceLabel}` : "渠道价";
    }
    const display = model.displayPrice || 0;
    if (model.billingMode === "fixed_request" && display > 0) return `统一价 · ${formatMicroCredits(display)} 积分/次`;
    if (model.billingMode === "per_second" && display > 0) return `统一价 · ${formatMicroCredits(display)} 积分/秒`;
    if (model.billingMode === "token") {
        const output = model.outputPriceMicrocredits || 0;
        const input = model.inputPriceMicrocredits || 0;
        if (output > 0) return `统一价 · ${formatMicroCredits(output)} 积分/百万输出 Token${input > 0 ? ` · ${formatMicroCredits(input)} 积分/百万输入 Token` : ""}`;
        if (input > 0) return `统一价 · ${formatMicroCredits(input)} 积分/百万输入 Token`;
    }
    if (model.billingMode === "image_usage") return "统一价 · 按图片用量计费";
    return "统一价 · 未配置";
}
