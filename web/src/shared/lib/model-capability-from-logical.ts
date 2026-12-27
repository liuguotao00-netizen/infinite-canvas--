import type { PublicLogicalModel } from "@/shared/api/logical-models";
import type { CatalogModelCost } from "@/shared/lib/model-config-pure";
import { stringDefaultOptions } from "@/shared/api/logical-models";
import { defaultModelCapabilityConfig } from "@/shared/lib/model-capability-defaults";

/** 将公开逻辑模型投影为 catalog modelCost（不暴露路由/渠道）。 */
export function logicalModelToCatalogCost(item: PublicLogicalModel): CatalogModelCost {
    const spec = item.capabilitySpec;
    const capability = item.capability || spec?.capability || "text";
    const defaults = defaultModelCapabilityConfig("", item.id);
    const capabilityConfig: Record<string, unknown> = {
        version: 1,
        ...(capability === "image" && spec
            ? {
                  image: {
                      ...defaults.image,
                      references: {
                          promptMaxChars: 32000,
                          maxImages: spec.inputs?.image?.max ?? defaults.image?.references.maxImages ?? 0,
                          maxImageBytes: 30 * 1024 * 1024,
                          maskSupported: (spec.inputs?.mask?.max ?? 0) > 0,
                      },
                  },
              }
            : {}),
        ...(capability === "video" && spec
            ? {
                  video: {
                      ...defaults.video,
                      operations: spec.operations?.length ? spec.operations : defaults.video?.operations,
                      defaultOperation: spec.operations?.[0] || defaults.video?.defaultOperation,
                  },
              }
            : {}),
        ...(capability === "text"
            ? {
                  text: {
                      ...defaults.text,
                      ...(item.supportsThinking && item.thinkingLevels?.length
                          ? { thinking: { mode: "levels", levels: item.thinkingLevels, default: item.thinkingDefault || item.thinkingLevels[0] } }
                          : {}),
                  },
              }
            : {}),
    };
    return {
        model: item.id,
        capability,
        protocol: "",
        displayName: item.name || item.code,
        channelLabel: item.name || item.code,
        logicalModelId: item.id,
        logicalCapabilitySpec: spec as Record<string, unknown> | undefined,
        billingMode: item.billingMode,
        defaultOptions: stringDefaultOptions(item.defaultOptions),
        logicalPriceTiers: (item.priceTiers || []).map((tier, index) => ({
            id: `${item.id}:${index}`,
            selector: tier.selector || {},
            videoSeconds: tier.videoSeconds,
            imagePricing: tier.imagePricing,
            billingMode: tier.billingMode || "credits",
            priceCurrency: tier.priceCurrency || "credits",
            unitPriceMicrocredits: tier.unitPriceMicrocredits || 0,
            inputTokenPriceMicrocredits: tier.inputTokenPriceMicrocredits,
            outputTokenPriceMicrocredits: tier.outputTokenPriceMicrocredits,
            cachedTokenPriceMicrocredits: tier.cachedTokenPriceMicrocredits,
            cacheWriteTokenPriceMicrocredits: tier.cacheWriteTokenPriceMicrocredits,
        })),
        displayPrice: item.displayPrice,
        priceLabel: item.priceLabel,
        available: item.available,
        capabilityConfig,
    };
}