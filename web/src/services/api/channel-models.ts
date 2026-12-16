import { apiDelete, apiGet, apiPatch, apiPost, apiPut } from "@/services/api/request";
import { AUTH_TOKEN_KEY } from "@/services/api/auth";
import { useUserStore } from "@/stores/use-user-store";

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
    lastFailedAt?: string;
    lastCalledAt?: string;
};

export type AdminChannelModelHealthReport = {
    items: AdminChannelModelHealth[];
    computedAt: string;
    truncated: boolean;
};

export type BatchModelCapabilityTemplate = {
    capabilityConfig: Record<string, unknown>;
};

export type BatchModelPricingTemplate = {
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

function resolveToken(token?: string) {
    return token || useUserStore.getState().token || (typeof localStorage !== "undefined" ? localStorage.getItem(AUTH_TOKEN_KEY) : "") || "";
}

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
export type ChannelProtocolSuggestion = {
    protocol?: string;
    source: "none" | "selection" | "history" | "conflict" | "invalid" | string;
    reason?: string;
    candidates?: string[];
    selectedAt?: string;
};

export async function fetchAdminChannelProtocolSuggestion(channelId: string, providerModelKey: string, capability: string, token?: string) {
    const auth = resolveToken(token);
    return apiGet<ChannelProtocolSuggestion>(
        `/api/admin/channels/${encodeURIComponent(channelId)}/protocol-suggestion`,
        { providerModelKey, capability },
        auth,
    );
}

export async function listAdminChannelModelBindableProtocols(capability?: string, token?: string) {
    const auth = resolveToken(token);
    return apiGet<{ protocols: AdminChannelModelBindableProtocol[] }>(
        "/api/admin/channels/models/bindable-protocols",
        capability ? { capability } : undefined,
        auth,
    );
}

export type AdminChannelModelsListQuery = {
    channelId?: string;
    capability?: string;
    /** 1 仅启用，0 仅停用；不传为全部 */
    enabled?: "1" | "0";
    q?: string;
};

export async function listAdminAllChannelModels(token?: string, query?: AdminChannelModelsListQuery) {
    const auth = resolveToken(token);
    const params: Record<string, string> = {};
    if (query?.channelId) params.channelId = query.channelId;
    if (query?.capability) params.capability = query.capability;
    if (query?.enabled === "1" || query?.enabled === "0") params.enabled = query.enabled;
    if (query?.q) params.q = query.q;
    return apiGet<{ models: AdminChannelModelListItem[] }>(
        "/api/admin/channels/models",
        Object.keys(params).length ? params : undefined,
        auth,
    );
}

export async function fetchAdminChannelModelHealth(token?: string, channelId?: string) {
    const auth = resolveToken(token);
    return apiGet<AdminChannelModelHealthReport>("/api/admin/channels/models/health", channelId ? { channelId } : undefined, auth);
}

export async function updateAdminAllChannelModels(models: BatchChannelModelUpdate[], token?: string) {
    const auth = resolveToken(token);
    return apiPost<{ updated: number }>("/api/admin/channels/models/batch-update", { models }, auth);
}

export const channelModelBillingModes = ["fixed_request", "per_second", "token", "image_usage"] as const;

export type ChannelModelBillingMode = (typeof channelModelBillingModes)[number];

export type AdminImagePriceTier = {
    maxPixels: number;
    unitPriceMicrocredits: number;
};

export type AdminImagePricing = {
    inputPriceMicrocredits: number;
    freeInputImages: number;
    outputTiers: AdminImagePriceTier[];
};

export type AdminCostPricing = {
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

export type AdminTokenPriceRule = {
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

export type AdminChannelModelTag = {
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

export async function getAdminChannelModel(id: string, token?: string) {
    const auth = resolveToken(token);
    return apiGet<AdminChannelModelDetail>(`/api/admin/channels/models/${encodeURIComponent(id)}`, undefined, auth);
}

export async function createAdminChannelModel(channelId: string, body: SaveAdminChannelModelBody, token?: string) {
    const auth = resolveToken(token);
    return apiPost<AdminChannelModelDetail>(`/api/admin/channels/${encodeURIComponent(channelId)}/models`, body, auth);
}

export async function patchAdminChannelModel(channelId: string, modelId: string, body: SaveAdminChannelModelBody, token?: string) {
    const auth = resolveToken(token);
    return apiPatch<AdminChannelModelDetail>(
        `/api/admin/channels/${encodeURIComponent(channelId)}/models/${encodeURIComponent(modelId)}`,
        body,
        auth,
    );
}

export async function deleteAdminChannelModel(channelId: string, modelId: string, token?: string) {
    const auth = resolveToken(token);
    return apiDelete<{ deleted: number }>(`/api/admin/channels/${encodeURIComponent(channelId)}/models/${encodeURIComponent(modelId)}`, auth);
}

export async function batchDeleteAdminChannelModels(channelId: string, modelIds: string[], token?: string) {
    const auth = resolveToken(token);
    return apiPost<{ deleted: number }>(`/api/admin/channels/${encodeURIComponent(channelId)}/models/batch-delete`, { modelIds }, auth);
}

export async function testAdminChannelModel(channelId: string, body: SaveAdminChannelModelBody, token?: string) {
    const auth = resolveToken(token);
    return apiPost<{ durationMs: number }>(`/api/admin/channels/${encodeURIComponent(channelId)}/models/test`, body, auth);
}

export async function setAdminChannelModelEnabled(id: string, enabled: boolean, token?: string) {
    const auth = resolveToken(token);
    return apiPatch<AdminChannelModelDetail>(`/api/admin/channels/models/${encodeURIComponent(id)}/enabled`, { enabled }, auth);
}

export type ChannelModelCatalogItem = {
    id: string;
    displayName?: string;
    modelType?: string;
    supportedEndpointTypes?: string[];
    defaultParameters?: {
        aspectRatio?: string;
        durationSeconds?: string;
        resolution?: string;
    };
    options?: {
        aspectRatio?: Array<{ value: string; label?: string }>;
        durationSeconds?: Array<{ value: string; label?: string }>;
        resolution?: Array<{ value: string; label?: string }>;
    };
    supportsImages?: boolean;
    minImages?: number;
    maxImages?: number;
};

export type ChannelCatalogStatus = {
    models: string[];
    readAt?: string;
    stale: boolean;
};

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

export type AdminChannelModelImportResult = {
    models: string[];
    added: number;
};

/** 影策合同是 models:string[]。旧后端若仍返回 items:{id}[]，收成同一形状。 */
function normalizeChannelCatalogDiff(value: ChannelCatalogDiff & { items?: Array<{ id?: string }> }): ChannelCatalogDiff {
    const fromModels = Array.isArray(value?.models) ? value.models.map((item) => String(item || "").trim()).filter(Boolean) : [];
    const fromItems = Array.isArray(value?.items) ? value.items.map((item) => String(item?.id || "").trim()).filter(Boolean) : [];
    return {
        models: fromModels.length ? fromModels : fromItems,
        added: Array.isArray(value?.added) ? value.added : [],
        retained: Array.isArray(value?.retained) ? value.retained : [],
        missing: Array.isArray(value?.missing) ? value.missing : [],
        disabled: Array.isArray(value?.disabled) ? value.disabled : [],
        unavailable: Array.isArray(value?.unavailable) ? value.unavailable : [],
        firstRead: Boolean(value?.firstRead),
        baselineReset: Boolean(value?.baselineReset),
        readAt: value?.readAt || "",
        previousReadAt: value?.previousReadAt,
    };
}

export async function fetchAdminChannelCatalogStatus(channelId: string, token?: string) {
    const auth = resolveToken(token);
    return apiGet<ChannelCatalogStatus>(`/api/admin/channels/${encodeURIComponent(channelId)}/catalog-status`, undefined, auth);
}

export async function fetchAdminChannelCatalog(channelId: string, token?: string) {
    const auth = resolveToken(token);
    const diff = await apiPost<ChannelCatalogDiff & { items?: Array<{ id?: string }> }>(`/api/admin/channels/${encodeURIComponent(channelId)}/models/fetch`, {}, auth);
    return normalizeChannelCatalogDiff(diff);
}

export async function importAdminChannelModels(channelId: string, models: string[], token?: string) {
    const auth = resolveToken(token);
    return apiPost<AdminChannelModelImportResult>(`/api/admin/channels/${encodeURIComponent(channelId)}/models/import`, { models }, auth);
}

export async function setAdminChannelRetiredModels(channelId: string, models: string[], token?: string) {
    const auth = resolveToken(token);
    return apiPut<{ models: string[] }>(`/api/admin/channels/${encodeURIComponent(channelId)}/retired-models`, { models }, auth);
}
