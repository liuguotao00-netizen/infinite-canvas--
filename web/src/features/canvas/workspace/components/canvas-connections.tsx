import { memo, useState, type MouseEvent as ReactMouseEvent } from "react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasConnection, CanvasNodeData } from "@/shared/types/canvas";

import { CANVAS_BEAM_STROKE_WIDTH, CanvasConnectionBeam } from "./canvas-beam-outline";
import { useCanvasVisualNode } from "./canvas-node-resize-motion";

/** 唯一连线路径计算：React SVG 与 Leafer 拖动图形层共用。 */
export function canvasConnectionPath(from: CanvasNodeData, to: CanvasNodeData) {
    const startX = from.position.x + from.width;
    const startY = from.position.y + from.height / 2;
    const endX = to.position.x;
    const endY = to.position.y + to.height / 2;
    const curvature = Math.max(Math.abs(endX - startX) * 0.5, 50);
    return {
        pathD: `M ${startX} ${startY} C ${startX + curvature} ${startY}, ${endX - curvature} ${endY}, ${endX} ${endY}`,
        startX,
        startY,
        endX,
        endY,
    };
}

function connectionBeamColor(theme: (typeof canvasThemes)[keyof typeof canvasThemes]) {
    return theme.node.activeStroke;
}

export const ConnectionPath = memo(function ConnectionPath({
    connection,
    from,
    to,
    active,
    visualMode = "full",
    hideVisual = false,
    onSelect,
    onContextMenu,
}: {
    connection: CanvasConnection;
    from: CanvasNodeData;
    to: CanvasNodeData;
    active: boolean;
    visualMode?: "full" | "hover-only";
    hideVisual?: boolean;
    onSelect: (connectionId: string) => void;
    onContextMenu?: (event: ReactMouseEvent<SVGPathElement>, connection: CanvasConnection) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [hovered, setHovered] = useState(false);
    const visualFrom = useCanvasVisualNode(from);
    const visualTo = useCanvasVisualNode(to);
    const { pathD, startX, startY, endX, endY } = canvasConnectionPath(visualFrom, visualTo);
    const emphasized = active || hovered;
    const showVisual = !hideVisual && (visualMode === "full" || hovered);
    const showEmphasis = !hideVisual && emphasized;
    const beam = connectionBeamColor(theme);

    return (
        <g>
            <path
                data-connection-id={connection.id}
                data-connection-from={connection.fromNodeId}
                data-connection-to={connection.toNodeId}
                d={pathD}
                stroke="transparent"
                strokeWidth="16"
                fill="none"
                style={{ cursor: "pointer", pointerEvents: "stroke" }}
                onMouseEnter={() => setHovered(true)}
                onMouseLeave={() => setHovered(false)}
                onClick={(event) => {
                    event.stopPropagation();
                    onSelect(connection.id);
                }}
                onContextMenu={(event) => {
                    event.preventDefault();
                    event.stopPropagation();
                    onContextMenu?.(event, connection);
                }}
            />
            {showVisual || showEmphasis ? (
                <g
                    data-connection-visual
                    style={{
                        pointerEvents: "none",
                        transform: hovered ? "translateY(-1.5px)" : "translateY(0)",
                        transition: "transform 160ms cubic-bezier(0.22, 1, 0.36, 1)",
                    }}
                >
                    {showVisual ? (
                        <>
                            <path
                                data-connection-id={connection.id}
                                data-connection-from={connection.fromNodeId}
                                data-connection-to={connection.toNodeId}
                                d={pathD}
                                stroke={theme.node.muted}
                                strokeWidth={CANVAS_BEAM_STROKE_WIDTH}
                                strokeOpacity={0.82}
                                fill="none"
                                strokeLinecap="round"
                                strokeLinejoin="round"
                                style={{ pointerEvents: "none" }}
                            />
                            <circle cx={startX} cy={startY} r={2.5} fill={emphasized ? beam : theme.node.muted} fillOpacity={0.8} style={{ pointerEvents: "none" }} />
                            <circle cx={endX} cy={endY} r={2.5} fill={emphasized ? beam : theme.node.muted} fillOpacity={0.8} style={{ pointerEvents: "none" }} />
                        </>
                    ) : null}
                    {showEmphasis ? <CanvasConnectionBeam pathD={pathD} color={beam} /> : null}
                </g>
            ) : null}
        </g>
    );
});

/** 连线创建草稿路径：草稿层按世界坐标逐帧写 d，不触发 React 重渲染。 */
export function canvasConnectionDraftPath(
    node: CanvasNodeData | undefined,
    draft: { handleType: "source" | "target"; worldX: number; worldY: number },
    target: CanvasNodeData | undefined,
) {
    if (!node) return null;
    const isSource = draft.handleType === "source";
    const startX = !isSource && target ? target.position.x + target.width : isSource ? node.position.x + node.width : draft.worldX;
    const startY = !isSource && target ? target.position.y + target.height / 2 : isSource ? node.position.y + node.height / 2 : draft.worldY;
    const endX = isSource && target ? target.position.x : isSource ? draft.worldX : node.position.x;
    const endY = isSource && target ? target.position.y + target.height / 2 : isSource ? draft.worldY : node.position.y + node.height / 2;
    const distance = Math.abs(endX - startX);
    return `M ${startX} ${startY} C ${startX + distance * 0.5} ${startY}, ${endX - distance * 0.5} ${endY}, ${endX} ${endY}`;
}