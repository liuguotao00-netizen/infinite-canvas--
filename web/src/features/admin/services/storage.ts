// 由原 services/api/admin.ts 按领域拆分，统一通过 ./index 对外导出。
import { apiGet, apiPost, compactApiParams } from "@/shared/api/client";
import type { AdminStorageProvider, StorageCapacityResult, StorageConnectionTestResult, AdminStorageObjectListResponse, AdminStorageStats, AdminUserQuery, AdminResourceOffloadJob, AdminUserStorageSummary, AdminUserStorageMetrics, AdminUserStorageGrant } from "./types";

export async function measureAdminStorageProvider(payload: { index: number; provider: AdminStorageProvider }) {
    return apiPost<StorageCapacityResult>("/api/admin/storage/measure", payload);
}

export async function testAdminStorageProvider(payload: { index: number; provider: AdminStorageProvider }) {
    return apiPost<StorageConnectionTestResult>("/api/admin/storage/test", payload);
}

export async function fetchAdminStorageObjects(query: { userId?: string; user?: string; keyword?: string; kind?: string; status?: string; provider?: string; page?: number; pageSize?: number } = {}, signal?: AbortSignal) {
    return apiGet<AdminStorageObjectListResponse>("/api/admin/storage/objects", compactApiParams(query), signal);
}

export async function fetchAdminStorageStats(signal?: AbortSignal) {
    return apiGet<AdminStorageStats>("/api/admin/storage/stats", undefined, signal);
}

export async function deleteAdminStorageObjects(ids: string[]) {
    return apiPost<{
        deleted: string[];
        blocked: Array<{ id: string; reason: string; references: Array<{ kind: string; id: string; title: string }> }>;
    }>("/api/admin/storage/objects/delete", { ids });
}

export async function fetchAdminOffloadJobs(query: AdminUserQuery & { status?: string } = {}, signal?: AbortSignal) {
    return apiGet<{ items: AdminResourceOffloadJob[]; total: number }>("/api/admin/storage/offload-jobs", compactApiParams(query), signal);
}

export async function cancelAdminOffloadJob(id: string) {
    return apiPost<AdminResourceOffloadJob>(`/api/admin/storage/offload-jobs/${encodeURIComponent(id)}/cancel`, {});
}

export async function fetchAdminUserStorage(userId: string, signal?: AbortSignal) {
    return apiGet<{ usage: AdminUserStorageSummary | null; metrics?: AdminUserStorageMetrics; grants: AdminUserStorageGrant[] }>(`/api/admin/users/${encodeURIComponent(userId)}/storage`, undefined, signal);
}

export async function grantAdminUserStorage(userId: string, body: { bytes: number; durationDays: number; note?: string }) {
    return apiPost<AdminUserStorageGrant>(`/api/admin/users/${encodeURIComponent(userId)}/storage/grants`, body);
}

export async function revokeAdminUserStorageGrant(grantId: string, reason: string) {
    return apiPost<AdminUserStorageGrant>(`/api/admin/storage/grants/${encodeURIComponent(grantId)}/revoke`, { reason });
}
