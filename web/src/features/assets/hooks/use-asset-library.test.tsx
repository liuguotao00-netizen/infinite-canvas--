import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const saveRemoteUserDataNow = vi.fn();
const loadAssetLibraryPage = vi.fn();
const localUnsyncedAssets = vi.fn();
const flushAssetStorePersistence = vi.fn();
const deleteAssetsWithRemoteSync = vi.fn();
const refreshStorageUsage = vi.fn();

import { ApiError } from "@/shared/api/client";
import { STORAGE_USAGE_REFRESH_EVENT } from "@/shared/lib/storage-usage-events";

vi.mock("react-router", () => ({ useNavigate: () => vi.fn() }));
vi.mock("@/shared/api/user-data", () => ({
    createAssetFolder: vi.fn(),
    deleteAssetFolder: vi.fn(),
    listAssetFolders: vi.fn(async () => ({ folders: [] })),
    updateAssetFolder: vi.fn(),
}));
vi.mock("@/shared/media/image-storage", () => ({ uploadImage: vi.fn() }));
vi.mock("@/shared/runtime-bridge", () => ({
    deleteAssetsWithRemoteSync: (...args: unknown[]) => deleteAssetsWithRemoteSync(...args),
    loadAssetLibraryPage: (...args: unknown[]) => loadAssetLibraryPage(...args),
    localUnsyncedAssets: (...args: unknown[]) => localUnsyncedAssets(...args),
    rememberAssetsForUse: vi.fn(),
    saveRemoteUserDataNow: (...args: unknown[]) => saveRemoteUserDataNow(...args),
}));
vi.mock("@/shared/hooks/use-user-storage-usage", () => ({
    useUserStorageUsage: () => ({ usage: null, loading: false, refresh: refreshStorageUsage }),
}));
vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "user-1" } }),
}));
const assetState = {
    assets: [
        {
            id: "local-asset",
            kind: "text" as const,
            title: "本地待同步文本",
            coverUrl: "",
            tags: [],
            category: "local",
            createdAt: "2026-12-20T00:00:00Z",
            updatedAt: "2026-12-20T00:00:00Z",
            status: "confirmed" as const,
            data: { content: "hello" },
        },
    ],
    accountAssetsReady: true,
    persistenceStatus: "idle" as const,
    persistenceError: "",
    retryPersistence: vi.fn(async () => undefined),
    addAsset: vi.fn(),
    updateAsset: vi.fn(),
};
vi.mock("@/features/asset-state", () => ({
    flushAssetStorePersistence: (...args: unknown[]) => flushAssetStorePersistence(...args),
    useAssetStore: (selector: (state: typeof assetState) => unknown) => selector(assetState),
}));

import { useAssetLibrary } from "./use-asset-library";

function wrapper({ children }: { children: ReactNode }) {
    return (
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <App>{children}</App>
        </QueryClientProvider>
    );
}

describe("useAssetLibrary 本地优先 pending", () => {
    beforeEach(() => {
        saveRemoteUserDataNow.mockReset().mockResolvedValue(undefined);
        flushAssetStorePersistence.mockReset().mockResolvedValue(undefined);
        deleteAssetsWithRemoteSync.mockReset().mockResolvedValue(undefined);
        refreshStorageUsage.mockReset().mockResolvedValue(undefined);
        localUnsyncedAssets.mockReset().mockImplementation((assets: unknown[]) => assets);
        loadAssetLibraryPage.mockReset().mockResolvedValue({
            assets: [],
            total: 0,
            kindCounts: {},
            categoryCounts: {},
            folderCounts: {},
            page: 1,
            pageSize: 40,
            hasMore: false,
        });
    });

    it("远端 total=0 时仍保留本地 pending 分组，并支持重试同步", async () => {
        const { result } = renderHook(() => useAssetLibrary(), { wrapper });
        await waitFor(() => expect(loadAssetLibraryPage).toHaveBeenCalled());
        await waitFor(() => expect(result.current.pendingAssets.map((asset) => asset.id)).toEqual(["local-asset"]));
        expect(result.current.visibleAssets).toEqual([]);
        expect(result.current.total).toBe(0);

        await act(async () => {
            await result.current.retryPendingSync();
        });
        expect(saveRemoteUserDataNow).toHaveBeenCalledTimes(1);
        expect(assetState.retryPersistence).toHaveBeenCalled();
    });

    it("本地 pending 素材经过同一关键词筛选", async () => {
        const { result } = renderHook(() => useAssetLibrary(), { wrapper });
        await waitFor(() => expect(result.current.pendingAssets.length).toBe(1));
        act(() => result.current.setKeyword("不匹配关键词"));
        await waitFor(() => expect(result.current.pendingAssets.length).toBe(0));
        act(() => result.current.setKeyword("待同步"));
        await waitFor(() => expect(result.current.pendingAssets.length).toBe(1));
    });

    it("素材被画布引用返回 asset_in_use 时进入二次确认，确认后携带 purge: true 强删并刷新存储用量", async () => {
        deleteAssetsWithRemoteSync
            .mockRejectedValueOnce(
                new ApiError("素材正在被画布使用", 409, "asset_in_use", {
                    assets: [{ assetId: "asset-1", canvasIds: ["canvas-a", "canvas-b"], scopes: ["primary"] }],
                }),
            )
            .mockResolvedValueOnce(undefined);
        const usageRefreshListener = vi.fn();
        window.addEventListener(STORAGE_USAGE_REFRESH_EVENT, usageRefreshListener);
        try {
            const { result } = renderHook(() => useAssetLibrary(), { wrapper });
            await waitFor(() => expect(loadAssetLibraryPage).toHaveBeenCalled());

            await act(async () => {
                await result.current.purgeIds(["asset-1"]);
            });
            expect(deleteAssetsWithRemoteSync).toHaveBeenNthCalledWith(1, ["asset-1"], undefined);
            expect(result.current.forceDeleteTarget).toEqual({ ids: ["asset-1"], canvasCount: 2 });

            await act(async () => {
                await result.current.confirmForceDelete();
            });
            expect(deleteAssetsWithRemoteSync).toHaveBeenNthCalledWith(2, ["asset-1"], { purge: true });
            expect(result.current.forceDeleteTarget).toBeNull();
            expect(refreshStorageUsage).toHaveBeenCalledTimes(1);
            expect(usageRefreshListener).toHaveBeenCalledTimes(1);
        } finally {
            window.removeEventListener(STORAGE_USAGE_REFRESH_EVENT, usageRefreshListener);
        }
    });
});
