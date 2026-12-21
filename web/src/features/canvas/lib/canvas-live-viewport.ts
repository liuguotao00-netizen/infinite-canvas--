import type { ViewportTransform } from "@/shared/types/canvas";

const CANVAS_VIEWPORT_PREVIEW_EVENT = "canvas:viewport-preview";
const CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT = "canvas:graphics-viewport-preview";
const CANVAS_INTERACTION_CHANGE_EVENT = "canvas:interaction-change";
const SCREEN_CONTROL_INVERSE_SCALE = "--canvas-control-inverse-scale";



export function setCanvasGestureActive(container: HTMLDivElement | null, attribute: "canvasViewportInteracting", active: boolean) {
    if (!container || (container.dataset[attribute] === "true") === active) return;
    if (active) container.dataset[attribute] = "true";
    else delete container.dataset[attribute];
    container.ownerDocument.dispatchEvent(new Event(CANVAS_INTERACTION_CHANGE_EVENT));
}

export function observeCanvasGestureActive(doc: Document, listener: (active: boolean) => void) {
    const update = () => listener(Boolean(doc.querySelector('[data-canvas-viewport-interacting="true"]')));
    doc.addEventListener(CANVAS_INTERACTION_CHANGE_EVENT, update);
    update();
    return () => doc.removeEventListener(CANVAS_INTERACTION_CHANGE_EVENT, update);
}

type LiveViewportDomState = {
    worldLayer: HTMLElement | null;
    gridLayer: HTMLElement | null;
    controlInverseScale?: string;
    screenControls: Set<HTMLElement>;
};

const liveViewportElements = new WeakMap<HTMLDivElement, LiveViewportDomState>();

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
    // 标题和选框在交互期暂时跟随世界层缩放，换取连续帧的合成路径。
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
