import { useEffect, useState, type RefObject } from "react";

import { observeCanvasOverlayBounds, type CanvasOverlayBounds } from "@/features/canvas/lib/canvas-overlay-layout";

const DEFAULT_BOUNDS: CanvasOverlayBounds = { left: 12, top: 68, right: 1200, bottom: 700 };

/** 订阅画布 unobscured 边界；只在 chrome 尺寸/挂载变化时更新，不参与平移帧。 */
export function useCanvasOverlayLayout(containerRef?: RefObject<HTMLDivElement | null>) {
    const [bounds, setBounds] = useState<CanvasOverlayBounds>(DEFAULT_BOUNDS);
    useEffect(() => {
        const container = containerRef?.current;
        if (!container) return;
        return observeCanvasOverlayBounds(container, (next) =>
            setBounds((current) =>
                current.left === next.left && current.top === next.top && current.right === next.right && current.bottom === next.bottom ? current : next,
            ),
        );
    }, [containerRef]);
    return bounds;
}
