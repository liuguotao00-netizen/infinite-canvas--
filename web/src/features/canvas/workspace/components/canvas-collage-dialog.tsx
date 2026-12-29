import { useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type WheelEvent as ReactWheelEvent } from "react";
import { Slider, Tooltip } from "antd";
import { GripVertical, Grid2x2, Loader2, RotateCcw, Shuffle, X } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import {
    clampCollageOffset,
    COLLAGE_ASPECT_OPTIONS,
    COLLAGE_BACKGROUNDS,
    computeCollagePlan,
    createInitialCollageSlots,
    getCollageLayoutsForCount,
    isStitchLayout,
    MAX_COLLAGE_ZOOM,
    MIN_COLLAGE_ZOOM,
    resetCollageSlots,
    shuffleCollageSlots,
    swapCollageSlots,
    zoomCollageSlot,
    type CanvasCollageImageItem,
    type CollageAspectRatio,
    type CollageBackgroundId,
    type CollageCanvasPlan,
    type CollageLayoutPreset,
    type CollageSlotState,
} from "../../media/domain/image-collage";

type CanvasCollageRenderers = {
    resolveItemUrl: (item: CanvasCollageImageItem) => Promise<string>;
    loadImage: (url: string) => Promise<HTMLImageElement>;
    renderToBlob: (
        plan: CollageCanvasPlan,
        slots: readonly CollageSlotState[],
        imagesById: ReadonlyMap<string, HTMLImageElement>,
        options: { background: CollageBackgroundId; radius: number },
    ) => Promise<Blob>;
};

type CanvasCollageDialogProps = {
    open: boolean;
    items: CanvasCollageImageItem[];
    /** 由画布唯一组合根注入拼图图片加载与离屏编码端口，保持 UI 层零适配器耦合。 */
    renderers?: CanvasCollageRenderers;
    onClose: () => void;
    onConfirmCollage: (blob: Blob, width: number, height: number) => void | Promise<void>;
    onSubmittingChange?: (submitting: boolean) => void;
};

type SlotDragSession = {
    slotIndex: number;
    pointerId: number;
    startX: number;
    startY: number;
    startOffsetX: number;
    startOffsetY: number;
    slotWidth: number;
    slotHeight: number;
};

const EXPORT_BASE_WIDTH = 2048;
const PREVIEW_BASE_WIDTH = 680;
const UUID_FILE_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}(?:\.[a-z0-9]+)?$/i;

function readableSlotTitle(title: string | undefined, index: number) {
    const trimmed = (title || "").trim();
    if (trimmed && !UUID_FILE_PATTERN.test(trimmed)) return trimmed;
    return `图 ${index + 1}`;
}

/** 根据版式归一化坐标或拼接方向实时绘制微型几何缩略图。 */
function CollageLayoutThumb({ preset }: { preset: CollageLayoutPreset }) {
    const W = 34;
    const H = 24;
    const pad = 2;
    const gap = 2;
    const innerW = W - pad * 2;
    const innerH = H - pad * 2;

    const rects =
        preset.kind === "stitch-vertical"
            ? [0, 1, 2, 3].map((i) => ({ x: 0, y: i * 0.25, width: 1, height: 0.25 }))
            : preset.kind === "stitch-horizontal"
              ? [0, 1, 2, 3].map((i) => ({ x: i * 0.25, y: 0, width: 0.25, height: 1 }))
              : preset.rects || [];

    return (
        <svg width={W} height={H} viewBox={`0 0 ${W} ${H}`} aria-hidden="true" className="shrink-0">
            {rects.map((rect, idx) => {
                const x = pad + rect.x * innerW + gap / 2;
                const y = pad + rect.y * innerH + gap / 2;
                const width = Math.max(2, rect.width * innerW - gap);
                const height = Math.max(2, rect.height * innerH - gap);
                return (
                    <rect
                        key={idx}
                        x={x}
                        y={y}
                        width={width}
                        height={height}
                        rx={1.5}
                        fill="currentColor"
                        opacity={0.75}
                    />
                );
            })}
        </svg>
    );
}

/** 多版式拼图工作室（纯表现交互层：几何计算归 domain/image-collage，离屏编码由组合根经 renderers 注入）。 */
export function CanvasCollageDialog({
    open,
    items,
    renderers,
    onClose,
    onConfirmCollage,
    onSubmittingChange,
}: CanvasCollageDialogProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const isDark = colorTheme === "dark";
    const theme = canvasThemes[colorTheme];
    const layouts = useMemo(() => getCollageLayoutsForCount(items.length), [items.length]);
    const itemsSignature = useMemo(() => items.map((item) => item.id).join("|"), [items]);

    const [layoutId, setLayoutId] = useState<string>(() => layouts[0]?.id ?? "stitch-vertical");
    const [aspectRatio, setAspectRatio] = useState<CollageAspectRatio>("1:1");
    const [padding, setPadding] = useState<number>(16);
    const [gap, setGap] = useState<number>(10);
    const [radius, setRadius] = useState<number>(10);
    const [background, setBackground] = useState<CollageBackgroundId>("white");
    const [slots, setSlots] = useState<CollageSlotState[]>(() => createInitialCollageSlots(items));
    const [selectedSlotIndex, setSelectedSlotIndex] = useState<number>(0);
    const [swapSourceIndex, setSwapSourceIndex] = useState<number | null>(null);
    const [swapTargetIndex, setSwapTargetIndex] = useState<number | null>(null);
    const [resolvedUrls, setResolvedUrls] = useState<Record<string, string>>({});
    const [naturalSizes, setNaturalSizes] = useState<Record<string, { width: number; height: number }>>({});
    const [loadedImages, setLoadedImages] = useState<Map<string, HTMLImageElement>>(() => new Map());
    const [loadingImages, setLoadingImages] = useState(false);
    const [submitting, setSubmitting] = useState(false);
    const [errorMessage, setErrorMessage] = useState<string | null>(null);

    const dragRef = useRef<SlotDragSession | null>(null);
    const activeLayout: CollageLayoutPreset = useMemo(
        () => layouts.find((item) => item.id === layoutId) ?? layouts[0]!,
        [layoutId, layouts],
    );
    const stitchMode = isStitchLayout(activeLayout);

    useEffect(() => {
        if (open && items.length < 2) {
            onClose();
        }
    }, [items.length, onClose, open]);

    useEffect(() => {
        if (!open) return;
        setSlots(createInitialCollageSlots(items));
        setSelectedSlotIndex(0);
        setSwapSourceIndex(null);
        setSwapTargetIndex(null);
        setLayoutId((prev) => (layouts.some((item) => item.id === prev) ? prev : layouts[0]?.id ?? "stitch-vertical"));
    }, [itemsSignature, open, layouts]);

    useEffect(() => {
        if (!open || items.length < 2 || !renderers) return;
        let cancelled = false;
        setLoadingImages(true);
        setErrorMessage(null);
        void (async () => {
            try {
                const urlMap: Record<string, string> = {};
                const sizeMap: Record<string, { width: number; height: number }> = {};
                const imgMap = new Map<string, HTMLImageElement>();
                const settled = await Promise.all(
                    items.map(async (item) => {
                        const url = await renderers.resolveItemUrl(item);
                        const img = await renderers.loadImage(url);
                        return { item, url, img };
                    }),
                );
                if (cancelled) return;
                for (const { item, url, img } of settled) {
                    urlMap[item.id] = url;
                    sizeMap[item.id] = {
                        width: img.naturalWidth || img.width || item.width || 1000,
                        height: img.naturalHeight || img.height || item.height || 1000,
                    };
                    imgMap.set(item.id, img);
                }
                setResolvedUrls(urlMap);
                setNaturalSizes(sizeMap);
                setLoadedImages(imgMap);
            } catch (error) {
                if (!cancelled) {
                    setErrorMessage(error instanceof Error ? error.message : "加载图片失败");
                }
            } finally {
                if (!cancelled) setLoadingImages(false);
            }
        })();
        return () => {
            cancelled = true;
        };
    }, [items, open, renderers]);

    useEffect(() => {
        if (!open) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === "Escape" && !submitting) {
                event.preventDefault();
                event.stopImmediatePropagation();
                onClose();
            }
        };
        window.addEventListener("keydown", onKeyDown, true);
        return () => window.removeEventListener("keydown", onKeyDown, true);
    }, [onClose, open, submitting]);

    const itemsById = useMemo(() => {
        const map = new Map<string, CanvasCollageImageItem>();
        for (const item of items) {
            const measured = naturalSizes[item.id];
            map.set(item.id, measured ? { ...item, width: measured.width, height: measured.height } : item);
        }
        return map;
    }, [items, naturalSizes]);

    const previewPlan = useMemo(
        () =>
            computeCollagePlan(slots, itemsById, {
                layout: activeLayout,
                aspectRatio,
                padding,
                gap,
                baseWidth: PREVIEW_BASE_WIDTH,
                maxLongEdge: 1800,
            }),
        [activeLayout, aspectRatio, gap, itemsById, padding, slots],
    );

    const exportPlan = useMemo(
        () =>
            computeCollagePlan(slots, itemsById, {
                layout: activeLayout,
                aspectRatio,
                padding: Math.round(padding * (EXPORT_BASE_WIDTH / PREVIEW_BASE_WIDTH)),
                gap: Math.round(gap * (EXPORT_BASE_WIDTH / PREVIEW_BASE_WIDTH)),
                baseWidth: EXPORT_BASE_WIDTH,
                maxLongEdge: 4096,
            }),
        [activeLayout, aspectRatio, gap, itemsById, padding, slots],
    );

    const activeBg = useMemo(
        () => COLLAGE_BACKGROUNDS.find((item) => item.id === background) ?? COLLAGE_BACKGROUNDS[0]!,
        [background],
    );

    const updateSlot = (index: number, updater: (slot: CollageSlotState) => CollageSlotState) => {
        setSlots((prev) => prev.map((slot, i) => (i === index ? updater(slot) : slot)));
    };

    const handleSlotPointerDown = (event: ReactPointerEvent<HTMLDivElement>, slotIndex: number, slotWidth: number, slotHeight: number) => {
        if (event.button !== 0 || submitting) return;
        const slot = slots[slotIndex];
        if (!slot) return;
        event.preventDefault();
        event.stopPropagation();
        setSelectedSlotIndex(slotIndex);
        event.currentTarget.setPointerCapture(event.pointerId);
        dragRef.current = {
            slotIndex,
            pointerId: event.pointerId,
            startX: event.clientX,
            startY: event.clientY,
            startOffsetX: slot.offsetX,
            startOffsetY: slot.offsetY,
            slotWidth: Math.max(40, slotWidth),
            slotHeight: Math.max(40, slotHeight),
        };
    };

    const handleSlotPointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
        const drag = dragRef.current;
        if (!drag || drag.pointerId !== event.pointerId) return;
        const dx = ((event.clientX - drag.startX) / drag.slotWidth) * 2.2;
        const dy = ((event.clientY - drag.startY) / drag.slotHeight) * 2.2;
        updateSlot(drag.slotIndex, (slot) => ({
            ...slot,
            offsetX: clampCollageOffset(drag.startOffsetX + dx),
            offsetY: clampCollageOffset(drag.startOffsetY + dy),
        }));
    };

    const handleSlotPointerUp = (event: ReactPointerEvent<HTMLDivElement>) => {
        if (dragRef.current?.pointerId !== event.pointerId) return;
        dragRef.current = null;
        if (event.currentTarget.hasPointerCapture(event.pointerId)) {
            event.currentTarget.releasePointerCapture(event.pointerId);
        }
    };

    const handleSlotWheel = (event: ReactWheelEvent<HTMLDivElement>, slotIndex: number) => {
        event.preventDefault();
        event.stopPropagation();
        setSelectedSlotIndex(slotIndex);
        const delta = event.deltaY < 0 ? 0.12 : -0.12;
        updateSlot(slotIndex, (slot) => zoomCollageSlot(slot, slot.zoom + delta));
    };

    const handleConfirm = async () => {
        if (submitting || loadingImages || loadedImages.size < 2 || !renderers) return;
        setSubmitting(true);
        onSubmittingChange?.(true);
        setErrorMessage(null);
        try {
            const exportRadius = Math.round(radius * (exportPlan.width / Math.max(1, previewPlan.width)));
            const blob = await renderers.renderToBlob(exportPlan, slots, loadedImages, {
                background,
                radius: exportRadius,
            });
            await onConfirmCollage(blob, exportPlan.width, exportPlan.height);
            onClose();
        } catch (error) {
            setErrorMessage(error instanceof Error ? error.message : "生成拼图失败");
        } finally {
            setSubmitting(false);
            onSubmittingChange?.(false);
        }
    };

    if (!open || items.length < 2) return null;

    const selectedSlot = slots[selectedSlotIndex] ?? slots[0];
    const selectedItem = selectedSlot ? itemsById.get(selectedSlot.itemId) : undefined;

    const panelBg = isDark ? "#111113" : "#ffffff";
    const stageBg = isDark ? "#0c0c0e" : "#f7f7f8";
    const stageDot = isDark ? "rgba(255, 255, 255, 0.06)" : "rgba(24, 24, 27, 0.08)";
    const borderSubtle = isDark ? "rgba(255, 255, 255, 0.085)" : "rgba(24, 24, 27, 0.09)";
    const borderStrong = isDark ? "rgba(255, 255, 255, 0.2)" : "rgba(24, 24, 27, 0.22)";
    const surfaceBg = isDark ? "rgba(255, 255, 255, 0.035)" : "rgba(24, 24, 27, 0.03)";
    const activeSurfaceBg = isDark ? "rgba(255, 255, 255, 0.12)" : "#ffffff";
    const ringColor = isDark ? "#fafafa" : "#18181b";

    // 按当前预估尺寸等比适配舞台视口，确保竖向长图与横向宽图都能居中完整呈现
    const stageMaxW = 580;
    const stageMaxH = 520;
    const planRatio = previewPlan.width / Math.max(1, previewPlan.height);
    let stageWidth = Math.min(previewPlan.width, stageMaxW);
    let stageHeight = stageWidth / planRatio;
    if (stageHeight > stageMaxH) {
        stageHeight = stageMaxH;
        stageWidth = stageHeight * planRatio;
    }

    return (
        <div
            role="dialog"
            aria-modal="true"
            aria-label="多图拼图"
            data-canvas-no-zoom
            className="fixed inset-0 z-[1300] flex items-center justify-center bg-black/68 p-4 backdrop-blur-[2px]"
            onMouseDown={(event) => {
                if (event.target === event.currentTarget && !submitting) onClose();
            }}
            onWheel={(event) => event.stopPropagation()}
        >
            <div
                className="flex h-[min(710px,90vh)] w-[min(1040px,95vw)] flex-col overflow-hidden rounded-2xl shadow-2xl"
                style={{
                    background: panelBg,
                    color: theme.node.text,
                    border: `1px solid ${borderSubtle}`,
                }}
            >
                {/* 极简 48px 顶栏 */}
                <div
                    className="flex h-12 shrink-0 items-center justify-between gap-3 border-b px-4"
                    style={{ borderColor: borderSubtle }}
                >
                    <div className="flex min-w-0 items-center gap-2.5">
                        <span
                            className="grid size-[26px] shrink-0 place-items-center rounded-[7px] border"
                            style={{ background: surfaceBg, borderColor: borderSubtle, color: theme.node.text }}
                        >
                            <Grid2x2 className="size-3.5" aria-hidden="true" />
                        </span>
                        <h2 className="m-0 truncate text-[13.5px] font-semibold leading-tight">多图拼图</h2>
                    </div>

                    <div className="flex shrink-0 items-center gap-2.5">
                        <span
                            className="rounded-full border px-2.5 py-0.5 text-[11px] tabular-nums"
                            style={{ background: surfaceBg, borderColor: borderSubtle, color: theme.node.muted }}
                        >
                            {items.length} 张 · {exportPlan.width} × {exportPlan.height} px
                        </span>
                        <Tooltip title="关闭">
                            <button
                                type="button"
                                aria-label="关闭拼图弹窗"
                                disabled={submitting}
                                onClick={onClose}
                                className="grid size-7 cursor-pointer place-items-center rounded-full transition-colors hover:bg-black/5 disabled:opacity-40 dark:hover:bg-white/10"
                                style={{ color: theme.node.muted }}
                            >
                                <X className="size-3.5" />
                            </button>
                        </Tooltip>
                    </div>
                </div>

                {/* 主体双栏 */}
                <div className="grid min-h-0 flex-1 grid-cols-1 md:grid-cols-[minmax(0,1fr)_316px]">
                    {/* 左侧暗房点阵舞台 */}
                    <div
                        className="relative flex min-h-[340px] flex-col items-center justify-center overflow-auto px-7 pb-11 pt-6"
                        style={{
                            backgroundColor: stageBg,
                            backgroundImage: `radial-gradient(${stageDot} 1px, transparent 1px)`,
                            backgroundSize: "18px 18px",
                        }}
                    >
                        {loadingImages ? (
                            <div className="flex items-center gap-2 text-xs" style={{ color: theme.node.muted }}>
                                <Loader2 className="size-4 animate-spin" />
                                <span>正在加载图片并初始化拼图舞台…</span>
                            </div>
                        ) : (
                            <div
                                className="relative shrink-0 transition-[width,height,background] duration-200"
                                style={{
                                    width: Math.round(stageWidth),
                                    height: Math.round(stageHeight),
                                    background: activeBg.fill
                                        ? activeBg.fill
                                        : "repeating-conic-gradient(#d4d4d8 0% 25%, #f4f4f5 0% 50%) 50% / 14px 14px",
                                    borderRadius: 8,
                                    boxShadow: isDark ? "0 18px 48px rgba(0, 0, 0, 0.45)" : "0 14px 36px rgba(15, 23, 42, 0.14)",
                                }}
                            >
                                {previewPlan.slots.map((slotPlan) => {
                                    const slot = slots[slotPlan.slotIndex];
                                    if (!slot) return null;
                                    const item = itemsById.get(slot.itemId);
                                    const imgUrl = resolvedUrls[slot.itemId] || item?.src || "";
                                    const isSelected = slotPlan.slotIndex === selectedSlotIndex;
                                    const isSwapTarget = swapTargetIndex === slotPlan.slotIndex && swapSourceIndex !== slotPlan.slotIndex;
                                    const leftPct = (slotPlan.x / previewPlan.width) * 100;
                                    const topPct = (slotPlan.y / previewPlan.height) * 100;
                                    const widthPct = (slotPlan.width / previewPlan.width) * 100;
                                    const heightPct = (slotPlan.height / previewPlan.height) * 100;
                                    const posX = 50 - slot.offsetX * 50;
                                    const posY = 50 - slot.offsetY * 50;

                                    return (
                                        <div
                                            key={`${slotPlan.slotIndex}-${slot.itemId}`}
                                            role="button"
                                            tabIndex={0}
                                            aria-label={`拼图槽位 ${slotPlan.slotIndex + 1}：${readableSlotTitle(item?.title, slotPlan.slotIndex)}`}
                                            className="group absolute touch-none select-none overflow-hidden transition-shadow"
                                            style={{
                                                left: `${leftPct}%`,
                                                top: `${topPct}%`,
                                                width: `${widthPct}%`,
                                                height: `${heightPct}%`,
                                                borderRadius: `${radius}px`,
                                                cursor: "grab",
                                                zIndex: isSelected || isSwapTarget ? 2 : 1,
                                                boxShadow: isSwapTarget
                                                    ? "0 0 0 2px #10b981, 0 0 0 4px rgba(16, 185, 129, 0.28)"
                                                    : isSelected
                                                      ? `0 0 0 1.5px ${ringColor}, 0 0 0 3px rgba(0, 0, 0, 0.35)`
                                                      : undefined,
                                            }}
                                            onPointerDown={(event) => handleSlotPointerDown(event, slotPlan.slotIndex, slotPlan.width, slotPlan.height)}
                                            onPointerMove={handleSlotPointerMove}
                                            onPointerUp={handleSlotPointerUp}
                                            onPointerCancel={handleSlotPointerUp}
                                            onWheel={(event) => handleSlotWheel(event, slotPlan.slotIndex)}
                                            onDragOver={(event) => {
                                                if (swapSourceIndex === null) return;
                                                event.preventDefault();
                                                setSwapTargetIndex(slotPlan.slotIndex);
                                            }}
                                            onDrop={(event) => {
                                                event.preventDefault();
                                                if (swapSourceIndex !== null && swapSourceIndex !== slotPlan.slotIndex) {
                                                    setSlots((prev) => swapCollageSlots(prev, swapSourceIndex, slotPlan.slotIndex));
                                                    setSelectedSlotIndex(slotPlan.slotIndex);
                                                }
                                                setSwapSourceIndex(null);
                                                setSwapTargetIndex(null);
                                            }}
                                        >
                                            {imgUrl ? (
                                                <img
                                                    src={imgUrl}
                                                    alt={readableSlotTitle(item?.title, slotPlan.slotIndex)}
                                                    draggable={false}
                                                    className="pointer-events-none h-full w-full object-cover"
                                                    style={{
                                                        objectPosition: `${posX}% ${posY}%`,
                                                        transform: `scale(${slot.zoom})`,
                                                        transformOrigin: `${posX}% ${posY}%`,
                                                    }}
                                                />
                                            ) : null}
                                            <div
                                                draggable
                                                title="拖到另一格以交换位置"
                                                aria-label={`拖动交换槽位 ${slotPlan.slotIndex + 1}`}
                                                onPointerDown={(event) => event.stopPropagation()}
                                                onDragStart={(event) => {
                                                    event.stopPropagation();
                                                    setSwapSourceIndex(slotPlan.slotIndex);
                                                }}
                                                onDragEnd={() => {
                                                    setSwapSourceIndex(null);
                                                    setSwapTargetIndex(null);
                                                }}
                                                className="absolute left-1.5 top-1.5 grid size-[22px] cursor-move place-items-center rounded-md bg-black/55 text-white opacity-0 backdrop-blur-xs transition-opacity group-hover:opacity-100"
                                            >
                                                <GripVertical className="size-3" />
                                            </div>
                                            <span
                                                className={`pointer-events-none absolute right-1.5 top-1.5 rounded-[5px] bg-black/55 px-1.5 py-0.5 text-[10px] font-semibold tabular-nums text-white/90 backdrop-blur-xs transition-opacity ${
                                                    isSelected ? "opacity-100" : "opacity-0 group-hover:opacity-100"
                                                }`}
                                            >
                                                {String(slotPlan.slotIndex + 1).padStart(2, "0")}
                                            </span>
                                        </div>
                                    );
                                })}
                            </div>
                        )}

                        <div
                            className="pointer-events-none absolute bottom-3 rounded-full border px-2.5 py-1 text-[11px] backdrop-blur-xs"
                            style={{
                                background: `color-mix(in srgb, ${panelBg} 80%, transparent)`,
                                borderColor: borderSubtle,
                                color: theme.node.muted,
                            }}
                        >
                            格内拖动平移 · 滚轮缩放 · 拖拽手柄换位
                        </div>
                    </div>

                    {/* 右侧参数 Inspector */}
                    <div
                        className="flex min-h-0 flex-col border-t md:border-l md:border-t-0"
                        style={{ borderColor: borderSubtle }}
                    >
                        <div className="flex-1 space-y-4 overflow-y-auto px-4 py-3.5">
                            {/* 版式模板（带 SVG 真实几何缩略图） */}
                            <div className="space-y-2">
                                <div className="flex items-center justify-between text-[11.5px] font-medium" style={{ color: theme.node.muted }}>
                                    <span>版式</span>
                                    <div className="flex items-center gap-1">
                                        <button
                                            type="button"
                                            onClick={() => setSlots((prev) => shuffleCollageSlots(prev))}
                                            className="inline-flex cursor-pointer items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] transition-colors hover:bg-black/5 dark:hover:bg-white/8"
                                            style={{ color: theme.node.muted }}
                                        >
                                            <Shuffle className="size-3" />
                                            洗牌
                                        </button>
                                        <button
                                            type="button"
                                            onClick={() => setSlots((prev) => resetCollageSlots(prev))}
                                            className="inline-flex cursor-pointer items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] transition-colors hover:bg-black/5 dark:hover:bg-white/8"
                                            style={{ color: theme.node.muted }}
                                        >
                                            <RotateCcw className="size-3" />
                                            复位
                                        </button>
                                    </div>
                                </div>
                                <div className="grid grid-cols-3 gap-1.5">
                                    {layouts.map((preset) => {
                                        const active = preset.id === activeLayout.id;
                                        return (
                                            <button
                                                key={preset.id}
                                                type="button"
                                                aria-pressed={active}
                                                onClick={() => setLayoutId(preset.id)}
                                                className="flex cursor-pointer flex-col items-center gap-1 rounded-[9px] border px-1.5 py-1.5 transition-all"
                                                style={{
                                                    borderColor: active ? borderStrong : borderSubtle,
                                                    background: active ? activeSurfaceBg : surfaceBg,
                                                    color: active ? theme.node.text : theme.node.muted,
                                                    boxShadow: active
                                                        ? isDark
                                                            ? "0 1px 3px rgba(0, 0, 0, 0.25)"
                                                            : "0 1px 3px rgba(15, 23, 42, 0.08)"
                                                        : undefined,
                                                }}
                                            >
                                                <CollageLayoutThumb preset={preset} />
                                                <span className="truncate text-[10.5px] font-medium leading-tight">{preset.label}</span>
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>

                            {/* 画布比例分段轨道槽 */}
                            {!stitchMode ? (
                                <div className="space-y-1.5">
                                    <div className="text-[11.5px] font-medium" style={{ color: theme.node.muted }}>
                                        画布比例
                                    </div>
                                    <div
                                        role="group"
                                        aria-label="画布比例"
                                        className="grid grid-cols-6 gap-0.5 rounded-[9px] border p-0.5"
                                        style={{ borderColor: borderSubtle, background: surfaceBg }}
                                    >
                                        {COLLAGE_ASPECT_OPTIONS.map((opt) => {
                                            const active = aspectRatio === opt.value;
                                            return (
                                                <button
                                                    key={opt.value}
                                                    type="button"
                                                    aria-pressed={active}
                                                    onClick={() => setAspectRatio(opt.value)}
                                                    className="h-[25px] cursor-pointer truncate rounded-md text-[11px] font-medium tabular-nums transition-all"
                                                    style={
                                                        active
                                                            ? {
                                                                  background: activeSurfaceBg,
                                                                  color: theme.node.text,
                                                                  boxShadow: isDark
                                                                      ? "0 1px 2px rgba(0, 0, 0, 0.25)"
                                                                      : "0 1px 2px rgba(15, 23, 42, 0.08)",
                                                              }
                                                            : {
                                                                  background: "transparent",
                                                                  color: theme.node.muted,
                                                              }
                                                    }
                                                >
                                                    {opt.value === "auto" ? "自动" : opt.label}
                                                </button>
                                            );
                                        })}
                                    </div>
                                </div>
                            ) : null}

                            {/* 当前选中格缩放 */}
                            {selectedSlot ? (
                                <div
                                    className="space-y-1 rounded-[10px] border px-3 py-2.5"
                                    style={{ borderColor: borderSubtle, background: surfaceBg }}
                                >
                                    <div className="flex items-center justify-between gap-2 text-[11.5px]">
                                        <span className="truncate font-medium" style={{ color: theme.node.text }}>
                                            格 {selectedSlotIndex + 1} · {readableSlotTitle(selectedItem?.title, selectedSlotIndex)}
                                        </span>
                                        <Tooltip title="点击复位 100%">
                                            <button
                                                type="button"
                                                onClick={() => updateSlot(selectedSlotIndex, (slot) => zoomCollageSlot(slot, 1))}
                                                className="shrink-0 cursor-pointer rounded px-1.5 py-0.5 text-[11px] tabular-nums transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                                                style={{ color: theme.node.muted }}
                                            >
                                                {Math.round(selectedSlot.zoom * 100)}%
                                            </button>
                                        </Tooltip>
                                    </div>
                                    <Slider
                                        aria-label="当前格缩放"
                                        min={MIN_COLLAGE_ZOOM}
                                        max={MAX_COLLAGE_ZOOM}
                                        step={0.05}
                                        tooltip={{ open: false }}
                                        value={selectedSlot.zoom}
                                        onChange={(val) => updateSlot(selectedSlotIndex, (slot) => zoomCollageSlot(slot, val))}
                                        className="!my-1"
                                    />
                                </div>
                            ) : null}

                            {/* 间距与圆角滑块 */}
                            <div className="space-y-2.5">
                                <SliderRow label="外边距" value={padding} min={0} max={48} suffix="px" onChange={setPadding} mutedColor={theme.node.muted} textColor={theme.node.text} />
                                <SliderRow label="内间距" value={gap} min={0} max={40} suffix="px" onChange={setGap} mutedColor={theme.node.muted} textColor={theme.node.text} />
                                <SliderRow label="单格圆角" value={radius} min={0} max={36} suffix="px" onChange={setRadius} mutedColor={theme.node.muted} textColor={theme.node.text} />
                            </div>

                            {/* 成片底色 Swatch 阵列 */}
                            <div className="space-y-2">
                                <div className="flex items-center justify-between text-[11.5px] font-medium">
                                    <span style={{ color: theme.node.muted }}>成片底色</span>
                                    <span className="text-[11px]" style={{ color: theme.node.text }}>{activeBg.label}</span>
                                </div>
                                <div className="flex items-center gap-2.5">
                                    {COLLAGE_BACKGROUNDS.map((bg) => {
                                        const active = background === bg.id;
                                        return (
                                            <Tooltip key={bg.id} title={bg.label}>
                                                <button
                                                    type="button"
                                                    aria-label={`底色：${bg.label}`}
                                                    aria-pressed={active}
                                                    onClick={() => setBackground(bg.id)}
                                                    className="size-6 cursor-pointer rounded-full border transition-transform hover:scale-105"
                                                    style={{
                                                        borderColor: borderStrong,
                                                        background: bg.fill
                                                            ? bg.fill
                                                            : "repeating-conic-gradient(#d4d4d8 0% 25%, #ffffff 0% 50%) 50% / 8px 8px",
                                                        boxShadow: active
                                                            ? `0 0 0 2px ${panelBg}, 0 0 0 3.5px ${ringColor}`
                                                            : undefined,
                                                    }}
                                                />
                                            </Tooltip>
                                        );
                                    })}
                                </div>
                            </div>

                            {errorMessage ? (
                                <p role="alert" className="rounded-lg bg-red-500/10 px-3 py-2 text-xs text-red-500">
                                    {errorMessage}
                                </p>
                            ) : null}
                        </div>

                        {/* 固定底栏 */}
                        <div
                            className="flex shrink-0 items-center justify-end gap-2 border-t px-4 py-3"
                            style={{ borderColor: borderSubtle }}
                        >
                            <button
                                type="button"
                                disabled={submitting}
                                onClick={onClose}
                                className="h-8 cursor-pointer rounded-lg border px-3.5 text-xs font-medium transition-colors hover:bg-black/5 disabled:opacity-40 dark:hover:bg-white/10"
                                style={{ borderColor: borderSubtle, color: theme.node.text }}
                            >
                                取消
                            </button>
                            <button
                                type="button"
                                disabled={submitting || loadingImages || loadedImages.size < 2}
                                onClick={() => void handleConfirm()}
                                className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg px-4 text-xs font-medium transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-45"
                                style={{
                                    border: `1px solid ${theme.node.text}`,
                                    background: theme.node.text,
                                    color: panelBg,
                                }}
                            >
                                {submitting ? <Loader2 className="size-3.5 animate-spin" /> : null}
                                <span>{submitting ? "正在生成拼图…" : "生成拼图节点"}</span>
                            </button>
                        </div>
                    </div>
                </div>
            </div>
        </div>
    );
}

function SliderRow({
    label,
    value,
    min,
    max,
    suffix,
    onChange,
    mutedColor,
    textColor,
}: {
    label: string;
    value: number;
    min: number;
    max: number;
    suffix: string;
    onChange: (value: number) => void;
    mutedColor: string;
    textColor: string;
}) {
    return (
        <div className="space-y-0.5">
            <div className="flex items-center justify-between text-[11.5px]">
                <span style={{ color: mutedColor }}>{label}</span>
                <span className="text-[11px] tabular-nums" style={{ color: textColor }}>
                    {value}
                    {suffix}
                </span>
            </div>
            <Slider
                aria-label={label}
                min={min}
                max={max}
                step={2}
                tooltip={{ open: false }}
                value={value}
                onChange={onChange}
                className="!my-1"
            />
        </div>
    );
}
