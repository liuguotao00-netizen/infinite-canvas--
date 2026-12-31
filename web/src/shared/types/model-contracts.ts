// 模型目录与计费跨层共享契约类型，避免 shared 反向依赖 features。
export type PublicCatalogTokenPriceRule = {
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

export type PublicCatalogImagePriceTier = {
    maxPixels: number;
    unitPriceMicrocredits: number;
};

export type PublicCatalogImagePricing = {
    inputPriceMicrocredits: number;
    freeInputImages: number;
    outputTiers: PublicCatalogImagePriceTier[];
};

export type PublicModelAvailabilityDay = {
    day: string;
    rate: number | null;
    sampleCount: number;
    dataState: "ready" | "insufficient" | "no_data" | string;
};

export type PublicModelAvailability = {
    rate24h: number | null;
    sampleCount24h: number;
    trend7d: PublicModelAvailabilityDay[];
    recentResults: boolean[];
    dataState: "ready" | "insufficient" | "no_data" | string;
    computedAt: string;
    dataThrough?: string;
};

export type PublicCatalogModelTag = {
    id?: string;
    text: string;
    color: string;
};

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
    referenceVideoUnitPriceMicrocredits?: number;
    referenceVideoOutputTokenPriceMicrocredits?: number;
    tokenPriceRules?: PublicCatalogTokenPriceRule[];
    imagePricing?: PublicCatalogImagePricing | null;
};

export type OptionConstraint = { values?: unknown[]; min?: number; max?: number; step?: number };

export type VideoDraftRequest = {
    create?: boolean;
    taskId?: string;
};

export type ModelRequestIntent = {
    capability: string;
    operation?: string;
    inputs?: Record<string, number>;
    options?: Record<string, unknown>;
    videoDraft?: VideoDraftRequest;
    referenceVideoDurationsMs?: number[];
};

export type LogicalModelQuote = {
    channelId?: string;
    modelKey?: string;
    tierId?: string;
    priceVersion?: number;
    /** 售价策略来源与逻辑模型版本：统一价不暴露实际供应线路但必须冻结逻辑模型及修订版本。 */
    pricePolicy?: "channel" | "unified";
    logicalModelId?: string;
    logicalModelRevisionId?: string;
    logicalModelCode?: string;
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

export type CatalogVideoModeLimit = {
    maxImages?: number;
    inputRoles?: string[];
    ratios?: string[];
};

export type VideoDraftCapability = {
    resolution?: string;
    finalResolutions?: string[];
    referenceOnly?: boolean;
};

export type CatalogVideoCapability = {
    ratios?: string[];
    resolutions?: string[];
    operations?: string[];
    defaultOperation?: string;
    defaultRatio?: string;
    defaultResolution?: string;
    durationSupported?: boolean;
    duration?: {
        selection?: string;
        values?: number[];
        min?: number;
        max?: number;
        default?: number;
        step?: number;
    };
    references?: {
        promptMaxChars?: number;
        minImages?: number;
        maxImages?: number;
        maxVideos?: number;
        maxAudios?: number;
        maxImageBytes?: number;
        maxVideoBytes?: number;
        maxAudioBytes?: number;
        maxTotalVideoDurationSeconds?: number;
        maxTotalAudioDurationSeconds?: number;
    };
    generateAudio?: { supported?: boolean; default?: boolean };
    watermark?: { supported?: boolean; default?: boolean };
    promptExtend?: { supported?: boolean; default?: boolean };
    cameraFixed?: { supported?: boolean; default?: boolean };
    returnLastFrame?: { supported?: boolean; default?: boolean };
    outputFormat?: { supported?: boolean; values?: string[]; default?: string };
    modeLimits?: Record<string, CatalogVideoModeLimit>;
    draft?: VideoDraftCapability | null;
    processing?: {
        fpsPolicy?: string;
        fpsOptions?: number[];
        maxSourceSeconds?: number;
    } | null;
};
