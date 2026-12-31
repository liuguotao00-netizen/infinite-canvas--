import { apiDelete, apiGet, apiPatch, apiPost, apiPut } from "@/shared/api/client";

type StatusCodeCircuitRule = {
    startCode: number;
    endCode: number;
    scope: "channel" | "channel_model";
    ttlSeconds: number;
};

export type AdminRoutePolicy = {
    affinityEnabled: boolean;
    affinityTtlSeconds: number;
    affinitySwitchOnSuccess: boolean;
    maxFailoverAttempts: number;
    statusCodeRules: StatusCodeCircuitRule[];
    rateLimitMaxTtlSeconds: number;
    keywordCircuitEnabled: boolean;
    keywordCircuitScope: "channel" | "channel_model";
    keywordCircuitTtlSeconds: number;
    blockedErrorKeywords: string[];
    monitorEnabled: boolean;
    monitorIntervalMinutes: number;
    monitorConcurrency: number;
    probeMode: "passive_recovery" | "scheduled_all";
    autoDisableInvalidKey: boolean;
    lastMonitorRunAt?: string;
    updatedBy?: string;
    updatedAt?: string;
};

type AdminGenerationImageCompressPolicy = {
    enabled: boolean;
    minTriggerKB: number;
    maxLongSidePx: number;
    jpegQuality: number;
};

type AdminGenerationModerationPolicy = {
    enabled: boolean;
    blockedKeywords: string[];
    remoteEnabled: boolean;
    remoteEndpointUrl: string;
    remoteApiKey?: string;
    remoteApiKeySet: boolean;
    clearRemoteApiKey?: boolean;
    remoteModel: string;
    checkImages: boolean;
    blockedCategories: string[];
    timeoutSeconds: number;
    failOpen: boolean;
};

export type AdminGenerationPolicy = {
    imageCompress: AdminGenerationImageCompressPolicy;
    moderation: AdminGenerationModerationPolicy;
    updatedBy?: string;
    updatedAt?: string;
};

type ReferencePricingQuery = {
    capability: string;
    modelKey: string;
    providerModelKey: string;
    protocol?: string;
};

export type ReferencePriceTier = {
    name: string;
    selector?: Record<string, string>;
    billingMode: string;
    currency: string;
    unitCost?: number;
    inputTokenCost?: number;
    outputTokenCost?: number;
    cachedTokenCost?: number;
    cacheWriteTokenCost?: number;
    note?: string;
};

type ReferencePricingCandidate = {
    modelId: string;
    providerName: string;
    capability: string;
    currency: string;
    source: string;
};

export type ReferencePricingResult = {
    matched: boolean;
    source?: string;
    sourceLabel?: string;
    matchedModelId?: string;
    providerName?: string;
    currency?: string;
    billingMode?: string;
    note?: string;
    tiers: ReferencePriceTier[];
    candidates?: ReferencePricingCandidate[];
};

export type AdminChannelKeyView = {
    id: string;
    channelId: string;
    name: string;
    maskedKey: string;
    status: "active" | "disabled" | "auto_disabled" | string;
    disabledReason?: string;
    disabledAt?: string;
    coolingRemainingSeconds: number;
    lastCheckedAt?: string;
    lastProbeOk: boolean;
    lastProbeLatencyMs: number;
    lastError?: string;
    sortOrder: number;
    createdAt: string;
    updatedAt: string;
};

export type ChannelKeyPoolSummary = {
    totalKeys: number;
    activeKeys: number;
    healthyKeys: number;
    coolingKeys: number;
    autoDisabledKeys: number;
    disabledKeys: number;
    lastCheckedAt?: string;
};

type ChannelKeyPoolResponse = {
    channelId: string;
    keySelectionMode: "round_robin" | "random" | string;
    summary: ChannelKeyPoolSummary;
    keys: AdminChannelKeyView[];
};

type ChannelMonitorRunSummary = {
    mode: string;
    channelsCount: number;
    probedKeys: number;
    recoveredKeys: number;
    disabledKeys: number;
    finishedAt: string;
};

export async function fetchAdminRoutePolicy(signal?: AbortSignal): Promise<AdminRoutePolicy> {
    const res = await apiGet<{ policy: AdminRoutePolicy }>("/api/admin/channels/route-policy", undefined, signal);
    return res.policy;
}

export async function saveAdminRoutePolicy(policy: AdminRoutePolicy): Promise<AdminRoutePolicy> {
    const res = await apiPut<{ policy: AdminRoutePolicy }>("/api/admin/channels/route-policy", policy);
    return res.policy;
}

export async function fetchAdminGenerationPolicy(signal?: AbortSignal): Promise<AdminGenerationPolicy> {
    const res = await apiGet<{ policy: AdminGenerationPolicy }>("/api/admin/generation-policy", undefined, signal);
    return res.policy;
}

export async function saveAdminGenerationPolicy(policy: AdminGenerationPolicy): Promise<AdminGenerationPolicy> {
    const res = await apiPut<{ policy: AdminGenerationPolicy }>("/api/admin/generation-policy", policy);
    return res.policy;
}

export async function lookupAdminReferencePricing(query: ReferencePricingQuery): Promise<ReferencePricingResult> {
    return apiPost<ReferencePricingResult>("/api/admin/channels/models/reference-pricing", query);
}

export async function fetchAdminChannelKeyPool(channelId: string, signal?: AbortSignal): Promise<ChannelKeyPoolResponse> {
    return apiGet<ChannelKeyPoolResponse>(`/api/admin/channels/${encodeURIComponent(channelId)}/keys`, undefined, signal);
}

export async function addAdminChannelKeys(
    channelId: string,
    payload: { name?: string; rawText?: string; apiKeys?: string[] },
): Promise<ChannelKeyPoolResponse> {
    return apiPost<ChannelKeyPoolResponse>(`/api/admin/channels/${encodeURIComponent(channelId)}/keys`, payload);
}

export async function updateAdminChannelKey(
    channelId: string,
    keyId: string,
    payload: { name?: string; status?: "active" | "disabled" },
): Promise<ChannelKeyPoolResponse> {
    return apiPatch<ChannelKeyPoolResponse>(
        `/api/admin/channels/${encodeURIComponent(channelId)}/keys/${encodeURIComponent(keyId)}`,
        payload,
    );
}

export async function deleteAdminChannelKey(channelId: string, keyId: string): Promise<ChannelKeyPoolResponse> {
    return apiDelete<ChannelKeyPoolResponse>(
        `/api/admin/channels/${encodeURIComponent(channelId)}/keys/${encodeURIComponent(keyId)}`,
    );
}

export async function recoverAdminChannelKeys(channelId: string): Promise<ChannelKeyPoolResponse> {
    return apiPost<ChannelKeyPoolResponse>(`/api/admin/channels/${encodeURIComponent(channelId)}/keys/recover`, {});
}

export async function probeAdminChannelKeys(channelId: string): Promise<ChannelKeyPoolResponse> {
    return apiPost<ChannelKeyPoolResponse>(`/api/admin/channels/${encodeURIComponent(channelId)}/probe`, {});
}

export async function runAdminChannelMonitor(mode: "probe" | "all"): Promise<ChannelMonitorRunSummary> {
    return apiPost<ChannelMonitorRunSummary>("/api/admin/channels/monitor/run", { mode });
}
