"use client";

import { Copy, Download, Ellipsis, FolderPlus, PencilLine, Plus, RotateCcw, Search, Trash2, Upload } from "lucide-react";
import { useNavigate } from "react-router";
import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Checkbox, Drawer, Dropdown, Empty, Input, Modal, Pagination, Space, Spin, Tag, Typography } from "antd";
import { saveAs } from "file-saver";

import { AssetMediaPreview } from "@/components/asset-media-preview";
import { AssetFilterGroup } from "@/components/assets/asset-filter-group";
import { AssetFormModal } from "@/components/assets/asset-form-modal";
import { StorageCapacityBar } from "@/components/storage/storage-capacity-bar";
import { useCopyText } from "@/hooks/use-copy-text";
import { useResourceAccessUrl } from "@/hooks/use-resource-access-url";
import { useUserStorageUsage } from "@/hooks/use-user-storage-usage";
import { resourceStorageLabel, resourceStorageTagColor, resourceStorageTitle } from "@/lib/canvas/resource-storage-status";
import { assetCategoryLabel } from "@/lib/asset-category";
import { assetGenerationSummary } from "@/lib/asset-generation";
import { formatBytes } from "@/lib/image-utils";
import {
    assetSizeLabel,
    audioAverageBitrateKbps,
    formatAssetClock,
    formatAssetDateTime,
    imageResolutionTierLabel,
    isLosslessAudioMimeType,
    mediaAspectRatioLabel,
    mediaFormatLabel,
    videoResolutionTierLabel,
} from "@/lib/media-spec";
import { cn } from "@/lib/utils";
import { createAssetFolder, deleteAssetFolder, listAssetFolders, moveRemoteAssetsToFolder, updateAssetFolder, type AssetFolder } from "@/services/api/user-data";
import { uploadImage } from "@/services/image-storage";
import { deleteAssetsWithRemoteSync, loadAssetLibraryPage, localSavedRemotePendingMessage, localUnsyncedAssets, rememberAssetsForUse, saveRemoteUserDataNow } from "@/services/user-data-sync";
import { flushAssetStorePersistence, useAssetStore, type Asset, type AssetKind, type AssetStatus } from "@/stores/use-asset-store";
import { useUserStore } from "@/stores/use-user-store";
import { exportAssets, readAssetPackage } from "./asset-transfer";
import "./assets-page.css";

const ASSET_LIBRARY_QUERY_KEY = ["asset-library"] as const;
const ASSET_FOLDER_QUERY_KEY = ["asset-folders"] as const;

const kindOptions = [
    { label: "全部", value: "all" },
    { label: "文本", value: "text" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
    { label: "音频", value: "audio" },
];

export default function AssetsPage() {
    const navigate = useNavigate();
    const { message } = App.useApp();
    const copyText = useCopyText();
    const queryClient = useQueryClient();
    const assetInputRef = useRef<HTMLInputElement>(null);
    const imageInputRef = useRef<HTMLInputElement>(null);
    const lastClickedIdRef = useRef<string | null>(null);
    const token = useUserStore((state) => state.token);
    const assets = useAssetStore((state) => state.assets);
    const accountAssetsReady = useAssetStore((state) => state.accountAssetsReady);
    const addAsset = useAssetStore((state) => state.addAsset);
    const updateAsset = useAssetStore((state) => state.updateAsset);
    const { usage: storageUsage, loading: storageUsageLoading } = useUserStorageUsage(accountAssetsReady);
    const retentionDays = storageUsage?.raw?.recycleBinRetentionDays ?? 30;
    const [viewMode, setViewMode] = useState<"library" | "trash">("library");
    const [keyword, setKeyword] = useState("");
    const [kindFilter, setKindFilter] = useState<AssetKind | "all">("all");
    const [categoryFilter, setCategoryFilter] = useState("");
    const [folderFilter, setFolderFilter] = useState<"all" | "uncategorized" | string>("all");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(40);
    const [editingAsset, setEditingAsset] = useState<Asset | null>(null);
    const [isAssetOpen, setIsAssetOpen] = useState(false);
    const [previewAsset, setPreviewAsset] = useState<Asset | null>(null);
    const [deletingAsset, setDeletingAsset] = useState<Asset | null>(null);
    const [archivingAsset, setArchivingAsset] = useState<Asset | null>(null);
    const [selecting, setSelecting] = useState(false);
    const [selectedIds, setSelectedIds] = useState<string[]>([]);
    const [batchWorking, setBatchWorking] = useState(false);
    const [folderEditor, setFolderEditor] = useState<AssetFolder | "new" | null>(null);
    const [folderName, setFolderName] = useState("");
    const [renamingAsset, setRenamingAsset] = useState<Asset | null>(null);
    const [renameTitle, setRenameTitle] = useState("");
    const currentFolderId = folderFilter !== "all" && folderFilter !== "uncategorized" ? folderFilter : "";

    const foldersQuery = useQuery({
        queryKey: ASSET_FOLDER_QUERY_KEY,
        queryFn: () => listAssetFolders(),
        enabled: Boolean(token),
    });
    const folders = foldersQuery.data?.folders || [];

    const assetPageQuery = useQuery({
        queryKey: [...ASSET_LIBRARY_QUERY_KEY, token, page, pageSize, viewMode, kindFilter, categoryFilter, folderFilter, keyword],
        queryFn: ({ signal }) =>
            loadAssetLibraryPage({
                page,
                pageSize,
                status: viewMode === "trash" ? "archived" : "active",
                kind: kindFilter === "all" ? undefined : kindFilter,
                category: categoryFilter || undefined,
                folderId: folderFilter !== "all" && folderFilter !== "uncategorized" ? folderFilter : undefined,
                uncategorized: folderFilter === "uncategorized",
                query: keyword.trim() || undefined,
                signal,
            }),
        enabled: Boolean(token),
        placeholderData: (previous) => previous,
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

    const remoteAssets = assetPageQuery.data?.assets || [];
    const useLocalFallback = Boolean(token) && assetPageQuery.isSuccess && (assetPageQuery.data?.total || 0) === 0 && localPool.length > 0;
    const visibleAssets = token && !useLocalFallback ? remoteAssets : localPool.slice((page - 1) * pageSize, page * pageSize);
    const total = token && !useLocalFallback ? assetPageQuery.data?.total || 0 : localPool.length;
    const categories = useMemo(() => {
        const remote = Object.keys(assetPageQuery.data?.categoryCounts || {}).filter(Boolean);
        const local = localPool.flatMap((asset) => (asset.category ? [asset.category] : []));
        return Array.from(new Set([...remote, ...local]));
    }, [assetPageQuery.data?.categoryCounts, localPool]);
    const categoryOptions = useMemo(() => [{ label: "全部", value: "" }, ...categories.map((category) => ({ label: category, value: category }))], [categories]);
    const folderOptions = useMemo(
        () => [
            { label: "全部", value: "all" },
            { label: "未分类", value: "uncategorized" },
            ...folders.map((folder) => ({ label: folder.name, value: folder.id })),
        ],
        [folders],
    );
    const kindCounts = useMemo(() => facetCounts(kindOptions, assetPageQuery.data?.kindCounts, localPool, (asset) => asset.kind), [assetPageQuery.data?.kindCounts, localPool]);
    const categoryCounts = useMemo(() => facetCounts(categoryOptions, assetPageQuery.data?.categoryCounts, localPool, (asset) => asset.category || ""), [assetPageQuery.data?.categoryCounts, categoryOptions, localPool]);
    const folderCounts = useMemo(
        () => facetCounts(folderOptions, assetPageQuery.data?.folderCounts, localPool, (asset) => asset.folderId || "uncategorized"),
        [assetPageQuery.data?.folderCounts, folderOptions, localPool],
    );

    useEffect(() => {
        const maxPage = Math.max(1, Math.ceil(total / pageSize) || 1);
        setPage((value) => Math.min(value, maxPage));
    }, [total, pageSize]);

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
            message.success(`已上传 ${images.length} 张图片`);
            invalidateLibrary();
            void saveRemoteUserDataNow().catch((error) => message.warning(localSavedRemotePendingMessage("已保存到本地", error)));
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
        rememberAssetsForUse([renamingAsset]);
        updateAsset(renamingAsset.id, { title });
        setRenamingAsset(null);
        try {
            await saveRemoteUserDataNow();
        } catch (error) {
            message.warning(localSavedRemotePendingMessage("已在本地重命名", error));
        }
        invalidateLibrary();
    };

    const changeStatus = async (ids: string[], status: AssetStatus) => {
        if (!ids.length || batchWorking) return;
        setBatchWorking(true);
        let locallyUpdated = false;
        try {
            rememberAssetsForUse(visibleAssets.filter((asset) => ids.includes(asset.id)));
            for (const id of ids) updateAsset(id, { status });
            await flushAssetStorePersistence();
            locallyUpdated = true;
            await saveRemoteUserDataNow();
            setSelectedIds((current) => current.filter((id) => !ids.includes(id)));
            setArchivingAsset(null);
            message.success(status === "archived" ? `已移入回收站 ${ids.length} 个` : `已恢复 ${ids.length} 个`);
            invalidateLibrary();
        } catch (error) {
            if (locallyUpdated) message.warning(localSavedRemotePendingMessage(status === "archived" ? "已在本地移入回收站" : "已在本地恢复", error));
            else message.error(error instanceof Error ? error.message : "操作失败");
        } finally {
            setBatchWorking(false);
        }
    };

    const purgeIds = async (ids: string[]) => {
        if (!ids.length || batchWorking) return;
        setBatchWorking(true);
        try {
            await deleteAssetsWithRemoteSync(ids);
            setSelectedIds((current) => current.filter((id) => !ids.includes(id)));
            setDeletingAsset(null);
            message.success(`已永久删除 ${ids.length} 个素材`);
            invalidateLibrary();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "删除失败");
        } finally {
            setBatchWorking(false);
        }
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
            message.success(`已导入 ${importedAssets.length} 个素材`);
            void saveRemoteUserDataNow().catch((error) => message.warning(localSavedRemotePendingMessage("已导入到本地", error)));
        } catch {
            message.error("导入失败，请选择有效的素材压缩包");
        } finally {
            if (assetInputRef.current) assetInputRef.current.value = "";
        }
    };

    if (!accountAssetsReady) {
        return (
            <div className="flex h-full items-center justify-center bg-background">
                <Spin size="large" />
            </div>
        );
    }

    return (
        <div className="flex h-full flex-col overflow-hidden bg-background text-zinc-900 dark:text-zinc-100">
            <main className="assets-library-page hover-scrollbar min-h-0 flex-1 overflow-y-auto bg-[radial-gradient(#e5e7eb_1px,transparent_1px)] px-4 py-5 sm:px-6 [background-size:16px_16px] dark:bg-[radial-gradient(rgba(245,245,244,.14)_1px,transparent_1px)]">
                <div className="mx-auto flex w-full max-w-7xl flex-col gap-5">
                    <div className="flex flex-wrap items-center justify-between gap-3">
                        <h1 className="assets-page-title">{viewMode === "trash" ? "回收站" : "我的素材"}</h1>
                        {viewMode === "trash" ? (
                            <Button icon={<RotateCcw className="size-4" />} onClick={() => { setViewMode("library"); setPage(1); setSelectedIds([]); }}>
                                返回素材库
                            </Button>
                        ) : (
                            <Button icon={<Trash2 className="size-4" />} onClick={() => { setViewMode("trash"); setPage(1); setSelectedIds([]); }}>
                                回收站
                            </Button>
                        )}
                    </div>

                    {viewMode === "trash" ? (
                        <p className="m-0 text-sm text-zinc-500 dark:text-zinc-400">
                            {retentionDays > 0 ? `回收站素材保留 ${retentionDays} 天，到期后永久删除。仍占用存储。` : "回收站素材不会自动清理，仍占用存储。"}
                        </p>
                    ) : null}

                    <section className="collection-toolbar" aria-label="搜索与操作">
                        <div className="collection-toolbar-storage">
                            <StorageCapacityBar
                                variant="compact"
                                loading={storageUsageLoading}
                                usedBytes={storageUsage?.bytes ?? 0}
                                quotaBytes={storageUsage?.quotaBytes ?? 0}
                                grantedBytes={storageUsage?.grantedBytes ?? 0}
                                unlimited={storageUsage?.unlimited}
                                overLimit={storageUsage?.overLimit}
                                readOnly={storageUsage?.readOnly}
                                readOnlyAt={storageUsage?.readOnlyAt}
                            />
                            {storageUsage?.readOnly ? (
                                <p className="mt-1 mb-0 text-xs text-red-600 dark:text-red-400">账号文件已超额且宽限期结束，当前为只读。请删除素材或购买存储。</p>
                            ) : storageUsage?.overLimit ? (
                                <p className="mt-1 mb-0 text-xs text-amber-700 dark:text-amber-400">
                                    账号文件已超额，宽限期至 {storageUsage.readOnlyAt ? new Date(storageUsage.readOnlyAt).toLocaleString() : "到期"} 后将只读。
                                </p>
                            ) : null}
                            <div className="mt-1 flex flex-wrap gap-3 text-xs">
                                <button type="button" className="text-zinc-700 underline dark:text-zinc-300" onClick={() => navigate("/recharge?tab=storage")}>
                                    购买空间
                                </button>
                            </div>
                        </div>
                        <div className="collection-toolbar-actions">
                            <Input.Search
                                className="collection-toolbar-search"
                                size="large"
                                allowClear
                                prefix={<Search className="size-4 text-zinc-400" />}
                                value={keyword}
                                placeholder="搜索标题、内容、分类、标签或来源"
                                onChange={(event) => {
                                    setPage(1);
                                    setKeyword(event.target.value);
                                }}
                            />
                            {viewMode === "library" ? (
                                <>
                                    <Button size="large" icon={<Upload className="size-4" />} onClick={() => imageInputRef.current?.click()}>
                                        上传图片
                                    </Button>
                                    <Button size="large" icon={<Upload className="size-4" />} onClick={() => assetInputRef.current?.click()}>
                                        导入 ZIP
                                    </Button>
                                    <Button size="large" icon={<Download className="size-4" />} onClick={() => void exportAssets(token && !useLocalFallback ? visibleAssets : localPool)}>
                                        导出素材
                                    </Button>
                                    <Button type="primary" size="large" icon={<Plus className="size-4" />} onClick={() => { setEditingAsset(null); setIsAssetOpen(true); }}>
                                        新增素材
                                    </Button>
                                </>
                            ) : (
                                <Button danger size="large" disabled={!visibleAssets.length || batchWorking} onClick={() => void purgeIds(visibleAssets.map((asset) => asset.id))}>
                                    清空本页
                                </Button>
                            )}
                            <Button size="large" onClick={() => { setSelecting((value) => !value); setSelectedIds([]); }}>
                                {selecting ? "退出选择" : "批量"}
                            </Button>
                        </div>
                    </section>

                    {selecting ? (
                        <div className="flex flex-wrap items-center gap-2 rounded-lg border border-zinc-200 px-3 py-2 text-sm dark:border-zinc-700">
                            <Checkbox
                                checked={visibleAssets.length > 0 && visibleAssets.every((asset) => selectedIds.includes(asset.id))}
                                onChange={(event) => setSelectedIds(event.target.checked ? visibleAssets.map((asset) => asset.id) : [])}
                            >
                                本页全选
                            </Checkbox>
                            <span>已选 {selectedIds.length}</span>
                            {viewMode === "library" ? (
                                <Button size="small" disabled={!selectedIds.length} onClick={() => void exportAssets(visibleAssets.filter((asset) => selectedIds.includes(asset.id)))}>
                                    导出选中
                                </Button>
                            ) : null}
                            {viewMode === "library" ? (
                                <Button size="small" disabled={!selectedIds.length || batchWorking} onClick={() => void changeStatus(selectedIds, "archived")}>
                                    移入回收站
                                </Button>
                            ) : (
                                <Button size="small" disabled={!selectedIds.length || batchWorking} onClick={() => void changeStatus(selectedIds, "confirmed")}>
                                    恢复
                                </Button>
                            )}
                            <Button size="small" danger disabled={!selectedIds.length || batchWorking} onClick={() => void purgeIds(selectedIds)}>
                                永久删除
                            </Button>
                            {viewMode === "library" && folders.length ? (
                                <Button
                                    size="small"
                                    disabled={!selectedIds.length}
                                    onClick={() => {
                                        const folderId = folderFilter !== "all" && folderFilter !== "uncategorized" ? folderFilter : folders[0]?.id || "";
                                        void moveRemoteAssetsToFolder(selectedIds, folderId).then(() => {
                                            rememberAssetsForUse(visibleAssets.filter((asset) => selectedIds.includes(asset.id)));
                                            for (const id of selectedIds) updateAsset(id, { folderId });
                                            invalidateLibrary();
                                        }).catch((error) => message.error(error instanceof Error ? error.message : "移动失败"));
                                    }}
                                >
                                    移到当前分类
                                </Button>
                            ) : null}
                        </div>
                    ) : null}

                    <div className="assets-collection-layout">
                        <aside className="assets-collection-filters" aria-label="筛选">
                            <div className="assets-collection-filter-scroll thin-scrollbar">
                                <AssetFilterGroup
                                    title="类型"
                                    options={kindOptions}
                                    value={kindFilter}
                                    counts={kindCounts}
                                    onChange={(value) => {
                                        setPage(1);
                                        setKindFilter(value as AssetKind | "all");
                                    }}
                                />
                                <AssetFilterGroup
                                    title="分类"
                                    options={categoryOptions}
                                    value={categoryFilter}
                                    counts={categoryCounts}
                                    onChange={(value) => {
                                        setPage(1);
                                        setCategoryFilter(value);
                                    }}
                                />
                                <div className="collection-filter-group">
                                    <div className="flex items-center justify-between gap-2">
                                        <span className="collection-filter-label">文件夹</span>
                                        <Button size="small" type="text" icon={<FolderPlus className="size-3.5" />} onClick={() => { setFolderEditor("new"); setFolderName(""); }} />
                                    </div>
                                    <AssetFilterGroup
                                        title=""
                                        options={folderOptions}
                                        value={folderFilter}
                                        counts={folderCounts}
                                        onChange={(value) => {
                                            setPage(1);
                                            setFolderFilter(value);
                                        }}
                                    />
                                    {folders.map((folder) => (
                                        <div key={folder.id} className="flex items-center gap-1 text-xs text-zinc-500">
                                            <button type="button" className="underline" onClick={() => { setFolderEditor(folder); setFolderName(folder.name); }}>
                                                重命名 {folder.name}
                                            </button>
                                            <button type="button" className="underline text-red-500" onClick={() => void removeFolder(folder)}>
                                                删除
                                            </button>
                                        </div>
                                    ))}
                                </div>
                            </div>
                        </aside>

                        <div className="assets-library-main flex flex-col gap-5">
                            {assetPageQuery.isLoading && token ? (
                                <div className="flex justify-center py-20">
                                    <Spin />
                                </div>
                            ) : (
                                <>
                                    <div className="assets-library-grid">
                                        {visibleAssets.map((asset) => (
                                            <AssetCard
                                                key={asset.id}
                                                asset={asset}
                                                selecting={selecting}
                                                selected={selectedIds.includes(asset.id)}
                                                trash={viewMode === "trash"}
                                                onToggleSelect={(shiftKey) => toggleSelect(asset.id, shiftKey)}
                                                onOpen={() => setPreviewAsset(asset)}
                                                onRename={() => { setRenamingAsset(asset); setRenameTitle(asset.title); }}
                                                onEdit={() => { setEditingAsset(asset); setIsAssetOpen(true); }}
                                                onCopy={copyAssetText}
                                                onDownload={downloadAsset}
                                                onArchive={() => setArchivingAsset(asset)}
                                                onRestore={() => void changeStatus([asset.id], "confirmed")}
                                                onDelete={() => setDeletingAsset(asset)}
                                            />
                                        ))}
                                    </div>
                                    {!visibleAssets.length ? (
                                        <Empty
                                            image={Empty.PRESENTED_IMAGE_SIMPLE}
                                            description={viewMode === "trash" ? "回收站是空的" : keyword || kindFilter !== "all" || categoryFilter || folderFilter !== "all" ? "没有符合筛选的素材" : "素材库是空的。生成结果会自动入库；也可手动新增。"}
                                            className="py-20"
                                        />
                                    ) : null}
                                    <div className="flex justify-center">
                                        <Pagination
                                            current={page}
                                            pageSize={pageSize}
                                            total={total}
                                            showSizeChanger
                                            pageSizeOptions={[12, 24, 40, 48, 96]}
                                            onChange={(nextPage, nextPageSize) => {
                                                setPage(nextPage);
                                                setPageSize(nextPageSize);
                                            }}
                                        />
                                    </div>
                                </>
                            )}
                        </div>
                    </div>
                </div>
            </main>

            <AssetFormModal open={isAssetOpen} asset={editingAsset} onClose={() => { setIsAssetOpen(false); invalidateLibrary(); }} />
            <AssetDrawer asset={previewAsset} onClose={() => setPreviewAsset(null)} onCopy={copyAssetText} onDownload={downloadAsset} />
            <input ref={assetInputRef} type="file" accept="application/zip,.zip" className="hidden" onChange={(event) => void importAssetZip(event.target.files?.[0])} />
            <input ref={imageInputRef} type="file" accept="image/*" multiple className="hidden" onChange={(event) => void importImageFiles(event.target.files)} />
            <Modal title="重命名素材" open={Boolean(renamingAsset)} onCancel={() => setRenamingAsset(null)} onOk={() => void saveRename()} okText="保存" cancelText="取消">
                <Input value={renameTitle} maxLength={80} onChange={(event) => setRenameTitle(event.target.value)} placeholder="素材名称" onPressEnter={() => void saveRename()} />
            </Modal>

            <Modal title="移入回收站" open={Boolean(archivingAsset)} onCancel={() => setArchivingAsset(null)} onOk={() => archivingAsset && void changeStatus([archivingAsset.id], "archived")} okText="移入回收站" cancelText="取消">
                确定把「{archivingAsset?.title}」移入回收站吗？文件仍占用存储，可随时恢复。
            </Modal>
            <Modal title="永久删除" open={Boolean(deletingAsset)} onCancel={() => setDeletingAsset(null)} onOk={() => deletingAsset && void purgeIds([deletingAsset.id])} okText="永久删除" okButtonProps={{ danger: true }} cancelText="取消">
                确定永久删除「{deletingAsset?.title}」吗？此操作不能恢复。
            </Modal>
            <Modal title={folderEditor === "new" ? "新建文件夹" : "重命名文件夹"} open={Boolean(folderEditor)} onCancel={() => setFolderEditor(null)} onOk={() => void saveFolder()} okText="保存" cancelText="取消">
                <Input value={folderName} maxLength={40} onChange={(event) => setFolderName(event.target.value)} placeholder="分类名称" />
            </Modal>
        </div>
    );

    function copyAssetText(asset: Asset) {
        if (asset.kind !== "text") return;
        copyText(asset.data.content, "文本已复制");
    }

    function downloadAsset(asset: Asset) {
        if (asset.kind !== "image" && asset.kind !== "video" && asset.kind !== "audio") return;
        const url = asset.kind === "image" ? asset.data.dataUrl : asset.data.url;
        saveAs(url, `${asset.title || "asset"}.${asset.data.mimeType.split("/")[1] || "png"}`);
    }
}

function AssetCard({
    asset, selecting, selected, trash, onToggleSelect, onOpen, onRename, onEdit, onCopy, onDownload, onArchive, onRestore, onDelete,
}: {
    asset: Asset;
    selecting: boolean;
    selected: boolean;
    trash: boolean;
    onToggleSelect: (shiftKey: boolean) => void;
    onOpen: () => void;
    onRename: () => void;
    onEdit: () => void;
    onCopy: (asset: Asset) => void;
    onDownload: (asset: Asset) => void;
    onArchive: () => void;
    onRestore: () => void;
    onDelete: () => void;
}) {
    const emptyCover = (
        <div className="flex h-full items-center justify-center p-5 text-center text-sm leading-6 text-zinc-600 dark:text-zinc-300">
            {asset.kind === "text" ? asset.data.content : "暂无封面"}
        </div>
    );
    const loadingCover = <div className="h-full w-full bg-zinc-100 dark:bg-zinc-900" />;
    const onSelectClick = (event: { shiftKey: boolean }) => onToggleSelect(event.shiftKey);
    return (
        <article className={cn("asset-library-card", selected && "ring-2 ring-zinc-900 dark:ring-zinc-100")}>
            {selecting ? (
                <div className="absolute left-0 top-0 z-10 p-2">
                    <Checkbox checked={selected} onChange={(event) => onToggleSelect((event.nativeEvent as MouseEvent).shiftKey)} />
                </div>
            ) : (
                <Dropdown
                    trigger={["click"]}
                    placement="bottomRight"
                    menu={{
                        items: trash
                            ? [
                                  { key: "restore", icon: <RotateCcw className="size-3.5" />, label: "恢复", onClick: onRestore },
                                  { key: "delete", danger: true, icon: <Trash2 className="size-3.5" />, label: "永久删除", onClick: onDelete },
                              ]
                            : [
                                  { key: "edit", icon: <PencilLine className="size-3.5" />, label: "编辑", onClick: onEdit },
                                  ...(asset.kind === "text" ? [{ key: "copy", icon: <Copy className="size-3.5" />, label: "复制", onClick: () => void onCopy(asset) }] : []),
                                  ...(asset.kind === "image" || asset.kind === "video" || asset.kind === "audio"
                                      ? [{ key: "download", icon: <Download className="size-3.5" />, label: "下载", onClick: () => onDownload(asset) }]
                                      : []),
                                  { type: "divider" as const },
                                  { key: "archive", danger: true, icon: <Trash2 className="size-3.5" />, label: "删除", onClick: onArchive },
                              ],
                    }}
                >
                    <button
                        type="button"
                        aria-label="更多操作"
                        className="absolute right-2 top-2 z-20 grid size-8 place-items-center rounded-full border border-black/5 bg-white/85 text-zinc-700 shadow-sm backdrop-blur transition hover:bg-white dark:border-white/10 dark:bg-zinc-950/80 dark:text-zinc-200 dark:hover:bg-zinc-900"
                        onClick={(event) => event.stopPropagation()}
                    >
                        <Ellipsis className="size-4" />
                    </button>
                </Dropdown>
            )}
            <button type="button" className="asset-library-card-media relative block w-full text-left" onClick={selecting ? onSelectClick : onOpen}>
                {asset.kind === "text" ? emptyCover : <AssetMediaPreview asset={asset} alt={asset.title} className="h-full w-full object-cover" fallback={emptyCover} loadingFallback={loadingCover} />}
                {!selecting ? (
                    <span className="pointer-events-none absolute left-1.5 top-1.5 z-10 inline-flex items-center rounded-md border border-white/40 bg-black/55 px-2 py-0.5 text-[11px] font-medium leading-none text-white backdrop-blur-sm">
                        {assetKindLabel(asset.kind)}
                    </span>
                ) : null}
            </button>
            <button type="button" className="block w-full text-left" onClick={selecting ? onSelectClick : onOpen}>
                <div className="space-y-1 p-3">
                    <div className="line-clamp-2 text-sm text-zinc-900 dark:text-zinc-100">{assetPrompt(asset)}</div>
                    <div className="text-xs text-zinc-500 dark:text-zinc-400">{formatAssetDateTime(asset.createdAt)}</div>
                </div>
            </button>
        </article>
    );
}

function AssetDrawer({ asset, onClose, onCopy, onDownload }: { asset: Asset | null; onClose: () => void; onCopy: (asset: Asset) => void; onDownload: (asset: Asset) => void }) {
    const facts = asset ? assetArchiveFacts(asset) : [];
    const generationFacts = asset ? assetGenerationSummary(asset.generation) : [];
    const mediaStorageKey = asset?.kind === "video" || asset?.kind === "audio" ? asset.data.storageKey : undefined;
    const mediaFallback = asset?.kind === "video" || asset?.kind === "audio" ? asset.data.url || "" : "";
    const mediaUrl = useResourceAccessUrl(mediaStorageKey, mediaFallback, { variant: asset?.kind === "video" ? "playback" : "original" });
    return (
        <Drawer title="素材详情" open={Boolean(asset)} size="large" onClose={onClose}>
            {asset ? (
                <div className="space-y-5">
                    <div>
                        <Typography.Title level={4} className="!mb-1">{asset.title}</Typography.Title>
                        <p className="m-0 text-sm text-zinc-500 dark:text-zinc-400">
                            {asset.category || "未分类"} · {formatAssetDateTime(asset.createdAt)} 创建
                        </p>
                    </div>
                    {asset.kind === "text" ? (
                        <div className="rounded-lg border border-zinc-200 bg-zinc-50 p-5 text-sm leading-6 text-zinc-600 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-300">{asset.data.content}</div>
                    ) : asset.kind === "audio" ? (
                        <audio src={mediaUrl} controls className="w-full" />
                    ) : asset.kind === "video" ? (
                        <video src={mediaUrl} controls className="max-h-[65vh] w-full rounded-lg bg-black object-contain" />
                    ) : (
                        <div className="overflow-hidden rounded-lg border border-zinc-200 dark:border-zinc-800">
                            <AssetMediaPreview asset={asset} alt={asset.title} className="max-h-[65vh] w-full object-contain" fallback={<div className="p-5 text-sm text-zinc-500">暂无封面</div>} />
                        </div>
                    )}
                    <Space size={[4, 4]} wrap>
                        <Tag>{assetKindLabel(asset.kind)}</Tag>
                        {(asset.tags || []).map((tag) => <Tag key={tag}>{tag}</Tag>)}
                        <AssetStorageTag asset={asset} />
                    </Space>
                    <div>
                        <div className="mb-2 text-xs font-medium text-zinc-500 dark:text-zinc-400">文件信息</div>
                        <div className="grid grid-cols-2 gap-x-4 gap-y-3">
                            {facts.map((fact) => (
                                <div key={fact.label} className="min-w-0">
                                    <div className="text-xs text-zinc-400">{fact.label}</div>
                                    <div className="truncate text-sm text-zinc-800 dark:text-zinc-200" title={fact.value}>{fact.value}</div>
                                </div>
                            ))}
                        </div>
                    </div>
                    {generationFacts.length ? (
                        <div>
                            <div className="mb-2 text-xs font-medium text-zinc-500 dark:text-zinc-400">生成信息</div>
                            <div className="grid grid-cols-2 gap-x-4 gap-y-3">
                                {generationFacts.map((fact, index) => (
                                    <div key={`${fact.label}-${index}`} className="min-w-0">
                                        <div className="text-xs text-zinc-400">{fact.label}</div>
                                        <div className="truncate text-sm text-zinc-800 dark:text-zinc-200" title={fact.value}>{fact.value}</div>
                                    </div>
                                ))}
                            </div>
                        </div>
                    ) : null}
                    {asset.note ? (
                        <div>
                            <div className="mb-1 text-xs text-zinc-400">备注</div>
                            <p className="m-0 text-sm leading-6 text-zinc-600 dark:text-zinc-300">{asset.note}</p>
                        </div>
                    ) : null}
                    <Space>
                        {asset.kind === "text" ? <Button type="primary" icon={<Copy className="size-4" />} onClick={() => onCopy(asset)}>复制文本</Button> : null}
                        {asset.kind === "image" || asset.kind === "video" || asset.kind === "audio" ? (
                            <Button type="primary" icon={<Download className="size-4" />} onClick={() => onDownload(asset)}>
                                {asset.kind === "video" ? "下载视频" : asset.kind === "audio" ? "下载音频" : "下载图片"}
                            </Button>
                        ) : null}
                    </Space>
                </div>
            ) : null}
        </Drawer>
    );
}

function AssetStorageTag({ asset }: { asset: Asset }) {
    if (asset.kind !== "image" && asset.kind !== "video" && asset.kind !== "audio") return null;
    const storageKey = asset.data.storageKey;
    return (
        <Tag className="m-0 text-[11px]" color={resourceStorageTagColor(storageKey)} title={resourceStorageTitle(storageKey)}>
            {resourceStorageLabel(storageKey)}
        </Tag>
    );
}

function assetPrompt(asset: Asset) {
    const prompt = typeof asset.metadata?.prompt === "string" ? asset.metadata.prompt.trim() : "";
    if (prompt) return prompt;
    if (asset.kind === "text") return asset.data.content;
    return asset.title;
}

function assetArchiveFacts(asset: Asset) {
    const facts: Array<{ label: string; value: string }> = [
        { label: "类型", value: assetKindLabel(asset.kind) },
        { label: "分类", value: assetCategoryLabel(asset.category) },
    ];
    if (asset.kind === "image" || asset.kind === "video") {
        const tier = asset.kind === "video" ? videoResolutionTierLabel(asset.data.width, asset.data.height) : imageResolutionTierLabel(asset.data.width, asset.data.height);
        facts.push({ label: "清晰度", value: tier || "未知" });
        facts.push({ label: "画幅", value: mediaAspectRatioLabel(asset.data.width, asset.data.height) || "未知" });
        facts.push({ label: "尺寸", value: assetSizeLabel(asset.data.width, asset.data.height) });
    }
    if (asset.kind === "video" || asset.kind === "audio") {
        facts.push({ label: "时长", value: formatAssetClock(asset.data.durationMs) || "未知" });
    }
    if (asset.kind === "audio") {
        const bitrate = audioAverageBitrateKbps(asset.data.bytes, asset.data.durationMs);
        if (bitrate) facts.push({ label: isLosslessAudioMimeType(asset.data.mimeType) ? "码率（无损）" : "平均码率", value: `${bitrate} kbps` });
    }
    if (asset.kind !== "text") {
        facts.push({ label: "大小", value: formatBytes(asset.data.bytes || 0) || "未知" });
        facts.push({ label: "格式", value: mediaFormatLabel(asset.data.mimeType) || "未知" });
        facts.push({ label: "存储", value: resourceStorageLabel(asset.data.storageKey) });
    }
    facts.push({ label: "来源", value: asset.source || "未标注" });
    facts.push({ label: "创建", value: formatAssetDateTime(asset.createdAt) });
    facts.push({ label: "更新", value: formatAssetDateTime(asset.updatedAt) });
    return facts;
}

function assetSearchText(asset: Asset) {
    return [asset.title, asset.source || "", asset.category || "", (asset.tags || []).join(" "), asset.kind === "text" ? asset.data.content : asset.data.mimeType].join(" ").toLowerCase();
}

function assetKindLabel(kind: AssetKind) {
    if (kind === "image") return "图片";
    if (kind === "video") return "视频";
    if (kind === "audio") return "音频";
    return "文本";
}

function facetCounts(options: Array<{ label: string; value: string }>, remote: Record<string, number> | undefined, local: Asset[], keyOf: (asset: Asset) => string) {
    const counts = new Map<string, number>();
    options.forEach((option) => {
        if (remote) {
            if (option.value === "all" || option.value === "") counts.set(option.value, Object.values(remote).reduce((sum, value) => sum + value, 0));
            else counts.set(option.value, remote[option.value === "uncategorized" ? "" : option.value] || 0);
            return;
        }
        if (option.value === "all" || option.value === "") counts.set(option.value, local.length);
        else counts.set(option.value, local.filter((asset) => keyOf(asset) === option.value).length);
    });
    return counts;
}
