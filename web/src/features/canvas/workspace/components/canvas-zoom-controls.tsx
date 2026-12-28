import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { createPortal } from "react-dom";
import { CircleDashed, Focus, Grip, HelpCircle, Map as MapIcon, Minus, Plus, RotateCcw, Search } from "lucide-react";
import { Tooltip } from "antd";

import { CANVAS_CONNECTION_STYLE_OPTIONS, normalizeCanvasConnectionStyle, type CanvasConnectionStyle } from "@/features/canvas/lib/canvas-connection-geometry";
import { CANVAS_MAX_SCALE, CANVAS_MIN_SCALE, CANVAS_VIEW_CONTROLS_BOTTOM_CLASS, CANVAS_VIEW_CONTROLS_LEFT_CLASS } from "@/features/canvas/lib/canvas-view-controls";
import { subscribeCanvasViewportPreview, registerCanvasScreenControl } from "@/features/canvas/viewport/live";
import { CANVAS_DOCK_BUTTON_CLASS, CANVAS_DOCK_HOVER_CLASS, CANVAS_FLOATING_DOCK_SHELL_CLASS, CANVAS_GLASS_BACKDROP_CLASS, canvasDockActiveStyle, canvasDockSurface, canvasGlassPanelSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasZoomReadout, useCanvasZoomPercent } from "./canvas-zoom-readout";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";

type CanvasZoomControlsProps = {
    scale: number;
    onScaleChange: (scale: number) => void;
    onFitContent?: () => void;
    onAutoArrange?: () => void;
    isMiniMapOpen?: boolean;
    onToggleMiniMap?: () => void;
    hideNodeConnections?: boolean;
    onHideNodeConnectionsChange?: (hide: boolean) => void;
    connectionStyle?: CanvasConnectionStyle;
    onConnectionStyleChange?: (style: CanvasConnectionStyle) => void;
    onOpenShortcuts?: () => void;
    containerRef?: RefObject<HTMLDivElement | null>;
    className?: string;
};

const QUICK_ZOOM_LEVELS = [0.25, 0.5, 1, 2] as const;
const ICON_STROKE = 1.75;

export function CanvasZoomControls({
    scale,
    onScaleChange,
    onFitContent,
    onAutoArrange,
    isMiniMapOpen = false,
    onToggleMiniMap,
    hideNodeConnections = false,
    onHideNodeConnectionsChange,
    connectionStyle = "bezier",
    onConnectionStyleChange,
    onOpenShortcuts,
    containerRef,
    className,
}: CanvasZoomControlsProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const rootRef = useRef<HTMLDivElement>(null);
    const overlayLayer = useCanvasOverlayLayer("zoom-controls");
    const liveScaleRef = useRef(scale);
    const rangeRef = useRef<HTMLInputElement>(null);
    const panelLabelRef = useRef<HTMLSpanElement>(null);
    const triggerRef = useRef<HTMLButtonElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const panelId = useId();
    const scaleDescriptionId = useId();
    const targetPercent = useCanvasZoomPercent(scale);
    const [menuOpen, setMenuOpen] = useState(false);
    const [menuPos, setMenuPos] = useState({ left: 0, bottom: 0 });
    const dockStyle = { ...canvasDockSurface(colorTheme), color: theme.node.muted };
    const activeStyle = canvasDockActiveStyle(colorTheme);
    const modifier = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘" : "Ctrl ";
    const mapLabel = isMiniMapOpen ? "关闭小地图" : "打开小地图";
    const connectionLabel = hideNodeConnections ? "显示全部连线" : "设置隐藏节点连线";
    const resolvedConnectionStyle = normalizeCanvasConnectionStyle(connectionStyle);
    const currentStyleIndex = CANVAS_CONNECTION_STYLE_OPTIONS.findIndex((item) => item.value === resolvedConnectionStyle);
    const currentStyleOption = CANVAS_CONNECTION_STYLE_OPTIONS[currentStyleIndex] ?? CANVAS_CONNECTION_STYLE_OPTIONS[0]!;
    const nextStyleOption = CANVAS_CONNECTION_STYLE_OPTIONS[(currentStyleIndex + 1) % CANVAS_CONNECTION_STYLE_OPTIONS.length] ?? CANVAS_CONNECTION_STYLE_OPTIONS[0]!;
    const connectionStyleLabel = `连线样式：${currentStyleOption.label}（点击切换${nextStyleOption.label}）`;

    const updateScaleDisplay = useCallback(
        (nextScale: number) => {
            const previousPercent = Math.round(liveScaleRef.current * 100);
            liveScaleRef.current = nextScale;
            const percent = Math.round(nextScale * 100);
            if (percent === previousPercent) return;
            targetPercent.set(percent);
            if (rangeRef.current && rangeRef.current.value !== String(percent)) rangeRef.current.value = String(percent);
            if (panelLabelRef.current && panelLabelRef.current.textContent !== `${percent}%`) panelLabelRef.current.textContent = `${percent}%`;
        },
        [targetPercent],
    );

    const commitScale = (nextScale: number) => {
        const clamped = Math.min(CANVAS_MAX_SCALE, Math.max(CANVAS_MIN_SCALE, nextScale));
        updateScaleDisplay(clamped);
        onScaleChange(clamped);
    };

    useEffect(() => updateScaleDisplay(scale), [scale, updateScaleDisplay]);

    useEffect(() => registerCanvasScreenControl(containerRef?.current ?? null, rootRef.current), [containerRef]);

    useEffect(() => {
        const container = containerRef?.current;
        if (!container) return;
        return subscribeCanvasViewportPreview(container, (viewport) => updateScaleDisplay(viewport.k));
    }, [containerRef, updateScaleDisplay]);

    useLayoutEffect(() => {
        if (!menuOpen) return;
        const box = triggerRef.current?.getBoundingClientRect();
        if (!box) return;
        const width = 212;
        setMenuPos({
            left: Math.max(16, Math.min(box.left, window.innerWidth - width - 16)),
            bottom: Math.max(16, window.innerHeight - box.top + 8),
        });
    }, [menuOpen]);

    useEffect(() => {
        if (!menuOpen) return;
        panelRef.current?.querySelector("button")?.focus({ preventScroll: true });
        const close = (event: PointerEvent) => {
            const target = event.target as Node;
            if (panelRef.current?.contains(target) || triggerRef.current?.contains(target)) return;
            setMenuOpen(false);
        };
        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.stopPropagation();
            setMenuOpen(false);
            triggerRef.current?.focus({ preventScroll: true });
        };
        document.addEventListener("pointerdown", close, true);
        document.addEventListener("keydown", closeOnEscape, true);
        return () => {
            document.removeEventListener("pointerdown", close, true);
            document.removeEventListener("keydown", closeOnEscape, true);
        };
    }, [menuOpen]);

    const helpButton = onOpenShortcuts ? (
        <Tooltip title="画布快捷键">
            <button
                type="button"
                aria-label="画布快捷键"
                title="画布快捷键"
                className={`grid size-10 shrink-0 place-items-center rounded-full border ${CANVAS_FLOATING_DOCK_SHELL_CLASS}`}
                style={dockStyle}
                onClick={onOpenShortcuts}
            >
                <HelpCircle className="size-4" strokeWidth={ICON_STROKE} />
            </button>
        </Tooltip>
    ) : null;

    return (
        <div
            ref={rootRef}
            data-canvas-no-zoom
            data-canvas-zoom-controls
            className={`absolute flex items-end gap-2 ${CANVAS_VIEW_CONTROLS_BOTTOM_CLASS} ${CANVAS_VIEW_CONTROLS_LEFT_CLASS}${className ? ` ${className}` : ""}`}
            style={{ zIndex: overlayLayer.zIndex }}
            onPointerDownCapture={overlayLayer.activate}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <div className={`flex h-10 items-center rounded-full border ${CANVAS_FLOATING_DOCK_SHELL_CLASS}`} style={dockStyle} role="group" aria-label="画布视图控制">
                {onAutoArrange ? (
                    <Tooltip title="自动整理节点">
                        <button type="button" aria-label="自动整理节点" title="自动整理节点" className={CANVAS_DOCK_BUTTON_CLASS} onClick={onAutoArrange}>
                            <Grip className="size-4" strokeWidth={ICON_STROKE} />
                        </button>
                    </Tooltip>
                ) : null}
                {onHideNodeConnectionsChange ? (
                    <Tooltip title={connectionLabel}>
                        <button
                            type="button"
                            aria-label={connectionLabel}
                            title={connectionLabel}
                            aria-pressed={hideNodeConnections}
                            className={CANVAS_DOCK_BUTTON_CLASS}
                            style={hideNodeConnections ? activeStyle : undefined}
                            onClick={() => onHideNodeConnectionsChange(!hideNodeConnections)}
                        >
                            <CircleDashed className="size-4" strokeWidth={ICON_STROKE} />
                        </button>
                    </Tooltip>
                ) : null}
                {onConnectionStyleChange ? (
                    <Tooltip title={connectionStyleLabel}>
                        <button
                            type="button"
                            data-canvas-connection-style={resolvedConnectionStyle}
                            aria-label={connectionStyleLabel}
                            title={connectionStyleLabel}
                            className={CANVAS_DOCK_BUTTON_CLASS}
                            onClick={() => onConnectionStyleChange(nextStyleOption.value)}
                        >
                            <ConnectionStyleIcon style={resolvedConnectionStyle} />
                        </button>
                    </Tooltip>
                ) : null}
                {onAutoArrange || onHideNodeConnectionsChange || onConnectionStyleChange ? <DockDivider theme={theme} /> : null}
                <div className="relative">
                    <Tooltip title="精确缩放">
                        <button
                            ref={triggerRef}
                            type="button"
                            className={`inline-flex h-[30px] w-auto items-center gap-1 rounded-full px-2 text-xs tabular-nums [&_svg]:stroke-[1.75] ${CANVAS_DOCK_HOVER_CLASS}`}
                            style={menuOpen ? activeStyle : undefined}
                            aria-label="精确缩放"
                            title="精确缩放"
                            aria-describedby={scaleDescriptionId}
                            aria-expanded={menuOpen}
                            aria-haspopup="dialog"
                            aria-controls={menuOpen ? panelId : undefined}
                            onClick={() => setMenuOpen((current) => !current)}
                        >
                            <Search className="size-4" strokeWidth={ICON_STROKE} />
                            <span id={scaleDescriptionId} className="sr-only">
                                {Math.round(scale * 100)}%
                            </span>
                            <CanvasZoomReadout target={targetPercent} />
                        </button>
                    </Tooltip>
                    {menuOpen
                        ? createPortal(
                        <div
                            ref={panelRef}
                            id={panelId}
                            role="dialog"
                            aria-label="画布缩放"
                            data-canvas-no-zoom
                            data-canvas-wheel-scroll
                            className={`fixed z-[90] w-[min(212px,calc(100vw-32px))] rounded-2xl border p-1 ${CANVAS_GLASS_BACKDROP_CLASS}`}
                            style={{ ...canvasGlassPanelSurface(colorTheme), left: menuPos.left, bottom: menuPos.bottom, padding: 4, boxShadow: "0 24px 60px rgba(0, 0, 0, 0.2), 0 3px 10px rgba(0, 0, 0, 0.09)" }}
                            onMouseDown={(event) => event.stopPropagation()}
                            onPointerDown={(event) => event.stopPropagation()}
                            onKeyDown={(event) => {
                                if (event.target instanceof HTMLInputElement || !["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
                                event.preventDefault();
                                event.stopPropagation();
                                const buttons = Array.from(event.currentTarget.querySelectorAll("button"));
                                const index = buttons.indexOf(event.target as HTMLButtonElement);
                                const next = event.key === "Home" ? 0 : event.key === "End" ? buttons.length - 1 : (index + (event.key === "ArrowDown" ? 1 : -1) + buttons.length) % buttons.length;
                                buttons[next]?.focus();
                            }}
                        >
                            <ZoomMenuItem icon={<Plus className="size-4" strokeWidth={ICON_STROKE} />} label="放大" shortcut={`${modifier}+`} onClick={() => commitScale(liveScaleRef.current + 0.1)} />
                            <ZoomMenuItem icon={<Minus className="size-4" strokeWidth={ICON_STROKE} />} label="缩小" shortcut={`${modifier}−`} onClick={() => commitScale(liveScaleRef.current - 0.1)} />
                            <div className="my-1 border-t" style={{ borderColor: theme.toolbar.glassBorder }} />
                            {onFitContent ? (
                                <ZoomMenuItem
                                    icon={<Focus className="size-4" strokeWidth={ICON_STROKE} />}
                                    label="适应画布"
                                    shortcut={`${modifier}2`}
                                    onClick={() => {
                                        onFitContent();
                                        setMenuOpen(false);
                                    }}
                                />
                            ) : null}
                            <ZoomMenuItem icon={<RotateCcw className="size-4" strokeWidth={ICON_STROKE} />} label="缩放到 100%" shortcut={`${modifier}0`} onClick={() => commitScale(1)} />
                            <div className="my-1 border-t" style={{ borderColor: theme.toolbar.glassBorder }} />
                            <div className="flex items-center gap-2 p-2 text-xs tabular-nums">
                                <input
                                    ref={rangeRef}
                                    type="range"
                                    min="5"
                                    max="200"
                                    step="1"
                                    defaultValue={Math.round(liveScaleRef.current * 100)}
                                    className="min-w-0 flex-1"
                                    style={{ accentColor: theme.node.activeStroke }}
                                    onChange={(event) => commitScale(Number(event.target.value) / 100)}
                                    aria-label="精确缩放画布"
                                />
                                <span ref={panelLabelRef} className="min-w-[4ch] text-right" style={{ color: theme.node.muted }}>
                                    {Math.round(liveScaleRef.current * 100)}%
                                </span>
                            </div>
                            <div className="grid grid-cols-4 gap-1 px-1 pb-1">
                                {QUICK_ZOOM_LEVELS.map((level) => (
                                    <button
                                        key={level}
                                        type="button"
                                        className={`h-7 rounded-[8px] text-xs tabular-nums ${CANVAS_DOCK_HOVER_CLASS}`}
                                        style={{ color: Math.abs(liveScaleRef.current - level) < 0.005 ? theme.node.text : theme.node.muted }}
                                        onClick={() => commitScale(level)}
                                    >
                                        {Math.round(level * 100)}%
                                    </button>
                                ))}
                            </div>
                        </div>,
                        document.body,
                    )
                    : null}
                </div>
                {onToggleMiniMap ? (
                    <Tooltip title={mapLabel}>
                        <button
                            type="button"
                            aria-label={mapLabel}
                            title={mapLabel}
                            aria-pressed={isMiniMapOpen}
                            className={CANVAS_DOCK_BUTTON_CLASS}
                            style={isMiniMapOpen ? activeStyle : undefined}
                            onClick={onToggleMiniMap}
                        >
                            <MapIcon className="size-4" strokeWidth={ICON_STROKE} />
                        </button>
                    </Tooltip>
                ) : null}
            </div>
            {helpButton}
        </div>
    );
}

function ConnectionStyleIcon({ style }: { style: CanvasConnectionStyle }) {
    const pathD =
        style === "straight"
            ? "M 5 18 L 19 6"
            : style === "step"
              ? "M 5 18 H 10 Q 12 18 12 16 V 8 Q 12 6 14 6 H 19"
              : "M 5 18 C 12 18, 12 6, 19 6";
    return (
        <svg viewBox="0 0 24 24" className="size-4" fill="none" stroke="currentColor" strokeWidth={ICON_STROKE} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d={pathD} />
            <circle cx="4.5" cy="18" r="1.75" fill="currentColor" stroke="none" />
            <circle cx="19.5" cy="6" r="1.75" fill="currentColor" stroke="none" />
        </svg>
    );
}

function DockDivider({ theme }: { theme: (typeof canvasThemes)[keyof typeof canvasThemes] }) {
    return <span className="mx-1 h-4 w-px shrink-0" style={{ background: theme.toolbar.glassBorder }} aria-hidden="true" />;
}

function ZoomMenuItem({ icon, label, shortcut, onClick }: { icon: ReactNode; label: string; shortcut?: string; onClick: () => void }) {
    return (
        <button type="button" className={`flex h-8 w-full items-center gap-2 rounded-[8px] px-2 text-left text-sm ${CANVAS_DOCK_HOVER_CLASS}`} onClick={onClick}>
            {icon}
            <span>{label}</span>
            {shortcut ? (
                <kbd className="ml-auto font-inherit text-[11px] opacity-45" style={{ font: "inherit" }}>
                    {shortcut}
                </kbd>
            ) : null}
        </button>
    );
}
