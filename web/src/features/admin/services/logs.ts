// 由原 services/api/admin.ts 按领域拆分，统一通过 ./index 对外导出。
import { apiDelete, apiDownloadBlob, apiGet, apiPost, compactApiParams } from "@/shared/api/client";
import type { AdminApiLogParams, AdminApiLogListResponse, ApiCallLog, AdminProviderTaskQueryResult, AdminProviderTaskRecoveryBatchResult, AdminUserQuery, AdminSmsLog, AdminLoginLog, AdminRiskEvent, AdminAuditEvent, AdminAuditEventQuery } from "./types";

export async function listAdminApiLogs(params: AdminApiLogParams = {}, signal?: AbortSignal) {
    return apiGet<AdminApiLogListResponse>("/api/admin/api-logs", compactApiParams(params as Record<string, never>), signal);
}

export async function getAdminApiLog(id: string, signal?: AbortSignal) {
    return apiGet<{ log: ApiCallLog }>(`/api/admin/api-logs/${encodeURIComponent(id)}`, undefined, signal);
}

export async function queryAdminApiLogTask(id: string, providerRequestId?: string, charge = false) {
    return apiPost<AdminProviderTaskQueryResult>(`/api/admin/api-logs/${encodeURIComponent(id)}/query-task`, { ...(providerRequestId ? { providerRequestId } : {}), charge });
}

export async function recoverAdminApiLogVideoByURL(id: string, url: string, providerRequestId?: string, charge = false) {
    return apiPost<AdminProviderTaskQueryResult>(`/api/admin/api-logs/${encodeURIComponent(id)}/recover-url`, { url, providerRequestId, charge });
}

export async function recoverAdminApiLogTaskMedia(id: string, refundedBilling?: "charge" | "waive") {
    return apiPost<{ task: Record<string, unknown> }>(`/api/admin/api-logs/${encodeURIComponent(id)}/recover-media`, refundedBilling ? { refundedBilling } : undefined);
}

export async function batchRecoverAdminApiLogs(ids: string[]) {
    return apiPost<AdminProviderTaskRecoveryBatchResult>("/api/admin/api-logs/recover-batch", { ids });
}

export async function deleteAdminApiLogs(olderThanDays: number) {
    return apiDelete<{ removed: number }>(`/api/admin/api-logs?olderThanDays=${encodeURIComponent(String(olderThanDays))}`);
}

export async function exportAdminApiLogs(params: AdminApiLogParams = {}, signal?: AbortSignal) {
    return apiDownloadBlob("/api/admin/api-logs-export.csv", compactApiParams({ ...params, ids: params.ids?.join(",") }), signal);
}

export function adminApiLogMediaURL(id: string) {
    return `/api/admin/api-logs/${encodeURIComponent(id)}/media`;
}

export function adminApiLogReferenceMediaURL(logId: string, referenceId: string) {
    return `/api/admin/api-logs/${encodeURIComponent(logId)}/references/${encodeURIComponent(referenceId)}/media`;
}

export async function fetchAdminSmsLogs(query: AdminUserQuery & { scene?: string; status?: string; provider?: string } = {}, signal?: AbortSignal) {
    return apiGet<{ items: AdminSmsLog[]; total: number }>("/api/admin/sms-logs", compactApiParams(query), signal);
}

export async function fetchAdminSmsStats(date?: string, signal?: AbortSignal) {
    return apiGet<{ todayTotal: number; todaySent: number; todayFailed: number; todayPending: number; successRate: number }>("/api/admin/sms-logs/stats", date ? { date } : undefined, signal);
}

export async function fetchAdminLoginLogs(query: AdminUserQuery & { method?: string; result?: string } = {}, signal?: AbortSignal) {
    return apiGet<{ items: AdminLoginLog[]; total: number }>("/api/admin/security-logs/login", compactApiParams(query), signal);
}

export async function fetchAdminRiskEvents(query: AdminUserQuery & { type?: string } = {}, signal?: AbortSignal) {
    return apiGet<{ items: AdminRiskEvent[]; total: number }>("/api/admin/security-logs/risk", compactApiParams(query), signal);
}

export async function revokeAdminUserSessions(userId: string) {
    return apiPost<boolean>(`/api/admin/users/${encodeURIComponent(userId)}/revoke-sessions`, {});
}

export async function fetchAdminAuditEvents(query: AdminAuditEventQuery = {}, signal?: AbortSignal) {
    return apiGet<{ items: AdminAuditEvent[]; total: number }>("/api/admin/audit-events", compactApiParams(query), signal);
}
