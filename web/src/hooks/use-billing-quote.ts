"use client";

import { useEffect, useMemo, useState } from "react";

import { mediaSettingIssues } from "@/lib/media-settings";
import { modelRequestOptions } from "@/lib/model-selection";
import { requestCreditCost } from "@/lib/local-credit-cost";
import { ADMIN_CREDIT_SCALE } from "@/services/api/admin";
import { intentFromQuoteFields, quoteModel, type ModelRequestIntent } from "@/services/api/logical-models";
import { catalogModelCostFor, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

export type UseBillingQuoteInput = {
    channelMode: string;
    model: string;
    channelId?: string;
    config?: AiConfig;
    capability?: "image" | "video" | "text" | "audio";
    resolution?: string;
    count?: string | number;
    seconds?: string | number;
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

function resolveQuantity(input: UseBillingQuoteInput) {
    const seconds = Number(input.seconds);
    if (input.seconds !== undefined && seconds === -1) return 15;
    return Math.max(1, Math.floor(Math.abs(Number(input.seconds ?? input.count)) || 1));
}

function normalizeQuoteResolution(value?: string | number) {
    const text = value === undefined || value === null ? "" : String(value).trim();
    if (!text) return "";
    const lower = text.toLowerCase();
    if (lower.endsWith("p") && lower.slice(0, -1)) return `${lower.slice(0, -1)}p`;
    return text;
}

/** 与后端 BuildBillingQuoteContext 规范键对齐（硬切，无半截别名）。 */
export function buildQuoteContext(input: UseBillingQuoteInput): Record<string, string> {
    const context: Record<string, string> = { ...(input.context || {}) };
    const put = (key: string, value?: string | number) => {
        const text = value === undefined || value === null ? "" : String(value).trim();
        if (text) context[key] = text;
    };
    const size = input.size || input.config?.size;
    const quality = input.quality || input.config?.quality;
    const imageResolution =
        input.imageResolution ||
        input.config?.imageResolution ||
        (typeof input.config?.imageParameters?.imageResolution === "string" ? input.config.imageParameters.imageResolution : "");
    put("size", size);
    put("quality", quality);
    put("imageResolution", imageResolution);
    const resolution = normalizeQuoteResolution(input.resolution || input.vquality);
    put("resolution", resolution);
    put("vquality", input.vquality || resolution);
    if (input.size) put("ratio", input.size);
    if (input.seconds !== undefined) {
        put("seconds", input.seconds);
        put("videoSeconds", input.seconds);
    }
    put("operation", input.operation);
    put("videoGenerateAudio", input.videoGenerateAudio);
    return context;
}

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
        videoSeconds: input.seconds === undefined ? input.config.videoSeconds : String(input.seconds),
        videoGenerateAudio: input.videoGenerateAudio || input.config.videoGenerateAudio,
    };
}

/** 生图报价与 CreateTask 同走 imageParameterRequest（禁用参数不进 intent，presets 按档换像素）。 */
function quoteIntentFromInput(input: UseBillingQuoteInput): ModelRequestIntent {
    const config = quoteConfig(input);
    if (input.capability === "image" && config) {
        const options = modelRequestOptions(config, "image");
        const count = input.count === undefined ? undefined : String(input.count);
        return {
            capability: "image",
            operation: input.operation,
            options: {
                ...options,
                ...(count ? { n: count, count } : {}),
            },
        };
    }
    return intentFromQuoteFields({
        ...input,
        imageResolution: input.imageResolution || input.config?.imageResolution,
        size: input.size || input.config?.size,
        quality: input.quality || input.config?.quality,
        vquality: input.vquality || input.config?.vquality,
        videoGenerateAudio: input.videoGenerateAudio || input.config?.videoGenerateAudio,
        videoWatermark: input.config?.videoWatermark,
        fpsBand: input.config?.fpsBand,
        imageParameters: input.config?.imageParameters,
    });
}

/** 提交前与面板同源估价。本地直连不请求服务端，调用方不得因此阻止提交。 */
export async function fetchBillingQuoteMicrocredits(token: string, input: UseBillingQuoteInput): Promise<number | undefined> {
    if (input.channelMode === "local") return undefined;
    if (input.config) {
        const quoted = quoteIntentFromInput(input).options || {};
        const local = requestCreditCost({
            channelMode: input.channelMode,
            config: input.config,
            model: input.model,
            channelId: input.channelId,
            capability: input.capability,
            count: input.count,
            seconds: input.seconds,
            size: typeof quoted.size === "string" ? quoted.size : input.size,
            quality: input.quality,
            imageResolution: typeof quoted.imageResolution === "string" ? quoted.imageResolution : input.imageResolution,
            vquality: input.vquality,
            operation: input.operation,
            videoGenerateAudio: input.videoGenerateAudio,
        });
        if (local !== null) {
            const amount = Math.round(local * ADMIN_CREDIT_SCALE);
            return isValidQuotedMicrocredits(amount) ? amount : undefined;
        }
    }
    if (!token || !input.model.trim()) return undefined;
    const logicalModelId = input.config ? catalogModelCostFor(input.config, input.model, input.channelId)?.logicalModelId || "" : "";
    if (!logicalModelId && !input.channelId?.trim()) return undefined;
    const intent = quoteIntentFromInput(input);
    const quoted = await quoteModel(
        logicalModelId
            ? { logicalModelID: logicalModelId, intent }
            : { channelId: input.channelId?.trim() || "", modelKey: input.model.trim(), intent },
        token,
    );
    const amount = Math.round(Number(quoted.quote.amountMicrocredits));
    return isValidQuotedMicrocredits(amount) ? amount : undefined;
}

/** 与后端 QuoteModelPrice 同源估价；简单图文可本地算价，视频等走服务端。 */
export function useBillingQuote(input: UseBillingQuoteInput): BillingQuoteState {
    const token = useUserStore((state) => state.token);
    const [credits, setCredits] = useState(0);
    const [amountMicrocredits, setAmountMicrocredits] = useState(0);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState("");
    const quantity = resolveQuantity(input);
    const context = useMemo(() => buildQuoteContext(input), [
        input.context,
        input.config?.size,
        input.config?.quality,
        input.config?.imageResolution,
        input.config?.imageParameters?.imageResolution,
        input.size,
        input.quality,
        input.imageResolution,
        input.resolution,
        input.vquality,
        input.seconds,
        input.operation,
        input.videoGenerateAudio,
    ]);
    const contextKey = useMemo(() => JSON.stringify(context), [context]);
    const resolution = context.resolution || context.imageResolution || context.size || input.resolution || "";
    const logicalModelId = input.config ? catalogModelCostFor(input.config, input.model, input.channelId)?.logicalModelId || "" : "";
    const localCredits = useMemo(() => {
        if (input.channelMode === "local") return 0;
        if (!input.config) return null;
        const quoted = quoteIntentFromInput(input).options || {};
        return requestCreditCost({
            channelMode: input.channelMode,
            config: input.config,
            model: input.model,
            channelId: input.channelId,
            capability: input.capability,
            count: input.count,
            seconds: input.seconds,
            size: typeof quoted.size === "string" ? quoted.size : input.size,
            quality: input.quality,
            imageResolution: typeof quoted.imageResolution === "string" ? quoted.imageResolution : input.imageResolution,
            vquality: input.vquality,
            operation: input.operation,
            videoGenerateAudio: input.videoGenerateAudio,
        });
    }, [
        input.channelMode,
        input.config,
        input.model,
        input.channelId,
        input.capability,
        input.count,
        input.seconds,
        input.size,
        input.quality,
        input.imageResolution,
        input.vquality,
        input.operation,
        input.videoGenerateAudio,
    ]);
    const hasSettingIssues = Boolean(input.config && input.capability && (input.capability === "image" || input.capability === "video") && mediaSettingIssues(input.config, input.capability, input.model).length);
    // 系统渠道走服务端报价。本地直连 localCredits 为 0，不发报价请求，也不拦截提交。
    const enabled = input.channelMode !== "local" && Boolean(input.model.trim()) && Boolean(logicalModelId || input.channelId?.trim()) && Boolean(token) && localCredits === null && !hasSettingIssues;

    useEffect(() => {
        if (localCredits !== null) {
            setCredits(localCredits);
            setAmountMicrocredits(Math.round(localCredits * ADMIN_CREDIT_SCALE));
            setLoading(false);
            setError("");
            return;
        }
        if (!enabled || !token) {
            setCredits(0);
            setAmountMicrocredits(0);
            setLoading(false);
            setError("");
            return;
        }
        let cancelled = false;
        setLoading(true);
        const timer = window.setTimeout(() => {
            const intent = quoteIntentFromInput(input);
            const request = quoteModel(
                logicalModelId
                    ? { logicalModelID: logicalModelId, intent }
                    : { channelId: input.channelId?.trim() || "", modelKey: input.model.trim(), intent },
                token,
            ).then((result) => result.quote);
            request
                .then((quote) => {
                    if (cancelled) return;
                    setCredits(Number(quote.credits) || 0);
                    setAmountMicrocredits(Math.max(0, Math.round(Number(quote.amountMicrocredits) || 0)));
                    setError("");
                    setLoading(false);
                })
                .catch((err) => {
                    if (cancelled) return;
                    setCredits(0);
                    setAmountMicrocredits(0);
                    setError(err instanceof Error ? err.message : "报价失败");
                    setLoading(false);
                });
        }, 180);
        return () => {
            cancelled = true;
            window.clearTimeout(timer);
        };
    }, [
        enabled,
        token,
        logicalModelId,
        input.model,
        input.capability,
        input.channelId,
        resolution,
        quantity,
        contextKey,
        localCredits,
        input.referenceVideoCount,
        input.referenceVideoSeconds,
    ]);

    return { credits, amountMicrocredits, loading, error };
}
