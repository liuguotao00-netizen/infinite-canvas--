import { Download, FolderPlus, Plus, RotateCcw, Search, Trash2, Upload } from "lucide-react";
import { saveAs } from "file-saver";
import { Button, Checkbox, Empty, Input, Modal, Pagination, Spin } from "antd";

import { AssetFilterGroup } from "./asset-filter-group";
import { kindOptions } from "@/features/assets/lib/asset-library-helpers";
import type { AssetKind } from "@/features/asset-state";
import { AssetFormModal } from "./asset-form-modal";
import { AssetCard, AssetDrawer } from "./asset-library-items";
import { StorageCapacityBar } from "@/shared/components/storage-capacity-bar";
import { useCopyText } from "@/shared/hooks/use-copy-text";
import type { Asset } from "@/features/asset-state";
import { exportAssets } from "@/features/assets/services/asset-transfer";
import { useAssetLibrary } from "../hooks/use-asset-library";
import "./assets-page.css";

/** 素材库页面：仅负责组合 Hook 状态与展示组件，业务查询/同步逻辑位于 useAssetLibrary。 */
export default function AssetsLibraryPage() {
    const { navigate, assetInputRef, imageInputRef, token, accountAssetsReady, storageUsage, storageUsageLoading, retentionDays, viewMode, setViewMode, keyword, setKeyword, kindFilter, setKindFilter, categoryFilter, setCategoryFilter, folderFilter, setFolderFilter, page, setPage, pageSize, setPageSize, editingAsset, setEditingAsset, isAssetOpen, setIsAssetOpen, previewAsset, setPreviewAsset, deletingAsset, setDeletingAsset, forceDeleteTarget, confirmForceDelete, cancelForceDelete, archivingAsset, setArchivingAsset, selecting, setSelecting, selectedIds, setSelectedIds, batchWorking, folderEditor, setFolderEditor, folderName, setFolderName, renamingAsset, setRenamingAsset, renameTitle, setRenameTitle, folders, localPool, pendingAssets, visibleAssets, total, categoryOptions, folderOptions, kindCounts, categoryCounts, folderCounts, assetPageQuery, invalidateLibrary, toggleSelect, importImageFiles, saveRename, changeStatus, purgeIds, saveFolder, removeFolder, importAssetZip, moveSelectedToFolder, syncError, syncingPending, retryPendingSync, persistenceStatus, persistenceError } = useAssetLibrary();
    const copyText = useCopyText();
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
                                    <Button size="large" icon={<Download className="size-4" />} onClick={() => void exportAssets(token ? [...pendingAssets, ...visibleAssets] : localPool)}>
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
                                        void moveSelectedToFolder(selectedIds, folderId);
                                    }}
                                >
                                    移到当前分类
                                </Button>
                            ) : null}
                        </div>
                    ) : null}

                    <div className="assets-collection-layout">
                        <aside className="assets-collection-filters" aria-label="筛选">
                            <div className="assets-collection-filter-scroll">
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
                            {persistenceStatus === "error" || syncError ? (
                                <div role="alert" className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-800 dark:border-amber-800 dark:bg-amber-950/30 dark:text-amber-300">
                                    <span>{persistenceStatus === "error" ? `本地保存失败：${persistenceError || "请重试"}` : `本地已保存，云端同步失败：${syncError}`}</span>
                                    <Button size="small" loading={syncingPending} onClick={() => void retryPendingSync()}>
                                        重试
                                    </Button>
                                </div>
                            ) : null}
                            {token && pendingAssets.length ? (
                                <section aria-label="待同步本地素材" className="flex flex-col gap-3 rounded-xl border border-dashed border-amber-300 p-3 dark:border-amber-800">
                                    <div className="flex flex-wrap items-center justify-between gap-2">
                                        <span className="text-sm font-medium text-amber-700 dark:text-amber-400">待同步本地素材（{pendingAssets.length}）</span>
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
                                </section>
                            ) : null}
                            {token && assetPageQuery.isError ? (
                                <div role="alert" className="flex flex-col items-center gap-3 rounded-xl border border-red-200 bg-red-50 px-4 py-10 text-center text-sm text-red-700 dark:border-red-900/60 dark:bg-red-950/30 dark:text-red-300">
                                    <div>素材加载失败：{assetPageQuery.error instanceof Error ? assetPageQuery.error.message : "请稍后重试"}</div>
                                    <Button icon={<RotateCcw className="size-4" />} loading={assetPageQuery.isFetching} onClick={() => void assetPageQuery.refetch()}>
                                        重试
                                    </Button>
                                </div>
                            ) : assetPageQuery.isLoading && token ? (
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
                                    {!visibleAssets.length && !(token && pendingAssets.length) ? (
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
            <Modal title="永久删除" open={Boolean(deletingAsset)} onCancel={() => setDeletingAsset(null)} onOk={() => deletingAsset && void purgeIds([deletingAsset.id])} okText="永久删除" okButtonProps={{ danger: true, loading: batchWorking }} cancelText="取消">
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
                    该素材仍被画布引用（涉及 {forceDeleteTarget?.canvasCount ?? 1} 个画布），强制删除将立即释放存储空间并清除画布中对应失效预览，是否强制彻底删除？
                </p>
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
