import { useEffect, useRef, useState, type ReactNode } from "react";
import { Eye, EyeOff, Focus, HelpCircle, Map as MapIcon, Minus, Plus, RotateCcw, Search } from "lucide-react";
import { Tooltip } from "antd";

import { CANVAS_DOCK_BUTTON_CLASS, CANVAS_DOCK_HOVER_CLASS, CANVAS_FLOATING_DOCK_SHELL_CLASS, CANVAS_GLASS_BACKDROP_CLASS, canvasDockActiveStyle, canvasDockSurface, canvasGlassPanelSurface, canvasThemes, type CanvasBackgroundMode } from "@/lib/canvas-theme";
import { useThemeStore } from "@/stores/use-theme-store";
import { CanvasAppearanceMenu } from "./canvas-appearance-menu";
import { CanvasZoomReadout, useCanvasZoomPercent } from "./canvas-zoom-readout";

type CanvasZoomControlsProps = {
    scale: number;
    onScaleChange: (scale: number) => void;
    onFitContent?: () => void;
    isMiniMapOpen?: boolean;
    onToggleMiniMap?: () => void;
    hideNodeConnections?: boolean;
    onHideNodeConnectionsChange?: (hide: boolean) => void;
    backgroundMode?: CanvasBackgroundMode;
    showImageInfo?: boolean;
    onResetView?: () => void;
    onOpenShortcuts?: () => void;
    onBackgroundModeChange?: (mode: CanvasBackgroundMode) => void;
    onShowImageInfoChange?: (show: boolean) => void;
};

const QUICK_ZOOM_LEVELS = [0.25, 0.5, 1, 2] as const;
const MIN_SCALE = 0.05;
const MAX_SCALE = 5;
const ICON_STROKE = 1.75;

export function CanvasZoomControls({ scale, onScaleChange, onFitContent, isMiniMapOpen = false, onToggleMiniMap, hideNodeConnections = false, onHideNodeConnectionsChange, backgroundMode = "lines", showImageInfo = false, onResetView, onOpenShortcuts, onBackgroundModeChange, onShowImageInfoChange }: CanvasZoomControlsProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const rootRef = useRef<HTMLDivElement>(null);
    const triggerRef = useRef<HTMLButtonElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const [menuOpen, setMenuOpen] = useState(false);
    const percent = Math.round(scale * 100);
    const targetPercent = useCanvasZoomPercent(scale);
    const mapLabel = isMiniMapOpen ? "关闭小地图" : "打开小地图";
    const connectionLabel = hideNodeConnections ? "显示全部连线" : "隐藏全部连线";
    const dockStyle = { ...canvasDockSurface(colorTheme), color: theme.node.muted };
    const activeStyle = canvasDockActiveStyle(colorTheme);

    const commitScale = (nextScale: number) => {
        onScaleChange(Math.min(MAX_SCALE, Math.max(MIN_SCALE, nextScale)));
    };

    useEffect(() => {
        if (!menuOpen) return;
        const close = (event: PointerEvent) => {
            const target = event.target as Node;
            if (rootRef.current?.contains(target) || panelRef.current?.contains(target) || triggerRef.current?.contains(target)) return;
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

    return (
        <div
            ref={rootRef}
            data-canvas-no-zoom
            className="absolute bottom-5 left-20 z-50 flex items-center gap-1"
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <div
                className={`flex h-10 items-center rounded-full border ${CANVAS_FLOATING_DOCK_SHELL_CLASS}`}
                style={dockStyle}
                role="group"
                aria-label="画布视图控制"
            >
                {onHideNodeConnectionsChange ? (
                    <>
                        <Tooltip title={connectionLabel}>
                            <button
                                type="button"
                                aria-label={connectionLabel}
                                aria-pressed={hideNodeConnections}
                                className={CANVAS_DOCK_BUTTON_CLASS}
                                style={hideNodeConnections ? activeStyle : undefined}
                                onClick={() => onHideNodeConnectionsChange(!hideNodeConnections)}
                            >
                                {hideNodeConnections ? <EyeOff className="size-4" strokeWidth={ICON_STROKE} /> : <Eye className="size-4" strokeWidth={ICON_STROKE} />}
                            </button>
                        </Tooltip>
                        <DockDivider theme={theme} />
                    </>
                ) : null}
                <div className="relative">
                    <Tooltip title="精确缩放">
                        <button
                            ref={triggerRef}
                            type="button"
                            className={`inline-flex h-[30px] w-auto items-center gap-1 rounded-full px-2 text-xs tabular-nums [&_svg]:stroke-[1.75] ${CANVAS_DOCK_HOVER_CLASS}`}
                            style={menuOpen ? activeStyle : undefined}
                            aria-label="精确缩放"
                            aria-expanded={menuOpen}
                            aria-haspopup="dialog"
                            onClick={() => setMenuOpen((current) => !current)}
                        >
                            <Search className="size-4" strokeWidth={ICON_STROKE} />
                            <CanvasZoomReadout target={targetPercent} />
                            <span className="sr-only">{percent}%</span>
                        </button>
                    </Tooltip>
                    {menuOpen ? (
                        <div
                            ref={panelRef}
                            role="dialog"
                            aria-label="画布缩放"
                            className={`absolute bottom-[calc(100%+8px)] left-0 w-[min(212px,calc(100vw-32px))] rounded-2xl border p-1 ${CANVAS_GLASS_BACKDROP_CLASS}`}
                            style={{ ...canvasGlassPanelSurface(colorTheme), padding: 4, boxShadow: "0 24px 60px rgba(0, 0, 0, 0.2), 0 3px 10px rgba(0, 0, 0, 0.09)" }}
                            onMouseDown={(event) => event.stopPropagation()}
                            onPointerDown={(event) => event.stopPropagation()}
                        >
                            <ZoomMenuItem icon={<Plus className="size-4" strokeWidth={ICON_STROKE} />} label="放大" onClick={() => commitScale(scale + 0.1)} />
                            <ZoomMenuItem icon={<Minus className="size-4" strokeWidth={ICON_STROKE} />} label="缩小" onClick={() => commitScale(scale - 0.1)} />
                            <div className="my-1 border-t" style={{ borderColor: theme.toolbar.glassBorder }} />
                            {onFitContent ? (
                                <ZoomMenuItem
                                    icon={<Focus className="size-4" strokeWidth={ICON_STROKE} />}
                                    label="适应画布"
                                    onClick={() => {
                                        onFitContent();
                                        setMenuOpen(false);
                                    }}
                                />
                            ) : null}
                            <ZoomMenuItem icon={<RotateCcw className="size-4" strokeWidth={ICON_STROKE} />} label="缩放到 100%" onClick={() => commitScale(1)} />
                            <div className="my-1 border-t" style={{ borderColor: theme.toolbar.glassBorder }} />
                            <div className="flex items-center gap-2 p-2">
                                <input
                                    type="range"
                                    min="5"
                                    max="500"
                                    step="1"
                                    value={percent}
                                    className="min-w-0 flex-1"
                                    style={{ accentColor: theme.node.activeStroke }}
                                    onChange={(event) => commitScale(Number(event.target.value) / 100)}
                                    aria-label="精确缩放画布"
                                />
                                <span className="min-w-[4ch] text-right text-xs tabular-nums" style={{ color: theme.node.muted }}>
                                    {percent}%
                                </span>
                            </div>
                            <div className="grid grid-cols-4 gap-1 px-1 pb-1">
                                {QUICK_ZOOM_LEVELS.map((level) => (
                                    <button
                                        key={level}
                                        type="button"
                                        className={`h-7 rounded-[8px] text-xs tabular-nums ${CANVAS_DOCK_HOVER_CLASS}`}
                                        style={{ color: Math.abs(scale - level) < 0.005 ? theme.node.text : theme.node.muted }}
                                        onClick={() => commitScale(level)}
                                    >
                                        {Math.round(level * 100)}%
                                    </button>
                                ))}
                            </div>
                        </div>
                    ) : null}
                </div>
                {onToggleMiniMap ? (
                    <>
                        <DockDivider theme={theme} />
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
                    </>
                ) : null}
                {onBackgroundModeChange && onShowImageInfoChange ? (
                    <>
                        <DockDivider theme={theme} />
                        <CanvasAppearanceMenu
                            backgroundMode={backgroundMode}
                            showImageInfo={showImageInfo}
                            onBackgroundModeChange={onBackgroundModeChange}
                            onShowImageInfoChange={onShowImageInfoChange}
                        />
                    </>
                ) : null}
                {onResetView ? (
                    <>
                        <DockDivider theme={theme} />
                        <Tooltip title="重置视图">
                            <button type="button" aria-label="重置视图" className={CANVAS_DOCK_BUTTON_CLASS} onClick={onResetView}>
                                <Focus className="size-4" strokeWidth={ICON_STROKE} />
                            </button>
                        </Tooltip>
                    </>
                ) : null}
                {onOpenShortcuts ? (
                    <Tooltip title="快捷键">
                        <button type="button" aria-label="快捷键" className={CANVAS_DOCK_BUTTON_CLASS} onClick={onOpenShortcuts}>
                            <HelpCircle className="size-4" strokeWidth={ICON_STROKE} />
                        </button>
                    </Tooltip>
                ) : null}
            </div>
        </div>
    );
}

function DockDivider({ theme }: { theme: (typeof canvasThemes)[keyof typeof canvasThemes] }) {
    return <span className="mx-1 h-4 w-px shrink-0" style={{ background: theme.toolbar.glassBorder }} aria-hidden="true" />;
}

function ZoomMenuItem({ icon, label, onClick }: { icon: ReactNode; label: string; onClick: () => void }) {
    return (
        <button
            type="button"
            className={`flex h-8 w-full items-center gap-2 rounded-[8px] px-2 text-left text-sm ${CANVAS_DOCK_HOVER_CLASS}`}
            onClick={onClick}
        >
            {icon}
            <span>{label}</span>
        </button>
    );
}
