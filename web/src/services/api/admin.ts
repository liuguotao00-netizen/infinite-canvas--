import type { ModelChannelProtocol } from "@/lib/model-channel";
import type { ModelCapabilities } from "@/stores/use-config-store";
import type { WorkflowEntry, WorkflowSummary } from "@/lib/workflow-channel";
import { apiDelete, apiGet, apiPost, compactApiParams } from "@/services/api/request";
import type { Prompt, PromptCategory, PromptListResponse } from "@/services/api/prompts";
import type { AgentSkill, AgentSkillFile } from "@/services/api/agent-skills";
import type { CreativeWorkflowRecord } from "@/services/api/user-config";
import type { WorkflowCatalog } from "@/lib/workflow-catalog";

export type AdminPromptCategory = PromptCategory;

export type AdminUser = {
    id: string;
    username: string;
    avatarUrl: string;
    role: "user" | "admin";
    credits: number;
    allowCustomChannel: boolean;
    phone: string;
    status: "active" | "ban";
    lastLoginAt: string;
    createdAt: string;
    updatedAt: string;
};

export type AdminUserListResponse = {
    items: AdminUser[];
    total: number;
};

export type AdminCreditLog = {
    id: string;
    userId: string;
    userDisplayName: string;
    type: string;
    amount: number;
    balance: number;
    relatedId: string;
    remark: string;
    extra: string;
    createdAt: string;
};

export type AdminCreditLogListResponse = {
    items: AdminCreditLog[];
    total: number;
};

export type AdminUserQuery = {
    keyword?: string;
    page?: number;
    pageSize?: number;
};

export async function fetchAdminUsers(token: string, query: AdminUserQuery = {}) {
    return apiGet<AdminUserListResponse>("/api/admin/users", compactApiParams(query), token);
}

export async function saveAdminUser(token: string, user: Partial<AdminUser> & { password?: string }) {
    return apiPost<AdminUser>("/api/admin/users", user, token);
}

export async function adjustAdminUserCredits(token: string, id: string, credits: number) {
    return apiPost<AdminUser>(`/api/admin/users/${encodeURIComponent(id)}/credits`, { credits }, token);
}

export async function deleteAdminUser(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/users/${encodeURIComponent(id)}`, token);
}

export async function fetchAdminCreditLogs(token: string, query: AdminUserQuery & { date?: string } = {}) {
    return apiGet<AdminCreditLogListResponse>("/api/admin/credit-logs", compactApiParams(query), token);
}

export async function saveAdminCreditLog(token: string, log: Partial<AdminCreditLog>) {
    return apiPost<AdminCreditLog>("/api/admin/credit-logs", log, token);
}

export async function deleteAdminCreditLog(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/credit-logs/${encodeURIComponent(id)}`, token);
}

export async function fetchAdminPromptCategories(token: string) {
    return apiGet<AdminPromptCategory[]>("/api/admin/prompt-categories", undefined, token);
}

export async function createAdminPromptCategory(token: string, payload: { name: string; category?: string; parentId?: string; sortOrder?: number }) {
    return apiPost<AdminPromptCategory>("/api/admin/prompt-categories", payload, token);
}

export async function deleteAdminPromptCategory(token: string, category: string) {
    return apiDelete<boolean>(`/api/admin/prompt-categories/${encodeURIComponent(category)}`, token);
}

export type AdminPromptQuery = {
    keyword?: string;
    category?: string;
    tag?: string[];
    page?: number;
    pageSize?: number;
};

export type AdminAsset = {
    id: string;
    title: string;
    type: "text" | "image" | "video" | "audio";
    coverUrl: string;
    tags: string[];
    category: string;
    description: string;
    content: string;
    url: string;
    createdAt: string;
    updatedAt: string;
};

export type AdminAssetListResponse = {
    items: AdminAsset[];
    tags: string[];
    total: number;
};

export async function fetchAdminPrompts(token: string, query: AdminPromptQuery = {}) {
    return apiGet<PromptListResponse>("/api/admin/prompts", compactApiParams(query), token);
}

export async function saveAdminPrompt(token: string, prompt: Partial<Prompt>) {
    return apiPost<Prompt>("/api/admin/prompts", prompt, token);
}

export async function deleteAdminPrompt(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/prompts/${encodeURIComponent(id)}`, token);
}

export async function deleteAdminPrompts(token: string, ids: string[]) {
    return apiPost<boolean>("/api/admin/prompts/batch-delete", { ids }, token);
}

export function fetchAdminAgentSkills(token: string) {
    return apiGet<AgentSkill[]>("/api/admin/agent-skills", undefined, token);
}

export function saveAdminAgentSkill(token: string, skill: Partial<AgentSkill>) {
    return apiPost<AgentSkill>("/api/admin/agent-skills", skill, token);
}

export function fetchAdminAgentSkillFiles(token: string, id: string) {
    return apiGet<AgentSkillFile[]>(`/api/admin/agent-skills/${encodeURIComponent(id)}/files`, undefined, token);
}

export function deleteAdminAgentSkill(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/agent-skills/${encodeURIComponent(id)}`, token);
}

export function fetchAdminCreativeWorkflows(token: string, catalog?: WorkflowCatalog | "pending") {
    return apiGet<CreativeWorkflowRecord[]>("/api/admin/creative-workflows", catalog ? { catalog } : undefined, token);
}

export function saveAdminCreativeWorkflow(token: string, workflow: Partial<CreativeWorkflowRecord>) {
    return apiPost<CreativeWorkflowRecord>("/api/admin/creative-workflows", workflow, token);
}

export function deleteAdminCreativeWorkflow(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/creative-workflows/${encodeURIComponent(id)}`, token);
}

export function reviewAdminCreativeWorkflow(token: string, personalId: string, payload: { action: "approve" | "reject"; note?: string }) {
    return apiPost<CreativeWorkflowRecord>(`/api/admin/creative-workflows/${encodeURIComponent(personalId)}/review`, payload, token);
}

export type AdminAssetQuery = {
    keyword?: string;
    type?: string;
    tag?: string[];
    page?: number;
    pageSize?: number;
};

export async function fetchAdminAssets(token: string, query: AdminAssetQuery = {}) {
    return apiGet<AdminAssetListResponse>("/api/admin/assets", compactApiParams(query), token);
}

export async function saveAdminAsset(token: string, asset: Partial<AdminAsset>) {
    return apiPost<AdminAsset>("/api/admin/assets", asset, token);
}

export async function deleteAdminAsset(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/assets/${encodeURIComponent(id)}`, token);
}

export type AdminModelChannel = {
    id: string;
    protocol: ModelChannelProtocol;
    name: string;
    baseUrl: string;
    apiKey: string;
    models: string[];
    modelCapabilities?: ModelCapabilities;
    parameterTranslation?: string;
    weight: number;
    timeout: number;
    enabled: boolean;
    remark: string;
    uploadApiKey?: string;
    bridgeId?: string;
    comfyUrl?: string;
    workflowDir?: string;
    workflows?: WorkflowEntry[];
};

export type AdminPublicModelChannelSettings = {
    availableModels: string[];
    availableWorkflows: string[];
    modelCosts: AdminModelCost[];
    channels: AdminPublicModelChannelInfo[];
    defaultModel: string;
    defaultImageModel: string;
    defaultVideoModel: string;
    defaultTextModel: string;
    defaultAudioModel: string;
    streamImages: boolean;
    responseFormatB64Json: boolean;
    codexCli: boolean;
    videoGenerateAudio: boolean;
    canvasImageCount: string;
    nodeRegenerateBehavior: "new-node" | "overwrite";
    systemPrompt: string;
    systemPrompts: {
        image: string;
        video: string;
        text: string;
        workflow: string;
        workflowAgent: string;
    };
};

export type AdminModelCost = {
    model: string;
    resolution?: string;
    credits: number;
};

export type AdminPublicModelChannelInfo = {
	parameterTranslationModels?: string[];
    id: string;
    protocol: AdminModelChannel["protocol"];
    name: string;
    baseUrl: string;
    models: string[];
    modelCapabilities?: ModelCapabilities;
    weight: number;
    timeout: number;
    enabled: boolean;
    remark: string;
    workflows?: WorkflowSummary[];
};

export type AdminSiteAnnouncement = {
    content: string;
    enabled: boolean;
};

export type AdminSiteHomeBanner = {
    imageUrl: string;
    videoUrl: string;
    linkUrl: string;
    alt: string;
    enabled: boolean;
};

export type AdminPublicSiteSettings = {
    announcements: AdminSiteAnnouncement[];
    homeBanners: AdminSiteHomeBanner[];
};

// 公共设置接口（/api/settings）在管理端公开字段之外还包含站点展示配置。
export type PublicSettings = AdminPublicSettings & {
    site: AdminPublicSiteSettings;
};

export type AdminPublicSettings = {
    modelChannel: AdminPublicModelChannelSettings;
    auth: {
        allowRegister: boolean;
        sms: { enabled: boolean };
        legal: { termsUrl: string; privacyUrl: string };
    };
    storage: {
        mode: string;
    };
};

export type AdminSmsTemplateSetting = {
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

export type AdminSmsLog = {
    id: string;
    requestId: string;
    phoneMasked: string;
    scene: string;
    provider: string;
    templateId: string;
    status: "pending" | "sent" | "failed";
    attempts: number;
    lastErrorCode: string;
    lastError: string;
    latencyMs: number;
    ip: string;
    createdAt: string;
};

export type AdminLoginLog = {
    id: string;
    userId: string;
    username: string;
    method: string;
    result: string;
    reason: string;
    ip: string;
    createdAt: string;
};

export type AdminRiskEvent = {
    id: string;
    type: string;
    phoneMasked: string;
    ip: string;
    scene: string;
    detail: string;
    createdAt: string;
};

export type AdminStorageProvider = {
    id: string;
    name: string;
    vendor?: string;
    type: "s3" | "webdav";
    endpoint: string;
    allowPrivateNetwork?: boolean;
    region: string;
    bucket: string;
    bucketInHost: boolean;
    accessKeyId: string;
    secretAccessKey: string;
    sessionToken?: string;
    s3Preset?: string;
    pathStyle?: boolean;
    publicBaseUrl: string;
    pathPrefix: string;
    username: string;
    password: string;
    weight: number;
    enabled: boolean;
    ownerUserId: string;
    capacityBytes: number;
    capacityCheckedAt: string;
    capacityExceeded: boolean;
    testedAt?: string;
    testedDigest?: string;
};

export type AdminPrivateSettings = {
    channels: AdminModelChannel[];
    aiLog: {
        localDirectReportEnabled: boolean;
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
        allowUserGlobalProvider: boolean;
        serverPublicBaseUrl: string;
        userStorageQuotaBytes: number;
        autoSyncAllAssets: boolean;
        providers: AdminStorageProvider[];
        legacyProviders?: AdminStorageProvider[];
        roundRobinCursor: number;
        capacityCheck: {
            enabled: boolean;
            cron: string;
        };
        capacityLimitBytes: number;
    };
    payment: {
        siteOrigin: string;
        alipay: {
            enabled: boolean;
            sandbox: boolean;
            appId: string;
            privateKey: string;
            alipayPublicKey: string;
            returnUrl: string;
        };
    };
};

export type AdminCreditPackage = {
    id: string;
    name: string;
    credits: number;
    bonusCredits: number;
    originalPriceCents: number;
    payPriceCents: number;
    marketingText: string;
    badgeText: string;
    validDays: number;
    sortOrder: number;
    enabled: boolean;
    createdAt?: string;
    updatedAt?: string;
};

export type AdminCreditPackageList = {
    items: AdminCreditPackage[];
    total: number;
};

export type AdminPaymentOrder = {
    id: string;
    userId: string;
    userDisplayName?: string;
    packageName: string;
    credits: number;
    bonusCredits: number;
    payPriceCents: number;
    validDays: number;
    status: string;
    outTradeNo: string;
    paidAt?: string;
    createdAt: string;
};

export type AdminPaymentOrderList = {
    items: AdminPaymentOrder[];
    total: number;
};

export type AdminAICallLog = {
    id: string;
    userId: string;
    userDisplayName: string;
    endpoint: string;
    method: string;
    model: string;
    channelId: string;
    channelName: string;
    status: number;
    failed: boolean;
    durationMs: number;
    credits: number;
    requestBody: string;
    responseBody: string;
    error: string;
    createdAt: string;
};

export type AdminAICallLogListResponse = {
    items: AdminAICallLog[];
    total: number;
};

export async function fetchAdminAICallLogs(token: string, query: AdminUserQuery = {}) {
    return apiGet<AdminAICallLogListResponse>("/api/admin/ai-logs", compactApiParams(query), token);
}

export async function deleteAdminAICallLogs(token: string, olderThanDays = 7) {
    return apiDelete<{ removedFiles: number }>(`/api/admin/ai-logs?olderThanDays=${encodeURIComponent(String(olderThanDays))}`, token);
}

export type AdminOpenCatalogItem = {
    key: string;
    label: string;
    source: string;
    channelIds?: string[];
    enabled: boolean;
};

export type AdminOpenCatalogListResponse = {
    items: AdminOpenCatalogItem[];
    total: number;
    matchedKeys: string[];
};

export type AdminOpenCatalogQuery = AdminUserQuery & {
    type?: "models" | "workflows";
    channelId?: string;
};

export async function fetchAdminOpenCatalog(token: string, query: AdminOpenCatalogQuery = {}) {
    return apiGet<AdminOpenCatalogListResponse>("/api/admin/open-models/catalog", compactApiParams(query), token);
}

export type AdminSettings = {
    public: AdminPublicSettings;
    private: AdminPrivateSettings;
};

export async function fetchAdminSettings(token: string) {
    return apiGet<AdminSettings>("/api/admin/settings", undefined, token);
}

export async function saveAdminSettings(token: string, settings: AdminSettings) {
    return apiPost<AdminSettings>("/api/admin/settings", settings, token);
}

export async function saveAdminPublicSettings(token: string, settings: AdminPublicSettings) {
    return apiPost<AdminPublicSettings>("/api/admin/settings/public", settings, token);
}

export async function saveAdminBasicSettings(token: string, settings: AdminSettings) {
    return apiPost<AdminSettings>("/api/admin/settings/basic", settings, token);
}

export type AdminSmsSettingsSavePayload = {
    enabled: boolean;
    sms: AdminSmsAuthSetting;
};

export async function saveAdminSmsSettings(token: string, payload: AdminSmsSettingsSavePayload) {
    return apiPost<AdminSettings>("/api/admin/settings/sms", payload, token);
}

export async function saveAdminStorageSettings(token: string, settings: AdminSettings) {
    return apiPost<AdminSettings>("/api/admin/settings/storage", settings, token);
}

export async function saveAdminChannelSettings(token: string, settings: AdminSettings) {
    return apiPost<AdminSettings>("/api/admin/settings/channels", settings, token);
}

export async function saveAdminPaymentSettings(token: string, settings: AdminSettings) {
    return saveAdminSettings(token, settings);
}

export async function fetchAdminCreditPackages(token: string, query: AdminUserQuery = {}) {
    return apiGet<AdminCreditPackageList>("/api/admin/credit-packages", compactApiParams(query), token);
}

export async function saveAdminCreditPackage(token: string, item: Partial<AdminCreditPackage>) {
    return apiPost<AdminCreditPackage>("/api/admin/credit-packages", item, token);
}

export async function fetchAdminPaymentOrders(token: string, query: AdminUserQuery & { status?: string } = {}) {
    return apiGet<AdminPaymentOrderList>("/api/admin/payment-orders", compactApiParams(query), token);
}

export type AdminSiteSettingPayload = {
    announcements?: AdminSiteAnnouncement[];
    homeBanners?: AdminSiteHomeBanner[];
};

export function fetchAdminSiteSetting(token: string) {
    return apiGet<AdminPublicSiteSettings>("/api/admin/site", undefined, token);
}

export function saveAdminSiteSetting(token: string, site: AdminSiteSettingPayload) {
    return apiPost<AdminPublicSiteSettings>("/api/admin/site", site, token);
}

export type AdminChannelActionRequest = {
    index?: number;
    channel: AdminModelChannel;
    model?: string;
};

export async function fetchChannelModels(token: string, payload: AdminChannelActionRequest) {
    return apiPost<string[]>("/api/admin/settings/channel-models", payload, token);
}

export async function testChannelModel(token: string, payload: AdminChannelActionRequest) {
    return apiPost<string>("/api/admin/settings/channel-test", payload, token);
}

export type StorageCapacityResult = {
    bytes: number;
    limitBytes: number;
    overLimit: boolean;
    checkedAt: string;
    providerName: string;
};

export async function measureAdminStorageProvider(token: string, payload: { index: number; provider: AdminStorageProvider }) {
    return apiPost<StorageCapacityResult>("/api/admin/storage/measure", payload, token);
}

export type StorageConnectionTestResult = {
    ok: boolean;
    message: string;
    testedAt: string;
    testedDigest?: string;
};

export async function testAdminStorageProvider(token: string, payload: { index: number; provider: AdminStorageProvider }) {
    return apiPost<StorageConnectionTestResult>("/api/admin/storage/test", payload, token);
}

export type AdminStorageObject = {
    id: string;
    providerId: string;
    bucket: string;
    objectKey: string;
    publicUrl: string;
    mimeType: string;
    bytes: number;
    createdBy: string;
    createdAt: string;
};

export type AdminStorageObjectListResponse = {
    items: AdminStorageObject[];
    total: number;
    bytes: number;
};

export async function fetchAdminStorageObjects(token: string, query: { userId?: string; keyword?: string; page?: number; pageSize?: number } = {}) {
    return apiGet<AdminStorageObjectListResponse>("/api/admin/storage/objects", compactApiParams(query), token);
}

export async function fetchAdminStorageUsage(token: string, userId?: string) {
    return apiGet<{ bytes: number; userId?: string }>("/api/admin/storage/usage", compactApiParams({ userId }), token);
}

export async function deleteAdminStorageObject(token: string, id: string, mode: "remote" | "index") {
    return apiDelete<boolean>(`/api/admin/storage/objects/${encodeURIComponent(id)}?mode=${encodeURIComponent(mode)}`, token);
}

export async function fetchAdminSmsLogs(token: string, query: AdminUserQuery & { scene?: string; status?: string; provider?: string } = {}) {
    return apiGet<{ items: AdminSmsLog[]; total: number }>("/api/admin/sms-logs", compactApiParams(query), token);
}

export async function fetchAdminSmsStats(token: string, date?: string) {
    return apiGet<{ todayTotal: number; todaySent: number; todayFailed: number; todayPending: number; successRate: number }>("/api/admin/sms-logs/stats", date ? { date } : undefined, token);
}

export async function fetchAdminLoginLogs(token: string, query: AdminUserQuery & { method?: string; result?: string } = {}) {
    return apiGet<{ items: AdminLoginLog[]; total: number }>("/api/admin/security-logs/login", compactApiParams(query), token);
}

export async function fetchAdminRiskEvents(token: string, query: AdminUserQuery & { type?: string } = {}) {
    return apiGet<{ items: AdminRiskEvent[]; total: number }>("/api/admin/security-logs/risk", compactApiParams(query), token);
}

export async function revokeAdminUserSessions(token: string, userId: string) {
    return apiPost<boolean>(`/api/admin/users/${encodeURIComponent(userId)}/revoke-sessions`, {}, token);
}
