import { useCallback, useEffect, useRef, useState, type PointerEvent, type ReactNode, type WheelEvent } from "react";
import { ArrowLeftRight, RotateCcw, ZoomIn, ZoomOut } from "lucide-react";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";

type ImageSplitCompareStageProps = {
    before: ReactNode;
    after: ReactNode;
    beforeLabel: ReactNode;
    afterLabel: ReactNode;
    /** 无障碍分隔线名称。 */
    label?: string;
    /** 当外部切换对比对象时重置分割线与缩放平移状态。 */
    resetKey?: string;
    /** 是否展示右下角同步缩放与 A/B 互换控制浮条（默认开启）。 */
    showControls?: boolean;
    /** 支持外部控制 A/B 是否互换，或在组件内部自维护。 */
    swapped?: boolean;
    onSwappedChange?: (swapped: boolean) => void;
    className?: string;
};

const MIN_ZOOM = 1;
const MAX_ZOOM = 4;
const ZOOM_STEP = 0.5;

function clamp(value: number, min: number, max: number): number {
    return Math.min(max, Math.max(min, value));
}

/**
 * 全仓唯一权威双图拉杆对比舞台（供跨节点多图对比弹窗与节点版本历史共用，彻底消除双轨）：
 * - 支持鼠标/触控平滑拖动分割线、`role="slider"` + 键盘 `ArrowLeft / ArrowRight / Home / End`；
 * - 支持 A/B 一键互换与左右双图严格同坐标系同步缩放/平移，方便核对像素级修图/放大差异；
 * - 严格遵守浅/深画布主题与 `12px` 统一字号标尺。
 */
export function ImageSplitCompareStage({
    before,
    after,
    beforeLabel,
    afterLabel,
    label = "图片对比分隔线",
    resetKey,
    showControls = true,
    swapped: controlledSwapped,
    onSwappedChange,
    className = "",
}: ImageSplitCompareStageProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isDark = colorTheme === "dark";

    const [split, setSplit] = useState(50);
    const [zoom, setZoom] = useState(1);
    const [pan, setPan] = useState({ x: 0, y: 0 });
    const [internalSwapped, setInternalSwapped] = useState(false);

    const swapped = controlledSwapped ?? internalSwapped;
    const toggleSwapped = useCallback(() => {
        const next = !swapped;
        if (onSwappedChange) onSwappedChange(next);
        else setInternalSwapped(next);
    }, [onSwappedChange, swapped]);

    const hostRef = useRef<HTMLDivElement>(null);
    const dragModeRef = useRef<"split" | "pan" | null>(null);
    const panOriginRef = useRef({ clientX: 0, clientY: 0, x: 0, y: 0 });

    useEffect(() => {
        setSplit(50);
        setZoom(1);
        setPan({ x: 0, y: 0 });
        if (controlledSwapped === undefined) setInternalSwapped(false);
    }, [controlledSwapped, resetKey]);

    const updateSplitFromClientX = useCallback((clientX: number) => {
        const rect = hostRef.current?.getBoundingClientRect();
        if (!rect || rect.width <= 0) return;
        setSplit(clamp(((clientX - rect.left) / rect.width) * 100, 0, 100));
    }, []);

    const clampPan = useCallback((nextX: number, nextY: number, nextZoom: number) => {
        if (nextZoom <= 1) return { x: 0, y: 0 };
        const rect = hostRef.current?.getBoundingClientRect();
        if (!rect) return { x: nextX, y: nextY };
        const maxX = ((nextZoom - 1) * rect.width) / 2;
        const maxY = ((nextZoom - 1) * rect.height) / 2;
        return {
            x: clamp(nextX, -maxX, maxX),
            y: clamp(nextY, -maxY, maxY),
        };
    }, []);

    const applyZoom = useCallback(
        (nextZoomRaw: number) => {
            const nextZoom = clamp(Math.round(nextZoomRaw * 100) / 100, MIN_ZOOM, MAX_ZOOM);
            setZoom(nextZoom);
            setPan((prev) => clampPan(prev.x, prev.y, nextZoom));
        },
        [clampPan],
    );

    const resetView = useCallback(() => {
        setSplit(50);
        setZoom(1);
        setPan({ x: 0, y: 0 });
    }, []);

    const handlePointerDown = (event: PointerEvent<HTMLDivElement>) => {
        if (event.button !== 0 || !event.isPrimary) return;
        const target = event.target instanceof HTMLElement ? event.target : null;
        if (target?.closest("[data-compare-control='true']")) return;
        event.stopPropagation();

        // 放大态下按住 Alt/Shift 或中键拖动画布平移，点击分隔把手始终拖分割线
        const isSliderHandle = Boolean(target?.closest("[data-compare-slider='true']"));
        const shouldPan = !isSliderHandle && zoom > 1 && (event.altKey || event.shiftKey);
        event.currentTarget.setPointerCapture(event.pointerId);
        if (shouldPan) {
            dragModeRef.current = "pan";
            panOriginRef.current = { clientX: event.clientX, clientY: event.clientY, x: pan.x, y: pan.y };
        } else {
            dragModeRef.current = "split";
            updateSplitFromClientX(event.clientX);
        }
    };

    const handlePointerMove = (event: PointerEvent<HTMLDivElement>) => {
        if (!dragModeRef.current || !event.currentTarget.hasPointerCapture(event.pointerId)) return;
        if (dragModeRef.current === "pan") {
            const dx = event.clientX - panOriginRef.current.clientX;
            const dy = event.clientY - panOriginRef.current.clientY;
            setPan(clampPan(panOriginRef.current.x + dx, panOriginRef.current.y + dy, zoom));
        } else {
            updateSplitFromClientX(event.clientX);
        }
    };

    const finishDrag = (event: PointerEvent<HTMLDivElement>) => {
        dragModeRef.current = null;
        if (event.currentTarget.hasPointerCapture(event.pointerId)) {
            event.currentTarget.releasePointerCapture(event.pointerId);
        }
    };

    const handleWheel = (event: WheelEvent<HTMLDivElement>) => {
        if (!showControls) return;
        if (!event.ctrlKey && !event.metaKey && zoom <= 1 && event.deltaY > 0) return;
        event.preventDefault();
        event.stopPropagation();
        const delta = event.deltaY < 0 ? 0.25 : -0.25;
        applyZoom(zoom + delta);
    };

    const leftNode = swapped ? after : before;
    const rightNode = swapped ? before : after;
    const leftLabel = swapped ? afterLabel : beforeLabel;
    const rightLabel = swapped ? beforeLabel : afterLabel;

    const transformStyle =
        zoom > 1 || pan.x !== 0 || pan.y !== 0
            ? {
                  transform: `translate3d(${pan.x}px, ${pan.y}px, 0) scale(${zoom})`,
                  transformOrigin: "center center",
              }
            : undefined;

    const badgeStyle = {
        ...canvasGlassPanelSurface(colorTheme),
        background: isDark ? "rgba(22, 22, 26, 0.82)" : "rgba(255, 255, 255, 0.86)",
        borderColor: isDark ? "rgba(255, 255, 255, 0.12)" : "rgba(15, 23, 42, 0.10)",
        color: theme.node.text,
    };

    return (
        <div
            ref={hostRef}
            data-canvas-no-zoom
            className={`relative size-full cursor-ew-resize touch-none select-none overflow-hidden ${className}`}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={handlePointerDown}
            onPointerMove={handlePointerMove}
            onPointerUp={finishDrag}
            onPointerCancel={finishDrag}
            onWheel={handleWheel}
        >
            {/* 右侧（后图） */}
            <div className="pointer-events-none absolute inset-0" style={transformStyle}>
                {rightNode}
            </div>

            {/* 左侧（前图，按 split 裁剪） */}
            <div className="pointer-events-none absolute inset-0" style={{ clipPath: `inset(0 ${100 - split}% 0 0)` }}>
                <div className="size-full" style={transformStyle}>
                    {leftNode}
                </div>
            </div>

            {/* 分割线与可聚焦无障碍滑块把手 */}
            <div
                role="slider"
                tabIndex={0}
                data-compare-slider="true"
                aria-label={label}
                aria-orientation="horizontal"
                aria-valuemin={0}
                aria-valuemax={100}
                aria-valuenow={Math.round(split)}
                className="absolute inset-y-0 z-10 w-0.5 -translate-x-1/2 outline-none focus-visible:ring-2"
                style={{
                    left: `${split}%`,
                    background: isDark ? "rgba(244, 244, 245, 0.92)" : "rgba(24, 24, 27, 0.88)",
                    boxShadow: isDark ? "0 0 10px rgba(0, 0, 0, 0.55)" : "0 0 8px rgba(15, 23, 42, 0.28)",
                }}
                onKeyDown={(event) => {
                    if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
                    event.preventDefault();
                    event.stopPropagation();
                    const step = event.shiftKey ? 10 : 2;
                    setSplit((current) => {
                        if (event.key === "Home") return 0;
                        if (event.key === "End") return 100;
                        return clamp(current + (event.key === "ArrowRight" ? step : -step), 0, 100);
                    });
                }}
            >
                <span
                    className="absolute left-1/2 top-1/2 grid size-8 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full shadow-md"
                    style={{
                        background: isDark ? "#f4f4f5" : "#18181b",
                        color: isDark ? "#111113" : "#ffffff",
                    }}
                >
                    <ArrowLeftRight className="size-4" strokeWidth={2} aria-hidden="true" />
                </span>
            </div>

            {/* 左右极简标签 */}
            <div
                className={`pointer-events-none absolute left-3 top-3 max-w-[42%] truncate rounded-[9px] border px-2.5 py-1 text-[12px] leading-[18px] ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={badgeStyle}
            >
                {leftLabel}
            </div>
            <div
                className={`pointer-events-none absolute right-3 top-3 max-w-[42%] truncate rounded-[9px] border px-2.5 py-1 text-right text-[12px] leading-[18px] ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={badgeStyle}
            >
                {rightLabel}
            </div>

            {/* 底部悬浮微控条：A/B 互换 + 同步缩放 + 复位 */}
            {showControls ? (
                <div
                    data-compare-control="true"
                    className={`absolute bottom-3 left-1/2 z-20 flex -translate-x-1/2 items-center gap-1 rounded-[10px] border p-1 text-[12px] leading-[18px] ${CANVAS_GLASS_BACKDROP_CLASS}`}
                    style={badgeStyle}
                >
                    <button
                        type="button"
                        aria-label="交换对比左右图"
                        title="交换 A / B 位置"
                        className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-[7px] px-2 transition-opacity hover:opacity-75"
                        onClick={toggleSwapped}
                    >
                        <ArrowLeftRight className="size-3.5" />
                        <span>交换</span>
                    </button>
                    <span
                        className="h-3.5 w-px"
                        style={{ background: isDark ? "rgba(255,255,255,0.14)" : "rgba(15,23,42,0.12)" }}
                        aria-hidden="true"
                    />
                    <button
                        type="button"
                        aria-label="缩小对比视图"
                        disabled={zoom <= MIN_ZOOM}
                        className="grid size-7 cursor-pointer place-items-center rounded-[7px] transition-opacity hover:opacity-75 disabled:cursor-not-allowed disabled:opacity-35"
                        onClick={() => applyZoom(zoom - ZOOM_STEP)}
                    >
                        <ZoomOut className="size-3.5" />
                    </button>
                    <span className="min-w-[42px] text-center tabular-nums">{Math.round(zoom * 100)}%</span>
                    <button
                        type="button"
                        aria-label="放大对比视图"
                        disabled={zoom >= MAX_ZOOM}
                        className="grid size-7 cursor-pointer place-items-center rounded-[7px] transition-opacity hover:opacity-75 disabled:cursor-not-allowed disabled:opacity-35"
                        onClick={() => applyZoom(zoom + ZOOM_STEP)}
                    >
                        <ZoomIn className="size-3.5" />
                    </button>
                    {zoom > 1 || Math.round(split) !== 50 ? (
                        <button
                            type="button"
                            aria-label="重置对比视图"
                            title="重置位置与缩放"
                            className="grid size-7 cursor-pointer place-items-center rounded-[7px] transition-opacity hover:opacity-75"
                            onClick={resetView}
                        >
                            <RotateCcw className="size-3.5" />
                        </button>
                    ) : null}
                </div>
            ) : null}
        </div>
    );
}
