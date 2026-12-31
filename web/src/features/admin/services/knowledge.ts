import { apiDelete, apiGet, apiPatch, apiPost, compactApiParams } from "@/shared/api/client";
import type { KnowledgeEntryItem, KnowledgeReviewStatus, KnowledgeSourceItem } from "@/shared/types/knowledge";

/** 管理后台知识库统计与知识源概览响应（对齐 GET /api/admin/knowledge/stats）。 */
export type AdminKnowledgeStats = {
    sourceCount: number;
    entryCount: number;
    approvedCount: number;
    pendingCount: number;
    rejectedCount: number;
    expiredCount: number;
    lastSyncDuplicateCount: number;
    categoryCoverage: Record<string, number>;
    domainCoverage: Record<string, number>;
    sources: KnowledgeSourceItem[];
};

/** 补齐内置知识包同步响应（对齐 POST /api/admin/knowledge/sources/resync）。 */
export type AdminKnowledgeResyncResult = {
    bundleHash: string;
    sourcesInserted: number;
    sourcesUpdated: number;
    entriesInserted: number;
    entriesUpdated: number;
    skipped: boolean;
};

/** 知识条目分页查询参数（对齐 GET /api/admin/knowledge/entries）。 */
export type AdminKnowledgeEntryQuery = {
    keyword?: string;
    domain?: string;
    reviewStatus?: KnowledgeReviewStatus;
    sourceId?: string;
    expiredOnly?: boolean;
    page?: number;
    limit?: number;
};

/** 知识条目分页查询结果。 */
export type AdminKnowledgeEntryPage = {
    items: KnowledgeEntryItem[];
    total: number;
    page: number;
    limit: number;
};

/** 新建或更新系统知识条目请求体（对齐 POST / PATCH /api/admin/knowledge/entries）。 */
export type AdminKnowledgeEntryPayload = {
    sourceId?: string;
    knowledgeDomain: string;
    entryType: string;
    title: string;
    guidance: string;
    category?: string;
    platforms?: string[];
    tags?: string[];
    languages?: string[];
    sourceUrl?: string;
    trustLevel?: string;
    reviewStatus?: KnowledgeReviewStatus;
    validUntil?: string;
    /** 编辑条目时清空原有有效期必须显式传 true，避免 undefined 被忽略。 */
    clearValidUntil?: boolean;
};

/** 获取管理后台知识库统计概览与全部系统知识源。 */
export function fetchAdminKnowledgeStats(signal?: AbortSignal) {
    return apiGet<AdminKnowledgeStats>("/api/admin/knowledge/stats", undefined, signal);
}

/** 启用或停用指定系统知识源。 */
export function toggleAdminKnowledgeSource(id: string, enabled: boolean) {
    return apiPatch<KnowledgeSourceItem>(`/api/admin/knowledge/sources/${encodeURIComponent(id)}`, { enabled });
}

/** 触发补齐/重同步系统内置知识包。 */
export function resyncAdminKnowledgeSources() {
    return apiPost<AdminKnowledgeResyncResult>("/api/admin/knowledge/sources/resync", {});
}

/** 分页查询系统知识条目列表。 */
export function fetchAdminKnowledgeEntries(query: AdminKnowledgeEntryQuery = {}, signal?: AbortSignal) {
    return apiGet<AdminKnowledgeEntryPage>(
        "/api/admin/knowledge/entries",
        compactApiParams({
            keyword: query.keyword?.trim() || undefined,
            domain: query.domain || undefined,
            reviewStatus: query.reviewStatus || undefined,
            sourceId: query.sourceId || undefined,
            expiredOnly: query.expiredOnly ? true : undefined,
            page: query.page ?? 1,
            limit: query.limit ?? 20,
        }),
        signal,
    );
}

/** 新建系统知识条目。 */
export function createAdminKnowledgeEntry(payload: AdminKnowledgeEntryPayload) {
    return apiPost<KnowledgeEntryItem>("/api/admin/knowledge/entries", payload);
}

/** 更新指定系统知识条目。 */
export function updateAdminKnowledgeEntry(id: string, payload: Partial<AdminKnowledgeEntryPayload>) {
    return apiPatch<KnowledgeEntryItem>(`/api/admin/knowledge/entries/${encodeURIComponent(id)}`, payload);
}

/** 删除指定系统知识条目。 */
export function deleteAdminKnowledgeEntry(id: string) {
    return apiDelete<boolean>(`/api/admin/knowledge/entries/${encodeURIComponent(id)}`);
}

/** 离线批量导入系统知识条目请求体（对齐 POST /api/admin/knowledge/entries/import）。 */
export type AdminKnowledgeImportPayload = {
    sourceId?: string;
    sourceName?: string;
    format: "json" | "markdown";
    content: string;
    defaultDomain?: string;
    defaultEntryType?: string;
    defaultCategory?: string;
    defaultReviewStatus?: KnowledgeReviewStatus;
};

/** 离线批量导入系统知识条目响应（对齐 POST /api/admin/knowledge/entries/import）。 */
export type AdminKnowledgeImportResponse = {
    sourceId: string;
    sourceName: string;
    imported: number;
    duplicates: number;
    skipped: number;
    errors?: string[];
};

/** 离线批量导入 JSON / Markdown 系统知识包。 */
export function importAdminKnowledgeEntries(payload: AdminKnowledgeImportPayload) {
    return apiPost<AdminKnowledgeImportResponse>("/api/admin/knowledge/entries/import", payload);
}

/** 行业品类分类树节点（对齐 GET /api/admin/knowledge/categories）。 */
export type KnowledgeCategoryNode = {
    id: string;
    parentId: string;
    rootId: string;
    name: string;
    nameEn: string;
    path: string;
    pathEn: string;
    depth: number;
    children: number;
    descendants: number;
};

/** 行业品类对应的创作方法手册。 */
export type KnowledgeCategoryPlaybook = {
    id: string;
    group: string;
    designKey: string;
    scene: string;
    focus: string;
    typography: string;
    layout: string;
    story: string;
};

/** 单条行业品类检索/钻取结果，包含归属创作方法与继承范围。 */
export type KnowledgeCategoryMatch = {
    node: KnowledgeCategoryNode;
    confidence?: string;
    methodAncestorId: string;
    methodScope: "specific" | "inherited" | string;
    group: string;
    playbook: KnowledgeCategoryPlaybook;
};

/** 行业品类数据源元信息（版本、许可证与规模统计）。 */
export type KnowledgeCategorySourceMeta = {
    version: string;
    commit: string;
    url: string;
    license: string;
    nodes: number;
    roots: number;
    leaves: number;
    level2: number;
};

/** 行业品类覆盖统计与方法边界说明。 */
export type KnowledgeCategoryCoverage = {
    source: KnowledgeCategorySourceMeta;
    industryMethods: number;
    specializedAncestors: number;
    coverageBoundary: string;
};

/** 行业品类分页查询参数（对齐 GET /api/admin/knowledge/categories）。 */
export type AdminKnowledgeCategoryQuery = {
    parent?: string;
    query?: string;
    page?: number;
    limit?: number;
};

/** 行业品类分页查询响应（对齐 GET /api/admin/knowledge/categories）。 */
export type AdminKnowledgeCategoryPageResponse = {
    nodes: KnowledgeCategoryMatch[];
    total: number;
    page: number;
    limit: number;
    lineage: KnowledgeCategoryNode[];
    coverage: KnowledgeCategoryCoverage;
};

/** 审核指定系统知识条目（approved / rejected / pending）。 */
export function reviewAdminKnowledgeEntry(id: string, reviewStatus: KnowledgeReviewStatus) {
    return apiPost<KnowledgeEntryItem>(`/api/admin/knowledge/entries/${encodeURIComponent(id)}/review`, { reviewStatus });
}

/** 分页查询、搜索或按父节点下钻行业品类目录及对应创作方法。 */
export function fetchAdminKnowledgeCategories(query: AdminKnowledgeCategoryQuery = {}, signal?: AbortSignal) {
    return apiGet<AdminKnowledgeCategoryPageResponse>(
        "/api/admin/knowledge/categories",
        compactApiParams({
            parent: query.parent?.trim() || undefined,
            query: query.query?.trim() || undefined,
            page: query.page ?? 1,
            limit: query.limit ?? 40,
        }),
        signal,
    );
}
