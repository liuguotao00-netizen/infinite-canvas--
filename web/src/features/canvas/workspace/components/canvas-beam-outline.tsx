import type { CSSProperties } from "react";

export const CANVAS_BEAM_STROKE_WIDTH = 2;

const CANVAS_BEAM_LAYERS = [0.35, 0.6, 0.9, 1.2, CANVAS_BEAM_STROKE_WIDTH, 1.65, 1.9, 2.1].map((width, index) => ({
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
