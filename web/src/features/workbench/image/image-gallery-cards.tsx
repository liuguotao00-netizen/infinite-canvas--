import { AlertCircle, Brush, Check, CheckSquare, Copy, Download, Ellipsis, FolderPlus, ImagePlus, Plus, RotateCcw, Trash2 } from "lucide-react";
import { useState } from "react";
import { Dropdown, Image, Input, Modal } from "antd";
import { formatDuration } from "@/shared/lib/image-utils";
import { previewUrlFor } from "@/shared/media/image-storage";
import { GenerationFailureDetailModal, ReferenceThumbnailOverlay } from "@/features/workbench/components/generation-history-shared";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { cn } from "@/shared/lib/utils";
import type { GeneratedImage, GenerationCategory, GenerationLog, GenerationResult } from "@/features/workbench/services/generation-history/image-workbench-types";

/** 图片工作台沉浸画廊卡片族：全铺封面 + 悬停黑渐变信息操作浮层 + 精密微点阵生成态。 */
export function ResultImageCard({
    result,
    image,
    index,
    onCopyPrompt,
    onEdit,
    onAnnotationEdit,
    onDownload,
    onSaveAsset,
}: {
    result: GenerationResult;
    image: GeneratedImage;
    index: number;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onEdit: (image: GeneratedImage, index: number) => void;
    onAnnotationEdit: (image: GeneratedImage) => void;
    onDownload: (image: GeneratedImage, index: number) => void;
    onSaveAsset: (image: GeneratedImage, index: number) => void;
}) {
    return (
        <article className="group/card relative aspect-[4/3] overflow-hidden rounded-lg border border-zinc-200/70 bg-zinc-100 transition-colors hover:border-zinc-400 dark:border-zinc-800/80 dark:bg-zinc-900 dark:hover:border-zinc-600">
            <div className="absolute inset-0">
                <ResolvedAIImage image={image} alt={`生成结果 ${index + 1}`} />
            </div>

            <ReferenceThumbnailOverlay references={result.references} className="left-2.5 top-2.5" />

            {/* 悬停底部黑色渐变浮层 */}
            <div
                className="pointer-events-none absolute inset-x-0 bottom-0 z-10 flex flex-col gap-2 bg-gradient-to-t from-black/85 via-black/45 to-transparent px-3.5 pb-3 pt-10 opacity-0 transition-opacity duration-200 group-hover/card:opacity-100 group-focus-within/card:opacity-100"
            >
                <div className="line-clamp-2 text-xs leading-4 text-white">{result.prompt}</div>
                <div className="pointer-events-auto flex items-center justify-end gap-3 text-[11px] text-white/80">
                    <button
                        type="button"
                        onClick={(event) => {
                            event.stopPropagation();
                            void onCopyPrompt(result.prompt);
                        }}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 transition-colors hover:!text-white"
                    >
                        复制
                    </button>
                    <button
                        type="button"
                        onClick={(event) => {
                            event.stopPropagation();
                            onAnnotationEdit(image);
                        }}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 transition-colors hover:!text-white"
                    >
                        标注编辑
                    </button>
                    <button
                        type="button"
                        onClick={(event) => {
                            event.stopPropagation();
                            void onEdit(image, index);
                        }}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 transition-colors hover:!text-white"
                    >
                        参考
                    </button>
                    <button
                        type="button"
                        onClick={(event) => {
                            event.stopPropagation();
                            void onSaveAsset(image, index);
                        }}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 transition-colors hover:!text-white"
                    >
                        入库
                    </button>
                    <button
                        type="button"
                        onClick={(event) => {
                            event.stopPropagation();
                            onDownload(image, index);
                        }}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 transition-colors hover:!text-white"
                    >
                        下载
                    </button>
                </div>
            </div>
        </article>
    );
}

/** 精密微点阵生成中卡片：无花哨亮蓝光效，浅深双主题克制统一。 */
export function PendingImageCard({
    result,
    now,
    onCopyPrompt,
}: {
    result: GenerationResult;
    now: number;
    onCopyPrompt: (text: string) => void | Promise<void>;
}) {
    return (
        <article
            className="group/card relative flex aspect-[4/3] flex-col items-center justify-center gap-2 overflow-hidden rounded-lg border border-zinc-200/80 bg-zinc-50 px-5 text-center dark:border-zinc-800 dark:bg-[#111114]"
            style={{
                backgroundImage: "radial-gradient(rgba(120, 113, 108, 0.22) 1px, transparent 1px)",
                backgroundSize: "16px 16px",
            }}
        >
            <div className="size-5 animate-spin rounded-full border-2 border-zinc-300 border-t-zinc-900 dark:border-zinc-700 dark:border-t-white" />
            <span className="text-xs font-medium text-zinc-700 dark:text-zinc-200">正在创作</span>
            <span className="text-[11px] tabular-nums text-zinc-400">
                {formatDuration(Math.max(0, now - result.createdAt))}
            </span>
            {result.prompt ? (
                <button
                    type="button"
                    title="点击复制提示词"
                    onClick={() => void onCopyPrompt(result.prompt)}
                    className="mt-1 max-w-full cursor-pointer truncate border-0 !bg-transparent px-2 text-[11px] !text-zinc-400 transition-colors hover:!text-zinc-700 dark:hover:!text-zinc-200"
                >
                    {result.prompt}
                </button>
            ) : null}
        </article>
    );
}

export function FailedImageCard({
    result,
    error,
    onCopyPrompt,
    onRetry,
}: {
    result: GenerationResult;
    error: string;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onRetry: () => void;
}) {
    const [detailOpen, setDetailOpen] = useState(false);
    const detail = result.error || error;
    return (
        <article className="relative flex aspect-[4/3] flex-col items-center justify-center gap-2 overflow-hidden rounded-lg border border-red-200/80 bg-red-50/40 px-5 text-center dark:border-red-950/80 dark:bg-red-950/20">
            <ReferenceThumbnailOverlay references={result.references} className="left-2.5 top-2.5" />
            <AlertCircle className="size-5 text-red-500" />
            <div className="text-xs font-medium text-red-600 dark:text-red-400">生成失败</div>
            <p className="m-0 line-clamp-2 text-[11px] leading-4 text-red-500/80 dark:text-red-300/80">{error}</p>
            <div className="mt-1 flex items-center gap-3 text-[11px]">
                <button
                    type="button"
                    onClick={() => void onCopyPrompt(result.prompt)}
                    className="cursor-pointer border-0 !bg-transparent p-0 !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-white"
                >
                    复制
                </button>
                <button
                    type="button"
                    onClick={() => setDetailOpen(true)}
                    className="cursor-pointer border-0 !bg-transparent p-0 !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-white"
                >
                    详情
                </button>
                <button
                    type="button"
                    onClick={onRetry}
                    className="cursor-pointer border-0 !bg-transparent p-0 font-medium !text-zinc-900 underline dark:!text-white"
                >
                    重试
                </button>
            </div>
            <GenerationFailureDetailModal open={detailOpen} detail={detail} onClose={() => setDetailOpen(false)} />
        </article>
    );
}

export function HistoryLogCard({
    log,
    categories,
    index,
    selecting,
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
    onAnnotationEdit,
    onDownload,
    onSaveAsset,
}: {
    log: GenerationLog;
    categories: GenerationCategory[];
    index: number;
    selecting: boolean;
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
    onAnnotationEdit: (image: GeneratedImage) => void;
    onDownload: (image: GeneratedImage, index: number) => void;
    onSaveAsset: (image: GeneratedImage, index: number) => void;
}) {
    const displayImages = log.images.filter((image) => Boolean(image.dataUrl));
    const firstImage = displayImages[0];
    const [categoryName, setCategoryName] = useState("");
    const [newCategoryOpen, setNewCategoryOpen] = useState(false);
    const [detailOpen, setDetailOpen] = useState(false);

    const createCategory = async () => {
        const category = await onCreateCategory(categoryName);
        if (!category) return;
        setCategoryName("");
        setNewCategoryOpen(false);
    };

    const moreMenu = (
        <Dropdown
            trigger={["click"]}
            placement="bottomRight"
            menu={{
                items: [
                    { key: "load", label: "载入到输入框", onClick: onPreview },
                    { key: "copy", icon: <Copy className="size-3.5" />, label: "复制提示词", onClick: () => void onCopyPrompt(log.prompt) },
                    ...(log.failCount > 0 || log.status === "失败"
                        ? [{ key: "retry", icon: <RotateCcw className="size-3.5" />, label: "重试", onClick: onRetry }]
                        : []),
                    ...(firstImage
                        ? [{ key: "annotationEdit", icon: <Brush className="size-3.5" />, label: "标注编辑", onClick: () => onAnnotationEdit(firstImage) }]
                        : []),
                    {
                        key: "category",
                        icon: <FolderPlus className="size-3.5" />,
                        label: "分类",
                        children: [
                            ...categories.map((category) => ({
                                key: `toggle-category:${category.id}`,
                                label: category.name,
                                icon: log.categoryIds.includes(category.id) ? (
                                    <CheckSquare className="size-3.5" />
                                ) : (
                                    <span className="size-3.5" />
                                ),
                                onClick: () => onToggleCategory(category.id),
                            })),
                            ...(categories.length ? [{ type: "divider" as const }] : []),
                            {
                                key: "new-category",
                                icon: <Plus className="size-3.5" />,
                                label: "新建分类",
                                onClick: () => setNewCategoryOpen(true),
                            },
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
                    { type: "divider" as const },
                    { key: "delete", danger: true, icon: <Trash2 className="size-3.5" />, label: "删除记录", onClick: onDelete },
                ],
            }}
        >
            <button
                type="button"
                aria-label="更多操作"
                onClick={(event) => event.stopPropagation()}
                className="absolute right-2.5 top-2.5 z-20 grid size-7 cursor-pointer place-items-center rounded-lg border-0 !bg-black/45 !text-white opacity-0 backdrop-blur-xs transition-opacity hover:!bg-black/70 group-hover/card:opacity-100 focus-visible:opacity-100"
            >
                <Ellipsis className="size-4" />
            </button>
        </Dropdown>
    );

    const selectToggle = (
        <button
            type="button"
            aria-label={selected ? "取消选择" : "选择此项"}
            aria-pressed={selected}
            onClick={(event) => {
                event.stopPropagation();
                onSelectedChange(!selected);
            }}
            className={cn(
                "absolute left-2.5 top-2.5 z-20 grid size-6 cursor-pointer place-items-center rounded-md border transition-opacity",
                selected
                    ? "border-white !bg-white !text-zinc-950 opacity-100 shadow-xs"
                    : selecting
                      ? "border-white/60 !bg-black/35 !text-transparent opacity-100 backdrop-blur-xs"
                      : "border-white/50 !bg-black/25 !text-transparent opacity-0 backdrop-blur-xs group-hover/card:opacity-100 focus-visible:opacity-100",
            )}
        >
            <Check className="size-3.5 stroke-[2.5]" />
        </button>
    );

    if (!firstImage) {
        return (
            <article
                className={cn(
                    "group/card relative flex aspect-[4/3] flex-col items-center justify-center gap-2 overflow-hidden rounded-lg border px-5 text-center",
                    selected || active
                        ? "border-zinc-900 ring-1 ring-zinc-900 dark:border-white dark:ring-white"
                        : "border-red-200/80 bg-red-50/40 dark:border-red-950/80 dark:bg-red-950/20",
                )}
            >
                {selectToggle}
                {moreMenu}
                <AlertCircle className="size-5 text-red-500" />
                <div className="text-xs font-medium text-red-600 dark:text-red-400">
                    {log.status === "生成中" ? "生成中" : "生成失败"}
                </div>
                <p className="m-0 line-clamp-2 text-[11px] leading-4 text-red-500/80 dark:text-red-300/80">
                    {log.errors[0] || "没有可显示的图片"}
                </p>
                <div className="mt-1 flex items-center gap-3 text-[11px]">
                    <button
                        type="button"
                        onClick={() => setDetailOpen(true)}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-white"
                    >
                        详情
                    </button>
                    <button
                        type="button"
                        onClick={onRetry}
                        className="cursor-pointer border-0 !bg-transparent p-0 font-medium !text-zinc-900 underline dark:!text-white"
                    >
                        重试
                    </button>
                </div>
                <GenerationFailureDetailModal
                    open={detailOpen}
                    detail={log.errorDetails?.[0] || log.errors[0] || "没有详情"}
                    onClose={() => setDetailOpen(false)}
                />
                <Modal
                    title="新建分类"
                    open={newCategoryOpen}
                    onCancel={() => setNewCategoryOpen(false)}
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
            </article>
        );
    }

    return (
        <article
            className={cn(
                "group/card relative aspect-[4/3] overflow-hidden rounded-lg border bg-zinc-100 transition-colors dark:bg-zinc-900",
                selected
                    ? "border-zinc-950 ring-2 ring-zinc-950 dark:border-white dark:ring-white"
                    : active
                      ? "border-zinc-900 ring-1 ring-zinc-900 dark:border-zinc-100 dark:ring-zinc-100"
                      : "border-zinc-200/70 hover:border-zinc-400 dark:border-zinc-800/80 dark:hover:border-zinc-600",
            )}
        >
            {selectToggle}
            {moreMenu}

            <div className="absolute inset-0">
                <ResolvedAIImage image={firstImage} alt={`历史结果 ${index + 1}`} />
            </div>

            {/* 静止态右下极轻角标（仅多图或异常失败时出现，正常单图完全纯净） */}
            {log.imageCount > 1 || log.failCount > 0 || log.status === "生成中" ? (
                <div className="pointer-events-none absolute right-2.5 bottom-2.5 z-10 flex items-center gap-1 transition-opacity group-hover/card:opacity-0">
                    {log.status === "生成中" ? (
                        <span className="rounded-md bg-black/60 px-1.5 py-0.5 text-[10px] font-medium text-white backdrop-blur-xs">
                            生成中
                        </span>
                    ) : null}
                    {log.failCount > 0 ? (
                        <span className="rounded-md bg-red-600/80 px-1.5 py-0.5 text-[10px] font-medium text-white backdrop-blur-xs">
                            失败 {log.failCount}
                        </span>
                    ) : null}
                    {log.imageCount > 1 ? (
                        <span className="rounded-md bg-black/55 px-1.5 py-0.5 text-[10px] font-medium tabular-nums text-white backdrop-blur-xs">
                            {log.imageCount} 张
                        </span>
                    ) : null}
                </div>
            ) : null}

            {/* 悬停底部黑色渐变信息与高频操作浮层 */}
            <div
                className={cn(
                    "pointer-events-none absolute inset-x-0 bottom-0 z-10 flex flex-col gap-2 bg-gradient-to-t from-black/85 via-black/45 to-transparent px-3.5 pb-3 pt-10 transition-opacity duration-200",
                    selected
                        ? "opacity-100"
                        : "opacity-0 group-hover/card:opacity-100 group-focus-within/card:opacity-100",
                )}
            >
                <div className="line-clamp-2 text-xs leading-4 text-white">{log.prompt}</div>
                <div className="pointer-events-auto flex items-center justify-between gap-2 text-[11px] text-white/80">
                    <span className="truncate text-white/60">
                        {log.imageCount > 1 ? `${log.imageCount} 张` : ""}
                    </span>
                    <div className="flex shrink-0 items-center gap-3">
                        <button
                            type="button"
                            onClick={(event) => {
                                event.stopPropagation();
                                void onCopyPrompt(log.prompt);
                            }}
                            className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 transition-colors hover:!text-white"
                        >
                            复制
                        </button>
                        <button
                            type="button"
                            onClick={(event) => {
                                event.stopPropagation();
                                void onEdit(firstImage, index);
                            }}
                            className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 transition-colors hover:!text-white"
                        >
                            参考
                        </button>
                        <button
                            type="button"
                            onClick={(event) => {
                                event.stopPropagation();
                                void onSaveAsset(firstImage, index);
                            }}
                            className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 transition-colors hover:!text-white"
                        >
                            入库
                        </button>
                        <button
                            type="button"
                            onClick={(event) => {
                                event.stopPropagation();
                                onDownload(firstImage, index);
                            }}
                            className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 transition-colors hover:!text-white"
                        >
                            下载
                        </button>
                    </div>
                </div>
            </div>

            <GenerationFailureDetailModal
                open={detailOpen}
                detail={log.errorDetails?.[0] || log.errors[0] || "没有详情"}
                onClose={() => setDetailOpen(false)}
            />
            <Modal
                title="新建分类"
                open={newCategoryOpen}
                onCancel={() => setNewCategoryOpen(false)}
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
        </article>
    );
}

function ResolvedAIImage({ image, alt }: { image: GeneratedImage; alt: string }) {
    const fallback = previewUrlFor(`image-result:${image.id}`, image.storageKey || image.dataUrl) || image.dataUrl;
    const src = useResourceAccessUrl(image.storageKey, fallback);
    return (
        <div className="size-full [&_.ant-image]:!block [&_.ant-image]:!size-full [&_.ant-image-img]:!size-full [&_.ant-image-img]:!object-cover">
            <Image
                src={src || fallback || undefined}
                preview={{ src: src || fallback || image.dataUrl }}
                alt={alt}
                className="size-full object-cover transition-transform duration-300 group-hover/card:scale-[1.03]"
            />
        </div>
    );
}
