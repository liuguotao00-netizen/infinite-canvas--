import type { CSSProperties, MouseEvent as ReactMouseEvent, ReactNode, RefObject } from "react";
import { useLayoutEffect, useMemo, useRef, useState } from "react";
import { Dropdown } from "antd";
import { Eraser, Globe2, Hand, Image as ImageIcon, Layers3, MoreHorizontal, MousePointer2, Music2, Redo2, Settings2, Trash2, Type, Undo2, Upload, Video } from "lucide-react";

import { CANVAS_DOCK_BUTTON_CLASS, canvasDockActiveStyle, canvasDockSurface, CANVAS_FLOATING_DOCK_SHELL_CLASS, canvasThemes, type CanvasBackgroundMode, type CanvasTheme } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasAppearanceMenu } from "./canvas-appearance-menu";
import { useCanvasOverlayLayout } from "./use-canvas-overlay-layout";
import { resolveCanvasToolbarLevel } from "@/features/canvas/lib/canvas-overlay-layout";

const TIER1_HIDDEN = new Set(["config", "upload", "clear"]);
const TIER2_HIDDEN = new Set([...TIER1_HIDDEN, "director", "panorama", "audio"]);
const TOOLBAR_ITEM_ORDER = ["select", "undo", "redo", "text", "image", "video", "audio", "panorama", "director", "config", "upload", "delete", "appearance", "clear"];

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
    onAddImage,
    onAddVideo,
    onAddAudio,
    onAddText,
    onAddPanorama,
    onAddDirector,
    onAddConfig,
    onUndo,
    onRedo,
    onUpload,
    onDelete,
    onClear,
    onCanvasToolChange,
    backgroundMode,
    showImageInfo,
    onBackgroundModeChange,
    onShowImageInfoChange,
    containerRef,
}: {
    selectedCount: number;
    canvasTool: "select" | "pan";
    canUndo: boolean;
    canRedo: boolean;
    onAddImage: () => void;
    onAddVideo: () => void;
    onAddAudio: () => void;
    onAddText: () => void;
    onAddPanorama: () => void;
    onAddDirector: () => void;
    onAddConfig: () => void;
    onUndo: () => void;
    onRedo: () => void;
    onUpload: () => void;
    onDelete: () => void;
    onClear: () => void;
    onCanvasToolChange: (tool: "select" | "pan") => void;
    backgroundMode: CanvasBackgroundMode;
    showImageInfo: boolean;
    onBackgroundModeChange: (mode: CanvasBackgroundMode) => void;
    onShowImageInfoChange: (show: boolean) => void;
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
        select: { id: `tool-${canvasTool}`, title: canvasTool === "select" ? "选择" : "移动", label: canvasTool === "select" ? "选择" : "移动", icon: canvasTool === "select" ? <MousePointer2 className="size-4" /> : <Hand className="size-4" />, active: true, onClick: () => onCanvasToolChange(canvasTool === "select" ? "pan" : "select") },
        undo: { id: "tool-undo", title: "撤销", label: "撤销", icon: <Undo2 className="size-4" />, disabled: !canUndo, onClick: onUndo },
        redo: { id: "tool-redo", title: "重做", label: "重做", icon: <Redo2 className="size-4" />, disabled: !canRedo, onClick: onRedo },
        text: { id: "tool-text", title: "文本", label: "文本", icon: <Type className="size-4" />, onClick: onAddText },
        image: { id: "tool-image", title: "图片", label: "图片", icon: <ImageIcon className="size-4" />, onClick: onAddImage },
        video: { id: "tool-video", title: "视频", label: "视频", icon: <Video className="size-4" />, onClick: onAddVideo },
        audio: { id: "tool-audio", title: "音频", label: "音频", icon: <Music2 className="size-4" />, onClick: onAddAudio },
        panorama: { id: "tool-panorama", title: "全景图", label: "全景图", icon: <Globe2 className="size-4" />, onClick: onAddPanorama },
        director: { id: "tool-director", title: "导演台", label: "导演台", icon: <Layers3 className="size-4" />, onClick: onAddDirector },
        config: { id: "tool-config", title: "生成配置", label: "生成配置", icon: <Settings2 className="size-4" />, onClick: onAddConfig },
        upload: { id: "tool-upload", title: "上传素材", label: "上传素材", icon: <Upload className="size-4" />, onClick: onUpload },
        ...(selectedCount ? { delete: { id: "tool-delete", title: "删除选中", label: "删除选中", icon: <Trash2 className="size-4" />, onClick: onDelete, danger: true } } : {}),
        appearance: { id: "tool-appearance", title: "画布外观", label: "画布外观", icon: <Settings2 className="size-4" />, onClick: () => undefined },
        clear: { id: "tool-clear", title: "清空画布", label: "清空画布", icon: <Eraser className="size-4" />, onClick: onClear, danger: true },
    }), [canvasTool, canRedo, canUndo, onAddAudio, onAddConfig, onAddDirector, onAddImage, onAddPanorama, onAddText, onClear, onCanvasToolChange, onDelete, onRedo, onUndo, onUpload, selectedCount]);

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
                {visible("undo") ? renderAction(actions.undo) : null}
                {visible("redo") ? renderAction(actions.redo) : null}
                {divider("d1")}
                {visible("text") ? renderAction(actions.text) : null}
                {visible("image") ? renderAction(actions.image) : null}
                {visible("video") ? renderAction(actions.video) : null}
                {visible("audio") ? renderAction(actions.audio) : null}
                {visible("panorama") ? renderAction(actions.panorama) : null}
                {visible("director") ? renderAction(actions.director) : null}
                {visible("config") ? renderAction(actions.config) : null}
                {visible("upload") ? renderAction(actions.upload) : null}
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
                            <CanvasAppearanceMenu backgroundMode={backgroundMode} showImageInfo={showImageInfo} onBackgroundModeChange={onBackgroundModeChange} onShowImageInfoChange={onShowImageInfoChange} />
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

function DockTip({ label, x, theme }: { label: string; x: number; theme: CanvasTheme }) {
    return (
        <span className="absolute bottom-[calc(100%+8px)] -translate-x-1/2 rounded-md px-2 py-1 text-xs shadow-lg" style={{ left: x, background: theme.node.text, color: theme.node.panel }}>
            {label}
        </span>
    );
}

function toolLabel(id: string) {
    if (id === "tool-select") return "选择";
    if (id === "tool-pan") return "移动";
    if (id === "tool-undo") return "撤销";
    if (id === "tool-redo") return "重做";
    if (id === "tool-text") return "文本";
    if (id === "tool-image") return "图片";
    if (id === "tool-video") return "视频";
    if (id === "tool-audio") return "音频";
    if (id === "tool-panorama") return "全景图";
    if (id === "tool-director") return "导演台";
    if (id === "tool-config") return "生成配置";
    if (id === "tool-upload") return "上传素材";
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
