import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { App } from "antd";

import { createAssetFolder, deleteAssetFolder, listAssetFolders, updateAssetFolder, type AssetFolder } from "@/shared/api/user-data";
import { ApiError } from "@/shared/api/client";
import { uploadImage } from "@/shared/media/image-storage";
import { deleteAssetsWithRemoteSync, loadAssetLibraryPage, localUnsyncedAssets, rememberAssetsForUse, saveRemoteUserDataNow } from "@/shared/runtime-bridge";
import { STORAGE_USAGE_REFRESH_EVENT } from "@/shared/lib/storage-usage-events";
import { localSavedRemotePendingMessage } from "@/shared/lib/sync-pending-message";
import { flushAssetStorePersistence, useAssetStore, type Asset, type AssetKind, type AssetStatus } from "@/features/asset-state";
import { useUserStore } from "@/shared/stores/use-user-store";
import { useUserStorageUsage } from "@/shared/hooks/use-user-storage-usage";
import { readAssetPackage } from "../services/asset-transfer";
import { ASSET_FOLDER_QUERY_KEY, ASSET_LIBRARY_QUERY_KEY, assetSearchText, facetCounts, kindOptions } from "../lib/asset-library-helpers";

const ASSET_PAGE_SIZE = 40;

/** 素材库页面状态、远端无限滚动查询与增删改操作统一收敛到该 Hook，页面只负责组合展示。 */
export function useAssetLibrary() {
    const navigate = useNavigate();
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const assetInputRef = useRef<HTMLInputElement>(null);
    const imageInputRef = useRef<HTMLInputElement>(null);
    const lastClickedIdRef = useRef<string | null>(null);
    const token = useUserStore((state) => state.user?.id ?? "");
    const assets = useAssetStore((state) => state.assets);
    const accountAssetsReady = useAssetStore((state) => state.accountAssetsReady);
    const addAsset = useAssetStore((state) => state.addAsset);
    const updateAsset = useAssetStore((state) => state.updateAsset);
    const { usage: storageUsage, loading: storageUsageLoading, refresh: refreshStorageUsage } = useUserStorageUsage(accountAssetsReady);
    const retentionDays = storageUsage?.raw?.recycleBinRetentionDays ?? 30;
    const [viewMode, setViewMode] = useState<"library" | "trash">("library");
    const [keyword, setKeyword] = useState("");
    const [kindFilter, setKindFilter] = useState<AssetKind | "all">("all");
    const [categoryFilter, setCategoryFilter] = useState("");
    const [folderFilter, setFolderFilter] = useState<"all" | "uncategorized" | string>("all");
    const [localLimit, setLocalLimit] = useState(ASSET_PAGE_SIZE);
    const [editingAsset, setEditingAsset] = useState<Asset | null>(null);
    const [isAssetOpen, setIsAssetOpen] = useState(false);
    const [previewAsset, setPreviewAsset] = useState<Asset | null>(null);
    const [deletingAsset, setDeletingAsset] = useState<Asset | null>(null);
    const [forceDeleteTarget, setForceDeleteTarget] = useState<{ ids: string[]; canvasCount: number } | null>(null);
    const [archivingAsset, setArchivingAsset] = useState<Asset | null>(null);
    const [selecting, setSelecting] = useState(false);
    const [selectedIds, setSelectedIds] = useState<string[]>([]);
    const [batchWorking, setBatchWorking] = useState(false);
    const [folderEditor, setFolderEditor] = useState<AssetFolder | "new" | null>(null);
    const [folderName, setFolderName] = useState("");
    const [renamingAsset, setRenamingAsset] = useState<Asset | null>(null);
    const [renameTitle, setRenameTitle] = useState("");
    const [syncError, setSyncError] = useState("");
    const [syncingPending, setSyncingPending] = useState(false);
    const persistenceStatus = useAssetStore((state) => state.persistenceStatus);
    const persistenceError = useAssetStore((state) => state.persistenceError);
    const retryPersistence = useAssetStore((state) => state.retryPersistence);
    const currentFolderId = folderFilter !== "all" && folderFilter !== "uncategorized" ? folderFilter : "";

    const foldersQuery = useQuery({
        queryKey: ASSET_FOLDER_QUERY_KEY,
        queryFn: () => listAssetFolders(),
        enabled: Boolean(token),
    });
    const folders = foldersQuery.data?.folders || [];

    const assetPageQuery = useInfiniteQuery({
        queryKey: [...ASSET_LIBRARY_QUERY_KEY, token, ASSET_PAGE_SIZE, viewMode, kindFilter, categoryFilter, folderFilter, keyword],
        initialPageParam: 1,
        queryFn: ({ pageParam, signal }) =>
            loadAssetLibraryPage({
                page: pageParam,
                pageSize: ASSET_PAGE_SIZE,
                status: viewMode === "trash" ? "archived" : "active",
                kind: kindFilter === "all" ? undefined : kindFilter,
                category: categoryFilter || undefined,
                folderId: folderFilter !== "all" && folderFilter !== "uncategorized" ? folderFilter : undefined,
                uncategorized: folderFilter === "uncategorized",
                query: keyword.trim() || undefined,
                signal,
            }),
        getNextPageParam: (lastPage) => (lastPage.hasMore ? lastPage.page + 1 : undefined),
        enabled: Boolean(token),
    });

    const localPool = useMemo(() => {
        const query = keyword.trim().toLowerCase();
        const source = token ? localUnsyncedAssets(assets) : assets;
        return source.filter((asset) => {
            const archived = asset.status === "archived";
            if (viewMode === "trash" ? !archived : archived) return false;
            if (kindFilter !== "all" && asset.kind !== kindFilter) return false;
            if (categoryFilter && asset.category !== categoryFilter) return false;
            if (folderFilter === "uncategorized" && asset.folderId) return false;
            if (folderFilter !== "all" && folderFilter !== "uncategorized" && asset.folderId !== folderFilter) return false;
            if (query && !assetSearchText(asset).includes(query)) return false;
            return true;
        });
    }, [assets, viewMode, keyword, kindFilter, categoryFilter, folderFilter, token]);

    const firstPage = assetPageQuery.data?.pages[0];
    const remoteAssets = useMemo(() => {
        const pages = assetPageQuery.data?.pages || [];
        const seen = new Set<string>();
        const merged: Asset[] = [];
        for (const pageData of pages) {
            for (const asset of pageData.assets) {
                if (seen.has(asset.id)) continue;
                seen.add(asset.id);
                merged.push(asset);
            }
        }
        return merged;
    }, [assetPageQuery.data?.pages]);
    // 已登录时远端无限列表与本地待同步素材分组同时展示，不因远端 total=0 隐藏本地 pending。
    const pendingAssets = token ? localPool : [];
    const visibleAssets = token ? remoteAssets : localPool.slice(0, localLimit);
    const total = token ? firstPage?.total || 0 : localPool.length;
    const hasMore = token ? Boolean(assetPageQuery.hasNextPage) : localLimit < localPool.length;
    const loadingMore = token ? assetPageQuery.isFetchingNextPage : false;

    useEffect(() => {
        setLocalLimit(ASSET_PAGE_SIZE);
    }, [viewMode, kindFilter, categoryFilter, folderFilter, keyword]);

    const loadMore = useCallback(() => {
        if (token) {
            if (assetPageQuery.hasNextPage && !assetPageQuery.isFetchingNextPage) {
                void assetPageQuery.fetchNextPage();
            }
            return;
        }
        setLocalLimit((current) => Math.min(localPool.length, current + ASSET_PAGE_SIZE));
    }, [token, assetPageQuery.hasNextPage, assetPageQuery.isFetchingNextPage, assetPageQuery.fetchNextPage, localPool.length]);
    const syncPendingAssets = async (localMessage: string) => {
        if (!token) return;
        try {
            await saveRemoteUserDataNow();
            setSyncError("");
            invalidateLibrary();
        } catch (error) {
            setSyncError(error instanceof Error ? error.message : "云端同步失败");
            message.warning(localSavedRemotePendingMessage(localMessage, error));
        }
    };
    const retryPendingSync = async () => {
        if (syncingPending) return;
        setSyncingPending(true);
        try {
            await retryPersistence();
            await saveRemoteUserDataNow();
            setSyncError("");
            invalidateLibrary();
            message.success("待同步素材已同步");
        } catch (error) {
            setSyncError(error instanceof Error ? error.message : "同步失败，请重试");
            message.error(error instanceof Error ? error.message : "同步失败，请重试");
        } finally {
            setSyncingPending(false);
        }
    };
    const categories = useMemo(() => {
        const remote = Object.keys(firstPage?.categoryCounts || {}).filter(Boolean);
        const local = localPool.flatMap((asset) => (asset.category ? [asset.category] : []));
        return Array.from(new Set([...remote, ...local]));
    }, [firstPage?.categoryCounts, localPool]);
    const categoryOptions = useMemo(() => [{ label: "全部", value: "" }, ...categories.map((category) => ({ label: category, value: category }))], [categories]);
    const folderOptions = useMemo(
        () => [
            { label: "全部", value: "all" },
            { label: "未分类", value: "uncategorized" },
            ...folders.map((folder) => ({ label: folder.name, value: folder.id })),
        ],
        [folders],
    );
    const kindCounts = useMemo(() => facetCounts(kindOptions, firstPage?.kindCounts, localPool, (asset) => asset.kind), [firstPage?.kindCounts, localPool]);
    const categoryCounts = useMemo(() => facetCounts(categoryOptions, firstPage?.categoryCounts, localPool, (asset) => asset.category || ""), [firstPage?.categoryCounts, categoryOptions, localPool]);
    const folderCounts = useMemo(
        () => facetCounts(folderOptions, firstPage?.folderCounts, localPool, (asset) => asset.folderId || "uncategorized"),
        [firstPage?.folderCounts, folderOptions, localPool],
    );

    const invalidateLibrary = () => {
        void queryClient.invalidateQueries({ queryKey: ASSET_LIBRARY_QUERY_KEY });
        void queryClient.invalidateQueries({ queryKey: ASSET_FOLDER_QUERY_KEY });
    };

    const toggleSelect = (id: string, shiftKey = false) => {
        const ids = visibleAssets.map((asset) => asset.id);
        if (shiftKey && lastClickedIdRef.current) {
            const from = ids.indexOf(lastClickedIdRef.current);
            const to = ids.indexOf(id);
            if (from >= 0 && to >= 0) {
                const [start, end] = from < to ? [from, to] : [to, from];
                setSelectedIds(ids.slice(start, end + 1));
                lastClickedIdRef.current = id;
                return;
            }
        }
        lastClickedIdRef.current = id;
        setSelectedIds((current) => (current.includes(id) ? current.filter((item) => item !== id) : [...current, id]));
    };

    const importImageFiles = async (files?: FileList | null) => {
        if (!files?.length) return;
        const images = [...files].filter((file) => file.type.startsWith("image/"));
        if (!images.length) {
            message.error("请选择图片文件");
            return;
        }
        try {
            for (const file of images) {
                const image = await uploadImage(file);
                addAsset({
                    kind: "image",
                    title: file.name.replace(/\.[^.]+$/, "") || "未命名图片",
                    coverUrl: image.url,
                    tags: [],
                    ...(currentFolderId ? { folderId: currentFolderId } : {}),
                    source: "上传",
                    data: { dataUrl: image.url, storageKey: image.storageKey, width: image.width, height: image.height, bytes: image.bytes, mimeType: image.mimeType },
                });
            }
            // 先 durable 写入 IndexedDB 更新本地列表，再异步同步云端。
            await flushAssetStorePersistence();
            message.success(`已上传 ${images.length} 张图片`);
            invalidateLibrary();
            void syncPendingAssets("已保存到本地");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "上传失败");
        } finally {
            if (imageInputRef.current) imageInputRef.current.value = "";
        }
    };

    const saveRename = async () => {
        const title = renameTitle.trim();
        if (!renamingAsset || !title) {
            message.error("请输入名称");
            return;
        }
        const target = renamingAsset;
        const previousTitle = target.title;
        rememberAssetsForUse([target]);
        updateAsset(target.id, { title });
        setRenamingAsset(null);
        try {
            await flushAssetStorePersistence();
        } catch (error) {
            // 本地持久化失败回滚内存标题，避免假成功。
            updateAsset(target.id, { title: previousTitle });
            message.error(error instanceof Error ? "本地保存失败：" + error.message : "本地保存失败，请重试");
            return;
        }
        invalidateLibrary();
        if (token) {
            try {
                await saveRemoteUserDataNow();
                setSyncError("");
                invalidateLibrary();
            } catch (error) {
                setSyncError(error instanceof Error ? error.message : "云端同步失败");
                message.warning(localSavedRemotePendingMessage("已在本地重命名，待同步", error));
            }
        }
    };

    const changeStatus = async (ids: string[], status: AssetStatus) => {
        if (!ids.length || batchWorking) return;
        setBatchWorking(true);
        let locallyUpdated = false;
        try {
            rememberAssetsForUse(visibleAssets.filter((asset) => ids.includes(asset.id)));
            const previous = new Map(assets.map((asset) => [asset.id, asset.status]));
            for (const id of ids) updateAsset(id, { status });
            try {
                await flushAssetStorePersistence();
            } catch (flushError) {
                for (const id of ids) {
                    const prev = previous.get(id);
                    if (prev) updateAsset(id, { status: prev });
                }
                message.error(flushError instanceof Error ? "本地保存失败：" + flushError.message : "本地保存失败，请重试");
                return;
            }
            locallyUpdated = true;
            setArchivingAsset(null);
            if (token) {
                await saveRemoteUserDataNow();
                setSyncError("");
            }
            setSelectedIds((current) => current.filter((id) => !ids.includes(id)));
            message.success(status === "archived" ? `已移入回收站 ${ids.length} 个` : `已恢复 ${ids.length} 个`);
            invalidateLibrary();
        } catch (error) {
            if (locallyUpdated) {
                setSyncError(error instanceof Error ? error.message : "云端同步失败");
                if (error instanceof ApiError && error.reason === "asset_in_use") {
                    message.warning("素材正在被画布使用，请先解除引用；本地变更已保留，云端尚未应用");
                } else {
                    message.warning(localSavedRemotePendingMessage(status === "archived" ? "已在本地移入回收站，待同步" : "已在本地恢复，待同步", error));
                }
            }
            else message.error(error instanceof Error ? error.message : "操作失败");
        } finally {
            setBatchWorking(false);
        }
    };

    const moveSelectedToFolder = async (ids: string[], folderId: string) => {
        if (!ids.length) return;
        rememberAssetsForUse(visibleAssets.filter((asset) => ids.includes(asset.id)));
        const previous = new Map(assets.map((asset) => [asset.id, asset.folderId]));
        for (const id of ids) updateAsset(id, { folderId });
        try {
            await flushAssetStorePersistence();
        } catch (error) {
            for (const id of ids) updateAsset(id, { folderId: previous.get(id) });
            message.error(error instanceof Error ? "本地保存失败：" + error.message : "本地保存失败，请重试");
            return;
        }
        invalidateLibrary();
        if (!token) return;
        try {
            await saveRemoteUserDataNow();
            setSyncError("");
            invalidateLibrary();
        } catch (error) {
            setSyncError(error instanceof Error ? error.message : "云端同步失败");
            message.warning(localSavedRemotePendingMessage("已在本地移动分类，待同步", error));
        }
    };

    const notifyStorageUsageRefresh = () => {
        void refreshStorageUsage?.();
        if (typeof window !== "undefined") {
            window.dispatchEvent(new Event(STORAGE_USAGE_REFRESH_EVENT));
        }
    };

    const extractCanvasConflictCount = (error: unknown): number => {
        if (!(error instanceof ApiError) || error.reason !== "asset_in_use") return 0;
        const details = error.data as { assets?: Array<{ canvasIds?: unknown }> } | undefined;
        if (!Array.isArray(details?.assets)) return 0;
        const canvasIds = new Set<string>();
        for (const item of details.assets) {
            if (!Array.isArray(item?.canvasIds)) continue;
            for (const id of item.canvasIds) {
                if (typeof id === "string" && id.trim()) canvasIds.add(id.trim());
            }
        }
        return canvasIds.size;
    };

    const purgeIds = async (ids: string[], options?: { purge?: boolean }) => {
        if (!ids.length || batchWorking) return;
        setBatchWorking(true);
        try {
            await deleteAssetsWithRemoteSync(ids, options?.purge ? { purge: true } : undefined);
            setSelectedIds((current) => current.filter((id) => !ids.includes(id)));
            setDeletingAsset(null);
            setForceDeleteTarget(null);
            message.success(options?.purge ? `已强制彻底删除 ${ids.length} 个素材` : `已永久删除 ${ids.length} 个素材`);
            invalidateLibrary();
            notifyStorageUsageRefresh();
        } catch (error) {
            const canvasCount = !options?.purge ? extractCanvasConflictCount(error) : 0;
            if (canvasCount > 0) {
                setDeletingAsset(null);
                setForceDeleteTarget({ ids: [...ids], canvasCount });
                return;
            }
            message.error(error instanceof Error ? error.message : "删除失败");
        } finally {
            setBatchWorking(false);
        }
    };

    const confirmForceDelete = async () => {
        if (!forceDeleteTarget) return;
        await purgeIds(forceDeleteTarget.ids, { purge: true });
    };

    const cancelForceDelete = () => {
        if (batchWorking) return;
        setForceDeleteTarget(null);
    };

    const saveFolder = async () => {
        const name = folderName.trim();
        if (!name) {
            message.error("请输入分类名称");
            return;
        }
        try {
            if (folderEditor === "new") await createAssetFolder(name);
            else if (folderEditor) await updateAssetFolder(folderEditor.id, name);
            setFolderEditor(null);
            setFolderName("");
            invalidateLibrary();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存分类失败");
        }
    };

    const removeFolder = async (folder: AssetFolder) => {
        try {
            await deleteAssetFolder(folder.id);
            if (folderFilter === folder.id) setFolderFilter("all");
            invalidateLibrary();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "删除分类失败");
        }
    };

    const importAssetZip = async (file?: File) => {
        if (!file) return;
        try {
            const importedAssets = await readAssetPackage(file);
            importedAssets.forEach((asset) => {
                const payload = { ...asset } as Record<string, unknown>;
                delete payload.id;
                delete payload.createdAt;
                delete payload.updatedAt;
                if (currentFolderId) payload.folderId = currentFolderId;
                addAsset(payload as Parameters<typeof addAsset>[0]);
            });
            await flushAssetStorePersistence();
            message.success(`已导入 ${importedAssets.length} 个素材`);
            invalidateLibrary();
            void syncPendingAssets("已导入到本地");
        } catch {
            message.error("导入失败，请选择有效的素材压缩包");
        } finally {
            if (assetInputRef.current) assetInputRef.current.value = "";
        }
    };

    return {
        navigate, message, assetInputRef, imageInputRef, token, assets, accountAssetsReady, addAsset, updateAsset,
        storageUsage, storageUsageLoading, retentionDays, viewMode, setViewMode, keyword, setKeyword,
        kindFilter, setKindFilter, categoryFilter, setCategoryFilter, folderFilter, setFolderFilter,
        hasMore, loadingMore, loadMore, editingAsset, setEditingAsset, isAssetOpen, setIsAssetOpen,
        previewAsset, setPreviewAsset, deletingAsset, setDeletingAsset, forceDeleteTarget, confirmForceDelete, cancelForceDelete, archivingAsset, setArchivingAsset,
        selecting, setSelecting, selectedIds, setSelectedIds, batchWorking, folderEditor, setFolderEditor,
        folderName, setFolderName, renamingAsset, setRenamingAsset, renameTitle, setRenameTitle,
        folders, localPool, pendingAssets, visibleAssets, total, categoryOptions, folderOptions, kindCounts, categoryCounts,
        folderCounts, assetPageQuery, invalidateLibrary, toggleSelect, importImageFiles, saveRename,
        changeStatus, purgeIds, saveFolder, removeFolder, importAssetZip, moveSelectedToFolder,
        syncError, syncingPending, retryPendingSync, persistenceStatus, persistenceError,
    };
}
