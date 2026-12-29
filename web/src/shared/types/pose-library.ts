/** 姿势参考库筛选计数项。 */
export type PoseLibraryFacet = {
    name: string;
    count: number;
};

/** 单个姿势视角条目。 */
export type PoseLibraryItem = {
    id: string;
    angle: string;
    width: number;
    height: number;
    version: number;
};

/** 同组多视角聚合后的姿势卡片。 */
export type PoseLibraryPose = {
    key: string;
    code: string;
    name: string;
    system: string;
    category: string;
    items: PoseLibraryItem[];
};

/** 姿势参考库三层逐级收窄筛选计数。 */
type PoseLibraryFacets = {
    systems: PoseLibraryFacet[];
    categories: PoseLibraryFacet[];
    angles: PoseLibraryFacet[];
};

/** 用户侧姿势参考库分页响应（隐藏来源署名）。 */
export type PoseLibraryCatalogPage = {
    poses: PoseLibraryPose[];
    total: number;
    page: number;
    pageSize: number;
    facets: PoseLibraryFacets;
};

/** 复制到当前用户个人资源后的返回条目。 */
type PoseLibraryCopiedItem = {
    itemId: string;
    name: string;
    angle: string;
    resource: {
        id: string;
        storageKey: string;
        url: string;
        width: number;
        height: number;
        size: number;
        mimeType: string;
    };
};

export type PoseLibraryCopyResponse = {
    items: PoseLibraryCopiedItem[];
};

/** 姿势库全局统计指标。 */
export type PoseLibraryStats = {
    total: number;
    ready: number;
    pending: number;
    failed: number;
    enabled: number;
};

/** 姿势来源元信息（仅管理端可见）。 */
type AdminPoseLibrarySource = {
    key: string;
    name: string;
    attribution: string;
    homepage: string;
    baseUrl: string;
};

/** 管理端按体系聚合统计项。 */
export type AdminPoseLibrarySystem = {
    sourceKey: string;
    system: string;
    total: number;
    ready: number;
    pending: number;
    failed: number;
    enabled: number;
};

export type PoseLibraryItemStatus = "pending" | "ready" | "failed";

/** 管理端姿势明细行。 */
export type AdminPoseLibraryItem = {
    id: string;
    sourceKey: string;
    itemKey: string;
    groupKey: string;
    code: string;
    system: string;
    category: string;
    name: string;
    angle: string;
    keywords: string;
    sortOrder: number;
    enabled: boolean;
    status: PoseLibraryItemStatus;
    errorMessage: string;
    width: number;
    height: number;
    mimeType: string;
    sizeBytes: number;
    version: number;
    syncedAt?: string | null;
    createdAt: string;
    updatedAt: string;
};

/** 管理端列表与聚合总览响应。 */
export type AdminPoseLibraryPageResponse = {
    items: AdminPoseLibraryItem[];
    total: number;
    page: number;
    pageSize: number;
    stats: PoseLibraryStats;
    sources: AdminPoseLibrarySource[];
    systems: AdminPoseLibrarySystem[];
};

export type PoseLibraryBulkAction = "enable" | "disable" | "resync" | "delete";

export type AdminPoseLibraryBulkResponse = {
    affected: number;
};

type PoseLibraryPackSystemPreview = {
    name: string;
    count: number;
    imported?: boolean;
};

export type AdminPoseLibraryImportPreview = {
    format: string;
    source: AdminPoseLibrarySource;
    total: number;
    systems: PoseLibraryPackSystemPreview[];
    invalid?: string[];
};

export type AdminPoseLibraryImportResponse = {
    source: AdminPoseLibrarySource;
    format: string;
    total: number;
    created: number;
    updated: number;
    skipped: number;
    invalid?: string[];
    systems: PoseLibraryPackSystemPreview[];
};

type AdminPoseLibrarySyncFailure = {
    id: string;
    name: string;
    message: string;
};

export type AdminPoseLibrarySyncResponse = {
    processed: number;
    succeeded: number;
    failed: number;
    failures?: AdminPoseLibrarySyncFailure[];
    stats: PoseLibraryStats;
};
