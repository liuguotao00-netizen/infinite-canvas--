import { useCallback, useEffect, useMemo, useRef, type PointerEvent as ReactPointerEvent, type RefObject } from "react";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { CANVAS_MINIMAP_BOTTOM_CLASS, CANVAS_VIEW_CONTROLS_LEFT_CLASS } from "@/features/canvas/lib/canvas-view-controls";
import { subscribeCanvasViewportPreview, registerCanvasScreenControl } from "@/features/canvas/viewport/live";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData, type ViewportTransform } from "@/shared/types/canvas";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";

const MINIMAP_WIDTH = 240;
const MINIMAP_HEIGHT = 160;
const WORLD_PADDING = 500;

import type { ViewportController } from "@/features/canvas/viewport/controller";

type MinimapProps = {
    nodes: CanvasNodeData[];
    viewport: ViewportTransform;
    viewportSize: { width: number; height: number };
    canvasContainerRef?: RefObject<HTMLDivElement | null>;
    controller: ViewportController;
};

export function CanvasMinimap({ nodes, viewport, viewportSize, canvasContainerRef, controller }: MinimapProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const containerRef = useRef<HTMLDivElement>(null);
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const liveViewportRef = useRef(viewport);
    const overlayLayer = useCanvasOverlayLayer("minimap");
    useEffect(() => registerCanvasScreenControl(canvasContainerRef?.current ?? null, containerRef.current?.parentElement ?? null), [canvasContainerRef]);
    const session = useRef<ReturnType<ViewportController["manual"]>>(undefined);
    useEffect(() => () => { session.current?.lease.cancel(); }, []);
    const width = MINIMAP_WIDTH;
    const height = MINIMAP_HEIGHT;

    const displayNodes = nodes;

    const { worldBounds, scale, offset } = useMemo(() => {
        if (!displayNodes.length) return { worldBounds: { x: -WORLD_PADDING, y: -WORLD_PADDING, w: WORLD_PADDING * 2, h: WORLD_PADDING * 2 }, scale: 0.16, offset: { x: 40, y: 0 } };
        let minX = Infinity;
        let minY = Infinity;
        let maxX = -Infinity;
        let maxY = -Infinity;
        for (const node of displayNodes) {
            minX = Math.min(minX, node.position.x);
            minY = Math.min(minY, node.position.y);
            maxX = Math.max(maxX, node.position.x + node.width);
            maxY = Math.max(maxY, node.position.y + node.height);
        }
        minX -= WORLD_PADDING;
        minY -= WORLD_PADDING;
        maxX += WORLD_PADDING;
        maxY += WORLD_PADDING;
        const boundsWidth = Math.max(maxX - minX, 1);
        const boundsHeight = Math.max(maxY - minY, 1);
        const nextScale = Math.min(width / boundsWidth, height / boundsHeight);
        return {
            worldBounds: { x: minX, y: minY, w: boundsWidth, h: boundsHeight },
            scale: nextScale,
            offset: { x: (width - boundsWidth * nextScale) / 2, y: (height - boundsHeight * nextScale) / 2 },
        };
    }, [displayNodes, height, width]);

    const toMinimap = useCallback(
        (worldX: number, worldY: number) => ({
            x: (worldX - worldBounds.x) * scale + offset.x,
            y: (worldY - worldBounds.y) * scale + offset.y,
        }),
        [offset.x, offset.y, scale, worldBounds.x, worldBounds.y],
    );
    const toWorld = useCallback(
        (minimapX: number, minimapY: number) => ({
            x: (minimapX - offset.x) / scale + worldBounds.x,
            y: (minimapY - offset.y) / scale + worldBounds.y,
        }),
        [offset.x, offset.y, scale, worldBounds.x, worldBounds.y],
    );

    const viewportRect = useMemo(() => {
        const vx = -viewport.x / viewport.k;
        const vy = -viewport.y / viewport.k;
        const p1 = toMinimap(vx, vy);
        const p2 = toMinimap(vx + viewportSize.width / viewport.k, vy + viewportSize.height / viewport.k);
        return { x: p1.x, y: p1.y, w: Math.max(p2.x - p1.x, 4), h: Math.max(p2.y - p1.y, 4) };
    }, [toMinimap, viewport.k, viewport.x, viewport.y, viewportSize.height, viewportSize.width]);

    const updateViewportRect = useCallback(
        (nextViewport: ViewportTransform) => {
            liveViewportRef.current = nextViewport;
            drawMinimap(canvasRef.current, displayNodes, toMinimap, nextViewport, viewportSize, theme);
        },
        [displayNodes, theme, toMinimap, viewportSize],
    );

    useEffect(() => {
        liveViewportRef.current = viewport;
    }, [viewport]);

    useEffect(() => {
        drawMinimap(canvasRef.current, displayNodes, toMinimap, viewport, viewportSize, theme);
    }, [displayNodes, theme, toMinimap, viewport, viewportSize]);

    useEffect(() => updateViewportRect(viewport), [updateViewportRect, viewport]);

    useEffect(() => {
        const canvasContainer = canvasContainerRef?.current;
        if (!canvasContainer) return;
        return subscribeCanvasViewportPreview(canvasContainer, updateViewportRect);
    }, [canvasContainerRef, updateViewportRect]);

    const updateViewportFromEvent = (event: ReactPointerEvent) => {
        const rect = containerRef.current?.getBoundingClientRect();
        if (!rect) return;
        const world = toWorld(event.clientX - rect.left, event.clientY - rect.top);
        const current = liveViewportRef.current;
        const next = {
            x: viewportSize.width / 2 - world.x * current.k,
            y: viewportSize.height / 2 - world.y * current.k,
            k: current.k,
        };
        liveViewportRef.current = next;
        session.current?.update(next);
    };

    return (
        <div
            data-canvas-no-zoom
            data-canvas-minimap
            className={`absolute overflow-hidden rounded-lg shadow-2xl ${CANVAS_MINIMAP_BOTTOM_CLASS} ${CANVAS_VIEW_CONTROLS_LEFT_CLASS} ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={{ width, height, zIndex: overlayLayer.zIndex, ...canvasGlassPanelSurface(colorTheme), touchAction: "none" }}
            onPointerDownCapture={overlayLayer.activate}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
            onClick={(event) => event.stopPropagation()}
            onDoubleClick={(event) => event.stopPropagation()}
        >
            <div
                ref={containerRef}
                role="presentation"
                aria-label="画布小地图"
                className="relative h-full w-full cursor-crosshair"
                onPointerDown={(event) => {
                    if (event.button !== 0) return;
                    event.preventDefault();
                    const { currentTarget, pointerId } = event;
                    const next = controller.manual("pan", pointerId, () => {
                        session.current = undefined;
                        if (currentTarget.hasPointerCapture(pointerId)) currentTarget.releasePointerCapture(pointerId);
                    });
                    if (!next) return;
                    session.current = next;
                    currentTarget.setPointerCapture(pointerId);
                    updateViewportFromEvent(event);
                }}
                onPointerMove={(event) => {
                    if (session.current?.lease.pointerId === event.pointerId) updateViewportFromEvent(event);
                }}
                onPointerUp={(event) => {
                    if (session.current?.lease.pointerId === event.pointerId) session.current.finish();
                }}
            >
                <canvas ref={canvasRef} width={width} height={height} className="pointer-events-none block size-full" aria-hidden="true" />
                <div
                    className="pointer-events-none absolute rounded-[4px]"
                    style={{
                        left: viewportRect.x,
                        top: viewportRect.y,
                        width: viewportRect.w,
                        height: viewportRect.h,
                        background: `${theme.node.activeStroke}12`,
                        boxShadow: `inset 0 0 0 1px ${theme.node.activeStroke}66`,
                    }}
                />
            </div>
        </div>
    );
}

function drawMinimap(
    canvas: HTMLCanvasElement | null,
    nodes: CanvasNodeData[],
    toMinimap: (x: number, y: number) => { x: number; y: number },
    viewport: ViewportTransform,
    viewportSize: { width: number; height: number },
    theme: (typeof canvasThemes)[keyof typeof canvasThemes],
) {
    if (!canvas) return;
    const context = canvas.getContext("2d");
    if (!context) return;
    context.clearRect(0, 0, canvas.width, canvas.height);
    for (const node of nodes) {
        const pos = toMinimap(node.position.x, node.position.y);
        const isGroup = node.type === CanvasNodeType.Group;
        const color =
            node.type === CanvasNodeType.Image
                ? "#10b981"
                : node.type === CanvasNodeType.Video
                  ? "#f97316"
                  : node.type === CanvasNodeType.Audio
                    ? "#a855f7"
                    : node.type === CanvasNodeType.Config
                      ? "#60a5fa"
                      : node.type === CanvasNodeType.Panorama
                        ? "#06b6d4"
                        : node.type === CanvasNodeType.Director
                          ? "#ec4899"
                          : isGroup
                            ? theme.node.stroke
                            : theme.node.muted;
        const p2 = toMinimap(node.position.x + node.width, node.position.y + node.height);
        const rectWidth = Math.max(p2.x - pos.x, 2);
        const rectHeight = Math.max(p2.y - pos.y, 2);
        context.globalAlpha = isGroup ? 0.95 : 0.8;
        context.fillStyle = isGroup ? "transparent" : color;
        context.strokeStyle = color;
        context.lineWidth = isGroup ? 1 : 0;
        if (context.fillStyle !== "transparent") context.fillRect(pos.x, pos.y, rectWidth, rectHeight);
        if (isGroup) context.strokeRect(pos.x, pos.y, rectWidth, rectHeight);
    }
    const vx = -viewport.x / viewport.k;
    const vy = -viewport.y / viewport.k;
    const p1 = toMinimap(vx, vy);
    const p2 = toMinimap(vx + viewportSize.width / viewport.k, vy + viewportSize.height / viewport.k);
    context.globalAlpha = 1;
    context.strokeStyle = theme.node.activeStroke;
    context.strokeRect(p1.x, p1.y, Math.max(p2.x - p1.x, 4), Math.max(p2.y - p1.y, 4));
}
