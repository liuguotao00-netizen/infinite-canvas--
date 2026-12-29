import type { CSSProperties, MouseEvent as ReactMouseEvent, ReactNode, RefObject } from "react";
import { useLayoutEffect, useMemo, useRef, useState } from "react";
import { Dropdown } from "antd";
import { Eraser, Hand, MoreHorizontal, MousePointer2, Redo2, Search, Settings2, Trash2, Undo2 } from "lucide-react";

import type { CanvasConnectionStyle } from "@/features/canvas/lib/canvas-connection-geometry";
import { CANVAS_DOCK_BUTTON_CLASS, canvasDockActiveStyle, canvasDockSurface, CANVAS_FLOATING_DOCK_SHELL_CLASS, canvasThemes, type CanvasBackgroundMode, type CanvasTheme } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasAppearanceMenu } from "./canvas-appearance-menu";
import { useCanvasOverlayLayout } from "./use-canvas-overlay-layout";
import { resolveCanvasToolbarLevel } from "@/features/canvas/lib/canvas-overlay-layout";

const TIER1_HIDDEN = new Set(["clear"]);
const TIER2_HIDDEN = new Set([...TIER1_HIDDEN]);
const TOOLBAR_ITEM_ORDER = ["select", "pan", "undo", "redo", "search", "delete", "appearance", "clear"];

type ToolbarActionItem = {
    id: string;
    title: string;
    label: string;
    icon: ReactNode;
    onClick?: () => void;
    active?: boolean;
    disabled?: boolean;
    danger?: boolean;
};

export function CanvasToolbar({
    selectedCount,
    canvasTool,
    canUndo,
    canRedo,
    onUndo,
    onRedo,
    onOpenSearch,
    onDelete,
    onClear,
    onCanvasToolChange,
    backgroundMode,
    showImageInfo,
    onBackgroundModeChange,
    onShowImageInfoChange,
    hideNodeConnections = false,
    onHideNodeConnectionsChange,
    connectionStyle = "bezier",
    onConnectionStyleChange,
    containerRef,
}: {
    selectedCount: number;
    canvasTool: "select" | "pan";
    canUndo: boolean;
    canRedo: boolean;
    onUndo: () => void;
    onRedo: () => void;
    onOpenSearch?: () => void;
    onDelete: () => void;
    onClear: () => void;
    onCanvasToolChange: (tool: "select" | "pan") => void;
    backgroundMode: CanvasBackgroundMode;
    showImageInfo: boolean;
    onBackgroundModeChange: (mode: CanvasBackgroundMode) => void;
    onShowImageInfoChange: (show: boolean) => void;
    hideNodeConnections?: boolean;
    onHideNodeConnectionsChange?: (hide: boolean) => void;
    connectionStyle?: CanvasConnectionStyle;
    onConnectionStyleChange?: (style: CanvasConnectionStyle) => void;
    containerRef?: RefObject<HTMLDivElement | null>;
}) {
    const wrapRef = useRef<HTMLDivElement>(null);
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const [hovered, setHovered] = useState<string | null>(null);
    const [tipX, setTipX] = useState(0);
    const [layoutLevel, setLayoutLevel] = useState(0);
    const widthCacheRef = useRef<Record<string, number>>({});
    const overlayBounds = useCanvasOverlayLayout(containerRef);
    const dockStyle = canvasDockSurface(colorTheme);
    const activeStyle = canvasDockActiveStyle(colorTheme);
    const tip = hovered ? toolLabel(hovered) : "";
    const rowStyle = containerRef
        ? { left: overlayBounds.left, width: Math.max(160, overlayBounds.right - overlayBounds.left) }
        : { left: 356, right: 16 };

    const actions = useMemo<Record<string, ToolbarActionItem>>(() => ({
        select: { id: "tool-select", title: "选择", label: "选择", icon: <MousePointer2 className="size-4" />, active: canvasTool === "select", onClick: () => onCanvasToolChange("select") },
        pan: { id: "tool-pan", title: "移动", label: "移动", icon: <Hand className="size-4" />, active: canvasTool === "pan", onClick: () => onCanvasToolChange("pan") },
        undo: { id: "tool-undo", title: "撤销", label: "撤销", icon: <Undo2 className="size-4" />, disabled: !canUndo, onClick: onUndo },
        redo: { id: "tool-redo", title: "重做", label: "重做", icon: <Redo2 className="size-4" />, disabled: !canRedo, onClick: onRedo },
        ...(onOpenSearch ? { search: { id: "tool-search", title: "搜索节点", label: "搜索节点", icon: <Search className="size-4" />, onClick: onOpenSearch } } : {}),
        ...(selectedCount ? { delete: { id: "tool-delete", title: "删除选中", label: "删除选中", icon: <Trash2 className="size-4" />, onClick: onDelete, danger: true } } : {}),
        appearance: { id: "tool-appearance", title: "画布外观", label: "画布外观", icon: <Settings2 className="size-4" />, onClick: () => undefined },
        clear: { id: "tool-clear", title: "清空画布", label: "清空画布", icon: <Eraser className="size-4" />, onClick: onClear, danger: true },
    }), [canvasTool, canRedo, canUndo, onClear, onCanvasToolChange, onDelete, onOpenSearch, onRedo, onUndo, selectedCount]);

    const hiddenIds = layoutLevel >= 2 ? TIER2_HIDDEN : layoutLevel === 1 ? TIER1_HIDDEN : new Set<string>();
    const hiddenActionIds = TOOLBAR_ITEM_ORDER.filter((id) => hiddenIds.has(id) && actions[id]);
    const moreItems = hiddenActionIds.map((id) => actions[id]);

    useLayoutEffect(() => {
        const element = wrapRef.current;
        if (!element) return;
        const collectWidths = () => {
            element.querySelectorAll<HTMLElement>("[data-toolbar-item]").forEach((node) => {
                const id = node.dataset.toolbarItem;
                if (id) widthCacheRef.current[id] = Math.max(node.getBoundingClientRect().width, widthCacheRef.current[id] || 0);
            });
        };
        const itemWidth = (id: string) => widthCacheRef.current[id] || (id === "appearance" ? 106 : id === "delete" || id === "select" ? 34 : 34);
        const computeLevel = () => {
            collectWidths();
            const available = containerRef?.current ? Math.max(160, overlayBounds.right - overlayBounds.left - 12) : Math.max(160, window.innerWidth - 380);
            const activeIds = TOOLBAR_ITEM_ORDER.filter((id) => actions[id]);
            const widthForLevel = (level: number) => {
                const hidden = level >= 2 ? TIER2_HIDDEN : level === 1 ? TIER1_HIDDEN : new Set<string>();
                const visible = activeIds.filter((id) => !hidden.has(id));
                const dividerCount = Math.max(0, Math.ceil(visible.length / 5));
                const moreWidth = visible.some((id) => hidden.has(id)) || activeIds.some((id) => hidden.has(id)) ? 36 : 0;
                return visible.reduce((sum, id) => sum + itemWidth(id) + 4, 0) + dividerCount * 10 + moreWidth + 12;
            };
            const tierWidths = [widthForLevel(0), widthForLevel(1), widthForLevel(2)];
            setLayoutLevel((current) => {
                const next = resolveCanvasToolbarLevel(available, tierWidths, current);
                return next === current ? current : next;
            });
        };
        collectWidths();
        computeLevel();
        const observer = new ResizeObserver(computeLevel);
        observer.observe(element);
        window.addEventListener("resize", computeLevel);
        return () => {
            observer.disconnect();
            window.removeEventListener("resize", computeLevel);
        };
    }, [actions, containerRef, overlayBounds.right, overlayBounds.left, layoutLevel]);

    const renderAction = (item: ToolbarActionItem) => (
        <ToolbarButton
            key={item.id}
            id={item.id}
            title={item.title}
            label={item.label}
            active={item.active}
            disabled={item.disabled}
            danger={item.danger}
            hovered={hovered}
            activeStyle={activeStyle}
            wrapRef={wrapRef}
            onTipX={setTipX}
            onHover={setHovered}
            onClick={item.onClick}
        >
            {item.icon}
        </ToolbarButton>
    );

    const visible = (id: string) => actions[id] && !hiddenIds.has(id);
    const divider = (key: string) => <Divider key={key} theme={theme} />;

    return (
        <div data-canvas-toolbar data-toolbar-level={layoutLevel} className="pointer-events-none absolute bottom-5 z-50 flex justify-center" style={rowStyle}>
            {tip ? <DockTip label={tip} x={tipX} theme={theme} /> : null}
            <div ref={wrapRef} className={`pointer-events-auto flex h-10 max-w-full items-center gap-0.5 overflow-x-auto [&>*]:shrink-0 ${CANVAS_FLOATING_DOCK_SHELL_CLASS}`} style={dockStyle}>
                {visible("select") ? renderAction(actions.select) : null}
                {visible("pan") ? renderAction(actions.pan) : null}
                {divider("d1")}
                {visible("undo") ? renderAction(actions.undo) : null}
                {visible("redo") ? renderAction(actions.redo) : null}
                {visible("search") ? (
                    <>
                        {divider("d-search")}
                        {renderAction(actions.search)}
                    </>
                ) : null}
                {visible("delete") ? (
                    <>
                        {divider("d2")}
                        {renderAction(actions.delete)}
                    </>
                ) : null}
                {visible("appearance") ? (
                    <>
                        {divider("d3")}
                        <div data-toolbar-item="appearance">
                            <CanvasAppearanceMenu
                                backgroundMode={backgroundMode}
                                showImageInfo={showImageInfo}
                                onBackgroundModeChange={onBackgroundModeChange}
                                onShowImageInfoChange={onShowImageInfoChange}
                                hideNodeConnections={hideNodeConnections}
                                onHideNodeConnectionsChange={onHideNodeConnectionsChange}
                                connectionStyle={connectionStyle}
                                onConnectionStyleChange={onConnectionStyleChange}
                            />
                        </div>
                    </>
                ) : null}
                {visible("clear") ? (
                    <>
                        {divider("d4")}
                        {renderAction(actions.clear)}
                    </>
                ) : null}
                {moreItems.length ? (
                    <>
                        {divider("more-divider")}
                        <Dropdown
                            trigger={["click"]}
                            placement="top"
                            popupRender={() => (
                                <div className="grid min-w-40 gap-0.5 rounded-xl border p-1.5" style={{ ...dockStyle, background: theme.toolbar.glass, borderColor: theme.toolbar.glassBorder }}>
                                    {moreItems.map((item) => (
                                        <button
                                            key={item.id}
                                            type="button"
                                            aria-label={item.label}
                                            title={item.title}
                                            disabled={item.disabled}
                                            className={`${CANVAS_DOCK_BUTTON_CLASS} justify-start gap-2 px-2 disabled:opacity-35`}
                                            style={{ color: item.danger ? "#f87171" : theme.toolbar.item }}
                                            onClick={() => item.onClick?.()}
                                        >
                                            {item.icon}
                                            <span className="whitespace-nowrap text-xs">{item.label}</span>
                                        </button>
                                    ))}
                                </div>
                            )}
                        >
                            <ToolbarButton id="tool-more" title="更多画布操作" label="更多" hovered={hovered} wrapRef={wrapRef} onTipX={setTipX} onHover={setHovered}>
                                <MoreHorizontal className="size-4" />
                            </ToolbarButton>
                        </Dropdown>
                    </>
                ) : null}
            </div>
        </div>
    );
}

function ToolbarButton({
    id,
    title,
    label,
    active,
    hovered,
    activeStyle,
    wrapRef,
    onTipX,
    onHover,
    onClick,
    disabled = false,
    danger = false,
    children,
}: {
    id: string;
    title: string;
    label: string;
    active?: boolean;
    hovered: string | null;
    activeStyle?: CSSProperties;
    wrapRef: RefObject<HTMLDivElement | null>;
    onTipX: (x: number) => void;
    onHover: (id: string | null) => void;
    onClick?: (event: ReactMouseEvent<HTMLElement>) => void;
    disabled?: boolean;
    danger?: boolean;
    children: ReactNode;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    return (
        <button
            type="button"
            data-toolbar-item={id === "tool-more" ? "more" : id.replace(/^tool-/, "")}
            aria-label={title}
            title={title}
            disabled={disabled}
            className={`${CANVAS_DOCK_BUTTON_CLASS} disabled:opacity-35 ${danger ? "hover:text-destructive focus-visible:text-destructive" : ""}`}
            style={active ? activeStyle : danger ? undefined : { color: hovered === id && !disabled ? theme.node.text : theme.toolbar.item }}
            onMouseEnter={(event) => {
                onHover(id);
                onTipX(getTipX(wrapRef.current, event.currentTarget));
            }}
            onMouseLeave={() => onHover(null)}
            onClick={onClick}
        >
            {children}
            <span className="sr-only">{label}</span>
        </button>
    );
}

function Divider({ theme }: { theme: CanvasTheme }) {
    return <div className="mx-1 h-4 w-px shrink-0" style={{ background: theme.toolbar.glassBorder }} />;
}

function DockTip({ label, x }: { label: string; x: number; theme: CanvasTheme }) {
    return (
        <span
            className="pointer-events-none absolute bottom-[calc(100%+8px)] -translate-x-1/2 whitespace-nowrap rounded-lg bg-[#18181b] px-2.5 py-1 text-xs text-white shadow-lg dark:border dark:border-white/10 dark:bg-[#27272a] dark:text-[#f4f4f5]"
            style={{ left: x }}
        >
            {label}
        </span>
    );
}

function toolLabel(id: string) {
    if (id === "tool-select") return "选择";
    if (id === "tool-pan") return "移动";
    if (id === "tool-undo") return "撤销";
    if (id === "tool-redo") return "重做";
    if (id === "tool-search") return "搜索节点";
    if (id === "tool-delete") return "删除选中";
    if (id === "tool-clear") return "清空画布";
    if (id === "tool-more") return "更多";
    return "";
}

function getTipX(wrap: HTMLDivElement | null, target: HTMLElement) {
    if (!wrap) return 0;
    const wrapBox = wrap.parentElement?.getBoundingClientRect() || wrap.getBoundingClientRect();
    const box = target.getBoundingClientRect();
    return box.left - wrapBox.left + box.width / 2;
}
