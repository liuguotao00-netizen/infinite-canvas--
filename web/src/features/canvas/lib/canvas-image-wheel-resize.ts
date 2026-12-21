import { solveNodeResize } from "@/features/canvas/lib/node-resize-geometry";
import type { CanvasNodeData } from "@/shared/types/canvas";

const IMAGE_WHEEL_MIN_SIZE = 220;

/** Ctrl/Cmd+滚轮：单张图片等比缩放显示尺寸（不缩放画布）。 */
export function imageWheelSize(node: CanvasNodeData, delta: number) {
    const ratio = node.width / Math.max(node.height, 1);
    const factor = Math.exp(-Math.max(-240, Math.min(240, delta)) * 0.0015);
    const size = solveNodeResize(
        {
            position: node.position,
            width: node.width,
            height: node.height,
            minimumWidth: IMAGE_WHEEL_MIN_SIZE,
            minimumHeight: IMAGE_WHEEL_MIN_SIZE / ratio,
            ratio,
            corner: "bottom-right",
        },
        { x: node.width * (factor - 1), y: node.height * (factor - 1) },
    );
    return {
        ...size,
        position: {
            x: node.position.x + (node.width - size.width) / 2,
            y: node.position.y + (node.height - size.height) / 2,
        },
    };
}