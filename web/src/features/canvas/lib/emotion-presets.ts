/**
 * 表情精调工作区纯域几何、预设与文案工具（L1 底层纯域，零 React / DOM 依赖）：
 * - 统一收口情绪坐标盘维度标签、视口锚点几何计算、人脸框去重与状态栏文案派生；
 * - 供 `workspace/components/canvas-emotion-workspace.tsx` 单源消费，保持 UI 组件精简可读。
 */
import type { CanvasNodeData, ViewportTransform } from "@/shared/types/canvas";
import type { PortraitFaceBox } from "../media/domain/portrait-emotion";

export type EmotionWorkspaceStatus = "detecting" | "selecting" | "manual" | "editing" | "generating" | "error";

export type EmotionWorkspaceCharacter = {
    id: string;
    name: string;
    faceBox: PortraitFaceBox;
};

/** 5×5 情绪坐标盘四向轴标常量。 */
export const EMOTION_PAD_AXES = {
    top: "激动",
    bottom: "平静",
    left: "亲近",
    right: "疏离",
} as const;

export function clampEmotionNumber(value: number, min: number, max: number): number {
    return Math.min(Math.max(value, min), max);
}

/** 判定两个检测/手动人脸框是否指向同一人脸区域（允许 1px 浮点抖动）。 */
export function isSameEmotionFace(left: PortraitFaceBox, right: PortraitFaceBox): boolean {
    return (
        left.id === right.id ||
        (Math.abs(left.x - right.x) < 1 &&
            Math.abs(left.y - right.y) < 1 &&
            Math.abs(left.width - right.width) < 1 &&
            Math.abs(left.height - right.height) < 1)
    );
}

/** 计算图片内容在屏幕容器中的实际渲染矩形（兼容 freeResize 与保持原比例居中裁切）。 */
export function computeEmotionImageScreenRect(
    node: CanvasNodeData,
    viewport: ViewportTransform,
    imageWidth: number,
    imageHeight: number,
): { left: number; top: number; width: number; height: number } {
    const nodeWidth = node.width * viewport.k;
    const nodeHeight = node.height * viewport.k;
    const nodeLeft = viewport.x + node.position.x * viewport.k;
    const nodeTop = viewport.y + node.position.y * viewport.k;
    if (node.metadata?.freeResize || !imageWidth || !imageHeight) {
        return { left: nodeLeft, top: nodeTop, width: nodeWidth, height: nodeHeight };
    }
    const scale = Math.min(nodeWidth / imageWidth, nodeHeight / imageHeight);
    const width = imageWidth * scale;
    const height = imageHeight * scale;
    return { left: nodeLeft + (nodeWidth - width) / 2, top: nodeTop + (nodeHeight - height) / 2, width, height };
}

/** 计算节点正上方紧凑状态条在画布容器内的不越界锚点坐标。 */
export function computeEmotionToolbarScreenRect(
    node: CanvasNodeData,
    viewport: ViewportTransform,
    containerSize: { width: number; height: number },
    elementSize: { width: number; height: number },
): { left: number; top: number } {
    const width = Math.min(elementSize.width || 420, Math.max(320, containerSize.width - 24));
    const height = elementSize.height || 48;
    const nodeRect = computeEmotionImageScreenRect(
        node,
        viewport,
        node.metadata?.naturalWidth || node.width,
        node.metadata?.naturalHeight || node.height,
    );
    const left = clampEmotionNumber(nodeRect.left + nodeRect.width / 2 - width / 2, 12, Math.max(12, containerSize.width - width - 12));
    const above = nodeRect.top - height - 10;
    const top =
        above >= 72
            ? above
            : clampEmotionNumber(nodeRect.top + nodeRect.height + 10, 72, Math.max(72, containerSize.height - height - 12));
    return { left, top };
}

/** 计算节点正下方 580px 原位表情面板的不越界锚点坐标。 */
export function computeEmotionPanelScreenRect(
    node: CanvasNodeData,
    viewport: ViewportTransform,
    containerSize: { width: number; height: number },
    elementSize: { width: number; height: number },
): { left: number; top: number } {
    const width = Math.min(elementSize.width || 580, Math.max(320, containerSize.width - 24));
    const height = elementSize.height || 308;
    const nodeRect = computeEmotionImageScreenRect(
        node,
        viewport,
        node.metadata?.naturalWidth || node.width,
        node.metadata?.naturalHeight || node.height,
    );
    const left = clampEmotionNumber(nodeRect.left + nodeRect.width / 2 - width / 2, 12, Math.max(12, containerSize.width - width - 12));
    const below = nodeRect.top + nodeRect.height + 12;
    const maxTop = Math.max(72, containerSize.height - height - 16);
    const top = below <= maxTop ? below : clampEmotionNumber(nodeRect.top - height - 12, 72, maxTop);
    return { left, top };
}

/** 依据当前工作区状态生成顶部状态条中文提示文案。 */
export function resolveEmotionToolbarLabel(status: EmotionWorkspaceStatus, faceCount: number, error: string): string {
    if (status === "detecting") return "正在识别图中人脸...";
    if (status === "manual") return "在图片上按住拖拽，框选需要调表情的人脸";
    if (status === "selecting") return `已识别 ${faceCount} 张人脸，点击亮窗选择人物`;
    return error || "点击人脸或手动框选要调整的人物";
}
