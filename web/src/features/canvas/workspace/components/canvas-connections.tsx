import { memo, useState, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent } from "react";

import { buildCanvasConnectionPathD, type CanvasConnectionStyle } from "@/features/canvas/lib/canvas-connection-geometry";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasConnection, CanvasNodeData } from "@/shared/types/canvas";

import { CANVAS_BEAM_STROKE_WIDTH, CanvasConnectionBeam } from "./canvas-beam-outline";
import { useCanvasVisualNode } from "./canvas-node-resize-motion";

/** 唯一连线路径计算：React SVG 与 Leafer 拖动图形层共用。 */
export function canvasConnectionPath(from: CanvasNodeData, to: CanvasNodeData, style: CanvasConnectionStyle = "bezier") {
    const startX = from.position.x + from.width;
    const startY = from.position.y + from.height / 2;
    const endX = to.position.x;
    const endY = to.position.y + to.height / 2;
    return {
        pathD: buildCanvasConnectionPathD(startX, startY, endX, endY, style),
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
    connectionStyle = "bezier",
    reconnecting = false,
    readOnly = false,
    visualMode = "full",
    hideVisual = false,
    onSelect,
    onContextMenu,
    onReconnectStart,
}: {
    connection: CanvasConnection;
    from: CanvasNodeData;
    to: CanvasNodeData;
    active: boolean;
    connectionStyle?: CanvasConnectionStyle;
    reconnecting?: boolean;
    readOnly?: boolean;
    visualMode?: "full" | "hover-only";
    hideVisual?: boolean;
    onSelect: (connectionId: string) => void;
    onContextMenu?: (event: ReactMouseEvent<SVGPathElement>, connection: CanvasConnection) => void;
    onReconnectStart?: (event: ReactPointerEvent<SVGCircleElement>, connection: CanvasConnection, movedEnd: "source" | "target") => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [hovered, setHovered] = useState(false);
    const visualFrom = useCanvasVisualNode(from);
    const visualTo = useCanvasVisualNode(to);
    const { pathD, startX, startY, endX, endY } = canvasConnectionPath(visualFrom, visualTo, connectionStyle);
    const emphasized = active || hovered;
    const showVisual = !hideVisual && (reconnecting || visualMode === "full" || hovered);
    const showEmphasis = !hideVisual && !reconnecting && emphasized;
    const showReconnectHandles = Boolean(emphasized && !readOnly && !hideVisual && !reconnecting && onReconnectStart);
    const beam = connectionBeamColor(theme);

    return (
        <g
            onMouseEnter={() => setHovered(true)}
            onMouseLeave={() => setHovered(false)}
        >
            <path
                data-connection-id={connection.id}
                data-connection-from={connection.fromNodeId}
                data-connection-to={connection.toNodeId}
                d={pathD}
                stroke="transparent"
                strokeWidth="16"
                fill="none"
                style={{ cursor: reconnecting ? "default" : "pointer", pointerEvents: reconnecting ? "none" : "stroke" }}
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
                    data-connection-reconnecting={reconnecting ? "true" : undefined}
                    style={{
                        pointerEvents: "none",
                        transform: hovered && !reconnecting ? "translateY(-1.5px)" : "translateY(0)",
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
                                strokeOpacity={reconnecting ? 0.22 : 0.82}
                                strokeDasharray={reconnecting ? "4 4" : undefined}
                                fill="none"
                                strokeLinecap="round"
                                strokeLinejoin="round"
                                style={{ pointerEvents: "none" }}
                            />
                            {!reconnecting ? (
                                <>
                                    <circle cx={startX} cy={startY} r={2.5} fill={emphasized ? beam : theme.node.muted} fillOpacity={0.8} style={{ pointerEvents: "none" }} />
                                    <circle cx={endX} cy={endY} r={2.5} fill={emphasized ? beam : theme.node.muted} fillOpacity={0.8} style={{ pointerEvents: "none" }} />
                                </>
                            ) : null}
                        </>
                    ) : null}
                    {showEmphasis ? <CanvasConnectionBeam pathD={pathD} color={beam} /> : null}
                </g>
            ) : null}
            {showReconnectHandles ? (
                <g>
                    {(
                        [
                            { movedEnd: "source", cx: startX, cy: startY, label: "拖拽重连起点" },
                            { movedEnd: "target", cx: endX, cy: endY, label: "拖拽重连终点" },
                        ] as const
                    ).map(({ movedEnd, cx, cy, label }) => (
                        <g key={movedEnd}>
                            <circle
                                cx={cx}
                                cy={cy}
                                r={5.5}
                                fill={theme.canvas.background}
                                stroke={beam}
                                strokeWidth={2}
                                style={{ pointerEvents: "none" }}
                            />
                            <circle
                                cx={cx}
                                cy={cy}
                                r={11}
                                fill="transparent"
                                aria-label={label}
                                data-connection-id={connection.id}
                                data-connection-reconnect-handle={movedEnd}
                                style={{ cursor: "grab", pointerEvents: "all" }}
                                onMouseDown={(event) => event.stopPropagation()}
                                onClick={(event) => event.stopPropagation()}
                                onPointerDown={(event) => {
                                    event.stopPropagation();
                                    onReconnectStart?.(event, connection, movedEnd);
                                }}
                            />
                        </g>
                    ))}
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
    style: CanvasConnectionStyle = "bezier",
) {
    if (!node) return null;
    const isSource = draft.handleType === "source";
    const startX = !isSource && target ? target.position.x + target.width : isSource ? node.position.x + node.width : draft.worldX;
    const startY = !isSource && target ? target.position.y + target.height / 2 : isSource ? node.position.y + node.height / 2 : draft.worldY;
    const endX = isSource && target ? target.position.x : isSource ? draft.worldX : node.position.x;
    const endY = isSource && target ? target.position.y + target.height / 2 : isSource ? draft.worldY : node.position.y + node.height / 2;
    return buildCanvasConnectionPathD(startX, startY, endX, endY, style);
}