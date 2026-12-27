import { CANVAS_LIQUID_GLASS_FILTER_ID } from "@/shared/lib/canvas-theme";

/** 隐藏 SVG 滤镜定义：给画布玻璃浮层提供液态折射（backdrop-filter: url(#...)）。 */
export function CanvasLiquidGlassFilter() {
    return (
        <svg
            aria-hidden="true"
            width="0"
            height="0"
            style={{ position: "fixed", width: 0, height: 0, overflow: "hidden", pointerEvents: "none" }}
        >
            <defs>
                <filter id={CANVAS_LIQUID_GLASS_FILTER_ID} x="-20%" y="-20%" width="140%" height="140%" colorInterpolationFilters="sRGB">
                    <feTurbulence type="fractalNoise" baseFrequency="0.004 0.006" numOctaves="1" seed="17" result="noise" />
                    <feGaussianBlur in="noise" stdDeviation="2.4" result="softNoise" />
                    <feDisplacementMap in="SourceGraphic" in2="softNoise" scale="5" xChannelSelector="R" yChannelSelector="G" result="refracted" />
                    <feGaussianBlur in="refracted" stdDeviation="0.25" />
                </filter>
            </defs>
        </svg>
    );
}
