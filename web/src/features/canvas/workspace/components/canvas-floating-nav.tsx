import { type CSSProperties, type ReactNode } from "react";
import { BookOpen, Folder, Layers3, type LucideIcon } from "lucide-react";
import { Tooltip } from "antd";

import { CANVAS_DOCK_BUTTON_CLASS, canvasDockActiveStyle, canvasDockSurface, CANVAS_FLOATING_DOCK_SHELL_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";

import type { CanvasSidePanelTab } from "./canvas-side-panel";

export type CanvasFloatingNavTab = CanvasSidePanelTab;

type CanvasFloatingNavProps = {
    activeTab: CanvasFloatingNavTab;
    panelOpen: boolean;
    onSelectTab: (tab: CanvasFloatingNavTab) => void;
};

const PANEL_ITEMS: Array<{ tab: CanvasFloatingNavTab; label: string; icon: LucideIcon }> = [
    { tab: "canvas", label: "画布节点", icon: Layers3 },
    { tab: "assets", label: "资产", icon: Folder },
    { tab: "prompts", label: "提示词库", icon: BookOpen },
];

export function CanvasFloatingNav({ activeTab, panelOpen, onSelectTab }: CanvasFloatingNavProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const shellStyle = { ...canvasDockSurface(colorTheme), color: theme.node.muted };
    const activeStyle = canvasDockActiveStyle(colorTheme);

    return (
        <div data-canvas-floating-nav className="pointer-events-none absolute inset-y-0 left-0 z-[70] flex items-center pl-4" data-canvas-no-zoom>
            <nav
                className={`pointer-events-auto relative flex w-10 flex-col items-center gap-0.5 ${CANVAS_FLOATING_DOCK_SHELL_CLASS}`}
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
                            activeStyle={activeStyle}
                            onClick={() => onSelectTab(item.tab)}
                        >
                            <Icon className="size-4" strokeWidth={1.75} />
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
    activeStyle,
    onClick,
}: {
    label: string;
    children: ReactNode;
    active?: boolean;
    activeStyle: CSSProperties;
    onClick: () => void;
}) {
    return (
        <Tooltip title={label} placement="right">
            <button
                type="button"
                aria-label={label}
                aria-pressed={active}
                onClick={onClick}
                className={CANVAS_DOCK_BUTTON_CLASS}
                style={active ? activeStyle : undefined}
            >
                {children}
            </button>
        </Tooltip>
    );
}
