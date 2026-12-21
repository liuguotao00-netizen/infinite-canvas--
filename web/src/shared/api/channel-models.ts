
export type { ChannelModelCatalogItem } from "@/shared/types/model-contracts";

import { apiDelete, apiGet, apiPatch, apiPost, apiPut } from "@/shared/api/client";

export type AdminChannelModelListItem = {
    id: string;
    channelId: string;
    modelKey: string;
    displayName: string;
    capability: string;
    protocol: string;
    protocolRelease?: string;
    enabled: boolean;
    priceVersion: number;
    capabilityVersion: number;
    updatedAt: string;
    channelName: string;
    channelEnabled: boolean;
    providerModelKey?: string;
    pricingEnabled: boolean;
    icon?: string;
};

export type AdminChannelModelHealth = {
    channelId: string;
    modelKey: string;
    requests24h: number;
    succeeded24h: number;
    failed24h: number;
    successRate24h: number | null;
    requests7d: number;
    successRate7d: number | null;
    p95DurationMs24h: number;
    recentResults: boolean[];
    lastError?: string;
    lastErrorCode?: string;
    lastFailedAt?: string;
    lastCalledAt?: string;
};

type AdminChannelModelHealthReport = {
    items: AdminChannelModelHealth[];
    computedAt: string;
    truncated: boolean;
};

export type BatchModelCapabilityTemplate = {
    capabilityConfig: Record<string, unknown>;
};

type BatchModelPricingTemplate = {
    priceCurrency: string;
    referenceVideoBilling: boolean;
    priceTiers: AdminChannelModelPriceTier[];
};

export type BatchChannelModelChanges = {
    capability?: string;
    protocol?: string;
    protocolRelease?: string;
    displayName?: string;
    description?: string;
    enabled?: boolean;
    pricingEnabled?: boolean;
    capabilityTemplate?: BatchModelCapabilityTemplate;
    pricingTemplate?: BatchModelPricingTemplate;
};

export type BatchChannelModelUpdate = {
    modelId: string;
    priceVersion: number;
    capabilityVersion: number;
    updatedAt: string;
    changes: BatchChannelModelChanges;
};

export type AdminChannelModelBindableProtocol = {
    providerId: string;
    pluginId: string;
    label: string;
    capabilities: string[];
    enabled: boolean;
    version?: string;
    unavailableReason?: string;
    imageParameters?: Array<{
        name: string;
        label?: string;
        type?: string;
        values?: unknown[];
        pricing?: boolean;
        enabled?: boolean;
    }>;
    videoModes?: Record<string, Record<string, { maxImages?: number; ratios?: string[]; inputRoles?: string[] }>>;
    videoOutputs?: Record<string, { resolutions?: string[]; minSeconds?: number; maxSeconds?: number; generateAudio?: boolean }>;
};

/** 模型绑定合法协议列表（channel_models.protocol 仅存 providerId）。 */
type ChannelProtocolSuggestion = {
    protocol?: string;
    source: "none" | "selection" | "history" | "conflict" | "invalid" | string;
    reason?: string;
    candidates?: string[];
    selectedAt?: string;
};

export async function fetchAdminChannelProtocolSuggestion(channelId: string, providerModelKey: string, capability: string, signal?: AbortSignal) {
    return apiGet<ChannelProtocolSuggestion>(
        `/api/admin/channels/${encodeURIComponent(channelId)}/protocol-suggestion`,
        { providerModelKey, capability },
        signal,
    );
}



type AdminChannelModelsListQuery = {
    channelId?: string;
    capability?: string;
    /** 1 仅启用，0 仅停用；不传为全部 */
    enabled?: "1" | "0";
    q?: string;
};

export async function listAdminAllChannelModels(query?: AdminChannelModelsListQuery, signal?: AbortSignal) {
    const params: Record<string, string> = {};
    if (query?.channelId) params.channelId = query.channelId;
    if (query?.capability) params.capability = query.capability;
    if (query?.enabled === "1" || query?.enabled === "0") params.enabled = query.enabled;
    if (query?.q) params.q = query.q;
    return apiGet<{ models: AdminChannelModelListItem[] }>(
        "/api/admin/channels/models",
        Object.keys(params).length ? params : undefined,
        signal,
    );
}

export async function fetchAdminChannelModelHealth(channelId?: string, signal?: AbortSignal) {
    return apiGet<AdminChannelModelHealthReport>("/api/admin/channels/models/health", channelId ? { channelId } : undefined, signal);
}

export async function updateAdminAllChannelModels(models: BatchChannelModelUpdate[]) {
    return apiPost<{ updated: number }>("/api/admin/channels/models/batch-update", { models });
}

const channelModelBillingModes = ["fixed_request", "per_second", "token", "image_usage"] as const;

type ChannelModelBillingMode = (typeof channelModelBillingModes)[number];

type AdminImagePriceTier = {
    maxPixels: number;
    unitPriceMicrocredits: number;
};

type AdminImagePricing = {
    inputPriceMicrocredits: number;
    freeInputImages: number;
    outputTiers: AdminImagePriceTier[];
};

type AdminCostPricing = {
    configured?: boolean;
    unitPriceMicrocredits?: number;
    inputTokenPriceMicrocredits?: number;
    outputTokenPriceMicrocredits?: number;
    cachedTokenPriceMicrocredits?: number;
    cacheWriteTokenPriceMicrocredits?: number;
    referenceVideoUnitPriceMicrocredits?: number;
    referenceVideoOutputTokenPriceMicrocredits?: number;
    imagePricing?: AdminImagePricing | null;
};

type AdminTokenPriceRule = {
    enabled?: boolean;
    weekdays?: number[];
    start?: string;
    end?: string;
    minInputTokens?: number;
    maxInputTokens?: number;
    inputTokenPriceMicrocredits?: number;
    outputTokenPriceMicrocredits?: number;
    cachedTokenPriceMicrocredits?: number;
    cacheWriteTokenPriceMicrocredits?: number;
};

type AdminChannelModelTag = {
    id?: string;
    text: string;
    color: string;
};

export const CHANNEL_MODEL_TAG_COLORS = ["purple", "blue", "green", "gold", "orange", "pink"] as const;

export type AdminChannelModelPriceTier = {
    id?: string;
    name: string;
    selector?: Record<string, string>;
    selectorKey?: string;
    providerModelKey?: string;
    billingMode: ChannelModelBillingMode | string;
    unitPriceMicrocredits: number;
    inputTokenPriceMicrocredits?: number;
    outputTokenPriceMicrocredits?: number;
    cachedTokenPriceMicrocredits?: number;
    cacheWriteTokenPriceMicrocredits?: number;
    referenceVideoUnitPriceMicrocredits?: number;
    referenceVideoOutputTokenPriceMicrocredits?: number;
    tokenPriceRulesEnabled?: boolean;
    tokenPriceRules?: AdminTokenPriceRule[];
    imagePricing?: AdminImagePricing | null;
    costPricing?: AdminCostPricing | null;
    enabled: boolean;
    priceConfigured: boolean;
    sortOrder?: number;
};

export type AdminChannelModelDetail = {
    id: string;
    channelId: string;
    modelKey: string;
    displayName: string;
    description?: string;
    capability: string;
    protocol: string;
    protocolRelease?: string;
    enabled: boolean;
    channelEnabled?: boolean;
    priceConfigured?: boolean;
    priceCurrency: string;
    billingMode: string;
    priceVersion?: number;
    capabilityVersion?: number;
    providerModelKey?: string;
    channelLabel?: string;
    icon?: string;
    sortOrder?: number;
    tags?: AdminChannelModelTag[];
    referenceVideoBilling?: boolean;
    channelName?: string;
    capabilityConfig?: Record<string, unknown> | null;
    priceTiers?: AdminChannelModelPriceTier[];
};

export type SaveAdminChannelModelBody = {
    modelKey?: string;
    displayName: string;
    description?: string;
    providerModelKey?: string;
    channelLabel?: string;
    icon?: string;
    sortOrder?: number;
    tags?: AdminChannelModelTag[];
    capability: string;
    protocol: string;
    protocolRelease?: string;
    enabled: boolean;
    referenceVideoBilling?: boolean;
    priceCurrency: string;
    billingMode: string;
    capabilityConfig?: Record<string, unknown> | null;
    priceTiers: AdminChannelModelPriceTier[];
};

export async function getAdminChannelModel(id: string, signal?: AbortSignal) {
    return apiGet<AdminChannelModelDetail>(`/api/admin/channels/models/${encodeURIComponent(id)}`, undefined, signal);
}

export async function createAdminChannelModel(channelId: string, body: SaveAdminChannelModelBody) {
    return apiPost<AdminChannelModelDetail>(`/api/admin/channels/${encodeURIComponent(channelId)}/models`, body);
}

export async function patchAdminChannelModel(channelId: string, modelId: string, body: SaveAdminChannelModelBody) {
    return apiPatch<AdminChannelModelDetail>(
        `/api/admin/channels/${encodeURIComponent(channelId)}/models/${encodeURIComponent(modelId)}`,
        body,
    );
}

export async function deleteAdminChannelModel(channelId: string, modelId: string) {
    return apiDelete<{ deleted: number }>(`/api/admin/channels/${encodeURIComponent(channelId)}/models/${encodeURIComponent(modelId)}`);
}



export async function testAdminChannelModel(channelId: string, body: SaveAdminChannelModelBody) {
    return apiPost<{ durationMs: number }>(`/api/admin/channels/${encodeURIComponent(channelId)}/models/test`, body);
}

export async function setAdminChannelModelEnabled(id: string, enabled: boolean) {
    return apiPatch<AdminChannelModelDetail>(`/api/admin/channels/models/${encodeURIComponent(id)}/enabled`, { enabled });
}



export type ChannelCatalogDiff = {
    models: string[];
    added: string[];
    retained: string[];
    missing: string[];
    disabled: string[];
    unavailable: string[];
    firstRead: boolean;
    baselineReset: boolean;
    readAt: string;
    previousReadAt?: string;
};

type AdminChannelModelImportResult = {
    models: string[];
    added: number;
};



export async function fetchAdminChannelCatalog(channelId: string, signal?: AbortSignal) {
    return apiPost<ChannelCatalogDiff>(`/api/admin/channels/${encodeURIComponent(channelId)}/models/fetch`, {}, signal);
}

export async function importAdminChannelModels(channelId: string, models: string[]) {
    return apiPost<AdminChannelModelImportResult>(`/api/admin/channels/${encodeURIComponent(channelId)}/models/import`, { models });
}

export async function setAdminChannelRetiredModels(channelId: string, models: string[]) {
    return apiPut<{ models: string[] }>(`/api/admin/channels/${encodeURIComponent(channelId)}/retired-models`, { models });
}
