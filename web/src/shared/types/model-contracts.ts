// 模型目录与计费跨层共享契约类型，避免 shared 反向依赖 features。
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

export type OptionConstraint = { values?: unknown[]; min?: number; max?: number; step?: number };

export type ModelRequestIntent = {
    capability: string;
    operation?: string;
    inputs?: Record<string, number>;
    options?: Record<string, unknown>;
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
    channelId?: string;
    modelKey?: string;
    logicalModelId?: string;
    intent: ModelRequestIntent;
};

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
