import { useContext, useEffect, useLayoutEffect, useRef, type PointerEvent as ReactPointerEvent } from "react";

import { CanvasInteractionContext } from "./mfncanvas";
import { useCanvasAlignmentQueryPort } from "./canvas-alignment-query-context";
import { useCanvasNodeResizeMotion } from "./canvas-node-resize-motion";
import { solveNodeResize } from "@/features/canvas/lib/node-resize-geometry";
import { applyCanvasAlignmentGuides } from "@/features/canvas/viewport/live";
import { CanvasNodeType, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import {
    calculateResizeAlignment,
    createCanvasAlignmentContext,
    type CanvasAlignmentOverlay,
    type CanvasResizeCorner,
} from "../utils/canvas-alignment";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";

type ResizeCallback = (id: string, width: number, height: number, position?: Position) => void;

const MIN_WIDTH = 220;
const MIN_HEIGHT = 160;

function hasAlignmentOverlay(overlay: CanvasAlignmentOverlay): boolean {
    return overlay.lines.length > 0 || overlay.spacings.length > 0;
}

/** 节点 resize：pointer capture + 几何求解 + 按需对齐吸附（Alt 实时关闭、零回弹）。 */
export function useCanvasNodeResize(node: CanvasNodeData, scale: number, onResize: ResizeCallback, readOnly = false) {
    const interaction = useContext(CanvasInteractionContext);
    const alignmentQueryPort = useCanvasAlignmentQueryPort();
    const resizeMotion = useCanvasNodeResizeMotion();
    const disposeRef = useRef<(() => void) | null>(null);
    const latestResizeRef = useRef(onResize);
    useLayoutEffect(() => {
        latestResizeRef.current = onResize;
    }, [onResize]);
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

    return (event: ReactPointerEvent<Element>, corner: CanvasResizeCorner) => {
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

        // 仅在 pointerdown 瞬间按需拉取对齐上下文，避免给 <CanvasNode> 增加 prop 击穿 React.memo。
        const querySnapshot = alignmentQueryPort?.readSnapshot() ?? null;
        const container = querySnapshot?.container ?? element.closest<HTMLDivElement>("[data-canvas-viewport]") ?? null;
        const alignmentContext = querySnapshot
            ? createCanvasAlignmentContext(querySnapshot.nodes, new Set([node.id]), {
                  spatialIndex: querySnapshot.spatialIndex ?? null,
                  nodeById: querySnapshot.nodeById ?? null,
                  viewport: querySnapshot.viewport,
                  viewportSize: querySnapshot.size,
                  activeBounds: {
                      left: node.position.x,
                      top: node.position.y,
                      right: node.position.x + node.width,
                      bottom: node.position.y + node.height,
                  },
                  hiddenIds: querySnapshot.hiddenIds ?? null,
              })
            : null;

        const { width, height, transform } = element.style;
        let frame: number | undefined;
        let latest: Position = origin;
        let altActive = Boolean(event.altKey);

        const solve = (point: Position, disableSnap: boolean) => {
            const rawRect = solveNodeResize(snapshot, { x: (point.x - origin.x) / scale, y: (point.y - origin.y) / scale });
            if (disableSnap || !alignmentContext) {
                return { rect: rawRect, overlay: null as CanvasAlignmentOverlay | null };
            }
            const aligned = calculateResizeAlignment(rawRect, corner, alignmentContext, scale, snapshot.ratio, MIN_WIDTH, MIN_HEIGHT);
            return {
                rect: aligned.rect,
                overlay: hasAlignmentOverlay(aligned.overlay) ? aligned.overlay : null,
            };
        };

        const applyVisual = () => {
            const { rect, overlay } = solve(latest, altActive);
            element.style.width = `${rect.width}px`;
            element.style.height = `${rect.height}px`;
            element.style.transform = `translate(${rect.position.x}px, ${rect.position.y}px)`;
            resizeMotion?.setPreview(node.id, rect);
            applyCanvasAlignmentGuides(container, overlay);
        };

        const onKeyDown = (keyboardEvent: KeyboardEvent) => {
            if (keyboardEvent.key !== "Alt" || altActive) return;
            altActive = true;
            if (lease?.active()) applyVisual();
        };
        const onKeyUp = (keyboardEvent: KeyboardEvent) => {
            if (keyboardEvent.key !== "Alt" || !altActive) return;
            altActive = false;
            if (lease?.active()) applyVisual();
        };
        const onBlur = () => {
            altActive = false;
        };

        const stop = () => {
            if (frame !== undefined) cancelAnimationFrame(frame);
            frame = undefined;
            Object.assign(element.style, { width, height, transform });
            resizeMotion?.setPreview(node.id, null);
            applyCanvasAlignmentGuides(container, null);
            window.removeEventListener("keydown", onKeyDown);
            window.removeEventListener("keyup", onKeyUp);
            window.removeEventListener("blur", onBlur);
            target.removeEventListener("lostpointercapture", lost);
            try {
                if (target.hasPointerCapture?.(pointerId)) target.releasePointerCapture(pointerId);
            } catch {
                // 合成指针事件无真实 capture 时安全忽略。
            }
            disposeRef.current = null;
        };
        const lost = (e: Event) => {
            if ((e as PointerEvent).pointerId === pointerId) lease?.cancel();
        };
        const lease = interaction.begin("resize", pointerId, {
            cancel: stop,
            move(p) {
                latest = p;
                if (typeof p.altKey === "boolean") altActive = p.altKey;
                frame ??= requestAnimationFrame(() => {
                    frame = undefined;
                    if (!lease?.active()) return;
                    applyVisual();
                });
            },
            up(p) {
                if (!lease?.end()) return;
                const finalAlt = typeof p.altKey === "boolean" ? p.altKey : altActive;
                stop();
                if (origin.x === p.x && origin.y === p.y) return;
                const { rect } = solve(p, finalAlt);
                latestResizeRef.current(node.id, rect.width, rect.height, rect.position);
            },
        });
        if (!lease) return;
        disposeRef.current = lease.cancel;
        window.addEventListener("keydown", onKeyDown);
        window.addEventListener("keyup", onKeyUp);
        window.addEventListener("blur", onBlur);
        try {
            target.setPointerCapture?.(pointerId);
        } catch {
            // 部分合成指针不支持 capture，继续由 window 监听收尾避免卡死。
        }
        target.addEventListener("lostpointercapture", lost);
    };
}
