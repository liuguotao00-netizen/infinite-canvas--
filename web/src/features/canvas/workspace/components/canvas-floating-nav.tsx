import { useState, type CSSProperties, type ReactNode } from "react";
import { BookOpen, Folder, Layers3, Plus, type LucideIcon } from "lucide-react";
import { Popover, Tooltip } from "antd";

import {
    CANVAS_DOCK_BUTTON_CLASS,
    CANVAS_FLOATING_DOCK_SHELL_CLASS,
    CANVAS_GLASS_BACKDROP_CLASS,
    canvasDockActiveStyle,
    canvasDockSurface,
    canvasGlassFrostedSurface,
    canvasThemes,
} from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasNodeType } from "@/shared/types/canvas";
import { NodeCreateMenuList } from "./canvas-node-create-menus";

import type { CanvasSidePanelTab } from "./canvas-side-panel";

export type CanvasFloatingNavTab = CanvasSidePanelTab;

type CanvasFloatingNavProps = {
    activeTab: CanvasFloatingNavTab;
    panelOpen: boolean;
    onSelectTab: (tab: CanvasFloatingNavTab) => void;
    onCreateNode?: (type: CanvasNodeType) => void;
    onUpload?: () => void;
    onOpenAssetLibrary?: () => void;
    onOpenAnchorCardLibrary?: () => void;
    onOpenPoseLibrary?: () => void;
    onOpenDrawingBoard?: () => void;
};

const PANEL_ITEMS: Array<{ tab: CanvasFloatingNavTab; label: string; icon: LucideIcon }> = [
    { tab: "canvas", label: "画布节点", icon: Layers3 },
    { tab: "assets", label: "资产", icon: Folder },
    { tab: "prompts", label: "提示词库", icon: BookOpen },
];

export function CanvasFloatingNav({
    activeTab,
    panelOpen,
    onSelectTab,
    onCreateNode,
    onUpload,
    onOpenAssetLibrary,
    onOpenAnchorCardLibrary,
    onOpenPoseLibrary,
    onOpenDrawingBoard,
}: CanvasFloatingNavProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const [createMenuOpen, setCreateMenuOpen] = useState(false);
    const shellStyle = { ...canvasDockSurface(colorTheme), color: theme.node.muted };
    const activeStyle = canvasDockActiveStyle(colorTheme);
    const hasCreateAction = Boolean(onCreateNode && onUpload && onOpenAssetLibrary);

    return (
        <div data-canvas-floating-nav className="pointer-events-none absolute inset-y-0 left-0 z-[70] flex items-center pl-4" data-canvas-no-zoom>
            <nav
                className={`pointer-events-auto relative flex w-10 flex-col items-center gap-0.5 ${CANVAS_FLOATING_DOCK_SHELL_CLASS}`}
                style={shellStyle}
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                {hasCreateAction ? (
                    <>
                        <Popover
                            trigger="click"
                            placement="rightTop"
                            arrow={false}
                            open={createMenuOpen}
                            onOpenChange={setCreateMenuOpen}
                            destroyOnHidden
                            styles={{ container: { padding: 0, background: "transparent", boxShadow: "none" } }}
                            content={
                                <div
                                    className={`w-[260px] rounded-[16px] border p-2 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
                                    data-canvas-no-zoom
                                    data-canvas-wheel-intent
                                    style={{
                                        ...canvasGlassFrostedSurface(colorTheme),
                                        background: colorTheme === "dark" ? "rgba(24, 24, 27, 0.94)" : "rgba(255, 255, 255, 0.96)",
                                    }}
                                    onMouseDown={(event) => event.stopPropagation()}
                                    onPointerDown={(event) => event.stopPropagation()}
                                    onWheel={(event) => event.stopPropagation()}
                                >
                                    <div className="mb-1 px-2 py-0.5 text-xs font-semibold" style={{ color: theme.node.muted }}>
                                        添加节点
                                    </div>
                                    <NodeCreateMenuList
                                        onCreate={(type) => {
                                            setCreateMenuOpen(false);
                                            onCreateNode?.(type);
                                        }}
                                        onUpload={() => {
                                            setCreateMenuOpen(false);
                                            onUpload?.();
                                        }}
                                        onOpenAssetLibrary={() => {
                                            setCreateMenuOpen(false);
                                            onOpenAssetLibrary?.();
                                        }}
                                        onOpenAnchorCardLibrary={
                                            onOpenAnchorCardLibrary
                                                ? () => {
                                                      setCreateMenuOpen(false);
                                                      onOpenAnchorCardLibrary();
                                                  }
                                                : undefined
                                        }
                                        onOpenPoseLibrary={
                                            onOpenPoseLibrary
                                                ? () => {
                                                      setCreateMenuOpen(false);
                                                      onOpenPoseLibrary();
                                                  }
                                                : undefined
                                        }
                                        onOpenDrawingBoard={
                                            onOpenDrawingBoard
                                                ? () => {
                                                      setCreateMenuOpen(false);
                                                      onOpenDrawingBoard();
                                                  }
                                                : undefined
                                        }
                                    />
                                </div>
                            }
                        >
                            <Tooltip title="添加节点" placement="right" open={createMenuOpen ? false : undefined}>
                                <button
                                    type="button"
                                    aria-label="添加节点"
                                    aria-haspopup="menu"
                                    aria-expanded={createMenuOpen}
                                    className={CANVAS_DOCK_BUTTON_CLASS}
                                    style={createMenuOpen ? activeStyle : { color: theme.node.text }}
                                >
                                    <Plus className="size-4" strokeWidth={2} />
                                </button>
                            </Tooltip>
                        </Popover>
                        <span
                            className="my-0.5 h-px w-5 shrink-0"
                            style={{ background: theme.toolbar.glassBorder }}
                            aria-hidden="true"
                        />
                    </>
                ) : null}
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
