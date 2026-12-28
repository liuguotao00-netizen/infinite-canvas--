import { useEffect, useLayoutEffect, useMemo, useRef, type RefObject } from "react";

import { buildCanvasConnectionIndex } from "@/features/canvas/lib/canvas-connection-index";
import { CANVAS_MAX_RENDERED_CONNECTIONS, canvasNodeRenderBudget, canvasNodeRenderPadding } from "@/features/canvas/lib/canvas-render-budget";
import { sameNodesGeometryLayout } from "@/features/canvas/lib/canvas-render-memo";
import { canvasOverviewMode, resolveCanvasNodeLOD, type CanvasNodeRenderLOD } from "@/features/canvas/lib/canvas-node-lod";
import { intersectsCanvasBounds, selectCanvasVisibleNodes } from "@/features/canvas/lib/canvas-node-visibility";
import { buildCanvasSpatialIndex, canvasNodeBounds, type CanvasSpatialBounds } from "@/features/canvas/lib/canvas-spatial-index";
import type { CanvasConnection, CanvasNodeData, ViewportTransform } from "@/shared/types/canvas";
import { useCanvasProgressiveNodeMount } from "../[id]/use-canvas-progressive-node-mount";

function expandBounds(view: CanvasSpatialBounds, padding: number): CanvasSpatialBounds {
    return { left: view.left - padding, top: view.top - padding, right: view.right + padding, bottom: view.bottom + padding };
}

export function useCanvasRenderWindow(options: {
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
    viewport: ViewportTransform;
    size: { width: number; height: number };
    hiddenIds: ReadonlySet<string>;
    selectedNodeIds: ReadonlySet<string>;
    dialogNodeId: string | null;
    containerRef?: RefObject<HTMLDivElement | null>;
}) {
    const { nodes, connections, viewport, size, hiddenIds, selectedNodeIds, dialogNodeId } = options;
    // 交互期间世界层由 DOM 直接写 transform（viewport/live），渲染窗口只在 React 提交
    // viewport 后重算；逐帧 setState 会让整棵画布树每帧重渲染，反而卡顿。拖拽/缩放中的新增可见区域
    // 由 CanvasGestureRenderWindow 的 DOM 预览层补齐。
    const viewViewport = viewport;
    const nodeById = useMemo(() => new Map(nodes.map((node) => [node.id, node])), [nodes]);
    // 仅当几何位置/尺寸/分组/批次拓扑变动时刷新几何快照，避免 progress/title/status 等高频更新触发整棵空间索引重建；
    // render 期仅做纯比较返回稳定引用，ref 写入统一延后到 useLayoutEffect 提交以遵守 React render 纯度。
    const committedGeometryNodesRef = useRef<CanvasNodeData[]>(nodes);
    const geometryNodes = sameNodesGeometryLayout(committedGeometryNodesRef.current, nodes)
        ? committedGeometryNodesRef.current
        : nodes;
    useLayoutEffect(() => {
        committedGeometryNodesRef.current = geometryNodes;
    }, [geometryNodes]);
    const index = useMemo(() => buildCanvasSpatialIndex(geometryNodes.map((node) => ({ id: node.id, bounds: canvasNodeBounds(node), value: node.id }))), [geometryNodes]);
    const renderedNodeIdsRef = useRef<Set<string>>(new Set());
    const overviewRef = useRef(false);
    const scale = Math.max(viewViewport.k || 1, 0.05);
    const view = useMemo<CanvasSpatialBounds>(() => {
        const left = -(viewViewport.x || 0) / scale;
        const top = -(viewViewport.y || 0) / scale;
        return { left, top, right: left + (size.width || 1200) / scale, bottom: top + (size.height || 720) / scale };
    }, [scale, size.height, size.width, viewViewport.x, viewViewport.y]);
    const previouslyRendered = renderedNodeIdsRef.current.size > 0;
    const enter = useMemo(() => expandBounds(view, canvasNodeRenderPadding(previouslyRendered)), [previouslyRendered, view]);
    const retain = useMemo(() => expandBounds(view, canvasNodeRenderPadding(true) + 96), [view]);
    const forcedIds = useMemo(() => {
        const ids = new Set(selectedNodeIds);
        if (dialogNodeId) ids.add(dialogNodeId);
        return ids;
    }, [dialogNodeId, selectedNodeIds]);
    const candidateNodes = useMemo(
        () =>
            selectCanvasVisibleNodes({
                index,
                nodeById,
                view,
                enter,
                retain,
                hiddenIds,
                retainedIds: renderedNodeIdsRef.current,
                forcedIds,
                budget: canvasNodeRenderBudget(scale),
            }),
        [enter, forcedIds, hiddenIds, index, nodeById, retain, scale, view],
    );
    const immediateRenderNodeIds = useMemo(() => {
        const ids = new Set(forcedIds);
        candidateNodes.forEach((node) => {
            if (intersectsCanvasBounds(canvasNodeBounds(node), view)) ids.add(node.id);
        });
        return ids;
    }, [candidateNodes, forcedIds, view]);
    const mountedNodes = useCanvasProgressiveNodeMount(candidateNodes, immediateRenderNodeIds, view);
    const overview = canvasOverviewMode(scale, overviewRef.current);
    useEffect(() => {
        overviewRef.current = overview;
    }, [overview]);
    const nodeRenderLODById = useMemo(() => {
        const result = new Map<string, CanvasNodeRenderLOD>();
        for (const node of candidateNodes) {
            const editing = Boolean(dialogNodeId === node.id || (selectedNodeIds.size === 1 && selectedNodeIds.has(node.id)));
            result.set(node.id, resolveCanvasNodeLOD(overview, intersectsCanvasBounds(canvasNodeBounds(node), view), intersectsCanvasBounds(canvasNodeBounds(node), enter), editing));
        }
        return result;
    }, [candidateNodes, dialogNodeId, enter, overview, selectedNodeIds, view]);
    useEffect(() => {
        renderedNodeIdsRef.current = new Set(candidateNodes.map((node) => node.id));
    }, [candidateNodes]);
    const visibleNodeIds = useMemo(() => new Set(mountedNodes.map((node) => node.id)), [mountedNodes]);
    const connectionIndex = useMemo(() => buildCanvasConnectionIndex(geometryNodes, connections), [connections, geometryNodes]);
    const connectionSpatialIndex = connectionIndex.index;
    const queryGesturePreview = useMemo(() => {
        const coveredIds = new Set(hiddenIds);
        for (const [id, lod] of nodeRenderLODById) if (lod !== "shell") coveredIds.add(id);
        const mountedEdges = new Set<string>();
        for (const connection of connections) {
            if (visibleNodeIds.has(connection.fromNodeId) || visibleNodeIds.has(connection.toNodeId)) mountedEdges.add(connection.id);
        }
        return (view: CanvasSpatialBounds, bounds: CanvasSpatialBounds, scale: number) => {
            const previewNodes = selectCanvasVisibleNodes({
                index,
                nodeById,
                view,
                enter: bounds,
                retain: bounds,
                hiddenIds: coveredIds,
                retainedIds: forcedIds,
                forcedIds,
                budget: Math.max(0, canvasNodeRenderBudget(scale) - nodeRenderLODById.size),
            });
            const extraConnections = connectionSpatialIndex.query(bounds, CANVAS_MAX_RENDERED_CONNECTIONS).flatMap(({ connection }) => (mountedEdges.has(connection.id) ? [] : [connection]));
            return { nodes: previewNodes, connections: extraConnections };
        };
    }, [connectionSpatialIndex, connections, forcedIds, hiddenIds, index, nodeById, nodeRenderLODById, visibleNodeIds]);
    return {
        visibleNodes: mountedNodes,
        visibleNodeIds,
        nodeRenderLODById,
        candidateNodes,
        queryGesturePreview,
        spatialIndex: index,
        connectionSpatialIndex,
        nodeById,
    };
}
