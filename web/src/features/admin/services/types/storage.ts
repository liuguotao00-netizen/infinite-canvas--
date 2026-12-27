export type AdminStorageObject = {
    id: string;
    provider?: string;
    endpoint?: string;
    bucket?: string;
    objectKey?: string;
    kind?: string;
    status?: string;
    fileUrl?: string;
    mimeType?: string;
    bytes?: number;
    width?: number;
    height?: number;
    durationMs?: number;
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
    byKind?: Array<{ kind?: string; key: string; count: number; logicalBytes?: number; physicalBytes?: number; bytes: number }>;
    byProvider?: Array<{ provider?: string; key: string; count: number; logicalBytes?: number; physicalBytes?: number; bytes: number }>;
    offload?: {
        pending?: number;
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
