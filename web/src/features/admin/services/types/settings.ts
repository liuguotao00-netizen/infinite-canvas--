export type { AdminPublicSettings, AdminPublicSiteSettings, AdminSiteHomeBanner, ChannelAPIFormat } from "@/shared/types/public-settings";
import type { AdminPublicSettings, AdminSiteHomeBanner, ChannelAPIFormat } from "@/shared/types/public-settings";

export type AdminReferenceMediaTransport = {
    image?: string;
    video?: string;
    audio?: string;
};

export type AdminModelChannel = {
    id: string;
    /** 模型目录格式（影策同构） */
    apiFormat?: ChannelAPIFormat;
    name: string;
    baseUrl: string;
    apiKey: string;
    models: string[];
    mediaTransport?: AdminReferenceMediaTransport;
    retiredModels?: string[];
    /** channel_models 库存总数（管理端统计，含停用） */
    inventoryModelCount?: number;
    /** channel_models 已启用数 */
    enabledModelCount?: number;
    timeout: number;
    enabled: boolean;
    remark: string;
};

type AdminSmsTemplateSetting = {
    login: string;
    register: string;
    resetPassword: string;
    bind: string;
};

export type AdminSmsVendorSetting = {
    accessKeyId: string;
    accessKeySecret: string;
    region: string;
    sdkAppId: string;
    signName: string;
    templates: AdminSmsTemplateSetting;
};

export type AdminSmsAuthSetting = {
    provider: "aliyun" | "tencent" | "";
    codeTtlSeconds: number;
    sendIntervalSeconds: number;
    phoneHourlyLimit: number;
    phoneDailyLimit: number;
    ipHourlyLimit: number;
    ipDailyLimit: number;
    globalDailyLimit: number;
    phoneBlacklist: string[];
    ipBlacklist: string[];
    aliyun: AdminSmsVendorSetting;
    tencent: AdminSmsVendorSetting;
};

export type AdminStorageProvider = {
    id: string;
    name: string;
    vendor?: string;
    type: "s3";
    endpoint: string;
    region: string;
    bucket: string;
    bucketInHost: boolean;
    accessKeyId: string;
    secretAccessKey: string;
    sessionToken?: string;
    s3Preset?: string;
    pathStyle?: boolean;
    pathPrefix: string;
    enabled: boolean;
    ownerUserId: string;
    capacityBytes: number;
    capacityCheckedAt: string;
    capacityExceeded: boolean;
    testTicket?: string;
    hasSecretAccessKey?: boolean;
    hasSessionToken?: boolean;
};

type AdminPrivateSettings = {
    channels: AdminModelChannel[];
    apiLog: {
        cleanup: {
            enabled: boolean;
            retentionDays: number;
            cron: string;
        };
    };
    auth: {
        sms: AdminSmsAuthSetting;
    };
    storage: {
        mode: string;
        serverPublicBaseUrl: string;
        allowPrivateProxy: boolean;
        localOffloadBudgetBytes: number;
        offloadEnabled: boolean;
        providers: AdminStorageProvider[];
        capacityCheck: {
            enabled: boolean;
            cron: string;
        };
        capacityLimitBytes: number;
    };
    runtime: AdminRuntimePolicy;
    payment: {
        defaultCurrency?: string;
        usdCnyRate?: string;
        membership?: { salesEnabled?: boolean };
        storage?: { salesEnabled?: boolean };
    };
};

export type AdminSettings = {
    public: AdminPublicSettings;
    private: AdminPrivateSettings;
};

export type AdminSmsSettingsSavePayload = {
    enabled: boolean;
    sms: AdminSmsAuthSetting;
};

export type AdminSiteSettingPayload = {
    homeBanners?: AdminSiteHomeBanner[];
};



export type StorageCapacityResult = {
    bytes: number;
    limitBytes: number;
    overLimit: boolean;
    checkedAt: string;
    providerName: string;
};

export type StorageConnectionTestResult = {
    ok: boolean;
    message: string;
    testTicket?: string;
};

type AdminRuntimeResourcePolicy = {
    resourceUploadMB: number;
    generatedFileMB: number;
    dailyUploadMB: number;
    storedFileGB: number;
    structuredDataMB: number;
    taskDataGB: number;
    assetCount: number;
    canvasCount: number;
    taskCount: number;
    apiCallLogCount: number;
    recycleBinRetentionDays: number;
    agentHistoryMB: number;
    agentHistoryGlobalMB: number;
};

type AdminRuntimeStoragePolicy = {
    transferTimeoutSeconds: number;
    accessURLTTLSeconds: number;
    providerAccessURLTTLSeconds: number;
    nonSeekableBufferMB: number;
    errorBodyKB: number;
};

export type AdminRuntimePolicy = {
    resource: AdminRuntimeResourcePolicy;
    storage: AdminRuntimeStoragePolicy;
};
