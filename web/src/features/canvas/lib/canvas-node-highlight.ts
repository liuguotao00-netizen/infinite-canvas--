// 节点高亮状态计算：聚焦 > 连线目标 > 选中 > 关联；样式与 data-node-state 共用同一判定，避免两处漂移。
type CanvasNodeVisualState = "focus" | "target" | "selected" | "related" | "idle";

type CanvasNodeHighlightInput = {
    isSelected: boolean;
    isRelated: boolean;
    isFocusRelated: boolean;
    isConnectionTarget: boolean;
    isHovered?: boolean;
    isGroupDropTarget?: boolean;
    baseStroke?: string;
    activeStroke: string;
    status?: string;
};

type CanvasNodeHighlight = {
    nodeState: CanvasNodeVisualState;
    dataState: string;
    highlightShadow: string | undefined;
};

// 描边不占布局宽度；缩放时与实时视口同步，交互只改变颜色。
function selectionRing(stroke: string) {
    return `0 0 0 calc(1px * var(--canvas-live-inverse-scale, 1)) ${stroke}`;
}

export function resolveCanvasNodeHighlight(input: CanvasNodeHighlightInput): CanvasNodeHighlight {
    const { isSelected, isRelated, isFocusRelated, isConnectionTarget, isHovered, activeStroke, status } = input;
    const nodeState: CanvasNodeVisualState = isFocusRelated
        ? "focus"
        : isConnectionTarget
          ? "target"
          : isSelected
            ? "selected"
            : isRelated
              ? "related"
              : "idle";
    let stroke = input.baseStroke;
    if (input.isGroupDropTarget || nodeState === "target" || nodeState === "focus") {
        stroke = activeStroke;
    } else if (nodeState === "selected") {
        stroke = `color-mix(in srgb, ${activeStroke} 84%, transparent)`;
    } else if (nodeState === "related" || isHovered) {
        stroke = `color-mix(in srgb, ${activeStroke} ${nodeState === "related" ? 46 : 28}%, transparent)`;
    }
    const highlightShadow = stroke ? selectionRing(stroke) : undefined;

    const dataState = status || (nodeState === "focus" || nodeState === "target" || nodeState === "selected" ? "active" : nodeState);
    return { nodeState, dataState, highlightShadow };
}