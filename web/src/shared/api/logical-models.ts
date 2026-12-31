import type { OptionConstraint, ModelRequestIntent, LogicalModelQuote, ModelQuoteRequest, VideoDraftCapability } from "@/shared/types/model-contracts";
export type { OptionConstraint, ModelRequestIntent, LogicalModelQuote } from "@/shared/types/model-contracts";
import type { WorkflowFieldMapping } from "@/shared/lib/workflow-fields";

import { apiGet, apiPost, apiPatch, apiDelete } from "@/shared/api/client";

/** 逻辑模型投影的脱敏工作流能力契约（仅含 kind 与已启用字段，不含 workflowJson）。 */
export type PublicWorkflowCapability = {
    kind?: "workflow" | "app" | string;
    fields?: WorkflowFieldMapping[];
};

type InputConstraint = { min: number; max: number };

type CapabilityImageSize = {
    defaultTier?: string;
    parameter?: "size" | "aspect_ratio";
    allowCustom?: boolean;
    presets?: Array<{ tier?: string; ratio?: string; size: string; width?: number; height?: number }>;
};

export type CapabilitySpec = {
    imageParameters?: import("@/shared/types/image-capability").ImageParameter[];
    version: number;
    capability: "text" | "image" | "video" | "audio";
    operations?: string[];
    inputs?: Record<string, InputConstraint>;
    options?: Record<string, OptionConstraint>;
    imageSize?: CapabilityImageSize;
};


type PublicLogicalModelPriceTier = {
    selector: Record<string, string>;
    videoSeconds?: number;
    imagePricing?: LogicalImagePricing | null;
    billingMode?: string;
    priceCurrency?: string;
    unitPriceMicrocredits?: number;
    priceCredits?: string;
    inputTokenPriceMicrocredits?: number;
    inputPriceCredits?: string;
    outputTokenPriceMicrocredits?: number;
    outputPriceCredits?: string;
    cachedTokenPriceMicrocredits?: number;
    cachedPriceCredits?: string;
    cacheWriteTokenPriceMicrocredits?: number;
    cacheWritePriceCredits?: string;
};



type LogicalImagePriceTier = {
    maxPixels: number;
    unitPriceMicrocredits: number;
};

export type LogicalImagePricing = {
    inputPriceMicrocredits: number;
    freeInputImages: number;
    outputTiers: LogicalImagePriceTier[];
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
    pricingMode?: string;
    billingMode?: string;
    unitPriceMicrocredits?: number;
    inputPriceMicrocredits?: number;
    outputPriceMicrocredits?: number;
    cachedPriceMicrocredits?: number;
    cacheWritePriceMicrocredits?: number;
    referenceVideoBilling?: boolean;
    referenceVideoUnitPriceMicrocredits?: number;
    referenceVideoOutputTokenPriceMicrocredits?: number;
    imagePricing?: LogicalImagePricing | null;
    priceTiers?: PublicLogicalModelPriceTier[];
    capabilitySpec?: CapabilitySpec;
    capabilityProfiles?: CapabilitySpec[];
    defaultOptions?: Record<string, unknown>;
    displayPrice?: number;
    priceLabel?: string;
    available: boolean;
    thinkingLevels?: string[];
    thinkingDefault?: string;
    supportsThinking?: boolean;
    /** 视频逻辑模型当前可用供应线路聚合后的样片预览/成片能力。 */
    videoDraft?: VideoDraftCapability;
    /** 工作流逻辑模型主活跃路线投影出的统一协议标识（如 `"workflow"`）。 */
    protocol?: string;
    /** 工作流逻辑模型主活跃路线投影出的脱敏字段契约（零 `workflowJson`）。 */
    workflow?: PublicWorkflowCapability;
};

type AdminLogicalRoute = {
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
    referenceVideoBilling?: boolean;
    referenceVideoUnitPriceMicrocredits?: number;
    referenceVideoOutputTokenPriceMicrocredits?: number;
    imagePricing?: LogicalImagePricing | null;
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

function normalizeAdminLogicalModel(model: AdminLogicalModel): AdminLogicalModel {
    return {
        ...model,
        pricePolicy: model.pricePolicy === "channel" ? "channel" : "unified",
        priceTiers: Array.isArray(model.priceTiers) ? model.priceTiers : [],
        capabilityProfiles: Array.isArray(model.capabilityProfiles) ? model.capabilityProfiles : [],
        defaultOptions: model.defaultOptions && typeof model.defaultOptions === "object" ? model.defaultOptions : {},
        routes: Array.isArray(model.routes) ? model.routes : [],
    };
}

export async function fetchPublicLogicalModels() {
    return apiGet<{ models: PublicLogicalModel[] }>("/api/v1/models", undefined);
}

async function quoteLogicalModel(logicalModelId: string, intent: ModelRequestIntent, signal?: AbortSignal) {
    return apiPost<{ quote: LogicalModelQuote }>(`/api/v1/models/${encodeURIComponent(logicalModelId)}/quote`, intent, signal);
}

export async function listAdminLogicalModels(signal?: AbortSignal) {
    const res = await apiGet<{ models: AdminLogicalModel[] }>("/api/admin/logical-models", undefined, signal);
    return { models: (res.models || []).map(normalizeAdminLogicalModel) };
}

export async function createAdminLogicalModel(input: LogicalModelMutation) {
    const res = await apiPost<{ model: AdminLogicalModel }>("/api/admin/logical-models", input);
    return { model: normalizeAdminLogicalModel(res.model) };
}

export async function updateAdminLogicalModel(id: string, input: LogicalModelMutation) {
    const res = await apiPatch<{ model: AdminLogicalModel }>(`/api/admin/logical-models/${encodeURIComponent(id)}`, input);
    return { model: normalizeAdminLogicalModel(res.model) };
}

export async function deleteAdminLogicalModel(id: string) {
    return apiDelete<{ ok: boolean }>(`/api/admin/logical-models/${encodeURIComponent(id)}`);
}

export async function simulateAdminLogicalModel(id: string, intent: ModelRequestIntent) {
    return apiPost<RouteSimulationResult>(`/api/admin/logical-models/${encodeURIComponent(id)}/simulate`, intent);
}

export async function quoteModel(request: ModelQuoteRequest, signal?: AbortSignal) {
    if (request.logicalModelId) return quoteLogicalModel(request.logicalModelId, request.intent, signal);
    if (!request.channelId || !request.modelKey) return Promise.reject(new Error("请选择需要报价的系统模型"));
    return apiPost<{ quote: LogicalModelQuote }>(
        "/api/v1/model-catalog/quote",
        { channelId: request.channelId, modelKey: request.modelKey, intent: request.intent },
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