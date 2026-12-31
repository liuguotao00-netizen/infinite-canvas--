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
    channelKeyId?: string;
    channelKeyMasked?: string;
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
    firstTokenMs?: number;
    routeRun?: number;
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

export type AdminProviderTaskQueryResult = {
    task?: Record<string, unknown>;
    providerStatus: string;
    recovered: boolean;
    billingSettled: boolean;
    error?: string;
};

type AdminProviderTaskRecoveryItem = {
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

export type AdminAuditEvent = {
    id: string;
    actorUserId: string;
    actorUsername?: string;
    action: string;
    targetType: string;
    targetId: string;
    targetLabel?: string;
    summary: string;
    metadataJson: string;
    createdAt: string;
};

export type AdminAuditEventQuery = {
    startAt?: string;
    endAt?: string;
    action?: string;
    targetType?: string;
    actorUserId?: string;
    keyword?: string;
    page?: number;
    pageSize?: number;
};
