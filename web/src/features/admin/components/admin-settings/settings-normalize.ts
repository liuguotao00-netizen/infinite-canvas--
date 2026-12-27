import { normalizeReferenceMediaTransport } from "@/features/admin/lib/media-transport";
import type {
    AdminBasicSettingsPayload,
    AdminChannelsListPayload,
    AdminModelChannel,
    AdminPrivateStorageSettings,
    AdminPublicSettings,
    AdminSmsAuthSetting,
    AdminStorageProvider,
} from "@/features/admin";

import {
    emptyBasicSettings,
    emptyPublicSettings,
    emptyS3StorageProvider,
    emptyStorageSettings,
} from "./settings-constants";
import { emptySmsAuth } from "./sms-auth-defaults";

/** 规范化公开设置子域（GET/POST /api/admin/settings/public）。 */
export function normalizePublicSetting(setting: Partial<AdminPublicSettings> = {}): AdminPublicSettings {
    return {
        ...emptyPublicSettings,
        modelChannel: {
            ...emptyPublicSettings.modelChannel,
            channels: setting.modelChannel?.channels || [],
            systemPrompt: setting.modelChannel?.systemPrompt || "",
            systemPrompts: {
                ...emptyPublicSettings.modelChannel.systemPrompts,
                image: setting.modelChannel?.systemPrompts?.image || "",
                video: setting.modelChannel?.systemPrompts?.video || "",
                text: setting.modelChannel?.systemPrompts?.text || "",
                workflow: setting.modelChannel?.systemPrompts?.workflow || "",
                workflowAgent: setting.modelChannel?.systemPrompts?.workflowAgent || "",
            },
        },
        auth: {
            allowRegister: setting.auth?.allowRegister !== false,
            sms: { enabled: setting.auth?.sms?.enabled === true },
            legal: {
                termsUrl: setting.auth?.legal?.termsUrl || "",
                privacyUrl: setting.auth?.legal?.privacyUrl || "",
            },
        },
        ...(setting.features ? { features: setting.features } : {}),
    };
}

/** 规范化基础设置子域（GET/POST /api/admin/settings/basic）。 */
export function normalizeBasicSettings(setting: Partial<AdminBasicSettingsPayload> = {}): AdminBasicSettingsPayload {
    return {
        auth: {
            allowRegister: setting.auth?.allowRegister !== false,
            sms: { enabled: setting.auth?.sms?.enabled === true },
            legal: {
                termsUrl: setting.auth?.legal?.termsUrl || "",
                privacyUrl: setting.auth?.legal?.privacyUrl || "",
            },
        },
        apiLog: {
            cleanup: {
                enabled: setting.apiLog?.cleanup?.enabled === true,
                retentionDays: Number(setting.apiLog?.cleanup?.retentionDays) || emptyBasicSettings.apiLog.cleanup.retentionDays,
                cron: setting.apiLog?.cleanup?.cron || emptyBasicSettings.apiLog.cleanup.cron,
            },
        },
    };
}

/** 规范化存储设置子域（GET/POST /api/admin/settings/storage）。 */
export function normalizeStorageSettings(setting: Partial<AdminPrivateStorageSettings> = {}): AdminPrivateStorageSettings {
    const rawCapacityLimit = Number(setting.capacityLimitBytes);
    return {
        mode: setting.mode || emptyStorageSettings.mode,
        serverPublicBaseUrl: setting.serverPublicBaseUrl?.trim() || "",
        allowPrivateProxy: setting.allowPrivateProxy === true,
        localOffloadBudgetBytes: Number(setting.localOffloadBudgetBytes) || 0,
        offloadEnabled: setting.offloadEnabled !== false,
        providers: (setting.providers || []).map(normalizeStorageProvider).filter((item) => item.type === "s3"),
        capacityCheck: {
            enabled: setting.capacityCheck?.enabled === true,
            cron: setting.capacityCheck?.cron || emptyStorageSettings.capacityCheck.cron,
        },
        capacityLimitBytes: Number.isFinite(rawCapacityLimit) && rawCapacityLimit > 0 ? rawCapacityLimit : 0,
    };
}

export function normalizeStorageProvider(item: Partial<AdminStorageProvider> = {}): AdminStorageProvider {
    const vendor = (item.vendor || "").trim().toLowerCase();
    const rawRegion = (item.region || "").trim();
    const region = rawRegion || (vendor === "volcengine" || vendor === "tencent" || vendor === "qiniu" ? "" : "auto");
    return {
        ...emptyS3StorageProvider,
        id: item.id || "",
        name: item.name || "",
        vendor: item.vendor || "",
        type: "s3",
        endpoint: item.endpoint || "",
        region,
        bucket: item.bucket || "",
        bucketInHost: item.bucketInHost === true,
        accessKeyId: item.accessKeyId || "",
        secretAccessKey: item.secretAccessKey || "",
        sessionToken: item.sessionToken || "",
        ...(item.clearSessionToken === true ? { clearSessionToken: true } : {}),
        s3Preset: item.s3Preset || "custom",
        pathStyle: item.pathStyle === true,
        pathPrefix: item.pathPrefix?.trim() || emptyS3StorageProvider.pathPrefix,
        enabled: item.enabled !== false,
        ownerUserId: item.ownerUserId || "",
        capacityBytes: Number(item.capacityBytes) || 0,
        capacityCheckedAt: item.capacityCheckedAt || "",
        capacityExceeded: item.capacityExceeded === true,
        testTicket: item.testTicket || "",
        hasSecretAccessKey: item.hasSecretAccessKey === true,
        hasSessionToken: item.hasSessionToken === true,
    };
}

export function normalizeChannel(item: Partial<AdminModelChannel> = {}): AdminModelChannel {
    return {
        id: item.id || "",
        apiFormat: item.apiFormat === "gemini" ? "gemini" : "openai",
        name: item.name || "",
        baseUrl: item.baseUrl || "",
        apiKey: item.apiKey || "",
        ...(typeof item.hasApiKey === "boolean" ? { hasApiKey: item.hasApiKey } : {}),
        uploadApiKey: item.uploadApiKey || "",
        models: item.models || [],
        inventoryModelCount:
            typeof item.inventoryModelCount === "number" && Number.isFinite(item.inventoryModelCount)
                ? item.inventoryModelCount
                : undefined,
        enabledModelCount:
            typeof item.enabledModelCount === "number" && Number.isFinite(item.enabledModelCount)
                ? item.enabledModelCount
                : undefined,
        timeout: Math.max(1, Number(item.timeout) || 600),
        enabled: item.enabled !== false,
        remark: item.remark || "",
        bridgeId: item.bridgeId || "",
        ...(typeof item.hasUploadApiKey === "boolean" ? { hasUploadApiKey: item.hasUploadApiKey } : {}),
        ...(typeof item.sortOrder === "number" ? { sortOrder: item.sortOrder } : {}),
        ...(item.createdAt ? { createdAt: item.createdAt } : {}),
        ...(item.updatedAt ? { updatedAt: item.updatedAt } : {}),
        mediaTransport: normalizeReferenceMediaTransport(item.mediaTransport),
    };
}

/** 规范化渠道列表响应（GET /api/admin/channels）。 */
export function normalizeChannelSettings(setting: Partial<AdminChannelsListPayload> = {}): AdminChannelsListPayload {
    return {
        channels: (setting.channels || []).map(normalizeChannel),
    };
}

export function collectChannelModels(channels: AdminModelChannel[]) {
    return Array.from(new Set(channels.filter((channel) => channel.enabled).flatMap((channel) => channel.models || []).filter(Boolean)));
}

export function getJsonError(value: string) {
    try {
        JSON.parse(value);
        return "";
    } catch (error) {
        return error instanceof Error ? error.message : "JSON 格式不正确";
    }
}

const DEFAULT_TENCENT_SMS_REGION = "ap-guangzhou";

function normalizeVendor(vendor: Partial<AdminSmsAuthSetting["aliyun"]> = {}, defaultRegion = "") {
    const region = (vendor.region || "").trim() || defaultRegion;
    return {
        accessKeyId: vendor.accessKeyId || "",
        accessKeySecret: vendor.accessKeySecret || "",
        ...(typeof vendor.hasAccessKeySecret === "boolean" ? { hasAccessKeySecret: vendor.hasAccessKeySecret } : {}),
        region,
        sdkAppId: vendor.sdkAppId || "",
        signName: vendor.signName || "",
        templates: {
            login: vendor.templates?.login || "",
            register: vendor.templates?.register || "",
            resetPassword: vendor.templates?.resetPassword || "",
            bind: vendor.templates?.bind || "",
        },
    };
}

/** 短信专用保存接口返回时会隐藏 accessKeySecret，用提交前的草稿补回展示用密钥，同时保留服务端 region 与 hasAccessKeySecret。 */
export function mergeSmsAuthAfterSave(draft: AdminSmsAuthSetting, saved: AdminSmsAuthSetting): AdminSmsAuthSetting {
    const normalizedDraft = normalizeAdminSmsAuth(draft);
    const normalizedSaved = normalizeAdminSmsAuth(saved);
    const mergeVendor = (key: "aliyun" | "tencent") => {
        const fromDraft = normalizedDraft[key];
        const fromServer = normalizedSaved[key];
        const secret = fromDraft.accessKeySecret?.trim() || fromServer.accessKeySecret || "";
        const region = fromServer.region?.trim() || fromDraft.region?.trim() || "";
        const hasAccessKeySecret =
            typeof fromServer.hasAccessKeySecret === "boolean"
                ? fromServer.hasAccessKeySecret
                : secret
                  ? true
                  : fromDraft.hasAccessKeySecret;
        return {
            ...fromServer,
            ...fromDraft,
            region,
            accessKeySecret: secret,
            ...(typeof hasAccessKeySecret === "boolean" ? { hasAccessKeySecret } : {}),
        };
    };
    return normalizeAdminSmsAuth({
        ...normalizedSaved,
        ...normalizedDraft,
        aliyun: mergeVendor("aliyun"),
        tencent: mergeVendor("tencent"),
    });
}

export function normalizeAdminSmsAuth(setting: Partial<AdminSmsAuthSetting> | undefined): AdminSmsAuthSetting {
    const defaults = emptySmsAuth();
    const provider = setting?.provider === "tencent" ? "tencent" : "aliyun";
    const tencentHasIdentity = Boolean(setting?.tencent?.accessKeyId?.trim() || setting?.tencent?.sdkAppId?.trim());
    return {
        ...defaults,
        ...setting,
        provider,
        codeTtlSeconds: Number(setting?.codeTtlSeconds) || defaults.codeTtlSeconds,
        sendIntervalSeconds: Number(setting?.sendIntervalSeconds) || defaults.sendIntervalSeconds,
        phoneHourlyLimit: Number(setting?.phoneHourlyLimit) || defaults.phoneHourlyLimit,
        phoneDailyLimit: Number(setting?.phoneDailyLimit) || defaults.phoneDailyLimit,
        ipHourlyLimit: Number(setting?.ipHourlyLimit) || defaults.ipHourlyLimit,
        ipDailyLimit: Number(setting?.ipDailyLimit) || defaults.ipDailyLimit,
        globalDailyLimit: Number(setting?.globalDailyLimit) || defaults.globalDailyLimit,
        phoneBlacklist: (setting?.phoneBlacklist || []).map((item) => String(item).trim()).filter(Boolean),
        ipBlacklist: (setting?.ipBlacklist || []).map((item) => String(item).trim()).filter(Boolean),
        aliyun: normalizeVendor(setting?.aliyun),
        tencent: normalizeVendor(setting?.tencent, tencentHasIdentity ? DEFAULT_TENCENT_SMS_REGION : ""),
    };
}
