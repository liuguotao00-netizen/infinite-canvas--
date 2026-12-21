"use client";

import { AlertCircle, Brush, CheckSquare, Copy, Download, Ellipsis, FolderPlus, ImagePlus, LoaderCircle, PenLine, Plus, RotateCcw, Trash2 } from "lucide-react";
import { useState } from "react";
import { Button, Checkbox, Dropdown, Image, Input, Modal, Tag, Tooltip, Typography } from "antd";
import { resourceStorageLabel, resourceStorageTagColor, resourceStorageTitle } from "@/shared/lib/resource-storage-status";
import { formatDuration } from "@/shared/lib/image-utils";
import { previewUrlFor } from "@/shared/media/image-storage";
import { ResourceImage } from "@/shared/components/media/resource-media";
import { GenerationFailureDetailModal, ReferenceThumbnailOverlay } from "@/shared/components/workbench/generation-history-shared";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import type { GeneratedImage, GenerationCategory, GenerationLog, GenerationResult } from "@/features/workbench/services/generation-history/image-workbench-types";


/** 图片工作台结果卡片族：结果/失败/历史/引用浮层独立渲染，避免主面板文件膨胀。 */
export function ResultImageCard({
    result,
    image,
    index,
    onCopyPrompt,
    onEdit,
    onDownload,
    onSaveAsset,
}: {
    result: GenerationResult;
    image: GeneratedImage;
    index: number;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onEdit: (image: GeneratedImage, index: number) => void;
    onDownload: (image: GeneratedImage, index: number) => void;
    onSaveAsset: (image: GeneratedImage, index: number) => void;
}) {
    return (
        <div className="overflow-hidden rounded-lg border border-zinc-200 bg-background dark:border-zinc-800">
            <div className="relative aspect-[4/3] bg-zinc-100 dark:bg-zinc-900">
                <div className="absolute right-1.5 top-1.5 z-10 flex gap-1">
                    <Tag className="m-0 text-[10px]" color={resourceStorageTagColor(image.storageKey)} title={resourceStorageTitle(image.storageKey)}>
                        {resourceStorageLabel(image.storageKey)}
                    </Tag>
                    <Tag className="m-0 text-[10px]" color="blue">
                        新生成
                    </Tag>
                </div>
                <ReferenceThumbnailOverlay references={result.references} className="left-1.5 top-1.5" />
                <ResolvedAIImage image={image} alt={`生成结果 ${index + 1}`} className="aspect-[4/3] object-cover" />            </div>
            <TaskInfo result={result} onCopyPrompt={onCopyPrompt} />
            <div className="flex min-w-0 flex-wrap items-center justify-end gap-x-2 gap-y-2 border-t border-zinc-200 px-2.5 py-2 dark:border-zinc-800">
                <div className="flex min-w-0 flex-wrap gap-1">
                    <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={() => void onSaveAsset(image, index)} />
                    <Button size="small" title="加入参考图" icon={<PenLine className="size-3.5" />} onClick={() => void onEdit(image, index)} />
                    <Button size="small" icon={<Download className="size-3.5" />} onClick={() => onDownload(image, index)} />
                </div>
            </div>
        </div>
    );
}

export function PendingImageCard({ result, now, onCopyPrompt }: { result: GenerationResult; now: number; onCopyPrompt: (text: string) => void | Promise<void> }) {
    return (
        <div className="overflow-hidden rounded-lg border border-dashed border-zinc-300 bg-zinc-50 dark:border-zinc-700 dark:bg-zinc-900">
            <div className="relative aspect-[4/3]">
                <div
                    className="absolute inset-0 opacity-60"
                    style={{
                        backgroundImage: "radial-gradient(circle, rgba(120,113,108,0.35) 1.4px, transparent 1.6px)",
                        backgroundSize: "16px 16px",
                    }}
                />
                <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 text-sm text-zinc-500 dark:text-zinc-400">
                    <LoaderCircle className="size-6 animate-spin" />
                    <span>生成中</span>
                    <span className="rounded-full bg-white/80 px-2 py-1 text-xs text-zinc-600 shadow-sm dark:bg-zinc-950/70 dark:text-zinc-300">{formatDuration(Math.max(0, now - result.createdAt))}</span>
                </div>
            </div>
            <TaskInfo result={{ ...result, durationMs: Math.max(0, now - result.createdAt) }} onCopyPrompt={onCopyPrompt} />
        </div>
    );
}

export function FailedImageCard({ result, error, onCopyPrompt, onRetry }: { result: GenerationResult; error: string; onCopyPrompt: (text: string) => void | Promise<void>; onRetry: () => void }) {
    const [detailOpen, setDetailOpen] = useState(false);
    const detail = result.error || error;
    return (
        <div className="overflow-hidden rounded-lg border border-red-200 bg-red-50 dark:border-red-950 dark:bg-red-950/20">
            <div className="relative flex aspect-[4/3] flex-col items-center justify-center gap-3 p-5 text-center">
                <ReferenceThumbnailOverlay references={result.references} className="left-1.5 top-1.5" />
                <AlertCircle className="size-7 text-red-500" />
                <div className="text-sm font-medium text-red-600 dark:text-red-300">生成失败</div>
                <Typography.Paragraph ellipsis={{ rows: 4 }} className="!mb-0 !text-xs !text-red-500 dark:!text-red-300">
                    {error}
                </Typography.Paragraph>
            </div>
            <TaskInfo result={result} error={error} onCopyPrompt={onCopyPrompt} />
            <div className="flex justify-end gap-2 border-t border-red-200 p-3 dark:border-red-950">
                <Button size="small" onClick={() => setDetailOpen(true)}>
                    详情
                </Button>
                <Button size="small" danger onClick={onRetry}>
                    重试
                </Button>
            </div>
            <GenerationFailureDetailModal open={detailOpen} detail={detail} onClose={() => setDetailOpen(false)} />
        </div>
    );
}

function PromptPreview({ text, onCopy, className = "", copyClassName = "size-4" }: { text: string; onCopy: () => void | Promise<void>; className?: string; copyClassName?: string }) {
    return (
        <div className={`flex items-start gap-1.5 ${className}`}>
            <Tooltip title={text} mouseEnterDelay={0.3} styles={{ root: { maxWidth: 420 } }}>
                <div className="line-clamp-2 min-w-0 flex-1 whitespace-pre-wrap break-words text-zinc-700 dark:text-zinc-200">{text}</div>
            </Tooltip>
            <button
                type="button"
                aria-label="复制提示词"
                title="复制提示词"
                className="mt-[1px] grid shrink-0 place-items-center rounded p-0.5 text-zinc-500 transition hover:bg-black/5 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-white/10 dark:hover:text-zinc-100"
                onClick={(event) => {
                    event.stopPropagation();
                    void onCopy();
                }}
            >
                <Copy className={copyClassName} />
            </button>
        </div>
    );
}

function TaskInfo({ result, error, onCopyPrompt }: { result: GenerationResult; error?: string; onCopyPrompt: (text: string) => void | Promise<void> }) {
    return (
        <div className="space-y-2 border-t border-zinc-200 px-3 py-2.5 text-xs text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
            <div className="rounded-md bg-zinc-50 p-2 dark:bg-zinc-900">
                <PromptPreview text={result.prompt} onCopy={() => onCopyPrompt(result.prompt)} />
            </div>
            {error ? <div className="rounded-md bg-red-100 px-2 py-1.5 text-red-600 dark:bg-red-950/40 dark:text-red-300">{error}</div> : null}
        </div>
    );
}

export function HistoryLogCard({
    log,
    categories,
    index,
    selected,
    active,
    onSelectedChange,
    onDelete,
    onToggleCategory,
    onClearCategories,
    onCreateCategory,
    onPreview,
    onRetry,
    onCopyPrompt,
    onEdit,
    onMaskEdit,
    onDownload,
    onSaveAsset,
}: {
    log: GenerationLog;
    categories: GenerationCategory[];
    index: number;
    selected: boolean;
    active: boolean;
    onSelectedChange: (checked: boolean) => void;
    onDelete: () => void;
    onToggleCategory: (categoryId: string) => void;
    onClearCategories: () => void;
    onCreateCategory: (name: string) => Promise<GenerationCategory | null>;
    onPreview: () => void;
    onRetry: () => void;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onEdit: (image: GeneratedImage, index: number) => void;
    onMaskEdit: (image: GeneratedImage) => void;
    onDownload: (image: GeneratedImage, index: number) => void;
    onSaveAsset: (image: GeneratedImage, index: number) => void;
}) {
    const displayImages = log.images.filter((image) => Boolean(image.dataUrl));
    const firstImage = displayImages[0];
    const [categoryName, setCategoryName] = useState("");
    const [newCategoryOpen, setNewCategoryOpen] = useState(false);
    const [detailOpen, setDetailOpen] = useState(false);
    const logCategories = categories.filter((category) => log.categoryIds.includes(category.id));
    const createCategory = async () => {
        const category = await onCreateCategory(categoryName);
        if (!category) return;
        setCategoryName("");
        setNewCategoryOpen(false);
    };
    const closeThen = (action: () => void) => {
        action();
    };

    return (
        <div className={`overflow-hidden rounded-lg border bg-background dark:bg-zinc-950 ${active ? "border-zinc-900 dark:border-zinc-100" : "border-zinc-200 dark:border-zinc-800"}`}>
            <div className="relative aspect-[4/3] bg-zinc-100 dark:bg-zinc-900">
                <div className="absolute left-1.5 top-1.5 z-10 flex items-center gap-1 rounded-md bg-white/85 px-1.5 py-1 shadow-sm dark:bg-zinc-950/80">
                    <Checkbox checked={selected} onChange={(event) => onSelectedChange(event.target.checked)} />
                    {selected ? <Button size="small" danger type="text" icon={<Trash2 className="size-3.5" />} onClick={onDelete} /> : null}
                </div>
                <div className="absolute right-10 top-1.5 z-10 flex max-w-[calc(100%-3.25rem)] flex-wrap justify-end gap-1">
                    {firstImage ? (
                        <Tag className="m-0 text-[10px]" color={resourceStorageTagColor(firstImage.storageKey)} title={resourceStorageTitle(firstImage.storageKey)}>
                            {resourceStorageLabel(firstImage.storageKey)}
                        </Tag>
                    ) : null}
                    <Tag className="m-0 text-[10px]" color={log.status === "生成中" ? "processing" : log.failCount ? "red" : "blue"}>
                        {log.status === "生成中" ? "生成中" : log.failCount ? `失败 ${log.failCount}` : "成功"}
                    </Tag>
                    <Tag className="m-0 text-[10px]">{log.imageCount} 张</Tag>
                </div>
                <Dropdown
                    trigger={["click"]}
                    placement="bottomRight"
                    menu={{
                        items: [
                            { key: "load", label: "载入到输入框", onClick: () => closeThen(onPreview) },
                            ...(log.failCount > 0 || log.status === "失败" ? [{ key: "retry", icon: <RotateCcw className="size-3.5" />, label: "重试", onClick: () => closeThen(onRetry) }] : []),
                            ...(firstImage ? [{ key: "mask", icon: <Brush className="size-3.5" />, label: "局部重绘", onClick: () => closeThen(() => onMaskEdit(firstImage)) }] : []),
                            {
                                key: "category",
                                icon: <FolderPlus className="size-3.5" />,
                                label: "分类",
                                children: [
                                    ...categories.map((category) => ({
                                        key: `toggle-category:${category.id}`,
                                        label: category.name,
                                        icon: log.categoryIds.includes(category.id) ? <CheckSquare className="size-3.5" /> : <span className="size-3.5" />,
                                        onClick: () => onToggleCategory(category.id),
                                    })),
                                    ...(categories.length ? [{ type: "divider" as const }] : []),
                                    { key: "new-category", icon: <Plus className="size-3.5" />, label: "新建分类", onClick: () => setNewCategoryOpen(true) },
                                    { key: "clear-categories", label: "移至未分类", onClick: onClearCategories },
                                ],
                            },
                            ...(firstImage
                                ? [
                                      { type: "divider" as const },
                                      { key: "save-asset", icon: <FolderPlus className="size-3.5" />, label: "保存素材", onClick: () => void onSaveAsset(firstImage, index) },
                                      { key: "edit", icon: <ImagePlus className="size-3.5" />, label: "加入参考图", onClick: () => void onEdit(firstImage, index) },
                                      { key: "download", icon: <Download className="size-3.5" />, label: "下载", onClick: () => onDownload(firstImage, index) },
                                  ]
                                : []),
                        ],
                    }}
                >
                    <button
                        type="button"
                        aria-label="更多操作"
                        className="absolute right-1.5 top-1.5 z-20 grid size-7 place-items-center rounded-full border border-black/5 bg-white/85 text-zinc-700 shadow-sm backdrop-blur transition hover:bg-white dark:border-white/10 dark:bg-zinc-950/80 dark:text-zinc-200 dark:hover:bg-zinc-900"
                    >
                        <Ellipsis className="size-4" />
                    </button>
                </Dropdown>
                {firstImage ? (
                    <ResolvedAIImage image={firstImage} alt={`历史结果 ${index + 1}`} className="aspect-[4/3] object-cover" />
                ) : (
                    <div className="flex size-full flex-col items-center justify-center gap-2 p-5 text-center text-sm text-red-500">
                        <AlertCircle className="size-7" />
                        <span>{log.errors[0] || "没有可显示的图片"}</span>
                    </div>
                )}
                {displayImages.length > 1 ? (
                    <div className="absolute bottom-1.5 left-1.5 right-1.5 flex gap-1 overflow-hidden">
                        {displayImages.slice(0, 4).map((image) => (
                            <ResourceImage
                                key={image.id}
                                storageKey={image.storageKey}
                                src={previewUrlFor(`image-result:${image.id}`, image.storageKey || image.dataUrl) || image.dataUrl}
                                alt=""
                                className="size-8 shrink-0 rounded border border-white/80 object-cover shadow-sm dark:border-zinc-900/80"
                            />
                        ))}
                    </div>
                ) : null}
                <ReferenceThumbnailOverlay references={log.references} className="bottom-1.5 right-1.5" />
            </div>
            <div className="space-y-2 border-t border-zinc-200 p-2.5 text-xs dark:border-zinc-800">
                <PromptPreview text={log.prompt} onCopy={() => closeThen(() => void onCopyPrompt(log.prompt))} />
                <div className="flex flex-wrap gap-1">
                    {logCategories.length ? (
                        logCategories.map((category) => (
                            <Tag key={category.id} className="m-0 text-[10px]" color="purple">
                                {category.name}
                            </Tag>
                        ))
                    ) : (
                        <Tag className="m-0 text-[10px]">未分类</Tag>
                    )}
                </div>
                {log.errors[0] ? (
                    <div className="flex items-start justify-between gap-2 rounded-md bg-red-100 px-2 py-1 text-red-600 dark:bg-red-950/40 dark:text-red-300">
                        <span className="line-clamp-2 min-w-0">{log.errors[0]}</span>
                        <Button size="small" type="text" className="!h-auto !p-0 text-xs" onClick={() => setDetailOpen(true)}>
                            详情
                        </Button>
                    </div>
                ) : null}
            </div>
            <GenerationFailureDetailModal open={detailOpen} detail={log.errorDetails?.[0] || log.errors[0] || "没有详情"} onClose={() => setDetailOpen(false)} />
            <Modal title="新建分类" open={newCategoryOpen} onCancel={() => setNewCategoryOpen(false)} onOk={() => void createCategory()} okText="创建" cancelText="取消" destroyOnHidden>
                <Input value={categoryName} autoFocus placeholder="输入分类名称" onChange={(event) => setCategoryName(event.target.value)} onPressEnter={() => void createCategory()} />
            </Modal>
        </div>
    );
}

function ResolvedAIImage({ image, alt, className }: { image: GeneratedImage; alt: string; className?: string }) {
    // 一次解析即可：优先复用本地预览缓存，其次回退 dataUrl，避免双 Hook 重复触发资源访问。
    const fallback = previewUrlFor(`image-result:${image.id}`, image.storageKey || image.dataUrl) || image.dataUrl;
    const src = useResourceAccessUrl(image.storageKey, fallback);
    return <Image src={src || fallback || undefined} preview={{ src: src || fallback || image.dataUrl }} alt={alt} className={className} />;
}
