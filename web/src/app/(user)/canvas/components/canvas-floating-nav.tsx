"use client";

import type { ReactNode } from "react";
import { BookOpen, Eye, EyeOff, Focus, Folder, HelpCircle, Layers3, type LucideIcon } from "lucide-react";
import { Tooltip } from "antd";

import { canvasThemes } from "@/lib/canvas-theme";
import { cn } from "@/lib/utils";
import { useThemeStore } from "@/stores/use-theme-store";

import type { CanvasSidePanelTab } from "./canvas-side-panel";

export type CanvasFloatingNavTab = CanvasSidePanelTab;

type CanvasFloatingNavProps = {
    activeTab: CanvasFloatingNavTab;
    panelOpen: boolean;
    hideNodeConnections?: boolean;
    onSelectTab: (tab: CanvasFloatingNavTab) => void;
    onResetView: () => void;
    onOpenShortcuts: () => void;
    onHideNodeConnectionsChange?: (hide: boolean) => void;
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
    onSelectTab,
    onResetView,
    onOpenShortcuts,
    onHideNodeConnectionsChange,
}: CanvasFloatingNavProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const shellStyle = {
        background: colorTheme === "dark" ? "rgba(28,25,23,.88)" : "rgba(251,250,247,.92)",
        borderColor: theme.toolbar.border,
        boxShadow: colorTheme === "dark" ? "0 18px 48px rgba(0,0,0,.42)" : "0 16px 40px rgba(28,25,23,.14)",
        color: theme.toolbar.item,
    };
    const connectionLabel = hideNodeConnections ? "显示全部连线" : "隐藏节点连线";

    return (
        <div className="pointer-events-none absolute inset-y-0 left-0 z-[70] flex items-center pl-4" data-canvas-no-zoom>
            <nav
                className="pointer-events-auto flex w-14 flex-col items-center gap-1 rounded-full border px-1.5 py-2 backdrop-blur-xl"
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
                            onClick={() => onSelectTab(item.tab)}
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

                {ACTION_ITEMS.map((item) => {
                    const Icon = item.icon;
                    return (
                        <NavIconButton
                            key={item.id}
                            label={item.label}
                            activeBg={theme.toolbar.activeBg}
                            activeColor={theme.toolbar.activeText}
                            onClick={item.id === "reset" ? onResetView : onOpenShortcuts}
                        >
                            <Icon className="size-5" />
                        </NavIconButton>
                    );
                })}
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
