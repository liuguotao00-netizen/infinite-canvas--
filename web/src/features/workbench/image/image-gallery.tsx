import { ArrowLeft, ImagePlus, PenLine, Trash2 } from "lucide-react";
import { useEffect, useState, useSyncExternalStore } from "react";
import { App, Input, Modal } from "antd";

import { ensureImagePreview, getImagePreviewRevision, previewUrlFor, subscribeImagePreviews } from "@/shared/media/image-storage";
import { ResourceImage } from "@/shared/components/media/resource-media";
import { cn } from "@/shared/lib/utils";

import type { GeneratedImage, GenerationCategory, GenerationLog, GenerationResult, ResultViewMode } from "@/features/workbench/services/generation-history/image-workbench-types";
import { imageLogIdentityKeys, imageResultIdentityKeys } from "@/features/workbench/services/generation-history/image-history";
import type { AnnotationEditSource } from "./use-image-generation-actions";
import { FailedImageCard, HistoryLogCard, PendingImageCard, ResultImageCard } from "./image-gallery-cards";

/** 生图工作台右侧通透无界沉浸画廊：去掉外层大框与硬割线，采用无边框轻操作顶条与宽敞网格。 */
export function ResultsPanel({
    className = "",
    results,
    logs,
    categories,
    resultViewMode,
    activeCategoryId,
    pendingCount,
    now,
    selectedLogIds,
    activeLogId,
    onSelectedLogIdsChange,
    onCreateSession,
    onResultViewModeChange,
    onActiveCategoryChange,
    onCreateCategory,
    onRenameCategory,
    onDeleteCategory,
    onToggleLogCategory,
    onClearLogCategories,
    onDeleteSelected,
    onDeleteLog,
    onPreviewLog,
    onRetryLog,
    onCopyPrompt,
    onEdit,
    onAnnotationEdit,
    onDownload,
    onSaveAsset,
    onRetry,
}: {
    className?: string;
    results: GenerationResult[];
    logs: GenerationLog[];
    categories: GenerationCategory[];
    resultViewMode: ResultViewMode;
    activeCategoryId: string | null;
    pendingCount: number;
    now: number;
    selectedLogIds: string[];
    activeLogId?: string;
    onSelectedLogIdsChange: (ids: string[]) => void;
    onCreateSession: () => void;
    onResultViewModeChange: (mode: ResultViewMode) => void;
    onActiveCategoryChange: (id: string | null) => void;
    onCreateCategory: (name: string) => Promise<GenerationCategory | null>;
    onRenameCategory: (category: GenerationCategory, name: string) => void;
    onDeleteCategory: (category: GenerationCategory) => void;
    onToggleLogCategory: (log: GenerationLog, categoryId: string) => void;
    onClearLogCategories: (log: GenerationLog) => void;
    onDeleteSelected: () => void;
    onDeleteLog: (log: GenerationLog) => void;
    onPreviewLog: (log: GenerationLog) => void;
    onRetryLog: (log: GenerationLog) => void;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onEdit: (image: GeneratedImage, index: number) => void;
    onAnnotationEdit: (source: AnnotationEditSource, image: GeneratedImage) => void;
    onDownload: (image: GeneratedImage, index: number) => void;
    onSaveAsset: (image: GeneratedImage, index: number) => void;
    onRetry: (result: GenerationResult) => void;
}) {
    const { message } = App.useApp();
    const [creatingCategory, setCreatingCategory] = useState(false);
    const [categoryName, setCategoryName] = useState("");
    const [selecting, setSelecting] = useState(false);
    useSyncExternalStore(subscribeImagePreviews, getImagePreviewRevision, getImagePreviewRevision);

    const liveImageIds = new Set(results.map((result) => result.image?.id).filter((id): id is string => Boolean(id)));
    const liveLogIds = new Set(results.flatMap(imageResultIdentityKeys));
    const baseVisibleLogs = logs.filter(
        (log) =>
            !imageLogIdentityKeys(log).some((key) => liveLogIds.has(key)) &&
            !log.images.some((image) => liveImageIds.has(image.id)),
    );
    const categoryGroups = categories.map((category) => ({
        category,
        logs: baseVisibleLogs.filter((log) => log.categoryIds.includes(category.id)),
    }));
    const activeCategory = activeCategoryId ? categories.find((category) => category.id === activeCategoryId) : null;
    const visibleLogs =
        resultViewMode === "category"
            ? activeCategoryId
                ? baseVisibleLogs.filter((log) => log.categoryIds.includes(activeCategoryId))
                : baseVisibleLogs.filter((log) => !log.categoryIds.length)
            : baseVisibleLogs;
    const totalCount =
        results.length +
        (resultViewMode === "category"
            ? activeCategoryId
                ? visibleLogs.length
                : categories.length + visibleLogs.length
            : visibleLogs.length);
    const shouldShowGrid = totalCount > 0;
    const allVisibleLogsSelected =
        Boolean(visibleLogs.length) && visibleLogs.every((log) => selectedLogIds.includes(log.id));
    const selectedImages = visibleLogs.flatMap((log) =>
        selectedLogIds.includes(log.id) ? log.images.filter((image) => Boolean(image.dataUrl)) : [],
    );
    const effectiveSelecting = selecting || selectedLogIds.length > 0;

    const toggleVisibleLogs = () =>
        onSelectedLogIdsChange(
            allVisibleLogsSelected
                ? selectedLogIds.filter((id) => !visibleLogs.some((log) => log.id === id))
                : Array.from(new Set([...selectedLogIds, ...visibleLogs.map((log) => log.id)])),
        );

    const exitSelecting = () => {
        setSelecting(false);
        onSelectedLogIdsChange([]);
    };

    const createCategory = async () => {
        const name = categoryName.trim();
        if (!name) {
            message.error("请输入分类名称");
            return;
        }
        const category = await onCreateCategory(name);
        if (!category) return;
        setCategoryName("");
        setCreatingCategory(false);
    };

    useEffect(() => {
        if (activeCategoryId && !categories.some((category) => category.id === activeCategoryId)) {
            onActiveCategoryChange(null);
        }
    }, [activeCategoryId, categories, onActiveCategoryChange]);

    useEffect(() => {
        [...results.flatMap((result) => (result.image ? [result.image] : [])), ...logs.flatMap((log) => log.images)].forEach(
            (image) => void ensureImagePreview(`image-result:${image.id}`, image.dataUrl, image.storageKey).catch(() => undefined),
        );
    }, [logs, results]);

    return (
        <section className={`flex min-h-0 flex-col overflow-hidden ${className}`}>
            {/* 极简通透顶条：无外框、无硬割线、无边框轻操作 */}
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 px-1 pb-4 pt-1">
                <div className="flex min-w-0 items-center gap-5">
                    {activeCategory ? (
                        <button
                            type="button"
                            onClick={() => onActiveCategoryChange(null)}
                            className="inline-flex cursor-pointer items-center gap-1.5 border-0 !bg-transparent p-0 text-[13px] font-medium !text-zinc-900 transition-colors hover:!text-zinc-600 dark:!text-zinc-100 dark:hover:!text-zinc-300"
                        >
                            <ArrowLeft className="size-3.5" />
                            <span className="max-w-[200px] truncate">{activeCategory.name}</span>
                        </button>
                    ) : (
                        <div className="flex items-center gap-5">
                            {(
                                [
                                    { key: "all", label: "全部" },
                                    { key: "category", label: "分类" },
                                ] as const
                            ).map((tab) => {
                                const active = resultViewMode === tab.key;
                                return (
                                    <button
                                        key={tab.key}
                                        type="button"
                                        onClick={() => {
                                            if (tab.key === "all") onActiveCategoryChange(null);
                                            onResultViewModeChange(tab.key);
                                        }}
                                        className={cn(
                                            "relative cursor-pointer border-0 !bg-transparent pb-1 text-[13px] transition-colors",
                                            active
                                                ? "font-medium !text-zinc-950 dark:!text-white"
                                                : "!text-zinc-400 hover:!text-zinc-800 dark:!text-zinc-500 dark:hover:!text-zinc-200",
                                        )}
                                    >
                                        {tab.label}
                                        {active ? (
                                            <span className="absolute inset-x-0 -bottom-0.5 h-0.5 rounded-full bg-zinc-950 dark:bg-white" />
                                        ) : null}
                                    </button>
                                );
                            })}
                        </div>
                    )}

                    <div className="flex items-center gap-2.5 text-xs text-zinc-400 dark:text-zinc-500">
                        <span className="tabular-nums">{totalCount} 条记录</span>
                        {pendingCount ? (
                            <>
                                <span className="text-zinc-300 dark:text-zinc-700">·</span>
                                <span className="inline-flex items-center gap-1.5 text-zinc-600 dark:text-zinc-300">
                                    <span className="size-1.5 animate-pulse rounded-full bg-zinc-900 dark:bg-white" />
                                    <span>{pendingCount} 生成中</span>
                                </span>
                            </>
                        ) : null}
                    </div>
                </div>

                <div className="flex shrink-0 items-center gap-1 text-xs">
                    {effectiveSelecting ? (
                        <>
                            <button
                                type="button"
                                disabled={!visibleLogs.length}
                                onClick={toggleVisibleLogs}
                                className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 !text-zinc-500 transition-colors hover:!bg-zinc-200/60 hover:!text-zinc-950 disabled:opacity-40 dark:!text-zinc-400 dark:hover:!bg-zinc-800 dark:hover:!text-white"
                            >
                                {allVisibleLogsSelected ? "取消全选" : "全选"}
                            </button>
                            <span className="px-1 tabular-nums text-zinc-400">已选 {selectedLogIds.length}</span>
                            {selectedImages.length ? (
                                <button
                                    type="button"
                                    onClick={() => selectedImages.forEach(onDownload)}
                                    className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 !text-zinc-700 transition-colors hover:!bg-zinc-200/60 hover:!text-zinc-950 dark:!text-zinc-300 dark:hover:!bg-zinc-800 dark:hover:!text-white"
                                >
                                    下载
                                </button>
                            ) : null}
                            {selectedLogIds.length ? (
                                <button
                                    type="button"
                                    onClick={onDeleteSelected}
                                    className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 !text-red-600 transition-colors hover:!bg-red-50 dark:!text-red-400 dark:hover:!bg-red-950/40"
                                >
                                    删除
                                </button>
                            ) : null}
                            <button
                                type="button"
                                onClick={exitSelecting}
                                className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 font-medium !text-zinc-900 transition-colors hover:!bg-zinc-200/60 dark:!text-zinc-100 dark:hover:!bg-zinc-800"
                            >
                                完成
                            </button>
                        </>
                    ) : (
                        <>
                            <button
                                type="button"
                                onClick={resultViewMode === "category" ? () => setCreatingCategory(true) : onCreateSession}
                                className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 !text-zinc-500 transition-colors hover:!bg-zinc-200/60 hover:!text-zinc-950 dark:!text-zinc-400 dark:hover:!bg-zinc-800/80 dark:hover:!text-white"
                            >
                                + {resultViewMode === "category" ? "新建分类" : "新建"}
                            </button>
                            <button
                                type="button"
                                disabled={!visibleLogs.length}
                                onClick={() => setSelecting(true)}
                                className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 !text-zinc-500 transition-colors hover:!bg-zinc-200/60 hover:!text-zinc-950 disabled:cursor-not-allowed disabled:opacity-40 dark:!text-zinc-400 dark:hover:!bg-zinc-800/80 dark:hover:!text-white"
                            >
                                批量
                            </button>
                        </>
                    )}
                </div>
            </div>

            {/* 宽敞通透画廊主体 */}
            <div className="hover-scrollbar min-h-0 flex-1 overflow-y-auto px-1 pb-6">
                {shouldShowGrid ? (
                    <div className="grid gap-5 [grid-template-columns:repeat(auto-fill,minmax(240px,1fr))]">
                        {results.map((result, index) =>
                            result.status === "success" && result.image ? (
                                <ResultImageCard
                                    key={result.id}
                                    result={result}
                                    image={result.image}
                                    index={index}
                                    onCopyPrompt={onCopyPrompt}
                                    onEdit={onEdit}
                                    onAnnotationEdit={(targetImage) => onAnnotationEdit(result, targetImage)}
                                    onDownload={onDownload}
                                    onSaveAsset={onSaveAsset}
                                />
                            ) : result.status === "failed" ? (
                                <FailedImageCard
                                    key={result.id}
                                    result={result}
                                    error={result.error || "生成失败"}
                                    onCopyPrompt={onCopyPrompt}
                                    onRetry={() => onRetry(result)}
                                />
                            ) : (
                                <PendingImageCard
                                    key={result.id}
                                    result={result}
                                    now={now}
                                    onCopyPrompt={onCopyPrompt}
                                />
                            ),
                        )}
                        {resultViewMode === "category" && !activeCategoryId
                            ? categoryGroups.map(({ category, logs: categoryLogs }) => (
                                  <CategoryCard
                                      key={category.id}
                                      category={category}
                                      logs={categoryLogs}
                                      onRename={onRenameCategory}
                                      onDelete={onDeleteCategory}
                                      onOpen={() => onActiveCategoryChange(category.id)}
                                  />
                              ))
                            : null}
                        {visibleLogs.map((log, index) => (
                            <HistoryLogCard
                                key={log.id}
                                log={log}
                                categories={categories}
                                index={index}
                                selecting={effectiveSelecting}
                                selected={selectedLogIds.includes(log.id)}
                                active={activeLogId === log.id}
                                onSelectedChange={(checked) =>
                                    onSelectedLogIdsChange(
                                        checked
                                            ? Array.from(new Set([...selectedLogIds, log.id]))
                                            : selectedLogIds.filter((id) => id !== log.id),
                                    )
                                }
                                onDelete={() => onDeleteLog(log)}
                                onToggleCategory={(categoryId) => onToggleLogCategory(log, categoryId)}
                                onClearCategories={() => onClearLogCategories(log)}
                                onCreateCategory={onCreateCategory}
                                onPreview={() => onPreviewLog(log)}
                                onRetry={() => onRetryLog(log)}
                                onCopyPrompt={onCopyPrompt}
                                onEdit={onEdit}
                                onAnnotationEdit={(image) => onAnnotationEdit(log, image)}
                                onDownload={onDownload}
                                onSaveAsset={onSaveAsset}
                            />
                        ))}
                    </div>
                ) : (
                    <div className="flex h-full min-h-[360px] flex-col items-center justify-center gap-2.5 text-center">
                        <ImagePlus className="size-7 text-zinc-300 dark:text-zinc-700" />
                        <span className="text-xs text-zinc-400 dark:text-zinc-500">还没有生成图片，在左侧输入描述开始创作</span>
                    </div>
                )}
            </div>

            <Modal
                title="新建分类"
                open={creatingCategory}
                onCancel={() => setCreatingCategory(false)}
                onOk={() => void createCategory()}
                okText="创建"
                cancelText="取消"
                destroyOnHidden
            >
                <Input
                    value={categoryName}
                    autoFocus
                    placeholder="输入分类名称"
                    onChange={(event) => setCategoryName(event.target.value)}
                    onPressEnter={() => void createCategory()}
                />
            </Modal>
        </section>
    );
}

/** 分类合集卡片：统一 aspect-[4/3] 高度与普通作品卡片完全齐平。 */
function CategoryCard({
    category,
    logs,
    onRename,
    onDelete,
    onOpen,
}: {
    category: GenerationCategory;
    logs: GenerationLog[];
    onRename: (category: GenerationCategory, name: string) => void;
    onDelete: (category: GenerationCategory) => void;
    onOpen: () => void;
}) {
    const [editing, setEditing] = useState(false);
    const [name, setName] = useState(category.name);
    const images = logs.flatMap((log) => log.images).slice(0, 4);

    useEffect(() => {
        setName(category.name);
    }, [category.name]);

    const saveName = () => {
        const value = name.trim();
        if (!value) return;
        onRename(category, value);
        setEditing(false);
    };

    return (
        <article className="group/card relative aspect-[4/3] overflow-hidden rounded-lg border border-zinc-200/80 bg-zinc-100/70 transition-colors hover:border-zinc-400 dark:border-zinc-800 dark:bg-zinc-900/70 dark:hover:border-zinc-600">
            <button
                type="button"
                className="absolute inset-0 z-0 cursor-pointer border-0 !bg-transparent text-left"
                onClick={onOpen}
                aria-label={`打开分类 ${category.name}`}
            />
            <div className="pointer-events-none absolute inset-0 overflow-hidden">
                {images.length ? (
                    <div className={cn("grid size-full gap-0.5", images.length === 1 ? "grid-cols-1" : "grid-cols-2")}>
                        {images.map((image, index) => (
                            <ResourceImage
                                key={`${image.id}-${index}`}
                                storageKey={image.storageKey}
                                src={previewUrlFor(`image-result:${image.id}`, image.storageKey || image.dataUrl) || image.dataUrl}
                                alt=""
                                className="size-full object-cover transition-transform duration-300 group-hover/card:scale-[1.03]"
                            />
                        ))}
                    </div>
                ) : (
                    <div className="flex size-full items-center justify-center text-xs text-zinc-400">暂无图片</div>
                )}
            </div>

            <div className="absolute right-2 top-2 z-20 flex items-center gap-1 opacity-0 transition-opacity group-hover/card:opacity-100 focus-within:opacity-100">
                <button
                    type="button"
                    title="重命名分类"
                    aria-label="重命名分类"
                    onClick={(event) => {
                        event.stopPropagation();
                        setEditing(true);
                    }}
                    className="grid size-7 cursor-pointer place-items-center rounded-lg border-0 !bg-black/55 !text-white backdrop-blur-xs transition-colors hover:!bg-black/75"
                >
                    <PenLine className="size-3.5" />
                </button>
                <button
                    type="button"
                    title="删除分类"
                    aria-label="删除分类"
                    onClick={(event) => {
                        event.stopPropagation();
                        onDelete(category);
                    }}
                    className="grid size-7 cursor-pointer place-items-center rounded-lg border-0 !bg-black/55 !text-white backdrop-blur-xs transition-colors hover:!bg-red-600"
                >
                    <Trash2 className="size-3.5" />
                </button>
            </div>

            <div className="absolute inset-x-0 bottom-0 z-10 bg-gradient-to-t from-black/85 via-black/45 to-transparent px-3.5 pb-3 pt-10 text-white">
                {editing ? (
                    <Input
                        size="small"
                        value={name}
                        autoFocus
                        onClick={(event) => event.stopPropagation()}
                        onChange={(event) => setName(event.target.value)}
                        onPressEnter={saveName}
                        onBlur={saveName}
                    />
                ) : (
                    <div className="flex items-baseline justify-between gap-2">
                        <span className="truncate text-[13px] font-medium">{category.name}</span>
                        <span className="shrink-0 text-[11px] tabular-nums text-white/70">{logs.length} 条</span>
                    </div>
                )}
            </div>
        </article>
    );
}
