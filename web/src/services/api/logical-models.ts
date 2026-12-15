import { apiGet, apiPost, apiPatch, apiDelete } from "@/services/api/request";
import { AUTH_TOKEN_KEY } from "@/services/api/auth";
import { useUserStore } from "@/stores/use-user-store";

export type InputConstraint = { min: number; max: number };
export type OptionConstraint = { values?: unknown[]; min?: number; max?: number; step?: number };
export type CapabilityImageSize = {
    defaultTier?: string;
    parameter?: "size" | "aspect_ratio";
    allowCustom?: boolean;
    presets?: Array<{ label?: string; value: string; width?: number; height?: number }>;
};

export type CapabilitySpec = {
    imageParameters?: import("@/lib/image-parameters").ImageParameter[];
    version: number;
    capability: "text" | "image" | "video" | "audio";
    operations?: string[];
    inputs?: Record<string, InputConstraint>;
    options?: Record<string, OptionConstraint>;
    imageSize?: CapabilityImageSize;
};

export type ModelRequestIntent = {
    capability: CapabilitySpec["capability"] | string;
    operation?: string;
    inputs?: Record<string, number>;
    options?: Record<string, unknown>;
    referenceVideoDurationsMs?: number[];
};

export type PublicLogicalModelPriceTier = {
    selector: Record<string, string>;
    videoSeconds?: number;
    billingMode?: string;
    unitPriceMicrocredits?: number;
    inputTokenPriceMicrocredits?: number;
    outputTokenPriceMicrocredits?: number;
    cachedTokenPriceMicrocredits?: number;
    cacheWriteTokenPriceMicrocredits?: number;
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
    channelId?: string;
    modelKey?: string;
    logicalModelId?: string;
    intent: ModelRequestIntent;
};

export type PublicLogicalModel = {
    id: string;
    code: string;
    name: string;
    icon?: string;
    description?: string;
    capability: CapabilitySpec["capability"] | string;
    sortOrder?: number;
    pricePolicy?: "channel" | "unified";
    billingMode?: string;
    unitPriceMicrocredits?: number;
    inputPriceMicrocredits?: number;
    outputPriceMicrocredits?: number;
    cachedPriceMicrocredits?: number;
    cacheWritePriceMicrocredits?: number;
    priceTiers?: PublicLogicalModelPriceTier[];
    capabilitySpec?: CapabilitySpec;
    capabilityProfiles?: CapabilitySpec[];
    defaultOptions?: Record<string, unknown>;
    displayPrice?: number;
    priceLabel?: string;
    available: boolean;
};

export type AdminLogicalRoute = {
    id?: string;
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

export type AdminLogicalModel = PublicLogicalModel & {
    enabled: boolean;
    activeRevisionId?: string;
    revisionVersion?: number;
    configurationError?: string;
    availabilityError?: string;
    routes?: AdminLogicalRoute[];
};

export type LogicalModelMutation = {
    code: string;
    name: string;
    icon: string;
    description: string;
    capability: CapabilitySpec["capability"];
    enabled: boolean;
    sortOrder: number;
    pricePolicy: "channel" | "unified";
    billingMode: PublicLogicalModel["billingMode"];
    unitPriceMicrocredits: number;
    inputPriceMicrocredits: number;
    outputPriceMicrocredits: number;
    cachedPriceMicrocredits: number;
    cacheWritePriceMicrocredits?: number;
    capabilitySpec: CapabilitySpec;
    defaultOptions: Record<string, unknown>;
    routes: Array<{ channelModelId: string; enabled: boolean; priority: number; weight: number }>;
};

export type RouteSimulationResult = {
    productMatch: { matched: boolean; reasons?: string[] };
    candidates: Array<{
        routeId: string;
        channelModelId: string;
        channelModelKey: string;
        channelModelName: string;
        priority: number;
        weight: number;
        enabled: boolean;
        matched: boolean;
        blocked: boolean;
        inPool: boolean;
        reasons?: string[];
    }>;
};

function resolveToken(token?: string) {
    return token || useUserStore.getState().token || (typeof localStorage !== "undefined" ? localStorage.getItem(AUTH_TOKEN_KEY) : "") || "";
}

export function normalizeAdminLogicalModel(model: AdminLogicalModel): AdminLogicalModel {
    return {
        ...model,
        priceTiers: Array.isArray(model.priceTiers) ? model.priceTiers : [],
        capabilityProfiles: Array.isArray(model.capabilityProfiles) ? model.capabilityProfiles : [],
        defaultOptions: model.defaultOptions && typeof model.defaultOptions === "object" ? model.defaultOptions : {},
        routes: Array.isArray(model.routes) ? model.routes : [],
    };
}

export async function fetchPublicLogicalModels(token?: string) {
    return apiGet<{ models: PublicLogicalModel[] }>("/api/v1/models", undefined, resolveToken(token));
}

export async function quoteLogicalModel(logicalModelId: string, intent: ModelRequestIntent, token?: string, signal?: AbortSignal) {
    return apiPost<{ quote: LogicalModelQuote }>(`/api/v1/models/${encodeURIComponent(logicalModelId)}/quote`, intent, resolveToken(token), signal);
}

export async function listAdminLogicalModels(token?: string) {
    const res = await apiGet<{ models: AdminLogicalModel[] }>("/api/admin/logical-models", undefined, resolveToken(token));
    return { models: (res.models || []).map(normalizeAdminLogicalModel) };
}

export async function createAdminLogicalModel(input: LogicalModelMutation, token?: string) {
    const res = await apiPost<{ model: AdminLogicalModel }>("/api/admin/logical-models", input, resolveToken(token));
    return { model: normalizeAdminLogicalModel(res.model) };
}

export async function updateAdminLogicalModel(id: string, input: LogicalModelMutation, token?: string) {
    const res = await apiPatch<{ model: AdminLogicalModel }>(`/api/admin/logical-models/${encodeURIComponent(id)}`, input, resolveToken(token));
    return { model: normalizeAdminLogicalModel(res.model) };
}

export async function deleteAdminLogicalModel(id: string, token?: string) {
    return apiDelete<{ ok: boolean }>(`/api/admin/logical-models/${encodeURIComponent(id)}`, resolveToken(token));
}

export async function simulateAdminLogicalModel(id: string, intent: ModelRequestIntent, token?: string) {
    return apiPost<RouteSimulationResult>(`/api/admin/logical-models/${encodeURIComponent(id)}/simulate`, intent, resolveToken(token));
}

export async function quoteModel(request: ModelQuoteRequest, token?: string, signal?: AbortSignal) {
    if (request.logicalModelId) return quoteLogicalModel(request.logicalModelId, request.intent, token, signal);
    if (!request.channelId || !request.modelKey) return Promise.reject(new Error("请选择需要报价的系统模型"));
    return apiPost<{ quote: LogicalModelQuote }>(
        "/api/v1/model-catalog/quote",
        { channelId: request.channelId, modelKey: request.modelKey, intent: request.intent },
        resolveToken(token),
        signal,
    );
}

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