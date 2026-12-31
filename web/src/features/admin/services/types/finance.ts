export type AdminPaymentOrder = {
    id: string;
    userId: string;
    userDisplayName?: string;
    productName: string;
    productId?: string;
    productKind?: "credits" | "storage" | "membership" | string;
    creditsMicrocredits: number;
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

type AnalyticsFinance = {
    settledOrders: number;
    costedOrders: number;
    revenueMicrocredits: number;
    costMicrocredits: number;
    profitMicrocredits?: number | null;
    profitMargin?: number | null;
};

type AnalyticsTrendPoint = {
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

/** 附加指标分区可用状态：available=false 时 error 为查询失败原因，禁止按 0 展示。 */
type AnalyticsPartitionStatus = {
    available: boolean;
    error?: string;
};

/** 用户分析扩展指标各分区的独立可用状态，对应后端 AnalyticsExtrasStatus。 */
export type AnalyticsExtrasStatus = {
    agentMessages: AnalyticsPartitionStatus;
    canvasDays: AnalyticsPartitionStatus;
    assets: AnalyticsPartitionStatus;
    resources: AnalyticsPartitionStatus;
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
    extras: AnalyticsExtrasStatus;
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

type AdminPaymentConfigField = {
    name: string;
    type: string;
    label: string;
    required?: boolean;
    secret?: boolean;
    default?: string;
    description?: string;
    values?: string[];
};

type AdminPaymentExpiryPolicy = {
    defaultMinutes?: number;
    minMinutes?: number;
    maxMinutes?: number;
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
    expiryPolicy?: AdminPaymentExpiryPolicy;
    configId?: string;
    version: number;
    notifyUrl?: string;
    values: Record<string, string>;
    secretConfigured: Record<string, boolean>;
    configFields: AdminPaymentConfigField[];
    updatedAt?: string;
    /** 配置快照的插件版本与当前运行插件不一致时为 true，需重新保存配置后才能启用/下单。 */
    requiresReconfigure?: boolean;
};

export type AdminPaymentReconcileRun = {
    id: string;
    providerId: string;
    configId?: string;
    billDate: string;
    kind?: string;
    status: "running" | "completed" | "failed" | string;
    scanned: number;
    paid: number;
    closed: number;
    failed: number;
    matchItems: number;
    recoveredItems: number;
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
    providerTradeNo: string;
    amountFen: number;
    currency: string;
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
    failed?: { id: string; message: string }[] | null;
};

type AdminPaymentAnomalyStatus = "open" | "resolved" | "ignored";

type AdminPaymentAnomalyResolution = "manual_refund" | "waived" | "other" | "";

export type AdminPaymentAnomaly = {
    id: string;
    providerId: string;
    configId?: string;
    orderId: string;
    kind: string;
    providerTradeNo?: string;
    amountFen: number;
    currency: string;
    status: AdminPaymentAnomalyStatus;
    resolution?: AdminPaymentAnomalyResolution;
    resolutionNote?: string;
    externalRefundNo?: string;
    resolvedBy?: string;
    resolvedAt?: string;
    createdAt: string;
    updatedAt?: string;
};

export type AdminPaymentAnomalyList = {
    items: AdminPaymentAnomaly[];
    total: number;
    page: number;
    pageSize: number;
};

export type AdminPaymentAnomalyQuery = {
    status?: string;
    providerId?: string;
    orderId?: string;
    from?: string;
    to?: string;
    page?: number;
    pageSize?: number;
};

export type AdminPaymentAnomalyResolvePayload = {
    status: "resolved" | "ignored";
    resolution: "manual_refund" | "waived" | "other";
    resolutionNote: string;
    externalRefundNo?: string;
};

type AdminRedeemCapability = "" | "image" | "video";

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
    amountMicrocredits: number;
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

type MembershipPeriod = {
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

export type FeatureAvailability = {
    creditsEnabled: boolean;
    frontendModelsEnabled: boolean;
    pluginCenterEnabled: boolean;
    systemPluginsVisibleToUsers: boolean;
    localBridgeEnabled: boolean;
};

type AdminBillingImageUsage = {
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
