import { beforeEach, describe, expect, it, vi } from "vitest";

const apiGet = vi.fn();
vi.mock("@/shared/api/client", () => ({ apiGet: (...args: unknown[]) => apiGet(...args) }));

import { clearPublicStorageConfigCache, fetchPublicStorageConfig } from "./storage-config";

describe("公开 storage 配置单源", () => {
    beforeEach(() => {
        apiGet.mockReset();
        clearPublicStorageConfigCache();
    });

    it("统一读取 /api/storage/config 并缓存，失败不缓存", async () => {
        apiGet.mockResolvedValueOnce({ mode: "server_local" });
        await expect(fetchPublicStorageConfig()).resolves.toEqual({ mode: "server_local" });
        await expect(fetchPublicStorageConfig()).resolves.toEqual({ mode: "server_local" });
        expect(apiGet).toHaveBeenCalledTimes(1);
        expect(apiGet).toHaveBeenCalledWith("/api/storage/config");

        clearPublicStorageConfigCache();
        apiGet.mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce({ mode: "s3" });
        await expect(fetchPublicStorageConfig()).rejects.toThrow("offline");
        await expect(fetchPublicStorageConfig()).resolves.toEqual({ mode: "s3" });
        expect(apiGet).toHaveBeenCalledTimes(3);
    });
});
