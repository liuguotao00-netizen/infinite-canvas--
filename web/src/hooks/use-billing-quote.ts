"use client";

import { useEffect, useMemo, useState } from "react";

import { mediaSettingIssues } from "@/lib/media-settings";
import { modelQuoteRequest, requestCreditCost, type LocalCreditCostInput } from "@/lib/model-pricing";
import type { ModelRequirements } from "@/lib/model-selection";
import { modelRequestOptions } from "@/lib/model-selection";
import { ADMIN_CREDIT_SCALE } from "@/services/api/admin";
import { quoteModel } from "@/services/api/logical-models";
import type { AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

export type UseBillingQuoteInput = {
    channelMode: string;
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
    referenceVideoCount?: number;
    referenceVideoSeconds?: number;
    context?: Record<string, string>;
};

export type BillingQuoteState = {
    credits: number;
    amountMicrocredits: number;
    loading: boolean;
    error: string;
};

/** 0 是有效报价（免费档）；拿不到报价返回 undefined。 */
export function isValidQuotedMicrocredits(value: number | undefined | null): value is number {
    return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

function quoteConfig(input: UseBillingQuoteInput): AiConfig | undefined {
    if (!input.config) return undefined;
    return {
        ...input.config,
        model: input.model || input.config.model,
        size: input.size || input.config.size,
        quality: input.quality || input.config.quality,
        imageResolution: input.imageResolution || input.config.imageResolution,
        count: input.count === undefined ? input.config.count : String(input.count),
        vquality: input.vquality || input.config.vquality,
        videoSeconds: input.videoSeconds === undefined ? input.config.videoSeconds : String(input.videoSeconds),
        videoGenerateAudio: input.videoGenerateAudio || input.config.videoGenerateAudio,
    };
}

function quoteRequirements(input: UseBillingQuoteInput): ModelRequirements | undefined {
    if (!input.capability || !input.config) return undefined;
    const config = quoteConfig(input);
    if (!config) return undefined;
    const imageRefs = input.operation === "image_to_image" ? 1 : 0;
    return {
        capability: input.capability,
        videoOperation: input.operation,
        input: {
            textCount: 0,
            imageCount: input.capability === "image" ? imageRefs : 0,
            referenceImageCount: imageRefs,
            videoCount: input.referenceVideoCount || 0,
            audioCount: 0,
            characterCount: 0,
        },
        options: {
            ...modelRequestOptions(config, input.capability),
            ...(input.count !== undefined ? { count: String(input.count) } : {}),
            ...(input.videoSeconds !== undefined ? { videoSeconds: String(input.videoSeconds === -1 ? 15 : input.videoSeconds) } : {}),
        },
    };
}

function localCreditInput(input: UseBillingQuoteInput): LocalCreditCostInput | null {
    const config = quoteConfig(input);
    if (!config || input.channelMode !== "remote") return null;
    const quoted = modelRequestOptions(config, input.capability || "image");
    return {
        channelMode: input.channelMode,
        config,
        model: input.model,
        channelId: input.channelId,
        capability: input.capability,
        count: input.count,
        videoSeconds: input.videoSeconds,
        size: input.size || (typeof quoted.size === "string" ? quoted.size : undefined),
        quality: input.quality,
        imageResolution: input.imageResolution,
        vquality: input.vquality,
        operation: input.operation,
        videoGenerateAudio: input.videoGenerateAudio,
        requirements: quoteRequirements(input),
    };
}

/** 提交前与面板同源估价。本地直连不请求服务端，调用方不得因此阻止提交。 */
export async function fetchBillingQuoteMicrocredits(token: string, input: UseBillingQuoteInput): Promise<number | undefined> {
    if (input.channelMode === "local") return undefined;
    const config = quoteConfig(input);
    const requirements = quoteRequirements(input);
    const serverQuote = config && input.capability ? modelQuoteRequest(config, input.model, input.capability, requirements) : undefined;
    if (!serverQuote) {
        const local = localCreditInput(input);
        if (!local) return undefined;
        const credits = requestCreditCost(local);
        if (credits === null) return undefined;
        const amount = Math.round(credits * ADMIN_CREDIT_SCALE);
        return isValidQuotedMicrocredits(amount) ? amount : undefined;
    }
    if (!token || !input.model.trim()) return undefined;
    if (!serverQuote.logicalModelId && !serverQuote.channelId?.trim()) return undefined;
    const quoted = await quoteModel(serverQuote, token);
    const amount = Math.round(Number(quoted.quote.amountMicrocredits));
    return isValidQuotedMicrocredits(amount) ? amount : undefined;
}

/** 与后端 QuoteModelPrice 同源估价；系统图文按价档本地展示，视频等走服务端。 */
export function useBillingQuote(input: UseBillingQuoteInput): BillingQuoteState {
    const token = useUserStore((state) => state.token);
    const [credits, setCredits] = useState(0);
    const [amountMicrocredits, setAmountMicrocredits] = useState(0);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState("");
    const config = quoteConfig(input);
    const requirements = quoteRequirements(input);
    const serverQuote = useMemo(
        () => (config && input.capability && input.channelMode === "remote" ? modelQuoteRequest(config, input.model, input.capability, requirements) : undefined),
        [config, input.capability, input.channelMode, input.model, requirements],
    );
    const localCredits = useMemo(() => {
        if (serverQuote) return null;
        const local = localCreditInput(input);
        return local ? requestCreditCost(local) : null;
    }, [input, serverQuote]);
    const hasSettingIssues = Boolean(input.config && input.capability && (input.capability === "image" || input.capability === "video") && mediaSettingIssues(input.config, input.capability, input.model).length);
    const enabled =
        input.channelMode !== "local" &&
        Boolean(input.model.trim()) &&
        Boolean(input.channelId?.trim()) &&
        Boolean(token) &&
        Boolean(serverQuote) &&
        !hasSettingIssues;
    const quoteRequestKey = JSON.stringify(serverQuote || null);

    useEffect(() => {
        if (localCredits !== null) {
            setCredits(localCredits);
            setAmountMicrocredits(Math.round(localCredits * ADMIN_CREDIT_SCALE));
            setLoading(false);
            setError("");
            return;
        }
        if (!enabled || !token || !serverQuote) {
            setCredits(0);
            setAmountMicrocredits(0);
            setLoading(false);
            setError("");
            return;
        }
        const controller = new AbortController();
        setLoading(true);
        quoteModel(serverQuote, token, controller.signal)
            .then((result) => result.quote)
            .then((quote) => {
                setCredits(Number(quote.credits) || 0);
                setAmountMicrocredits(Math.max(0, Math.round(Number(quote.amountMicrocredits) || 0)));
                setError("");
                setLoading(false);
            })
            .catch((err) => {
                if (controller.signal.aborted) return;
                setCredits(0);
                setAmountMicrocredits(0);
                setError(err instanceof Error ? err.message : "报价失败");
                setLoading(false);
            });
        return () => controller.abort();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [enabled, token, quoteRequestKey, localCredits]);

    return { credits, amountMicrocredits, loading, error };
}