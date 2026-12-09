import type { ModelChannelProtocol } from "@/lib/model-channel";
import type { ModelCapabilities } from "@/stores/use-config-store";
import type { WorkflowEntry, WorkflowSummary } from "@/lib/workflow-channel";
import { apiDelete, apiGet, apiPost, apiPut, compactApiParams } from "@/services/api/request";
import type { Prompt, PromptCategory, PromptListResponse } from "@/services/api/prompts";
import type { AgentSkill, AgentSkillFile } from "@/services/api/agent-skills";
import type { CreativeWorkflowRecord } from "@/services/api/user-config";
import type { WorkflowCatalog } from "@/lib/workflow-catalog";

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
    pool?: string;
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
    role?: string;
    status?: string;
    group?: string;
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
    created_at?: string;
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
        createdAt: item.createdAt || item.created_at,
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

export async function adjustAdminUserCredits(token: string, id: string, credits: number, note?: string) {
    return apiPost<AdminUser>(`/api/admin/users/${encodeURIComponent(id)}/credits`, { credits, note }, token);
}

export async function adjustAdminUserPoolCredits(token: string, id: string, body: { pool?: AdminCreditPool; credits?: number; deltaCredits?: number; note: string }) {
    const delta = body.deltaCredits ?? body.credits ?? 0;
    return apiPost<{ userId?: string; account?: AdminCreditAccount }>(
        `/api/admin/users/${encodeURIComponent(id)}/credits/adjust`,
        {
            pool: body.pool || "general",
            credits: delta,
            deltaCredits: delta,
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
    type: "s3";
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
        localOffloadBudgetBytes: number;
        offloadEnabled: boolean;
        autoSyncAllAssets: boolean;
        providers: AdminStorageProvider[];
        legacyProviders?: AdminStorageProvider[];
        capacityCheck: {
            enabled: boolean;
            cron: string;
        };
        capacityLimitBytes: number;
    };
    runtime: AdminRuntimePolicy;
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
    payPriceCents: number;
    currency?: string;
    status: string;
    channel?: string;
    outTradeNo: string;
    tradeNo?: string;
    paidAt?: string;
    createdAt: string;
    updatedAt?: string;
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

export async function syncAdminPaymentOrder(token: string, orderId: string) {
    return apiPost<AdminPaymentOrder>(`/api/admin/payment-orders/${encodeURIComponent(orderId)}/sync`, {}, token);
}

export async function closeAdminPaymentOrder(token: string, orderId: string) {
    return apiPost<AdminPaymentOrder>(`/api/admin/payment-orders/${encodeURIComponent(orderId)}/close`, {}, token);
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
    providerId: string;
    vendor?: string;
    endpoint?: string;
    bucket: string;
    objectKey: string;
    kind?: string;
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

export async function fetchAdminStorageObjects(
    token: string,
    query: { userId?: string; keyword?: string; kind?: string; provider?: string; page?: number; pageSize?: number } = {},
) {
    return apiGet<AdminStorageObjectListResponse>("/api/admin/storage/objects", compactApiParams(query), token);
}

export async function fetchAdminStorageStats(token: string) {
    return apiGet<{
        objectCount: number;
        bytes: number;
        byKind: Array<{ key: string; count: number; bytes: number }>;
        byProvider: Array<{ key: string; count: number; bytes: number }>;
        offload: Record<string, number>;
    }>("/api/admin/storage/stats", undefined, token);
}

export async function deleteAdminStorageObjects(token: string, ids: string[]) {
    return apiPost<{
        deleted: string[];
        blocked: Array<{ id: string; reason: string; references: Array<{ kind: string; id: string; title: string }> }>;
    }>("/api/admin/storage/objects/delete", { ids }, token);
}

export async function fetchAdminStorageUsage(token: string, userId?: string) {
    return apiGet<{ bytes: number; userId?: string }>("/api/admin/storage/usage", compactApiParams({ userId }), token);
}

export async function deleteAdminStorageObject(token: string, id: string, mode: "remote" | "index") {
    return apiDelete<boolean>(`/api/admin/storage/objects/${encodeURIComponent(id)}?mode=${encodeURIComponent(mode)}`, token);
}

export type AdminStorageOffloadJob = {
    id: string;
    objectId: string;
    userId: string;
    localKey: string;
    targetProviderId: string;
    status: string;
    attempts: number;
    lastErrorCode: string;
    lastError: string;
    createdAt: string;
    updatedAt: string;
};

export async function fetchAdminOffloadJobs(token: string, query: AdminUserQuery & { status?: string } = {}) {
    return apiGet<{ items: AdminStorageOffloadJob[]; total: number }>("/api/admin/storage/offload-jobs", compactApiParams(query), token);
}

export async function cancelAdminOffloadJob(token: string, id: string) {
    return apiPost<AdminStorageOffloadJob>(`/api/admin/storage/offload-jobs/${encodeURIComponent(id)}/cancel`, {}, token);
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

export type AdminLogicalModelPriceTier = {
    id?: string;
    modelId?: string;
    name: string;
    selectorJson?: string;
    billingMode: string;
    unitPriceMicrocredits: number;
    inputTokenPriceMicrocredits?: number;
    outputTokenPriceMicrocredits?: number;
    cachedTokenPriceMicrocredits?: number;
    cacheWriteTokenPriceMicrocredits?: number;
    imagePricing?: AdminImagePricing | null;
    priceConfigured?: boolean;
    enabled: boolean;
    sortOrder?: number;
    costPricing?: {
        configured?: boolean;
        unitPriceMicrocredits?: number;
        inputTokenPriceMicrocredits?: number;
        outputTokenPriceMicrocredits?: number;
    };
};

export type AdminLogicalModel = {
    id?: string;
    modelKey: string;
    displayName: string;
    capability: string;
    priceCurrency: string;
    billingMode: string;
    enabled: boolean;
    sortOrder?: number;
    remark?: string;
    priceTiers?: AdminLogicalModelPriceTier[];
    createdAt?: string;
    updatedAt?: string;
};

export type AdminCreditPolicy = {
    defaultMultiplierBasisPoints: number;
    modelMultiplierBasisPoints: Record<string, number>;
    signupBonusMicrocredits?: number;
    checkinBonusMicrocredits?: number;
};

export type AdminFinanceKPI = {
    settledOrders: number;
    revenueMicrocredits: number;
    costMicrocredits: number;
    profitMicrocredits?: number | null;
    profitMargin?: number | null;
};

export async function fetchAdminLogicalModels(token: string, includeDisabled = true) {
    return apiGet<AdminLogicalModel[]>("/api/admin/logical-models", { includeDisabled: includeDisabled ? "1" : "0" }, token);
}

export async function saveAdminLogicalModel(token: string, item: AdminLogicalModel) {
    return apiPost<AdminLogicalModel>("/api/admin/logical-models", item, token);
}

export async function deleteAdminLogicalModel(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/logical-models/${encodeURIComponent(id)}`, token);
}

export async function fetchAdminCreditPolicy(token: string) {
    return apiGet<AdminCreditPolicy>("/api/admin/credit-policy", undefined, token);
}

export async function saveAdminCreditPolicy(token: string, policy: AdminCreditPolicy) {
    return apiPost<AdminCreditPolicy>("/api/admin/credit-policy", policy, token);
}

export async function fetchAdminFinanceKPI(token: string, limit = 5000) {
    return apiGet<AdminFinanceKPI>("/api/admin/finance-kpi", { limit }, token);
}
