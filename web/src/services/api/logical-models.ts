import { apiPost } from "@/services/api/request";
import { AUTH_TOKEN_KEY } from "@/services/api/auth";
import { useUserStore } from "@/stores/use-user-store";

export type ModelRequestIntent = {
    capability: "text" | "image" | "video" | "audio" | string;
    operation?: string;
    inputs?: Record<string, number>;
    options?: Record<string, unknown>;
    /** 仅报价：按顺序给出参考视频时长（毫秒），长度须等于 inputs.video。 */
    referenceVideoDurationsMs?: number[];
};

export type LogicalModelQuote = {
    imageUsage?: { inputImages: number; maxOutputImages: number };
    billingMode: string;
    quantity: number;
    amountMicrocredits: number;
    credits?: number;
    estimated: boolean;
    videoTokenEstimate?: {
        formulaTokens: number;
        reservedTokens: number;
        outputSeconds: number;
        referenceSeconds?: number;
        referenceDurationEstimated?: boolean;
    };
    referenceVideo?: {
        count: number;
        billed: boolean;
        generatedSeconds: number;
        referenceSeconds: number;
        billedSeconds: number;
        estimated: boolean;
    };
};

export type ModelQuoteRequest = {
    channelId: string;
    modelKey: string;
    intent: ModelRequestIntent;
};

export type QuoteFieldInput = {
    capability?: ModelRequestIntent["capability"];
    operation?: string;
    size?: string | number;
    quality?: string | number;
    imageResolution?: string | number;
    resolution?: string | number;
    vquality?: string | number;
    seconds?: string | number;
    count?: string | number;
    videoGenerateAudio?: string;
    videoWatermark?: string;
    fps?: string | number;
    fpsBand?: string;
    imageParameters?: Record<string, unknown> | string;
    referenceVideoCount?: number;
    referenceVideoSeconds?: number;
    referenceVideoDurationsMs?: number[];
};

function resolveToken(token?: string) {
    return token || useUserStore.getState().token || (typeof localStorage !== "undefined" ? localStorage.getItem(AUTH_TOKEN_KEY) : "") || "";
}

/** 系统渠道目录报价（与影策同：可选 AbortSignal，换参时取消在途请求）。 */
export async function quoteModel(request: ModelQuoteRequest, token?: string, signal?: AbortSignal) {
    if (!request.channelId || !request.modelKey) return Promise.reject(new Error("请选择需要报价的系统模型"));
    return apiPost<{ quote: LogicalModelQuote }>(
        "/api/v1/model-catalog/quote",
        { channelId: request.channelId, modelKey: request.modelKey, intent: request.intent },
        resolveToken(token),
        signal,
    );
}

/** defaultOptions → 字符串字典，供选模默认值硬切覆盖。 */
export function stringDefaultOptions(defaults?: Record<string, unknown> | null): Record<string, string> {
    if (!defaults || typeof defaults !== "object") return {};
    const next: Record<string, string> = {};
    for (const [key, value] of Object.entries(defaults)) {
        if (value === undefined || value === null) continue;
        const text = String(value).trim();
        if (text) next[key] = text;
    }
    return next;
}
