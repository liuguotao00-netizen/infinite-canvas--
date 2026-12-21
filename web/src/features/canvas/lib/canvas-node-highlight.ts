// 节点高亮状态计算：聚焦 > 连线目标 > 选中 > 关联；样式与 data-node-state 共用同一判定，避免两处漂移。
type CanvasNodeVisualState = "focus" | "target" | "selected" | "related" | "idle";

type CanvasNodeHighlightInput = {
    isSelected: boolean;
    isRelated: boolean;
    isFocusRelated: boolean;
    isConnectionTarget: boolean;
    activeStroke: string;
    status?: string;
};

type CanvasNodeHighlight = {
    nodeState: CanvasNodeVisualState;
    dataState: string;
    highlightShadow: string | undefined;
};

export function resolveCanvasNodeHighlight(input: CanvasNodeHighlightInput): CanvasNodeHighlight {
    const { isSelected, isRelated, isFocusRelated, isConnectionTarget, activeStroke, status } = input;
    const nodeState: CanvasNodeVisualState = isFocusRelated
        ? "focus"
        : isConnectionTarget
          ? "target"
          : isSelected
            ? "selected"
            : isRelated
              ? "related"
              : "idle";
    const highlightShadow = isConnectionTarget
        ? `0 0 0 2px ${activeStroke}, 0 0 18px color-mix(in srgb, ${activeStroke} 38%, transparent)`
        : isRelated
          ? `0 0 0 1px ${activeStroke}`
          : undefined;
    const dataState = status || (nodeState === "focus" || nodeState === "target" || nodeState === "selected" ? "active" : nodeState);
    return { nodeState, dataState, highlightShadow };
}
