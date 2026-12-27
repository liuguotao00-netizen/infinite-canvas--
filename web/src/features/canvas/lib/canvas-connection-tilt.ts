import type { CanvasNodeData, Position } from "@/shared/types/canvas";

export type CanvasConnectionApproach = { nodeId: string; point: Position } | null;

/** 仅在目标节点切换时更新接近点，避免拖线过程触发 React 高频重渲染。 */
export function latchCanvasConnectionApproach(previous: CanvasConnectionApproach, nodeId: string | null, point: Position): CanvasConnectionApproach {
    if (!nodeId) return null;
    return previous?.nodeId === nodeId ? previous : { nodeId, point: { ...point } };
}

/** 以世界坐标计算指针在节点内的归一化位置，换算成稳定的透视倾斜与高光位置。 */
export function canvasConnectionTilt(node: Pick<CanvasNodeData, "position" | "width" | "height">, point?: Position | null) {
    if (!point || node.width <= 0 || node.height <= 0) return undefined;
    const x = Math.max(0, Math.min(1, (point.x - node.position.x) / node.width));
    const y = Math.max(0, Math.min(1, (point.y - node.position.y) / node.height));
    if (!Number.isFinite(x) || !Number.isFinite(y)) return undefined;
    return { rotateX: (0.5 - y) * 16, rotateY: (x - 0.5) * 16, glareX: `${x * 100}%`, glareY: `${y * 100}%` };
}
