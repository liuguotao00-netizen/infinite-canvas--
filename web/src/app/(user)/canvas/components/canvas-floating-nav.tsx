"use client";

import { useEffect, useRef, useState, type ReactNode } from "react";
import { BookOpen, CircleDot, Eye, EyeOff, Focus, Folder, Grid2x2, HelpCircle, Info, Layers3, Moon, Palette, Square, Sun, type LucideIcon } from "lucide-react";
import { Segmented, Switch, Tooltip } from "antd";

import { canvasThemes, type CanvasBackgroundMode, type CanvasColorTheme } from "@/lib/canvas-theme";
import { cn } from "@/lib/utils";
import { useThemeStore } from "@/stores/use-theme-store";
import { AnimatedThemeToggler } from "@/components/ui/animated-theme-toggler";

import type { CanvasSidePanelTab } from "./canvas-side-panel";

export type CanvasFloatingNavTab = CanvasSidePanelTab;

type CanvasFloatingNavProps = {
    activeTab: CanvasFloatingNavTab;
    panelOpen: boolean;
    hideNodeConnections?: boolean;
    backgroundMode: CanvasBackgroundMode;
    showImageInfo: boolean;
    onSelectTab: (tab: CanvasFloatingNavTab) => void;
    onResetView: () => void;
    onOpenShortcuts: () => void;
    onHideNodeConnectionsChange?: (hide: boolean) => void;
    onBackgroundModeChange: (mode: CanvasBackgroundMode) => void;
    onShowImageInfoChange: (show: boolean) => void;
};

const PANEL_ITEMS: Array<{ tab: CanvasFloatingNavTab; label: string; icon: LucideIcon }> = [
    { tab: "canvas", label: "画布节点", icon: Layers3 },
    { tab: "assets", label: "资产", icon: Folder },
    { tab: "prompts", label: "提示词库", icon: BookOpen },
];

const ACTION_ITEMS: Array<{ id: "reset" | "shortcuts"; label: string; icon: LucideIcon }> = [
    { id: "reset", label: "重置视图", icon: Focus },
    { id: "shortcuts", label: "快捷键", icon: HelpCircle },
];

export function CanvasFloatingNav({
    activeTab,
    panelOpen,
    hideNodeConnections = false,
    backgroundMode,
    showImageInfo,
    onSelectTab,
    onResetView,
    onOpenShortcuts,
    onHideNodeConnectionsChange,
    onBackgroundModeChange,
    onShowImageInfoChange,
}: CanvasFloatingNavProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const setTheme = useThemeStore((state) => state.setTheme);
    const theme = canvasThemes[colorTheme];
    const rootRef = useRef<HTMLDivElement>(null);
    const [appearanceOpen, setAppearanceOpen] = useState(false);
    const shellStyle = {
        background: colorTheme === "dark" ? "rgba(24,24,27,.88)" : "rgba(251,250,247,.92)",
        borderColor: theme.toolbar.border,
        boxShadow: colorTheme === "dark" ? "0 18px 48px rgba(0,0,0,.42)" : "0 16px 40px rgba(24,24,27,.14)",
        color: theme.toolbar.item,
    };
    const connectionLabel = hideNodeConnections ? "显示全部连线" : "隐藏节点连线";

    useEffect(() => {
        if (!appearanceOpen) return;
        const close = (event: PointerEvent) => {
            if (rootRef.current?.contains(event.target as Node)) return;
            setAppearanceOpen(false);
        };
        document.addEventListener("pointerdown", close, true);
        return () => document.removeEventListener("pointerdown", close, true);
    }, [appearanceOpen]);

    return (
        <div ref={rootRef} className="pointer-events-none absolute inset-y-0 left-0 z-[70] flex items-center pl-4" data-canvas-no-zoom>
            <nav
                className="pointer-events-auto relative flex w-14 flex-col items-center gap-1 rounded-full border px-1.5 py-2 backdrop-blur-xl"
                style={shellStyle}
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                {PANEL_ITEMS.map((item) => {
                    const Icon = item.icon;
                    return (
                        <NavIconButton
                            key={item.tab}
                            label={item.label}
                            active={panelOpen && activeTab === item.tab}
                            activeBg={theme.toolbar.activeBg}
                            activeColor={theme.toolbar.activeText}
                            onClick={() => {
                                setAppearanceOpen(false);
                                onSelectTab(item.tab);
                            }}
                        >
                            <Icon className="size-5" />
                        </NavIconButton>
                    );
                })}

                <div className="my-1.5 h-px w-7" style={{ background: theme.toolbar.border }} />

                {onHideNodeConnectionsChange ? (
                    <NavIconButton
                        label={connectionLabel}
                        active={hideNodeConnections}
                        activeBg={theme.toolbar.activeBg}
                        activeColor={theme.toolbar.activeText}
                        onClick={() => onHideNodeConnectionsChange(!hideNodeConnections)}
                    >
                        {hideNodeConnections ? <EyeOff className="size-5" /> : <Eye className="size-5" />}
                    </NavIconButton>
                ) : null}

                <NavIconButton
                    label="画布外观"
                    active={appearanceOpen}
                    activeBg={theme.toolbar.activeBg}
                    activeColor={theme.toolbar.activeText}
                    onClick={() => setAppearanceOpen((open) => !open)}
                >
                    <Palette className="size-5" />
                </NavIconButton>

                {ACTION_ITEMS.map((item) => {
                    const Icon = item.icon;
                    return (
                        <NavIconButton
                            key={item.id}
                            label={item.label}
                            activeBg={theme.toolbar.activeBg}
                            activeColor={theme.toolbar.activeText}
                            onClick={() => {
                                setAppearanceOpen(false);
                                if (item.id === "reset") onResetView();
                                else onOpenShortcuts();
                            }}
                        >
                            <Icon className="size-5" />
                        </NavIconButton>
                    );
                })}

                {appearanceOpen ? (
                    <div
                        className="absolute left-[calc(100%+12px)] top-1/2 z-30 w-[248px] -translate-y-1/2 rounded-xl border p-2.5 shadow-xl backdrop-blur"
                        style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.toolbar.item }}
                        onMouseDown={(event) => event.stopPropagation()}
                        onPointerDown={(event) => event.stopPropagation()}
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
                        <div className="mt-3 flex items-center justify-between gap-3 rounded-lg px-1.5 py-1">
                            <span className="inline-flex min-w-0 items-center gap-1.5 text-[11px] font-medium opacity-65">
                                <Info className="size-3.5" />
                                图片信息
                            </span>
                            <Switch size="small" checked={showImageInfo} onChange={onShowImageInfoChange} />
                        </div>
                    </div>
                ) : null}
            </nav>
        </div>
    );
}

function NavIconButton({
    label,
    children,
    active,
    activeBg,
    activeColor,
    onClick,
}: {
    label: string;
    children: ReactNode;
    active?: boolean;
    activeBg: string;
    activeColor: string;
    onClick: () => void;
}) {
    return (
        <Tooltip title={label} placement="right">
            <button
                type="button"
                aria-label={label}
                onClick={onClick}
                className={cn("grid size-11 place-items-center rounded-full transition", !active && "hover:bg-black/5 dark:hover:bg-white/10")}
                style={active ? { background: activeBg, color: activeColor } : undefined}
            >
                {children}
            </button>
        </Tooltip>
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
