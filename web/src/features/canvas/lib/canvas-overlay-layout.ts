import { CanvasNodeType, type CanvasNodeData, type Position, type ViewportTransform } from "@/shared/types/canvas";

export type CanvasOverlayBounds = { left: number; top: number; right: number; bottom: number };
type Size = { width: number; height: number };
const NODE_PANEL_LAYOUT_EVENT = "canvas:node-panel-layout";
const nodePanelLayouts = new WeakMap<HTMLElement, Map<HTMLElement, CanvasOverlayBounds>>();
let activeOverlaySequence = 0;

export function updateCanvasNodePanelBounds(container: HTMLElement, panel: HTMLElement, bounds: CanvasOverlayBounds | null) {
    let layouts = nodePanelLayouts.get(container);
    const previous = layouts?.get(panel);
    if (bounds && previous && bounds.left === previous.left && bounds.top === previous.top && bounds.right === previous.right && bounds.bottom === previous.bottom) return;
    if (!bounds && !previous) return;
    if (!layouts) {
        layouts = new Map();
        nodePanelLayouts.set(container, layouts);
    }
    if (bounds) layouts.set(panel, bounds);
    else layouts.delete(panel);
    container.dispatchEvent(new Event(NODE_PANEL_LAYOUT_EVENT));
}

export function canvasNodePanelBounds(container: HTMLElement) {
    return [...(nodePanelLayouts.get(container)?.values() || [])];
}

export function subscribeCanvasNodePanelBounds(container: HTMLElement, listener: () => void) {
    container.addEventListener(NODE_PANEL_LAYOUT_EVENT, listener);
    return () => container.removeEventListener(NODE_PANEL_LAYOUT_EVENT, listener);
}

export function canvasOverlayBounds(size: Size, insets: Partial<CanvasOverlayBounds> = {}): CanvasOverlayBounds {
    const right = Math.max(12, Math.min(size.width - 12, insets.right ?? size.width));
    const bottom = Math.max(12, Math.min(size.height - 12, insets.bottom ?? size.height));
    return { left: Math.min(Math.max(12, insets.left ?? 12), right), top: Math.min(Math.max(12, insets.top ?? 12), bottom), right, bottom };
}

function overlayChromeElements(root: HTMLElement) {
    const left = [...root.querySelectorAll<HTMLElement>("[data-canvas-floating-nav],[data-canvas-side-panel]")];
    const top = [...root.querySelectorAll<HTMLElement>("[data-canvas-topbar]")];
    const right = [...root.querySelectorAll<HTMLElement>("[data-canvas-agent-panel]")];
    const bottom = [...root.querySelectorAll<HTMLElement>("[data-canvas-toolbar],[data-canvas-zoom-controls],[data-canvas-minimap]")];
    return { left, top, right, bottom };
}

/** 只读测量屏幕空间 chrome；仅在尺寸/挂载变化时触发，不在画布平移帧反复测量。 */
export function observeCanvasOverlayBounds(container: HTMLElement, onChange: (bounds: CanvasOverlayBounds) => void) {
    const root = container.closest("main") || container;
    let observed = new Set<Element>();
    const resizeObserver = new ResizeObserver(() => {
        observeCurrent();
        measure();
    });
    const observeCurrent = () => {
        const elements = overlayChromeElements(root);
        const next = new Set<Element>([container, root, ...elements.left, ...elements.top, ...elements.right, ...elements.bottom]);
        for (const element of observed) {
            if (!next.has(element)) resizeObserver.unobserve(element);
        }
        for (const element of next) {
            if (!observed.has(element)) resizeObserver.observe(element);
        }
        observed = next;
    };
    const measure = () => {
        const rect = container.getBoundingClientRect();
        const elements = overlayChromeElements(root);
        const visibleRects = (list: HTMLElement[]) =>
            list
                .map((element) => element.getBoundingClientRect())
                .filter((item) => item.width > 0 && item.height > 0 && item.right > rect.left && item.left < rect.right && item.bottom > rect.top && item.top < rect.bottom);
        const rightRects = visibleRects(elements.right);
        onChange(
            canvasOverlayBounds(rect, {
                left: Math.max(12, ...visibleRects(elements.left).map((item) => item.right - rect.left + 12)),
                top: Math.max(12, ...visibleRects(elements.top).map((item) => item.bottom - rect.top + 12)),
                right: Math.min(rect.width - 12, ...rightRects.map((item) => item.left - rect.left - 12)),
                bottom: Math.min(rect.height - 12, ...visibleRects(elements.bottom).map((item) => item.top - rect.top - 12)),
            }),
        );
    };
    const chrome = "[data-canvas-floating-nav],[data-canvas-side-panel],[data-canvas-topbar],[data-canvas-agent-panel],[data-canvas-toolbar],[data-canvas-zoom-controls],[data-canvas-minimap]";
    const stateObserver = new MutationObserver((records) => {
        // 忽略世界层、面板和工具条自身的定位写入，避免预览帧强制布局和观察器自触发。
        const relevant = records.some(({ type, target, addedNodes, removedNodes }) => {
            if (type === "attributes") return observed.has(target as Element) || (target instanceof Element && target.matches(chrome));
            return [...addedNodes, ...removedNodes].some((item) => item instanceof Element && (item.matches(chrome) || item.querySelector(chrome)));
        });
        if (!relevant) return;
        observeCurrent();
        measure();
    });
    stateObserver.observe(root, { attributes: true, attributeFilter: ["class", "style", "data-canvas-agent-panel"], childList: true, subtree: true });
    window.addEventListener("resize", measure);
    observeCurrent();
    measure();
    return () => {
        resizeObserver.disconnect();
        stateObserver.disconnect();
        window.removeEventListener("resize", measure);
    };
}

/**
 * 画布底部一行：左边是视图控制条，右边是主工具条。
 * 右侧停靠面板时，主工具条在控制条右侧剩余空间居中；否则与顶栏对齐在画布正中，必要时右移或抬到上一行。
 */
export function canvasBottomRowLayout(controls: { left: number; right: number }, row: { left: number; right: number }, toolbarWidth: number, gap: number, { evenGaps = false }: { evenGaps?: boolean } = {}) {
    const maxShift = Math.max(0, Math.floor((row.right - row.left - toolbarWidth) / 2));
    const shiftFrom = (start: number) => Math.min(maxShift, Math.max(0, Math.round((start - row.left) / 2)));
    const besideControls = controls.right + gap;
    if (besideControls + toolbarWidth > row.right) return { shift: shiftFrom(controls.left), stacked: true };
    if (evenGaps) return { shift: shiftFrom(besideControls), stacked: false };
    const clearControls = Math.ceil(besideControls - (row.left + row.right - toolbarWidth) / 2);
    return { shift: Math.min(maxShift, Math.max(shiftFrom(controls.left), clearControls, 0)), stacked: false };
}

/** 三档工具栏级别决策：按实测宽度折叠，展开保留 16px 迟滞避免临界点反复折叠。 */
export function resolveCanvasToolbarLevel(availableWidth: number, tierWidths: readonly number[], current: number) {
    const safeCurrent = Math.min(2, Math.max(0, current));
    let next = safeCurrent;
    while (next < 2 && tierWidths[next] > availableWidth) next += 1;
    while (next > 0 && tierWidths[next - 1] + 16 <= availableWidth) next -= 1;
    return next;
}

export function canvasToolbarLayoutLevel(availableWidth: number, measuredWidths: readonly number[], current: number) {
    for (let level = 0; level < current; level++) {
        if (measuredWidths[level] > 0 && measuredWidths[level] <= availableWidth) return level;
    }
    return measuredWidths[current] > availableWidth ? Math.min(2, current + 1) : current;
}

/** 工具条锚点是底边中心；横向只受安全区约束，面板仅参与纵向避让。 */
export function placeCanvasNodeToolbar(node: CanvasNodeData, viewport: ViewportTransform, bounds: CanvasOverlayBounds, size: Size, panels: readonly CanvasOverlayBounds[]) {
    const half = Math.min(size.width, bounds.right - bounds.left) / 2;
    const center = viewport.x + (node.position.x + node.width / 2) * viewport.k;
    const left = Math.min(Math.max(center, bounds.left + half), bounds.right - half);
    const nodeTop = viewport.y + node.position.y * viewport.k;
    const nodeBottom = nodeTop + node.height * viewport.k;
    const min = bounds.top + size.height;
    const preferred = Math.max(min, Math.min(nodeTop - 30, bounds.bottom));
    const obstacles = panels.filter((panel) => left + half > panel.left && left - half < panel.right);
    const fits = (bottom: number) => bottom >= min && bottom <= bounds.bottom && obstacles.every((panel) => bottom <= panel.top - 8 || bottom - size.height >= panel.bottom + 8);
    if (fits(preferred)) return { left, top: preferred };

    const above = obstacles.map((panel) => panel.top - 8).filter((y) => y <= preferred).sort((a, b) => b - a);
    const below = obstacles.map((panel) => panel.bottom + 8 + size.height).filter((y) => y >= preferred).sort((a, b) => a - b);
    const candidates = [...above, ...below].filter(fits);
    const clear = candidates.find((y) => y <= nodeTop || y - size.height >= nodeBottom);
    return { left, top: clear ?? candidates[0] ?? min };
}

/** 节点编辑面板最小宽度 720（配置节点 680），随节点屏幕宽度放大，最大 920。 */
export function resolveCanvasNodePanelWidth(node: CanvasNodeData, viewport: ViewportTransform) {
    const minimum = node.type === CanvasNodeType.Config ? 680 : 720;
    return Math.min(920, Math.max(minimum, Math.round(node.width * viewport.k * 1.5)));
}

export function placeCanvasNodePanel(node: CanvasNodeData, viewport: ViewportTransform, bounds: CanvasOverlayBounds, size: Size, dragOffset?: Position | null) {
    const width = Math.min(size.width, Math.max(0, bounds.right - bounds.left));
    const height = Math.min(size.height, Math.max(0, bounds.bottom - bounds.top));
    const center = viewport.x + (node.position.x + (dragOffset?.x || 0) + node.width / 2) * viewport.k;
    const nodeTop = viewport.y + (node.position.y + (dragOffset?.y || 0)) * viewport.k;
    const nodeBottom = nodeTop + node.height * viewport.k;
    const below = nodeBottom + 10;
    const above = nodeTop - height - 10;
    const placement = below + height > bounds.bottom && above >= bounds.top ? "above" : "below";
    return {
        left: Math.min(Math.max(center - width / 2, bounds.left), bounds.right - width),
        top: Math.min(Math.max(placement === "above" ? above : below, bounds.top), bounds.bottom - height),
        placement,
    };
}

/**
 * 画布内无暗罩悬浮工具面板定位（供 3D 视角球 / AI 打光等工具面板共用）：
 * - 默认锚定在目标节点右侧 16px；右侧超出安全区时自动翻转至节点左侧；
 * - 两侧均不足时在可用安全区内居中钳位；叠加用户手动拖拽偏移后仍钳位在安全区内。
 */
export function placeCanvasFloatingToolPanel(
    node: CanvasNodeData,
    viewport: ViewportTransform,
    bounds: CanvasOverlayBounds,
    size: Size,
    manualOffset?: Position | null,
) {
    const availWidth = Math.max(0, bounds.right - bounds.left);
    const availHeight = Math.max(0, bounds.bottom - bounds.top);
    const width = Math.min(size.width, availWidth);
    const height = Math.min(size.height, availHeight);
    const gap = 16;
    const nodeLeft = viewport.x + node.position.x * viewport.k;
    const nodeRight = nodeLeft + node.width * viewport.k;
    const nodeCenterY = viewport.y + (node.position.y + node.height / 2) * viewport.k;

    const rightCandidate = nodeRight + gap;
    const leftCandidate = nodeLeft - gap - width;
    let baseLeft: number;
    let side: "right" | "left" | "center";
    if (rightCandidate + width <= bounds.right) {
        baseLeft = rightCandidate;
        side = "right";
    } else if (leftCandidate >= bounds.left) {
        baseLeft = leftCandidate;
        side = "left";
    } else {
        baseLeft = bounds.left + (availWidth - width) / 2;
        side = "center";
    }
    const baseTop = nodeCenterY - height / 2;
    const offsetX = manualOffset?.x || 0;
    const offsetY = manualOffset?.y || 0;

    return {
        left: Math.round(Math.min(Math.max(baseLeft + offsetX, bounds.left), Math.max(bounds.left, bounds.right - width))),
        top: Math.round(Math.min(Math.max(baseTop + offsetY, bounds.top), Math.max(bounds.top, bounds.bottom - height))),
        width: Math.round(width),
        maxHeight: Math.round(availHeight),
        side,
    };
}

/** 轻量 active overlay 层级：最近交互的浮层获得更高 z-index，不散落硬编码临时层级。 */
export function nextCanvasOverlayZIndex() {
    activeOverlaySequence += 1;
    return 80 + Math.min(20, activeOverlaySequence % 20);
}

export function resetCanvasOverlayZIndexForTest() {
    activeOverlaySequence = 0;
}
