export type { AdminPublicSettings, AdminPublicSiteSettings, AdminSiteHomeBanner, ChannelAPIFormat } from "@/shared/types/public-settings";
import type { AdminPublicSettings, AdminSiteHomeBanner, ChannelAPIFormat } from "@/shared/types/public-settings";
import type { ChannelKeyPoolSummary } from "../gateway-policy";

export type AdminReferenceMediaTransport = {
    image?: string;
    video?: string;
    audio?: string;
};

export type AdminModelChannel = {
    id: string;
    /** 模型目录格式 */
    apiFormat?: ChannelAPIFormat;
    name: string;
    baseUrl: string;
    apiKey: string;
    /** 服务端脱敏回显标记：已有密钥且未重新输入时用于展示“已保存”状态 */
    hasApiKey?: boolean;
    /** 多 Key 池分发模式（round_robin / random） */
    keySelectionMode?: "round_robin" | "random" | string;
    /** 渠道密钥池健康汇总（复用 gateway-policy.ts 单源类型） */
    keyPool?: ChannelKeyPoolSummary;
    /** 上传专用 API Key（写入态，服务端永不回显明文） */
    uploadApiKey?: string;
    models: string[];
    mediaTransport?: AdminReferenceMediaTransport;
    /** channel_models 库存总数（管理端统计，含停用） */
    inventoryModelCount?: number;
    /** channel_models 已启用数 */
    enabledModelCount?: number;
    timeout: number;
    enabled: boolean;
    remark: string;
    bridgeId?: string;
    hasUploadApiKey?: boolean;
    sortOrder?: number;
    createdAt?: string;
    updatedAt?: string;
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
    /** 后端脱敏回显标记：已有密钥时为 true，未配置密钥时为 false。 */
    hasAccessKeySecret?: boolean;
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
    /** 仅用于保存/测试请求显式清空已保存的 STS 临时令牌（切回永久 AK/SK）。 */
    clearSessionToken?: boolean;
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

export type AdminPublicAuthSettings = AdminPublicSettings["auth"];

export type AdminApiLogSettings = {
    cleanup: {
        enabled: boolean;
        retentionDays: number;
        cron: string;
    };
};

export type AdminPrivateStorageSettings = {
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

export type AdminPrivatePaymentSettings = {
    defaultCurrency?: string;
    usdCnyRate?: string;
    membership?: { salesEnabled?: boolean };
    storage?: { salesEnabled?: boolean };
};

/** GET/POST /api/admin/settings/basic 最小子域 DTO。 */
export type AdminBasicSettingsPayload = {
    auth: AdminPublicAuthSettings;
    apiLog: AdminApiLogSettings;
};

/** GET/POST /api/admin/settings/sms 最小子域 DTO。 */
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
    agentStepMaxOutputTokens?: number;
    agentStepTimeoutSeconds?: number;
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
