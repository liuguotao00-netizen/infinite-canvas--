import { apiGet, apiPost } from "@/services/api/request";
import { AUTH_TOKEN_KEY } from "@/services/api/auth";
import { useUserStore } from "@/stores/use-user-store";

export type InputConstraint = { min: number; max: number };
export type OptionConstraint = { values?: unknown[]; min?: number; max?: number; step?: number };

export type CapabilityImageSizePreset = {
    tier?: string;
    size?: string;
    ratio?: string;
    width?: number;
    height?: number;
    label?: string;
};

export type CapabilityImageSize = {
    defaultTier?: string;
    parameter?: "size" | "aspect_ratio" | string;
    allowCustom?: boolean;
    presets?: CapabilityImageSizePreset[];
};

/** 与 IC service.CapabilitySpec / 影策合同同形；创作端与选路共用。 */
export type CapabilitySpec = {
    version: number;
    capability: "text" | "image" | "video" | "audio" | string;
    operations?: string[];
    inputs?: Record<string, InputConstraint>;
    options?: Record<string, OptionConstraint>;
    imageParameters?: unknown[];
    imageSize?: CapabilityImageSize;
};

export type PublicLogicalModelPriceTier = {
    id: string;
    selector?: Record<string, string>;
    resolution?: string;
    billingMode: string;
    priceCurrency: string;
    unitPriceMicrocredits: number;
    inputTokenPriceMicrocredits?: number;
    outputTokenPriceMicrocredits?: number;
    cachedTokenPriceMicrocredits?: number;
    cacheWriteTokenPriceMicrocredits?: number;
    referenceVideoUnitPriceMicrocredits?: number;
    referenceVideoOutputTokenPriceMicrocredits?: number;
    imagePricing?: {
        inputPriceMicrocredits?: number;
        freeInputImages?: number;
        outputTiers?: Array<{ maxPixels?: number; unitPriceMicrocredits?: number }>;
    } | null;
};

/** IC 公开目录字段名：modelKey / displayName（非影策 code / name）。 */
export type PublicLogicalModel = {
    id: string;
    modelKey: string;
    displayName: string;
    description?: string;
    icon?: string;
    capability: "text" | "image" | "video" | "audio" | string;
    sortOrder?: number;
    pricePolicy: "channel" | "unified" | string;
    billingMode: string;
    protocol?: string;
    capabilitySpec: CapabilitySpec;
    capabilityProfiles: CapabilitySpec[];
    /** 渠道直连目录偶发携带；前台逻辑模型目录通常不发。 */
    capabilityConfig?: Record<string, unknown>;
    defaultOptions?: Record<string, unknown>;
    pricingMode?: string;
    displayPrice?: number;
    priceLabel: string;
    priceTiers: PublicLogicalModelPriceTier[];
    available: boolean;
    referenceVideoBilling?: boolean;
};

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
    logicalModelId: string;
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
    logicalModelID?: string;
    channelId?: string;
    modelKey?: string;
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

/** 管理端供应线路（IC 列表/详情当前以 routes 装配；capabilitySpec 仅在影策完整投影时出现）。 */
export type AdminLogicalRoute = {
    id?: string;
    logicalModelRevisionId?: string;
    channelModelId: string;
    channelId?: string;
    channelModelKey?: string;
    channelModelName?: string;
    enabled: boolean;
    priority: number;
    weight: number;
    available?: boolean;
    capabilitySpec?: CapabilitySpec;
};

export type AdminLogicalModelPriceTier = {
    id?: string;
    modelId?: string;
    name: string;
    selectorJson?: string;
    billingMode: string;
    unitPriceMicrocredits: number;
    inputTokenPriceMicrocredits?: number;
    outputTokenPriceMicrocredits?: number;
    cachedTokenPriceMicrocredits?: number;
    cacheWriteTokenPriceMicrocredits?: number;
    imagePricing?: {
        inputPriceMicrocredits: number;
        freeInputImages: number;
        outputTiers: Array<{ maxPixels: number; unitPriceMicrocredits: number }>;
    } | null;
    priceConfigured?: boolean;
    enabled: boolean;
    sortOrder?: number;
    costPricing?: {
        configured?: boolean;
        unitPriceMicrocredits?: number;
        inputTokenPriceMicrocredits?: number;
        outputTokenPriceMicrocredits?: number;
    };
};

/** IC 管理端响应沿用 modelKey/displayName；CapabilitySpec/defaultOptions 来自 active revision。 */
export type AdminLogicalModel = {
    id?: string;
    modelKey: string;
    displayName: string;
    capability: string;
    priceCurrency: string;
    pricePolicy?: "channel" | "unified" | "follow_channel" | string;
    billingMode: string;
    enabled: boolean;
    sortOrder?: number;
    remark?: string;
    icon?: string;
    activeRevisionId?: string;
    priceTiers?: AdminLogicalModelPriceTier[];
    routes?: AdminLogicalRoute[];
    capabilitySpec?: CapabilitySpec;
    capabilityProfiles?: CapabilitySpec[];
    defaultOptions?: Record<string, unknown>;
    createdAt?: string;
    updatedAt?: string;
};

export type RouteSimulationCandidate = {
    routeId: string;
    channelModelId: string;
    channelModelKey: string;
    channelModelName?: string;
    priority: number;
    weight: number;
    enabled: boolean;
    matched: boolean;
    blocked: boolean;
    inPool?: boolean;
    reasons?: string[];
};

export type RouteSimulationResult = {
    productMatch: { matched: boolean; reasons?: string[] };
    candidates: RouteSimulationCandidate[];
};

/** 集合字段归一，避免半升级后端返回 null。 */
export function normalizePublicLogicalModel(model: PublicLogicalModel): PublicLogicalModel {
    return {
        ...model,
        pricePolicy: model.pricePolicy === "follow_channel" || !model.pricePolicy ? "channel" : model.pricePolicy,
        priceTiers: Array.isArray(model.priceTiers) ? model.priceTiers : [],
        capabilityProfiles: Array.isArray(model.capabilityProfiles) ? model.capabilityProfiles : [],
        capabilitySpec: model.capabilitySpec && typeof model.capabilitySpec === "object"
            ? model.capabilitySpec
            : { version: 1, capability: model.capability || "image" },
        defaultOptions: model.defaultOptions && typeof model.defaultOptions === "object" ? model.defaultOptions : {},
        available: model.available !== false,
    };
}

export function normalizeAdminLogicalModel(model: AdminLogicalModel): AdminLogicalModel {
    return {
        ...model,
        pricePolicy: model.pricePolicy === "follow_channel" || !model.pricePolicy ? "channel" : model.pricePolicy || "channel",
        priceTiers: Array.isArray(model.priceTiers) ? model.priceTiers : [],
        routes: Array.isArray(model.routes) ? model.routes : [],
        capabilityProfiles: Array.isArray(model.capabilityProfiles) ? model.capabilityProfiles : [],
        defaultOptions: model.defaultOptions && typeof model.defaultOptions === "object" ? model.defaultOptions : {},
    };
}

function resolveToken(token?: string) {
    return token || useUserStore.getState().token || (typeof localStorage !== "undefined" ? localStorage.getItem(AUTH_TOKEN_KEY) : "") || "";
}

/** 前台模型目录。未登录时返回空列表，不请求接口。 */
export async function listPublicLogicalModels(token?: string) {
    const auth = resolveToken(token);
    if (!auth) return { models: [] as PublicLogicalModel[] };
    const result = await apiGet<{ models: PublicLogicalModel[] }>("/api/v1/models", undefined, auth);
    return {
        models: Array.isArray(result?.models) ? result.models.filter(Boolean).map(normalizePublicLogicalModel) : [],
    };
}

export async function listAvailableLogicalModels(intent: ModelRequestIntent, token?: string) {
    const result = await apiPost<{ models: PublicLogicalModel[] }>("/api/v1/models/available", intent, resolveToken(token));
    return {
        models: Array.isArray(result?.models) ? result.models.filter(Boolean).map(normalizePublicLogicalModel) : [],
    };
}

export async function quoteLogicalModel(id: string, intent: ModelRequestIntent, token?: string) {
    return apiPost<{ quote: LogicalModelQuote }>(`/api/v1/models/${encodeURIComponent(id)}/quote`, intent, resolveToken(token));
}

export async function quoteModel(request: ModelQuoteRequest, token?: string) {
    if (request.logicalModelID) return quoteLogicalModel(request.logicalModelID, request.intent, token);
    if (!request.channelId || !request.modelKey) return Promise.reject(new Error("请选择需要报价的系统模型"));
    return apiPost<{ quote: LogicalModelQuote }>(
        "/api/v1/model-catalog/quote",
        { channelId: request.channelId, modelKey: request.modelKey, intent: request.intent },
        resolveToken(token),
    );
}

/** 把创作参数收成报价意图。视频秒数 -1 与面板估价一样按 15 秒。 */
export function intentFromQuoteFields(input: QuoteFieldInput): ModelRequestIntent {
    const capability = input.capability || "image";
    const options: Record<string, unknown> = {};
    const put = (key: string, value?: string | number) => {
        const text = value === undefined || value === null ? "" : String(value).trim();
        if (text) options[key] = text;
    };
    put("size", input.size);
    put("quality", input.quality);
    put("imageResolution", input.imageResolution);
    const resolution = input.resolution || input.vquality;
    put("resolution", resolution);
    put("vquality", input.vquality || resolution);
    let seconds = input.seconds;
    if (seconds !== undefined && Number(seconds) === -1) seconds = 15;
    if (seconds !== undefined && String(seconds).trim() !== "") {
        options.seconds = String(seconds);
        options.videoSeconds = String(seconds);
    }
    if (capability === "image" && input.count !== undefined && String(input.count).trim() !== "") {
        options.n = String(input.count);
        options.count = String(input.count);
    }
    put("operation", input.operation);
    put("videoGenerateAudio", input.videoGenerateAudio);
    put("videoWatermark", input.videoWatermark);
    put("fps", input.fps);
    put("fpsBand", input.fpsBand);
    if (input.imageParameters && typeof input.imageParameters === "object") {
        for (const [key, value] of Object.entries(input.imageParameters)) {
            if (value !== undefined && value !== null && String(value).trim() !== "") options[key] = value;
        }
    } else if (typeof input.imageParameters === "string" && input.imageParameters.trim()) {
        try {
            const parsed = JSON.parse(input.imageParameters) as Record<string, unknown>;
            if (parsed && typeof parsed === "object") {
                for (const [key, value] of Object.entries(parsed)) {
                    if (value !== undefined && value !== null && String(value).trim() !== "") options[key] = value;
                }
            }
        } catch {
            /* keep invalid JSON out of intent */
        }
    }
    if (input.referenceVideoSeconds) options.referenceVideoSeconds = input.referenceVideoSeconds;
    const inputs: Record<string, number> = {};
    if (input.referenceVideoCount) inputs.video = input.referenceVideoCount;
    return {
        capability,
        operation: input.operation,
        inputs: Object.keys(inputs).length ? inputs : undefined,
        options,
        referenceVideoDurationsMs: input.referenceVideoDurationsMs,
    };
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
