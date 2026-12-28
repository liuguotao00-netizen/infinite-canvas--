import { useEffect, useRef, useState } from "react";
import { Columns2, MoveHorizontal, SlidersHorizontal, X } from "lucide-react";

import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";

export type CanvasCompareImageItem = {
    id: string;
    title: string;
    src: string;
    storageKey?: string;
    width?: number;
    height?: number;
    model?: string;
};

type CanvasImageCompareModalProps = {
    open: boolean;
    items: CanvasCompareImageItem[];
    onClose: () => void;
};

type CompareMode = "slider" | "side-by-side";

const MAX_COMPARE_ITEMS = 4;

function ResolvedCompareImage({
    item,
    className,
    onNaturalSize,
}: {
    item: CanvasCompareImageItem;
    className?: string;
    onNaturalSize?: (id: string, width: number, height: number) => void;
}) {
    const resolvedSrc = useResourceAccessUrl(item.storageKey, item.src);
    return (
        <img
            src={resolvedSrc || item.src}
            alt={item.title}
            draggable={false}
            className={className}
            onLoad={(event) => {
                const { naturalWidth, naturalHeight } = event.currentTarget;
                if (naturalWidth > 0 && naturalHeight > 0) {
                    onNaturalSize?.(item.id, naturalWidth, naturalHeight);
                }
            }}
        />
    );
}

function formatResolution(item: CanvasCompareImageItem, measured?: { width: number; height: number }): string {
    const width = item.width || measured?.width;
    const height = item.height || measured?.height;
    if (width && height) return `${width} × ${height}`;
    return "未知尺寸";
}

/**
 * 跨节点多图对比弹窗：
 * - 2 张图默认提供「滑动分割线对比（slider）」与「并排对比（side-by-side）」切换；
 * - 3–4 张图自动并排对比；
 * - 展示每张图的标题、分辨率与模型信息。
 */
export function CanvasImageCompareModal({ open, items, onClose }: CanvasImageCompareModalProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const visibleItems = items.slice(0, MAX_COMPARE_ITEMS);
    const canUseSlider = visibleItems.length === 2;
    const [mode, setMode] = useState<CompareMode>(canUseSlider ? "slider" : "side-by-side");
    const [splitPercent, setSplitPercent] = useState(50);
    const [measuredSizes, setMeasuredSizes] = useState<Record<string, { width: number; height: number }>>({});
    const sliderStageRef = useRef<HTMLDivElement>(null);
    const draggingRef = useRef(false);

    useEffect(() => {
        if (!open) return;
        setMode(visibleItems.length === 2 ? "slider" : "side-by-side");
        setSplitPercent(50);
    }, [open, visibleItems.length]);

    // 有效图片数跌破 2 张时主动通知调用方关闭受控态，杜绝隐藏后遗留 open=true 导致后续僵尸重弹。
    useEffect(() => {
        if (open && visibleItems.length < 2) {
            onClose();
        }
    }, [onClose, open, visibleItems.length]);

    // 弹窗打开期间在捕获阶段拦截 Escape 并阻止冒泡，避免穿透到画布快捷键或下层交互。
    useEffect(() => {
        if (!open || visibleItems.length < 2) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === "Escape") {
                event.preventDefault();
                event.stopPropagation();
                onClose();
            } else if (canUseSlider && mode === "slider" && event.key === "ArrowLeft") {
                event.preventDefault();
                setSplitPercent((prev) => Math.max(0, prev - 2));
            } else if (canUseSlider && mode === "slider" && event.key === "ArrowRight") {
                event.preventDefault();
                setSplitPercent((prev) => Math.min(100, prev + 2));
            }
        };
        window.addEventListener("keydown", onKeyDown, true);
        return () => window.removeEventListener("keydown", onKeyDown, true);
    }, [canUseSlider, mode, onClose, open, visibleItems.length]);

    if (!open || visibleItems.length < 2) return null;

    const effectiveMode: CompareMode = canUseSlider ? mode : "side-by-side";

    const updateSplitFromClientX = (clientX: number) => {
        const rect = sliderStageRef.current?.getBoundingClientRect();
        if (!rect || rect.width <= 0) return;
        const ratio = ((clientX - rect.left) / rect.width) * 100;
        setSplitPercent(Math.max(0, Math.min(100, ratio)));
    };

    const handleNaturalSize = (id: string, width: number, height: number) => {
        setMeasuredSizes((prev) => {
            const current = prev[id];
            if (current && current.width === width && current.height === height) return prev;
            return { ...prev, [id]: { width, height } };
        });
    };

    return (
        <div
            className="fixed inset-0 z-50 flex items-center justify-center p-4 backdrop-blur-xs"
            style={{
                background:
                    colorTheme === "dark"
                        ? `color-mix(in srgb, ${theme.canvas.background} 72%, transparent)`
                        : `color-mix(in srgb, ${theme.node.activeStroke} 45%, transparent)`,
            }}
            data-canvas-no-zoom
            onMouseDown={(event) => {
                if (event.target === event.currentTarget) onClose();
            }}
        >
            <div
                role="dialog"
                aria-modal="true"
                aria-label="多图对比"
                className={`flex h-[84vh] w-full max-w-6xl flex-col overflow-hidden rounded-2xl border ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={{
                    ...canvasGlassPanelSurface(colorTheme),
                    background: theme.toolbar.panel,
                    borderColor: theme.toolbar.border,
                }}
            >
                <div className="flex items-center justify-between gap-3 border-b px-4 py-3" style={{ borderColor: theme.toolbar.border }}>
                    <div className="flex items-center gap-2.5">
                        <h2 className="text-sm font-semibold" style={{ color: theme.node.text }}>
                            多图对比（{visibleItems.length} 张）
                        </h2>
                        {items.length > MAX_COMPARE_ITEMS ? (
                            <span className="text-xs" style={{ color: theme.node.muted }}>
                                仅对比前 {MAX_COMPARE_ITEMS} 张图片
                            </span>
                        ) : null}
                    </div>

                    <div className="flex items-center gap-2">
                        {canUseSlider ? (
                            <div
                                className="inline-flex items-center rounded-lg border p-0.5 text-xs"
                                style={{ borderColor: theme.toolbar.border, background: theme.node.fill }}
                            >
                                <button
                                    type="button"
                                    aria-pressed={effectiveMode === "slider"}
                                    onClick={() => setMode("slider")}
                                    className="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors"
                                    style={{
                                        background: effectiveMode === "slider" ? theme.node.panel : "transparent",
                                        color: effectiveMode === "slider" ? theme.node.text : theme.node.muted,
                                    }}
                                >
                                    <SlidersHorizontal className="size-3.5" />
                                    滑动对比
                                </button>
                                <button
                                    type="button"
                                    aria-pressed={effectiveMode === "side-by-side"}
                                    onClick={() => setMode("side-by-side")}
                                    className="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors"
                                    style={{
                                        background: effectiveMode === "side-by-side" ? theme.node.panel : "transparent",
                                        color: effectiveMode === "side-by-side" ? theme.node.text : theme.node.muted,
                                    }}
                                >
                                    <Columns2 className="size-3.5" />
                                    并排对比
                                </button>
                            </div>
                        ) : null}

                        <button
                            type="button"
                            aria-label="关闭对比弹窗"
                            onClick={onClose}
                            className="grid size-8 place-items-center rounded-lg transition-opacity hover:opacity-75"
                            style={{ color: theme.node.muted }}
                        >
                            <X className="size-4" />
                        </button>
                    </div>
                </div>

                {effectiveMode === "slider" ? (
                    <div className="flex min-h-0 flex-1 flex-col p-4">
                        <div
                            ref={sliderStageRef}
                            className="relative min-h-0 flex-1 select-none overflow-hidden rounded-xl border"
                            style={{ borderColor: theme.toolbar.border, background: theme.node.fill }}
                            onPointerDown={(event) => {
                                draggingRef.current = true;
                                event.currentTarget.setPointerCapture(event.pointerId);
                                updateSplitFromClientX(event.clientX);
                            }}
                            onPointerMove={(event) => {
                                if (!draggingRef.current) return;
                                updateSplitFromClientX(event.clientX);
                            }}
                            onPointerUp={(event) => {
                                draggingRef.current = false;
                                if (event.currentTarget.hasPointerCapture(event.pointerId)) {
                                    event.currentTarget.releasePointerCapture(event.pointerId);
                                }
                            }}
                        >
                            <ResolvedCompareImage
                                item={visibleItems[1]}
                                className="pointer-events-none absolute inset-0 size-full object-contain"
                                onNaturalSize={handleNaturalSize}
                            />
                            <div
                                className="pointer-events-none absolute inset-0 overflow-hidden"
                                style={{ clipPath: `inset(0 ${100 - splitPercent}% 0 0)` }}
                            >
                                <ResolvedCompareImage
                                    item={visibleItems[0]}
                                    className="size-full object-contain"
                                    onNaturalSize={handleNaturalSize}
                                />
                            </div>

                            <div
                                className="pointer-events-none absolute inset-y-0 z-10 w-0.5"
                                style={{
                                    left: `${splitPercent}%`,
                                    background: theme.node.activeStroke,
                                    boxShadow: `0 0 0 1px ${theme.node.panel}, 0 0 8px color-mix(in srgb, ${theme.node.activeStroke} 45%, transparent)`,
                                }}
                            >
                                <div
                                    className="absolute left-1/2 top-1/2 grid size-8 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full border shadow-md"
                                    style={{
                                        borderColor: theme.node.panel,
                                        background: theme.node.activeStroke,
                                        color: theme.node.panel,
                                    }}
                                >
                                    <MoveHorizontal className="size-4" />
                                </div>
                            </div>

                            <div
                                className={`pointer-events-none absolute left-3 top-3 rounded-lg border px-2.5 py-1.5 text-xs ${CANVAS_GLASS_BACKDROP_CLASS}`}
                                style={{
                                    ...canvasGlassPanelSurface(colorTheme),
                                    background: `color-mix(in srgb, ${theme.node.panel} 82%, transparent)`,
                                    borderColor: theme.toolbar.border,
                                    color: theme.node.text,
                                }}
                            >
                                <div className="font-medium">A · {visibleItems[0].title || "未命名图片"}</div>
                                <div className="mt-0.5 text-[11px]" style={{ color: theme.node.muted }}>
                                    {formatResolution(visibleItems[0], measuredSizes[visibleItems[0].id])}
                                    {visibleItems[0].model ? ` · ${visibleItems[0].model}` : ""}
                                </div>
                            </div>

                            <div
                                className={`pointer-events-none absolute right-3 top-3 rounded-lg border px-2.5 py-1.5 text-right text-xs ${CANVAS_GLASS_BACKDROP_CLASS}`}
                                style={{
                                    ...canvasGlassPanelSurface(colorTheme),
                                    background: `color-mix(in srgb, ${theme.node.panel} 82%, transparent)`,
                                    borderColor: theme.toolbar.border,
                                    color: theme.node.text,
                                }}
                            >
                                <div className="font-medium">B · {visibleItems[1].title || "未命名图片"}</div>
                                <div className="mt-0.5 text-[11px]" style={{ color: theme.node.muted }}>
                                    {formatResolution(visibleItems[1], measuredSizes[visibleItems[1].id])}
                                    {visibleItems[1].model ? ` · ${visibleItems[1].model}` : ""}
                                </div>
                            </div>
                        </div>
                        <div className="mt-2 text-center text-[11px]" style={{ color: theme.node.muted }}>
                            拖动分割线或按 ← / → 键微调对比位置（当前 {Math.round(splitPercent)}%）
                        </div>
                    </div>
                ) : (
                    <div
                        className={`grid min-h-0 flex-1 gap-3 overflow-auto p-4 ${
                            visibleItems.length === 2
                                ? "grid-cols-1 md:grid-cols-2"
                                : visibleItems.length === 3
                                    ? "grid-cols-1 md:grid-cols-3"
                                    : "grid-cols-1 md:grid-cols-2"
                        }`}
                    >
                        {visibleItems.map((item, idx) => (
                            <div
                                key={item.id}
                                className="flex min-h-0 flex-col overflow-hidden rounded-xl border"
                                style={{ borderColor: theme.toolbar.border, background: theme.node.fill }}
                            >
                                <div className="relative min-h-48 flex-1 overflow-hidden p-2">
                                    <ResolvedCompareImage
                                        item={item}
                                        className="size-full object-contain"
                                        onNaturalSize={handleNaturalSize}
                                    />
                                </div>
                                <div
                                    className="flex items-center justify-between gap-2 border-t px-3 py-2 text-xs"
                                    style={{ borderColor: theme.toolbar.border, background: theme.node.panel }}
                                >
                                    <span className="truncate font-medium" style={{ color: theme.node.text }}>
                                        {idx + 1}. {item.title || "未命名图片"}
                                    </span>
                                    <span className="shrink-0 text-[11px]" style={{ color: theme.node.muted }}>
                                        {formatResolution(item, measuredSizes[item.id])}
                                        {item.model ? ` · ${item.model}` : ""}
                                    </span>
                                </div>
                            </div>
                        ))}
                    </div>
                )}
            </div>
        </div>
    );
}
