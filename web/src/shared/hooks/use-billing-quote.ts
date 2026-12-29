import { useEffect, useMemo, useState } from "react";

import { videoDraftCapabilityFor } from "@/shared/lib/catalog-capability";
import { mediaSettingIssues, resolvedMediaConfig } from "@/shared/lib/media-settings";
import { modelQuoteRequest, requestCreditCost, type LocalCreditCostInput } from "@/shared/lib/model-pricing";
import type { ModelRequirements } from "@/shared/lib/model-selection";
import { modelRequestOptions } from "@/shared/lib/model-selection";
import { ADMIN_CREDIT_SCALE } from "@/shared/constant/credits";
import { type LogicalModelQuote } from "@/shared/api/logical-models";
import { quoteModel } from "@/shared/api/logical-models";
import { catalogModelCostFor, type AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { VideoDraftRequest } from "@/shared/types/model-contracts";

type BillingQuoteTone = "quote" | "local" | "usage" | "loading" | "unavailable";

type UseBillingQuoteInput = {
    model: string;
    channelId?: string;
    config?: AiConfig;
    capability?: "image" | "video" | "text" | "audio";
    count?: string | number;
    videoSeconds?: string | number;
    size?: string;
    quality?: string;
    imageResolution?: string;
    vquality?: string;
    operation?: string;
    videoGenerateAudio?: string;
    /** 视频样片创建或升成片报价意图；未显式传入且 videoMode === "draft" 时自动推导 { create: true }。 */
    videoDraft?: VideoDraftRequest;
    imageCount?: number;
    videoCount?: number;
    audioCount?: number;
    referenceVideoCount?: number;
    referenceVideoSeconds?: number;
    /** 有效参考视频的真实时长（毫秒）；全部已知时按实际时长报价，否则维持按未知估算。 */
    referenceVideoDurationsMs?: number[];
    context?: Record<string, string>;
};

type BillingQuoteState = {
    credits: number | null;
    amountMicrocredits: number | null;
    estimated: boolean;
    tone: BillingQuoteTone;
    loading: boolean;
    error: string;
};

const emptyQuote: BillingQuoteState = { credits: null, amountMicrocredits: null, estimated: false, tone: "unavailable", loading: false, error: "" };

/** 0 是有效报价（免费档）；拿不到报价返回 undefined。 */


/**
 * 主按钮/底栏用的极简积分数字：
 * 仅当存在有效正数报价时返回纯数字（绝不带「预估 / 预计 / 报价暂不可用」等文案噪音）；
 * 免费（0）、未配置模型、关闭计费或报价加载/不可用时一律返回空串，由调用方直接隐藏徽标。
 */
export function billingQuoteCompactAmount(state: Pick<BillingQuoteState, "credits">): string {
    if (state.credits === null || !Number.isFinite(state.credits) || state.credits <= 0) return "";
    return state.credits.toLocaleString("zh-CN", { maximumFractionDigits: 6 });
}

export function billingQuoteLabel(state: Pick<BillingQuoteState, "credits" | "estimated" | "tone">) {
    if (state.credits !== null) {
        const amount = state.credits.toLocaleString("zh-CN", { maximumFractionDigits: 6 });
        return `${state.estimated || state.tone !== "quote" ? "预估" : "预计"} ${amount}`;
    }
    if (state.tone === "loading") return "正在计算";
    if (state.tone === "usage") return "按实际用量结算";
    return "报价暂不可用";
}

function capabilityQuoteConfig(input: UseBillingQuoteInput): AiConfig | undefined {
    if (!input.config || !input.capability) return undefined;
    const model = input.model.trim();
    if (!model) return undefined;
    const channelId = input.channelId?.trim() || "";
    let next: AiConfig = { ...input.config, model };
    if (input.capability === "image") next = { ...next, imageModel: model, ...(channelId ? { imageChannelId: channelId } : {}) };
    if (input.capability === "video") next = { ...next, videoModel: model, ...(channelId ? { videoChannelId: channelId } : {}) };
    if (input.capability === "audio") next = { ...next, audioModel: model, ...(channelId ? { audioChannelId: channelId } : {}) };
    if (input.capability === "text") next = { ...next, textModel: model, ...(channelId ? { textChannelId: channelId } : {}) };
    if (input.size) next.size = input.size;
    if (input.quality) next.quality = input.quality;
    if (input.imageResolution) next.imageResolution = input.imageResolution;
    if (input.vquality) next.vquality = input.vquality;
    if (input.videoSeconds !== undefined) next.videoSeconds = String(input.videoSeconds);
    if (input.videoGenerateAudio) next.videoGenerateAudio = input.videoGenerateAudio;
    if (input.count !== undefined) next.count = String(input.count);
    if (input.capability === "image" || input.capability === "video") return resolvedMediaConfig(next, input.capability, model);
    return next;
}

function quoteRequirements(input: UseBillingQuoteInput, config: AiConfig): ModelRequirements {
    const imageCount = input.imageCount ?? (input.capability === "image" && input.operation === "image_to_image" ? 1 : 0);
    const videoCount = input.videoCount || input.referenceVideoCount || 0;
    const videoDurationsMs = input.referenceVideoDurationsMs?.length === videoCount && videoCount > 0 ? input.referenceVideoDurationsMs : undefined;
    return {
        capability: input.capability || "image",
        videoOperation: input.operation,
        input: {
            textCount: 0,
            imageCount,
            referenceImageCount: imageCount,
            videoCount,
            audioCount: input.audioCount || 0,
            characterCount: 0,
            ...(videoDurationsMs ? { videoDurationsMs } : {}),
        },
        options: {
            ...modelRequestOptions(config, input.capability || "image"),
            ...(input.count !== undefined ? { count: String(input.count) } : {}),
            ...(input.videoSeconds !== undefined ? { videoSeconds: String(input.videoSeconds === -1 ? 15 : input.videoSeconds) } : {}),
        },
    };
}

function imageQuantity(input: UseBillingQuoteInput) {
    if (input.capability !== "image") return 1;
    return Math.max(1, Math.floor(Math.abs(Number(input.count)) || 1));
}

function usagePriced(config: AiConfig, input: UseBillingQuoteInput) {
    const cost = catalogModelCostFor(config, input.model, input.channelId);
    if (input.capability === "video" || input.capability === "audio") return true;
    if (cost?.billingMode === "token" || cost?.billingMode === "image_usage" || cost?.billingMode === "per_second") return true;
    return Boolean(cost?.logicalPriceTiers?.some((tier) => tier.billingMode === "token" || tier.billingMode === "image_usage" || tier.billingMode === "per_second"));
}

function localCreditInput(config: AiConfig, input: UseBillingQuoteInput, requirements: ModelRequirements): LocalCreditCostInput {
    return {
        config,
        model: input.model,
        channelId: input.channelId,
        capability: input.capability,
        count: imageQuantity(input),
        videoSeconds: input.videoSeconds,
        requirements,
    };
}

function fromLocal(credits: number): BillingQuoteState {
    return { credits, amountMicrocredits: Math.round(credits * ADMIN_CREDIT_SCALE), estimated: false, tone: "local", loading: false, error: "" };
}

function fromServer(quote: LogicalModelQuote, quantity: number): BillingQuoteState {
    const credits = (Number(quote.credits) || Number(quote.amountMicrocredits) / ADMIN_CREDIT_SCALE || 0) * quantity;
    return {
        credits,
        amountMicrocredits: Math.max(0, Math.round(Number(quote.amountMicrocredits) || 0)) * quantity,
        estimated: Boolean(quote.estimated),
        tone: "quote",
        loading: false,
        error: "",
    };
}

/** 与后端 QuoteModelPrice 同源估价。系统图文固定价走本地价档；视频、逻辑模型和按用量走服务端。失败保持 null。 */
export function useBillingQuote(input: UseBillingQuoteInput): BillingQuoteState {
    const token = useUserStore((state) => state.user?.id ?? "");
    const creditsEnabled = useConfigStore((state) => state.publicSettings?.features?.creditsEnabled !== false);
    const config = useMemo(() => (creditsEnabled ? capabilityQuoteConfig(input) : undefined), [creditsEnabled, input]);
    const requirements = useMemo(() => (config && input.capability ? quoteRequirements(input, config) : undefined), [config, input]);
    const explicitDraftDefined = input.videoDraft !== undefined;
    const explicitDraftCreate = input.videoDraft?.create;
    const explicitDraftTaskId = input.videoDraft?.taskId?.trim() || "";
    const videoDraftSupported = useMemo(
        () => Boolean(input.capability === "video" && config && videoDraftCapabilityFor(config, input.model, input.channelId).supported),
        [config, input.capability, input.channelId, input.model],
    );
    const effectiveVideoDraft = useMemo<VideoDraftRequest | undefined>(() => {
        if (input.capability !== "video") return undefined;
        if (explicitDraftDefined) {
            if (explicitDraftTaskId) return { taskId: explicitDraftTaskId };
            if (explicitDraftCreate === true) return { create: true };
            return { create: false };
        }
        return input.config?.videoMode === "draft" && videoDraftSupported ? { create: true } : undefined;
    }, [explicitDraftCreate, explicitDraftDefined, explicitDraftTaskId, input.capability, input.config?.videoMode, videoDraftSupported]);
    const hasSettingIssues = useMemo(() => {
        if (!config || (input.capability !== "image" && input.capability !== "video")) return false;
        const issues = mediaSettingIssues(config, input.capability, input.model);
        if (!issues.length) return false;
        if (input.capability === "video" && effectiveVideoDraft?.create === true && videoDraftSupported) {
            return issues.some((item) => item.field !== "vquality");
        }
        return true;
    }, [config, effectiveVideoDraft, input.capability, input.model, videoDraftSupported]);
    const serverQuote = useMemo(
        () => (config && input.capability && !hasSettingIssues ? modelQuoteRequest(config, input.model, input.capability, requirements, effectiveVideoDraft) : undefined),
        [config, effectiveVideoDraft, hasSettingIssues, input.capability, input.model, requirements],
    );
    const localCredits = useMemo(() => {
        if (!config || !requirements || hasSettingIssues) return null;
        return requestCreditCost(localCreditInput(config, input, requirements));
    }, [config, hasSettingIssues, input, requirements]);
    const quoteRequestKey = JSON.stringify(serverQuote || null);
    const quantity = imageQuantity(input);
    const [serverState, setServerState] = useState<{ key: string; state: BillingQuoteState } | null>(null);
    const currentServer = serverState?.key === quoteRequestKey ? serverState.state : null;

    useEffect(() => {
        if (!creditsEnabled || !serverQuote || !token) {
            setServerState(null);
            return;
        }
        const controller = new AbortController();
        const key = quoteRequestKey;
        setServerState({ key, state: { credits: null, amountMicrocredits: null, estimated: false, tone: "loading", loading: true, error: "" } });
        quoteModel(serverQuote, controller.signal)
            .then((result) => {
                if (!controller.signal.aborted) setServerState({ key, state: fromServer(result.quote, quantity) });
            })
            .catch((err) => {
                if (controller.signal.aborted) return;
                setServerState({ key, state: { credits: null, amountMicrocredits: null, estimated: false, tone: "unavailable", loading: false, error: err instanceof Error ? err.message : "报价失败" } });
            });
        return () => controller.abort();
        // quoteRequestKey 是规范化后的报价请求，避免对象引用变化重复报价。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [creditsEnabled, quantity, quoteRequestKey, token]);

    if (!creditsEnabled || !config || hasSettingIssues) return emptyQuote;
    if (serverQuote) {
        if (currentServer?.tone === "quote") return currentServer;
        if (localCredits !== null) return fromLocal(localCredits);
        if (currentServer?.tone === "loading") return currentServer;
        if (currentServer?.error) return usagePriced(config, input) ? { ...emptyQuote, tone: "usage", error: currentServer.error } : currentServer;
        if (!token) return localCredits !== null ? fromLocal(localCredits) : emptyQuote;
        return currentServer || { ...emptyQuote, tone: "loading", loading: true };
    }
    if (localCredits !== null) return fromLocal(localCredits);
    if (usagePriced(config, input)) return { ...emptyQuote, tone: "usage" };
    return emptyQuote;
}
