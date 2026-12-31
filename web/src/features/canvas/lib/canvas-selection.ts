import { buildCanvasSpatialIndex, canvasNodeBounds, type CanvasSpatialBounds, type CanvasSpatialIndex } from "./canvas-spatial-index";
import { isGroupHidingChildren } from "./canvas-stack";
import { CanvasNodeType, type CanvasNodeData, type CanvasSelectionHitMode, type CanvasSelectionStrategy } from "@/shared/types/canvas";

/**
 * 画布隐藏节点集合的唯一权威单源：
 * 统一合并「折叠批次子节点（排除正在播放收起动画的批次）」与「已折叠分组子节点（含折叠组内批次子节点）」，
 * 供框选、全选、渲染窗口、连线索引、小地图与自动布局全仓共用，杜绝行为撕裂。
 */
export function getCanvasHiddenNodeIds(
    nodes: readonly CanvasNodeData[],
    collapsingBatchIds?: ReadonlySet<string>,
): Set<string> {
    const hidden = new Set<string>();
    const collapsedBatchRootIds = new Set<string>();
    const collapsedGroupIds = new Set<string>();
    const nodeById = new Map<string, CanvasNodeData>();

    for (const node of nodes) {
        nodeById.set(node.id, node);
        if (isGroupHidingChildren(node)) {
            collapsedGroupIds.add(node.id);
        }
        if (!node.metadata?.imageBatchExpanded && !collapsingBatchIds?.has(node.id)) {
            collapsedBatchRootIds.add(node.id);
        }
    }

    for (const node of nodes) {
        const isCollapsedGroupChild =
            node.type !== CanvasNodeType.Group &&
            Boolean(node.metadata?.groupId && collapsedGroupIds.has(node.metadata.groupId));
        if (isCollapsedGroupChild) {
            hidden.add(node.id);
            continue;
        }
        const batchRootId = node.metadata?.batchRootId;
        if (!batchRootId) continue;
        const root = nodeById.get(batchRootId);
        if (!root) continue;
        if (
            collapsedBatchRootIds.has(batchRootId) ||
            (root.type !== CanvasNodeType.Group && Boolean(root.metadata?.groupId && collapsedGroupIds.has(root.metadata.groupId)))
        ) {
            hidden.add(node.id);
        }
    }

    return hidden;
}

type SelectionModifiers = {
    altKey: boolean;
    ctrlKey: boolean;
    metaKey: boolean;
    shiftKey: boolean;
};

type CanvasPointerIntentInput = SelectionModifiers & {
    background: boolean;
    boxSelectEnabled: boolean;
    button: number;
    pointerType: string;
    spacePressed: boolean;
};

export type CanvasPointerIntent = "ignore" | "pan" | "select";

/** 桌面鼠标默认框选/选择；触摸、空格+拖动、中键拖动平移。 */
export function resolveCanvasPointerIntent(input: CanvasPointerIntentInput): CanvasPointerIntent {
    if (input.pointerType === "touch") return input.background ? "pan" : "ignore";
    if (input.button === 2) return input.background ? "pan" : "ignore";
    if (input.button === 1) return "pan";
    if (input.button !== 0) return "ignore";
    if (input.spacePressed) return "pan";
    if (!input.background) return "ignore";
    if (input.boxSelectEnabled || input.altKey || input.ctrlKey || input.metaKey || input.shiftKey) return "select";
    return "pan";
}

export type CanvasSelectionSpatialIndexCache = {
    get: (nodes: CanvasNodeData[]) => CanvasSpatialIndex<CanvasNodeData>;
};

/** 节点数组不变时复用可框选节点索引，统一排除所有隐藏节点（折叠批次子节点与折叠分组子节点）。 */
export function createCanvasSelectionSpatialIndexCache(): CanvasSelectionSpatialIndexCache {
    let source: CanvasNodeData[] | null = null;
    let index = buildCanvasSpatialIndex<CanvasNodeData>([]);

    return {
        get(nodes) {
            if (source === nodes) return index;
            const hiddenIds = getCanvasHiddenNodeIds(nodes);
            const selectable = hiddenIds.size ? nodes.filter((node) => !hiddenIds.has(node.id)) : nodes;
            index = buildCanvasSpatialIndex(selectable.map((node) => ({ id: node.id, bounds: canvasNodeBounds(node), value: node })));
            source = nodes;
            return index;
        },
    };
}

export function resolveCanvasSelectionStrategy(modifiers: SelectionModifiers): CanvasSelectionStrategy {
    if (modifiers.altKey) return "subtract";
    if (modifiers.ctrlKey || modifiers.metaKey) return "toggle";
    if (modifiers.shiftKey) return "add";
    return "replace";
}

export function resolveCanvasSelectionHitMode(startWorldX: number, currentWorldX: number): CanvasSelectionHitMode {
    return currentWorldX >= startWorldX ? "contain" : "intersect";
}

export function createCanvasSelectionBounds(startWorldX: number, startWorldY: number, currentWorldX: number, currentWorldY: number): CanvasSpatialBounds {
    return {
        left: Math.min(startWorldX, currentWorldX),
        top: Math.min(startWorldY, currentWorldY),
        right: Math.max(startWorldX, currentWorldX),
        bottom: Math.max(startWorldY, currentWorldY),
    };
}

export function canvasSelectionHitsBounds(selectionBounds: CanvasSpatialBounds, nodeBounds: CanvasSpatialBounds, hitMode: CanvasSelectionHitMode): boolean {
    if (hitMode === "contain") {
        return nodeBounds.left >= selectionBounds.left && nodeBounds.top >= selectionBounds.top && nodeBounds.right <= selectionBounds.right && nodeBounds.bottom <= selectionBounds.bottom;
    }
    return nodeBounds.right > selectionBounds.left && nodeBounds.left < selectionBounds.right && nodeBounds.bottom > selectionBounds.top && nodeBounds.top < selectionBounds.bottom;
}

export function applyCanvasSelectionStrategy(initialSelection: Iterable<string>, hitNodeIds: Iterable<string>, strategy: CanvasSelectionStrategy): Set<string> {
    const hits = Array.from(hitNodeIds);
    if (strategy === "replace") return new Set(hits);

    const nextSelection = new Set(initialSelection);
    for (const nodeId of hits) {
        if (strategy === "add") nextSelection.add(nodeId);
        else if (strategy === "subtract") nextSelection.delete(nodeId);
        else if (nextSelection.has(nodeId)) nextSelection.delete(nodeId);
        else nextSelection.add(nodeId);
    }
    return nextSelection;
}

export function resolveCanvasSelectionPreviewDelta(initialSelection: ReadonlySet<string>, hitNodeIds: ReadonlySet<string>, strategy: CanvasSelectionStrategy) {
    const includeNodeIds = new Set<string>();
    const removeNodeIds = new Set<string>();

    if (strategy === "replace") {
        for (const nodeId of hitNodeIds) {
            if (!initialSelection.has(nodeId)) includeNodeIds.add(nodeId);
        }
        for (const nodeId of initialSelection) {
            if (!hitNodeIds.has(nodeId)) removeNodeIds.add(nodeId);
        }
        return { includeNodeIds, removeNodeIds };
    }

    for (const nodeId of hitNodeIds) {
        if (strategy === "add") {
            if (!initialSelection.has(nodeId)) includeNodeIds.add(nodeId);
        } else if (strategy === "subtract") {
            if (initialSelection.has(nodeId)) removeNodeIds.add(nodeId);
        } else if (initialSelection.has(nodeId)) removeNodeIds.add(nodeId);
        else includeNodeIds.add(nodeId);
    }
    return { includeNodeIds, removeNodeIds };
}

export type SelectedNodeBounds = {
    left: number;
    top: number;
    width: number;
    height: number;
    count: number;
};

export function selectedNodesWorldBounds(nodes: Array<{ id: string; position: { x: number; y: number }; width: number; height: number }>, preview?: { x: number; y: number; nodeIds: ReadonlySet<string> } | null): SelectedNodeBounds | null {
    if (nodes.length < 2) return null;
    const left = Math.min(...nodes.map((node) => node.position.x + (preview?.nodeIds.has(node.id) ? preview.x : 0)));
    const top = Math.min(...nodes.map((node) => node.position.y + (preview?.nodeIds.has(node.id) ? preview.y : 0)));
    const right = Math.max(...nodes.map((node) => node.position.x + (preview?.nodeIds.has(node.id) ? preview.x : 0) + node.width));
    const bottom = Math.max(...nodes.map((node) => node.position.y + (preview?.nodeIds.has(node.id) ? preview.y : 0) + node.height));
    return { left, top, width: right - left, height: bottom - top, count: nodes.length };
}

export function offsetSelectedNodeBounds(bounds: SelectedNodeBounds, preview: { x: number; y: number } | null | undefined): SelectedNodeBounds {
    if (!preview || (preview.x === 0 && preview.y === 0)) return bounds;
    return { ...bounds, left: bounds.left + preview.x, top: bounds.top + preview.y };
}
