import { useEffect, useMemo, useRef, useState, type RefObject } from "react";

import { subscribeCanvasGraphicsViewportPreview } from "@/lib/canvas/canvas-live-viewport";
import { buildCanvasConnectionIndex } from "@/lib/canvas/canvas-connection-index";
import { CANVAS_MAX_RENDERED_CONNECTIONS, canvasNodeRenderBudget, canvasNodeRenderPadding } from "@/lib/canvas/canvas-render-budget";
import { canvasOverviewMode, resolveCanvasNodeLOD, type CanvasNodeRenderLOD } from "@/lib/canvas/canvas-node-lod";
import { intersectsCanvasBounds, selectCanvasVisibleNodes } from "@/lib/canvas/canvas-node-visibility";
import { buildCanvasSpatialIndex, canvasNodeBounds, type CanvasSpatialBounds } from "@/lib/canvas/canvas-spatial-index";
import type { CanvasConnection, CanvasNodeData, ViewportTransform } from "@/types/canvas";
import { useCanvasProgressiveNodeMount } from "./use-canvas-progressive-node-mount";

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
    const { nodes, connections, viewport, size, hiddenIds, selectedNodeIds, dialogNodeId, containerRef } = options;
    const [liveViewport, setLiveViewport] = useState(viewport);
    useEffect(() => {
        setLiveViewport(viewport);
    }, [viewport]);
    useEffect(() => {
        const container = containerRef?.current;
        if (!container) return;
        return subscribeCanvasGraphicsViewportPreview(container, (next) => {
            if (container.dataset.canvasViewportInteracting === "true") setLiveViewport(next);
        });
    }, [containerRef]);
    const viewViewport = liveViewport;
    const nodeById = useMemo(() => new Map(nodes.map((node) => [node.id, node])), [nodes]);
    const index = useMemo(() => buildCanvasSpatialIndex(nodes.map((node) => ({ id: node.id, bounds: canvasNodeBounds(node), value: node.id }))), [nodes]);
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
    const connectionSpatialIndex = useMemo(() => buildCanvasConnectionIndex(nodes, connections), [connections, nodes]);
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
            const extraConnections = connectionSpatialIndex.index.query(bounds, CANVAS_MAX_RENDERED_CONNECTIONS).flatMap(({ connection }) => (mountedEdges.has(connection.id) ? [] : [connection]));
            return { nodes: previewNodes, connections: extraConnections };
        };
    }, [connectionSpatialIndex, connections, forcedIds, hiddenIds, index, nodeById, nodeRenderLODById, visibleNodeIds]);
    return { visibleNodes: mountedNodes, visibleNodeIds, nodeRenderLODById, candidateNodes, queryGesturePreview };
}
