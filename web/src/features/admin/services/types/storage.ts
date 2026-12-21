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
