/** 前台公开设置投影类型（shared 层，供工作台/运行时/管理端共享，避免 feature 间类型反向依赖）。 */
export type ChannelAPIFormat = "openai" | "gemini";

type PublicModelCostInfo = {
    model: string;
    capability: string;
    protocol?: string;
    capabilityConfig?: Record<string, unknown>;
    logicalPriceTiers?: import("@/shared/api/model-catalog").PublicCatalogPriceTier[];
    displayPrice?: number;
    priceLabel?: string;
    available?: boolean;
    displayName?: string;
    channelLabel?: string;
    tags?: import("@/shared/types/model-contracts").PublicCatalogModelTag[];
    description?: string;
    sortOrder?: number;
    icon?: string;
    availability?: import("@/shared/types/model-contracts").PublicModelAvailability;
    referenceVideoBilling?: boolean;
};

type AdminPublicModelChannelInfo = {
    id: string;
    name: string;
    baseUrl: string;
    models: string[];
    modelCosts?: PublicModelCostInfo[];
    timeout: number;
    enabled: boolean;
    remark: string;
};

type AdminPublicModelChannelSettings = {
    channels: AdminPublicModelChannelInfo[];
    displayGroupOrder?: string[];
    systemPrompt: string;
    systemPrompts: {
        image: string;
        video: string;
        text: string;
        workflow: string;
        workflowAgent: string;
    };
};

export type AdminSiteHomeBanner = {
    imageUrl: string;
    videoUrl: string;
    linkUrl: string;
    alt: string;
    enabled: boolean;
};

export type AdminPublicSiteSettings = {
    homeBanners: AdminSiteHomeBanner[];
};

/** 管理端公开设置子域（GET/POST /api/admin/settings/public）纯粹 4 键 DTO（不含前台只读 generationPolicy）。 */
export type AdminPublicSettings = {
    modelChannel: AdminPublicModelChannelSettings;
    auth: {
        allowRegister: boolean;
        sms: { enabled: boolean };
        legal: { termsUrl: string; privacyUrl: string };
    };
    site?: AdminPublicSiteSettings;
    features?: {
        creditsEnabled: boolean;
        frontendModelsEnabled?: boolean;
        pluginCenterEnabled?: boolean;
        systemPluginsVisibleToUsers?: boolean;
        localBridgeEnabled?: boolean;
    };
};

/** 前台公开设置（GET /api/settings）完整 5 键投影（在管理端 4 键基础上追加只读 generationPolicy）。 */
export type PublicSettings = AdminPublicSettings & {
    site: AdminPublicSiteSettings;
    /** 生成前置策略只读公开投影（服务端真相源，用于前端对齐参考图压缩与上传阈值）。 */
    generationPolicy?: {
        imageCompressEnabled: boolean;
    };
};
