import type { SelectionBox, ViewportTransform } from "@/shared/types/canvas";
import type { CanvasAlignmentOverlay } from "../workspace/utils/canvas-alignment";

const CANVAS_VIEWPORT_PREVIEW_EVENT = "canvas:viewport-preview";
const CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT = "canvas:graphics-viewport-preview";
const CANVAS_NODE_DRAG_PREVIEW_EVENT = "canvas:node-drag-preview";
const CANVAS_ALIGNMENT_GUIDES_EVENT = "canvas:alignment-guides";
const CANVAS_SELECTION_PREVIEW_EVENT = "canvas:selection-preview";
const CANVAS_CONNECTION_DRAFT_EVENT = "canvas:connection-draft";
const CANVAS_INTERACTION_CHANGE_EVENT = "canvas:interaction-change";
const SCREEN_CONTROL_INVERSE_SCALE = "--canvas-control-inverse-scale";

export function setCanvasGestureActive(container: HTMLDivElement | null, attribute: "canvasNodeDragging" | "canvasViewportInteracting", active: boolean) {
    if (!container || (container.dataset[attribute] === "true") === active) return;
    if (active) container.dataset[attribute] = "true";
    else delete container.dataset[attribute];
    container.ownerDocument.dispatchEvent(new Event(CANVAS_INTERACTION_CHANGE_EVENT));
}

export function observeCanvasGestureActive(doc: Document, listener: (active: boolean) => void) {
    const update = () => listener(Boolean(doc.querySelector('[data-canvas-viewport-interacting="true"],[data-canvas-node-dragging="true"]')));
    doc.addEventListener(CANVAS_INTERACTION_CHANGE_EVENT, update);
    update();
    return () => doc.removeEventListener(CANVAS_INTERACTION_CHANGE_EVENT, update);
}

export type CanvasNodeDragPreview = {
    x: number;
    y: number;
    nodeIds: ReadonlySet<string>;
};

type NodeDragPreviewDomState = {
    elementsById: Map<string, HTMLElement>;
    previousIds: Set<string>;
    selectionBounds: HTMLElement | null;
};

type LiveViewportDomState = {
    worldLayer: HTMLElement | null;
    gridLayer: HTMLElement | null;
    controlInverseScale?: string;
    screenControls: Set<HTMLElement>;
};

export type CanvasNodeSelectionPreviewDelta = {
    includeNodeIds: ReadonlySet<string>;
    removeNodeIds: ReadonlySet<string>;
};

import type { CanvasConnectionDraft } from "../connection/draft";

type NodeSelectionPreviewDomState = {
    elementsById: Map<string, HTMLElement>;
    includeIds: Set<string>;
    removeIds: Set<string>;
};

const nodeDragPreviewDomStates = new WeakMap<HTMLDivElement, NodeDragPreviewDomState>();
const nodeSelectionPreviewDomStates = new WeakMap<HTMLDivElement, NodeSelectionPreviewDomState>();
const liveViewportElements = new WeakMap<HTMLDivElement, LiveViewportDomState>();
const liveViewportValues = new WeakMap<HTMLDivElement, ViewportTransform>();

/** 读取画布当前实时视口（含交互 preview），供浮层直接定位，不触发 React 重渲染。 */
export function getCanvasLiveViewport(container: HTMLDivElement | null): ViewportTransform {
    return (container && liveViewportValues.get(container)) || { x: 0, y: 0, k: 1 };
}

function liveViewportDomState(container: HTMLDivElement) {
    let state = liveViewportElements.get(container);
    if (!state) {
        state = { worldLayer: null, gridLayer: null, screenControls: new Set() };
        liveViewportElements.set(container, state);
    }
    return state;
}

/** 网格层向左上多铺的像素，需大于最大网格间距，保证平移取模后仍覆盖视口。 */
const CANVAS_GRID_BLEED = 64;

/**
 * 网格跟随视口平移与缩放：间距随 k 缩放，并在 [base*2/3, base*4/3) 内按 2 倍折叠，
 * 保持屏幕密度稳定。平移只改 transform（合成层），缩放才改 background-size。
 */
function canvasGridMetrics(viewport: ViewportTransform, base: number) {
    let spacing = base * viewport.k;
    if (!Number.isFinite(spacing) || spacing <= 0) spacing = base;
    while (spacing < (base * 2) / 3) spacing *= 2;
    while (spacing >= (base * 4) / 3) spacing /= 2;
    const wrap = (value: number) => ((value % spacing) + spacing) % spacing;
    return { spacing, offsetX: wrap(viewport.x + CANVAS_GRID_BLEED), offsetY: wrap(viewport.y + CANVAS_GRID_BLEED) };
}

function applyCanvasGridViewport(gridLayer: HTMLElement, viewport: ViewportTransform) {
    const base = Number(gridLayer.dataset.canvasGridBase) || 24;
    const { spacing, offsetX, offsetY } = canvasGridMetrics(viewport, base);
    const size = `${spacing}px ${spacing}px`;
    if (gridLayer.style.backgroundSize !== size) gridLayer.style.backgroundSize = size;
    gridLayer.style.transform = `translate3d(${offsetX}px, ${offsetY}px, 0)`;
}

export function applyCanvasLiveViewport(container: HTMLDivElement | null, viewport: ViewportTransform, notify = true) {
    if (!container) return;
    liveViewportValues.set(container, viewport);
    const committedScale = Number(container.style.getPropertyValue("--canvas-committed-scale")) || viewport.k;
    const elements = liveViewportDomState(container);
    if (!elements.worldLayer?.isConnected) elements.worldLayer = container.querySelector<HTMLElement>("[data-canvas-world-layer]");
    // 网格层会随“点/线/空白”切换挂载与卸载，失联后重新查找。
    if (!elements.gridLayer?.isConnected) elements.gridLayer = container.querySelector<HTMLElement>("[data-canvas-grid-layer]");
    const worldLayer = elements.worldLayer;
    if (worldLayer) {
        // 平移期间直接更新合成层，避免修改容器继承变量导致所有节点重新计算样式。
        worldLayer.style.transformOrigin = "0 0";
        worldLayer.style.transform = `translate3d(${viewport.x}px, ${viewport.y}px, 0) scale(${viewport.k / committedScale})`;
        const willChange = container.dataset.canvasViewportInteracting === "true" ? "transform" : "";
        if (worldLayer.style.willChange !== willChange) worldLayer.style.willChange = willChange;
    }
    if (elements.gridLayer) applyCanvasGridViewport(elements.gridLayer, viewport);
    const inverseScale = String(1 / Math.max(viewport.k, 0.05));
    // 连线控件在缩放预览中逐帧定尺寸，只更新控件自己的样式，平移时无需更新。
    if (elements.controlInverseScale !== inverseScale) {
        elements.controlInverseScale = inverseScale;
        for (const control of elements.screenControls) control.style.setProperty(SCREEN_CONTROL_INVERSE_SCALE, inverseScale);
    }
    // 交互期不要修改根容器上的继承变量。它们会让整棵节点 DOM 子树失效并
    // 触发样式重算；交互结束后由 CanvasViewport 的 committed render 一次性校正。
    if (container.dataset.canvasViewportInteracting !== "true") {
        container.style.setProperty("--canvas-live-scale", String(viewport.k));
        container.style.setProperty("--canvas-live-inverse-scale", inverseScale);
    }
    // 图形层必须逐帧跟随 DOM 世界层；浮层和滚动通知仍可按原频率节流。
    container.dispatchEvent(new CustomEvent<ViewportTransform>(CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT, { detail: viewport }));
    if (notify) {
        container.dispatchEvent(new CustomEvent<ViewportTransform>(CANVAS_VIEWPORT_PREVIEW_EVENT, { detail: viewport }));
        // Ant Design overlays watch scrollable ancestors, but CSS transforms do not emit layout events.
        container.dispatchEvent(new Event("scroll"));
    }
}

/**
 * 拖动期间只写 CSS translate 与临时 DOM 状态，不修改 React 文档、IndexedDB、journal 或历史。
 * 节点 DOM 每次拖动会话只查询一次，之后按节点 ID 直接更新。
 */
export function applyCanvasNodeDragPreview(container: HTMLDivElement | null, preview: CanvasNodeDragPreview | null, selectionBounds: HTMLElement | null = null) {
    if (!container) return;
    setCanvasGestureActive(container, "canvasNodeDragging", Boolean(preview));

    let state = nodeDragPreviewDomStates.get(container);
    if (!state) {
        state = { elementsById: new Map(), previousIds: new Set(), selectionBounds: null };
        nodeDragPreviewDomStates.set(container, state);
    }

    for (const nodeId of state.previousIds) {
        if (!preview?.nodeIds.has(nodeId)) state.elementsById.get(nodeId)?.style.removeProperty("translate");
    }
    if (state.selectionBounds !== selectionBounds) state.selectionBounds?.style.removeProperty("translate");
    state.selectionBounds = selectionBounds;

    state.previousIds.clear();
    if (preview) {
        if (state.elementsById.size === 0) {
            container.querySelectorAll<HTMLElement>("[data-node-id]").forEach((element) => {
                const nodeId = element.dataset.nodeId;
                if (nodeId) state?.elementsById.set(nodeId, element);
            });
        }
        for (const nodeId of preview.nodeIds) {
            const element = state.elementsById.get(nodeId);
            if (!element || !element.isConnected) continue;
            element.style.setProperty("translate", `${preview.x}px ${preview.y}px`);
            state.previousIds.add(nodeId);
        }
        state.selectionBounds?.style.setProperty("translate", `${preview.x}px ${preview.y}px`);
    } else {
        state.elementsById.clear();
        state.selectionBounds = null;
    }

    container.dispatchEvent(new CustomEvent<CanvasNodeDragPreview | null>(CANVAS_NODE_DRAG_PREVIEW_EVENT, { detail: preview }));
}

export function subscribeCanvasNodeDragPreview(container: HTMLDivElement, listener: (preview: CanvasNodeDragPreview | null) => void) {
    const handlePreview = (event: Event) => listener((event as CustomEvent<CanvasNodeDragPreview | null>).detail);
    container.addEventListener(CANVAS_NODE_DRAG_PREVIEW_EVENT, handlePreview);
    return () => container.removeEventListener(CANVAS_NODE_DRAG_PREVIEW_EVENT, handlePreview);
}

/** 对齐参考线与等距间距胶囊走独立实时通道（拖拽与缩放共用），不进入 React 状态。 */
export function applyCanvasAlignmentGuides(container: HTMLDivElement | null, overlay: CanvasAlignmentOverlay | null) {
    if (!container) return;
    container.dispatchEvent(new CustomEvent<CanvasAlignmentOverlay | null>(CANVAS_ALIGNMENT_GUIDES_EVENT, { detail: overlay }));
}

export function subscribeCanvasAlignmentGuides(container: HTMLDivElement, listener: (overlay: CanvasAlignmentOverlay | null) => void) {
    const handleGuides = (event: Event) => listener((event as CustomEvent<CanvasAlignmentOverlay | null>).detail);
    container.addEventListener(CANVAS_ALIGNMENT_GUIDES_EVENT, handleGuides);
    return () => container.removeEventListener(CANVAS_ALIGNMENT_GUIDES_EVENT, handleGuides);
}

export function subscribeCanvasGraphicsViewportPreview(container: HTMLDivElement, listener: (viewport: ViewportTransform) => void) {
    const handlePreview = (event: Event) => listener((event as CustomEvent<ViewportTransform>).detail);
    container.addEventListener(CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT, handlePreview);
    return () => container.removeEventListener(CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT, handlePreview);
}

export function subscribeCanvasViewportPreview(container: HTMLDivElement, listener: (viewport: ViewportTransform) => void) {
    const handlePreview = (event: Event) => listener((event as CustomEvent<ViewportTransform>).detail);
    container.addEventListener(CANVAS_VIEWPORT_PREVIEW_EVENT, handlePreview);
    return () => container.removeEventListener(CANVAS_VIEWPORT_PREVIEW_EVENT, handlePreview);
}

/** 框选几何只走实时通道，不进入 React 状态；Leafer overlay 直接订阅绘制。 */
export function applyCanvasSelectionPreview(container: HTMLDivElement | null, selection: SelectionBox | null) {
    if (!container) return;
    container.dispatchEvent(new CustomEvent<SelectionBox | null>(CANVAS_SELECTION_PREVIEW_EVENT, { detail: selection }));
}

export function subscribeCanvasSelectionPreview(container: HTMLDivElement, listener: (selection: SelectionBox | null) => void) {
    const handlePreview = (event: Event) => listener((event as CustomEvent<SelectionBox | null>).detail);
    container.addEventListener(CANVAS_SELECTION_PREVIEW_EVENT, handlePreview);
    return () => container.removeEventListener(CANVAS_SELECTION_PREVIEW_EVENT, handlePreview);
}

/** 框选期间直接在已挂载节点 DOM 上标记命中，不触发节点树重渲染。 */
export function applyCanvasNodeSelectionPreview(container: HTMLDivElement | null, delta: CanvasNodeSelectionPreviewDelta | null) {
    if (!container) return;
    let state = nodeSelectionPreviewDomStates.get(container);
    if (!state) {
        state = { elementsById: new Map(), includeIds: new Set(), removeIds: new Set() };
        nodeSelectionPreviewDomStates.set(container, state);
    }
    if (!delta) {
        for (const nodeId of state.includeIds) {
            const element = state.elementsById.get(nodeId);
            if (element?.dataset.canvasSelectionPreview === "include") delete element.dataset.canvasSelectionPreview;
        }
        for (const nodeId of state.removeIds) {
            const element = state.elementsById.get(nodeId);
            if (element?.dataset.canvasSelectionPreview === "remove") delete element.dataset.canvasSelectionPreview;
        }
        state.includeIds.clear();
        state.removeIds.clear();
        state.elementsById.clear();
        return;
    }

    if (state.elementsById.size === 0) {
        container.querySelectorAll<HTMLElement>("[data-node-id]").forEach((element) => {
            const nodeId = element.dataset.nodeId;
            if (nodeId) state.elementsById.set(nodeId, element);
        });
    }
    for (const nodeId of state.includeIds) {
        if (delta.includeNodeIds.has(nodeId)) continue;
        const element = state.elementsById.get(nodeId);
        if (element?.dataset.canvasSelectionPreview === "include") delete element.dataset.canvasSelectionPreview;
    }
    for (const nodeId of state.removeIds) {
        if (delta.removeNodeIds.has(nodeId)) continue;
        const element = state.elementsById.get(nodeId);
        if (element?.dataset.canvasSelectionPreview === "remove") delete element.dataset.canvasSelectionPreview;
    }
    state.includeIds = new Set(delta.includeNodeIds);
    state.removeIds = new Set(delta.removeNodeIds);
    for (const nodeId of state.includeIds) {
        const element = state.elementsById.get(nodeId);
        if (element?.isConnected) element.dataset.canvasSelectionPreview = "include";
    }
    for (const nodeId of state.removeIds) {
        const element = state.elementsById.get(nodeId);
        if (element?.isConnected) element.dataset.canvasSelectionPreview = "remove";
    }
}

export function registerCanvasScreenControl(container: HTMLDivElement | null, control: HTMLElement | null) {
    if (!container || !control) return () => undefined;
    const elements = liveViewportDomState(container);
    elements.screenControls.add(control);
    if (elements.controlInverseScale) control.style.setProperty(SCREEN_CONTROL_INVERSE_SCALE, elements.controlInverseScale);
    return () => {
        elements.screenControls.delete(control);
        control.style.removeProperty(SCREEN_CONTROL_INVERSE_SCALE);
    };
}

/** 连线创建草稿只通过 rAF 事件传递世界坐标，不进入 React 状态。 */
export function applyCanvasConnectionDraft(container: HTMLDivElement | null, draft: CanvasConnectionDraft | null) {
    if (!container) return;
    container.dispatchEvent(new CustomEvent<CanvasConnectionDraft | null>(CANVAS_CONNECTION_DRAFT_EVENT, { detail: draft }));
}

export function subscribeCanvasConnectionDraft(container: HTMLDivElement, listener: (draft: CanvasConnectionDraft | null) => void) {
    const handleDraft = (event: Event) => listener((event as CustomEvent<CanvasConnectionDraft | null>).detail);
    container.addEventListener(CANVAS_CONNECTION_DRAFT_EVENT, handleDraft);
    return () => container.removeEventListener(CANVAS_CONNECTION_DRAFT_EVENT, handleDraft);
}
