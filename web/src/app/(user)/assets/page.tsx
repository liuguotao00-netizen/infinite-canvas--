"use client";

import { Copy, Download, PencilLine, Plus, Search, Trash2, Upload } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { App, Button, Drawer, Empty, Image, Input, Modal, Pagination, Space, Spin, Tag, Typography } from "antd";
import { saveAs } from "file-saver";

import { AssetFilterGroup } from "@/components/assets/asset-filter-group";
import { AssetFormModal } from "@/components/assets/asset-form-modal";
import { StorageCapacityBar } from "@/components/storage/storage-capacity-bar";
import { useCopyText } from "@/hooks/use-copy-text";
import { useUserStorageUsage } from "@/hooks/use-user-storage-usage";
import { formatBytes } from "@/lib/image-utils";
import { useAssetStore, type Asset, type AssetKind } from "@/stores/use-asset-store";
import { exportAssets, readAssetPackage } from "./asset-transfer";
import "./assets-page.css";

const kindOptions = [
    { label: "全部", value: "all" },
    { label: "文本", value: "text" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
    { label: "音频", value: "audio" },
];

export default function AssetsPage() {
    const { message } = App.useApp();
    const copyText = useCopyText();
    const assetInputRef = useRef<HTMLInputElement>(null);
    const assets = useAssetStore((state) => state.assets);
    const accountAssetsReady = useAssetStore((state) => state.accountAssetsReady);
    const { usage: storageUsage, loading: storageUsageLoading } = useUserStorageUsage(accountAssetsReady);
    const addAsset = useAssetStore((state) => state.addAsset);
    const removeAsset = useAssetStore((state) => state.removeAsset);
    const [keyword, setKeyword] = useState("");
    const [kindFilter, setKindFilter] = useState<AssetKind | "all">("all");
    const [categoryFilter, setCategoryFilter] = useState("");
    const [tagFilters, setTagFilters] = useState<string[]>([]);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(12);
    const [editingAsset, setEditingAsset] = useState<Asset | null>(null);
    const [isAssetOpen, setIsAssetOpen] = useState(false);
    const [previewAsset, setPreviewAsset] = useState<Asset | null>(null);
    const [deletingAsset, setDeletingAsset] = useState<Asset | null>(null);
    const validAssets = useMemo(() => assets.filter((asset) => asset.kind === "text" || asset.kind === "image" || asset.kind === "video" || asset.kind === "audio"), [assets]);
    const categories = useMemo(() => Array.from(new Set(validAssets.flatMap((asset) => asset.category ? [asset.category] : []))), [validAssets]);
    const tags = useMemo(() => Array.from(new Set(validAssets.flatMap((asset) => asset.tags))), [validAssets]);

    const filteredAssets = useMemo(() => {
        const query = keyword.trim().toLowerCase();
        return validAssets.filter((asset) => {
            if (kindFilter !== "all" && asset.kind !== kindFilter) return false;
            if (categoryFilter && asset.category !== categoryFilter) return false;
            if (tagFilters.length && !tagFilters.some((tag) => asset.tags.includes(tag))) return false;
            if (!query) return true;
            return assetSearchText(asset).includes(query);
        });
    }, [validAssets, keyword, kindFilter, categoryFilter, tagFilters]);

    const visibleAssets = useMemo(() => {
        const start = (page - 1) * pageSize;
        return filteredAssets.slice(start, start + pageSize);
    }, [filteredAssets, page, pageSize]);

    useEffect(() => {
        const maxPage = Math.max(1, Math.ceil(filteredAssets.length / pageSize));
        setPage((value) => Math.min(value, maxPage));
    }, [filteredAssets.length, pageSize]);

    const openCreate = () => {
        setEditingAsset(null);
        setIsAssetOpen(true);
    };

    const openEdit = (asset: Asset) => {
        setEditingAsset(asset);
        setIsAssetOpen(true);
    };

    const copyAssetText = async (asset: Asset) => {
        if (asset.kind !== "text") return;
        copyText(asset.data.content, "文本已复制");
    };

    const downloadAsset = (asset: Asset) => {
        if (asset.kind !== "image" && asset.kind !== "video" && asset.kind !== "audio") return;
        const url = asset.kind === "image" ? asset.data.dataUrl : asset.data.url;
        saveAs(url, `${asset.title || "asset"}.${asset.data.mimeType.split("/")[1] || "png"}`);
    };

    const exportAllAssets = async () => {
        if (!validAssets.length) {
            message.warning("暂无素材可导出");
            return;
        }
        await exportAssets(validAssets);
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
                addAsset(payload as Parameters<typeof addAsset>[0]);
            });
            message.success(`已导入 ${importedAssets.length} 个素材`);
        } catch {
            message.error("导入失败，请选择有效的素材压缩包");
        } finally {
            if (assetInputRef.current) assetInputRef.current.value = "";
        }
    };

    const confirmDelete = () => {
        if (!deletingAsset) return;
        removeAsset(deletingAsset.id);
        message.success("素材已删除");
        setDeletingAsset(null);
    };

    const categoryOptions = useMemo(() => [{ label: "全部", value: "" }, ...categories.map((category) => ({ label: category, value: category }))], [categories]);
    const tagOptions = useMemo(() => [{ label: "全部", value: "" }, ...tags.map((tag) => ({ label: tag, value: tag }))], [tags]);

    const kindCounts = useMemo(() => buildFilterCounts(validAssets, keyword, kindFilter, categoryFilter, tagFilters, "kind", kindOptions), [validAssets, keyword, kindFilter, categoryFilter, tagFilters]);
    const categoryCounts = useMemo(() => buildFilterCounts(validAssets, keyword, kindFilter, categoryFilter, tagFilters, "category", categoryOptions), [validAssets, keyword, kindFilter, categoryFilter, tagFilters, categoryOptions]);
    const tagCounts = useMemo(() => buildFilterCounts(validAssets, keyword, kindFilter, categoryFilter, tagFilters, "tag", tagOptions), [validAssets, keyword, kindFilter, categoryFilter, tagFilters, tagOptions]);

    if (!accountAssetsReady) {
        return (
            <div className="flex h-full items-center justify-center bg-background">
                <Spin size="large" />
            </div>
        );
    }

    return (
        <div className="flex h-full flex-col overflow-hidden bg-background text-stone-900 dark:text-stone-100">
            <main className="assets-library-page hover-scrollbar min-h-0 flex-1 overflow-y-auto bg-[radial-gradient(#e5e7eb_1px,transparent_1px)] px-4 py-5 sm:px-6 [background-size:16px_16px] dark:bg-[radial-gradient(rgba(245,245,244,.14)_1px,transparent_1px)]">
                <div className="mx-auto flex w-full max-w-7xl flex-col gap-5">
                    <h1 className="assets-page-title">我的素材</h1>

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
                        </div>
                        <div className="collection-toolbar-actions">
                        <Input.Search
                            className="collection-toolbar-search"
                            size="large"
                            allowClear
                            prefix={<Search className="size-4 text-stone-400" />}
                            value={keyword}
                            placeholder="搜索标题、内容、分类、标签或来源"
                            onChange={(event) => {
                                setPage(1);
                                setKeyword(event.target.value);
                            }}
                            onSearch={(value) => {
                                setPage(1);
                                setKeyword(value);
                            }}
                        />
                        <Button size="large" icon={<Upload className="size-4" />} onClick={() => assetInputRef.current?.click()}>
                            导入素材
                        </Button>
                        <Button size="large" icon={<Download className="size-4" />} onClick={() => void exportAllAssets()}>
                            导出素材
                        </Button>
                        <Button type="primary" size="large" icon={<Plus className="size-4" />} onClick={openCreate}>
                            新增素材
                        </Button>
                        </div>
                    </section>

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
                                <AssetFilterGroup
                                    title="标签"
                                    options={tagOptions}
                                    counts={tagCounts}
                                    multi
                                    selectedValues={tagFilters}
                                    onToggleMulti={(value) => {
                                        setPage(1);
                                        if (!value) {
                                            setTagFilters([]);
                                            return;
                                        }
                                        setTagFilters((items) => (items.includes(value) ? items.filter((item) => item !== value) : [...items, value]));
                                    }}
                                />
                            </div>
                        </aside>

                        <div className="assets-library-main flex flex-col gap-5">
                            <div className="assets-library-grid">
                                {visibleAssets.map((asset) => (
                                    <AssetCard key={asset.id} asset={asset} onOpen={() => setPreviewAsset(asset)} onEdit={() => openEdit(asset)} onCopy={copyAssetText} onDownload={downloadAsset} onDelete={() => setDeletingAsset(asset)} />
                                ))}
                            </div>

                            {!visibleAssets.length ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有找到素材" className="py-20" /> : null}

                            <div className="flex justify-center">
                                <Pagination
                                    current={page}
                                    pageSize={pageSize}
                                    total={filteredAssets.length}
                                    showSizeChanger
                                    pageSizeOptions={[12, 24, 48, 96]}
                                    onChange={(nextPage, nextPageSize) => {
                                        setPage(nextPage);
                                        setPageSize(nextPageSize);
                                    }}
                                />
                            </div>
                        </div>
                    </div>
                </div>
            </main>

            <AssetFormModal open={isAssetOpen} asset={editingAsset} onClose={() => setIsAssetOpen(false)} />

            <AssetDrawer asset={previewAsset} onClose={() => setPreviewAsset(null)} onCopy={copyAssetText} onDownload={downloadAsset} />

            <input ref={assetInputRef} type="file" accept="application/zip,.zip" className="hidden" onChange={(event) => void importAssetZip(event.target.files?.[0])} />

            <Modal title="删除素材" open={Boolean(deletingAsset)} onCancel={() => setDeletingAsset(null)} onOk={confirmDelete} okText="删除" okButtonProps={{ danger: true }} cancelText="取消">
                确定删除「{deletingAsset?.title}」吗？删除后会从我的素材中移除。
            </Modal>
        </div>
    );
}

function AssetCard({ asset, onOpen, onEdit, onCopy, onDownload, onDelete }: { asset: Asset; onOpen: () => void; onEdit: () => void; onCopy: (asset: Asset) => void; onDownload: (asset: Asset) => void; onDelete: () => void }) {
    const cover = asset.coverUrl || (asset.kind === "image" ? asset.data.dataUrl : "");
    const summary = assetSummary(asset);
    return (
        <article className="asset-library-card">
            <button type="button" className="asset-library-card-media block w-full text-left" onClick={onOpen}>
                {cover ? (
                    <img src={cover} alt={asset.title} className="h-full w-full object-cover" />
                ) : asset.kind === "video" ? (
                    <video src={asset.data.url + "#t=0.1"} muted playsInline preload="metadata" className="h-full w-full object-cover" />
                ) : (
                    <div className="flex h-full items-center justify-center p-5 text-center text-sm leading-6 text-stone-600 dark:text-stone-300">{asset.kind === "text" ? asset.data.content : "暂无封面"}</div>
                )}
            </button>
            <button type="button" className="block w-full text-left" onClick={onOpen}>
                <div className="p-4">
                    <div className="flex items-start justify-between gap-3">
                        <div className="min-w-0">
                            <h2 className="line-clamp-1 text-sm font-semibold text-stone-950 dark:text-stone-100">{asset.title}</h2>
                            <Typography.Text type="secondary" className="mt-1 block text-xs">
                                {asset.source || "未标注来源"}
                            </Typography.Text>
                        </div>
                        <Tag className="m-0 shrink-0 text-[11px]">{assetKindLabel(asset.kind)}</Tag>
                    </div>
                    <Typography.Paragraph type="secondary" ellipsis={{ rows: 3 }} className="!mb-0 !mt-2 !text-xs !leading-5">
                        {summary}
                    </Typography.Paragraph>
                    <div className="mt-3 flex flex-wrap gap-1.5">
                        {(asset.tags || []).slice(0, 3).map((tag) => (
                            <Tag key={tag} className="m-0 text-[11px]">
                                {tag}
                            </Tag>
                        ))}
                        {!asset.tags?.length ? <Tag className="m-0 text-[11px]">无标签</Tag> : null}
                    </div>
                </div>
            </button>
            <div className="flex items-center gap-2 px-4 pb-4">
                <Button size="small" onClick={onOpen}>
                    查看
                </Button>
                <Button size="small" icon={<PencilLine className="size-3.5" />} onClick={onEdit}>
                    编辑
                </Button>
                {asset.kind === "text" ? (
                    <Button size="small" icon={<Copy className="size-3.5" />} onClick={() => void onCopy(asset)}>
                        复制
                    </Button>
                ) : null}
                {asset.kind === "image" || asset.kind === "video" || asset.kind === "audio" ? (
                    <Button size="small" icon={<Download className="size-3.5" />} onClick={() => onDownload(asset)}>
                        下载
                    </Button>
                ) : null}
                <Button size="small" danger icon={<Trash2 className="size-3.5" />} onClick={onDelete}>
                    删除
                </Button>
            </div>
        </article>
    );
}

function AssetDrawer({ asset, onClose, onCopy, onDownload }: { asset: Asset | null; onClose: () => void; onCopy: (asset: Asset) => void; onDownload: (asset: Asset) => void }) {
    const cover = asset ? asset.coverUrl || (asset.kind === "image" ? asset.data.dataUrl : "") : "";
    return (
        <Drawer title="素材详情" open={Boolean(asset)} size="large" onClose={onClose}>
            {asset ? (
                <div className="space-y-5">
                    {cover ? (
                        <Image src={cover} alt={asset.title} className="rounded-lg" />
                    ) : (
                        <div className="rounded-lg border border-stone-200 bg-stone-50 p-5 text-sm leading-6 text-stone-600 dark:border-stone-800 dark:bg-stone-900 dark:text-stone-300">{asset.kind === "text" ? asset.data.content : "暂无封面"}</div>
                    )}
                    <div>
                        <Typography.Title level={4} className="!mb-2">
                            {asset.title}
                        </Typography.Title>
                        <Space size={[4, 4]} wrap>
                            <Tag>{assetKindLabel(asset.kind)}</Tag>
                            {(asset.tags || []).map((tag) => (
                                <Tag key={tag}>{tag}</Tag>
                            ))}
                        </Space>
                    </div>
                    <div className="rounded-lg border border-stone-200 p-4 dark:border-stone-800">
                        <Typography.Text type="secondary" className="block text-xs">
                            内容
                        </Typography.Text>
                        {asset.kind === "text" ? (
                            <Typography.Paragraph className="mt-2 whitespace-pre-wrap">{asset.data.content}</Typography.Paragraph>
                        ) : asset.kind === "video" ? (
                            <video src={asset.data.url} controls className="mt-2 aspect-video w-full rounded-lg bg-black" />
                        ) : asset.kind === "audio" ? (
                            <audio src={asset.data.url} controls className="mt-2 w-full" />
                        ) : (
                            <Typography.Text className="mt-2 block">
                                {asset.data.width}x{asset.data.height} · {formatBytes(asset.data.bytes)} · {asset.data.mimeType}
                            </Typography.Text>
                        )}
                    </div>
                    {asset.category ? (
                        <div>
                            <Typography.Text type="secondary">分类</Typography.Text>
                            <Typography.Paragraph className="mt-1">{asset.category}</Typography.Paragraph>
                        </div>
                    ) : null}
                    <Space>
                        {asset.kind === "text" ? (
                            <Button type="primary" icon={<Copy className="size-4" />} onClick={() => onCopy(asset)}>
                                复制文本
                            </Button>
                        ) : null}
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

function assetSummary(asset: Asset) {
    if (asset.kind === "text") return asset.data.content;
    if (asset.kind === "audio") return `${formatBytes(asset.data.bytes || 0)} · ${asset.data.mimeType}`;
    return `${asset.data.width}x${asset.data.height} · ${formatBytes(asset.data.bytes)} · ${asset.data.mimeType}`;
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

function buildFilterCounts(
    assets: Asset[],
    keyword: string,
    kindFilter: AssetKind | "all",
    categoryFilter: string,
    tagFilters: string[],
    dimension: "kind" | "category" | "tag",
    options: Array<{ label: string; value: string }>,
) {
    const query = keyword.trim().toLowerCase();
    const matches = (asset: Asset, override: { kind?: AssetKind | "all"; category?: string; tag?: string }) => {
        const kind = override.kind ?? kindFilter;
        const category = override.category ?? categoryFilter;
        if (kind !== "all" && asset.kind !== kind) return false;
        if (category && asset.category !== category) return false;
        if (dimension !== "tag" && tagFilters.length && !tagFilters.some((tag) => asset.tags.includes(tag))) return false;
        if (dimension === "tag" && override.tag && !asset.tags.includes(override.tag)) return false;
        if (query && !assetSearchText(asset).includes(query)) return false;
        return true;
    };
    const counts = new Map<string, number>();
    options.forEach((option) => {
        if (dimension === "kind") {
            counts.set(option.value, assets.filter((asset) => matches(asset, { kind: option.value as AssetKind | "all" })).length);
        } else if (dimension === "category") {
            counts.set(option.value, assets.filter((asset) => matches(asset, { category: option.value })).length);
        } else {
            counts.set(option.value, option.value === "" ? assets.filter((asset) => matches(asset, {})).length : assets.filter((asset) => matches(asset, { tag: option.value })).length);
        }
    });
    return counts;
}
