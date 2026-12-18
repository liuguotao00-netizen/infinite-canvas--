export type ImageOutputTierForm = {
    maxPixels: number;
    unitPrice: number;
};

export type TokenRuleForm = {
    enabled?: boolean;
    weekdays: number[];
    start: string;
    end: string;
    minInputTokens: number;
    maxInputTokens: number;
    inputTokenPrice: number;
    outputTokenPrice: number;
    cachedTokenPrice: number;
    cacheWriteTokenPrice: number;
};

export type TierForm = {
    id?: string;
    name: string;
    selector?: Record<string, string>;
    providerModelKey?: string;
    billingMode: string;
    unitPrice: number;
    inputTokenPrice?: number;
    outputTokenPrice?: number;
    cachedTokenPrice?: number;
    cacheWriteTokenPrice?: number;
    referenceVideoUnitPrice?: number;
    referenceVideoOutputTokenPrice?: number;
    imageInputPrice?: number;
    imageFreeInputs?: number;
    imageOutputTiers?: ImageOutputTierForm[];
    costImageOutputTiers?: ImageOutputTierForm[];
    costUnitPrice?: number;
    costInputTokenPrice?: number;
    costOutputTokenPrice?: number;
    costCachedTokenPrice?: number;
    costCacheWriteTokenPrice?: number;
    costReferenceVideoUnitPrice?: number;
    costReferenceVideoOutputTokenPrice?: number;
    costImageInputPrice?: number;
    costConfigured?: boolean;
    tokenPriceRulesEnabled?: boolean;
    tokenPriceRules?: TokenRuleForm[];
    enabled: boolean;
    priceConfigured: boolean;
};

export type ChannelModelTagForm = {
    id?: string;
    label: string;
};

export type EditorForm = {
    channelId?: string;
    modelKey?: string;
    displayName: string;
    description?: string;
    providerModelKey?: string;
    channelLabel?: string;
    icon?: string;
    sortOrder?: number;
    tagLabels: string[];
    tagColor?: string;
    capability: string;
    protocol: string;
    protocolRelease?: string;
    enabled: boolean;
    referenceVideoBilling?: boolean;
    priceCurrency: string;
    billingMode: string;
    capabilityConfigText: string;
    tiers: TierForm[];
};