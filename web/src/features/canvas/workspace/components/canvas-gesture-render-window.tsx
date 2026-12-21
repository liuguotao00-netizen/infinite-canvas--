import { useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";

import { observeCanvasGestureActive, subscribeCanvasGraphicsViewportPreview } from "@/features/canvas/lib/canvas-live-viewport";
import { canvasNodeRenderPadding } from "@/features/canvas/lib/canvas-render-budget";
import type { CanvasSpatialBounds } from "@/features/canvas/lib/canvas-spatial-index";
import type { CanvasConnection, CanvasNodeData, ViewportTransform } from "@/shared/types/canvas";

type Preview = { nodes: CanvasNodeData[]; connections: CanvasConnection[] };
type Query = (view: CanvasSpatialBounds, bounds: CanvasSpatialBounds, scale: number) => Preview;
const EMPTY: Preview = { nodes: [], connections: [] };

function screenBounds(view: ViewportTransform, size: { width: number; height: number }, padding: number): CanvasSpatialBounds {
    return { left: (-view.x - padding) / view.k, top: (-view.y - padding) / view.k, right: (size.width - view.x + padding) / view.k, bottom: (size.height - view.y + padding) / view.k };
}

export function CanvasGestureRenderWindow({
    containerRef,
    viewport,
    size,
    query,
    connections,
    filterConnections,
    children,
}: {
    containerRef: RefObject<HTMLDivElement | null>;
    viewport: ViewportTransform;
    size: { width: number; height: number };
    query: Query;
    connections: CanvasConnection[];
    filterConnections: (entries: CanvasConnection[]) => CanvasConnection[];
    children: (nodes: CanvasNodeData[], connections: CanvasConnection[]) => ReactNode;
}) {
    const [snapshot, setSnapshot] = useState<{ query: Query; viewport: ViewportTransform; preview: Preview } | null>(null);
    const latest = useRef<ViewportTransform | null>(null);
    const preview = snapshot?.query === query && snapshot.viewport === viewport ? snapshot.preview : EMPTY;
    useLayoutEffect(() => {
        const container = containerRef.current;
        if (!container) return;
        const padding = canvasNodeRenderPadding(false);
        let covered = screenBounds(viewport, size, padding);
        let previous = EMPTY;
        const update = (next: ViewportTransform) => {
            if (container.dataset.canvasViewportInteracting !== "true") return;
            latest.current = next;
            const view = screenBounds(next, size, 0);
            if (view.left >= covered.left && view.top >= covered.top && view.right <= covered.right && view.bottom <= covered.bottom) return;
            covered = screenBounds(next, size, padding);
            const result = query(view, covered, next.k);
            if (
                result.nodes.length === previous.nodes.length &&
                result.connections.length === previous.connections.length &&
                result.nodes.every((node, index) => node === previous.nodes[index]) &&
                result.connections.every((connection, index) => connection === previous.connections[index])
            )
                return;
            previous = result;
            setSnapshot({ query, viewport, preview: result });
        };
        const stopPreview = subscribeCanvasGraphicsViewportPreview(container, update);
        if (latest.current) update(latest.current);
        const stopGesture = observeCanvasGestureActive(container.ownerDocument, () => {
            if (container.dataset.canvasViewportInteracting) return;
            latest.current = null;
            covered = screenBounds(viewport, size, padding);
            previous = EMPTY;
            setSnapshot(null);
        });
        return () => {
            stopPreview();
            stopGesture();
        };
    }, [containerRef, query, size, viewport]);
    // 预览窗口可能同时包含已挂载连线与追加连线，按 id 去重，避免同一连线被渲染两次。
    const visibleConnections = useMemo(() => {
        const merged = preview.connections.length ? [...connections, ...preview.connections] : connections;
        if (!preview.connections.length) return filterConnections(merged);
        const seen = new Set<string>();
        const deduped = merged.filter((connection) => {
            if (seen.has(connection.id)) return false;
            seen.add(connection.id);
            return true;
        });
        return filterConnections(deduped);
    }, [connections, filterConnections, preview.connections]);
    return children(preview.nodes, visibleConnections);
}
