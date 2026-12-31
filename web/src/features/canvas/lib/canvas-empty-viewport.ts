import type { CanvasNodeData, ViewportTransform } from "@/shared/types/canvas";

/** 空视图停留多久后才提醒，避免快速平移路过空区时闪烁弹出。 */
export const CANVAS_EMPTY_VIEWPORT_NOTICE_DELAY_MS = 200;

type CanvasViewportBounds = {
    left: number;
    top: number;
    right: number;
    bottom: number;
};

type CanvasViewportSize = {
    width: number;
    height: number;
};

/** 计算当前视口在画布世界坐标系下的可见矩形。 */
function canvasViewportWorldBounds(viewport: ViewportTransform, size: CanvasViewportSize): CanvasViewportBounds {
    return {
        left: -viewport.x / viewport.k,
        top: -viewport.y / viewport.k,
        right: (size.width - viewport.x) / viewport.k,
        bottom: (size.height - viewport.y) / viewport.k,
    };
}

function nodeIntersectsBounds(node: Pick<CanvasNodeData, "position" | "width" | "height">, bounds: CanvasViewportBounds) {
    return (
        node.position.x < bounds.right &&
        node.position.x + node.width > bounds.left &&
        node.position.y < bounds.bottom &&
        node.position.y + node.height > bounds.top
    );
}

/** 判断视口内是否一个节点都看不到；画布本身无节点时不触发空视图提醒。 */
export function isCanvasViewportEmpty(
    nodes: readonly CanvasNodeData[],
    viewport: ViewportTransform,
    size: CanvasViewportSize,
): boolean {
    if (!nodes.length || size.width <= 0 || size.height <= 0 || viewport.k <= 0) return false;
    const bounds = canvasViewportWorldBounds(viewport, size);
    return !nodes.some((node) => nodeIntersectsBounds(node, bounds));
}

/** 返回距离当前视口中心最近的节点（按节点几何中心欧氏距离）。 */
export function nearestCanvasNodeToViewport(
    nodes: readonly CanvasNodeData[],
    viewport: ViewportTransform,
    size: CanvasViewportSize,
): CanvasNodeData | null {
    if (!nodes.length || size.width <= 0 || size.height <= 0 || viewport.k <= 0) return null;
    const bounds = canvasViewportWorldBounds(viewport, size);
    const centerX = (bounds.left + bounds.right) / 2;
    const centerY = (bounds.top + bounds.bottom) / 2;
    let nearest: CanvasNodeData | null = null;
    let nearestDistance = Number.POSITIVE_INFINITY;
    for (const node of nodes) {
        const dx = node.position.x + node.width / 2 - centerX;
        const dy = node.position.y + node.height / 2 - centerY;
        const distance = dx * dx + dy * dy;
        if (distance < nearestDistance) {
            nearestDistance = distance;
            nearest = node;
        }
    }
    return nearest;
}

export type CanvasEmptyViewportNoticeState = "hidden" | "pending" | "shown" | "dismissed";

/**
 * 空视图提醒状态机：
 * - 进入空视图先进入 pending，停留满延迟后转为 shown；
 * - 视口内重新出现节点时立即归位 hidden；
 * - 用户主动关闭后进入 dismissed，本次空视图不再重复弹出，直到离开空视图后再次进入才重新 pending。
 */
export function nextCanvasEmptyViewportNoticeState(
    state: CanvasEmptyViewportNoticeState,
    empty: boolean,
    delayElapsed: boolean,
): CanvasEmptyViewportNoticeState {
    if (!empty) return "hidden";
    if (state === "dismissed" || state === "shown") return state;
    return delayElapsed ? "shown" : "pending";
}
