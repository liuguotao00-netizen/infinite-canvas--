import { useState, type MouseEvent as ReactMouseEvent } from "react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasConnection, CanvasNodeData, ConnectionHandle, Position } from "@/shared/types/canvas";

import { CANVAS_BEAM_STROKE_WIDTH, CanvasConnectionBeam } from "./canvas-beam-outline";

function connectionBeamColor(theme: (typeof canvasThemes)[keyof typeof canvasThemes]) {
    return theme.node.activeStroke;
}

export function ConnectionPath({
    connection,
    from,
    to,
    active,
    onSelect,
    onContextMenu,
}: {
    connection: CanvasConnection;
    from: CanvasNodeData;
    to: CanvasNodeData;
    active: boolean;
    onSelect: (connectionId: string) => void;
    onContextMenu?: (event: ReactMouseEvent<SVGPathElement>, connection: CanvasConnection) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [hovered, setHovered] = useState(false);
    const startX = from.position.x + from.width;
    const startY = from.position.y + from.height / 2;
    const endX = to.position.x;
    const endY = to.position.y + to.height / 2;
    const dx = Math.abs(endX - startX);
    const curvature = Math.max(dx * 0.5, 50);
    const pathD = `M ${startX} ${startY} C ${startX + curvature} ${startY}, ${endX - curvature} ${endY}, ${endX} ${endY}`;
    const emphasized = active || hovered;
    const beam = connectionBeamColor(theme);

    return (
        <g>
            <path
                data-connection-id={connection.id}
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
            <path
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
            {emphasized ? <CanvasConnectionBeam pathD={pathD} color={beam} /> : null}
        </g>
    );
}

export function ActiveConnectionPath({ node, handle, mouseWorld, target }: { node?: CanvasNodeData; handle: ConnectionHandle; mouseWorld: Position; target?: CanvasNodeData }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    if (!node) return null;

    const startX = handle.handleType === "source" ? node.position.x + node.width : mouseWorld.x;
    const startY = handle.handleType === "source" ? node.position.y + node.height / 2 : mouseWorld.y;
    const endX = handle.handleType === "source" ? mouseWorld.x : node.position.x;
    const endY = handle.handleType === "source" ? mouseWorld.y : node.position.y + node.height / 2;
    const snappedStartX = handle.handleType === "target" && target ? target.position.x + target.width : startX;
    const snappedStartY = handle.handleType === "target" && target ? target.position.y + target.height / 2 : startY;
    const snappedEndX = handle.handleType === "source" && target ? target.position.x : endX;
    const snappedEndY = handle.handleType === "source" && target ? target.position.y + target.height / 2 : endY;
    const distance = Math.abs(snappedEndX - snappedStartX);
    const pathD = `M ${snappedStartX} ${snappedStartY} C ${snappedStartX + distance * 0.5} ${snappedStartY}, ${snappedEndX - distance * 0.5} ${snappedEndY}, ${snappedEndX} ${snappedEndY}`;
    const beam = connectionBeamColor(theme);

    return (
        <g style={{ pointerEvents: "none" }}>
            <path d={pathD} stroke={theme.node.muted} strokeWidth={CANVAS_BEAM_STROKE_WIDTH} strokeOpacity={0.72} fill="none" strokeLinecap="round" />
            <CanvasConnectionBeam pathD={pathD} color={beam} />
        </g>
    );
}