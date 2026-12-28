import { apiDelete, apiGet, compactApiParams } from "@/shared/api/client";
import type { ClientDiagnosticEvent } from "@/shared/lib/client-diagnostics";

/** 管理端客户端诊断列表查询参数（对齐 GET /api/admin/client-diagnostics）。 */
export type AdminClientDiagnosticQuery = {
    keyword?: string;
    userId?: string;
    projectId?: string;
    fingerprint?: string;
    from?: string;
    to?: string;
    tz?: string;
    page?: number;
    pageSize?: number;
};

/** 管理端客户端诊断列表项（不含大体积 payload，含同指纹聚合计数）。 */
export type AdminClientDiagnosticSummary = {
    id: string;
    userId: string;
    username: string;
    projectId: string;
    route: string;
    fingerprint: string;
    sameFingerprintCount: number;
    summary: string;
    errorCount: number;
    userAgent: string;
    createdAt: string;
};

type AdminClientDiagnosticPayload = {
    context?: Record<string, unknown>;
    events: ClientDiagnosticEvent[];
};

/** 管理端客户端诊断详情（含完整脱敏 payload）。 */
export type AdminClientDiagnosticDetail = AdminClientDiagnosticSummary & {
    payload: AdminClientDiagnosticPayload;
};

type AdminClientDiagnosticPage = {
    items: AdminClientDiagnosticSummary[];
    total: number;
    page: number;
    pageSize: number;
};

type AdminClientDiagnosticCleanupResult = {
    retentionDays: number;
    removed: number;
};

/** 分页查询管理端客户端诊断报告列表。 */
export async function fetchAdminClientDiagnostics(query: AdminClientDiagnosticQuery = {}, signal?: AbortSignal) {
    return apiGet<AdminClientDiagnosticPage>("/api/admin/client-diagnostics", compactApiParams(query), signal);
}

/** 获取单条客户端诊断报告完整详情。 */
export async function fetchAdminClientDiagnosticDetail(id: string, signal?: AbortSignal) {
    return apiGet<AdminClientDiagnosticDetail>(`/api/admin/client-diagnostics/${encodeURIComponent(id)}`, undefined, signal);
}

/** 清理过期客户端诊断报告（retentionDays 默认 7，0 表示立即清理全部）。 */
export async function cleanupAdminClientDiagnostics(retentionDays = 7) {
    return apiDelete<AdminClientDiagnosticCleanupResult>(
        `/api/admin/client-diagnostics?retentionDays=${encodeURIComponent(String(retentionDays))}`,
    );
}
