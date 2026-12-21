import type { PublicCatalogPriceTier } from "@/shared/types/model-contracts";
export type { PublicCatalogPriceTier } from "@/shared/types/model-contracts";
import { apiGet, apiPost } from "@/shared/api/client";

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

export async function fetchModelCatalog(capability?: string) {
    if (capability) {
        return apiPost<ModelCatalogResponse>("/api/v1/model-catalog", { capability });
    }
    return apiGet<ModelCatalogResponse>("/api/v1/model-catalog");
}
