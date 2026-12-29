import { useEffect, useMemo, useState } from "react";
import { Check, Copy, Download, Film, Image as ImageIcon, LayoutGrid, Loader2, Pencil, Trash2, X } from "lucide-react";
import { useNavigate } from "react-router";
import { App } from "antd";
import { useQueryClient } from "@tanstack/react-query";

import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { useUserStore } from "@/shared/stores/use-user-store";
import { flushCanvasStorePersistence, useCanvasStore } from "@/features/canvas";
import { duplicateCanvasProject, formatCanvasHistoryError } from "@/shared/api/canvas-history";
import { resourceIdFromStorageKey, resourceIdFromUrl, resourceStorageKey } from "@/shared/api/resources";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { resolveImageUrl } from "@/shared/media/image-storage";
import { CanvasNodeType } from "@/shared/types/canvas";
import { useCanvasUiStore } from "../stores/use-canvas-ui-store";
import { exportCanvasProjects } from "../utils/canvas-export";
import { CanvasVideoPosterThumb } from "../shared/canvas-video-poster-thumb";
import { loadCanvasProjectForEditing, saveRemoteUserDataNow } from "@/shared/runtime-bridge";
import { type CanvasLibrarySummary } from "@/shared/api/user-data";
import { localSavedRemotePendingMessage } from "@/shared/lib/sync-pending-message";

type CanvasCardCoverItem = {
    key: string;
    isVideo: boolean;
    storageKey?: string;
    previewContent?: string;
    fallbackUrl: string;
    alt: string;
};

function resolveResourceKeyFromCandidate(value?: string): string | undefined {
    const trimmed = value?.trim() || "";
    if (!trimmed) return undefined;
    const id = resourceIdFromStorageKey(trimmed) || resourceIdFromUrl(trimmed);
    return id ? resourceStorageKey(id) : undefined;
}

function nonBareResourceUrl(value?: string): string {
    const trimmed = value?.trim() || "";
    if (!trimmed || trimmed.startsWith("resource:")) return "";
    return trimmed;
}

/** 从画布摘要提取最多 4 张视觉封面项（支持单图与 2~4 图拼贴，兼容视频封面与 thumbnailUrl 兜底）。 */
function extractProjectCoverItems(project: CanvasLibrarySummary): CanvasCardCoverItem[] {
    const items: CanvasCardCoverItem[] = [];
    const seen = new Set<string>();
    for (let index = 0; index < (project.previewNodes?.length || 0); index += 1) {
        if (items.length >= 4) break;
        const node = project.previewNodes[index];
        if (!node) continue;
        const type = node.type;
        if (type !== CanvasNodeType.Image && type !== CanvasNodeType.Panorama && type !== CanvasNodeType.Video) continue;
        const rawStorageKey = node.metadata?.storageKey?.trim() || "";
        const rawPreview = node.metadata?.previewContent?.trim() || "";
        const rawContent = node.metadata?.content?.trim() || "";
        if (!rawStorageKey && !rawPreview && !rawContent) continue;

        const isVideo = type === CanvasNodeType.Video;
        const dedupeKey = `${isVideo ? "v" : "i"}:${rawStorageKey || rawPreview || rawContent}`;
        if (seen.has(dedupeKey)) continue;
        seen.add(dedupeKey);

        if (isVideo) {
            items.push({
                key: node.id || `cover-${index}`,
                isVideo: true,
                storageKey: rawStorageKey || resolveResourceKeyFromCandidate(rawContent),
                previewContent: rawPreview || undefined,
                fallbackUrl: nonBareResourceUrl(rawContent),
                alt: node.title || project.title,
            });
            continue;
        }

        const storageKey =
            rawStorageKey ||
            resolveResourceKeyFromCandidate(rawPreview) ||
            resolveResourceKeyFromCandidate(rawContent);
        const fallbackUrl = nonBareResourceUrl(rawPreview) || nonBareResourceUrl(rawContent);
        items.push({
            key: node.id || `cover-${index}`,
            isVideo: false,
            storageKey: storageKey || undefined,
            fallbackUrl,
            alt: node.title || project.title,
        });
    }

    if (items.length === 0 && project.thumbnailUrl?.trim()) {
        const thumb = project.thumbnailUrl.trim();
        const storageKey = resolveResourceKeyFromCandidate(thumb);
        items.push({
            key: "thumbnail",
            isVideo: false,
            storageKey,
            fallbackUrl: storageKey ? "" : thumb,
            alt: project.title,
        });
    }
    return items;
}

function CanvasImageCoverTile({ item, className = "" }: { item: CanvasCardCoverItem; className?: string }) {
    const resourceKey = item.storageKey && resourceIdFromStorageKey(item.storageKey) ? item.storageKey : undefined;
    const localStorageKey = item.storageKey && !resourceKey ? item.storageKey : undefined;
    const remoteSrc = useResourceAccessUrl(resourceKey, item.fallbackUrl);
    const [localSrc, setLocalSrc] = useState("");
    const [failedSrc, setFailedSrc] = useState("");

    useEffect(() => {
        if (!localStorageKey || remoteSrc) return;
        let cancelled = false;
        void resolveImageUrl(localStorageKey, item.fallbackUrl)
            .then((url) => {
                if (!cancelled && url) setLocalSrc(url);
            })
            .catch(() => undefined);
        return () => {
            cancelled = true;
        };
    }, [item.fallbackUrl, localStorageKey, remoteSrc]);

    const src = remoteSrc || localSrc;
    return (
        <div className={`relative overflow-hidden bg-zinc-200/70 dark:bg-zinc-900/70 ${className}`}>
            {src && failedSrc !== src ? (
                <img
                    src={src}
                    alt={item.alt}
                    loading="lazy"
                    decoding="async"
                    className="size-full object-cover transition duration-300 group-hover:scale-[1.03]"
                    onError={() => setFailedSrc(src)}
                />
            ) : (
                <div className="grid size-full place-items-center text-zinc-400/70 dark:text-zinc-600">
                    <ImageIcon className="size-5" />
                </div>
            )}
        </div>
    );
}

function CanvasVideoCoverTile({ item, className = "" }: { item: CanvasCardCoverItem; className?: string }) {
    const previewResourceKey = resolveResourceKeyFromCandidate(item.previewContent);
    const resolvedPreview = useResourceAccessUrl(previewResourceKey, nonBareResourceUrl(item.previewContent), {
        enabled: Boolean(item.previewContent),
    });
    return (
        <div className={`relative overflow-hidden bg-zinc-200/70 dark:bg-zinc-900/70 ${className}`}>
            <CanvasVideoPosterThumb
                storageKey={item.storageKey}
                fallbackUrl={item.fallbackUrl}
                previewContent={resolvedPreview || undefined}
                alt={item.alt}
                className="size-full object-cover transition duration-300 group-hover:scale-[1.03]"
                fallbackIcon={
                    <div className="grid size-full place-items-center text-zinc-400/70 dark:text-zinc-600">
                        <Film className="size-5" />
                    </div>
                }
            />
        </div>
    );
}

function CanvasProjectCardCover({ items }: { items: CanvasCardCoverItem[] }) {
    if (items.length === 0) {
        return (
            <div
                data-canvas-card-cover="empty"
                className="relative flex size-full items-center justify-center overflow-hidden bg-zinc-200/60 dark:bg-zinc-900/80"
            >
                <div
                    aria-hidden="true"
                    className="pointer-events-none absolute inset-0 text-zinc-400/40 dark:text-zinc-500/20"
                    style={{
                        backgroundImage: "radial-gradient(circle, currentColor 1px, transparent 1px)",
                        backgroundSize: "14px 14px",
                    }}
                />
                <span className="relative mb-5 grid size-10 place-items-center rounded-xl border border-zinc-300/75 bg-white/65 text-zinc-400 dark:border-white/10 dark:bg-white/[0.06] dark:text-zinc-500">
                    <LayoutGrid className="size-4" />
                </span>
            </div>
        );
    }

    if (items.length === 1) {
        const single = items[0]!;
        return (
            <div data-canvas-card-cover="single" className="size-full overflow-hidden">
                {single.isVideo ? (
                    <CanvasVideoCoverTile item={single} className="size-full" />
                ) : (
                    <CanvasImageCoverTile item={single} className="size-full" />
                )}
            </div>
        );
    }

    const gridClass = items.length === 2 ? "grid-cols-2 grid-rows-1" : "grid-cols-2 grid-rows-2";
    return (
        <div
            data-canvas-card-cover="collage"
            data-cover-count={items.length}
            className={`grid size-full gap-0.5 overflow-hidden bg-zinc-300/60 dark:bg-black/40 ${gridClass}`}
        >
            {items.map((item, index) => {
                const spanClass = items.length === 3 && index === 0 ? "row-span-2" : "";
                return item.isVideo ? (
                    <CanvasVideoCoverTile key={item.key} item={item} className={spanClass} />
                ) : (
                    <CanvasImageCoverTile key={item.key} item={item} className={spanClass} />
                );
            })}
        </div>
    );
}

const OVERLAY_ICON_BUTTON_CLASS =
    "inline-flex size-7 items-center justify-center rounded-full text-white/90 transition hover:bg-white/20 hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white/60 disabled:cursor-not-allowed disabled:opacity-50";

export function CanvasProjectCard({
    project,
    remote = false,
    pending = false,
    onDuplicated,
}: {
    project: CanvasLibrarySummary;
    remote?: boolean;
    pending?: boolean;
    onDuplicated?: () => void;
}) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const navigate = useNavigate();
    const user = useUserStore((state) => state.user);
    const [duplicating, setDuplicating] = useState(false);
    const [exporting, setExporting] = useState(false);
    const renameProject = useCanvasStore((state) => state.renameProject);
    const selectedIds = useCanvasUiStore((state) => state.selectedProjectIds);
    const editingId = useCanvasUiStore((state) => state.editingProjectId);
    const editingTitle = useCanvasUiStore((state) => state.editingProjectTitle);
    const startEditing = useCanvasUiStore((state) => state.startEditingProject);
    const setEditingTitle = useCanvasUiStore((state) => state.setEditingProjectTitle);
    const stopEditing = useCanvasUiStore((state) => state.stopEditingProject);
    const toggleSelected = useCanvasUiStore((state) => state.toggleSelectedProjectId);
    const setDeleteIds = useCanvasUiStore((state) => state.setDeleteProjectIds);
    const editing = editingId === project.id;
    const selected = selectedIds.includes(project.id);
    const coverItems = useMemo(() => extractProjectCoverItems(project), [project]);
    const overlayPinned = editing || duplicating || exporting;
    const updatedLabel = useMemo(
        () => new Date(project.updatedAt).toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" }),
        [project.updatedAt],
    );

    const open = () => {
        if (!user) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            return;
        }
        navigate(`/canvas/${project.id}`);
    };
    const saveTitle = async () => {
        const nextTitle = editingTitle.trim();
        stopEditing();
        if (!nextTitle || nextTitle === project.title) return;
        // 先写入本地文档，再通过同步队列提交云端，避免绕过 IndexedDB 直接改远端。
        if (!useCanvasStore.getState().projects.some((item) => item.id === project.id)) {
            await loadCanvasProjectForEditing(project.id);
        }
        renameProject(project.id, nextTitle);
        try {
            await flushCanvasStorePersistence();
        } catch (error) {
            message.error(error instanceof Error ? "本地保存失败：" + error.message : "本地保存失败，请重试");
            return;
        }
        if (!user) return;
        try {
            await saveRemoteUserDataNow(project.id);
            await queryClient.invalidateQueries({ queryKey: ["canvas-library", user.id] });
        } catch (error) {
            message.warning(localSavedRemotePendingMessage("已在本地重命名，待同步", error));
        }
    };
    const handleDuplicate = async () => {
        if (duplicating) return;
        if (!user) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            return;
        }
        if (pending || !remote) {
            message.warning("该画布尚未同步到云端，暂不支持复制");
            return;
        }
        setDuplicating(true);
        try {
            const created = await duplicateCanvasProject(project.id);
            await queryClient.invalidateQueries({ queryKey: ["canvas-library", user.id] });
            onDuplicated?.();
            message.success(`已复制画布「${created.title}」`);
        } catch (error) {
            const errMsg = formatCanvasHistoryError(error, "复制画布失败，请稍后重试");
            if (errMsg) message.error(errMsg);
        } finally {
            setDuplicating(false);
        }
    };
    const handleExport = async () => {
        if (exporting) return;
        setExporting(true);
        try {
            const loaded = await loadCanvasProjectForEditing(project.id);
            if (!loaded) {
                message.error("导出画布失败：未找到画布内容");
                return;
            }
            await exportCanvasProjects([loaded], project.title || "没烦恼创作");
        } catch (error) {
            message.error(error instanceof Error && error.message.trim() ? `导出画布失败：${error.message.trim()}` : "导出画布失败，请稍后重试");
        } finally {
            setExporting(false);
        }
    };

    return (
        <article
            className={`group relative h-40 cursor-pointer overflow-hidden rounded-2xl border bg-zinc-100 transition dark:bg-zinc-900 ${
                selected
                    ? "border-zinc-900 ring-2 ring-zinc-900/20 dark:border-white dark:ring-white/25"
                    : "border-zinc-200/80 hover:border-zinc-300 dark:border-white/10 dark:hover:border-white/20"
            }`}
            onClick={() => !editing && open()}
        >
            <CanvasProjectCardCover items={coverItems} />

            {/* 左上角选择框：选中常驻，未选时悬停或聚焦柔和显现 */}
            <label
                onClick={(event) => event.stopPropagation()}
                className={`absolute left-2.5 top-2.5 z-20 inline-flex size-6 cursor-pointer items-center justify-center rounded-md bg-black/35 backdrop-blur-sm transition-opacity duration-200 ${
                    selected ? "opacity-100" : "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100"
                }`}
            >
                <input
                    type="checkbox"
                    checked={selected}
                    onChange={(event) => toggleSelected(project.id, event.target.checked)}
                    className="size-3.5 cursor-pointer accent-white"
                    aria-label={`选择 ${project.title}`}
                />
            </label>

            {pending ? (
                <span className="pointer-events-none absolute right-2.5 top-2.5 z-20 rounded-full bg-amber-500/90 px-2 py-0.5 text-[10px] font-medium text-white shadow-sm backdrop-blur-sm">
                    待同步
                </span>
            ) : null}

            {/* 底部常驻柔和黑色微渐变：保证白底/深底封面均清晰托起画布标题 */}
            <div
                aria-hidden="true"
                className="pointer-events-none absolute inset-x-0 bottom-0 z-10 h-16 rounded-b-[inherit]"
                style={{
                    background: "linear-gradient(to top, rgba(0, 0, 0, 0.72) 0%, rgba(0, 0, 0, 0.30) 56%, rgba(0, 0, 0, 0) 100%)",
                }}
            />

            {/* 底部悬停加深黑色渐变层：与图片节点风格一致，悬停或操作/编辑态柔和浮现完整信息与操作按钮 */}
            <div
                aria-hidden="true"
                className={`pointer-events-none absolute inset-x-0 bottom-0 z-10 h-24 rounded-b-[inherit] transition-opacity duration-200 motion-reduce:transition-none ${
                    overlayPinned ? "opacity-100" : "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100"
                }`}
                style={{
                    background: "linear-gradient(to top, rgba(0, 0, 0, 0.88) 0%, rgba(0, 0, 0, 0.54) 58%, rgba(0, 0, 0, 0) 100%)",
                }}
            />

            {/* 底部信息与操作叠加层 */}
            <div
                data-canvas-card-bottom-overlay
                className="absolute inset-x-0 bottom-0 z-20 flex flex-col gap-1.5 px-3.5 pb-3 pt-8 text-white"
                style={{ textShadow: "0 1px 2px rgba(0, 0, 0, 0.55)" }}
            >
                <div className="flex min-w-0 items-center gap-2">
                    {editing ? (
                        <input
                            type="text"
                            value={editingTitle}
                            autoFocus
                            maxLength={80}
                            aria-label="编辑画布名称"
                            onClick={(event) => event.stopPropagation()}
                            onChange={(event) => setEditingTitle(event.target.value)}
                            onKeyDown={(event) => {
                                if (event.key === "Enter") void saveTitle();
                                if (event.key === "Escape") stopEditing();
                            }}
                            className="h-7 min-w-0 flex-1 rounded-md border border-white/30 bg-black/45 px-2 text-sm font-medium text-white outline-none backdrop-blur-sm placeholder:text-white/50 focus:border-white/70"
                        />
                    ) : (
                        <button
                            type="button"
                            className="min-w-0 flex-1 cursor-pointer truncate text-left"
                            onClick={(event) => {
                                event.stopPropagation();
                                open();
                            }}
                        >
                            <h2 className="truncate text-sm font-semibold leading-snug text-white">{project.title}</h2>
                        </button>
                    )}
                </div>

                <div
                    data-canvas-card-hover-meta
                    className={`flex items-center justify-between gap-2 transition-all duration-200 motion-reduce:transition-none ${
                        overlayPinned
                            ? "translate-y-0 opacity-100"
                            : "translate-y-1 opacity-0 group-hover:translate-y-0 group-hover:opacity-100 group-focus-within:translate-y-0 group-focus-within:opacity-100"
                    }`}
                >
                    <p className="min-w-0 truncate text-[11px] font-medium tabular-nums text-white/80">
                        <span>{project.nodeCount} 个节点</span>
                        <span className="mx-1.5 opacity-60">·</span>
                        <span>更新于 {updatedLabel}</span>
                    </p>
                    <div className="flex shrink-0 items-center gap-0.5" onClick={(event) => event.stopPropagation()}>
                        {editing ? (
                            <>
                                <button
                                    type="button"
                                    className={OVERLAY_ICON_BUTTON_CLASS}
                                    onClick={() => void saveTitle()}
                                    aria-label="保存名称"
                                    title="保存名称"
                                >
                                    <Check className="size-3.5" />
                                </button>
                                <button
                                    type="button"
                                    className={OVERLAY_ICON_BUTTON_CLASS}
                                    onClick={stopEditing}
                                    aria-label="取消重命名"
                                    title="取消重命名"
                                >
                                    <X className="size-3.5" />
                                </button>
                            </>
                        ) : (
                            <>
                                <button
                                    type="button"
                                    disabled={duplicating}
                                    className={OVERLAY_ICON_BUTTON_CLASS}
                                    onClick={() => void handleDuplicate()}
                                    aria-label="复制画布"
                                    title="复制画布"
                                >
                                    {duplicating ? <Loader2 className="size-3.5 animate-spin" /> : <Copy className="size-3.5" />}
                                </button>
                                <button
                                    type="button"
                                    disabled={exporting}
                                    className={OVERLAY_ICON_BUTTON_CLASS}
                                    onClick={() => void handleExport()}
                                    aria-label="导出"
                                    title="导出"
                                >
                                    {exporting ? <Loader2 className="size-3.5 animate-spin" /> : <Download className="size-3.5" />}
                                </button>
                                <button
                                    type="button"
                                    className={OVERLAY_ICON_BUTTON_CLASS}
                                    onClick={() => startEditing(project.id, project.title)}
                                    aria-label="重命名"
                                    title="重命名"
                                >
                                    <Pencil className="size-3.5" />
                                </button>
                                <button
                                    type="button"
                                    className={`${OVERLAY_ICON_BUTTON_CLASS} hover:bg-red-500/35 hover:text-red-200`}
                                    onClick={() => setDeleteIds([project.id])}
                                    aria-label="删除"
                                    title="删除"
                                >
                                    <Trash2 className="size-3.5" />
                                </button>
                            </>
                        )}
                    </div>
                </div>
            </div>
        </article>
    );
}
