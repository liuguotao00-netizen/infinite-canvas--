import { apiGet, apiPost } from "@/services/api/request";
import { AUTH_TOKEN_KEY } from "@/services/api/auth";
import { useUserStore } from "@/stores/use-user-store";

export type PublicCatalogPriceTier = {
    id: string;
    selector?: Record<string, string>;
    billingMode: string;
    priceCurrency: string;
    unitPriceMicrocredits: number;
    inputTokenPriceMicrocredits?: number;
    outputTokenPriceMicrocredits?: number;
    cachedTokenPriceMicrocredits?: number;
    cacheWriteTokenPriceMicrocredits?: number;
};

export type PublicCatalogModel = {
    id: string;
    modelKey: string;
    channelLabel?: string;
    displayName?: string;
    icon?: string;
    capability: string;
    protocol: string;
    capabilityConfig?: Record<string, unknown>;
    defaultOptions?: Record<string, string>;
    priceTiers: PublicCatalogPriceTier[];
    pricingMode: string;
    displayPrice?: number;
    priceLabel: string;
    available: boolean;
};

export type PublicCatalogChannel = {
    id: string;
    name: string;
    displayName: string;
    sortOrder: number;
    apiFormat?: "openai" | "gemini" | string;
    models: PublicCatalogModel[];
};

export type ModelCatalogResponse = {
    source: string;
    models: unknown[];
    channels: PublicCatalogChannel[];
};

function resolveToken(token?: string) {
    return token || useUserStore.getState().token || (typeof localStorage !== "undefined" ? localStorage.getItem(AUTH_TOKEN_KEY) : "") || "";
}

export async function fetchModelCatalog(token?: string, capability?: string) {
    const auth = resolveToken(token);
    if (!auth) {
        return { source: "system", models: [], channels: [] } satisfies ModelCatalogResponse;
    }
    if (capability) {
        return apiPost<ModelCatalogResponse>("/api/v1/model-catalog", { capability }, auth);
    }
    return apiGet<ModelCatalogResponse>("/api/v1/model-catalog", undefined, auth);
}
