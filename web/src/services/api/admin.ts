import type { ModelChannelProtocol } from "@/lib/model-channel";
import { apiDelete, apiDownloadBlob, apiGet, apiPost, apiPut, compactApiParams } from "@/services/api/request";
import type { Prompt, PromptCategory, PromptListResponse } from "@/services/api/prompts";
import type { AgentSkill, AgentSkillFile } from "@/services/api/agent-skills";
import type { CreativeWorkflowRecord } from "@/services/api/user-config";
import type { WorkflowCatalog } from "@/lib/workflow-catalog";

export type { ChannelCatalogDiff, ChannelCatalogStatus, ChannelModelCatalogItem } from "@/services/api/channel-models";

export type AdminPromptCategory = PromptCategory;

export const ADMIN_CREDIT_SCALE = 1_000_000;

export type AdminCreditPool = "general" | "image" | "video";

export type AdminCreditAccount = {
    availableMicrocredits?: number;
    reservedMicrocredits?: number;
    imageAvailableMicrocredits?: number;
    imageReservedMicrocredits?: number;
    videoAvailableMicrocredits?: number;
    videoReservedMicrocredits?: number;
};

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
    userGroup?: string;
    membershipUntil?: string;
    creditAccount?: AdminCreditAccount;
    availableMicrocredits?: number;
    reservedMicrocredits?: number;
    imageAvailableMicrocredits?: number;
    imageReservedMicrocredits?: number;
    videoAvailableMicrocredits?: number;
    videoReservedMicrocredits?: number;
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
    amountMicrocredits?: number;
    balanceMicrocredits?: number;
    availableAfterMicrocredits?: number;
    pool?: string;
    model?: string;
    billingOrderId?: string;
    billingStatus?: string;
    reservedMicrocredits?: number;
    chargedMicrocredits?: number;
    refundedMicrocredits?: number;
    note?: string;
    remark?: string;
    createdAt: string;
};

export type AdminCreditLogListResponse = {
    items: AdminCreditLog[];
    total: number;
};

export type AdminUserQuery = {
    keyword?: string;
    role?: string;
    status?: string;
    group?: string;
    type?: string;
    date?: string;
    page?: number;
    pageSize?: number;
};

export type AdminUserPublicGroup = {
    code: string;
    name: string;
    badgeLabel?: string;
    badgeStyle?: string;
    ratioBasisPoints?: number;
    membershipEndsAt?: string;
};

export type AdminUserStorageSummary = {
    usedBytes?: number;
    baseBytes?: number;
    grantedBytes?: number;
    totalBytes?: number;
    unlimited?: boolean;
    overLimit?: boolean;
    overLimitSince?: string;
    readOnlyAt?: string;
    readOnly?: boolean;
    nextExpiresAt?: string;
};

export type AdminStorageMetricBlock = {
    label?: string;
    used?: number;
    limit?: number;
    unlimited?: boolean;
    base?: number;
    granted?: number;
    overLimit?: boolean;
    readOnly?: boolean;
    overLimitSince?: string;
    readOnlyAt?: string;
    nextExpiresAt?: string;
    bytes?: number;
    bytesLimit?: number;
    count?: number;
    countLimit?: number;
    canvasCount?: number;
    canvasLimit?: number;
    assetCount?: number;
    assetLimit?: number;
};

export type AdminUserStorageMetrics = {
    file?: AdminStorageMetricBlock;
    daily?: AdminStorageMetricBlock;
    structured?: AdminStorageMetricBlock;
    task?: AdminStorageMetricBlock;
};

export type AdminUserDetailCounts = {
    ledger?: number;
    tasks?: number;
    apiCalls?: number;
    audit?: number;
    recharge?: number;
    ledgerEntries?: number;
    auditEvents?: number;
};

export type AdminUserDetail = {
    user: AdminUser;
    creditAccount?: AdminCreditAccount;
    account?: AdminCreditAccount;
    userGroup?: AdminUserPublicGroup | string;
    storage?: AdminUserStorageSummary;
    storageUsage?: AdminUserStorageSummary;
    storageMetrics?: AdminUserStorageMetrics;
    counts?: AdminUserDetailCounts;
};

export type AdminUserTask = {
    id: string;
    type?: string;
    status?: string;
    model?: string;
    progress?: number;
    error?: string | { message?: string };
    prompt?: string;
    source?: string;
    createdAt?: string;
};

export type AdminUserTasksResponse = {
    items?: AdminUserTask[];
    imageTasks?: AdminUserTask[];
    videoTasks?: AdminUserTask[];
    total?: number;
};

export type AdminUserPagedList<T> = {
    items: T[];
    total: number;
};

export function microToCredits(micro?: number | null) {
    if (micro == null || !Number.isFinite(micro)) return 0;
    return micro / ADMIN_CREDIT_SCALE;
}

export function formatAdminCredits(value?: number | null) {
    if (value == null || !Number.isFinite(value)) return "0";
    const rounded = Math.round(value * 100) / 100;
    return String(rounded);
}

function poolMicrocredits(account: AdminCreditAccount | undefined, pool: AdminCreditPool) {
    if (!account) return undefined;
    if (pool === "image") return account.imageAvailableMicrocredits;
    if (pool === "video") return account.videoAvailableMicrocredits;
    return account.availableMicrocredits;
}

export function adminUserCreditAccount(
    user?: Pick<AdminUser, "creditAccount" | "availableMicrocredits" | "reservedMicrocredits" | "imageAvailableMicrocredits" | "imageReservedMicrocredits" | "videoAvailableMicrocredits" | "videoReservedMicrocredits"> | null,
): AdminCreditAccount | undefined {
    if (!user) return undefined;
    if (user.creditAccount) return user.creditAccount;
    if (user.availableMicrocredits != null || user.imageAvailableMicrocredits != null || user.videoAvailableMicrocredits != null) {
        return {
            availableMicrocredits: user.availableMicrocredits,
            reservedMicrocredits: user.reservedMicrocredits,
            imageAvailableMicrocredits: user.imageAvailableMicrocredits,
            imageReservedMicrocredits: user.imageReservedMicrocredits,
            videoAvailableMicrocredits: user.videoAvailableMicrocredits,
            videoReservedMicrocredits: user.videoReservedMicrocredits,
        };
    }
    return undefined;
}

export function adminPoolAvailableCredits(user: AdminUser, pool: AdminCreditPool) {
    const account = adminUserCreditAccount(user);
    const micro = poolMicrocredits(account, pool);
    if (micro != null) return microToCredits(micro);
    if (pool === "general" && typeof user.credits === "number") return user.credits;
    return undefined;
}

export function adminUserHasPools(user: AdminUser) {
    return Boolean(adminUserCreditAccount(user));
}

export function adminUserGroupCode(user?: Pick<AdminUser, "userGroup"> | null) {
    const value = user?.userGroup;
    if (!value) return "";
    return typeof value === "string" ? value : "";
}

export function creditLogAmount(item: AdminCreditLog) {
    if (item.amountMicrocredits != null && item.amountMicrocredits !== 0) return microToCredits(item.amountMicrocredits);
    if (item.amountMicrocredits === 0 && item.amount === 0) return 0;
    if (item.amountMicrocredits != null && Math.abs(item.amount || 0) > 1000) return microToCredits(item.amountMicrocredits);
    return item.amount;
}

function taskErrorText(error: AdminUserTask["error"]) {
    if (!error) return "";
    if (typeof error === "string") return error;
    return error.message || "";
}

export function normalizeAdminUserTasks(res: AdminUserTasksResponse): AdminUserTask[] {
    const mapTask = (item: AdminUserTask, type: string): AdminUserTask => ({
        ...item,
        type: item.type || type,
        error: taskErrorText(item.error),
        createdAt: item.createdAt,
    });
    if (res.items?.length) return res.items.map((item) => mapTask(item, item.type || "image"));
    const images = (res.imageTasks || []).map((item) => mapTask(item, "image"));
    const videos = (res.videoTasks || []).map((item) => mapTask(item, "video"));
    return [...images, ...videos].sort((a, b) => String(b.createdAt || "").localeCompare(String(a.createdAt || "")));
}

export async function fetchAdminUsers(token: string, query: AdminUserQuery = {}) {
    return apiGet<AdminUserListResponse>("/api/admin/users", compactApiParams(query), token);
}

export async function saveAdminUser(token: string, user: Partial<AdminUser> & { password?: string }) {
    return apiPost<AdminUser>("/api/admin/users", user, token);
}

export async function adjustAdminUserPoolCredits(token: string, id: string, body: { pool?: AdminCreditPool; credits?: number; deltaCredits?: number; amountMicrocredits?: number; note: string }) {
    const delta = body.deltaCredits ?? body.credits ?? 0;
    const amountMicrocredits = body.amountMicrocredits != null ? Math.round(body.amountMicrocredits) : Math.round(delta * ADMIN_CREDIT_SCALE);
    return apiPost<{ userId?: string; account?: AdminCreditAccount; pool?: AdminCreditPool; amountMicrocredits?: number }>(
        `/api/admin/users/${encodeURIComponent(id)}/credits/adjust`,
        {
            pool: body.pool || "general",
            credits: delta,
            deltaCredits: delta,
            amountMicrocredits,
            note: body.note,
        },
        token,
    );
}

export async function setAdminUserGroup(token: string, id: string, groupCode: string) {
    return apiPost<{ userId: string; groupCode: string }>(`/api/admin/users/${encodeURIComponent(id)}/group`, { groupCode }, token);
}

export async function bulkDisableAdminUsers(token: string, ids: string[]) {
    return apiPost<{ disabled?: number; disabledCount?: number }>("/api/admin/users/bulk-disable", { ids }, token);
}

export async function fetchAdminUserDetail(token: string, id: string) {
    return apiGet<AdminUserDetail>(`/api/admin/users/${encodeURIComponent(id)}/detail`, undefined, token);
}

export async function fetchAdminUserLedger(token: string, id: string, query: AdminUserQuery = {}) {
    return apiGet<AdminCreditLogListResponse>(`/api/admin/users/${encodeURIComponent(id)}/ledger`, compactApiParams(query), token);
}

export async function fetchAdminUserTasks(token: string, id: string, query: AdminUserQuery = {}) {
    const res = await apiGet<AdminUserTasksResponse>(`/api/admin/users/${encodeURIComponent(id)}/tasks`, compactApiParams(query), token);
    const items = normalizeAdminUserTasks(res);
    return { items, total: res.total ?? items.length, imageTasks: res.imageTasks, videoTasks: res.videoTasks };
}

export async function fetchAdminUserAuditEvents(token: string, id: string, query: AdminUserQuery = {}) {
    return apiGet<AdminUserPagedList<AdminAuditEvent>>(`/api/admin/users/${encodeURIComponent(id)}/audit-events`, compactApiParams(query), token);
}

export async function deleteAdminUser(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/users/${encodeURIComponent(id)}`, token);
}

export async function fetchAdminCreditLogs(token: string, query: AdminUserQuery & { date?: string } = {}) {
    return apiGet<AdminCreditLogListResponse>("/api/admin/credit-logs", compactApiParams(query), token);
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

export type ChannelAPIFormat = "openai" | "gemini";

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

export type AdminPublicModelChannelSettings = {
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
    systemPrompt: string;
    systemPrompts: {
        image: string;
        video: string;
        text: string;
        workflow: string;
        workflowAgent: string;
    };
};

export type AdminPublicModelChannelInfo = {
    id: string;
    apiFormat?: ChannelAPIFormat;
    name: string;
    baseUrl: string;
    models: string[];
    modelCosts?: Array<{
        model: string;
        capability: string;
        protocol?: string;
        capabilityConfig?: Record<string, unknown>;
        logicalPriceTiers?: import("@/services/api/model-catalog").PublicCatalogPriceTier[];
        displayPrice?: number;
        priceLabel?: string;
        available?: boolean;
        displayName?: string;
        channelLabel?: string;
    }>;
    timeout: number;
    enabled: boolean;
    remark: string;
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
    features?: {
        customChannelsEnabled: boolean;
        creditsEnabled: boolean;
        frontendModelsEnabled?: boolean;
        pluginCenterEnabled?: boolean;
        systemPluginsVisibleToUsers?: boolean;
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
    testedAt?: string;
    testedDigest?: string;
    hasSecretAccessKey?: boolean;
    hasSessionToken?: boolean;
};

export type AdminPrivateSettings = {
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

export type AdminPaymentOrder = {
    id: string;
    userId: string;
    userDisplayName?: string;
    productName: string;
    productId?: string;
    productKind?: "credits" | "storage" | "membership" | string;
    credits: number;
    storageBytes?: number;
    storageDurationDays?: number;
    membershipDays?: number;
    membershipGroup?: string;
    amountFen?: number;
    chargeAmountFen?: number;
    currency?: string;
    chargeCurrency?: string;
    status: string;
    providerId?: string;
    pluginId?: string;
    pluginVersion?: string;
    configVersion?: string;
    merchantOrderNo: string;
    providerTradeNo?: string;
    paidAt?: string;
    creditedAt?: string;
    createdAt: string;
    updatedAt?: string;
};

export type AdminPaymentOrderList = {
    items: AdminPaymentOrder[];
    total: number;
};

export type ApiLogGenerationReference = {
    id: string;
    kind: "image" | "video" | "audio";
    label: string;
    name: string;
    role?: string;
    available: boolean;
    unavailableReason?: string;
    mediaUrl?: string;
};

export type ApiLogGenerationContent = {
    prompt: string;
    references: ApiLogGenerationReference[];
    source: "snapshot" | "task" | "request";
    incomplete: boolean;
    note?: string;
};

export type ApiCallLog = {
    id: string;
    userId: string;
    userDisplayName?: string;
    userAccount?: string;
    channelId: string;
    channelName?: string;
    taskId?: string;
    taskStatus?: string;
    mediaStage?: string;
    billingOrderId?: string;
    billingStatus?: string;
    billingReservedMicrocredits?: number;
    billingSettledMicrocredits?: number;
    billingAvailable?: boolean;
    creditCostConfigured?: boolean;
    creditCostMicrocredits?: number;
    source?: string;
    capability: string;
    operation?: string;
    requestKind?: string;
    billable: boolean;
    apiFormat?: string;
    protocolPluginId?: string;
    protocolPluginName?: string;
    protocolPluginVersion?: string;
    protocolProviderId?: string;
    method: string;
    path: string;
    model: string;
    status: "succeeded" | "failed" | string;
    statusCode: number;
    durationMs: number;
    pollCount: number;
    providerStatus?: string;
    inputTokens: number;
    outputTokens: number;
    cachedTokens: number;
    cacheWriteTokens?: number;
    usageAvailable: boolean;
    mediaCount: number;
    mediaPreviewUrl?: string;
    mediaPreviewKind?: "image" | "video" | "audio";
    mediaWidth?: number;
    mediaHeight?: number;
    videoSeconds?: number;
    providerRequestId?: string;
    estimatedCostMicros?: number;
    costAvailable?: boolean;
    currency?: string;
    errorCode?: string;
    error?: string;
    upstreamUrl?: string;
    requestContentType?: string;
    requestBody?: string;
    responseBody?: string;
    generationContent?: ApiLogGenerationContent;
    startedAt?: string;
    createdAt: string;
};

export type AdminApiLogParams = {
    keyword?: string;
    status?: string;
    recordType?: "request" | "download" | "all";
    capability?: "text" | "image" | "video" | "audio";
    from?: string;
    to?: string;
    tz?: string;
    userId?: string;
    model?: string;
    channelId?: string;
    page?: number;
    pageSize?: number;
    ids?: string[];
};

export type AdminApiLogListResponse = {
    logs: ApiCallLog[];
    total: number;
    page: number;
    pageSize: number;
};

export async function listAdminApiLogs(token: string, params: AdminApiLogParams = {}) {
    return apiGet<AdminApiLogListResponse>("/api/admin/api-logs", compactApiParams(params as Record<string, never>), token);
}

export async function getAdminApiLog(token: string, id: string) {
    return apiGet<{ log: ApiCallLog }>(`/api/admin/api-logs/${encodeURIComponent(id)}`, undefined, token);
}

export type AdminProviderTaskQueryResult = {
    task?: Record<string, unknown>;
    providerStatus: string;
    recovered: boolean;
    billingSettled: boolean;
    error?: string;
};

export type AdminProviderTaskRecoveryItem = {
    logId: string;
    recovered: boolean;
    providerStatus?: string;
    error?: string;
};

export type AdminProviderTaskRecoveryBatchResult = {
    items: AdminProviderTaskRecoveryItem[];
    success: number;
    failed: number;
    skipped: number;
};

export async function queryAdminApiLogTask(token: string, id: string, providerRequestId?: string, charge = false) {
    return apiPost<AdminProviderTaskQueryResult>(`/api/admin/api-logs/${encodeURIComponent(id)}/query-task`, { ...(providerRequestId ? { providerRequestId } : {}), charge }, token);
}

export async function recoverAdminApiLogVideoByURL(token: string, id: string, url: string, providerRequestId?: string, charge = false) {
    return apiPost<AdminProviderTaskQueryResult>(`/api/admin/api-logs/${encodeURIComponent(id)}/recover-url`, { url, providerRequestId, charge }, token);
}

export async function recoverAdminApiLogTaskMedia(token: string, id: string, refundedBilling?: "charge" | "waive") {
    return apiPost<{ task: Record<string, unknown> }>(`/api/admin/api-logs/${encodeURIComponent(id)}/recover-media`, refundedBilling ? { refundedBilling } : undefined, token);
}

export async function batchRecoverAdminApiLogs(token: string, ids: string[]) {
    return apiPost<AdminProviderTaskRecoveryBatchResult>("/api/admin/api-logs/recover-batch", { ids }, token);
}

export async function deleteAdminApiLogs(token: string, olderThanDays: number) {
    return apiDelete<{ removed: number }>(`/api/admin/api-logs?olderThanDays=${encodeURIComponent(String(olderThanDays))}`, token);
}

export async function exportAdminApiLogs(token: string, params: AdminApiLogParams = {}) {
    return apiDownloadBlob("/api/admin/api-logs-export.csv", compactApiParams({ ...params, ids: params.ids?.join(",") }), token);
}

export function adminApiLogMediaURL(id: string) {
    return `/api/admin/api-logs/${encodeURIComponent(id)}/media`;
}

export function adminApiLogReferenceMediaURL(logId: string, referenceId: string) {
    return `/api/admin/api-logs/${encodeURIComponent(logId)}/references/${encodeURIComponent(referenceId)}/media`;
}

export type AnalyticsFinance = {
    settledOrders: number;
    costedOrders: number;
    revenueMicrocredits: number;
    costMicrocredits: number;
    profitMicrocredits?: number | null;
    profitMargin?: number | null;
};

export type AnalyticsTrendPoint = {
    day: string;
    tasks: number;
    requests: number;
    activeUsers: number;
    requestSuccessRate: number | null;
    consumedMicrocredits: number;
};

export type AnalyticsModelRow = {
    model: string;
    capability: string;
    tasks: number;
    requests: number;
    uniqueUsers: number;
    taskSuccessRate: number | null;
    requestSuccessRate: number | null;
    p50DurationMs: number;
    p95DurationMs: number;
    inputTokens: number;
    outputTokens: number;
    cachedTokens: number;
    usageAvailable: boolean;
    mediaCount: number;
    videoSeconds: number;
    finance: AnalyticsFinance;
};

export type AnalyticsUserRow = {
    userId: string;
    name: string;
    activeDays: number;
    tasks: number;
    agentMessages: number;
    canvasDays: number;
    assets: number;
    resources: number;
    commonModel: string;
};

export type AnalyticsFailureRow = {
    type: string;
    model: string;
    count: number;
    lastError: string;
    lastSeenAt: string;
};

export type AdminAnalytics = {
    from: string;
    to: string;
    kpi: {
        activeUsers: number;
        dau: number;
        wau: number;
        mau: number;
        generationTasks: number;
        upstreamRequests: number;
        successRate: number | null;
        p95DurationMs: number;
        currentQueuedTasks: number;
        finance?: AnalyticsFinance | null;
        totalBalanceMicrocredits?: number;
    };
    trend: AnalyticsTrendPoint[];
    models: AnalyticsModelRow[];
    users: AnalyticsUserRow[];
    failures: AnalyticsFailureRow[];
};

export type AnalyticsFilters = {
    from?: string;
    to?: string;
    tz?: string;
    userId?: string;
    model?: string;
    channelId?: string;
    capability?: string;
};

export async function fetchAdminAnalytics(token: string, filters: AnalyticsFilters = {}) {
    return apiGet<AdminAnalytics>("/api/admin/analytics/overview", compactApiParams(filters as Record<string, never>), token);
}

export async function exportAdminAnalytics(token: string, filters: AnalyticsFilters = {}) {
    return apiDownloadBlob("/api/admin/analytics/export.csv", compactApiParams(filters as Record<string, never>), token);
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
    return apiPost<AdminSettings>("/api/admin/settings/payment", settings, token);
}

export type TopupSaleStrategy = "unlimited" | "periodic" | "inventory" | "timed";
export type TopupProductKind = "credits" | "storage" | "membership";
export type AdminTopupProduct = {
    id: string;
    name: string;
    description?: string;
    kind: TopupProductKind;
    amountFen: number;
    currency: string;
    creditsMicrocredits: number;
    storageBytes: number;
    storageDurationDays: number;
    membershipGroup?: string;
    membershipDays?: number;
    enabled: boolean;
    sortOrder: number;
    saleStrategy: TopupSaleStrategy;
    periodDays?: number;
    periodPurchaseLimit?: number;
    stockTotal?: number;
    stockRemaining?: number;
    saleStartAt?: string;
    saleEndAt?: string;
    saleStatus?: string;
    canPurchase?: boolean;
};

export async function fetchAdminTopupProducts(token: string, kind?: TopupProductKind) {
    return apiGet<AdminTopupProduct[]>("/api/admin/topup-products", kind ? { kind } : undefined, token);
}

export async function saveAdminTopupProduct(token: string, item: Partial<AdminTopupProduct>) {
    return apiPost<AdminTopupProduct>("/api/admin/topup-products", item, token);
}

export async function deleteAdminTopupProduct(token: string, id: string) {
    return apiDelete<{ ok: boolean }>(`/api/admin/topup-products/${encodeURIComponent(id)}`, token);
}

export async function fetchAdminPaymentOrders(token: string, query: AdminUserQuery & { status?: string } = {}) {
    return apiGet<AdminPaymentOrderList>("/api/admin/payment-orders", compactApiParams(query), token);
}

export type AdminPaymentConfigField = {
    name: string;
    type: string;
    label: string;
    required?: boolean;
    secret?: boolean;
    default?: string;
    description?: string;
};

export type AdminPaymentProviderView = {
    id: string;
    pluginId: string;
    name: string;
    icon?: string;
    checkoutMode?: string;
    enabled: boolean;
    configured: boolean;
    closeAfterMinutes: number;
    configId?: string;
    version: number;
    notifyUrl?: string;
    values: Record<string, string>;
    secretConfigured: Record<string, boolean>;
    configFields: AdminPaymentConfigField[];
    updatedAt?: string;
};

export type AdminPaymentReconcileRun = {
    id: string;
    providerId: string;
    configId?: string;
    billDate: string;
    kind?: string;
    status: "running" | "completed" | "failed" | string;
    matchItems: number;
    recoveredItems: number;
    errorItems: number;
    scanned?: number;
    error?: string;
    startedAt?: string;
    completedAt?: string;
    createdAt: string;
};

export type AdminPaymentReconcileItem = {
    id: string;
    runId: string;
    paymentOrderId?: string;
    merchantOrderNo: string;
    providerId?: string;
    providerTradeNo?: string;
    amountFen?: number;
    currency?: string;
    result: string;
    detail?: string;
    createdAt: string;
};

export type AdminPaymentReconciliationQuery = {
    providerId?: string;
    status?: string;
    from?: string;
    to?: string;
    page?: number;
    pageSize?: number;
};

export type AdminPaymentSyncPendingResult = {
    scanned: number;
    synced: number;
    paid: number;
    closed: number;
    failedCount: number;
    failed?: { id: string; message: string }[];
};

export async function fetchAdminPaymentProviders(token: string) {
    return apiGet<AdminPaymentProviderView[]>("/api/admin/payment-providers", undefined, token);
}

export async function updateAdminPaymentProviderConfig(token: string, providerId: string, body: { enabled: boolean; closeAfterMinutes: number; values: Record<string, string> }) {
    return apiPut<AdminPaymentProviderView>(`/api/admin/payment-providers/${encodeURIComponent(providerId)}/config`, body, token);
}

export async function syncAdminPendingPaymentOrders(token: string) {
    return apiPost<AdminPaymentSyncPendingResult>("/api/admin/payment-orders/sync-pending", {}, token);
}

export async function runAdminPaymentTradeBillReconciliation(token: string, payload: { providerId: string; billDate: string }) {
    return apiPost<AdminPaymentReconcileRun>("/api/admin/payment-reconcile/trade-bill", payload, token);
}

export async function fetchAdminPaymentReconciliations(token: string, query: AdminPaymentReconciliationQuery = {}) {
    return apiGet<{ runs: AdminPaymentReconcileRun[]; total: number; page: number; pageSize: number }>("/api/admin/payment-reconcile/runs", compactApiParams(query), token);
}

export async function fetchAdminPaymentReconcileItems(token: string, runId: string, result?: string) {
    return apiGet<{ run: AdminPaymentReconcileRun; items: AdminPaymentReconcileItem[]; total: number }>(
        `/api/admin/payment-reconcile/${encodeURIComponent(runId)}/items`,
        compactApiParams({ result: result && result !== "all" ? result : undefined }),
        token,
    );
}

export async function syncAdminPaymentOrder(token: string, orderId: string) {
    return apiPost<AdminPaymentOrder>(`/api/admin/payment-orders/${encodeURIComponent(orderId)}/sync`, {}, token);
}

export async function closeAdminPaymentOrder(token: string, orderId: string) {
    return apiPost<AdminPaymentOrder>(`/api/admin/payment-orders/${encodeURIComponent(orderId)}/close`, {}, token);
}

export type AdminSiteSettingPayload = {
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

export type AdminRuntimeResourcePolicy = {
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

export type AdminRuntimeStoragePolicy = {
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

export async function fetchAdminRuntimePolicy(token: string) {
    return apiGet<AdminRuntimePolicy>("/api/admin/runtime-policy", undefined, token);
}

export async function saveAdminRuntimePolicy(token: string, body: AdminRuntimePolicy) {
    return apiPut<AdminRuntimePolicy>("/api/admin/runtime-policy", body, token);
}

export async function resetAdminRuntimePolicy(token: string) {
    return apiPost<AdminRuntimePolicy>("/api/admin/runtime-policy/reset", {}, token);
}

export type AdminStorageObject = {
    id: string;
    locationId?: string;
    providerId?: string;
    provider?: string;
    vendor?: string;
    endpoint?: string;
    bucket?: string;
    objectKey?: string;
    kind?: string;
    status?: string;
    fileUrl?: string;
    mimeType?: string;
    bytes?: number;
    size?: number;
    width?: number;
    height?: number;
    durationMs?: number;
    createdBy?: string;
    userId?: string;
    userName?: string;
    createdAt?: string;
};

export type AdminStorageStats = {
    objectCount?: number;
    resourceCount?: number;
    readyCount?: number;
    bytes?: number;
    logicalBytes?: number;
    physicalBytes?: number;
    localBytes?: number;
    remoteBytes?: number;
    byKind?: Array<{ key: string; count: number; bytes: number }>;
    byProvider?: Array<{ key: string; count: number; bytes: number }>;
    offload?: {
        pending?: number;
        processing?: number;
        failed?: number;
        pendingBytes?: number;
        oldestPending?: string;
        lastErrorCode?: string;
    };
};

export type AdminStorageObjectListResponse = {
    items: AdminStorageObject[];
    total: number;
    bytes: number;
};

export async function fetchAdminStorageObjects(token: string, query: { userId?: string; user?: string; keyword?: string; kind?: string; status?: string; provider?: string; page?: number; pageSize?: number } = {}) {
    return apiGet<AdminStorageObjectListResponse>("/api/admin/storage/objects", compactApiParams(query), token);
}

export async function fetchAdminStorageStats(token: string) {
    return apiGet<AdminStorageStats>("/api/admin/storage/stats", undefined, token);
}

export async function deleteAdminStorageObjects(token: string, ids: string[]) {
    return apiPost<{
        deleted: string[];
        blocked: Array<{ id: string; reason: string; references: Array<{ kind: string; id: string; title: string }> }>;
    }>("/api/admin/storage/objects/delete", { ids }, token);
}

export type AdminResourceOffloadJob = {
    id: string;
    resourceId: string;
    userId: string;
    localObjectKey: string;
    targetProvider: string;
    status: string;
    attempts: number;
    lastErrorCode: string;
    lastError: string;
    createdAt: string;
    updatedAt: string;
};

export async function fetchAdminOffloadJobs(token: string, query: AdminUserQuery & { status?: string } = {}) {
    return apiGet<{ items: AdminResourceOffloadJob[]; total: number }>("/api/admin/storage/offload-jobs", compactApiParams(query), token);
}

export async function cancelAdminOffloadJob(token: string, id: string) {
    return apiPost<AdminResourceOffloadJob>(`/api/admin/storage/offload-jobs/${encodeURIComponent(id)}/cancel`, {}, token);
}

export type AdminUserStorageGrant = {
    id: string;
    userId: string;
    source: string;
    bytes: number;
    durationDays: number;
    startsAt: string;
    expiresAt?: string;
    note?: string;
    createdAt: string;
    revokedAt?: string;
    revokeReason?: string;
    productName?: string;
};

export async function fetchAdminUserStorage(token: string, userId: string) {
    return apiGet<{ usage: AdminUserStorageSummary | null; metrics?: AdminUserStorageMetrics; grants: AdminUserStorageGrant[] }>(`/api/admin/users/${encodeURIComponent(userId)}/storage`, undefined, token);
}

export async function grantAdminUserStorage(token: string, userId: string, body: { bytes: number; durationDays: number; note?: string }) {
    return apiPost<AdminUserStorageGrant>(`/api/admin/users/${encodeURIComponent(userId)}/storage/grants`, body, token);
}

export async function revokeAdminUserStorageGrant(token: string, grantId: string, reason: string) {
    return apiPost<AdminUserStorageGrant>(`/api/admin/storage/grants/${encodeURIComponent(grantId)}/revoke`, { reason }, token);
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

export type AdminUserGroupBadgeStyle = "none" | "vip" | "svip";

export type AdminUserGroupModelOverride = {
    modelKey: string;
    ratioBasisPoints: number;
    pointsPerUsdMicrocredits: number;
    pointsPerCnyMicrocredits: number;
};

export type AdminUserGroup = {
    id: string;
    code: string;
    name: string;
    description: string;
    badgeLabel: string;
    badgeStyle: AdminUserGroupBadgeStyle;
    sortOrder: number;
    ratioBasisPoints: number;
    pointsPerUsdMicrocredits: number;
    pointsPerCnyMicrocredits: number;
    allChannels: boolean;
    channelIds: string[];
    modelOverrides: AdminUserGroupModelOverride[];
    isDefault?: boolean;
    userCount?: number;
    createdAt?: string;
    updatedAt?: string;
};

export type AdminUserGroupPayload = {
    code?: string;
    name: string;
    description?: string;
    badgeLabel?: string;
    badgeStyle?: AdminUserGroupBadgeStyle;
    sortOrder?: number;
    ratioBasisPoints?: number;
    pointsPerUsdMicrocredits?: number;
    pointsPerCnyMicrocredits?: number;
    allChannels?: boolean;
    channelIds?: string[];
    modelOverrides?: AdminUserGroupModelOverride[];
};

export async function fetchAdminUserGroups(token: string) {
    return apiGet<{ groups: AdminUserGroup[] }>("/api/admin/user-groups", undefined, token);
}

export async function createAdminUserGroup(token: string, item: AdminUserGroupPayload) {
    return apiPost<AdminUserGroup>("/api/admin/user-groups", item, token);
}

export async function saveAdminUserGroup(token: string, id: string, item: AdminUserGroupPayload) {
    return apiPost<AdminUserGroup>(`/api/admin/user-groups/${encodeURIComponent(id)}`, item, token);
}

export async function deleteAdminUserGroup(token: string, id: string) {
    return apiDelete<{ deleted: boolean }>(`/api/admin/user-groups/${encodeURIComponent(id)}`, token);
}

export type AdminRedeemCapability = "" | "image" | "video";

export type AdminRedeemBatch = {
    id: string;
    amountMicrocredits: number;
    count: number;
    note: string;
    onePerUser: boolean;
    allowedCapability: AdminRedeemCapability;
    createdBy: string;
    expiresAt: string;
    createdAt: string;
    availableCount: number;
    redeemedCount: number;
    disabledCount: number;
    expiredCount: number;
};

export type AdminRedeemBatchCreatePayload = {
    amountCredits: number;
    count: number;
    note?: string;
    onePerUser?: boolean;
    allowedCapability?: AdminRedeemCapability;
    expiresAt?: string;
};

export type AdminRedeemBatchCreateResult = {
    batch: AdminRedeemBatch;
    codes: string[];
};

export async function fetchAdminRedeemBatches(token: string) {
    return apiGet<{ items: AdminRedeemBatch[] }>("/api/admin/redeem-batches", undefined, token);
}

export async function createAdminRedeemBatch(token: string, payload: AdminRedeemBatchCreatePayload) {
    return apiPost<AdminRedeemBatchCreateResult>("/api/admin/redeem-batches", payload, token);
}

export async function disableAdminRedeemBatch(token: string, id: string) {
    return apiPost<{ disabled: boolean }>(`/api/admin/redeem-batches/${encodeURIComponent(id)}/disable`, {}, token);
}

export type MembershipTerm = "week" | "month" | "quarter" | "year";

export type MembershipCard = {
    term: MembershipTerm;
    enabled: boolean;
    currency: string;
    amountFen: number;
    membershipGroup: string;
    creditsMicrocredits: number;
    durationDays: number;
    name: string;
};

export type MembershipPeriod = {
    id: string;
    userId: string;
    groupCode: string;
    startsAt: string;
    endsAt: string;
    source: string;
    orderId: string;
    createdAt: string;
};

export type MembershipStatus = {
    salesEnabled: boolean;
    storageSalesEnabled?: boolean;
    baseGroup: string;
    effectiveGroup: string;
    endsAt: string;
    periods: MembershipPeriod[] | null;
    cards: MembershipCard[] | null;
    allCards: MembershipCard[] | null;
};

export type MembershipSalesSetting = {
    salesEnabled: boolean;
};

export async function fetchMembershipSales(token: string) {
    return apiGet<MembershipStatus>("/api/payments/membership", undefined, token);
}

export async function saveMembershipSales(token: string, salesEnabled: boolean) {
    return apiPut<MembershipSalesSetting>("/api/admin/payments/membership/sales", { salesEnabled }, token);
}

export async function saveStorageSales(token: string, salesEnabled: boolean) {
    return apiPut<MembershipSalesSetting>("/api/admin/payments/storage/sales", { salesEnabled }, token);
}

export async function saveMembershipCard(token: string, term: MembershipTerm, card: MembershipCard) {
    return apiPut<MembershipCard>(`/api/admin/payments/membership/cards/${encodeURIComponent(term)}`, { ...card, term }, token);
}

export type AdminAuditEvent = {
    id: string;
    actorUserId: string;
    action: string;
    targetType: string;
    targetId: string;
    summary: string;
    metadataJson: string;
    createdAt: string;
};

export async function fetchAdminAuditEvents(token: string, query: AdminUserQuery = {}) {
    return apiGet<{ items: AdminAuditEvent[]; total: number }>("/api/admin/audit-events", compactApiParams(query), token);
}

export type AdminImagePriceTier = {
    maxPixels: number;
    unitPriceMicrocredits: number;
};

export type AdminImagePricing = {
    inputPriceMicrocredits: number;
    freeInputImages: number;
    outputTiers: AdminImagePriceTier[];
};

export type AdminCreditPolicy = {
    defaultMultiplierBasisPoints: number;
    modelMultiplierBasisPoints: Record<string, number>;
    signupBonusMicrocredits?: number;
    checkinBonusMicrocredits?: number;
};

export type AdminBillingAutoRefundSetting = {
    enabled: boolean;
    updatedAt?: string;
};

export async function fetchAdminCreditPolicy(token: string) {
    return apiGet<AdminCreditPolicy>("/api/admin/credit-policy", undefined, token);
}

export type FeatureAvailability = {
    customChannelsEnabled: boolean;
    creditsEnabled: boolean;
    frontendModelsEnabled: boolean;
    pluginCenterEnabled: boolean;
    systemPluginsVisibleToUsers: boolean;
};

export async function fetchAdminFeatureAvailability(token: string) {
    return apiGet<{ features: FeatureAvailability }>("/api/admin/settings/features", undefined, token);
}

export async function saveAdminFeatureAvailability(token: string, features: FeatureAvailability) {
    return apiPut<{ features: FeatureAvailability }>("/api/admin/settings/features", { features }, token);
}

export async function fetchAdminBillingAutoRefund(token: string) {
    return apiGet<{ setting: AdminBillingAutoRefundSetting }>("/api/admin/settings/billing-auto-refund", {}, token);
}

export async function saveAdminBillingAutoRefund(token: string, enabled: boolean) {
    return apiPost<{ setting: AdminBillingAutoRefundSetting }>("/api/admin/settings/billing-auto-refund", { enabled }, token);
}

export async function saveAdminCreditPolicy(token: string, policy: AdminCreditPolicy) {
    return apiPost<AdminCreditPolicy>("/api/admin/credit-policy", policy, token);
}

export type AdminBillingImageUsage = {
    inputImages: number;
    outputs: { index: number; width: number; height: number }[];
    source?: string;
};

export type AdminBillingOrder = {
    id: string;
    userId: string;
    modelKey?: string;
    model?: string;
    scene?: string;
    capability?: string;
    billingMode?: string;
    status: string;
    quantity?: number;
    amountMicrocredits?: number;
    reservedAmountMicrocredits: number;
    actualAmountMicrocredits?: number;
    inputTokens?: number;
    outputTokens?: number;
    cachedTokens?: number;
    cacheWriteTokens?: number;
    usageSource?: string;
    providerRequestId?: string;
    error?: string;
    note?: string;
    createdAt: string;
    userAccount?: string;
    userDisplayName?: string;
    imageUsage?: AdminBillingImageUsage | null;
    imageMaxOutputImages?: number;
};

export async function fetchAdminBillingOrders(token: string, query: { status?: string; keyword?: string; page?: number; pageSize?: number } = {}) {
    return apiGet<{ orders: AdminBillingOrder[]; total: number }>("/api/admin/billing-orders", { status: query.status || "review", keyword: query.keyword, page: query.page || 1, pageSize: query.pageSize || 20 }, token);
}

export async function resolveAdminBillingOrder(token: string, id: string, action: "settle" | "refund", note?: string) {
    return apiPost<boolean>(`/api/admin/billing-orders/${encodeURIComponent(id)}/resolve`, { action, note }, token);
}

export async function resolveAdminBillingOrders(token: string, ids: string[], action: "settle" | "refund", note: string) {
    return apiPost<{ resolvedCount: number; failed: { id: string; message: string }[] }>("/api/admin/billing-orders/batch-resolve", { ids, action, note }, token);
}
