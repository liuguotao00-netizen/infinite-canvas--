import { useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { Dropdown, Tooltip } from "antd";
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
    ChevronDown,
    Columns2,
    Film,
    Grid2x2,
    Grid3X3,
    Group,
    Layers,
    LayoutGrid,
    Lock,
    LockOpen,
    Maximize2,
    Trash2,
    Workflow,
} from "lucide-react";

import type { CanvasAlignmentMode, CanvasLayoutMode } from "@/features/canvas/lib/canvas-layout";
import { STACK_MAX_COUNT, STACK_MIN_COUNT, isStackableNode } from "@/features/canvas/lib/canvas-stack";
import { getCanvasLiveViewport, subscribeCanvasGraphicsViewportPreview } from "@/features/canvas/viewport/live";
import { getCanvasNodesBounds } from "@/features/canvas/viewport/geometry";
import {
    CANVAS_GLASS_FROSTED_CLASS,
    canvasGlassFrostedSurface,
    canvasThemes,
    type CanvasColorTheme,
} from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData, type ViewportTransform } from "@/shared/types/canvas";
import { useCanvasOverlayLayer } from "../../components/canvas-overlay-layer";
import { useCanvasOverlayLayout } from "../../components/use-canvas-overlay-layout";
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
    onCreateStack?: () => void;
    onSetLocked: (locked: boolean) => void;
    onDelete: () => void;
    onCompareImages?: () => void;
    onCreateCollage?: () => void;
    onMergeVideos?: () => void;
};

type MenuActionItem = {
    id: string;
    label: string;
    icon: ReactNode;
    onClick: () => void;
    disabled?: boolean;
    disabledReason?: string;
};

const ICON_STROKE = 1.75;
const TOOLBAR_BUTTON_CLASS =
    "inline-flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg px-2 text-[13px] font-medium whitespace-nowrap transition-colors duration-150 hover:bg-(--canvas-tool-hover) aria-expanded:bg-(--canvas-tool-hover) focus-visible:outline focus-visible:outline-1 focus-visible:-outline-offset-1 disabled:cursor-not-allowed disabled:opacity-35 motion-reduce:transition-none [.no-motion_&]:transition-none [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:stroke-[1.75]";

/**
 * 画布多选悬浮工具条（方案 A 极简收敛 + 显示名称）：
 * - 按「选区计数 │ 上下文媒体 │ 对齐/排列下拉 │ 创建组/锁定/删除」4 区组织，消除 16 个纯图标平铺噪音；
 * - 全量使用画布磨砂主题与统一 Tooltip，杜绝浏览器原生灰框 title。
 */
export function CanvasSelectionToolbar({
    containerRef,
    nodes,
    selectedNodeIds,
    viewport,
    hidden,
    onAlign,
    onArrange,
    onSpread,
    onCreateGroup,
    onCreateStack,
    onSetLocked,
    onDelete,
    onCompareImages,
    onCreateCollage,
    onMergeVideos,
}: CanvasSelectionToolbarProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const toolbarRef = useRef<HTMLDivElement>(null);
    const overlayBounds = useCanvasOverlayLayout(containerRef);
    const overlayLayer = useCanvasOverlayLayer("selection-toolbar");
    const [toolbarSize, setToolbarSize] = useState({ width: 420, height: 42 });
    const selectedNodes = useMemo(() => nodes.filter((node) => selectedNodeIds.has(node.id)), [nodes, selectedNodeIds]);
    const visible = selectedNodes.length >= 2 && !hidden;

    const {
        canDistribute,
        canStack,
        hasLocked,
        hasUnlocked,
        allLocked,
        mediaActions,
    } = useMemo(() => {
        if (!visible) {
            return {
                canDistribute: false,
                canStack: false,
                hasLocked: false,
                hasUnlocked: false,
                allLocked: false,
                mediaActions: [] as MenuActionItem[],
            };
        }
        const stackableCount = selectedNodes.filter((node) => isStackableNode(node, nodes)).length;
        const locked = selectedNodes.some((node) => Boolean(node.metadata?.locked));
        const unlocked = selectedNodes.some((node) => !node.metadata?.locked);
        const validImageCount = selectedNodes.filter(
            (node) =>
                node.type === CanvasNodeType.Image &&
                Boolean(node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent),
        ).length;
        const validVideoCount = selectedNodes.filter(isMergeableVideoNode).length;
        const media: MenuActionItem[] = [
            ...(validImageCount >= 2 && onCompareImages
                ? [{ id: "compare-images", label: "对比", icon: <Columns2 className="size-4" strokeWidth={ICON_STROKE} />, onClick: onCompareImages }]
                : []),
            ...(validImageCount >= 2 && onCreateCollage
                ? [{ id: "create-collage", label: "拼图", icon: <Grid2x2 className="size-4" strokeWidth={ICON_STROKE} />, onClick: onCreateCollage }]
                : []),
            ...(validVideoCount >= 2 && onMergeVideos
                ? [{ id: "merge-videos", label: "拼接视频", icon: <Film className="size-4" strokeWidth={ICON_STROKE} />, onClick: onMergeVideos }]
                : []),
        ];
        return {
            canDistribute: selectedNodes.length >= 3,
            canStack: stackableCount >= STACK_MIN_COUNT && stackableCount <= STACK_MAX_COUNT,
            hasLocked: locked,
            hasUnlocked: unlocked,
            allLocked: selectedNodes.every((node) => Boolean(node.metadata?.locked)),
            mediaActions: media,
        };
    }, [nodes, onCompareImages, onCreateCollage, onMergeVideos, selectedNodes, visible]);

    const alignGroups = useMemo(
        () => [
            {
                label: "对齐",
                items: [
                    { id: "align-left", label: "左对齐", icon: <AlignHorizontalJustifyStart className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("left") },
                    { id: "align-center-x", label: "水平居中", icon: <AlignHorizontalJustifyCenter className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("centerX") },
                    { id: "align-right", label: "右对齐", icon: <AlignHorizontalJustifyEnd className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("right") },
                    { id: "align-top", label: "顶对齐", icon: <AlignVerticalJustifyStart className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("top") },
                    { id: "align-center-y", label: "垂直居中", icon: <AlignVerticalJustifyCenter className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("centerY") },
                    { id: "align-bottom", label: "底对齐", icon: <AlignVerticalJustifyEnd className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onAlign("bottom") },
                ],
            },
            {
                label: "等距分布",
                items: [
                    {
                        id: "distribute-x",
                        label: "水平等距",
                        icon: <AlignHorizontalSpaceBetween className="size-4" strokeWidth={ICON_STROKE} />,
                        onClick: () => onAlign("distributeX"),
                        disabled: !canDistribute,
                        disabledReason: "需选中 3 个及以上节点",
                    },
                    {
                        id: "distribute-y",
                        label: "垂直等距",
                        icon: <AlignVerticalSpaceBetween className="size-4" strokeWidth={ICON_STROKE} />,
                        onClick: () => onAlign("distributeY"),
                        disabled: !canDistribute,
                        disabledReason: "需选中 3 个及以上节点",
                    },
                ],
            },
        ],
        [canDistribute, onAlign],
    );

    const arrangeGroups = useMemo(
        () => [
            {
                label: "排列整理",
                items: [
                    { id: "arrange-row", label: "横向排列", icon: <AlignHorizontalSpaceAround className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onArrange("row") },
                    { id: "arrange-column", label: "纵向排列", icon: <AlignVerticalSpaceAround className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onArrange("column") },
                    { id: "arrange-grid", label: "宫格排列", icon: <Grid3X3 className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onArrange("grid") },
                    { id: "arrange-flow", label: "按连线整理", icon: <Workflow className="size-4" strokeWidth={ICON_STROKE} />, onClick: () => onArrange("flow") },
                    { id: "spread", label: "扩大间距", icon: <Maximize2 className="size-4" strokeWidth={ICON_STROKE} />, onClick: onSpread },
                ],
            },
        ],
        [onArrange, onSpread],
    );

    const placementRef = useRef({ selectedNodes, overlayBounds, toolbarSize });
    placementRef.current = { selectedNodes, overlayBounds, toolbarSize };

    useLayoutEffect(() => {
        const element = toolbarRef.current;
        if (!element || !visible) return;
        const measure = () => {
            const rect = element.getBoundingClientRect();
            setToolbarSize((current) =>
                current.width === rect.width && current.height === rect.height ? current : { width: rect.width, height: rect.height },
            );
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(element);
        return () => observer.disconnect();
    }, [visible, selectedNodes.length, mediaActions.length, hasLocked, hasUnlocked]);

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
    const surfaceStyle = canvasGlassFrostedSurface(colorTheme);

    return (
        <div
            ref={toolbarRef}
            data-canvas-selection-toolbar
            data-canvas-no-zoom
            className={`canvas-node-toolbar-surface absolute z-[70] flex w-max -translate-x-1/2 -translate-y-full items-center gap-0.5 rounded-xl border p-1 text-[13px] leading-none ${CANVAS_GLASS_FROSTED_CLASS}`}
            style={{ left: placement.left, top: placement.top, zIndex: overlayLayer.zIndex, ...surfaceStyle }}
            onPointerDownCapture={overlayLayer.activate}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <span className="px-2 text-[12px] font-semibold tabular-nums whitespace-nowrap" style={{ color: theme.node.text }}>
                已选 {selectedNodes.length}
            </span>
            <Divider theme={theme} />

            {mediaActions.length ? (
                <>
                    {mediaActions.map((item) => (
                        <SelectionAction
                            key={item.id}
                            actionId={item.id}
                            label={item.label}
                            icon={item.icon}
                            onClick={item.onClick}
                        />
                    ))}
                    <Divider theme={theme} />
                </>
            ) : null}

            <SelectionDropdownMenu
                actionId="align-menu"
                label="对齐"
                icon={<AlignHorizontalJustifyStart className="size-4" strokeWidth={ICON_STROKE} />}
                groups={alignGroups}
                widthClass="w-[168px]"
                colorTheme={colorTheme}
            />
            <SelectionDropdownMenu
                actionId="arrange-menu"
                label="排列"
                icon={<LayoutGrid className="size-4" strokeWidth={ICON_STROKE} />}
                groups={arrangeGroups}
                widthClass="w-[168px]"
                colorTheme={colorTheme}
            />

            <Divider theme={theme} />

            <SelectionAction
                actionId="group"
                label="创建组"
                icon={<Group className="size-4" strokeWidth={ICON_STROKE} />}
                disabled={hasLocked}
                disabledReason={hasLocked ? "选区包含已锁定节点，请先解锁" : undefined}
                onClick={onCreateGroup}
            />
            {onCreateStack ? (
                <SelectionAction
                    actionId="stack"
                    label="堆叠"
                    icon={<Layers className="size-4" strokeWidth={ICON_STROKE} />}
                    disabled={!canStack}
                    disabledReason={!canStack ? "需要 2~50 个未锁定的普通节点" : undefined}
                    onClick={onCreateStack}
                />
            ) : null}
            {hasUnlocked ? (
                <SelectionAction
                    actionId="lock"
                    label="锁定"
                    icon={<Lock className="size-4" strokeWidth={ICON_STROKE} />}
                    onClick={() => onSetLocked(true)}
                />
            ) : null}
            {hasLocked ? (
                <SelectionAction
                    actionId="unlock"
                    label="解锁"
                    icon={<LockOpen className="size-4" strokeWidth={ICON_STROKE} />}
                    onClick={() => onSetLocked(false)}
                />
            ) : null}
            <SelectionAction
                actionId="delete"
                label="删除"
                icon={<Trash2 className="size-4" strokeWidth={ICON_STROKE} />}
                disabled={allLocked}
                disabledReason={allLocked ? "选区节点均已锁定，请先解锁" : undefined}
                danger
                onClick={onDelete}
            />
        </div>
    );
}

function SelectionDropdownMenu({
    actionId,
    label,
    icon,
    groups,
    widthClass,
    colorTheme,
}: {
    actionId: string;
    label: string;
    icon: ReactNode;
    groups: readonly { label: string; items: readonly MenuActionItem[] }[];
    widthClass: string;
    colorTheme: CanvasColorTheme;
}) {
    const [open, setOpen] = useState(false);
    const theme = canvasThemes[colorTheme];

    return (
        <Dropdown
            trigger={["click"]}
            placement="top"
            open={open}
            onOpenChange={setOpen}
            popupRender={() => (
                <div
                    className={`flex ${widthClass} max-h-[min(68vh,460px)] max-w-[calc(100vw-24px)] flex-col gap-2 overflow-y-auto rounded-xl border p-2 ${CANVAS_GLASS_FROSTED_CLASS}`}
                    style={canvasGlassFrostedSurface(colorTheme)}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                >
                    {groups.map((group, groupIndex) => (
                        <div
                            key={group.label}
                            className={`flex flex-col gap-1 ${groupIndex > 0 ? "border-t pt-2" : ""}`}
                            style={groupIndex > 0 ? { borderColor: theme.toolbar.border } : undefined}
                        >
                            <div className="px-1.5 text-[11px] font-medium leading-4" style={{ color: theme.node.muted }}>
                                {group.label}
                            </div>
                            <div className="flex flex-col gap-0.5">
                                {group.items.map((item) => {
                                    const button = (
                                        <button
                                            key={item.id}
                                            type="button"
                                            data-selection-action={item.id}
                                            disabled={item.disabled}
                                            className="inline-flex h-8 w-full cursor-pointer items-center gap-2 rounded-lg px-2 text-left text-[12.5px] font-medium whitespace-nowrap transition-colors duration-150 hover:bg-(--canvas-tool-hover) focus-visible:outline focus-visible:outline-1 focus-visible:-outline-offset-1 disabled:cursor-not-allowed disabled:opacity-35 [&_svg]:shrink-0"
                                            style={{ color: theme.node.text }}
                                            onClick={(event) => {
                                                event.stopPropagation();
                                                if (item.disabled) return;
                                                setOpen(false);
                                                item.onClick();
                                            }}
                                        >
                                            <span style={{ color: theme.node.muted }}>{item.icon}</span>
                                            <span>{item.label}</span>
                                        </button>
                                    );
                                    return item.disabled && item.disabledReason ? (
                                        <Tooltip key={item.id} title={item.disabledReason} placement="top">
                                            <span className="inline-flex w-full">{button}</span>
                                        </Tooltip>
                                    ) : (
                                        button
                                    );
                                })}
                            </div>
                        </div>
                    ))}
                </div>
            )}
        >
            <button
                type="button"
                data-selection-action={actionId}
                aria-expanded={open}
                className={TOOLBAR_BUTTON_CLASS}
                onClick={(event) => event.stopPropagation()}
            >
                {icon}
                <span>{label}</span>
                <ChevronDown
                    className={`size-3.5 opacity-60 transition-transform duration-150 ${open ? "rotate-180" : ""}`}
                    aria-hidden="true"
                />
            </button>
        </Dropdown>
    );
}

function SelectionAction({
    actionId,
    label,
    icon,
    disabled = false,
    disabledReason,
    danger = false,
    onClick,
}: {
    actionId: string;
    label: string;
    icon: ReactNode;
    disabled?: boolean;
    disabledReason?: string;
    danger?: boolean;
    onClick: () => void;
}) {
    const button = (
        <button
            type="button"
            data-selection-action={actionId}
            aria-label={label}
            disabled={disabled}
            className={`${TOOLBAR_BUTTON_CLASS} ${danger ? "hover:text-destructive focus-visible:text-destructive" : ""}`}
            style={danger ? { color: "#f87171" } : undefined}
            onClick={(event) => {
                event.stopPropagation();
                if (!disabled) onClick();
            }}
        >
            {icon}
            <span>{label}</span>
        </button>
    );
    if (disabled && disabledReason) {
        return (
            <Tooltip title={disabledReason} placement="top">
                <span className="inline-flex">{button}</span>
            </Tooltip>
        );
    }
    return button;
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
    const width = Math.min(size.width || 420, maxWidth);
    const center = viewport.x + ((nodeBounds.left + nodeBounds.right) / 2) * viewport.k;
    const nodeTop = viewport.y + nodeBounds.top * viewport.k;
    const nodeBottom = viewport.y + nodeBounds.bottom * viewport.k;
    const left = Math.min(Math.max(center, bounds.left + width / 2), bounds.right - width / 2);
    let top = nodeTop - 12;
    if (top - size.height < bounds.top) top = nodeBottom + 12 + size.height;
    top = Math.min(Math.max(top, bounds.top + size.height), bounds.bottom);
    return { left, top };
}

function Divider({ theme }: { theme: (typeof canvasThemes)[keyof typeof canvasThemes] }) {
    return <span className="mx-1 h-4 w-px shrink-0" style={{ background: theme.toolbar.border }} aria-hidden="true" />;
}
