import { catalogPriceTiersForModel, videoDraftCapabilityFor } from "@/shared/lib/catalog-capability";
import { imagePriceSelector, normalizeImagePriceSelector } from "@/shared/lib/image-pricing";
import { mediaSettingIssues, resolvedMediaConfig } from "@/shared/lib/media-settings";
import { mergedImageCapabilityConfig } from "@/shared/lib/model-image-selection";
import { modelRequestOptions, resolveVideoOperation, type ModelRequirements } from "@/shared/lib/model-selection";
import { resolveFpsAndBand } from "@/shared/lib/video-fps";
import type { LogicalModelQuote, ModelQuoteRequest, ModelRequestIntent, PublicCatalogPriceTier, VideoDraftRequest } from "@/shared/types/model-contracts";
import { catalogModelCostFor, type AiConfig, type ModelCapability } from "@/shared/lib/model-config-pure";

export type ModelPriceTier = PublicCatalogPriceTier;

export type LocalCreditCostInput = {
    config: AiConfig;
    model: string;
    channelId?: string;
    capability?: "image" | "video" | "text" | "audio";
    count?: string | number;
    videoSeconds?: string | number;
    size?: string;
    quality?: string;
    imageResolution?: string;
    vquality?: string;
    operation?: string;
    videoGenerateAudio?: string;
    requirements?: ModelRequirements;
};

const CREDIT_SCALE = 1_000_000;
const WEEKDAY_LABELS = ["", "一", "二", "三", "四", "五", "六", "日"];

export function requestCreditCost(input: LocalCreditCostInput): number | null {
    const capability = input.capability || catalogModelCostFor(input.config, input.model, input.channelId)?.capability;
    if (capability === "video" || capability === "audio" || capability === "token") return null;
    const cost = catalogModelCostFor(input.config, input.model, input.channelId);
    if (!cost) return null;
    const tiers = priceTiersForCurrentSelection(input.config, input.model, input.channelId, capability as ModelCapability | undefined, input.requirements);
    if (!tiers.length) return null;
    const first = tiers[0];
    if (!first || first.billingMode === "token" || first.billingMode === "image_usage" || first.billingMode === "per_second") return null;
    if (tiers.some((tier) => tier.billingMode !== first.billingMode || tier.unitPriceMicrocredits !== first.unitPriceMicrocredits)) return null;
    const quantity = Math.max(1, Math.floor(Math.abs(Number(input.count)) || 1));
    return (Number(first.unitPriceMicrocredits) * quantity) / CREDIT_SCALE;
}

function priceTiersForCurrentSelection(config: AiConfig, model: string, channelId?: string, capability?: ModelCapability, requirements?: ModelRequirements) {
    const tiers = catalogPriceTiersForModel(config, model, channelId) as ModelPriceTier[];
    const requested = priceSelectorForRequest(capability, { ...config, model }, requirements);
    const declaredParameters = Boolean(mergedImageCapabilityConfig(config, model)?.parameters?.length);
    let bestScore = -1;
    let matched: ModelPriceTier[] = [];
    for (const tier of tiers) {
        const selector = priceSelectorForTier(tier, declaredParameters);
        const rules = Object.entries(selector).filter(([, value]) => value && value !== "*");
        if (rules.some(([key, value]) => !selectorValueMatches(key, requested[key], value))) continue;
        const score = rules.length;
        if (score > bestScore) {
            bestScore = score;
            matched = [tier];
        } else if (score === bestScore) {
            matched.push(tier);
        }
    }
    return matched;
}

export function priceTierSummaryLabel(tiers: ModelPriceTier[], capability?: ModelCapability, compactTokenUnit = false) {
    const imageUsageTiers = tiers.filter((tier) => tier.billingMode === "image_usage");
    if (imageUsageTiers.length) {
        const outputPrices = imageUsageTiers
            .flatMap((tier) => tier.imagePricing?.outputTiers || [])
            .map((item) => item.unitPriceMicrocredits / 1_000_000)
            .filter((value) => Number.isFinite(value) && value > 0);
        if (outputPrices.length) {
            return `${formatPriceRange(outputPrices, "积分/张")} · 按像素`;
        }
        return "按图片用量计费";
    }
    const unitPrices = (billingMode: string) =>
        tiers
            .filter((tier) => tier.billingMode === billingMode)
            .map((tier) => tier.unitPriceMicrocredits / 1_000_000)
            .filter((value) => Number.isFinite(value) && value >= 0);
    const fixedRequestValues = unitPrices("fixed_request");
    const perSecondValues = unitPrices("per_second");
    const tokenTiers = tiers.filter((tier) => tier.billingMode === "token");
    const tokenValues = tokenTiers
        .flatMap((tier) => [tier.outputTokenPriceMicrocredits || 0, ...(tier.tokenPriceRules || []).map((rule) => rule.outputTokenPriceMicrocredits || 0)])
        .map((value) => value / 1_000_000)
        .filter((value) => Number.isFinite(value) && value >= 0);
    const timeBased = tokenTiers.some((tier) => tier.tokenPriceRules?.length);
    return (
        [
            fixedRequestValues.length ? formatPriceRange(fixedRequestValues, "积分") : "",
            perSecondValues.length ? formatPriceRange(perSecondValues, "积分/秒") : "",
            tokenValues.length ? `${capability === "video" ? "" : "输出 "}${formatPriceRange(tokenValues, compactTokenUnit ? "/M Token" : capability === "video" ? "积分/百万视频 Token" : "积分/百万 Token")}${timeBased ? " · 分时" : ""}` : "",
        ]
            .filter(Boolean)
            .join(" · ") || "未配置"
    );
}

export function tokenPriceRuleDescription(rule: NonNullable<ModelPriceTier["tokenPriceRules"]>[number]) {
    const days = [...(rule.weekdays || [])].sort((a, b) => a - b);
    const contiguous = days.length > 2 && days.every((day, index) => index === 0 || day === days[index - 1] + 1);
    const dayLabel = days.length === 7 ? "每天" : contiguous ? `周${WEEKDAY_LABELS[days[0]]}至周${WEEKDAY_LABELS[days[days.length - 1]]}` : days.map((day) => `周${WEEKDAY_LABELS[day]}`).join("、");
    const format = (value: number) => value.toLocaleString("zh-CN");
    const context = (rule.maxInputTokens || 0) > 0 ? `输入 ${format(rule.minInputTokens || 0)}–${format(rule.maxInputTokens || 0)} Token` : (rule.minInputTokens || 0) > 0 ? `输入 ≥ ${format(rule.minInputTokens || 0)} Token` : "";
    const price = (value: number) => ((value || 0) / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
    return `${[`${dayLabel} ${rule.start || ""}–${rule.end || ""}`, context].filter(Boolean).join(" · ")}：输入 ${price(rule.inputTokenPriceMicrocredits || 0)} / 输出 ${price(rule.outputTokenPriceMicrocredits || 0)} / 缓存读取 ${price(rule.cachedTokenPriceMicrocredits || 0)} 积分/百万 Token`;
}

function formatPriceRange(values: number[], suffix: string) {
    const unique = Array.from(new Set(values)).sort((left, right) => left - right);
    const format = (value: number) => value.toLocaleString("zh-CN", { maximumFractionDigits: 6 });
    return unique.length === 1 ? `${format(unique[0])} ${suffix}` : `${format(unique[0])}-${format(unique[unique.length - 1])} ${suffix}`;
}

export function modelQuoteDescription(quote: LogicalModelQuote) {
    const amount = (quote.amountMicrocredits / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
    if (quote.billingMode === "image_usage") {
        return `最多冻结 ${amount} 积分；输入 ${quote.imageUsage?.inputImages ?? 0} 张，最多输出 ${quote.imageUsage?.maxOutputImages ?? quote.quantity} 张；完成后按实际用量结算`;
    }
    const descriptions = [`${quote.estimated ? "预计" : "本次"}消耗 ${amount} 积分`];
    const breakdown = referenceVideoQuoteBreakdown(quote.referenceVideo);
    if (breakdown) descriptions.push(breakdown);
    const estimate = quote.videoTokenEstimate;
    if (estimate) {
        descriptions.push(`公式预估 ${estimate.formulaTokens.toLocaleString("zh-CN")} 视频 Token，平台额外预留至 ${estimate.reservedTokens.toLocaleString("zh-CN")} Token`);
        if (estimate.referenceDurationEstimated && !breakdown) descriptions.push("未知的参考视频时长按 15 秒估算");
    }
    if (quote.billingMode === "token") descriptions.push("预估金额并非费用上限，最终以成功任务返回的实际用量结算");
    return descriptions.join("；");
}

function referenceVideoQuoteBreakdown(reference: LogicalModelQuote["referenceVideo"]) {
    if (!reference || reference.count <= 0) return "";
    const seconds = reference.billedSeconds > 0 ? reference.billedSeconds : reference.referenceSeconds;
    const referenceText = seconds > 0 ? `参考视频 ${seconds.toLocaleString("zh-CN", { maximumFractionDigits: 1 })} 秒` : `参考视频 ${reference.count} 个`;
    const status = reference.billed ? (reference.estimated ? "参考视频另计费，时长未知按 15 秒预估" : "参考视频另计费") : "参考视频不计费";
    return `生成 ${reference.generatedSeconds} 秒 + ${referenceText}（${status}）`;
}

/**
 * 系统渠道图文 fixed_request 在本地按价档展示，不打服务端报价；视频 / Token / image_usage / per_second 才需要服务端。
 */
export function modelQuoteRequest(
    config: AiConfig,
    value: string,
    capability?: ModelCapability,
    requirements?: ModelRequirements,
    videoDraft?: VideoDraftRequest,
): ModelQuoteRequest | undefined {
    if (!capability || !value) return undefined;
    const channelId =
        capability === "video"
            ? config.videoChannelId
            : capability === "image"
              ? config.imageChannelId
              : capability === "audio"
                ? config.audioChannelId || config.activeChannelId
                : config.textChannelId || config.activeChannelId;
    const cost = catalogModelCostFor(config, value, channelId);
    if (cost?.logicalModelId) {
        return systemModelQuoteRequest(config, value, capability, requirements, videoDraft);
    }
    if (
        cost &&
        channelId &&
        capability !== "video" &&
        cost.billingMode !== "token" &&
        cost.billingMode !== "image_usage" &&
        cost.billingMode !== "per_second" &&
        !cost.logicalPriceTiers?.some(
            (tier) => tier.billingMode === "image_usage" || tier.billingMode === "token" || tier.billingMode === "per_second",
        )
    ) {
        return undefined;
    }
    return systemModelQuoteRequest(config, value, capability, requirements, videoDraft);
}

function resolveEffectiveVideoDraft(
    config: AiConfig,
    model: string,
    channelId: string | undefined,
    capability: ModelCapability,
    explicit?: VideoDraftRequest,
): VideoDraftRequest | undefined {
    if (capability !== "video") return undefined;
    if (explicit !== undefined) {
        const taskId = explicit.taskId?.trim();
        if (taskId) return { taskId };
        if (explicit.create === true) return { create: true };
        return undefined;
    }
    return config.videoMode === "draft" && videoDraftCapabilityFor(config, model, channelId).supported ? { create: true } : undefined;
}

function hasBlockingMediaSettingIssues(
    config: AiConfig,
    capability: ModelCapability,
    value: string,
    channelId: string | undefined,
    videoDraft: VideoDraftRequest | undefined,
) {
    const issues = mediaSettingIssues(config, capability, value);
    if (!issues.length) return false;
    if (capability === "video" && videoDraft?.create === true && videoDraftCapabilityFor(config, value, channelId).supported) {
        return issues.some((item) => item.field !== "vquality");
    }
    return true;
}

function systemModelQuoteRequest(
    config: AiConfig,
    value: string,
    capability?: ModelCapability,
    requirements?: ModelRequirements,
    videoDraft?: VideoDraftRequest,
): ModelQuoteRequest | undefined {
    if (!capability || !value) return undefined;
    const channelId = capability === "video" ? config.videoChannelId : capability === "image" ? config.imageChannelId : capability === "audio" ? config.audioChannelId || config.activeChannelId : config.textChannelId || config.activeChannelId;
    const effectiveVideoDraft = resolveEffectiveVideoDraft(config, value, channelId, capability, videoDraft);
    config = requestPricingConfig(config, value, capability, requirements);
    if (hasBlockingMediaSettingIssues(config, capability, value, channelId, effectiveVideoDraft)) return undefined;
    const cost = catalogModelCostFor(config, value, channelId);
    if (!cost) return undefined;
    const input = requirements?.input;
    const baseOptions = modelRequestOptions(config, capability);
    const billingExtraOptions = quoteBillingExtraOptions(cost, config, capability, requirements);
    const intentOptions: Record<string, unknown> = {
        ...baseOptions,
        ...billingExtraOptions,
        ...(capability === "image" ? { count: 1 } : {}),
    };
    if (capability === "video") {
        const fpsFields = resolveFpsAndBand(requirements?.options?.fps ?? intentOptions.fpsBand);
        if (fpsFields.fps !== undefined) intentOptions.fps = fpsFields.fps;
        if (fpsFields.fpsBand) intentOptions.fpsBand = fpsFields.fpsBand;
        else delete intentOptions.fpsBand;
        if (effectiveVideoDraft?.create === true) {
            const draftCap = videoDraftCapabilityFor(config, value, channelId);
            if (draftCap.previewResolution) intentOptions.vquality = draftCap.previewResolution;
            else delete intentOptions.vquality;
        }
    }
    const intent: ModelRequestIntent = {
        capability,
        operation: capability === "image" ? imagePriceOperation(requirements) : capability === "video" && input ? resolveVideoOperation(input, requirements?.videoOperation) : requirements?.videoOperation,
        inputs: {
            image: (input?.imageCount || 0) + (input?.characterCount || 0),
            video: input?.videoCount || 0,
            audio: input?.audioCount || 0,
        },
        options: intentOptions,
        ...(effectiveVideoDraft ? { videoDraft: effectiveVideoDraft } : {}),
    };
    const durations = referenceVideoQuoteDurations(input);
    if (capability === "video" && durations) intent.referenceVideoDurationsMs = durations;
    if (cost.logicalModelId) {
        return { logicalModelId: cost.logicalModelId, intent };
    }
    if (!channelId) return undefined;
    return { channelId, modelKey: value, intent };
}

/** 补齐 token / per_second 计费模式报价所需的时长或 Token 预估参数。 */
function quoteBillingExtraOptions(
    cost: NonNullable<ReturnType<typeof catalogModelCostFor>>,
    config: AiConfig,
    capability: ModelCapability,
    requirements?: ModelRequirements,
): Record<string, unknown> {
    const extra: Record<string, unknown> = {};
    const hasPerSecond = cost.billingMode === "per_second" || cost.logicalPriceTiers?.some((tier) => tier.billingMode === "per_second");
    const hasToken = cost.billingMode === "token" || cost.logicalPriceTiers?.some((tier) => tier.billingMode === "token");
    const reqOpts = requirements?.options || {};
    if (hasPerSecond) {
        const secondsRaw = requirements?.videoSeconds ?? reqOpts.videoSeconds ?? reqOpts.seconds ?? (capability === "video" ? config.videoSeconds : undefined);
        const seconds = Number(secondsRaw);
        if (Number.isFinite(seconds) && seconds > 0) extra.videoSeconds = seconds;
    }
    if (hasToken) {
        const estimatedInput = Number(reqOpts.estimatedInputTokens);
        if (Number.isFinite(estimatedInput) && estimatedInput > 0) {
            extra.estimatedInputTokens = Math.floor(estimatedInput);
        }
    }
    return extra;
}

function requestPricingConfig(config: AiConfig, value: string, capability: ModelCapability, requirements?: ModelRequirements) {
    const requestedOptions = Object.fromEntries(
        Object.entries(requirements?.options || {})
            .filter(([key, item]) => ["size", "quality", "imageResolution", "count", "videoSeconds", "vquality", "videoGenerateAudio", "videoWatermark", "transparentBackground", "fpsBand"].includes(key) && item !== undefined)
            .map(([key, item]) => [key, String(item)]),
    );
    return resolvedMediaConfig({ ...config, model: value, ...requestedOptions, ...(requirements?.imageSize ? { size: requirements.imageSize } : {}), ...(requirements?.videoSeconds ? { videoSeconds: requirements.videoSeconds } : {}) }, capability, value);
}

function referenceVideoQuoteDurations(input: ModelRequirements["input"]) {
    const durations = input?.videoDurationsMs;
    if (!input?.videoCount || durations?.length !== input.videoCount) return undefined;
    return durations.every((value) => Number.isSafeInteger(value) && value > 0 && value <= 3_600_000) ? durations : undefined;
}

function imagePriceOperation(requirements?: ModelRequirements) {
    const input = requirements?.input;
    return (input?.imageCount || 0) + (input?.characterCount || 0) > 0 ? "image_to_image" : "text_to_image";
}

function priceSelectorForRequest(capability: ModelCapability | undefined, config: AiConfig, requirements?: ModelRequirements) {
    const requested: Record<string, string> = {};
    if (capability) config = requestPricingConfig(config, config.model || (capability === "image" ? config.imageModel : config.videoModel), capability, requirements);
    if (capability === "video") {
        const input = requirements?.input;
        if (input) {
            const imageCount = (input.imageCount || 0) + (input.characterCount || 0);
            requested.operation = resolveVideoOperation(input, requirements?.videoOperation);
            if (imageCount > 0) requested.imageCount = String(imageCount);
        } else if (requirements?.videoOperation) requested.operation = requirements.videoOperation;
        const options = modelRequestOptions(config, "video");
        const draftCapability = videoDraftCapabilityFor(config, config.model || config.videoModel, config.videoChannelId);
        const effectiveVQuality =
            config.videoMode === "draft" && draftCapability.supported
                ? draftCapability.previewResolution
                : String(options.vquality ?? "");
        const resolution = String(effectiveVQuality ?? "").trim().toLowerCase();
        if (resolution && resolution !== "auto" && resolution !== "any") requested.vquality = resolution;
        const seconds = Math.max(0, Math.floor(Number(options.videoSeconds) || 0));
        if (seconds > 0) requested.videoSeconds = String(seconds);
        if (options.videoGenerateAudio === true || options.videoGenerateAudio === "true") requested.videoGenerateAudio = "true";
        if (options.videoGenerateAudio === false || options.videoGenerateAudio === "false") requested.videoGenerateAudio = "false";
        const fpsBand = resolveFpsAndBand(requirements?.options?.fps ?? options.fpsBand).fpsBand;
        if (fpsBand) requested.fpsBand = fpsBand;
    }
    if (capability === "image") {
        requested.operation = imagePriceOperation(requirements);
        const options = modelRequestOptions(config, "image");
        const profile = mergedImageCapabilityConfig(config, config.model || config.imageModel);
        if (profile?.parameters?.length) {
            for (const field of profile.parameters) {
                if (field.enabled !== false && field.pricing && options[field.name] !== undefined) requested[field.name] = String(options[field.name]);
            }
            return requested;
        }
        Object.assign(requested, imagePriceSelector(String(options.quality ?? ""), String(options.size ?? ""), profile, String(options.imageResolution ?? "")));
    }
    return requested;
}

function priceSelectorForTier(tier: ModelPriceTier, declaredParameters = false) {
    return normalizeImagePriceSelector({ ...(tier.selector || {}) }, declaredParameters);
}

function selectorValueMatches(key: string, want: string | undefined, need: string) {
    if (want === undefined || want === "") return false;
    if ((key === "quality" || key === "resolution" || key === "imageResolution") && want.toLowerCase() === "1.5k" && (need === "2k" || need === "1k")) return true;
    if (key === "vquality") return want.trim().toLowerCase().replace(/p$/i, "") === need.trim().toLowerCase().replace(/p$/i, "");
    return want === need;
}
