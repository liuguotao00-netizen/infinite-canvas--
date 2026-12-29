import { useEffect, useMemo, useRef, useState } from "react";
import { keepPreviousData, useInfiniteQuery } from "@tanstack/react-query";
import { App, Button, Input } from "antd";
import { PersonStanding, RotateCcw, Search, X } from "lucide-react";

import {
    copyPoseLibraryItems,
    fetchPoseLibraryCatalog,
    POSE_LIBRARY_MAX_USE,
    poseLibraryFileUrl,
} from "@/shared/api/pose-library";
import { resourceFileUrl, resourceStorageKey } from "@/shared/api/resources";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { InsertAssetPayload } from "@/shared/types/canvas";
import type { PoseLibraryItem, PoseLibraryPose } from "@/shared/types/pose-library";
import {
    PoseCard,
    PoseFacetGroup,
    PosePreviewLightbox,
    PoseThumbImage,
    type PickedPose,
} from "./canvas-pose-library-views";

const PAGE_SIZE = 24;
const ALL = "";
const SKELETON_COUNT = 12;

type CanvasPoseLibraryModalProps = {
    open: boolean;
    onClose: () => void;
    onInsert: (payloads: InsertAssetPayload[]) => Promise<unknown> | void;
};

function useDebouncedValue<T>(value: T, delayMs: number): T {
    const [debounced, setDebounced] = useState(value);
    useEffect(() => {
        const timer = window.setTimeout(() => setDebounced(value), delayMs);
        return () => window.clearTimeout(timer);
    }, [delayMs, value]);
    return debounced;
}

/**
 * 画布姿势参考库弹窗：
 * - 分页懒加载站点同步就绪的姿势参考目录，支持体系/分类逐级收窄、250ms 防抖搜索与视角筛选；
 * - 支持同组多视角切换、高清原图预览与最多 6 张多选；
 * - 插入前调用后端复制到当前用户独立个人资源，随后走画布统一节点插入管道。
 */
export function CanvasPoseLibraryModal({ open, onClose, onInsert }: CanvasPoseLibraryModalProps) {
    const { message } = App.useApp();
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isDark = colorTheme === "dark";
    const user = useUserStore((state) => state.user);
    const isAdmin = user?.role === "admin";
    const userId = user?.id;

    const [keyword, setKeyword] = useState("");
    const [system, setSystem] = useState(ALL);
    const [category, setCategory] = useState(ALL);
    const [angle, setAngle] = useState(ALL);
    const [picked, setPicked] = useState<Map<string, PickedPose>>(() => new Map());
    const [shownAngles, setShownAngles] = useState<Record<string, string>>({});
    const [preview, setPreview] = useState<PickedPose | null>(null);
    const [inserting, setInserting] = useState(false);

    const debouncedKeyword = useDebouncedValue(keyword.trim(), 250);
    const bodyRef = useRef<HTMLDivElement>(null);
    const sentinelRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        if (open) return;
        setPicked(new Map());
        setPreview(null);
    }, [open]);

    useEffect(() => {
        if (!open) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            event.stopPropagation();
            if (preview) {
                setPreview(null);
                return;
            }
            if (!inserting) onClose();
        };
        window.addEventListener("keydown", onKeyDown, true);
        return () => window.removeEventListener("keydown", onKeyDown, true);
    }, [inserting, onClose, open, preview]);

    const query = useInfiniteQuery({
        queryKey: ["pose-library", userId, debouncedKeyword, system, category, angle],
        initialPageParam: 1,
        queryFn: ({ pageParam, signal }) =>
            fetchPoseLibraryCatalog(
                {
                    keyword: debouncedKeyword || undefined,
                    system: system || undefined,
                    category: category || undefined,
                    angle: angle || undefined,
                    page: pageParam,
                    pageSize: PAGE_SIZE,
                },
                signal,
            ),
        getNextPageParam: (last) => (last.page * last.pageSize < last.total ? last.page + 1 : undefined),
        placeholderData: keepPreviousData,
        enabled: open,
    });

    const firstPage = query.data?.pages[0];
    const poses = useMemo(() => query.data?.pages.flatMap((page) => page.poses) ?? [], [query.data]);
    const facets = firstPage?.facets;
    const systemTotal = facets?.systems.reduce((sum, item) => sum + item.count, 0) ?? 0;
    const filtered = Boolean(debouncedKeyword || system || category || angle);
    const libraryEmpty = Boolean(
        firstPage && !query.isPlaceholderData && !filtered && systemTotal === 0 && firstPage.total === 0,
    );

    useEffect(() => {
        if (bodyRef.current) bodyRef.current.scrollTop = 0;
    }, [debouncedKeyword, system, category, angle]);

    useEffect(() => {
        const sentinel = sentinelRef.current;
        if (!sentinel || !query.hasNextPage || typeof IntersectionObserver === "undefined") return;
        const observer = new IntersectionObserver(
            (entries) => {
                if (entries.some((entry) => entry.isIntersecting) && !query.isFetchingNextPage) {
                    void query.fetchNextPage();
                }
            },
            { root: bodyRef.current, rootMargin: "420px" },
        );
        observer.observe(sentinel);
        return () => observer.disconnect();
    }, [poses.length, query.fetchNextPage, query.hasNextPage, query.isFetchingNextPage]);

    const resetFilters = () => {
        setKeyword("");
        setSystem(ALL);
        setCategory(ALL);
        setAngle(ALL);
    };

    const resolveShownItem = (pose: PoseLibraryPose) => {
        const preferred = shownAngles[pose.key] || angle;
        return pose.items.find((item) => item.angle === preferred) ?? pose.items[0];
    };

    const handleShowAngle = (pose: PoseLibraryPose, item: PoseLibraryItem) => {
        setShownAngles((current) => ({ ...current, [pose.key]: item.angle }));
    };

    const handleTogglePick = (pose: PoseLibraryPose, item: PoseLibraryItem) => {
        setPicked((current) => {
            const next = new Map(current);
            if (next.has(item.id)) {
                next.delete(item.id);
                return next;
            }
            if (next.size >= POSE_LIBRARY_MAX_USE) {
                message.warning(`一次最多选择 ${POSE_LIBRARY_MAX_USE} 张姿势图`);
                return current;
            }
            next.set(item.id, { item, pose });
            return next;
        });
    };

    const handleInsert = async () => {
        const selection = Array.from(picked.values());
        if (!selection.length || inserting) return;
        setInserting(true);
        let payloads: InsertAssetPayload[];
        try {
            const copied = await copyPoseLibraryItems(selection.map(({ item }) => item.id));
            payloads = copied.items.map((copy) => ({
                kind: "image",
                dataUrl: copy.resource.url || resourceFileUrl(copy.resource.id),
                storageKey: copy.resource.storageKey || resourceStorageKey(copy.resource.id),
                width: copy.resource.width,
                height: copy.resource.height,
                bytes: copy.resource.size,
                mimeType: copy.resource.mimeType,
                title: `姿势参考·${copy.name}·${copy.angle}`,
                source: "library",
            }));
        } catch (error) {
            message.error(error instanceof Error ? error.message : "姿势图复制失败");
            setInserting(false);
            return;
        }
        try {
            await onInsert(payloads);
            setPicked(new Map());
            onClose();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "姿势图插入画布失败");
        } finally {
            setInserting(false);
        }
    };

    if (!open) return null;

    const selection = Array.from(picked.values());
    const scopeLabel = [system || "全部姿势", category].filter(Boolean).join(" · ");
    const angleOptions = [{ value: ALL, label: "全部视角" }, ...(facets?.angles ?? []).map((item) => ({ value: item.name, label: item.name }))];
    const borderColor = theme.toolbar.border;
    const subtleBg = isDark ? "rgba(255, 255, 255, 0.04)" : "rgba(15, 23, 42, 0.03)";
    const activeBg = isDark ? "rgba(255, 255, 255, 0.11)" : "rgba(15, 23, 42, 0.08)";
    const viewColors = {
        borderColor,
        cardBg: theme.node.fill,
        panelBg: theme.toolbar.panel,
        activeBg,
        textColor: theme.node.text,
        mutedColor: theme.node.muted,
        activeStroke: theme.node.activeStroke,
        panelColor: theme.node.panel,
    };

    return (
        <div
            className="fixed inset-0 z-50 flex items-center justify-center p-4 backdrop-blur-xs"
            style={{
                background: isDark
                    ? `color-mix(in srgb, ${theme.canvas.background} 72%, transparent)`
                    : `color-mix(in srgb, ${theme.node.activeStroke} 42%, transparent)`,
            }}
            data-canvas-no-zoom
            onMouseDown={(event) => {
                if (event.target === event.currentTarget && !inserting) onClose();
            }}
        >
            <div
                role="dialog"
                aria-modal="true"
                aria-label="姿势参考库"
                className={`flex h-[84vh] w-full max-w-[1160px] flex-col overflow-hidden rounded-2xl border ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={{
                    ...canvasGlassPanelSurface(colorTheme),
                    background: theme.toolbar.panel,
                    borderColor,
                    color: theme.node.text,
                }}
            >
                <header className="flex shrink-0 items-center justify-between gap-3 border-b px-4 py-3" style={{ borderColor }}>
                    <div className="flex min-w-0 items-center gap-2.5">
                        <span
                            className="grid size-8 shrink-0 place-items-center rounded-lg border"
                            style={{ borderColor, background: subtleBg, color: theme.node.text }}
                            aria-hidden="true"
                        >
                            <PersonStanding className="size-4" strokeWidth={1.8} />
                        </span>
                        <div className="min-w-0">
                            <h2 className="m-0 text-[13px] font-semibold leading-5" style={{ color: theme.node.text }}>
                                姿势参考库
                            </h2>
                            <p className="m-0 truncate text-[12px] leading-4" style={{ color: theme.node.muted }}>
                                挑选动作参考图插入画布，连到生图节点后人物可按姿势构图生成
                            </p>
                        </div>
                    </div>

                    <div className="flex items-center gap-2">
                        {libraryEmpty ? null : (
                            <Input
                                allowClear
                                size="middle"
                                className="w-[240px]"
                                prefix={<Search className="size-3.5" style={{ color: theme.node.muted }} />}
                                value={keyword}
                                placeholder="搜索姿势名称、分类或编号"
                                aria-label="搜索姿势"
                                onChange={(event) => setKeyword(event.target.value)}
                            />
                        )}
                        <button
                            type="button"
                            aria-label="关闭姿势参考库"
                            disabled={inserting}
                            onClick={onClose}
                            className="grid size-8 cursor-pointer place-items-center rounded-lg transition-opacity hover:opacity-75 disabled:cursor-not-allowed disabled:opacity-40"
                            style={{ color: theme.node.muted }}
                        >
                            <X className="size-4" />
                        </button>
                    </div>
                </header>

                <div className="flex min-h-0 flex-1">
                    {libraryEmpty ? null : (
                        <nav
                            aria-label="姿势筛选"
                            className="flex w-[208px] shrink-0 flex-col gap-4 overflow-y-auto border-r p-3"
                            style={{ borderColor, background: subtleBg }}
                        >
                            <PoseFacetGroup
                                label="体系"
                                allLabel="全部姿势"
                                allCount={systemTotal}
                                facets={facets?.systems}
                                value={system}
                                activeBg={activeBg}
                                textColor={theme.node.text}
                                mutedColor={theme.node.muted}
                                onChange={(next) => {
                                    setSystem(next);
                                    setCategory(ALL);
                                }}
                            />
                            <PoseFacetGroup
                                label="分类"
                                allLabel="全部分类"
                                facets={facets?.categories}
                                value={category}
                                activeBg={activeBg}
                                textColor={theme.node.text}
                                mutedColor={theme.node.muted}
                                onChange={setCategory}
                            />
                        </nav>
                    )}

                    <section className="flex min-w-0 flex-1 flex-col">
                        {libraryEmpty ? null : (
                            <div
                                className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5"
                                style={{ borderColor }}
                            >
                                <div className="flex min-w-0 items-center gap-2 text-[12px] leading-4">
                                    <span className="truncate font-medium" style={{ color: theme.node.text }}>
                                        {scopeLabel}
                                    </span>
                                    {firstPage ? (
                                        <span className="shrink-0 tabular-nums" style={{ color: theme.node.muted }}>
                                            {firstPage.total} 个姿势
                                        </span>
                                    ) : null}
                                    {filtered ? (
                                        <button
                                            type="button"
                                            onClick={resetFilters}
                                            className="inline-flex cursor-pointer items-center gap-1 rounded-md px-1.5 py-0.5 text-[12px] transition-opacity hover:opacity-75"
                                            style={{ color: theme.node.activeStroke }}
                                        >
                                            <RotateCcw className="size-3" />
                                            清除筛选
                                        </button>
                                    ) : null}
                                </div>

                                {facets?.angles.length ? (
                                    <div role="group" aria-label="视角筛选" className="flex max-w-full flex-wrap items-center gap-1">
                                        {angleOptions.map((option) => {
                                            const active = angle === option.value;
                                            return (
                                                <button
                                                    key={option.value || "__all__"}
                                                    type="button"
                                                    aria-pressed={active}
                                                    onClick={() => setAngle(option.value)}
                                                    className="cursor-pointer rounded-md px-2 py-1 text-[12px] leading-4 transition-colors"
                                                    style={{
                                                        background: active ? activeBg : "transparent",
                                                        color: active ? theme.node.text : theme.node.muted,
                                                        fontWeight: active ? 500 : 400,
                                                    }}
                                                >
                                                    {option.label}
                                                </button>
                                            );
                                        })}
                                    </div>
                                ) : null}
                            </div>
                        )}

                        <div ref={bodyRef} className="min-h-0 flex-1 overflow-y-auto p-4" data-canvas-wheel-scroll>
                            {query.isError && !poses.length ? (
                                <div className="flex h-full flex-col items-center justify-center gap-2 text-center">
                                    <p className="m-0 text-[13px] font-medium" style={{ color: theme.node.text }}>
                                        姿势库读取失败
                                    </p>
                                    <p className="m-0 text-[12px]" style={{ color: theme.node.muted }}>
                                        {query.error instanceof Error ? query.error.message : "请稍后重试"}
                                    </p>
                                    <Button size="small" onClick={() => void query.refetch()}>
                                        重新加载
                                    </Button>
                                </div>
                            ) : query.isPending ? (
                                <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4" aria-busy="true" aria-label="正在读取姿势库">
                                    {Array.from({ length: SKELETON_COUNT }, (_, idx) => (
                                        <div key={idx} className="overflow-hidden rounded-xl border" style={{ borderColor, background: subtleBg }}>
                                            <div className="aspect-[3/4] animate-pulse" style={{ background: activeBg }} />
                                            <div className="space-y-1.5 p-2.5">
                                                <div className="h-3.5 w-3/4 rounded" style={{ background: activeBg }} />
                                                <div className="h-3 w-1/2 rounded" style={{ background: activeBg }} />
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            ) : libraryEmpty ? (
                                <div className="flex h-full flex-col items-center justify-center gap-3 text-center">
                                    <span
                                        className="grid size-12 place-items-center rounded-2xl border"
                                        style={{ borderColor, background: subtleBg, color: theme.node.muted }}
                                    >
                                        <PersonStanding className="size-5" />
                                    </span>
                                    <div className="space-y-1">
                                        <p className="m-0 text-[13px] font-medium" style={{ color: theme.node.text }}>
                                            姿势参考库还没有内容
                                        </p>
                                        <p className="m-0 text-[12px]" style={{ color: theme.node.muted }}>
                                            {isAdmin
                                                ? "在后台「姿势库」导入姿势包并同步图片后，即可在画布中直接选用。"
                                                : "站点管理员导入姿势参考后，即可在这里挑选使用。"}
                                        </p>
                                    </div>
                                    {isAdmin ? (
                                        <Button type="primary" size="small" href="/admin/pose-library" target="_blank" rel="noopener noreferrer">
                                            前往后台导入管理
                                        </Button>
                                    ) : null}
                                </div>
                            ) : !poses.length ? (
                                <div className="flex h-full flex-col items-center justify-center gap-2 text-center">
                                    <p className="m-0 text-[13px] font-medium" style={{ color: theme.node.text }}>
                                        没有找到匹配的姿势
                                    </p>
                                    <p className="m-0 text-[12px]" style={{ color: theme.node.muted }}>
                                        {debouncedKeyword ? `未匹配到与「${debouncedKeyword}」相关的姿势` : "当前筛选条件下暂无结果"}
                                    </p>
                                    {filtered ? (
                                        <Button size="small" onClick={resetFilters}>
                                            清除筛选
                                        </Button>
                                    ) : null}
                                </div>
                            ) : (
                                <>
                                    <div
                                        className="grid grid-cols-2 gap-3 transition-opacity sm:grid-cols-3 lg:grid-cols-4"
                                        style={{ opacity: query.isPlaceholderData ? 0.55 : 1 }}
                                    >
                                        {poses.map((pose) => {
                                            const item = resolveShownItem(pose);
                                            if (!item) return null;
                                            return (
                                                <PoseCard
                                                    key={pose.key}
                                                    pose={pose}
                                                    item={item}
                                                    picked={picked}
                                                    colors={viewColors}
                                                    onToggle={handleTogglePick}
                                                    onShowAngle={handleShowAngle}
                                                    onPreview={(nextItem) => setPreview({ pose, item: nextItem })}
                                                />
                                            );
                                        })}
                                    </div>
                                    <div ref={sentinelRef} className="py-4 text-center text-[12px]" style={{ color: theme.node.muted }}>
                                        {query.isFetchingNextPage
                                            ? "正在加载更多姿势…"
                                            : !query.hasNextPage && poses.length > PAGE_SIZE
                                              ? `已显示全部 ${firstPage?.total ?? poses.length} 个姿势`
                                              : null}
                                    </div>
                                </>
                            )}
                        </div>
                    </section>
                </div>

                <footer className="flex shrink-0 items-center justify-between gap-3 border-t px-4 py-2.5" style={{ borderColor }}>
                    <div className="flex min-w-0 flex-1 items-center gap-2 overflow-x-auto" aria-label="已选姿势">
                        {selection.length ? (
                            selection.map(({ item, pose }) => (
                                <button
                                    key={item.id}
                                    type="button"
                                    title={`移除 ${pose.name}（${item.angle}）`}
                                    aria-label={`移除 ${pose.name} ${item.angle}`}
                                    onClick={() => handleTogglePick(pose, item)}
                                    className="group relative size-9 shrink-0 cursor-pointer overflow-hidden rounded-lg border"
                                    style={{ borderColor, background: theme.node.fill }}
                                >
                                    <PoseThumbImage src={poseLibraryFileUrl(item.id, "thumb", item.version)} alt="" />
                                    <span
                                        className="absolute inset-0 grid place-items-center opacity-0 transition-opacity group-hover:opacity-100"
                                        style={{ background: "rgba(0, 0, 0, 0.45)", color: "#ffffff" }}
                                    >
                                        <X className="size-3.5" />
                                    </span>
                                </button>
                            ))
                        ) : (
                            <span className="truncate text-[12px]" style={{ color: theme.node.muted }}>
                                点击卡片选择姿势，支持底部切换视角多选，单次最多 {POSE_LIBRARY_MAX_USE} 张
                            </span>
                        )}
                    </div>

                    <div className="flex shrink-0 items-center gap-2">
                        <span className="text-[12px] tabular-nums" style={{ color: theme.node.muted }}>
                            已选 <strong style={{ color: theme.node.text }}>{selection.length}</strong> / {POSE_LIBRARY_MAX_USE}
                        </span>
                        {selection.length ? (
                            <Button size="small" type="text" disabled={inserting} onClick={() => setPicked(new Map())}>
                                清空
                            </Button>
                        ) : null}
                        <Button
                            type="primary"
                            size="middle"
                            loading={inserting}
                            disabled={!selection.length}
                            onClick={() => void handleInsert()}
                        >
                            插入画布（{selection.length}）
                        </Button>
                    </div>
                </footer>
            </div>

            {preview ? (
                <PosePreviewLightbox
                    preview={preview}
                    picked={picked}
                    colorTheme={colorTheme}
                    backdropBackground={
                        isDark
                            ? `color-mix(in srgb, ${theme.canvas.background} 82%, transparent)`
                            : `color-mix(in srgb, ${theme.node.activeStroke} 52%, transparent)`
                    }
                    colors={viewColors}
                    onChangePreview={setPreview}
                    onToggle={handleTogglePick}
                    onClose={() => setPreview(null)}
                />
            ) : null}
        </div>
    );
}
