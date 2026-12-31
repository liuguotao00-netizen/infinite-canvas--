import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type RefObject } from "react";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { sameNodesGeometryLayout } from "@/features/canvas/lib/canvas-render-memo";
import { getCanvasHiddenNodeIds } from "@/features/canvas/workspace/utils/canvas-group";
import { CANVAS_MINIMAP_BOTTOM_CLASS, CANVAS_VIEW_CONTROLS_LEFT_CLASS } from "@/features/canvas/lib/canvas-view-controls";
import { subscribeCanvasViewportPreview, registerCanvasScreenControl } from "@/features/canvas/viewport/live";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { nodeMinimapRole, type CanvasNodeMinimapRole } from "@/features/canvas/editor/node-registry";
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
    const viewportBoxRef = useRef<HTMLDivElement>(null);
    const liveViewportRef = useRef(viewport);
    const overlayLayer = useCanvasOverlayLayer("minimap");
    useEffect(() => registerCanvasScreenControl(canvasContainerRef?.current ?? null, containerRef.current?.parentElement ?? null), [canvasContainerRef]);
    const session = useRef<ReturnType<ViewportController["manual"]>>(undefined);
    useEffect(() => () => { session.current?.lease.cancel(); }, []);
    const width = MINIMAP_WIDTH;
    const height = MINIMAP_HEIGHT;

    // 统一经权威单源过滤隐藏节点（折叠分组与折叠批次子节点），绝不在小地图中画出已折叠组内子节点。
    const visibleMinimapNodes = useMemo(() => {
        const hiddenIds = getCanvasHiddenNodeIds(nodes);
        return hiddenIds.size ? nodes.filter((node) => !hiddenIds.has(node.id)) : nodes;
    }, [nodes]);

    // 仅当节点几何布局发生变化时才替换引用，通过 useLayoutEffect 同步状态，零 render 期读写 ref 且避免非几何更新触发静态层重绘。
    const [layoutNodes, setLayoutNodes] = useState<CanvasNodeData[]>(visibleMinimapNodes);
    useLayoutEffect(() => {
        setLayoutNodes((prev) => (sameNodesGeometryLayout(prev, visibleMinimapNodes) ? prev : visibleMinimapNodes));
    }, [visibleMinimapNodes]);

    const { worldBounds, scale, offset } = useMemo(() => {
        if (!layoutNodes.length) return { worldBounds: { x: -WORLD_PADDING, y: -WORLD_PADDING, w: WORLD_PADDING * 2, h: WORLD_PADDING * 2 }, scale: 0.16, offset: { x: 40, y: 0 } };
        let minX = Infinity;
        let minY = Infinity;
        let maxX = -Infinity;
        let maxY = -Infinity;
        for (const node of layoutNodes) {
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
    }, [layoutNodes, height, width]);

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

    /** 直接更新唯一 DOM 视口框的合成层样式：平移/缩放期间零 canvas 重绘、零 React 重渲染。 */
    const syncViewportBox = useCallback(
        (nextViewport: ViewportTransform) => {
            liveViewportRef.current = nextViewport;
            const box = viewportBoxRef.current;
            if (!box) return;
            const safeK = Math.max(nextViewport.k, 0.0001);
            const vx = -nextViewport.x / safeK;
            const vy = -nextViewport.y / safeK;
            const p1 = toMinimap(vx, vy);
            const p2 = toMinimap(vx + viewportSize.width / safeK, vy + viewportSize.height / safeK);
            const boxW = Math.max(p2.x - p1.x, 4);
            const boxH = Math.max(p2.y - p1.y, 4);
            box.style.transform = `translate3d(${p1.x}px, ${p1.y}px, 0)`;
            box.style.width = `${boxW}px`;
            box.style.height = `${boxH}px`;
        },
        [toMinimap, viewportSize.height, viewportSize.width],
    );

    // 静态节点层仅在节点几何布局或主题变化时绘制一次。
    useEffect(() => {
        drawMinimapNodes(canvasRef.current, layoutNodes, toMinimap, theme);
    }, [layoutNodes, theme, toMinimap]);

    // 提交视口或容器尺寸变化时同步 DOM 视口框，不重绘静态 canvas。
    useEffect(() => {
        syncViewportBox(viewport);
    }, [syncViewportBox, viewport]);

    useEffect(() => {
        const canvasContainer = canvasContainerRef?.current;
        if (!canvasContainer) return;
        return subscribeCanvasViewportPreview(canvasContainer, syncViewportBox);
    }, [canvasContainerRef, syncViewportBox]);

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
        syncViewportBox(next);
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
                    ref={viewportBoxRef}
                    data-minimap-viewport-box
                    className="pointer-events-none absolute left-0 top-0 rounded-[4px]"
                    style={{
                        background: `${theme.node.activeStroke}12`,
                        boxShadow: `inset 0 0 0 1px ${theme.node.activeStroke}cc`,
                        willChange: "transform, width, height",
                    }}
                />
            </div>
        </div>
    );
}

function minimapColorForNode(
    node: CanvasNodeData,
    theme: (typeof canvasThemes)[keyof typeof canvasThemes],
): string {
    if (node.type === CanvasNodeType.Panorama) return "#06b6d4";
    if (node.type === CanvasNodeType.Director) return "#ec4899";
    const role: CanvasNodeMinimapRole = nodeMinimapRole(node.type);
    switch (role) {
        case "image":
            return "#10b981";
        case "video":
            return "#f97316";
        case "audio":
            return "#a855f7";
        case "anchor":
            return "#f59e0b";
        case "control":
            return "#60a5fa";
        case "group":
            return theme.node.stroke;
        case "text":
        default:
            return theme.node.muted;
    }
}

/** 仅绘制静态节点矩形；视口框统一交由 DOM 合成层维护，消除双视口框错位与交互重绘。 */
function drawMinimapNodes(
    canvas: HTMLCanvasElement | null,
    nodes: CanvasNodeData[],
    toMinimap: (x: number, y: number) => { x: number; y: number },
    theme: (typeof canvasThemes)[keyof typeof canvasThemes],
) {
    if (!canvas) return;
    const context = canvas.getContext("2d");
    if (!context) return;
    context.clearRect(0, 0, canvas.width, canvas.height);
    for (const node of nodes) {
        const pos = toMinimap(node.position.x, node.position.y);
        const isGroup = nodeMinimapRole(node.type) === "group";
        const color = minimapColorForNode(node, theme);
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
    context.globalAlpha = 1;
}
