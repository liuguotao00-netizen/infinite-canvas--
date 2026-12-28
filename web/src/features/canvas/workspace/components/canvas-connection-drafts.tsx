import { useLayoutEffect, useRef, type RefObject } from "react";

import type { CanvasConnectionStyle } from "@/features/canvas/lib/canvas-connection-geometry";
import { subscribeCanvasConnectionDraft, subscribeCanvasGraphicsViewportPreview } from "@/features/canvas/viewport/live";
import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import type { CanvasNodeData, ConnectionHandle, ViewportTransform } from "@/shared/types/canvas";
import { canvasConnectionDraftPath } from "./canvas-connections";

type CanvasConnectionDraftsProps = {
    containerRef: RefObject<HTMLDivElement | null>;
    viewport: ViewportTransform;
    theme: CanvasTheme;
    connectingParams: ConnectionHandle | null;
    connectionStyle?: CanvasConnectionStyle;
    nodeById: Map<string, CanvasNodeData>;
};

/** 连线创建草稿层：DOM + SVG 直接跟随实时视口与世界坐标，不进入 React 高频状态。 */
export function CanvasConnectionDrafts({ containerRef, viewport, theme, connectingParams, connectionStyle = "bezier", nodeById }: CanvasConnectionDraftsProps) {
    const worldRef = useRef<HTMLDivElement>(null);
    const basePathRef = useRef<SVGPathElement>(null);
    const accentPathRef = useRef<SVGPathElement>(null);
    const propsRef = useRef({ nodeById, connectingParams, connectionStyle });
    propsRef.current = { nodeById, connectingParams, connectionStyle };
    const active = Boolean(connectingParams);

    useLayoutEffect(() => {
        const world = worldRef.current;
        const container = containerRef.current;
        if (!active || !world || !container) return;
        const sync = (next: ViewportTransform) => {
            world.style.transform = `translate3d(${next.x}px, ${next.y}px, 0) scale(${next.k})`;
        };
        sync(viewport);
        const unsubscribeViewport = subscribeCanvasGraphicsViewportPreview(container, sync);
        const unsubscribeDraft = subscribeCanvasConnectionDraft(container, (draft) => {
            const handle = propsRef.current.connectingParams;
            const nodeId = draft?.nodeId || handle?.nodeId;
            const pathD = draft && nodeId
                ? canvasConnectionDraftPath(
                    propsRef.current.nodeById.get(nodeId),
                    draft,
                    draft.targetNodeId ? propsRef.current.nodeById.get(draft.targetNodeId) : undefined,
                    propsRef.current.connectionStyle,
                )
                : null;
            if (basePathRef.current) basePathRef.current.setAttribute("d", pathD || "");
            if (accentPathRef.current) accentPathRef.current.setAttribute("d", pathD || "");
        });
        return () => {
            unsubscribeViewport();
            unsubscribeDraft();
        };
    }, [active, containerRef, viewport]);

    if (!active) return null;
    return (
        <div data-canvas-connection-drafts aria-hidden className="pointer-events-none absolute inset-0 z-[7] overflow-hidden">
            <div ref={worldRef} className="absolute left-0 top-0 origin-top-left" style={{ transform: `translate3d(${viewport.x}px, ${viewport.y}px, 0) scale(${viewport.k})` }}>
                <svg width={1} height={1} className="absolute overflow-visible">
                    <path ref={basePathRef} fill="none" stroke={theme.node.muted} strokeWidth={2} strokeOpacity={0.72} strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
                    <path ref={accentPathRef} fill="none" stroke={theme.node.activeStroke} strokeWidth={2} strokeOpacity={0.85} strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
                </svg>
            </div>
        </div>
    );
}
