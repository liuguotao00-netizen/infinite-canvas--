import type { PromptCategory } from "@/shared/api/prompts";

export type AdminPromptCategory = PromptCategory;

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
    phone: string;
    status: "active" | "ban";
    lastLoginAt: string;
    createdAt: string;
    updatedAt: string;
    wechatId?: string;
    passwordUpdatedAt?: string;
    extra?: string;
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

/** 管理端用户更新白名单输入：只允许后端严格 DTO 可写字段，禁止直接展开 AdminUser。 */
export type AdminUserUpdateInput = {
    id?: string;
    username?: string;
    phone?: string;
    role?: "user" | "admin";
    status?: "active" | "ban";
    userGroup?: string;
    password?: string;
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

type AdminStorageMetricBlock = {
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

type AdminUserDetailCounts = {
    ledger?: number;
    tasks?: number;
    apiCalls?: number;
    audit?: number;
    recharge?: number;
    ledgerEntries?: number;
    auditEvents?: number;
};

/** 管理端用户详情外围分区查询错误；某键非空表示该分区失败，禁止按 0/空展示。 */
export type AdminUserDetailErrors = {
    storage?: string;
    ledger?: string;
    tasks?: string;
    apiCalls?: string;
    audit?: string;
    recharge?: string;
};

/** 详情接口内嵌用户投影：来自 AdminUserRecord，不含列表/保存响应的 credits 字段。 */
type AdminUserDetailUser = Omit<AdminUser, "credits"> & { credits?: number };

export type AdminUserDetail = {
    user: AdminUserDetailUser;
    creditAccount?: AdminCreditAccount;
    account?: AdminCreditAccount;
    userGroup?: AdminUserPublicGroup | string;
    storage?: AdminUserStorageSummary;
    storageUsage?: AdminUserStorageSummary;
    storageMetrics?: AdminUserStorageMetrics;
    counts?: AdminUserDetailCounts;
    errors?: AdminUserDetailErrors;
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

export type AdminAssetQuery = {
    keyword?: string;
    type?: string;
    tag?: string[];
    page?: number;
    pageSize?: number;
};

export type AdminUserGroupBadgeStyle = "none" | "vip" | "svip";

type AdminUserGroupModelOverride = {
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
