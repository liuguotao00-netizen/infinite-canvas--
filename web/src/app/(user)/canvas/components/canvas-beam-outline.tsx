import type { CSSProperties } from "react";

export const CANVAS_BEAM_STROKE_WIDTH = 2;

export const CANVAS_BEAM_LAYERS = [0.35, 0.6, 0.9, 1.2, CANVAS_BEAM_STROKE_WIDTH, 1.65, 1.9, 2.1].map((width, index) => ({
    length: 36 - index * 4,
    offset: -index * 4,
    width,
    opacity: 0.14 + index * 0.07,
}));

export function CanvasConnectionBeam({ pathD, color }: { pathD: string; color: string }) {
    return (
        <g data-connection-beam aria-hidden="true" style={{ pointerEvents: "none" }}>
            {CANVAS_BEAM_LAYERS.map(({ length, offset, width, opacity }) => (
                <path
                    key={length}
                    className="canvas-connection-comet"
                    d={pathD}
                    pathLength={300}
                    stroke={color}
                    strokeWidth={width}
                    strokeOpacity={opacity}
                    strokeDasharray={`${length} ${100 - length}`}
                    strokeDashoffset={offset}
                    strokeLinecap="round"
                    fill="none"
                    style={{ "--canvas-beam-offset": `${offset}px` } as CSSProperties}
                />
            ))}
        </g>
    );
}

type RectBeamProps = {
    width: number;
    height: number;
    radius: number;
    beamColor: string;
    baseColor: string;
    inset?: number;
};

/** 节点选中描边：与连线选中相同的彗星光束动画。 */
export function CanvasRectSelectionBeam({ width, height, radius, beamColor, baseColor, inset = 1 }: RectBeamProps) {
    const innerW = Math.max(0, width - inset * 2);
    const innerH = Math.max(0, height - inset * 2);
    const rx = Math.min(radius, innerW / 2, innerH / 2);
    const rect = { x: inset, y: inset, width: innerW, height: innerH, rx, ry: rx, fill: "none" as const };
    return (
        <svg className="pointer-events-none absolute inset-0 z-[3] overflow-visible" width={width} height={height} aria-hidden>
            <rect {...rect} pathLength={300} stroke={baseColor} strokeWidth={CANVAS_BEAM_STROKE_WIDTH} strokeOpacity={0.82} strokeLinecap="round" strokeLinejoin="round" />
            {CANVAS_BEAM_LAYERS.map(({ length, offset, width: strokeW, opacity }) => (
                <rect
                    key={length}
                    {...rect}
                    pathLength={300}
                    className="canvas-connection-comet"
                    stroke={beamColor}
                    strokeWidth={strokeW}
                    strokeOpacity={opacity}
                    strokeDasharray={`${length} ${100 - length}`}
                    strokeDashoffset={offset}
                    strokeLinecap="round"
                    strokeLinejoin="round"
                    style={{ "--canvas-beam-offset": `${offset}px` } as CSSProperties}
                />
            ))}
        </svg>
    );
}