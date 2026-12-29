import { useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { Dropdown } from "antd";
import {
    AlignHorizontalJustifyCenter,
    AlignHorizontalJustifyEnd,
    AlignHorizontalJustifyStart,
    AlignHorizontalSpaceAround,
    AlignHorizontalSpaceBetween,
    AlignVerticalJustifyCenter,
    AlignVerticalJustifyEnd,
    AlignVerticalJustifyStart,
    AlignVerticalSpaceAround,
    AlignVerticalSpaceBetween,
    Columns2,
    Film,
    Grid2x2,
    Grid3X3,
    Group,
    Lock,
    LockOpen,
    Maximize2,
    MoreHorizontal,
    Trash2,
    Workflow,
} from "lucide-react";

import type { CanvasAlignmentMode, CanvasLayoutMode } from "@/features/canvas/lib/canvas-layout";
import { getCanvasLiveViewport, subscribeCanvasGraphicsViewportPreview } from "@/features/canvas/viewport/live";
import { getCanvasNodesBounds } from "@/features/canvas/viewport/geometry";
import { CANVAS_DOCK_BUTTON_CLASS, CANVAS_DOCK_HOVER_CLASS, CANVAS_FLOATING_DOCK_SHELL_CLASS, canvasDockSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData, type ViewportTransform } from "@/shared/types/canvas";
import { useCanvasOverlayLayer } from "../../components/canvas-overlay-layer";
import { useCanvasOverlayLayout } from "../../components/use-canvas-overlay-layout";
import { resolveCanvasToolbarLevel } from "@/features/canvas/lib/canvas-overlay-layout";
import { isMergeableVideoNode } from "@/features/canvas/media/domain/video-merge";

type CanvasSelectionToolbarProps = {
    containerRef: RefObject<HTMLDivElement | null>;
    nodes: CanvasNodeData[];
    selectedNodeIds: ReadonlySet<string>;
    viewport: ViewportTransform;
    hidden: boolean;
    onAlign: (mode: CanvasAlignmentMode) => void;
    onArrange: (mode: CanvasLayoutMode | "flow") => void;
    onSpread: () => void;
    onCreateGroup: () => void;
    onSetLocked: (locked: boolean) => void;
    onDelete: () => void;
    onCompareImages?: () => void;
    onCreateCollage?: () => void;
    onMergeVideos?: () => void;
};

const ICON_STROKE = 1.75;
const SELECTION_TIER1_HIDDEN = new Set(["arrange-row", "arrange-column", "arrange-grid", "arrange-flow", "spread"]);
const SELECTION_TIER2_HIDDEN = new Set([...SELECTION_TIER1_HIDDEN, "distribute-x", "distribute-y", "align-top", "align-bottom"]);

type SelectionActionItem = { id: string; title: string; label?: string; group?: "media"; icon: ReactNode; onClick: () => void; disabled?: boolean; danger?: boolean };

export function CanvasSelectionToolbar({ containerRef, nodes, selectedNodeIds, viewport, hidden, onAlign, onArrange, onSpread, onCreateGroup, onSetLocked, onDelete, onCompareImages, onCreateCollage, onMergeVideos }: CanvasSelectionToolbarProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const toolbarRef = useRef<HTMLDivElement>(null);
    const overlayBounds = useCanvasOverlayLayout(containerRef);
    const overlayLayer = useCanvasOverlayLayer("selection-toolbar");
    const [toolbarSize, setToolbarSize] = useState({ width: 520, height: 44 });
    const [layoutLevel, setLayoutLevel] = useState(0);
    const widthCacheRef = useRef<Record<string, number>>({});
    const selectedNodes = useMemo(() => nodes.filter((node) => selectedNodeIds.has(node.id)), [nodes, selectedNodeIds]);
    const visible = selectedNodes.length >= 2 && !hidden;
    const actionItems = useMemo<SelectionActionItem[]>(() => {
        if (!visible) return [];
        const canDistribute = selectedNodes.length >= 3;
        const lockedAll = selectedNodes.some((node) => node.metadata?.locked);
        const validImageCount = selectedNodes.filter(
            (node) =>
                node.type === CanvasNodeType.Image &&
                Boolean(node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent),
        ).length;
        const validVideoCount = selectedNodes.filter(isMergeableVideoNode).length;
        const items: SelectionActionItem[] = [
            ...(validImageCount >= 2 && onCompareImages
                ? [{ id: "compare-images", title: "多图对比", label: "对比", group: "media" as const, icon: <Columns2 className="size-3.5" strokeWidth={ICON_STROKE} />, onClick: onCompareImages }]
                : []),
            ...(validImageCount >= 2 && onCreateCollage
                ? [{ id: "create-collage", title: "多图拼图", label: "拼图", group: "media" as const, icon: <Grid2x2 className="size-3.5" strokeWidth={ICON_STROKE} />, onClick: onCreateCollage }]
                : []),
            ...(validVideoCount >= 2 && onMergeVideos
                ? [{ id: "merge-videos", title: "拼接选中视频", label: "拼接视频", group: "media" as const, icon: <Film className="size-3.5" strokeWidth={ICON_STROKE} />, onClick: onMergeVideos }]
                : []),
            { id: "align-left", title: "左对齐", icon: <AlignHorizontalJustifyStart className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("left") },
            { id: "align-center-x", title: "水平居中", icon: <AlignHorizontalJustifyCenter className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("centerX") },
            { id: "align-right", title: "右对齐", icon: <AlignHorizontalJustifyEnd className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("right") },
            { id: "align-top", title: "顶对齐", icon: <AlignVerticalJustifyStart className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("top") },
            { id: "align-center-y", title: "垂直居中", icon: <AlignVerticalJustifyCenter className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("centerY") },
            { id: "align-bottom", title: "底对齐", icon: <AlignVerticalJustifyEnd className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("bottom") },
            { id: "distribute-x", title: "水平等距", icon: <AlignHorizontalSpaceBetween className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("distributeX"), disabled: !canDistribute },
            { id: "distribute-y", title: "垂直等距", icon: <AlignVerticalSpaceBetween className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("distributeY"), disabled: !canDistribute },
            { id: "spread", title: "扩大间距", icon: <Maximize2 className="size-4" strokeWidth={ICON_STROKE} />, onClick: onSpread },
            { id: "arrange-row", title: "横向排列", icon: <AlignHorizontalSpaceAround className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onArrange("row") },
            { id: "arrange-column", title: "纵向排列", icon: <AlignVerticalSpaceAround className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onArrange("column") },
            { id: "arrange-grid", title: "宫格排列", icon: <Grid3X3 className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onArrange("grid") },
            { id: "arrange-flow", title: "按连线整理", icon: <Workflow className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onArrange("flow") },
            { id: "group", title: "创建组", icon: <Group className="size-4" strokeWidth={ICON_STROKE} />, onClick: onCreateGroup, disabled: lockedAll },
            ...(selectedNodes.some((node) => !node.metadata?.locked) ? [{ id: "lock", title: "锁定选中节点", icon: <Lock className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onSetLocked(true) }] : []),
            ...(selectedNodes.some((node) => node.metadata?.locked) ? [{ id: "unlock", title: "解锁选中节点", icon: <LockOpen className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onSetLocked(false) }] : []),
            { id: "delete", title: "删除选中", icon: <Trash2 className="size-4" strokeWidth={ICON_STROKE} />, onClick: onDelete, disabled: selectedNodes.every((node) => node.metadata?.locked), danger: true },
        ];
        return items;
    }, [onAlign, onArrange, onCompareImages, onCreateCollage, onCreateGroup, onDelete, onMergeVideos, onSetLocked, onSpread, selectedNodes, visible]);
    const hiddenIds = layoutLevel >= 2 ? SELECTION_TIER2_HIDDEN : layoutLevel === 1 ? SELECTION_TIER1_HIDDEN : new Set<string>();
    const visibleActions = actionItems.filter((item) => !hiddenIds.has(item.id));
    const mediaActions = visibleActions.filter((item) => item.group === "media");
    const layoutActions = visibleActions.filter((item) => item.group !== "media");
    const overflowActions = actionItems.filter((item) => hiddenIds.has(item.id));
    const placementRef = useRef({ selectedNodes, overlayBounds, toolbarSize });
    placementRef.current = { selectedNodes, overlayBounds, toolbarSize };

    useLayoutEffect(() => {
        const element = toolbarRef.current;
        if (!element || !visible) return;
        const measure = () => {
            const rect = element.getBoundingClientRect();
            setToolbarSize((current) => (current.width === rect.width && current.height === rect.height ? current : { width: rect.width, height: rect.height }));
            element.querySelectorAll<HTMLElement>("[data-selection-action]").forEach((node) => {
                const id = node.dataset.selectionAction;
                if (id) widthCacheRef.current[id] = Math.max(node.getBoundingClientRect().width, widthCacheRef.current[id] || 0);
            });
            const available = Math.max(160, overlayBounds.right - overlayBounds.left - 12);
            const widthForLevel = (level: number) => {
                const hiddenSet = level >= 2 ? SELECTION_TIER2_HIDDEN : level === 1 ? SELECTION_TIER1_HIDDEN : new Set<string>();
                let width = 88;
                let hasMediaGroup = false;
                for (const item of actionItems) {
                    if (hiddenSet.has(item.id)) continue;
                    if (item.group === "media") hasMediaGroup = true;
                    const fallbackWidth = item.label ? 36 + item.label.length * 12 : 32;
                    width += (widthCacheRef.current[item.id] || fallbackWidth) + 4;
                }
                if (hasMediaGroup) width += 10;
                if (actionItems.some((item) => hiddenSet.has(item.id))) width += 34;
                return width + Math.max(0, Math.floor(visibleActions.length / 4)) * 8;
            };
            const tierWidths = [widthForLevel(0), widthForLevel(1), widthForLevel(2)];
            setLayoutLevel((current) => {
                const next = resolveCanvasToolbarLevel(available, tierWidths, current);
                return next === current ? current : next;
            });
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(element);
        return () => observer.disconnect();
    }, [visible, overlayBounds.left, overlayBounds.right, actionItems, visibleActions.length]);

    useLayoutEffect(() => {
        if (!visible) return;
        const container = containerRef.current;
        const element = toolbarRef.current;
        if (!container || !element) return;
        const update = (liveViewport: ViewportTransform) => {
            const live = placementRef.current;
            const placement = computeSelectionToolbarPlacement(live.selectedNodes, liveViewport, live.overlayBounds, live.toolbarSize);
            if (!placement) return;
            element.style.left = `${placement.left}px`;
            element.style.top = `${placement.top}px`;
        };
        update(getCanvasLiveViewport(container));
        return subscribeCanvasGraphicsViewportPreview(container, update);
    }, [containerRef, visible]);

    if (!visible) return null;
    const placement = computeSelectionToolbarPlacement(selectedNodes, viewport, overlayBounds, toolbarSize);
    if (!placement) return null;
    const dockStyle = { ...canvasDockSurface(colorTheme), color: theme.node.muted };

    return (
        <div
            ref={toolbarRef}
            data-canvas-selection-toolbar
            data-canvas-no-zoom
            className={`absolute z-[70] flex -translate-x-1/2 -translate-y-full items-center gap-0.5 rounded-full border px-1.5 py-1 ${CANVAS_FLOATING_DOCK_SHELL_CLASS}`}
            style={{ left: placement.left, top: placement.top, zIndex: overlayLayer.zIndex, ...dockStyle }}
            onPointerDownCapture={overlayLayer.activate}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <span className="px-2 text-[11px] font-semibold tabular-nums" style={{ color: theme.node.text }}>已选 {selectedNodes.length}</span>
            <Divider theme={theme} />
            {mediaActions.length ? (
                <>
                    {mediaActions.map((item) => (
                        <span key={item.id} data-selection-action={item.id} className="contents">
                            <SelectionAction title={item.title} label={item.label} labelColor={theme.node.text} disabled={item.disabled} danger={item.danger} onClick={item.onClick}>{item.icon}</SelectionAction>
                        </span>
                    ))}
                    <Divider theme={theme} />
                </>
            ) : null}
            {layoutActions.map((item) => (
                <span key={item.id} data-selection-action={item.id} className="contents">
                    <SelectionAction title={item.title} disabled={item.disabled} danger={item.danger} onClick={item.onClick}>{item.icon}</SelectionAction>
                </span>
            ))}
            {overflowActions.length ? (
                <>
                    <Divider theme={theme} />
                    <Dropdown
                        trigger={["click"]}
                        placement="top"
                        popupRender={() => (
                            <div className="grid min-w-40 gap-0.5 rounded-xl border p-1.5" style={dockStyle}>
                                {overflowActions.map((item) => (
                                    <button
                                        key={item.id}
                                        type="button"
                                        title={item.title}
                                        aria-label={item.title}
                                        disabled={item.disabled}
                                        className={`${CANVAS_DOCK_BUTTON_CLASS} justify-start gap-2 px-2 text-xs disabled:opacity-30`}
                                        style={{ color: item.danger ? "#f87171" : theme.node.muted }}
                                        onClick={(event) => {
                                            event.stopPropagation();
                                            item.onClick();
                                        }}
                                    >
                                        {item.icon}
                                        <span className="whitespace-nowrap">{item.title}</span>
                                    </button>
                                ))}
                            </div>
                        )}
                    >
                        <SelectionAction title="更多选区操作" onClick={() => undefined}><MoreHorizontal className="size-4" strokeWidth={ICON_STROKE} /></SelectionAction>
                    </Dropdown>
                </>
            ) : null}
        </div>
    );
}

function computeSelectionToolbarPlacement(
    selectedNodes: CanvasNodeData[],
    viewport: ViewportTransform,
    bounds: { left: number; top: number; right: number; bottom: number },
    size: { width: number; height: number },
) {
    const nodeBounds = getCanvasNodesBounds(selectedNodes);
    if (!nodeBounds) return null;
    const maxWidth = Math.max(160, bounds.right - bounds.left);
    const width = Math.min(size.width || 520, maxWidth);
    const center = viewport.x + ((nodeBounds.left + nodeBounds.right) / 2) * viewport.k;
    const nodeTop = viewport.y + nodeBounds.top * viewport.k;
    const nodeBottom = viewport.y + nodeBounds.bottom * viewport.k;
    const left = Math.min(Math.max(center, bounds.left + width / 2), bounds.right - width / 2);
    let top = nodeTop - 12;
    if (top - size.height < bounds.top) top = nodeBottom + 12 + size.height;
    top = Math.min(Math.max(top, bounds.top + size.height), bounds.bottom);
    return { left, top };
}

function SelectionAction({ title, label, labelColor, disabled = false, danger = false, onClick, children }: { title: string; label?: string; labelColor?: string; disabled?: boolean; danger?: boolean; onClick: () => void; children: ReactNode }) {
    const baseClass = label
        ? `inline-flex h-[30px] shrink-0 items-center gap-1 rounded-full px-2.5 text-xs font-medium whitespace-nowrap [&_svg]:stroke-[1.75] ${CANVAS_DOCK_HOVER_CLASS}`
        : `${CANVAS_DOCK_BUTTON_CLASS} ${CANVAS_DOCK_HOVER_CLASS}`;
    return (
        <button
            type="button"
            title={title}
            aria-label={label || title}
            disabled={disabled}
            className={`${baseClass} disabled:opacity-30`}
            style={{ color: danger ? "#f87171" : label ? labelColor : undefined }}
            onClick={(event) => {
                event.stopPropagation();
                onClick();
            }}
        >
            {children}
            {label ? <span>{label}</span> : null}
        </button>
    );
}

function Divider({ theme }: { theme: (typeof canvasThemes)[keyof typeof canvasThemes] }) {
    return <span className="mx-1 h-4 w-px shrink-0" style={{ background: theme.toolbar.glassBorder }} aria-hidden="true" />;
}
