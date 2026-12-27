import type { PublicCatalogModelTag, PublicCatalogPriceTier, PublicModelAvailability } from "@/shared/types/model-contracts";
export type { PublicCatalogModelTag, PublicCatalogPriceTier, PublicModelAvailability } from "@/shared/types/model-contracts";
import { apiGet, apiPost } from "@/shared/api/client";

export type PublicCatalogModel = {
    id: string;
    modelKey: string;
    channelLabel?: string;
    tags?: PublicCatalogModelTag[];
    description?: string;
    displayName?: string;
    sortOrder?: number;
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
    availability?: PublicModelAvailability;
    referenceVideoBilling?: boolean;
};

export type PublicCatalogChannel = {
    id: string;
    name: string;
    displayName: string;
    sortOrder: number;
    models: PublicCatalogModel[];
};

export type ModelCatalogResponse = {
    source: string;
    models: unknown[];
    channels: PublicCatalogChannel[];
    displayGroupOrder?: string[];
};

export async function fetchModelCatalog(capability?: string) {
    if (capability) {
        return apiPost<ModelCatalogResponse>("/api/v1/model-catalog", { capability });
    }
    return apiGet<ModelCatalogResponse>("/api/v1/model-catalog");
}
