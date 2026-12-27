import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { createPortal } from "react-dom";
import { Group, Leafer, Path, Rect } from "leafer-ui";

import { CANVAS_BEAM_STROKE_WIDTH } from "./canvas-beam-outline";
import { canvasConnectionPath } from "./canvas-connections";
import {
    subscribeCanvasGraphicsViewportPreview,
    subscribeCanvasNodeDragPreview,
    subscribeCanvasSelectionPreview,
    type CanvasNodeDragPreview,
} from "@/features/canvas/viewport/live";
import { calculateCanvasPreviewTransform, sameCanvasViewport, shouldRebaseCanvasRaster } from "@/features/canvas/lib/canvas-leafer-viewport";
import { offsetSelectedNodeBounds, selectedNodesWorldBounds, type SelectedNodeBounds } from "@/features/canvas/lib/canvas-selection";
import { agentConnectionEntranceDelay, prefersReducedMotion } from "@/features/canvas/lib/canvas-agent-entrance";
import type { CanvasNodeResizeMotion } from "@/features/canvas/lib/canvas-node-resize-motion";
import { useCanvasNodeResizeMotion } from "./canvas-node-resize-motion";
import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import type { CanvasConnection, CanvasNodeData, SelectionBox, ViewportTransform } from "@/shared/types/canvas";

type CanvasLeaferGraphicsLayerProps = {
    containerRef: RefObject<HTMLDivElement | null>;
    viewport: ViewportTransform;
    theme: CanvasTheme;
    connections: CanvasConnection[];
    nodeById: Map<string, CanvasNodeData>;
    selectionBox: SelectionBox | null;
    selectedNodeIds: ReadonlySet<string>;
};

type LeaferScene = {
    leafer: Leafer;
    world: Group;
    host: HTMLDivElement;
};

type ConnectionSceneEntry = {
    resizeMotion: CanvasNodeResizeMotion | null;
    path: Path;
    connection: CanvasConnection;
    from: CanvasNodeData;
    to: CanvasNodeData;
    signature: string;
};

type UnderlayScene = LeaferScene & {
    resizeMotion: CanvasNodeResizeMotion | null;
    connections: Group;
    connectionEntries: Map<string, ConnectionSceneEntry>;
    connectionIdsByNodeId: Map<string, Set<string>>;
    entranceFrames: Map<string, number>;
    dragPreview: CanvasNodeDragPreview | null;
    dragPreviewConnectionIds: Set<string>;
};

type OverlayScene = LeaferScene & {
    selection: Rect;
    selectionBounds: Rect;
    guides: Path;
    dragPreview: CanvasNodeDragPreview | null;
};

/**
 * 拖动预览图形层（直接对齐影策）：
 * - 节点 DOM 由 viewport/live 用 CSS translate 更新；
 * - 连线只更新拖动节点关联的受影响 Path，不再逐帧重写全部 SVG；
 * - 对齐参考线由 Leafer 绘制，不进入 React 状态。
 */
export function CanvasLeaferGraphicsLayer(props: CanvasLeaferGraphicsLayerProps) {
    const resizeMotion = useCanvasNodeResizeMotion();
    const [portalTarget, setPortalTarget] = useState<HTMLDivElement | null>(null);
    const underlayHostRef = useRef<HTMLDivElement>(null);
    const overlayHostRef = useRef<HTMLDivElement>(null);
    const underlayRef = useRef<UnderlayScene | null>(null);
    const overlayRef = useRef<OverlayScene | null>(null);
    const viewportRef = useRef(props.viewport);
    const rasterViewportRef = useRef(props.viewport);
    const containerSizeRef = useRef({ width: 1, height: 1 });
    const propsRef = useRef(props);
    const connections = props.connections;
    const nodeById = props.nodeById;
    const theme = props.theme;

    useLayoutEffect(() => {
        propsRef.current = props;
    });

    // 统一收口 portalTarget 初始化：在被动 effect（父容器 ref 已完成附着）仅同步一次，避免与连线重绘叠跑。
    useEffect(() => {
        const container = props.containerRef.current;
        if (container && container !== portalTarget) setPortalTarget(container);
    }, [portalTarget, props.containerRef]);

    useLayoutEffect(() => {
        const underlayHost = underlayHostRef.current;
        const overlayHost = overlayHostRef.current;
        const container = portalTarget;
        if (!underlayHost || !overlayHost || !container) return;

        const underlay = createUnderlayScene(underlayHost, resizeMotion);
        const overlay = createOverlayScene(overlayHost);
        containerSizeRef.current = { width: Math.max(1, container.clientWidth), height: Math.max(1, container.clientHeight) };
        underlayRef.current = underlay;
        overlayRef.current = overlay;

        const resize = () => {
            const rect = container.getBoundingClientRect();
            containerSizeRef.current = { width: Math.max(1, rect.width), height: Math.max(1, rect.height) };
            const size = { ...containerSizeRef.current, pixelRatio: canvasPixelRatio() };
            underlay.leafer.resize(size);
            overlay.leafer.resize(size);
            syncViewport(rasterViewportRef.current, containerSizeRef.current.width, containerSizeRef.current.height, underlay, overlay, propsRef.current);
            if (isViewportPreview(container, viewportRef.current, rasterViewportRef.current)) {
                applyScenePreview(viewportRef.current, rasterViewportRef.current, underlay, overlay);
            }
        };
        const resizeObserver = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(resize);
        resizeObserver?.observe(container);
        window.addEventListener("resize", resize);
        const unsubscribeViewport = subscribeCanvasGraphicsViewportPreview(container, (next) => {
            viewportRef.current = next;
            if (isViewportPreview(container, next, rasterViewportRef.current)) {
                if (shouldRebaseCanvasRaster(next, rasterViewportRef.current)) {
                    syncViewport(next, containerSizeRef.current.width, containerSizeRef.current.height, underlay, overlay, propsRef.current);
                    rasterViewportRef.current = next;
                    forceSceneRender(underlay, overlay);
                    resetScenePreview(underlay, overlay);
                    return;
                }
                applyScenePreview(next, rasterViewportRef.current, underlay, overlay);
                return;
            }
            resetScenePreview(underlay, overlay);
            if (sameCanvasViewport(next, rasterViewportRef.current)) return;
            syncViewport(next, containerSizeRef.current.width, containerSizeRef.current.height, underlay, overlay, propsRef.current);
            rasterViewportRef.current = next;
        });
        const unsubscribeDrag = subscribeCanvasNodeDragPreview(container, (preview) => {
            applyConnectionDragPreview(underlay, propsRef.current, preview);
            const previous = overlay.dragPreview?.guides;
            overlay.dragPreview = preview;
            if (previous?.vertical !== preview?.guides?.vertical || previous?.horizontal !== preview?.guides?.horizontal) {
                syncGuidePath(overlay, rasterViewportRef.current, containerSizeRef.current.width, containerSizeRef.current.height);
            }
            syncLiveSelectionBounds(overlay, propsRef.current, viewportRef.current.k);
        });
        const unsubscribeSelection = subscribeCanvasSelectionPreview(container, (selection) => {
            syncSelection(overlay.selection, selection, propsRef.current.theme);
        });
        const unsubscribeResize = resizeMotion?.subscribe((nodeId) => {
            for (const connectionId of underlay.connectionIdsByNodeId.get(nodeId) || []) {
                const entry = underlay.connectionEntries.get(connectionId);
                if (entry) syncConnectionPath(entry, propsRef.current.theme, underlay.dragPreview);
            }
        });
        resize();

        return () => {
            unsubscribeViewport();
            unsubscribeDrag();
            unsubscribeSelection();
            unsubscribeResize?.();
            resizeObserver?.disconnect();
            window.removeEventListener("resize", resize);
            cancelAllConnectionEntranceFrames(underlay);
            underlay.leafer.destroy(true);
            overlay.leafer.destroy(true);
            underlayRef.current = null;
            overlayRef.current = null;
        };
    }, [portalTarget, resizeMotion]);

    useLayoutEffect(() => {
        const underlay = underlayRef.current;
        if (!underlay) return;
        rebuildConnections(underlay, props);
    }, [connections, nodeById, theme, portalTarget, resizeMotion]);

    useLayoutEffect(() => {
        const overlay = overlayRef.current;
        if (!overlay) return;
        syncOverlayContent(overlay, props, viewportRef.current.k);
    }, [props.selectedNodeIds, props.selectionBox, props.theme, nodeById, portalTarget, resizeMotion]);

    useLayoutEffect(() => {
        const underlay = underlayRef.current;
        const overlay = overlayRef.current;
        const container = portalTarget;
        if (!underlay || !overlay || !container) return;
        viewportRef.current = props.viewport;
        const hadPreview = hasScenePreview(underlay, overlay);
        if (hadPreview || !sameCanvasViewport(props.viewport, rasterViewportRef.current)) {
            syncViewport(props.viewport, containerSizeRef.current.width, containerSizeRef.current.height, underlay, overlay, props);
        }
        rasterViewportRef.current = props.viewport;
        // 新视口先同步到真实 DPR backing store，再撤销交互期的合成变换，避免出现跳帧。
        if (hadPreview) forceSceneRender(underlay, overlay);
        resetScenePreview(underlay, overlay);
    }, [portalTarget, props.viewport]);

    if (!portalTarget) return null;
    return createPortal(
        <>
            <div ref={underlayHostRef} data-canvas-leafer-underlay className="pointer-events-none absolute inset-0 z-0 overflow-hidden" aria-hidden />
            <div ref={overlayHostRef} data-canvas-leafer-overlay className="pointer-events-none absolute inset-0 z-[90] overflow-hidden" aria-hidden />
        </>,
        portalTarget,
    );
}

function createUnderlayScene(host: HTMLDivElement, resizeMotion: CanvasNodeResizeMotion | null): UnderlayScene {
    const leafer = new Leafer({ view: host, width: 1, height: 1, pixelRatio: canvasPixelRatio(), fill: "transparent", hittable: false, smooth: true });
    const world = new Group({ hittable: false });
    const connections = new Group({ hittable: false });
    world.add(connections);
    leafer.add(world);
    return {
        leafer,
        world,
        host,
        resizeMotion,
        connections,
        connectionEntries: new Map(),
        connectionIdsByNodeId: new Map(),
        entranceFrames: new Map(),
        dragPreview: null,
        dragPreviewConnectionIds: new Set(),
    };
}

function createOverlayScene(host: HTMLDivElement): OverlayScene {
    const leafer = new Leafer({ view: host, width: 1, height: 1, pixelRatio: canvasPixelRatio(), fill: "transparent", hittable: false, smooth: true });
    const world = new Group({ hittable: false });
    const selection = new Rect({ visible: false, hittable: false });
    const selectionBounds = new Rect({ visible: false, hittable: false, fill: "transparent" });
    const guides = new Path({ visible: false, hittable: false });
    world.add(selection);
    world.add(selectionBounds);
    world.add(guides);
    leafer.add(world);
    return { leafer, world, host, selection, selectionBounds, guides, dragPreview: null };
}

function rebuildConnections(scene: UnderlayScene, props: CanvasLeaferGraphicsLayerProps) {
    const nextIds = new Set(props.connections.map((connection) => connection.id));
    for (const [connectionId, entry] of scene.connectionEntries) {
        if (nextIds.has(connectionId)) continue;
        cancelConnectionEntranceFrame(scene, connectionId);
        entry.path.remove();
        scene.connectionEntries.delete(connectionId);
    }

    scene.connectionIdsByNodeId.clear();
    const previewIds = scene.dragPreview?.nodeIds || null;
    for (const connection of props.connections) {
        const from = props.nodeById.get(connection.fromNodeId);
        const to = props.nodeById.get(connection.toNodeId);
        if (!from || !to) continue;
        const signature = connectionSceneSignature(connection, from, to, props.theme);
        let entry = scene.connectionEntries.get(connection.id);
        let entranceDelay: number | null = null;
        if (!entry) {
            const path = new Path({ hittable: false });
            scene.connections.add(path);
            entry = { resizeMotion: scene.resizeMotion, path, connection, from, to, signature: "" };
            scene.connectionEntries.set(connection.id, entry);
            entranceDelay = prefersReducedMotion() ? null : agentConnectionEntranceDelay(connection.id);
        }
        entry.resizeMotion = scene.resizeMotion;
        entry.connection = connection;
        entry.from = from;
        entry.to = to;
        if (entry.signature !== signature || scene.dragPreview) {
            syncConnectionPath(entry, props.theme, scene.dragPreview, previewIds);
            entry.signature = signature;
        }
        if (entranceDelay !== null) animateConnectionEntrance(scene, connection.id, entry.path, entranceDelay);
        for (const nodeId of [from.id, to.id]) {
            const connectionIds = scene.connectionIdsByNodeId.get(nodeId) || new Set<string>();
            connectionIds.add(connection.id);
            scene.connectionIdsByNodeId.set(nodeId, connectionIds);
        }
    }
    scene.dragPreviewConnectionIds = collectPreviewConnectionIds(scene, scene.dragPreview);
}

function connectionSceneSignature(connection: CanvasConnection, from: CanvasNodeData, to: CanvasNodeData, theme: CanvasTheme) {
    return [
        connection.id,
        connection.fromNodeId,
        connection.toNodeId,
        from.id,
        from.position.x,
        from.position.y,
        from.width,
        from.height,
        to.id,
        to.position.x,
        to.position.y,
        to.width,
        to.height,
        theme.node.muted,
    ].join("|");
}

function syncConnectionPath(entry: ConnectionSceneEntry, theme: CanvasTheme, preview: CanvasNodeDragPreview | null, previewIds: ReadonlySet<string> | null = preview?.nodeIds || null) {
    const from = translatePreviewNode(entry.resizeMotion?.resolveNode(entry.from) || entry.from, previewIds, preview);
    const to = translatePreviewNode(entry.resizeMotion?.resolveNode(entry.to) || entry.to, previewIds, preview);
    entry.path.set({
        path: canvasConnectionPath(from, to).pathD,
        stroke: theme.node.muted,
        strokeWidth: CANVAS_BEAM_STROKE_WIDTH,
        strokeScaleFixed: true,
        strokeCap: "round",
        opacity: 0.82,
        hittable: false,
    });
}

function translatePreviewNode(node: CanvasNodeData, previewIds: ReadonlySet<string> | null, preview: CanvasNodeDragPreview | null) {
    if (!preview || !previewIds?.has(node.id) || (preview.x === 0 && preview.y === 0)) return node;
    return { ...node, position: { x: node.position.x + preview.x, y: node.position.y + preview.y } };
}

const AGENT_CONNECTION_FADE_MS = 360;

function cancelConnectionEntranceFrame(scene: UnderlayScene, connectionId: string) {
    const frameId = scene.entranceFrames.get(connectionId);
    if (frameId === undefined) return;
    scene.entranceFrames.delete(connectionId);
    if (typeof cancelAnimationFrame === "function") cancelAnimationFrame(frameId);
}

function cancelAllConnectionEntranceFrames(scene: UnderlayScene) {
    for (const frameId of scene.entranceFrames.values()) {
        if (typeof cancelAnimationFrame === "function") cancelAnimationFrame(frameId);
    }
    scene.entranceFrames.clear();
}

/** Agent 刚创建的连线等两端节点出现后淡入；所有递归 rAF 统一登记在场景 Map 上以便销毁清理。 */
function animateConnectionEntrance(scene: UnderlayScene, connectionId: string, path: Path, delay: number) {
    cancelConnectionEntranceFrame(scene, connectionId);
    path.opacity = 0;
    let startedAt: number | null = null;
    const step = (now: number) => {
        scene.entranceFrames.delete(connectionId);
        if (!path.parent) {
            path.opacity = 0.82;
            return;
        }
        if (startedAt === null) startedAt = now + delay;
        const progress = Math.min(1, Math.max(0, (now - startedAt) / AGENT_CONNECTION_FADE_MS));
        path.opacity = 0.82 * progress;
        if (progress < 1) {
            scene.entranceFrames.set(connectionId, requestAnimationFrame(step));
        }
    };
    scene.entranceFrames.set(connectionId, requestAnimationFrame(step));
}

function collectPreviewConnectionIds(scene: UnderlayScene, preview: CanvasNodeDragPreview | null) {
    const connectionIds = new Set<string>();
    if (!preview) return connectionIds;
    for (const nodeId of preview.nodeIds) {
        scene.connectionIdsByNodeId.get(nodeId)?.forEach((connectionId) => connectionIds.add(connectionId));
    }
    return connectionIds;
}

function applyConnectionDragPreview(scene: UnderlayScene, props: CanvasLeaferGraphicsLayerProps, preview: CanvasNodeDragPreview | null) {
    const affectedConnectionIds = new Set(scene.dragPreviewConnectionIds);
    const previewIds = preview?.nodeIds || null;
    collectPreviewConnectionIds(scene, preview).forEach((connectionId) => affectedConnectionIds.add(connectionId));
    scene.dragPreview = preview;
    scene.dragPreviewConnectionIds = collectPreviewConnectionIds(scene, preview);
    for (const connectionId of affectedConnectionIds) {
        const entry = scene.connectionEntries.get(connectionId);
        if (!entry) continue;
        syncConnectionPath(entry, props.theme, preview, previewIds);
    }
}

function syncViewport(viewport: ViewportTransform, width: number, height: number, underlay: UnderlayScene, overlay: OverlayScene, props: CanvasLeaferGraphicsLayerProps) {
    const scale = Math.max(viewport.k, 0.05);
    for (const scene of [underlay, overlay]) scene.world.set({ x: viewport.x, y: viewport.y, scaleX: scale, scaleY: scale });
    overlay.selection.set({
        strokeWidth: 1 / scale,
        cornerRadius: 2 / scale,
        dashPattern: [5 / scale, 4 / scale],
    });
    overlay.selectionBounds.set({
        strokeWidth: 1 / scale,
        cornerRadius: 4 / scale,
        dashPattern: [5 / scale, 4 / scale],
        opacity: 0.68,
    });
    overlay.guides.set({
        stroke: props.theme.canvas.selectionStroke,
        strokeWidth: 1 / scale,
        dashPattern: [5 / scale, 5 / scale],
        opacity: 0.72,
    });
    syncGuidePath(overlay, viewport, width, height);
    syncOverlayContent(overlay, props, scale);
}

function syncOverlayContent(scene: OverlayScene, props: CanvasLeaferGraphicsLayerProps, viewportScale: number) {
    const selection = props.selectionBox;
    scene.selection.visible = Boolean(selection);
    if (selection) syncSelection(scene.selection, selection, props.theme);
    syncLiveSelectionBounds(scene, props, viewportScale);
}

function syncSelection(rect: Rect, selection: SelectionBox | null, theme: CanvasTheme) {
    if (!selection) {
        rect.visible = false;
        return;
    }
    rect.set({
        visible: true,
        x: Math.min(selection.startWorldX, selection.currentWorldX),
        y: Math.min(selection.startWorldY, selection.currentWorldY),
        width: Math.abs(selection.currentWorldX - selection.startWorldX),
        height: Math.abs(selection.currentWorldY - selection.startWorldY),
        fill: theme.canvas.selectionFill,
        stroke: theme.canvas.selectionStroke,
        opacity: selection.hitMode === "intersect" ? 0.58 : 0.44,
    });
}

function liveSelectedNodeBounds(props: CanvasLeaferGraphicsLayerProps): SelectedNodeBounds | null {
    const selected = [...props.selectedNodeIds].map((id) => props.nodeById.get(id)).filter((node): node is CanvasNodeData => Boolean(node));
    return selectedNodesWorldBounds(selected, null);
}

function syncLiveSelectionBounds(scene: OverlayScene, props: CanvasLeaferGraphicsLayerProps, viewportScale: number) {
    const bounds = liveSelectedNodeBounds(props);
    const hasSelectionBox = Boolean(props.selectionBox);
    scene.selectionBounds.visible = Boolean(bounds && !hasSelectionBox);
    if (!bounds || hasSelectionBox) return;
    const live = offsetSelectedNodeBounds(bounds, scene.dragPreview);
    const padding = 12 / Math.max(viewportScale, 0.05);
    scene.selectionBounds.set({
        x: live.left - padding,
        y: live.top - padding,
        width: live.width + padding * 2,
        height: live.height + padding * 2,
        stroke: props.theme.node.label,
    });
}

function isViewportPreview(container: HTMLDivElement, viewport: ViewportTransform, rasterViewport: ViewportTransform) {
    return container.dataset.canvasViewportInteracting === "true" && !sameCanvasViewport(viewport, rasterViewport);
}

function applyScenePreview(viewport: ViewportTransform, rasterViewport: ViewportTransform, ...scenes: LeaferScene[]) {
    // 把已栅格画面的屏幕坐标映射到实时视口，缩放交互期间不改 Leafer 场景树。
    const { ratio, x, y } = calculateCanvasPreviewTransform(viewport, rasterViewport);
    for (const scene of scenes) {
        scene.host.style.transformOrigin = "0 0";
        scene.host.style.transform = `translate3d(${x}px, ${y}px, 0) scale(${ratio})`;
        scene.host.style.willChange = "transform";
        scene.host.dataset.canvasLeaferPreview = "true";
    }
}

function hasScenePreview(...scenes: LeaferScene[]) {
    return scenes.some((scene) => scene.host.dataset.canvasLeaferPreview === "true");
}

function resetScenePreview(...scenes: LeaferScene[]) {
    for (const scene of scenes) {
        scene.host.style.transform = "";
        scene.host.style.transformOrigin = "";
        scene.host.style.willChange = "";
        delete scene.host.dataset.canvasLeaferPreview;
    }
}

function forceSceneRender(...scenes: LeaferScene[]) {
    for (const scene of scenes) scene.leafer.forceRender(undefined, true);
}

function syncGuidePath(overlay: OverlayScene, viewport: ViewportTransform, width: number, height: number) {
    const guides = overlay.dragPreview?.guides;
    if (guides?.vertical === undefined && guides?.horizontal === undefined) {
        overlay.guides.visible = false;
        return;
    }
    const scale = Math.max(viewport.k, 0.05);
    const left = -viewport.x / scale;
    const top = -viewport.y / scale;
    const right = left + width / scale;
    const bottom = top + height / scale;
    const commands: string[] = [];
    if (typeof guides.vertical === "number") commands.push(`M ${guides.vertical} ${top} L ${guides.vertical} ${bottom}`);
    if (typeof guides.horizontal === "number") commands.push(`M ${left} ${guides.horizontal} L ${right} ${guides.horizontal}`);
    overlay.guides.set({ visible: true, path: commands.join(" ") });
}

function canvasPixelRatio() {
    if (typeof window === "undefined") return 1;
    return Math.min(3, Math.max(1, window.devicePixelRatio || 1));
}
