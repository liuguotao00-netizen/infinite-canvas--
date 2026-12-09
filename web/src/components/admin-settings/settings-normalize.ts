import { isWorkflowProtocol } from "@/lib/model-channel";
import type { AdminModelChannel, AdminSettings, AdminStorageProvider } from "@/services/api/admin";

import type { AdminSmsAuthSetting } from "@/services/api/admin";

import { emptySmsAuth } from "./sms-auth-defaults";
import { emptyS3StorageProvider, emptySettings, emptyWebDAVStorageProvider, type EditorMode } from "./settings-constants";

export type SettingsTabKey = "public" | "private";

export function normalizeSettings(settings: Partial<AdminSettings> = {}): AdminSettings {
    const privateSetting = normalizePrivateSetting(settings.private);
    return {
        public: {
            ...normalizePublicSetting(settings.public),
        },
        private: privateSetting,
    };
}

export function normalizePublicSetting(setting: Partial<AdminSettings["public"]> = {}): AdminSettings["public"] {
    return {
        ...emptySettings.public,
        modelChannel: {
            ...emptySettings.public.modelChannel,
            ...(setting.modelChannel || {}),
            availableModels: setting.modelChannel?.availableModels || [],
            availableWorkflows: setting.modelChannel?.availableWorkflows || [],
            modelCosts: normalizeModelCosts(setting.modelChannel?.modelCosts || []),
            channels: setting.modelChannel?.channels || [],
            defaultAudioModel: setting.modelChannel?.defaultAudioModel || "",
            streamImages: setting.modelChannel?.streamImages === true,
            responseFormatB64Json: setting.modelChannel?.responseFormatB64Json === true,
            codexCli: setting.modelChannel?.codexCli === true,
            videoGenerateAudio: setting.modelChannel?.videoGenerateAudio !== false,
            canvasImageCount: normalizeCanvasImageCount(setting.modelChannel?.canvasImageCount),
            nodeRegenerateBehavior: setting.modelChannel?.nodeRegenerateBehavior === "overwrite" ? "overwrite" : "new-node",
            systemPrompts: {
                ...emptySettings.public.modelChannel.systemPrompts,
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
        storage: {
            mode: setting.storage?.mode || "local_indexeddb",
        },
    };
}

export function normalizeModelCosts(items: Partial<AdminSettings["public"]["modelChannel"]["modelCosts"][number]>[]) {
    return items.filter((item) => item.model).map((item) => ({ model: item.model || "", resolution: item.resolution || "", credits: Math.max(0, Number(item.credits) || 0) }));
}

function normalizeCanvasImageCount(value?: string) {
    const n = Math.floor(Math.abs(Number(value)) || 1);
    return String(Math.max(1, Math.min(15, n || 1)));
}

export function normalizePrivateSetting(setting: Partial<AdminSettings["private"]> = {}): AdminSettings["private"] {
    return {
        channels: (setting.channels || []).map(normalizeChannel),
        aiLog: {
            localDirectReportEnabled: setting.aiLog?.localDirectReportEnabled === true,
            cleanup: {
                enabled: setting.aiLog?.cleanup?.enabled === true,
                retentionDays: Number(setting.aiLog?.cleanup?.retentionDays) || 14,
                cron: setting.aiLog?.cleanup?.cron || "0 3 * * *",
            },
        },
        auth: {
            sms: normalizeAdminSmsAuth(setting.auth?.sms),
        },
        storage: {
            mode: setting.storage?.mode || "local_indexeddb",
            allowUserGlobalProvider: false,
            serverPublicBaseUrl: setting.storage?.serverPublicBaseUrl?.trim() || "",
            userStorageQuotaBytes: Number(setting.storage?.userStorageQuotaBytes) || 0,
            autoSyncAllAssets: setting.storage?.autoSyncAllAssets === true,
            providers: (setting.storage?.providers || []).map(normalizeStorageProvider).filter((item) => item.type === "s3"),
            legacyProviders: (setting.storage?.legacyProviders || []).map(normalizeStorageProvider).filter((item) => item.type === "s3"),
            roundRobinCursor: Number(setting.storage?.roundRobinCursor) || 0,
            capacityCheck: {
                enabled: setting.storage?.capacityCheck?.enabled === true,
                cron: setting.storage?.capacityCheck?.cron || "0 */6 * * *",
            },
            capacityLimitBytes: Number(setting.storage?.capacityLimitBytes) || 9 * 1024 * 1024 * 1024,
        },
        payment: {
            siteOrigin: setting.payment?.siteOrigin?.trim() || "",
            alipay: {
                enabled: setting.payment?.alipay?.enabled === true,
                sandbox: setting.payment?.alipay?.sandbox !== false,
                appId: setting.payment?.alipay?.appId || "",
                privateKey: setting.payment?.alipay?.privateKey || "",
                alipayPublicKey: setting.payment?.alipay?.alipayPublicKey || "",
                returnUrl: setting.payment?.alipay?.returnUrl || "/recharge",
            },
        },
    };
}

export function normalizeStorageProvider(item: Partial<AdminStorageProvider> = {}): AdminStorageProvider {
    const type = item.type === "webdav" ? "webdav" : "s3";
    return {
        ...(type === "webdav" ? emptyWebDAVStorageProvider : emptyS3StorageProvider),
        ...item,
        id: item.id || "",
        vendor: item.vendor || "",
        type,
        region: type === "s3" ? item.region || "auto" : "",
        weight: Math.max(1, Number(item.weight) || 1),
        enabled: item.enabled !== false,
        capacityBytes: Number(item.capacityBytes) || 0,
        capacityCheckedAt: item.capacityCheckedAt || "",
        capacityExceeded: item.capacityExceeded === true,
        testedAt: item.testedAt || "",
        testedDigest: item.testedDigest || "",
        sessionToken: item.sessionToken || "",
        s3Preset: item.s3Preset || "custom",
        pathStyle: item.pathStyle === true,
    };
}

export function newAdminStorageProvider(type: AdminStorageProvider["type"], providers: AdminStorageProvider[]) {
    const template = type === "webdav" ? emptyWebDAVStorageProvider : emptyS3StorageProvider;
    return {
        ...template,
        enabled: !providers.some((provider) => provider.enabled && provider.type !== type),
    };
}

export function normalizeChannel(item: Partial<AdminModelChannel> = {}): AdminModelChannel {
    return {
        id: item.id || "",
        protocol: item.protocol || "openai",
        name: item.name || "",
        baseUrl: item.baseUrl || "",
        apiKey: item.apiKey || "",
        models: item.models || [],
        modelCapabilities: item.modelCapabilities || {},
        parameterTranslation: item.parameterTranslation || "",
        uploadApiKey: item.uploadApiKey || "",
        bridgeId: item.bridgeId || "",
        comfyUrl: item.comfyUrl || "",
        workflowDir: item.workflowDir || "",
        workflows: item.workflows || [],
        weight: Math.max(1, Number(item.weight) || 1),
        timeout: Math.max(1, Number(item.timeout) || 600),
        enabled: item.enabled !== false,
        remark: item.remark || "",
    };
}

/** 保存后服务端会清空私钥，保留表单中用户刚填写的私钥展示。 */
export function mergePaymentSecrets(values: AdminSettings, saved: AdminSettings): AdminSettings {
    const draftKey = values.private.payment?.alipay?.privateKey?.trim() || "";
    if (!draftKey || (saved.private.payment?.alipay?.privateKey?.trim() || "")) {
        return saved;
    }
    return {
        ...saved,
        private: {
            ...saved.private,
            payment: {
                ...saved.private.payment,
                alipay: {
                    ...saved.private.payment.alipay,
                    privateKey: draftKey,
                },
            },
        },
    };
}

export function mergeChannelApiKeys(currentChannels: AdminModelChannel[], saved: AdminSettings): AdminSettings {
    const channels = saved.private.channels.map((item, index) => {
        const source = isWorkflowProtocol(item.protocol) ? currentChannels.find((channel) => channel.id === item.id && channel.protocol === item.protocol) : currentChannels[index];
        return { ...item, apiKey: source?.apiKey || item.apiKey, uploadApiKey: source?.uploadApiKey || item.uploadApiKey };
    });
    return {
        public: saved.public,
        private: { ...saved.private, channels },
    };
}

export function collectChannelModels(channels: AdminModelChannel[]) {
    return uniqueModels(channels.filter((channel) => channel.enabled && !isWorkflowProtocol(channel.protocol)).flatMap((channel) => channel.models || []));
}

export function collectChannelWorkflows(channels: AdminModelChannel[]) {
    return channels.flatMap((channel) =>
        isWorkflowProtocol(channel.protocol)
            ? (channel.workflows || [])
                  .filter((entry) => entry.enabled && entry.provider === channel.protocol)
                  .map((entry) => ({ label: `${channel.name} · ${entry.title || entry.workflowId}（工作流）`, value: `workflow:system:${channel.id}:${entry.kind}:${entry.workflowId}` }))
            : [],
    );
}

export function collectKnownModels(settings: AdminSettings) {
    return uniqueModels([...(settings.public.modelChannel.availableModels || []), ...(settings.public.modelChannel.modelCosts || []).map((item) => item.model), ...settings.private.channels.flatMap((channel) => channel.models || [])]);
}

export function uniqueModels(models: string[]) {
    return Array.from(new Set(models.filter(Boolean)));
}

export function filterModels(models: string[], options: string[]) {
    const optionSet = new Set(options);
    return uniqueModels(models).filter((model) => optionSet.has(model));
}

export function modelSummary(models: string[]) {
    if (!models.length) return "未配置模型";
    const preview = models.slice(0, 3).join(", ");
    return models.length > 3 ? `${models.length} 个模型：${preview}...` : preview;
}

export function formatStorageBytes(bytes: number) {
    if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let value = bytes;
    let index = 0;
    while (value >= 1024 && index < units.length - 1) {
        value /= 1024;
        index += 1;
    }
    return `${value.toFixed(index === 0 ? 0 : 2)} ${units[index]}`;
}

export function parseTabJson(tab: "public", value: string): AdminSettings["public"] | null;
export function parseTabJson(tab: "private", value: string): AdminSettings["private"] | null;
export function parseTabJson(tab: SettingsTabKey, value: string): AdminSettings[SettingsTabKey] | null;
export function parseTabJson(tab: SettingsTabKey, value: string): AdminSettings[SettingsTabKey] | null {
    try {
        return tab === "public" ? normalizePublicSetting(JSON.parse(value) as Partial<AdminSettings["public"]>) : normalizePrivateSetting(JSON.parse(value) as Partial<AdminSettings["private"]>);
    } catch {
        return null;
    }
}

/**
 * 把表单值（以及 JSON 模式下的文本）收敛成一份完整设置。
 * 只解析当前页面负责的那一侧，另一侧保持表单原值，避免拼接时丢字段。
 */
export function collectSettings(form: any, tab: SettingsTabKey, editorMode: EditorMode, jsonText: string, message: { error: (value: string) => void }): AdminSettings | null {
    const values = normalizeSettings(form.getFieldsValue(true) as AdminSettings);
    if (editorMode === "json") {
        const parsed = parseTabJson(tab, jsonText);
        if (!parsed) {
            message.error(tab === "public" ? "公开配置 JSON 格式不正确" : "私有配置 JSON 格式不正确");
            return null;
        }
        if (tab === "public") values.public = parsed as AdminSettings["public"];
        else values.private = parsed as AdminSettings["private"];
    }
    values.public.modelChannel.availableModels = filterModels(values.public.modelChannel.availableModels, collectChannelModels(values.private.channels));
    values.public.modelChannel.availableWorkflows = filterModels(
        values.public.modelChannel.availableWorkflows,
        collectChannelWorkflows(values.private.channels).map((item) => item.value),
    );
    return normalizeSettings(values);
}

export function getJsonError(value: string) {
    try {
        JSON.parse(value);
        return "";
    } catch (error) {
        return error instanceof Error ? error.message : "JSON 格式不正确";
    }
}

function normalizeVendor(vendor: Partial<AdminSmsAuthSetting["aliyun"]> = {}, fallback: AdminSmsAuthSetting["aliyun"]) {
    return {
        accessKeyId: vendor.accessKeyId || "",
        accessKeySecret: vendor.accessKeySecret || "",
        region: "",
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

/** 短信专用保存接口返回时会隐藏 accessKeySecret，用提交前的草稿补回展示用密钥。 */
export function mergeSmsAuthAfterSave(draft: AdminSmsAuthSetting, saved: AdminSmsAuthSetting): AdminSmsAuthSetting {
    const normalizedDraft = normalizeAdminSmsAuth(draft);
    const normalizedSaved = normalizeAdminSmsAuth(saved);
    const mergeVendor = (key: "aliyun" | "tencent") => {
        const fromDraft = normalizedDraft[key];
        const fromServer = normalizedSaved[key];
        const secret = fromDraft.accessKeySecret?.trim() || fromServer.accessKeySecret || "";
        return {
            ...fromServer,
            ...fromDraft,
            accessKeySecret: secret,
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
        aliyun: normalizeVendor(setting?.aliyun, defaults.aliyun),
        tencent: normalizeVendor(setting?.tencent, defaults.tencent),
    };
}
