import { useEffect, useMemo, useRef } from "react";
import {
    ChevronDown,
    Download,
    Ellipsis,
    FolderPlus,
    ImagePlus,
    ListChecks,
    PencilLine,
    Plus,
    RotateCcw,
    Search,
    Trash2,
    Upload,
    X,
} from "lucide-react";
import { saveAs } from "file-saver";
import { Button, Checkbox, Dropdown, Empty, Input, Modal, Spin } from "antd";

import { AssetFilterGroup } from "./asset-filter-group";
import { kindOptions } from "@/features/assets/lib/asset-library-helpers";
import type { Asset, AssetKind } from "@/features/asset-state";
import { AssetFormModal } from "./asset-form-modal";
import { AssetCard, AssetDrawer } from "./asset-library-items";
import { formatStorageBytes } from "@/shared/lib/storage-format";
import { useCopyText } from "@/shared/hooks/use-copy-text";
import { cn } from "@/shared/lib/utils";
import { exportAssets } from "@/features/assets/services/asset-transfer";
import { useAssetLibrary } from "../hooks/use-asset-library";
import "./assets-page.css";

/** 素材库页面：左固定极简筛选侧栏（含回收站与底部配额） + 右侧单行紧凑工具栏与素材网格。 */
export default function AssetsLibraryPage() {
    const {
        navigate,
        assetInputRef,
        imageInputRef,
        token,
        accountAssetsReady,
        storageUsage,
        storageUsageLoading,
        retentionDays,
        viewMode,
        setViewMode,
        keyword,
        setKeyword,
        kindFilter,
        setKindFilter,
        categoryFilter,
        setCategoryFilter,
        folderFilter,
        setFolderFilter,
        hasMore,
        loadingMore,
        loadMore,
        editingAsset,
        setEditingAsset,
        isAssetOpen,
        setIsAssetOpen,
        previewAsset,
        setPreviewAsset,
        deletingAsset,
        setDeletingAsset,
        forceDeleteTarget,
        confirmForceDelete,
        cancelForceDelete,
        archivingAsset,
        setArchivingAsset,
        selecting,
        setSelecting,
        selectedIds,
        setSelectedIds,
        batchWorking,
        folderEditor,
        setFolderEditor,
        folderName,
        setFolderName,
        renamingAsset,
        setRenamingAsset,
        renameTitle,
        setRenameTitle,
        folders,
        localPool,
        pendingAssets,
        visibleAssets,
        total,
        categoryOptions,
        folderOptions,
        kindCounts,
        categoryCounts,
        folderCounts,
        assetPageQuery,
        invalidateLibrary,
        toggleSelect,
        importImageFiles,
        saveRename,
        changeStatus,
        purgeIds,
        saveFolder,
        removeFolder,
        importAssetZip,
        moveSelectedToFolder,
        syncError,
        syncingPending,
        retryPendingSync,
        persistenceStatus,
        persistenceError,
    } = useAssetLibrary();
    const copyText = useCopyText();
    const scrollContainerRef = useRef<HTMLElement>(null);
    const loadMoreSentinelRef = useRef<HTMLDivElement>(null);

    const folderById = useMemo(() => new Map(folders.map((folder) => [folder.id, folder])), [folders]);

    useEffect(() => {
        if (!hasMore || loadingMore) return;
        const sentinel = loadMoreSentinelRef.current;
        if (!sentinel || typeof IntersectionObserver === "undefined") return;
        const observer = new IntersectionObserver(
            (entries) => {
                if (entries.some((entry) => entry.isIntersecting)) {
                    loadMore();
                }
            },
            {
                root: scrollContainerRef.current,
                rootMargin: "240px",
            },
        );
        observer.observe(sentinel);
        return () => observer.disconnect();
    }, [hasMore, loadingMore, loadMore]);

    if (!accountAssetsReady) {
        return (
            <div className="flex h-full items-center justify-center bg-background">
                <Spin size="large" />
            </div>
        );
    }

    const switchToLibrary = () => {
        if (viewMode !== "library") {
            setViewMode("library");
            setSelectedIds([]);
        }
    };

    const isTrash = viewMode === "trash";

    return (
        <div className="flex h-full flex-col overflow-hidden bg-background text-zinc-900 dark:text-zinc-100">
            <main ref={scrollContainerRef} className="assets-library-page hover-scrollbar min-h-0 flex-1 overflow-y-auto">
                <div className="mx-auto flex w-full max-w-7xl flex-col gap-6 px-4 py-6 sm:px-6 lg:flex-row lg:items-start lg:gap-8">
                    {/* 左侧极简筛选侧栏 */}
                    <aside
                        className="w-full shrink-0 lg:sticky lg:top-6 lg:w-[220px]"
                        aria-label="筛选"
                    >
                        <div className="flex flex-col gap-5">
                            {/* 顶部云端存储配额 */}
                            <div className="border-b border-zinc-200/70 px-2.5 pb-4 dark:border-zinc-800/70">
                                <div className="flex items-center justify-between gap-2">
                                    <span className="text-[11px] font-medium tracking-wide text-zinc-400 dark:text-zinc-500">
                                        云端空间
                                    </span>
                                    <button
                                        type="button"
                                        className="cursor-pointer border-0 !bg-transparent p-0 text-[11px] font-medium !text-zinc-500 transition-colors hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-zinc-100"
                                        onClick={() => navigate("/recharge?tab=storage")}
                                    >
                                        扩容
                                    </button>
                                </div>
                                {storageUsageLoading ? (
                                    <div className="mt-2 space-y-2" aria-hidden>
                                        <div className="h-3.5 w-28 animate-pulse rounded bg-zinc-200/80 dark:bg-zinc-800/60" />
                                        <div className="h-1.5 w-full animate-pulse rounded-full bg-zinc-200/80 dark:bg-zinc-800/60" />
                                    </div>
                                ) : (
                                    <>
                                        <div className="mt-1.5 flex items-baseline gap-1 text-xs tabular-nums">
                                            <span className="font-medium text-zinc-900 dark:text-zinc-100">
                                                {formatStorageBytes(storageUsage?.bytes ?? 0)}
                                            </span>
                                            <span className="text-zinc-400 dark:text-zinc-500">
                                                /{" "}
                                                {storageUsage?.unlimited || !(storageUsage?.quotaBytes ?? 0)
                                                    ? "不限"
                                                    : formatStorageBytes(storageUsage?.quotaBytes ?? 0)}
                                            </span>
                                        </div>
                                        <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-zinc-100 dark:bg-zinc-800">
                                            <div
                                                className={cn(
                                                    "h-full rounded-full transition-all",
                                                    storageUsage?.readOnly || storageUsage?.overLimit
                                                        ? "bg-red-500"
                                                        : "bg-zinc-900 dark:bg-zinc-200",
                                                )}
                                                style={{
                                                    width: `${
                                                        storageUsage?.unlimited || !(storageUsage?.quotaBytes ?? 0)
                                                            ? 0
                                                            : Math.min(
                                                                  100,
                                                                  ((storageUsage?.bytes ?? 0) /
                                                                      (storageUsage?.quotaBytes ?? 1)) *
                                                                      100,
                                                              )
                                                    }%`,
                                                }}
                                            />
                                        </div>
                                    </>
                                )}
                                {storageUsage?.readOnly ? (
                                    <p className="mt-1.5 mb-0 text-[11px] leading-4 text-red-600 dark:text-red-400">
                                        空间已超额且宽限期结束，当前只读，请清理或扩容。
                                    </p>
                                ) : storageUsage?.overLimit ? (
                                    <p className="mt-1.5 mb-0 text-[11px] leading-4 text-amber-700 dark:text-amber-400">
                                        空间已超额，宽限期至{" "}
                                        {storageUsage.readOnlyAt
                                            ? new Date(storageUsage.readOnlyAt).toLocaleDateString()
                                            : "到期"}
                                        。
                                    </p>
                                ) : null}
                            </div>

                            <AssetFilterGroup
                                title="类型"
                                options={kindOptions}
                                value={isTrash ? undefined : kindFilter}
                                counts={kindCounts}
                                onChange={(value) => {
                                    switchToLibrary();
                                    setKindFilter(value as AssetKind | "all");
                                }}
                            />
                            <AssetFilterGroup
                                title="分类"
                                options={categoryOptions}
                                value={isTrash ? undefined : categoryFilter}
                                counts={categoryCounts}
                                onChange={(value) => {
                                    switchToLibrary();
                                    setCategoryFilter(value);
                                }}
                            />
                            <AssetFilterGroup
                                title="文件夹"
                                headerAction={
                                    <button
                                        type="button"
                                        aria-label="新建文件夹"
                                        title="新建文件夹"
                                        className="grid size-5 cursor-pointer place-items-center rounded !bg-transparent !text-zinc-400 transition-colors hover:!bg-zinc-100 hover:!text-zinc-700 dark:hover:!bg-zinc-800 dark:hover:!text-zinc-200"
                                        onClick={() => {
                                            setFolderEditor("new");
                                            setFolderName("");
                                        }}
                                    >
                                        <FolderPlus className="size-3.5" />
                                    </button>
                                }
                                options={folderOptions}
                                value={isTrash ? undefined : folderFilter}
                                counts={folderCounts}
                                onChange={(value) => {
                                    switchToLibrary();
                                    setFolderFilter(value);
                                }}
                                renderItemAction={(option) => {
                                    const folder = folderById.get(option.value);
                                    if (!folder) return null;
                                    return (
                                        <Dropdown
                                            trigger={["click"]}
                                            placement="bottomRight"
                                            menu={{
                                                items: [
                                                    {
                                                        key: "rename",
                                                        icon: <PencilLine className="size-3.5" />,
                                                        label: "重命名",
                                                        onClick: ({ domEvent }) => {
                                                            domEvent.stopPropagation();
                                                            setFolderEditor(folder);
                                                            setFolderName(folder.name);
                                                        },
                                                    },
                                                    {
                                                        key: "delete",
                                                        danger: true,
                                                        icon: <Trash2 className="size-3.5" />,
                                                        label: "删除",
                                                        onClick: ({ domEvent }) => {
                                                            domEvent.stopPropagation();
                                                            void removeFolder(folder);
                                                        },
                                                    },
                                                ],
                                            }}
                                        >
                                            <button
                                                type="button"
                                                aria-label={`更多操作：${folder.name}`}
                                                className="grid size-6 cursor-pointer place-items-center rounded-md !bg-transparent !text-zinc-400 transition-colors hover:!bg-zinc-200/70 hover:!text-zinc-800 dark:hover:!bg-zinc-700/70 dark:hover:!text-zinc-100"
                                                onClick={(event) => event.stopPropagation()}
                                            >
                                                <Ellipsis className="size-3.5" />
                                            </button>
                                        </Dropdown>
                                    );
                                }}
                            />

                            {/* 回收站入口 */}
                            <div className="border-t border-zinc-200/70 pt-3 dark:border-zinc-800/70">
                                <button
                                    type="button"
                                    aria-pressed={isTrash}
                                    className={cn(
                                        "flex h-8 w-full cursor-pointer items-center gap-2 rounded-lg border-0 px-2.5 text-[13px] transition-colors",
                                        isTrash
                                            ? "!bg-zinc-100 font-medium !text-zinc-900 dark:!bg-zinc-800/80 dark:!text-zinc-50"
                                            : "!bg-transparent !text-zinc-600 hover:!bg-zinc-100/70 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!bg-zinc-800/50 dark:hover:!text-zinc-100",
                                    )}
                                    onClick={() => {
                                        setViewMode(isTrash ? "library" : "trash");
                                        setSelectedIds([]);
                                    }}
                                >
                                    <Trash2 className="size-3.5 shrink-0" />
                                    <span>回收站</span>
                                </button>
                            </div>
                        </div>
                    </aside>

                    {/* 右侧主内容区 */}
                    <div className="flex min-w-0 flex-1 flex-col gap-5">
                        {/* 单行紧凑工具栏 */}
                        <section
                            className="flex flex-wrap items-center justify-between gap-2.5"
                            aria-label="搜索与操作"
                        >
                            <div className="w-full sm:w-72">
                                <Input
                                    allowClear
                                    prefix={<Search className="size-3.5 text-zinc-400" />}
                                    value={keyword}
                                    placeholder="搜索素材名称、标签或来源..."
                                    onChange={(event) => {
                                        setKeyword(event.target.value);
                                    }}
                                />
                            </div>

                            <div className="flex flex-wrap items-center gap-2">
                                {!isTrash ? (
                                    <>
                                        <Dropdown
                                            trigger={["click"]}
                                            placement="bottomRight"
                                            menu={{
                                                items: [
                                                    {
                                                        key: "upload-image",
                                                        icon: <ImagePlus className="size-3.5" />,
                                                        label: "上传图片",
                                                        onClick: () => imageInputRef.current?.click(),
                                                    },
                                                    {
                                                        key: "create-asset",
                                                        icon: <Plus className="size-3.5" />,
                                                        label: "新增素材",
                                                        onClick: () => {
                                                            setEditingAsset(null);
                                                            setIsAssetOpen(true);
                                                        },
                                                    },
                                                ],
                                            }}
                                        >
                                            <button
                                                type="button"
                                                className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border-0 !bg-zinc-900 px-3 text-[13px] font-medium !text-white transition-colors hover:!bg-zinc-800 dark:!bg-zinc-100 dark:!text-zinc-900 dark:hover:!bg-zinc-200"
                                            >
                                                <Upload className="size-3.5" />
                                                <span>上传</span>
                                                <ChevronDown className="size-3.5 opacity-70" />
                                            </button>
                                        </Dropdown>

                                        <button
                                            type="button"
                                            className={cn(
                                                "inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border px-3 text-[13px] transition-colors",
                                                selecting
                                                    ? "border-zinc-900 !bg-zinc-900 font-medium !text-white dark:border-zinc-100 dark:!bg-zinc-100 dark:!text-zinc-900"
                                                    : "border-zinc-200 !bg-white !text-zinc-700 hover:!bg-zinc-50 dark:border-zinc-800 dark:!bg-zinc-900 dark:!text-zinc-300 dark:hover:!bg-zinc-800",
                                            )}
                                            onClick={() => {
                                                setSelecting((value) => !value);
                                                setSelectedIds([]);
                                            }}
                                        >
                                            {selecting ? <X className="size-3.5" /> : <ListChecks className="size-3.5" />}
                                            <span>{selecting ? "退出选择" : "批量"}</span>
                                        </button>

                                        <Dropdown
                                            trigger={["click"]}
                                            placement="bottomRight"
                                            menu={{
                                                items: [
                                                    {
                                                        key: "import-zip",
                                                        icon: <Upload className="size-3.5" />,
                                                        label: "导入 ZIP",
                                                        onClick: () => assetInputRef.current?.click(),
                                                    },
                                                    {
                                                        key: "export-assets",
                                                        icon: <Download className="size-3.5" />,
                                                        label: "导出素材",
                                                        onClick: () =>
                                                            void exportAssets(
                                                                token
                                                                    ? [...pendingAssets, ...visibleAssets]
                                                                    : localPool,
                                                            ),
                                                    },
                                                ],
                                            }}
                                        >
                                            <button
                                                type="button"
                                                aria-label="更多操作"
                                                className="grid size-8 cursor-pointer place-items-center rounded-lg border border-zinc-200 !bg-white !text-zinc-600 transition-colors hover:!bg-zinc-50 hover:!text-zinc-900 dark:border-zinc-800 dark:!bg-zinc-900 dark:!text-zinc-400 dark:hover:!bg-zinc-800 dark:hover:!text-zinc-100"
                                            >
                                                <Ellipsis className="size-4" />
                                            </button>
                                        </Dropdown>
                                    </>
                                ) : (
                                    <>
                                        <Button
                                            danger
                                            disabled={!visibleAssets.length || batchWorking}
                                            onClick={() => void purgeIds(visibleAssets.map((asset) => asset.id))}
                                        >
                                            清空本页
                                        </Button>
                                        <button
                                            type="button"
                                            className={cn(
                                                "inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border px-3 text-[13px] transition-colors",
                                                selecting
                                                    ? "border-zinc-900 !bg-zinc-900 font-medium !text-white dark:border-zinc-100 dark:!bg-zinc-100 dark:!text-zinc-900"
                                                    : "border-zinc-200 !bg-white !text-zinc-700 hover:!bg-zinc-50 dark:border-zinc-800 dark:!bg-zinc-900 dark:!text-zinc-300 dark:hover:!bg-zinc-800",
                                            )}
                                            onClick={() => {
                                                setSelecting((value) => !value);
                                                setSelectedIds([]);
                                            }}
                                        >
                                            {selecting ? <X className="size-3.5" /> : <ListChecks className="size-3.5" />}
                                            <span>{selecting ? "退出选择" : "批量"}</span>
                                        </button>
                                        <button
                                            type="button"
                                            className="inline-flex h-8 cursor-pointer items-center gap-1 border-0 !bg-transparent px-2 text-[13px] !text-zinc-500 transition-colors hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-zinc-100"
                                            onClick={() => {
                                                setViewMode("library");
                                                setSelectedIds([]);
                                            }}
                                        >
                                            <RotateCcw className="size-3.5" />
                                            <span>返回素材库</span>
                                        </button>
                                    </>
                                )}
                            </div>
                        </section>

                        {isTrash ? (
                            <p className="m-0 text-xs text-zinc-400 dark:text-zinc-500">
                                {retentionDays > 0
                                    ? `回收站素材保留 ${retentionDays} 天，到期后永久删除，期间仍占用存储空间。`
                                    : "回收站素材不会自动清理，仍占用存储空间。"}
                            </p>
                        ) : null}

                        {/* 批量操作条 */}
                        {selecting ? (
                            <div className="flex flex-wrap items-center gap-2 rounded-xl border border-zinc-200/80 bg-zinc-50/80 px-3 py-2 text-xs dark:border-zinc-800 dark:bg-zinc-900/60">
                                <Checkbox
                                    checked={
                                        visibleAssets.length > 0 &&
                                        visibleAssets.every((asset) => selectedIds.includes(asset.id))
                                    }
                                    onChange={(event) =>
                                        setSelectedIds(
                                            event.target.checked ? visibleAssets.map((asset) => asset.id) : [],
                                        )
                                    }
                                >
                                    本页全选
                                </Checkbox>
                                <span className="text-zinc-500 tabular-nums dark:text-zinc-400">
                                    已选 {selectedIds.length} 项
                                </span>
                                <div className="ml-auto flex flex-wrap items-center gap-1.5">
                                    {!isTrash ? (
                                        <Button
                                            size="small"
                                            disabled={!selectedIds.length}
                                            onClick={() =>
                                                void exportAssets(
                                                    visibleAssets.filter((asset) => selectedIds.includes(asset.id)),
                                                )
                                            }
                                        >
                                            导出选中
                                        </Button>
                                    ) : null}
                                    {!isTrash && folders.length ? (
                                        <Button
                                            size="small"
                                            disabled={!selectedIds.length}
                                            onClick={() => {
                                                const folderId =
                                                    folderFilter !== "all" && folderFilter !== "uncategorized"
                                                        ? folderFilter
                                                        : folders[0]?.id || "";
                                                void moveSelectedToFolder(selectedIds, folderId);
                                            }}
                                        >
                                            移到当前文件夹
                                        </Button>
                                    ) : null}
                                    {!isTrash ? (
                                        <Button
                                            size="small"
                                            disabled={!selectedIds.length || batchWorking}
                                            onClick={() => void changeStatus(selectedIds, "archived")}
                                        >
                                            移入回收站
                                        </Button>
                                    ) : (
                                        <Button
                                            size="small"
                                            disabled={!selectedIds.length || batchWorking}
                                            onClick={() => void changeStatus(selectedIds, "confirmed")}
                                        >
                                            恢复
                                        </Button>
                                    )}
                                    <Button
                                        size="small"
                                        danger
                                        disabled={!selectedIds.length || batchWorking}
                                        onClick={() => void purgeIds(selectedIds)}
                                    >
                                        永久删除
                                    </Button>
                                </div>
                            </div>
                        ) : null}

                        {/* 同步告警 */}
                        {persistenceStatus === "error" || syncError ? (
                            <div
                                role="alert"
                                className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-300/80 bg-amber-50/70 px-4 py-2.5 text-xs text-amber-800 dark:border-amber-800 dark:bg-amber-950/30 dark:text-amber-300"
                            >
                                <span>
                                    {persistenceStatus === "error"
                                        ? `本地保存失败：${persistenceError || "请重试"}`
                                        : `本地已保存，云端同步失败：${syncError}`}
                                </span>
                                <Button size="small" loading={syncingPending} onClick={() => void retryPendingSync()}>
                                    重试
                                </Button>
                            </div>
                        ) : null}

                        {/* 待同步本地素材 */}
                        {token && pendingAssets.length ? (
                            <section
                                aria-label="待同步本地素材"
                                className="flex flex-col gap-3 rounded-xl border border-dashed border-amber-300/80 p-3.5 dark:border-amber-800"
                            >
                                <div className="flex flex-wrap items-center justify-between gap-2">
                                    <span className="text-xs font-medium text-amber-700 dark:text-amber-400">
                                        待同步本地素材（{pendingAssets.length}）
                                    </span>
                                    <Button size="small" loading={syncingPending} onClick={() => void retryPendingSync()}>
                                        重试同步
                                    </Button>
                                </div>
                                <div className="assets-library-grid">
                                    {pendingAssets.map((asset) => (
                                        <AssetCard
                                            key={`pending-${asset.id}`}
                                            asset={asset}
                                            selecting={selecting}
                                            selected={selectedIds.includes(asset.id)}
                                            trash={isTrash}
                                            onToggleSelect={(shiftKey) => toggleSelect(asset.id, shiftKey)}
                                            onOpen={() => setPreviewAsset(asset)}
                                            onRename={() => {
                                                setRenamingAsset(asset);
                                                setRenameTitle(asset.title);
                                            }}
                                            onEdit={() => {
                                                setEditingAsset(asset);
                                                setIsAssetOpen(true);
                                            }}
                                            onCopy={copyAssetText}
                                            onDownload={downloadAsset}
                                            onArchive={() => setArchivingAsset(asset)}
                                            onRestore={() => void changeStatus([asset.id], "confirmed")}
                                            onDelete={() => setDeletingAsset(asset)}
                                        />
                                    ))}
                                </div>
                            </section>
                        ) : null}

                        {/* 素材列表主区 */}
                        {token && assetPageQuery.isError ? (
                            <div
                                role="alert"
                                className="flex flex-col items-center gap-3 rounded-xl border border-red-200/80 bg-red-50/60 px-4 py-10 text-center text-sm text-red-700 dark:border-red-900/60 dark:bg-red-950/30 dark:text-red-300"
                            >
                                <div>
                                    素材加载失败：
                                    {assetPageQuery.error instanceof Error
                                        ? assetPageQuery.error.message
                                        : "请稍后重试"}
                                </div>
                                <Button
                                    icon={<RotateCcw className="size-4" />}
                                    loading={assetPageQuery.isFetching}
                                    onClick={() => void assetPageQuery.refetch()}
                                >
                                    重试
                                </Button>
                            </div>
                        ) : assetPageQuery.isLoading && token ? (
                            <div className="assets-library-grid" aria-hidden>
                                {Array.from({ length: 12 }).map((_, index) => (
                                    <div
                                        key={index}
                                        className="aspect-[4/3] animate-pulse rounded-xl border border-zinc-200/60 bg-zinc-100 dark:border-zinc-800/70 dark:bg-zinc-900"
                                    />
                                ))}
                            </div>
                        ) : (
                            <>
                                {visibleAssets.length ? (
                                    <div className="assets-library-grid">
                                        {visibleAssets.map((asset) => (
                                            <AssetCard
                                                key={asset.id}
                                                asset={asset}
                                                selecting={selecting}
                                                selected={selectedIds.includes(asset.id)}
                                                trash={isTrash}
                                                onToggleSelect={(shiftKey) => toggleSelect(asset.id, shiftKey)}
                                                onOpen={() => setPreviewAsset(asset)}
                                                onRename={() => {
                                                    setRenamingAsset(asset);
                                                    setRenameTitle(asset.title);
                                                }}
                                                onEdit={() => {
                                                    setEditingAsset(asset);
                                                    setIsAssetOpen(true);
                                                }}
                                                onCopy={copyAssetText}
                                                onDownload={downloadAsset}
                                                onArchive={() => setArchivingAsset(asset)}
                                                onRestore={() => void changeStatus([asset.id], "confirmed")}
                                                onDelete={() => setDeletingAsset(asset)}
                                            />
                                        ))}
                                    </div>
                                ) : null}

                                {!visibleAssets.length && !(token && pendingAssets.length) ? (
                                    <Empty
                                        image={Empty.PRESENTED_IMAGE_SIMPLE}
                                        description={
                                            isTrash
                                                ? "回收站是空的"
                                                : keyword || kindFilter !== "all" || categoryFilter || folderFilter !== "all"
                                                  ? "没有符合筛选的素材"
                                                  : "素材库是空的，生成结果会自动入库，也可手动上传"
                                        }
                                        className="py-24"
                                    />
                                ) : null}

                                {hasMore ? (
                                    <div
                                        ref={loadMoreSentinelRef}
                                        className="flex items-center justify-center py-4 text-xs text-zinc-400 dark:text-zinc-500"
                                    >
                                        {loadingMore ? (
                                            <span className="inline-flex items-center gap-2">
                                                <Spin size="small" />
                                                <span>加载更多...</span>
                                            </span>
                                        ) : null}
                                    </div>
                                ) : visibleAssets.length > 0 && total > 40 ? (
                                    <div className="py-3 text-center text-xs text-zinc-400 dark:text-zinc-500">
                                        已加载全部 {total} 项
                                    </div>
                                ) : null}
                            </>
                        )}
                    </div>
                </div>
            </main>

            <AssetFormModal
                open={isAssetOpen}
                asset={editingAsset}
                onClose={() => {
                    setIsAssetOpen(false);
                    invalidateLibrary();
                }}
            />
            <AssetDrawer
                asset={previewAsset}
                onClose={() => setPreviewAsset(null)}
                onCopy={copyAssetText}
                onDownload={downloadAsset}
            />
            <input
                ref={assetInputRef}
                type="file"
                accept="application/zip,.zip"
                className="hidden"
                onChange={(event) => void importAssetZip(event.target.files?.[0])}
            />
            <input
                ref={imageInputRef}
                type="file"
                accept="image/*"
                multiple
                className="hidden"
                onChange={(event) => void importImageFiles(event.target.files)}
            />
            <Modal
                title="重命名素材"
                open={Boolean(renamingAsset)}
                onCancel={() => setRenamingAsset(null)}
                onOk={() => void saveRename()}
                okText="保存"
                cancelText="取消"
            >
                <Input
                    value={renameTitle}
                    maxLength={80}
                    onChange={(event) => setRenameTitle(event.target.value)}
                    placeholder="素材名称"
                    onPressEnter={() => void saveRename()}
                />
            </Modal>

            <Modal
                title="移入回收站"
                open={Boolean(archivingAsset)}
                onCancel={() => setArchivingAsset(null)}
                onOk={() => archivingAsset && void changeStatus([archivingAsset.id], "archived")}
                okText="移入回收站"
                cancelText="取消"
            >
                确定把「{archivingAsset?.title}」移入回收站吗？文件仍占用存储，可随时恢复。
            </Modal>
            <Modal
                title="永久删除"
                open={Boolean(deletingAsset)}
                onCancel={() => setDeletingAsset(null)}
                onOk={() => deletingAsset && void purgeIds([deletingAsset.id])}
                okText="永久删除"
                okButtonProps={{ danger: true, loading: batchWorking }}
                cancelText="取消"
            >
                确定永久删除「{deletingAsset?.title}」吗？此操作不能恢复。
            </Modal>
            <Modal
                title="强制彻底删除素材"
                open={Boolean(forceDeleteTarget)}
                onCancel={cancelForceDelete}
                onOk={() => void confirmForceDelete()}
                okText="强制彻底删除"
                okButtonProps={{ danger: true, loading: batchWorking }}
                cancelText="取消"
            >
                <p className="m-0">
                    该素材仍被画布引用（涉及 {forceDeleteTarget?.canvasCount ?? 1}{" "}
                    个画布），强制删除将立即释放存储空间并清除画布中对应失效预览，是否强制彻底删除？
                </p>
            </Modal>
            <Modal
                title={folderEditor === "new" ? "新建文件夹" : "重命名文件夹"}
                open={Boolean(folderEditor)}
                onCancel={() => setFolderEditor(null)}
                onOk={() => void saveFolder()}
                okText="保存"
                cancelText="取消"
            >
                <Input
                    value={folderName}
                    maxLength={40}
                    onChange={(event) => setFolderName(event.target.value)}
                    placeholder="文件夹名称"
                    onPressEnter={() => void saveFolder()}
                />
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
