import { useContext, useEffect, useRef, type PointerEvent as ReactPointerEvent } from "react";

import { CanvasInteractionContext } from "./mfncanvas";
import { solveNodeResize } from "@/features/canvas/lib/node-resize-geometry";
import { CanvasNodeType, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";

type ResizeCorner = "top-left" | "top-right" | "bottom-left" | "bottom-right";
type ResizeCallback = (id: string, width: number, height: number, position?: Position) => void;

const MIN_WIDTH = 220;
const MIN_HEIGHT = 160;

/** 节点 resize：pointer capture + 几何求解，替代 window mousemove/mouseup 管理。 */
export function useCanvasNodeResize(node: CanvasNodeData, scale: number, onResize: ResizeCallback, readOnly = false) {
    const interaction = useContext(CanvasInteractionContext);
    const disposeRef = useRef<(() => void) | null>(null);
    const latestResizeRef = useRef(onResize);
    latestResizeRef.current = onResize;
    const disabled = readOnly || Boolean(node.metadata?.locked);

    useEffect(() => {
        if (disabled && disposeRef.current) {
            disposeRef.current();
            disposeRef.current = null;
        }
        return () => {
            disposeRef.current?.();
            disposeRef.current = null;
        };
    }, [node.id, disabled]);

    return (event: ReactPointerEvent<Element>, corner: ResizeCorner) => {
        event.stopPropagation();
        if (!interaction || !event.isPrimary || disabled || disposeRef.current || event.button !== 0 || !(scale > 0) || !Number.isFinite(scale)) return;
        event.preventDefault();
        const target = event.currentTarget;
        const pointerId = event.pointerId;
        const origin = { x: event.clientX, y: event.clientY };
        const keepRatio = (isCanvasImageNodeType(node.type) && !node.metadata?.freeResize) || node.type === CanvasNodeType.Video;
        const snapshot = {
            position: { ...node.position },
            width: node.width,
            height: node.height,
            minimumWidth: MIN_WIDTH,
            minimumHeight: MIN_HEIGHT,
            corner,
            ratio: keepRatio ? (node.metadata?.naturalWidth || node.width) / (node.metadata?.naturalHeight || node.height || 1) : undefined,
        };
        const element = target.closest<HTMLElement>("[data-node-id]");
        if (!element) return;
        const { width, height, transform } = element.style;
        let frame: number | undefined;
        let latest = origin;
        const solve = (point: Position) => solveNodeResize(snapshot, { x: (point.x - origin.x) / scale, y: (point.y - origin.y) / scale });
        const stop = () => {
            if (frame !== undefined) cancelAnimationFrame(frame);
            Object.assign(element.style, { width, height, transform });
            target.removeEventListener("lostpointercapture", lost);
            if (target.hasPointerCapture(pointerId)) target.releasePointerCapture(pointerId);
            disposeRef.current = null;
        };
        const lost = (e: Event) => { if ((e as PointerEvent).pointerId === pointerId) lease?.cancel(); };
        const lease = interaction.begin("resize", pointerId, {
            cancel: stop,
            move(p) {
                latest = p;
                frame ??= requestAnimationFrame(() => {
                    frame = undefined;
                    if (!lease?.active()) return;
                    const size = solve(latest);
                    element.style.width = `${size.width}px`;
                    element.style.height = `${size.height}px`;
                    element.style.transform = `translate(${size.position.x}px, ${size.position.y}px)`;
                });
            },
            up(p) {
                if (!lease?.end()) return;
                stop();
                if (origin.x === p.x && origin.y === p.y) return;
                const size = solve(p);
                latestResizeRef.current(node.id, size.width, size.height, size.position);
            },
        });
        if (!lease) return;
        disposeRef.current = lease.cancel;
        target.setPointerCapture(pointerId);
        target.addEventListener("lostpointercapture", lost);
    };
}
