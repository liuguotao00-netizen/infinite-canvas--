/** 登录上传走 `/api/v1/files`（写入 Resource）；读回走 `/api/resources/:id/file`。 */

import { apiGet } from "@/services/api/request";

export type UserStorageGrant = {
    id: string;
    userId?: string;
    source?: string;
    bytes: number;
    durationDays?: number;
    startsAt?: string;
    expiresAt?: string;
    note?: string;
    createdAt?: string;
    revokedAt?: string;
    revokeReason?: string;
    productName?: string;
};

export function storageGrantActive(grant: Pick<UserStorageGrant, "revokedAt" | "startsAt" | "expiresAt">, now = Date.now()) {
    if (grant.revokedAt) return false;
    const starts = grant.startsAt ? new Date(grant.startsAt).getTime() : 0;
    if (Number.isFinite(starts) && starts > now) return false;
    if (!grant.expiresAt) return true;
    const expires = new Date(grant.expiresAt).getTime();
    return !Number.isFinite(expires) || expires > now;
}

export function storageGrantSourceLabel(grant: Pick<UserStorageGrant, "source" | "productName">) {
    if (grant.productName) return grant.productName;
    if (grant.source === "admin") return "管理员赠送";
    if (grant.source === "payment") return "购买";
    return grant.source || "扩容";
}

export async function fetchUserStorageGrants(token: string) {
    const data = await apiGet<UserStorageGrant[] | { grants?: UserStorageGrant[]; items?: UserStorageGrant[] }>("/api/v1/storage/grants", undefined, token);
    if (Array.isArray(data)) return data;
    return data?.grants || data?.items || [];
}
