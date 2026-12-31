/**
 * Agent 全屏态画布预览窗纯域几何（L1 纯 TS，零 React/DOM）：
 * - 全屏放大阅读/审图时，右下角默认展示可自由拖拽的实时画布预览小窗；
 * - 拖拽与窗口缩放时始终夹紧在当前视口可见范围内，防止丢失标题栏。
 */

export type AgentPreviewPosition = {
    x: number;
    y: number;
};

export const AGENT_PREVIEW_WIDTH = 320;
export const AGENT_PREVIEW_HEIGHT = 236;
const AGENT_PREVIEW_MARGIN = 24;
const AGENT_PREVIEW_TOP_INSET = 64;

function clamp(value: number, min: number, max: number): number {
    return Math.min(Math.max(value, min), Math.max(min, max));
}

/** 将画布预览窗坐标夹紧在当前视口安全区内，防止拖出屏幕或窗口缩小时不可达。 */
export function clampAgentPreviewPosition(
    pos: AgentPreviewPosition,
    viewportWidth: number,
    viewportHeight: number,
): AgentPreviewPosition {
    const safeVW = Math.max(AGENT_PREVIEW_WIDTH + AGENT_PREVIEW_MARGIN * 2, viewportWidth);
    const safeVH = Math.max(AGENT_PREVIEW_HEIGHT + AGENT_PREVIEW_MARGIN * 2, viewportHeight);
    return {
        x: clamp(Math.round(pos.x), AGENT_PREVIEW_MARGIN, safeVW - AGENT_PREVIEW_WIDTH - AGENT_PREVIEW_MARGIN),
        y: clamp(Math.round(pos.y), AGENT_PREVIEW_TOP_INSET, safeVH - AGENT_PREVIEW_HEIGHT - AGENT_PREVIEW_MARGIN),
    };
}
