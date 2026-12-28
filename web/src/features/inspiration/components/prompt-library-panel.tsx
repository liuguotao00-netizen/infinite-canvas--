import { Heart, RotateCcw } from "lucide-react";
import { type Dispatch, type SetStateAction, type UIEvent, useEffect, useMemo, useState } from "react";
import { App, Empty, Tooltip } from "antd";

import { PromptCard, PromptDetailDialog, usePromptList } from "@/features/prompts";
import { useCopyText } from "@/shared/hooks/use-copy-text";
import { cn } from "@/shared/lib/utils";
import { useAssetStore } from "@/features/asset-state";
import { ALL_PROMPTS_OPTION, type Prompt } from "@/shared/api/prompts";

type PromptModeFilter = "all" | "image" | "video";

function isVideoPrompt(item: Prompt): boolean {
    if (item.id.startsWith("seedance-")) return true;
    if (item.category.includes("视频")) return true;
    return item.tags.some((tag) => tag.toLowerCase() === "seedance" || tag.includes("视频"));
}

export function PromptLibraryPanel({
    keyword,
    filtersOpen = false,
    onFilterCountChange,
    registerScrollHandler,
}: {
    keyword: string;
    filtersOpen?: boolean;
    onFilterCountChange?: (count: number) => void;
    registerScrollHandler?: Dispatch<SetStateAction<((event: UIEvent<HTMLDivElement>) => void) | null>>;
}) {
    const { message } = App.useApp();
    const [selectedMode, setSelectedMode] = useState<PromptModeFilter>("all");
    const [selectedTags, setSelectedTags] = useState<string[]>([]);
    const [selectedCategory, setSelectedCategory] = useState(ALL_PROMPTS_OPTION);
    const [selectedPrompt, setSelectedPrompt] = useState<Prompt | null>(null);
    const assets = useAssetStore((state) => state.assets);
    const addAsset = useAssetStore((state) => state.addAsset);
    const copyText = useCopyText();
    const { query, items: rawPromptItems, tags: promptTags, categories: promptCategoryOptions } = usePromptList({
        keyword,
        tags: selectedTags,
        category: selectedCategory,
    });

    const savedPromptIds = useMemo(() => {
        const set = new Set<string>();
        for (const asset of assets) {
            if (asset.status === "archived") continue;
            if (asset.metadata?.source === "prompt-library" && typeof asset.metadata.promptId === "string") {
                set.add(asset.metadata.promptId);
            }
        }
        return set;
    }, [assets]);

    const promptItems = useMemo(() => {
        if (selectedMode === "all") return rawPromptItems;
        return rawPromptItems.filter((item) => (selectedMode === "video" ? isVideoPrompt(item) : !isVideoPrompt(item)));
    }, [rawPromptItems, selectedMode]);

    const activeFilterCount =
        Number(selectedMode !== "all") + Number(selectedCategory !== ALL_PROMPTS_OPTION) + selectedTags.length;

    useEffect(() => {
        onFilterCountChange?.(activeFilterCount);
    }, [activeFilterCount, onFilterCountChange]);

    useEffect(() => {
        if (query.isError) {
            message.error(query.error instanceof Error ? query.error.message : "获取提示词失败");
        }
    }, [message, query.error, query.isError]);

    useEffect(() => {
        if (!registerScrollHandler) return;
        registerScrollHandler(() => (event: UIEvent<HTMLDivElement>) => {
            const target = event.currentTarget;
            if (
                query.hasNextPage &&
                !query.isFetchingNextPage &&
                target.scrollTop + target.clientHeight >= target.scrollHeight - 200
            ) {
                void query.fetchNextPage();
            }
        });
        return () => registerScrollHandler(null);
    }, [query.fetchNextPage, query.hasNextPage, query.isFetchingNextPage, registerScrollHandler]);

    const toggleTag = (tag: string) => {
        if (tag === ALL_PROMPTS_OPTION) return setSelectedTags([]);
        setSelectedTags((items) => (items.includes(tag) ? items.filter((item) => item !== tag) : [...items, tag]));
    };

    const resetFilters = () => {
        setSelectedMode("all");
        setSelectedCategory(ALL_PROMPTS_OPTION);
        setSelectedTags([]);
    };

    const savePromptAsset = (item: Prompt) => {
        if (savedPromptIds.has(item.id)) {
            message.info("该提示词已在我的素材中");
            return;
        }
        addAsset({
            kind: "text",
            title: item.title,
            coverUrl: item.coverUrl,
            tags: item.tags,
            source: item.category,
            data: { content: item.prompt },
            metadata: { source: "prompt-library", promptId: item.id, githubUrl: item.githubUrl },
        });
        message.success("已加入我的素材");
    };

    return (
        <>
            {filtersOpen ? (
                <div className="flex flex-col gap-2.5 border-b border-zinc-200/70 pb-4 dark:border-zinc-800/70">
                    <div className="flex items-start justify-between gap-4">
                        <div className="grid flex-1 gap-2 sm:grid-cols-[44px_minmax(0,1fr)] sm:items-center">
                            <span className="text-xs text-zinc-400 dark:text-zinc-500">模式</span>
                            <div className="flex flex-wrap gap-1">
                                {(
                                    [
                                        { label: "全部", value: "all" },
                                        { label: "图片", value: "image" },
                                        { label: "视频", value: "video" },
                                    ] as const
                                ).map((mode) => {
                                    const active = selectedMode === mode.value;
                                    return (
                                        <button
                                            key={mode.value}
                                            type="button"
                                            aria-pressed={active}
                                            className={cn(
                                                "h-7 cursor-pointer rounded-md border-0 px-2.5 text-xs transition-colors",
                                                active
                                                    ? "!bg-zinc-100 font-medium !text-zinc-900 dark:!bg-zinc-800 dark:!text-zinc-100"
                                                    : "!bg-transparent !text-zinc-500 hover:!bg-zinc-100/70 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!bg-zinc-800/60 dark:hover:!text-zinc-100",
                                            )}
                                            onClick={() => setSelectedMode(mode.value)}
                                        >
                                            {mode.label}
                                        </button>
                                    );
                                })}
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
                    <div className="grid gap-2 sm:grid-cols-[44px_minmax(0,1fr)] sm:items-center">
                        <span className="text-xs text-zinc-400 dark:text-zinc-500">分类</span>
                        <div className="flex flex-wrap gap-1">
                            {promptCategoryOptions.map((category) => {
                                const active = selectedCategory === category.value;
                                return (
                                    <button
                                        key={category.value}
                                        type="button"
                                        aria-pressed={active}
                                        style={category.depth ? { marginLeft: category.depth * 8 } : undefined}
                                        className={cn(
                                            "h-7 cursor-pointer rounded-md border-0 px-2.5 text-xs transition-colors",
                                            active
                                                ? "!bg-zinc-100 font-medium !text-zinc-900 dark:!bg-zinc-800 dark:!text-zinc-100"
                                                : "!bg-transparent !text-zinc-500 hover:!bg-zinc-100/70 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!bg-zinc-800/60 dark:hover:!text-zinc-100",
                                        )}
                                        onClick={() => setSelectedCategory(category.value)}
                                    >
                                        {category.label}
                                    </button>
                                );
                            })}
                        </div>
                    </div>
                    <div className="grid gap-2 sm:grid-cols-[44px_minmax(0,1fr)] sm:items-start">
                        <span className="pt-1.5 text-xs text-zinc-400 dark:text-zinc-500">标签</span>
                        <div className="flex max-h-[96px] flex-wrap gap-1 overflow-y-auto pr-1">
                            {promptTags.map((tag) => {
                                const active =
                                    tag === ALL_PROMPTS_OPTION ? selectedTags.length === 0 : selectedTags.includes(tag);
                                return (
                                    <button
                                        key={tag}
                                        type="button"
                                        aria-pressed={active}
                                        className={cn(
                                            "h-7 cursor-pointer rounded-md border-0 px-2.5 text-xs transition-colors",
                                            active
                                                ? "!bg-zinc-100 font-medium !text-zinc-900 dark:!bg-zinc-800 dark:!text-zinc-100"
                                                : "!bg-transparent !text-zinc-500 hover:!bg-zinc-100/70 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!bg-zinc-800/60 dark:hover:!text-zinc-100",
                                        )}
                                        onClick={() => toggleTag(tag)}
                                    >
                                        {tag}
                                    </button>
                                );
                            })}
                        </div>
                    </div>
                </div>
            ) : null}

            {query.isLoading ? (
                <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4" aria-hidden>
                    {Array.from({ length: 12 }).map((_, index) => (
                        <div
                            key={index}
                            className="aspect-[4/3] animate-pulse rounded-xl border border-zinc-200/60 bg-zinc-100 dark:border-zinc-800/70 dark:bg-zinc-900"
                        />
                    ))}
                </div>
            ) : (
                <>
                    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
                        {promptItems.map((item) => {
                            const favorite = savedPromptIds.has(item.id);
                            return (
                                <PromptCard
                                    key={item.id}
                                    item={item}
                                    favorite={favorite}
                                    onOpen={() => setSelectedPrompt(item)}
                                    onCopy={() => copyText(item.prompt, "提示词已复制")}
                                    extraAction={
                                        <Tooltip title={favorite ? "已加入我的素材" : "加入我的素材"}>
                                            <button
                                                type="button"
                                                aria-label={favorite ? `已加入我的素材：${item.title}` : `加入我的素材：${item.title}`}
                                                aria-pressed={favorite}
                                                className={cn(
                                                    "grid size-7 cursor-pointer place-items-center rounded-lg border shadow-sm backdrop-blur transition-colors",
                                                    favorite
                                                        ? "border-rose-200/80 !bg-white/95 !text-rose-500 dark:border-rose-900/60 dark:!bg-zinc-900/95 dark:!text-rose-400"
                                                        : "border-black/10 !bg-white/90 !text-zinc-700 hover:!bg-white dark:border-white/15 dark:!bg-zinc-900/90 dark:!text-zinc-200 dark:hover:!bg-zinc-800",
                                                )}
                                                onClick={() => savePromptAsset(item)}
                                            >
                                                <Heart className="size-3.5" fill={favorite ? "currentColor" : "none"} />
                                            </button>
                                        </Tooltip>
                                    }
                                />
                            );
                        })}
                    </div>
                    {promptItems.length === 0 ? (
                        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有找到匹配的提示词" className="py-16" />
                    ) : null}
                    {query.isFetchingNextPage ? (
                        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4" aria-hidden>
                            {Array.from({ length: 4 }).map((_, index) => (
                                <div
                                    key={index}
                                    className="aspect-[4/3] animate-pulse rounded-xl border border-zinc-200/60 bg-zinc-100 dark:border-zinc-800/70 dark:bg-zinc-900"
                                />
                            ))}
                        </div>
                    ) : !query.hasNextPage && promptItems.length > 12 ? (
                        <div className="py-3 text-center text-xs text-zinc-400 dark:text-zinc-500">已加载全部提示词</div>
                    ) : null}
                </>
            )}

            <PromptDetailDialog
                prompt={selectedPrompt}
                favorite={Boolean(selectedPrompt && savedPromptIds.has(selectedPrompt.id))}
                onClose={() => setSelectedPrompt(null)}
                onCopy={(prompt) => copyText(prompt, "提示词已复制")}
                onSaveAsset={savePromptAsset}
            />
        </>
    );
}
