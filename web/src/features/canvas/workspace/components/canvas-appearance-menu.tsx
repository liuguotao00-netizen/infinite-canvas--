import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { CircleDashed, CircleDot, Grid2x2, Info, Moon, Palette, Square, Sun } from "lucide-react";
import { Segmented, Switch, Tooltip } from "antd";

import {
    CANVAS_CONNECTION_STYLE_OPTIONS,
    normalizeCanvasConnectionStyle,
    type CanvasConnectionStyle,
} from "@/features/canvas/lib/canvas-connection-geometry";
import { CANVAS_DOCK_BUTTON_CLASS, CANVAS_GLASS_BACKDROP_CLASS, canvasDockActiveStyle, canvasGlassSurface, canvasThemes, type CanvasBackgroundMode, type CanvasColorTheme } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { AnimatedThemeToggler } from "@/shared/components/ui/animated-theme-toggler";

type CanvasAppearanceMenuProps = {
    backgroundMode: CanvasBackgroundMode;
    showImageInfo: boolean;
    onBackgroundModeChange: (mode: CanvasBackgroundMode) => void;
    onShowImageInfoChange: (show: boolean) => void;
    hideNodeConnections?: boolean;
    onHideNodeConnectionsChange?: (hide: boolean) => void;
    connectionStyle?: CanvasConnectionStyle;
    onConnectionStyleChange?: (style: CanvasConnectionStyle) => void;
};

export function CanvasAppearanceMenu({
    backgroundMode,
    showImageInfo,
    onBackgroundModeChange,
    onShowImageInfoChange,
    hideNodeConnections = false,
    onHideNodeConnectionsChange,
    connectionStyle = "bezier",
    onConnectionStyleChange,
}: CanvasAppearanceMenuProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const setTheme = useThemeStore((state) => state.setTheme);
    const theme = canvasThemes[colorTheme];
    const activeStyle = canvasDockActiveStyle(colorTheme);
    const rootRef = useRef<HTMLDivElement>(null);
    const dialogRef = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);
    const [dialogPos, setDialogPos] = useState({ left: 0, bottom: 0 });
    const resolvedConnectionStyle = normalizeCanvasConnectionStyle(connectionStyle);

    useLayoutEffect(() => {
        if (!open) return;
        const box = rootRef.current?.getBoundingClientRect();
        if (!box) return;
        const width = 248;
        setDialogPos({
            left: Math.max(16, Math.min(box.left, window.innerWidth - width - 16)),
            bottom: Math.max(16, window.innerHeight - box.top + 14),
        });
    }, [open]);

    useEffect(() => {
        if (!open) return;
        const close = (event: PointerEvent) => {
            const target = event.target as Node;
            if (rootRef.current?.contains(target) || dialogRef.current?.contains(target)) return;
            setOpen(false);
        };
        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.stopPropagation();
            setOpen(false);
        };
        document.addEventListener("pointerdown", close, true);
        document.addEventListener("keydown", closeOnEscape, true);
        return () => {
            document.removeEventListener("pointerdown", close, true);
            document.removeEventListener("keydown", closeOnEscape, true);
        };
    }, [open]);

    return (
        <div ref={rootRef} className="relative">
            <Tooltip title="画布外观">
                <button
                    type="button"
                    aria-label="画布外观"
                    aria-haspopup="dialog"
                    aria-expanded={open}
                    className={CANVAS_DOCK_BUTTON_CLASS}
                    style={open ? activeStyle : undefined}
                    onClick={() => setOpen((current) => !current)}
                >
                    <Palette className="size-4" strokeWidth={1.75} />
                </button>
            </Tooltip>
            {open
                ? createPortal(
                <div
                    ref={dialogRef}
                    role="dialog"
                    aria-label="画布外观"
                    className={`fixed z-[80] w-[248px] rounded-xl border p-2.5 shadow-xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
                    style={{ ...canvasGlassSurface(colorTheme), left: dialogPos.left, bottom: dialogPos.bottom }}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                    onWheel={(event) => event.stopPropagation()}
                >
                    <div className="px-1 pb-2 text-sm font-medium opacity-65">画布外观</div>
                    <div className="px-1 pb-1.5 text-[11px] font-medium opacity-50">主题模式</div>
                    <div className="grid grid-cols-2 gap-1 rounded-lg p-1" style={{ background: theme.toolbar.itemHover }}>
                        <CanvasThemeButton colorTheme={colorTheme} targetTheme="light" onThemeChange={setTheme}>
                            <Sun className="size-4" />
                            浅色
                        </CanvasThemeButton>
                        <CanvasThemeButton colorTheme={colorTheme} targetTheme="dark" onThemeChange={setTheme}>
                            <Moon className="size-4" />
                            深色
                        </CanvasThemeButton>
                    </div>
                    <div className="mt-3 px-1 pb-1.5 text-[11px] font-medium opacity-50">网格样式</div>
                    <Segmented
                        className="w-full !p-1 [&_.ant-segmented-group]:!flex [&_.ant-segmented-item]:!min-h-8 [&_.ant-segmented-item]:!flex-1 [&_.ant-segmented-item-label]:!min-h-8 [&_.ant-segmented-item-label]:!leading-8"
                        value={backgroundMode}
                        onChange={(value) => onBackgroundModeChange(value as CanvasBackgroundMode)}
                        options={[
                            {
                                value: "dots",
                                label: (
                                    <span className="inline-flex items-center gap-1.5">
                                        <CircleDot className="size-4" />点
                                    </span>
                                ),
                            },
                            {
                                value: "lines",
                                label: (
                                    <span className="inline-flex items-center gap-1.5">
                                        <Grid2x2 className="size-4" />线
                                    </span>
                                ),
                            },
                            {
                                value: "blank",
                                label: (
                                    <span className="inline-flex items-center gap-1.5">
                                        <Square className="size-4" />
                                        空白
                                    </span>
                                ),
                            },
                        ]}
                    />
                    {onConnectionStyleChange ? (
                        <>
                            <div className="mt-3 px-1 pb-1.5 text-[11px] font-medium opacity-50">连线样式</div>
                            <Segmented
                                aria-label="连线样式"
                                data-canvas-connection-style={resolvedConnectionStyle}
                                className="w-full !p-1 [&_.ant-segmented-group]:!flex [&_.ant-segmented-item]:!min-h-8 [&_.ant-segmented-item]:!flex-1 [&_.ant-segmented-item-label]:!min-h-8 [&_.ant-segmented-item-label]:!leading-8"
                                value={resolvedConnectionStyle}
                                disabled={hideNodeConnections}
                                onChange={(value) => onConnectionStyleChange(value as CanvasConnectionStyle)}
                                options={CANVAS_CONNECTION_STYLE_OPTIONS.map((option) => ({
                                    value: option.value,
                                    label: (
                                        <span className="inline-flex items-center gap-1">
                                            <ConnectionStyleIcon style={option.value} />
                                            <span>{option.label}</span>
                                        </span>
                                    ),
                                }))}
                            />
                        </>
                    ) : null}
                    <div className="mt-3 space-y-0.5">
                        {onHideNodeConnectionsChange ? (
                            <div className="flex items-center justify-between gap-3 rounded-lg px-1.5 py-1">
                                <span className="inline-flex min-w-0 items-center gap-1.5 text-[11px] font-medium opacity-65">
                                    <CircleDashed className="size-3.5" />
                                    隐藏连线
                                </span>
                                <Switch
                                    size="small"
                                    aria-label="隐藏连线"
                                    checked={hideNodeConnections}
                                    onChange={(checked) => onHideNodeConnectionsChange(checked)}
                                />
                            </div>
                        ) : null}
                        <div className="flex items-center justify-between gap-3 rounded-lg px-1.5 py-1">
                            <span className="inline-flex min-w-0 items-center gap-1.5 text-[11px] font-medium opacity-65">
                                <Info className="size-3.5" />
                                图片信息
                            </span>
                            <Switch size="small" checked={showImageInfo} onChange={(checked) => onShowImageInfoChange(checked)} />
                        </div>
                    </div>
                </div>,
                document.body,
            )
            : null}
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
        <svg viewBox="0 0 24 24" className="size-3.5 shrink-0" fill="none" stroke="currentColor" strokeWidth={1.75} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d={pathD} />
            <circle cx="4.5" cy="18" r="1.75" fill="currentColor" stroke="none" />
            <circle cx="19.5" cy="6" r="1.75" fill="currentColor" stroke="none" />
        </svg>
    );
}

function CanvasThemeButton({ colorTheme, targetTheme, onThemeChange, children }: { colorTheme: CanvasColorTheme; targetTheme: CanvasColorTheme; onThemeChange: (theme: CanvasColorTheme) => void; children: ReactNode }) {
    const theme = canvasThemes[colorTheme];
    const active = colorTheme === targetTheme;
    const activeStyle = colorTheme === "light" ? { background: "#111111", color: "#ffffff" } : { background: theme.toolbar.activeBg, color: theme.toolbar.activeText };

    return (
        <AnimatedThemeToggler
            theme={colorTheme}
            targetTheme={targetTheme}
            onThemeChange={onThemeChange}
            className="inline-flex h-8 min-w-0 items-center justify-center gap-1.5 rounded-md px-2 text-sm transition"
            style={active ? activeStyle : { color: theme.toolbar.item }}
            aria-label={`切换到${targetTheme === "dark" ? "深色" : "浅色"}主题`}
            title={`切换到${targetTheme === "dark" ? "深色" : "浅色"}主题`}
        >
            {children}
        </AnimatedThemeToggler>
    );
}
