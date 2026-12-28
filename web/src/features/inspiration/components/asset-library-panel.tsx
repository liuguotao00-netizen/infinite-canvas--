import { Copy, Heart, RotateCcw, Search } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { App, Button, Drawer, Empty, Image, Input, Spin, Tag, Tooltip, Typography } from "antd";

import { requestBlob } from "@/shared/api/client";
import { useCopyText } from "@/shared/hooks/use-copy-text";
import { getProxyUrl } from "@/shared/media/image-storage";
import { cn } from "@/shared/lib/utils";
import { useAssetStore } from "@/features/asset-state";
import { fetchAssetLibrary, type AssetLibraryItem } from "@/features/assets";

const PAGE_SIZE = 24;

export function AssetLibraryPanel({
    keyword: externalKeyword,
    embedded = false,
    filtersOpen = true,
    onFilterCountChange,
}: {
    keyword?: string;
    embedded?: boolean;
    filtersOpen?: boolean;
    onFilterCountChange?: (count: number) => void;
}) {
    const { message } = App.useApp();
    const copyText = useCopyText();
    const [localKeyword, setLocalKeyword] = useState("");
    const [selectedType, setSelectedType] = useState("");
    const [selectedCategory, setSelectedCategory] = useState("");
    const [selectedTags, setSelectedTags] = useState<string[]>([]);
    const [selectedAsset, setSelectedAsset] = useState<AssetLibraryItem | null>(null);
    const loadMoreSentinelRef = useRef<HTMLDivElement>(null);
    const assets = useAssetStore((state) => state.assets);
    const addAsset = useAssetStore((state) => state.addAsset);
    const keyword = externalKeyword ?? localKeyword;

    const savedAssetIds = useMemo(() => {
        const set = new Set<string>();
        for (const asset of assets) {
            if (asset.status === "archived") continue;
            if (asset.metadata?.source === "asset-library" && typeof asset.metadata.assetId === "string") {
                set.add(asset.metadata.assetId);
            }
        }
        return set;
    }, [assets]);

    const activeFilterCount = Number(Boolean(selectedType)) + Number(Boolean(selectedCategory)) + selectedTags.length;

    useEffect(() => {
        onFilterCountChange?.(activeFilterCount);
    }, [activeFilterCount, onFilterCountChange]);

    const query = useInfiniteQuery({
        queryKey: ["asset-library", keyword, selectedType, selectedCategory, selectedTags],
        initialPageParam: 1,
        queryFn: ({ pageParam }) =>
            fetchAssetLibrary({
                keyword,
                type: selectedType,
                category: selectedCategory,
                tag: selectedTags,
                page: pageParam,
                pageSize: PAGE_SIZE,
            }),
        getNextPageParam: (lastPage, allPages) => {
            const loaded = allPages.reduce((sum, page) => sum + page.items.length, 0);
            return loaded < lastPage.total ? allPages.length + 1 : undefined;
        },
        retry: false,
    });

    useEffect(() => {
        if (query.isError) {
            message.error(query.error instanceof Error ? query.error.message : "获取素材库失败");
        }
    }, [message, query.error, query.isError]);

    useEffect(() => {
        if (!query.hasNextPage || query.isFetchingNextPage) return;
        const sentinel = loadMoreSentinelRef.current;
        if (!sentinel || typeof IntersectionObserver === "undefined") return;
        const observer = new IntersectionObserver(
            (entries) => {
                if (entries.some((entry) => entry.isIntersecting)) {
                    void query.fetchNextPage();
                }
            },
            { rootMargin: "240px" },
        );
        observer.observe(sentinel);
        return () => observer.disconnect();
    }, [query.hasNextPage, query.isFetchingNextPage, query.fetchNextPage]);

    const firstPage = query.data?.pages[0];
    const items = useMemo(() => {
        const seen = new Set<string>();
        const merged: AssetLibraryItem[] = [];
        for (const page of query.data?.pages || []) {
            for (const item of page.items) {
                if (seen.has(item.id)) continue;
                seen.add(item.id);
                merged.push(item);
            }
        }
        return merged;
    }, [query.data?.pages]);

    const isReady = Boolean(query.data) || query.isError;
    const categories = firstPage?.categories || [];
    const availableTags = firstPage?.tags || [];
    const total = firstPage?.total || 0;

    const toggleTag = (tag: string) => {
        setSelectedTags((current) => (current.includes(tag) ? current.filter((item) => item !== tag) : [...current, tag]));
    };

    const resetFilters = () => {
        setSelectedType("");
        setSelectedCategory("");
        setSelectedTags([]);
    };

    const saveToMyAssets = async (asset: AssetLibraryItem) => {
        try {
            if (
                useAssetStore
                    .getState()
                    .assets.some((item) => item.metadata?.source === "asset-library" && item.metadata.assetId === asset.id)
            ) {
                return void message.info("该素材已在我的素材中");
            }
            if (asset.type === "image") {
                const blob = await requestBlob(getProxyUrl(asset.url));
                const bitmap = await createImageBitmap(blob);
                const { width, height } = bitmap;
                bitmap.close();
                if (
                    useAssetStore
                        .getState()
                        .assets.some(
                            (item) => item.metadata?.source === "asset-library" && item.metadata.assetId === asset.id,
                        )
                ) {
                    return void message.info("该素材已在我的素材中");
                }
                addAsset({
                    kind: "image",
                    title: asset.title,
                    coverUrl: asset.coverUrl,
                    tags: asset.tags,
                    category: asset.category,
                    source: "素材库",
                    data: { dataUrl: asset.url, width, height, bytes: blob.size, mimeType: blob.type || "image/*" },
                    metadata: { source: "asset-library", assetId: asset.id },
                });
            } else if (asset.type === "video") {
                addAsset({
                    kind: "video",
                    title: asset.title,
                    coverUrl: asset.coverUrl,
                    tags: asset.tags,
                    category: asset.category,
                    source: "素材库",
                    data: { url: asset.url, width: 0, height: 0, bytes: 0, mimeType: "video/mp4" },
                    metadata: { source: "asset-library", assetId: asset.id },
                });
            } else if (asset.type === "audio") {
                addAsset({
                    kind: "audio",
                    title: asset.title,
                    coverUrl: asset.coverUrl,
                    tags: asset.tags,
                    category: asset.category,
                    source: "素材库",
                    data: { url: asset.url, mimeType: "audio/mpeg" },
                    metadata: { source: "asset-library", assetId: asset.id },
                });
            } else {
                addAsset({
                    kind: "text",
                    title: asset.title,
                    coverUrl: asset.coverUrl,
                    tags: asset.tags,
                    category: asset.category,
                    source: "素材库",
                    data: { content: asset.content },
                    metadata: { source: "asset-library", assetId: asset.id },
                });
            }
            message.success("已加入我的素材");
        } catch {
            message.error("加入失败");
        }
    };

    if (!isReady) {
        return (
            <div className="grid gap-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4" aria-hidden>
                {Array.from({ length: 12 }).map((_, index) => (
                    <div
                        key={index}
                        className="aspect-[4/3] animate-pulse rounded-xl border border-zinc-200/60 bg-zinc-100 dark:border-zinc-800/70 dark:bg-zinc-900"
                    />
                ))}
            </div>
        );
    }

    const filterPillClass = (active: boolean) =>
        cn(
            "h-7 cursor-pointer rounded-md border-0 px-2.5 text-xs transition-colors",
            active
                ? "!bg-zinc-100 font-medium !text-zinc-900 dark:!bg-zinc-800 dark:!text-zinc-100"
                : "!bg-transparent !text-zinc-500 hover:!bg-zinc-100/70 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!bg-zinc-800/60 dark:hover:!text-zinc-100",
        );

    const filterBlock = filtersOpen ? (
        <div className="flex flex-col gap-2.5 border-b border-zinc-200/70 pb-4 dark:border-zinc-800/70">
            <div className="flex items-start justify-between gap-4">
                <div className="grid flex-1 gap-2 sm:grid-cols-[44px_minmax(0,1fr)] sm:items-center">
                    <span className="text-xs text-zinc-400 dark:text-zinc-500">类型</span>
                    <div className="flex flex-wrap gap-1">
                        {[
                            { label: "全部", value: "" },
                            { label: "文本", value: "text" },
                            { label: "图片", value: "image" },
                            { label: "视频", value: "video" },
                            { label: "音频", value: "audio" },
                        ].map((item) => (
                            <button
                                key={item.value || "all"}
                                type="button"
                                aria-pressed={selectedType === item.value}
                                className={filterPillClass(selectedType === item.value)}
                                onClick={() => setSelectedType(item.value)}
                            >
                                {item.label}
                            </button>
                        ))}
                    </div>
                </div>
                {activeFilterCount > 0 ? (
                    <button
                        type="button"
                        className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 border-0 !bg-transparent px-1 text-xs !text-zinc-400 transition-colors hover:!text-zinc-900 dark:!text-zinc-500 dark:hover:!text-zinc-100"
                        onClick={resetFilters}
                    >
                        <RotateCcw className="size-3" />
                        <span>重置</span>
                    </button>
                ) : null}
            </div>
            {categories.length ? (
                <div className="grid gap-2 sm:grid-cols-[44px_minmax(0,1fr)] sm:items-start">
                    <span className="pt-1.5 text-xs text-zinc-400 dark:text-zinc-500">分类</span>
                    <div className="flex max-h-[96px] flex-wrap gap-1 overflow-y-auto pr-1">
                        {["", ...categories].map((item) => (
                            <button
                                key={item || "all"}
                                type="button"
                                aria-pressed={selectedCategory === item}
                                className={filterPillClass(selectedCategory === item)}
                                onClick={() => setSelectedCategory(item)}
                            >
                                {item || "全部"}
                            </button>
                        ))}
                    </div>
                </div>
            ) : null}
            {availableTags.length ? (
                <div className="grid gap-2 sm:grid-cols-[44px_minmax(0,1fr)] sm:items-start">
                    <span className="pt-1.5 text-xs text-zinc-400 dark:text-zinc-500">标签</span>
                    <div className="flex max-h-[96px] flex-wrap gap-1 overflow-y-auto pr-1">
                        <button
                            type="button"
                            aria-pressed={selectedTags.length === 0}
                            className={filterPillClass(selectedTags.length === 0)}
                            onClick={() => setSelectedTags([])}
                        >
                            全部
                        </button>
                        {availableTags.map((tag) => (
                            <button
                                key={tag}
                                type="button"
                                aria-pressed={selectedTags.includes(tag)}
                                className={filterPillClass(selectedTags.includes(tag))}
                                onClick={() => toggleTag(tag)}
                            >
                                {tag}
                            </button>
                        ))}
                    </div>
                </div>
            ) : null}
        </div>
    ) : null;

    const gridBlock = (
        <div className="flex flex-col gap-5">
            {items.length ? (
                <div className="grid gap-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4">
                    {items.map((asset) => (
                        <LibraryCard
                            key={asset.id}
                            asset={asset}
                            favorite={savedAssetIds.has(asset.id)}
                            onOpen={() => setSelectedAsset(asset)}
                            onAdd={() => void saveToMyAssets(asset)}
                        />
                    ))}
                </div>
            ) : null}

            {!items.length ? (
                <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有找到素材" className="py-20" />
            ) : null}

            {query.hasNextPage ? (
                <div
                    ref={loadMoreSentinelRef}
                    className="flex items-center justify-center py-4 text-xs text-zinc-400 dark:text-zinc-500"
                >
                    {query.isFetchingNextPage ? (
                        <span className="inline-flex items-center gap-2">
                            <Spin size="small" />
                            <span>加载更多...</span>
                        </span>
                    ) : null}
                </div>
            ) : items.length > 0 && total > PAGE_SIZE ? (
                <div className="py-3 text-center text-xs text-zinc-400 dark:text-zinc-500">
                    已加载全部 {total} 项
                </div>
            ) : null}
        </div>
    );

    const drawer = (
        <Drawer title="素材详情" open={Boolean(selectedAsset)} size="large" onClose={() => setSelectedAsset(null)}>
            {selectedAsset ? (
                <div className="space-y-5">
                    {selectedAsset.coverUrl ? (
                        <Image src={selectedAsset.coverUrl} alt={selectedAsset.title} className="rounded-xl" />
                    ) : (
                        <div className="rounded-xl border border-zinc-200/80 bg-zinc-50 p-5 text-sm leading-6 text-zinc-600 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-300">
                            {selectedAsset.content || "暂无封面"}
                        </div>
                    )}
                    <div>
                        <Typography.Title level={4} className="!mb-2">
                            {selectedAsset.title}
                        </Typography.Title>
                        <div className="flex flex-wrap gap-1.5">
                            <Tag className="m-0">{assetTypeLabel(selectedAsset.type)}</Tag>
                            {selectedAsset.tags.map((tag) => (
                                <Tag key={tag} className="m-0">
                                    {tag}
                                </Tag>
                            ))}
                        </div>
                    </div>
                    <div className="rounded-xl border border-zinc-200/80 p-4 dark:border-zinc-800">
                        <Typography.Text type="secondary" className="block text-xs">
                            内容
                        </Typography.Text>
                        {selectedAsset.type === "text" ? (
                            <Typography.Paragraph className="mt-2 whitespace-pre-wrap">
                                {selectedAsset.content}
                            </Typography.Paragraph>
                        ) : (
                            <Typography.Text className="mt-2 block break-all">{selectedAsset.url}</Typography.Text>
                        )}
                    </div>
                    {selectedAsset.description ? (
                        <Typography.Paragraph type="secondary">{selectedAsset.description}</Typography.Paragraph>
                    ) : null}
                    <div className="flex flex-wrap gap-2">
                        {selectedAsset.type === "text" ? (
                            <Button
                                type="primary"
                                icon={<Copy className="size-4" />}
                                onClick={() => copyText(selectedAsset.content)}
                            >
                                复制文本
                            </Button>
                        ) : (
                            <Button
                                type="primary"
                                icon={<Copy className="size-4" />}
                                onClick={() => copyText(selectedAsset.url)}
                            >
                                复制链接
                            </Button>
                        )}
                        <Button icon={<Heart className="size-4" />} onClick={() => void saveToMyAssets(selectedAsset)}>
                            加入我的素材
                        </Button>
                    </div>
                </div>
            ) : null}
        </Drawer>
    );

    if (embedded) {
        return (
            <div className="space-y-4">
                {filterBlock}
                {gridBlock}
                {drawer}
            </div>
        );
    }

    return (
        <div className="flex h-full flex-col overflow-hidden bg-background text-zinc-800 dark:text-zinc-100">
            <main className="hover-scrollbar min-h-0 flex-1 overflow-y-auto bg-background px-6 py-6">
                <div className="mx-auto flex w-full max-w-7xl flex-col gap-5">
                    <div className="w-full sm:w-72">
                        <Input
                            allowClear
                            prefix={<Search className="size-3.5 text-zinc-400" />}
                            value={localKeyword}
                            placeholder="搜索标题、内容、分类或标签..."
                            onChange={(event) => setLocalKeyword(event.target.value)}
                        />
                    </div>
                    {filterBlock}
                    {gridBlock}
                </div>
            </main>
            {drawer}
        </div>
    );
}

/** 公共素材库卡片：全铺封面（懒加载 + 防外链破图）+ 悬停底部黑色渐变信息浮层 + 右上角爱心收藏高亮。 */
function LibraryCard({
    asset,
    favorite = false,
    onOpen,
    onAdd,
}: {
    asset: AssetLibraryItem;
    favorite?: boolean;
    onOpen: () => void;
    onAdd: () => void;
}) {
    const [imgFailed, setImgFailed] = useState(false);
    useEffect(() => {
        setImgFailed(false);
    }, [asset.coverUrl]);

    const showCover = Boolean(asset.coverUrl && !imgFailed);
    return (
        <article className="group/card relative flex flex-col overflow-hidden rounded-xl border border-zinc-200/80 bg-white transition-all hover:border-zinc-300 hover:shadow-sm dark:border-zinc-800 dark:bg-zinc-950 dark:hover:border-zinc-700">
            <Tooltip title={favorite ? "已加入我的素材" : "加入我的素材"}>
                <button
                    type="button"
                    aria-label={favorite ? `已加入我的素材：${asset.title}` : `加入我的素材：${asset.title}`}
                    aria-pressed={favorite}
                    className={cn(
                        "absolute right-2 top-2 z-20 grid size-7 cursor-pointer place-items-center rounded-lg border shadow-sm backdrop-blur transition-opacity",
                        favorite
                            ? "border-rose-200/80 !bg-white/95 !text-rose-500 opacity-100 dark:border-rose-900/60 dark:!bg-zinc-900/95 dark:!text-rose-400"
                            : "border-black/5 !bg-white/90 !text-zinc-700 opacity-0 hover:!bg-white group-hover/card:opacity-100 focus-visible:opacity-100 dark:border-white/10 dark:!bg-zinc-900/90 dark:!text-zinc-200 dark:hover:!bg-zinc-800",
                    )}
                    onClick={(event) => {
                        event.stopPropagation();
                        onAdd();
                    }}
                >
                    <Heart className="size-3.5" fill={favorite ? "currentColor" : "none"} />
                </button>
            </Tooltip>

            <div
                role="button"
                tabIndex={0}
                className="relative aspect-[4/3] w-full shrink-0 cursor-pointer overflow-hidden bg-zinc-100 text-left dark:bg-zinc-900"
                onClick={onOpen}
                onKeyDown={(event) => {
                    if (event.key === "Enter" || event.key === " ") {
                        event.preventDefault();
                        onOpen();
                    }
                }}
            >
                <div className="absolute inset-0 h-full w-full">
                    {showCover ? (
                        <img
                            src={asset.coverUrl}
                            alt={asset.title}
                            loading="lazy"
                            decoding="async"
                            referrerPolicy="no-referrer"
                            className="h-full w-full object-cover"
                            onError={() => setImgFailed(true)}
                        />
                    ) : (
                        <div className="flex h-full items-center justify-center p-4 text-center text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                            <span className="line-clamp-5">{asset.content || "暂无封面"}</span>
                        </div>
                    )}
                </div>

                {asset.type !== "image" ? (
                    <span className="pointer-events-none absolute left-2 top-2 z-10 inline-flex items-center rounded-md bg-black/55 px-1.5 py-0.5 text-[10px] font-medium leading-none text-white backdrop-blur-sm">
                        {assetTypeLabel(asset.type)}
                    </span>
                ) : null}

                <div className="pointer-events-none absolute inset-x-0 bottom-0 z-10 flex flex-col gap-0.5 bg-gradient-to-t from-black/75 via-black/35 to-transparent px-3 pb-2.5 pt-8 opacity-0 transition-opacity duration-200 group-hover/card:opacity-100 group-focus-within/card:opacity-100">
                    <div className="truncate text-[13px] font-medium text-white">{asset.title}</div>
                    <div className="truncate text-[11px] text-white/75">
                        {asset.tags.length ? asset.tags.slice(0, 3).join(" · ") : asset.category || assetTypeLabel(asset.type)}
                    </div>
                </div>
            </div>
        </article>
    );
}

function assetTypeLabel(type: AssetLibraryItem["type"]) {
    if (type === "image") return "图片";
    if (type === "video") return "视频";
    if (type === "audio") return "音频";
    return "文本";
}
