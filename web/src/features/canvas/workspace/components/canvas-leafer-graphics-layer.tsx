import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { createPortal } from "react-dom";
import { Group, Leafer, Path, Rect, Text } from "leafer-ui";

import { CANVAS_BEAM_STROKE_WIDTH } from "./canvas-beam-outline";
import { canvasConnectionPath } from "./canvas-connections";
import { normalizeCanvasConnectionStyle, type CanvasConnectionStyle } from "@/features/canvas/lib/canvas-connection-geometry";
import {
    subscribeCanvasAlignmentGuides,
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
import type { CanvasAlignmentGuideLine, CanvasAlignmentOverlay, CanvasSpacingGuide } from "../utils/canvas-alignment";
import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import type { CanvasConnection, CanvasNodeData, SelectionBox, ViewportTransform } from "@/shared/types/canvas";

const ALIGNMENT_MAGENTA = "#ec4899";
const ALIGNMENT_BAND_FILL = "rgba(236, 72, 153, 0.08)";
const ALIGNMENT_BADGE_TEXT = "#ffffff";
const SPACING_BADGE_HEIGHT = 18;
const SPACING_BADGE_RADIUS = 9;
const SPACING_BADGE_FONT_SIZE = 11;
const SPACING_FALLBACK_BAND_THICKNESS = 24;

type CanvasLeaferGraphicsLayerProps = {
    containerRef: RefObject<HTMLDivElement | null>;
    viewport: ViewportTransform;
    theme: CanvasTheme;
    connections: CanvasConnection[];
    connectionStyle?: CanvasConnectionStyle;
    reconnectingConnectionId?: string | null;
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

type SpacingBadgePoolItem = {
    group: Group;
    bg: Rect;
    text: Text;
};

type OverlayScene = LeaferScene & {
    selection: Rect;
    selectionBounds: Rect;
    alignmentGroup: Group;
    spacingBandsGroup: Group;
    spacingBadgesGroup: Group;
    alignmentLinesPath: Path;
    spacingLinesPath: Path;
    spacingBandPool: Rect[];
    spacingBadgePool: SpacingBadgePoolItem[];
    alignmentOverlay: CanvasAlignmentOverlay | null;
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
    const connectionStyle = normalizeCanvasConnectionStyle(props.connectionStyle);
    const reconnectingConnectionId = props.reconnectingConnectionId ?? null;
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
            overlay.dragPreview = preview;
            // 拖拽结束兜底清空对齐覆盖层，防止异常路径残留参考线与间距胶囊。
            if (!preview && overlay.alignmentOverlay) {
                overlay.alignmentOverlay = null;
                syncAlignmentOverlay(overlay, viewportRef.current.k);
            }
            syncLiveSelectionBounds(overlay, propsRef.current, viewportRef.current.k);
        });
        const unsubscribeAlignment = subscribeCanvasAlignmentGuides(container, (nextOverlay) => {
            overlay.alignmentOverlay = nextOverlay;
            syncAlignmentOverlay(overlay, viewportRef.current.k);
        });
        const unsubscribeSelection = subscribeCanvasSelectionPreview(container, (selection) => {
            syncSelection(overlay.selection, selection, propsRef.current.theme);
        });
        const unsubscribeResize = resizeMotion?.subscribe((nodeId) => {
            const currentStyle = normalizeCanvasConnectionStyle(propsRef.current.connectionStyle);
            const currentReconnectingId = propsRef.current.reconnectingConnectionId ?? null;
            for (const connectionId of underlay.connectionIdsByNodeId.get(nodeId) || []) {
                const entry = underlay.connectionEntries.get(connectionId);
                if (entry) syncConnectionPath(entry, propsRef.current.theme, currentStyle, currentReconnectingId === connectionId, underlay.dragPreview);
            }
        });
        resize();

        return () => {
            unsubscribeViewport();
            unsubscribeDrag();
            unsubscribeAlignment();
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
    }, [connections, connectionStyle, reconnectingConnectionId, nodeById, theme, portalTarget, resizeMotion]);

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
    const alignmentGroup = new Group({ hittable: false });
    const spacingBandsGroup = new Group({ hittable: false });
    const alignmentLinesPath = new Path({ visible: false, hittable: false });
    const spacingLinesPath = new Path({ visible: false, hittable: false });
    const spacingBadgesGroup = new Group({ hittable: false });
    alignmentGroup.add(spacingBandsGroup);
    alignmentGroup.add(alignmentLinesPath);
    alignmentGroup.add(spacingLinesPath);
    alignmentGroup.add(spacingBadgesGroup);
    world.add(selection);
    world.add(selectionBounds);
    world.add(alignmentGroup);
    leafer.add(world);
    return {
        leafer,
        world,
        host,
        selection,
        selectionBounds,
        alignmentGroup,
        spacingBandsGroup,
        spacingBadgesGroup,
        alignmentLinesPath,
        spacingLinesPath,
        spacingBandPool: [],
        spacingBadgePool: [],
        alignmentOverlay: null,
        dragPreview: null,
    };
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
    const connectionStyle = normalizeCanvasConnectionStyle(props.connectionStyle);
    const reconnectingConnectionId = props.reconnectingConnectionId ?? null;
    for (const connection of props.connections) {
        const from = props.nodeById.get(connection.fromNodeId);
        const to = props.nodeById.get(connection.toNodeId);
        if (!from || !to) continue;
        const isReconnecting = reconnectingConnectionId === connection.id;
        const signature = connectionSceneSignature(connection, from, to, props.theme, connectionStyle, isReconnecting);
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
        if (isReconnecting) cancelConnectionEntranceFrame(scene, connection.id);
        if (entry.signature !== signature || scene.dragPreview) {
            syncConnectionPath(entry, props.theme, connectionStyle, isReconnecting, scene.dragPreview, previewIds);
            entry.signature = signature;
        }
        if (entranceDelay !== null && !isReconnecting) animateConnectionEntrance(scene, connection.id, entry.path, entranceDelay);
        for (const nodeId of [from.id, to.id]) {
            const connectionIds = scene.connectionIdsByNodeId.get(nodeId) || new Set<string>();
            connectionIds.add(connection.id);
            scene.connectionIdsByNodeId.set(nodeId, connectionIds);
        }
    }
    scene.dragPreviewConnectionIds = collectPreviewConnectionIds(scene, scene.dragPreview);
}

function connectionSceneSignature(
    connection: CanvasConnection,
    from: CanvasNodeData,
    to: CanvasNodeData,
    theme: CanvasTheme,
    connectionStyle: CanvasConnectionStyle,
    isReconnecting: boolean,
) {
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
        connectionStyle,
        isReconnecting ? "1" : "0",
    ].join("|");
}

function syncConnectionPath(
    entry: ConnectionSceneEntry,
    theme: CanvasTheme,
    connectionStyle: CanvasConnectionStyle,
    isReconnecting: boolean,
    preview: CanvasNodeDragPreview | null,
    previewIds: ReadonlySet<string> | null = preview?.nodeIds || null,
) {
    const from = translatePreviewNode(entry.resizeMotion?.resolveNode(entry.from) || entry.from, previewIds, preview);
    const to = translatePreviewNode(entry.resizeMotion?.resolveNode(entry.to) || entry.to, previewIds, preview);
    // 重连期间隐藏对应 Leafer 实线，交由 SVG 层展示半透明虚线提示，避免产生双影。
    entry.path.set({
        path: canvasConnectionPath(from, to, connectionStyle).pathD,
        stroke: theme.node.muted,
        strokeWidth: CANVAS_BEAM_STROKE_WIDTH,
        strokeScaleFixed: true,
        strokeCap: "round",
        strokeJoin: "round",
        visible: !isReconnecting,
        opacity: isReconnecting ? 0 : 0.82,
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
    const connectionStyle = normalizeCanvasConnectionStyle(props.connectionStyle);
    const reconnectingConnectionId = props.reconnectingConnectionId ?? null;
    collectPreviewConnectionIds(scene, preview).forEach((connectionId) => affectedConnectionIds.add(connectionId));
    scene.dragPreview = preview;
    scene.dragPreviewConnectionIds = collectPreviewConnectionIds(scene, preview);
    for (const connectionId of affectedConnectionIds) {
        const entry = scene.connectionEntries.get(connectionId);
        if (!entry) continue;
        syncConnectionPath(entry, props.theme, connectionStyle, reconnectingConnectionId === connectionId, preview, previewIds);
    }
}

function syncViewport(viewport: ViewportTransform, _width: number, _height: number, underlay: UnderlayScene, overlay: OverlayScene, props: CanvasLeaferGraphicsLayerProps) {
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
    syncAlignmentOverlay(overlay, scale);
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

function ensureSpacingBand(overlay: OverlayScene, index: number): Rect {
    while (overlay.spacingBandPool.length <= index) {
        const band = new Rect({ visible: false, hittable: false, fill: ALIGNMENT_BAND_FILL });
        overlay.spacingBandsGroup.add(band);
        overlay.spacingBandPool.push(band);
    }
    return overlay.spacingBandPool[index];
}

function ensureSpacingBadge(overlay: OverlayScene, index: number): SpacingBadgePoolItem {
    while (overlay.spacingBadgePool.length <= index) {
        const group = new Group({ visible: false, hittable: false });
        const bg = new Rect({
            fill: ALIGNMENT_MAGENTA,
            cornerRadius: SPACING_BADGE_RADIUS,
            height: SPACING_BADGE_HEIGHT,
            hittable: false,
        });
        const text = new Text({
            fill: ALIGNMENT_BADGE_TEXT,
            fontSize: SPACING_BADGE_FONT_SIZE,
            fontWeight: "bold",
            fontFamily: "ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace",
            textAlign: "center",
            verticalAlign: "middle",
            height: SPACING_BADGE_HEIGHT,
            hittable: false,
        });
        group.add(bg);
        group.add(text);
        overlay.spacingBadgesGroup.add(group);
        overlay.spacingBadgePool.push({ group, bg, text });
    }
    return overlay.spacingBadgePool[index];
}

/**
 * 同步洋红对齐参考线、端点小叉、淡间隙高亮带与恒定屏幕字号间距胶囊池：
 * - 全部图元挂在 overlay.world 下，对象池按需增长并复用到结束，拖拽/缩放帧零销毁重建；
 * - 间距胶囊 Group 通过 scaleX/scaleY = 1 / scale 抵消世界缩放，内部保持恒定屏幕像素（11px 粗体白字），
 *   彻底规避浏览器 Canvas 2D 极小字号 clamp 问题。
 */
function syncAlignmentOverlay(overlay: OverlayScene, rawScale: number) {
    const data = overlay.alignmentOverlay;
    if (!data || (data.lines.length === 0 && data.spacings.length === 0)) {
        overlay.alignmentLinesPath.set({ visible: false, path: "" });
        overlay.spacingLinesPath.set({ visible: false, path: "" });
        for (const band of overlay.spacingBandPool) band.set({ visible: false });
        for (const badge of overlay.spacingBadgePool) badge.group.set({ visible: false });
        return;
    }

    const scale = Math.max(rawScale || 1, 0.05);
    const invScale = 1 / scale;
    const arm = 3 * invScale;
    const cap = 4 * invScale;

    const lineCommands: string[] = [];
    for (const line of data.lines as readonly CanvasAlignmentGuideLine[]) {
        if (line.orientation === "vertical") {
            lineCommands.push(`M ${line.position} ${line.start} L ${line.position} ${line.end}`);
        } else {
            lineCommands.push(`M ${line.start} ${line.position} L ${line.end} ${line.position}`);
        }
        for (const anchor of line.anchors) {
            lineCommands.push(`M ${anchor.x - arm} ${anchor.y - arm} L ${anchor.x + arm} ${anchor.y + arm}`);
            lineCommands.push(`M ${anchor.x - arm} ${anchor.y + arm} L ${anchor.x + arm} ${anchor.y - arm}`);
        }
    }
    overlay.alignmentLinesPath.set({
        visible: lineCommands.length > 0,
        path: lineCommands.join(" "),
        stroke: ALIGNMENT_MAGENTA,
        strokeWidth: invScale,
        strokeCap: "round",
        opacity: 0.95,
    });

    const spacingCommands: string[] = [];
    const fallbackThickness = SPACING_FALLBACK_BAND_THICKNESS * invScale;
    (data.spacings as readonly CanvasSpacingGuide[]).forEach((spacing, index) => {
        const band = ensureSpacingBand(overlay, index);
        const badge = ensureSpacingBadge(overlay, index);
        const hasBand = spacing.bandStart !== undefined && spacing.bandEnd !== undefined && spacing.bandEnd > spacing.bandStart;

        let cx: number;
        let cy: number;
        if (spacing.orientation === "horizontal") {
            spacingCommands.push(`M ${spacing.start} ${spacing.cross} L ${spacing.end} ${spacing.cross}`);
            spacingCommands.push(`M ${spacing.start} ${spacing.cross - cap} L ${spacing.start} ${spacing.cross + cap}`);
            spacingCommands.push(`M ${spacing.end} ${spacing.cross - cap} L ${spacing.end} ${spacing.cross + cap}`);
            const bandY = hasBand ? spacing.bandStart! : spacing.cross - fallbackThickness / 2;
            const bandHeight = hasBand ? spacing.bandEnd! - spacing.bandStart! : fallbackThickness;
            band.set({
                visible: true,
                x: spacing.start,
                y: bandY,
                width: Math.max(0, spacing.end - spacing.start),
                height: Math.max(0, bandHeight),
                fill: ALIGNMENT_BAND_FILL,
            });
            cx = (spacing.start + spacing.end) / 2;
            cy = spacing.cross;
        } else {
            spacingCommands.push(`M ${spacing.cross} ${spacing.start} L ${spacing.cross} ${spacing.end}`);
            spacingCommands.push(`M ${spacing.cross - cap} ${spacing.start} L ${spacing.cross + cap} ${spacing.start}`);
            spacingCommands.push(`M ${spacing.cross - cap} ${spacing.end} L ${spacing.cross + cap} ${spacing.end}`);
            const bandX = hasBand ? spacing.bandStart! : spacing.cross - fallbackThickness / 2;
            const bandWidth = hasBand ? spacing.bandEnd! - spacing.bandStart! : fallbackThickness;
            band.set({
                visible: true,
                x: bandX,
                y: spacing.start,
                width: Math.max(0, bandWidth),
                height: Math.max(0, spacing.end - spacing.start),
                fill: ALIGNMENT_BAND_FILL,
            });
            cx = spacing.cross;
            cy = (spacing.start + spacing.end) / 2;
        }

        const label = String(Math.round(spacing.gap));
        const pillWidth = Math.max(26, label.length * 7 + 12);
        badge.group.set({
            visible: true,
            x: cx,
            y: cy,
            scaleX: invScale,
            scaleY: invScale,
        });
        badge.bg.set({
            x: -pillWidth / 2,
            y: -SPACING_BADGE_HEIGHT / 2,
            width: pillWidth,
            height: SPACING_BADGE_HEIGHT,
            cornerRadius: SPACING_BADGE_RADIUS,
            fill: ALIGNMENT_MAGENTA,
        });
        badge.text.set({
            x: -pillWidth / 2,
            y: -SPACING_BADGE_HEIGHT / 2,
            width: pillWidth,
            height: SPACING_BADGE_HEIGHT,
            text: label,
            fontSize: SPACING_BADGE_FONT_SIZE,
            fontWeight: "bold",
            fill: ALIGNMENT_BADGE_TEXT,
            textAlign: "center",
            verticalAlign: "middle",
        });
    });

    for (let i = data.spacings.length; i < overlay.spacingBandPool.length; i += 1) {
        overlay.spacingBandPool[i].set({ visible: false });
    }
    for (let i = data.spacings.length; i < overlay.spacingBadgePool.length; i += 1) {
        overlay.spacingBadgePool[i].group.set({ visible: false });
    }

    overlay.spacingLinesPath.set({
        visible: spacingCommands.length > 0,
        path: spacingCommands.join(" "),
        stroke: ALIGNMENT_MAGENTA,
        strokeWidth: invScale,
        strokeCap: "round",
        opacity: 0.95,
    });
}

function canvasPixelRatio() {
    if (typeof window === "undefined") return 1;
    return Math.min(3, Math.max(1, window.devicePixelRatio || 1));
}
