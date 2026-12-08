"use client";

import { FolderPlus } from "lucide-react";
import { type Dispatch, type SetStateAction, type UIEvent, useEffect, useState } from "react";
import { App, Button, Empty, Spin, Tag } from "antd";

import { PromptCard } from "@/components/prompts/prompt-card";
import { PromptDetailDialog } from "@/components/prompts/prompt-detail-dialog";
import { usePromptList } from "@/components/prompts/use-prompt-list";
import { useCopyText } from "@/hooks/use-copy-text";
import { cn } from "@/lib/utils";
import { useAssetStore } from "@/stores/use-asset-store";
import { ALL_PROMPTS_OPTION, type Prompt } from "@/services/api/prompts";

export function PromptLibraryPanel({
    keyword,
    registerScrollHandler,
}: {
    keyword: string;
    registerScrollHandler?: Dispatch<SetStateAction<((event: UIEvent<HTMLDivElement>) => void) | null>>;
}) {
    const { message } = App.useApp();
    const [selectedTags, setSelectedTags] = useState<string[]>([]);
    const [selectedCategory, setSelectedCategory] = useState(ALL_PROMPTS_OPTION);
    const [selectedPrompt, setSelectedPrompt] = useState<Prompt | null>(null);
    const addAsset = useAssetStore((state) => state.addAsset);
    const copyText = useCopyText();
    const { query, items: promptItems, tags: promptTags, categories: promptCategoryOptions } = usePromptList({
        keyword,
        tags: selectedTags,
        category: selectedCategory,
    });

    useEffect(() => {
        if (query.isError) {
            message.error(query.error instanceof Error ? query.error.message : "获取提示词失败");
        }
    }, [message, query.error, query.isError]);

    useEffect(() => {
        if (!registerScrollHandler) return;
        registerScrollHandler(() => (event: UIEvent<HTMLDivElement>) => {
            const target = event.currentTarget;
            if (query.hasNextPage && !query.isFetchingNextPage && target.scrollTop + target.clientHeight >= target.scrollHeight - 160) {
                void query.fetchNextPage();
            }
        });
        return () => registerScrollHandler(null);
    }, [query.fetchNextPage, query.hasNextPage, query.isFetchingNextPage, registerScrollHandler]);

    const toggleTag = (tag: string) => {
        if (tag === ALL_PROMPTS_OPTION) return setSelectedTags([]);
        setSelectedTags((items) => (items.includes(tag) ? items.filter((item) => item !== tag) : [...items, tag]));
    };

    const savePromptAsset = (item: Prompt) => {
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
            {query.isLoading ? (
                <div className="flex h-60 items-center justify-center">
                    <Spin />
                </div>
            ) : null}
            {!query.isLoading ? (
                <>
                    <div className="grid gap-3 text-left">
                        <div className="grid gap-2 sm:grid-cols-[56px_minmax(0,1fr)] sm:items-start">
                            <div className="pt-2 text-xs font-medium text-stone-500 dark:text-stone-400">分类</div>
                            <div className="flex flex-wrap gap-2">
                                {promptCategoryOptions.map((category) => (
                                    <Tag.CheckableTag
                                        key={category.value}
                                        checked={selectedCategory === category.value}
                                        className={cn("prompt-filter-tag", selectedCategory === category.value && "is-active")}
                                        style={category.depth ? { marginLeft: category.depth * 8 } : undefined}
                                        onChange={() => setSelectedCategory(category.value)}
                                    >
                                        {category.label}
                                    </Tag.CheckableTag>
                                ))}
                            </div>
                        </div>
                        <div className="grid gap-2 sm:grid-cols-[56px_minmax(0,1fr)] sm:items-start">
                            <div className="pt-2 text-xs font-medium text-stone-500 dark:text-stone-400">标签</div>
                            <div className="thin-scrollbar flex max-h-[112px] flex-wrap gap-2 overflow-y-auto pr-1">
                                {promptTags.map((tag) => (
                                    <Tag.CheckableTag
                                        key={tag}
                                        checked={tag === ALL_PROMPTS_OPTION ? selectedTags.length === 0 : selectedTags.includes(tag)}
                                        className={cn("prompt-filter-tag", (tag === ALL_PROMPTS_OPTION ? selectedTags.length === 0 : selectedTags.includes(tag)) && "is-active")}
                                        onChange={() => toggleTag(tag)}
                                    >
                                        {tag}
                                    </Tag.CheckableTag>
                                ))}
                            </div>
                        </div>
                    </div>
                    <div className="grid gap-5 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
                        {promptItems.map((item) => (
                            <PromptCard
                                key={item.id}
                                item={item}
                                onOpen={() => setSelectedPrompt(item)}
                                onCopy={() => copyText(item.prompt, "提示词已复制")}
                                extraAction={
                                    <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={() => savePromptAsset(item)}>
                                        加入我的素材
                                    </Button>
                                }
                            />
                        ))}
                    </div>
                    {promptItems.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有找到匹配的提示词" className="py-16" /> : null}
                    <div className="text-center text-xs text-stone-500 dark:text-stone-400">
                        {query.isFetchingNextPage ? "加载中..." : query.hasNextPage ? "继续向下滚动加载更多" : promptItems.length > 0 ? "已经到底了" : null}
                    </div>
                </>
            ) : null}
            <PromptDetailDialog prompt={selectedPrompt} onClose={() => setSelectedPrompt(null)} onCopy={(prompt) => copyText(prompt, "提示词已复制")} onSaveAsset={savePromptAsset} />
        </>
    );
}