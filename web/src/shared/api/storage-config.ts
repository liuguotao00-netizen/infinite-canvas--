import { apiGet } from "@/shared/api/client";

/** 公开存储配置（单源）：统一来自 `/api/storage/config`，不再读取 public settings 里的 storage 投影。 */
export type PublicStorageConfig = {
    mode: string;
    agentHistoryMB?: number;
};

let storageConfigPromise: Promise<PublicStorageConfig> | null = null;

/** 读取并缓存公开存储配置；失败不缓存，便于恢复后重试。 */
export function fetchPublicStorageConfig(): Promise<PublicStorageConfig> {
    storageConfigPromise ||= apiGet<PublicStorageConfig>("/api/storage/config").catch((error) => {
        storageConfigPromise = null;
        throw error;
    });
    return storageConfigPromise;
}

export function clearPublicStorageConfigCache() {
    storageConfigPromise = null;
}
