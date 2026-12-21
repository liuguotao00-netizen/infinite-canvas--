"use client";

import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

import { applyCanvasLiveViewport, setCanvasGestureActive } from "@/features/canvas/lib/canvas-live-viewport";
import { CANVAS_MAX_SCALE, CANVAS_MIN_SCALE } from "@/features/canvas/lib/canvas-view-controls";
import { isDiscreteCanvasWheel } from "@/features/canvas/lib/canvas-wheel";
import { canvasWheelBelongsToViewport, canvasWheelIntentTarget, createCanvasWheelIntent } from "@/features/canvas/lib/canvas-wheel-intent";
import { canvasThemes, type CanvasBackgroundMode } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { ViewportTransform } from "@/shared/types/canvas";
import type { CanvasAlignmentGuides } from "../utils/canvas-alignment";

type InfiniteCanvasProps = {
    containerRef: React.RefObject<HTMLDivElement | null>;
    viewport: ViewportTransform;
    tool: "select" | "pan";
    backgroundMode?: CanvasBackgroundMode;
    alignmentGuides?: CanvasAlignmentGuides;
    onViewportChange: (viewport: ViewportTransform) => void;
    onCanvasMouseDown?: (event: React.PointerEvent<HTMLDivElement>) => void;
    onCanvasDeselect?: () => void;
    onCanvasDoubleClick?: (event: React.MouseEvent<HTMLDivElement>) => void;
    onContextMenu?: (event: React.MouseEvent) => void;
    onDrop?: (event: React.DragEvent<HTMLDivElement>) => void;
    /** pan 工具下是否允许点击/选择节点（分享只读页需要点击节点高亮关联）。 */
    allowNodeInteractionInPan?: boolean;
    children: React.ReactNode;
};

function applyViewportToDom({
    viewport,
    worldRef,
    gridRef,
    verticalGuideRef,
    horizontalGuideRef,
    guides,
    backgroundMode,
}: {
    viewport: ViewportTransform;
    worldRef: React.RefObject<HTMLDivElement | null>;
    gridRef: React.RefObject<HTMLDivElement | null>;
    verticalGuideRef: React.RefObject<HTMLDivElement | null>;
    horizontalGuideRef: React.RefObject<HTMLDivElement | null>;
    guides: CanvasAlignmentGuides;
    backgroundMode: CanvasBackgroundMode;
}) {
    if (gridRef.current && backgroundMode !== "blank") {
        const gridSize = 32 * viewport.k;
        const x = viewport.x % gridSize;
        const y = viewport.y % gridSize;
        gridRef.current.style.backgroundPosition = `${x}px ${y}px`;
        gridRef.current.style.backgroundSize = `${gridSize}px ${gridSize}px`;
    }
    if (verticalGuideRef.current) {
        const visible = typeof guides.vertical === "number";
        verticalGuideRef.current.style.display = visible ? "block" : "none";
        if (visible) verticalGuideRef.current.style.left = `${viewport.x + (guides.vertical as number) * viewport.k}px`;
    }
    if (horizontalGuideRef.current) {
        const visible = typeof guides.horizontal === "number";
        horizontalGuideRef.current.style.display = visible ? "block" : "none";
        if (visible) horizontalGuideRef.current.style.top = `${viewport.y + (guides.horizontal as number) * viewport.k}px`;
    }
}

export function InfiniteCanvas({ containerRef, viewport, tool, backgroundMode = "lines", alignmentGuides = {}, onViewportChange, onCanvasMouseDown, onCanvasDeselect, onCanvasDoubleClick, onContextMenu, onDrop, allowNodeInteractionInPan = false, children }: InfiniteCanvasProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const worldRef = useRef<HTMLDivElement | null>(null);
    const gridRef = useRef<HTMLDivElement | null>(null);
    const verticalGuideRef = useRef<HTMLDivElement | null>(null);
    const horizontalGuideRef = useRef<HTMLDivElement | null>(null);
    const onViewportChangeRef = useRef(onViewportChange);
    const onCanvasDeselectRef = useRef(onCanvasDeselect);
    const scheduleLiveViewportRef = useRef<(next: ViewportTransform) => void>(() => undefined);
    const handleWheelRef = useRef<(event: WheelEvent) => void>(() => undefined);
    const liveViewportRef = useRef(viewport);
    onViewportChangeRef.current = onViewportChange;
    onCanvasDeselectRef.current = onCanvasDeselect;
    const frameRef = useRef<number | null>(null);
    const syncTimerRef = useRef<number | null>(null);
    const pendingViewportRef = useRef<ViewportTransform | null>(null);
    const panState = useRef({
        isPanning: false,
        pointerId: -1,
        button: -1,
        startX: 0,
        startY: 0,
        initialX: 0,
        initialY: 0,
        hasMoved: false,
        startedOnBackground: false,
    });
    const [isSpacePressed, setIsSpacePressed] = useState(false);
    const [isPanning, setIsPanning] = useState(false);
    const wheelIntentRef = useRef(createCanvasWheelIntent<Element>());

    const commitLiveViewport = useCallback(() => {
        if (syncTimerRef.current) window.clearTimeout(syncTimerRef.current);
        syncTimerRef.current = window.setTimeout(() => {
            syncTimerRef.current = null;
            pendingViewportRef.current = null;
            setCanvasGestureActive(containerRef.current, "canvasViewportInteracting", false);
            onViewportChangeRef.current(liveViewportRef.current);
        }, 120);
    }, [containerRef]);

    const paintLiveViewport = useCallback((next: ViewportTransform) => {
        liveViewportRef.current = next;
        setCanvasGestureActive(containerRef.current, "canvasViewportInteracting", true);
        applyCanvasLiveViewport(containerRef.current, next, false);
        applyViewportToDom({
            viewport: next,
            worldRef,
            gridRef,
            verticalGuideRef,
            horizontalGuideRef,
            guides: alignmentGuides,
            backgroundMode,
        });
        if (gridRef.current) gridRef.current.style.transform = "";
    }, [alignmentGuides, backgroundMode, containerRef]);

    const scheduleLiveViewport = useCallback((next: ViewportTransform) => {
        pendingViewportRef.current = next;
        liveViewportRef.current = next;
        if (frameRef.current) return;
        frameRef.current = requestAnimationFrame(() => {
            frameRef.current = null;
            const pending = pendingViewportRef.current;
            if (pending) paintLiveViewport(pending);
        });
    }, [paintLiveViewport]);
    scheduleLiveViewportRef.current = scheduleLiveViewport;

    useLayoutEffect(() => {
        const live = liveViewportRef.current;
        const settled = live.x === viewport.x && live.y === viewport.y && live.k === viewport.k;
        const interacting = containerRef.current?.dataset.canvasViewportInteracting === "true";
        // 滚轮/拖拽进行中：React 状态会落后，继续画 live，不能用旧 live 把菜单缩放盖回去。
        if (!settled && interacting) {
            paintLiveViewport(live);
            return;
        }
        liveViewportRef.current = viewport;
        if (worldRef.current) worldRef.current.style.transform = `translate3d(${viewport.x}px, ${viewport.y}px, 0)`;
        if (gridRef.current) gridRef.current.style.transform = "";
        applyViewportToDom({
            viewport,
            worldRef,
            gridRef,
            verticalGuideRef,
            horizontalGuideRef,
            guides: alignmentGuides,
            backgroundMode,
        });
    }, [alignmentGuides, backgroundMode, containerRef, paintLiveViewport, viewport]);

    useEffect(() => {
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.code !== "Space") return;
            const target = event.target instanceof Element ? event.target : null;
            if (event.target instanceof HTMLInputElement || event.target instanceof HTMLTextAreaElement || event.target instanceof HTMLSelectElement || target?.closest("[contenteditable='true']")) return;
            event.preventDefault();
            setIsSpacePressed(true);
        };

        const handleKeyUp = (event: KeyboardEvent) => {
            if (event.code === "Space") {
                const target = event.target instanceof Element ? event.target : null;
                if (!(event.target instanceof HTMLInputElement || event.target instanceof HTMLTextAreaElement || event.target instanceof HTMLSelectElement || target?.closest("[contenteditable='true']"))) event.preventDefault();
                setIsSpacePressed(false);
            }
        };

        const handleBlur = () => {
            wheelIntentRef.current.reset();
            setIsSpacePressed(false);
            panState.current.isPanning = false;
            panState.current.pointerId = -1;
            setIsPanning(false);
            document.body.style.cursor = "";
        };

        window.addEventListener("keydown", handleKeyDown);
        window.addEventListener("keyup", handleKeyUp);
        window.addEventListener("blur", handleBlur);
        return () => {
            window.removeEventListener("keydown", handleKeyDown);
            window.removeEventListener("keyup", handleKeyUp);
            window.removeEventListener("blur", handleBlur);
        };
    }, []);

    const WHEEL_IGNORE_SELECTOR =
        "input,textarea,select,[contenteditable]:not([contenteditable='false']),[data-canvas-no-zoom],[data-canvas-wheel-scroll],.ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown";

    const handleWheel = (event: React.WheelEvent<HTMLDivElement> | WheelEvent) => {
        const target = event.target instanceof Element ? event.target : null;
        const container = containerRef.current;
        if (!container || !canvasWheelBelongsToViewport(target, container)) return;
        if (target?.closest(".ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown,[role='dialog'],[role='menu'],[role='listbox'],[data-canvas-resource-mention-menu]")) return;

        const native = "nativeEvent" in event ? event.nativeEvent : event;
        const absX = Math.abs(event.deltaX);
        const absY = Math.abs(event.deltaY);
        const isPinchZoom = event.ctrlKey || event.metaKey;
        const intentTarget = canvasWheelIntentTarget(target);
        const forceCanvas = isPinchZoom || event.shiftKey || absX > absY;
        const wheelOwner = wheelIntentRef.current.resolve(intentTarget, { clientX: event.clientX, clientY: event.clientY }, performance.now(), forceCanvas);
        if (intentTarget && wheelOwner === "scroll") return;
        if (!intentTarget && target?.closest(WHEEL_IGNORE_SELECTOR) && !isPinchZoom) {
            if (event.shiftKey || absX > absY) event.preventDefault();
            return;
        }
        const deltaMode = native.deltaMode ?? 0;
        const looksLikeMouseWheel = isDiscreteCanvasWheel(event.deltaY, deltaMode);
        const looksLikeTrackpadPan = !isPinchZoom && (event.shiftKey || Math.abs(event.deltaX) > 0 || (!looksLikeMouseWheel && Math.abs(event.deltaY) > 0));

        event.preventDefault();
        if (event instanceof WheelEvent) event.stopPropagation();

        const currentViewport = liveViewportRef.current;
        if (looksLikeTrackpadPan) {
            const panX = event.shiftKey && Math.abs(event.deltaX) < 1 ? event.deltaY : event.deltaX;
            const panY = event.shiftKey && Math.abs(event.deltaX) < 1 ? 0 : event.deltaY;
            scheduleLiveViewport({
                x: currentViewport.x - panX,
                y: currentViewport.y - panY,
                k: currentViewport.k,
            });
            commitLiveViewport();
            return;
        }

        const zoomDelta = isPinchZoom && !looksLikeMouseWheel ? 24 : 72;
        const factor = Math.pow(1.1, -event.deltaY / zoomDelta);
        const newScale = Math.min(Math.max(currentViewport.k * factor, CANVAS_MIN_SCALE), CANVAS_MAX_SCALE);
        const rect = container.getBoundingClientRect();
        const mouseX = event.clientX - rect.left;
        const mouseY = event.clientY - rect.top;
        const worldX = (mouseX - currentViewport.x) / currentViewport.k;
        const worldY = (mouseY - currentViewport.y) / currentViewport.k;
        scheduleLiveViewport({
            x: mouseX - worldX * newScale,
            y: mouseY - worldY * newScale,
            k: newScale,
        });
        commitLiveViewport();
    };
    handleWheelRef.current = (event) => {
        if (!(event instanceof WheelEvent)) return;
        handleWheel(event);
    };

    const finishPan = (commit = true) => {
        if (!panState.current.isPanning) return;
        const state = panState.current;
        panState.current = { ...state, isPanning: false, pointerId: -1, button: -1 };
        setIsPanning(false);
        document.body.style.cursor = "";
        if (containerRef.current && state.pointerId >= 0) {
            try {
                containerRef.current.releasePointerCapture(state.pointerId);
            } catch {}
        }
        if (commit) {
            if (syncTimerRef.current) window.clearTimeout(syncTimerRef.current);
            syncTimerRef.current = null;
            pendingViewportRef.current = null;
            setCanvasGestureActive(containerRef.current, "canvasViewportInteracting", false);
            onViewportChangeRef.current(liveViewportRef.current);
        }
    };

    const beginPan = (event: React.PointerEvent<HTMLDivElement>, startedOnBackground: boolean) => {
        event.preventDefault();
        event.stopPropagation();
        event.currentTarget.setPointerCapture(event.pointerId);
        const current = liveViewportRef.current;
        panState.current = {
            isPanning: true,
            pointerId: event.pointerId,
            button: event.button,
            startX: event.clientX,
            startY: event.clientY,
            initialX: current.x,
            initialY: current.y,
            hasMoved: false,
            startedOnBackground,
        };
        if (worldRef.current) worldRef.current.style.willChange = "transform";
        if (gridRef.current) gridRef.current.style.willChange = "background-position, background-size";
        setCanvasGestureActive(containerRef.current, "canvasViewportInteracting", true);
        setIsPanning(true);
        document.body.style.cursor = "grabbing";
    };

    const handlePointerDownCapture = (event: React.PointerEvent<HTMLDivElement>) => {
        if (event.button !== 1) return;
        const target = event.target instanceof Element ? event.target : null;
        if (target?.closest("[data-canvas-no-zoom],.ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown")) return;
        const isBackgroundClick = !target?.closest("[data-node-id],[data-connection-id]");
        beginPan(event, isBackgroundClick);
    };

    const handlePointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
        if (event.button === 1) return;
        const target = event.target instanceof Element ? event.target : null;
        const temporaryTool = isSpacePressed;
        const activeTool = temporaryTool ? (tool === "select" ? "pan" : "select") : tool;
        const shouldPan = event.button === 0 && activeTool === "pan";
        if (activeTool === "pan" && (!target || !event.currentTarget.contains(target))) return;
        if (target?.closest("[data-canvas-no-zoom]") && activeTool !== "pan") return;
        if (target?.closest("[data-connection-create-menu]")) return;
        const isBackgroundClick = !target?.closest("[data-node-id],[data-connection-id]");
        if (event.button === 0 && isBackgroundClick && document.activeElement instanceof HTMLElement && (document.activeElement.isContentEditable || document.activeElement instanceof HTMLMediaElement)) document.activeElement.blur();

        if (shouldPan) {
            if (allowNodeInteractionInPan && !isBackgroundClick) return;
            beginPan(event, isBackgroundClick);
            return;
        }

        if (event.button === 0 && isBackgroundClick) {
            event.preventDefault();
            event.currentTarget.setPointerCapture(event.pointerId);
            onCanvasMouseDown?.(event);
        }
    };

    const handleDoubleClick = (event: React.MouseEvent<HTMLDivElement>) => {
        const target = event.target instanceof Element ? event.target : null;
        if (target?.closest("[data-canvas-no-zoom],[data-node-id],[data-connection-id],[data-connection-create-menu]")) return;
        onCanvasDoubleClick?.(event);
    };

    useEffect(() => {
        const handlePointerMove = (event: PointerEvent) => {
            const state = panState.current;
            if (!state.isPanning || event.pointerId !== state.pointerId) return;
            const dx = event.clientX - state.startX;
            const dy = event.clientY - state.startY;
            if (Math.abs(dx) > 3 || Math.abs(dy) > 3) state.hasMoved = true;
            const nextViewport = {
                x: state.initialX + dx,
                y: state.initialY + dy,
                k: liveViewportRef.current.k,
            };
            scheduleLiveViewportRef.current(nextViewport);
        };

        const handlePointerUp = (event: PointerEvent) => {
            const state = panState.current;
            if (!state.isPanning || event.pointerId !== state.pointerId) return;
            if (!state.hasMoved && state.startedOnBackground && state.button === 0) onCanvasDeselectRef.current?.();
            if (worldRef.current) worldRef.current.style.willChange = "";
            if (gridRef.current) gridRef.current.style.willChange = "";
            setCanvasGestureActive(containerRef.current, "canvasViewportInteracting", false);
            finishPan(true);
        };

        window.addEventListener("pointermove", handlePointerMove);
        window.addEventListener("pointerup", handlePointerUp);
        window.addEventListener("pointercancel", handlePointerUp);
        return () => {
            window.removeEventListener("pointermove", handlePointerMove);
            window.removeEventListener("pointerup", handlePointerUp);
            window.removeEventListener("pointercancel", handlePointerUp);
            document.body.style.cursor = "";
        };
    }, [containerRef]);

    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;

        const preventWheelScroll = (event: WheelEvent) => {
            const target = event.target instanceof Element ? event.target : null;
            if (target?.closest("[data-canvas-no-zoom],.ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown")) return;
            event.preventDefault();
        };
        const handleDocumentWheel = (event: WheelEvent) => handleWheelRef.current(event);
        container.addEventListener("wheel", preventWheelScroll, { passive: false });
        document.addEventListener("wheel", handleDocumentWheel, { capture: true, passive: false });
        return () => {
            container.removeEventListener("wheel", preventWheelScroll);
            document.removeEventListener("wheel", handleDocumentWheel, true);
        };
    }, [containerRef]);

    const temporaryTool = isSpacePressed;
    const activeTool = temporaryTool ? (tool === "select" ? "pan" : "select") : tool;
    const cursor = isPanning ? "grabbing" : activeTool === "pan" ? "grab" : undefined;
    const gridSize = 32 * viewport.k;
    const gridX = viewport.x % gridSize;
    const gridY = viewport.y % gridSize;
    const dotSize = viewport.k < 0.12 ? 0.8 : 1.15;
    const backgroundImage =
        backgroundMode === "dots"
            ? `radial-gradient(circle, ${theme.canvas.dot} ${dotSize}px, transparent ${dotSize + 0.2}px)`
            : backgroundMode === "blank"
              ? undefined
              : `linear-gradient(${theme.canvas.line} 1px, transparent 1px), linear-gradient(90deg, ${theme.canvas.line} 1px, transparent 1px)`;

    return (
        <div
            ref={containerRef}
            data-canvas-viewport
            className={`relative h-full w-full select-none overflow-hidden touch-none ${activeTool === "pan" || isPanning ? "[&_*]:!cursor-[inherit]" : ""}`}
            style={{ background: theme.canvas.background, cursor, "--canvas-committed-scale": viewport.k, "--canvas-live-scale": viewport.k, "--canvas-live-inverse-scale": 1 / Math.max(viewport.k, 0.05) } as React.CSSProperties}
            onPointerDown={activeTool === "pan" ? undefined : handlePointerDown}
            onPointerDownCapture={(event) => {
                handlePointerDownCapture(event);
                if (event.button !== 1 && activeTool === "pan") handlePointerDown(event);
            }}
            onDoubleClick={handleDoubleClick}
            onWheel={handleWheel}
            onContextMenu={onContextMenu}
            onAuxClick={(event) => {
                if (event.button === 1) event.preventDefault();
            }}
            onDragOver={(event) => event.preventDefault()}
            onDrop={onDrop}
        >
            {backgroundMode !== "blank" ? (
                <div
                    ref={gridRef}
                    data-canvas-grid-layer
                    data-canvas-grid-base="32"
                    className="pointer-events-none absolute inset-0 opacity-40"
                    style={{
                        backgroundImage,
                        backgroundSize: `${gridSize}px ${gridSize}px`,
                        backgroundPosition: `${gridX}px ${gridY}px`,
                    }}
                />
            ) : null}
            {typeof alignmentGuides.vertical === "number" ? (
                <div
                    ref={verticalGuideRef}
                    className="pointer-events-none absolute inset-y-0 z-[90] w-px opacity-[.48]"
                    style={{
                        left: viewport.x + alignmentGuides.vertical * viewport.k,
                        backgroundImage: `repeating-linear-gradient(to bottom, ${theme.canvas.selectionStroke} 0 5px, transparent 5px 10px)`,
                    }}
                />
            ) : (
                <div ref={verticalGuideRef} className="pointer-events-none absolute inset-y-0 z-[90] hidden w-px opacity-[.48]" />
            )}
            {typeof alignmentGuides.horizontal === "number" ? (
                <div
                    ref={horizontalGuideRef}
                    className="pointer-events-none absolute inset-x-0 z-[90] h-px opacity-[.48]"
                    style={{
                        top: viewport.y + alignmentGuides.horizontal * viewport.k,
                        backgroundImage: `repeating-linear-gradient(to right, ${theme.canvas.selectionStroke} 0 5px, transparent 5px 10px)`,
                    }}
                />
            ) : (
                <div ref={horizontalGuideRef} className="pointer-events-none absolute inset-x-0 z-[90] hidden h-px opacity-[.48]" />
            )}
            <div
                ref={worldRef}
                data-canvas-world-layer
                className="absolute origin-top-left"
                style={{ transform: `translate3d(${viewport.x}px, ${viewport.y}px, 0)` }}
            >
                <div className="absolute origin-top-left" style={{ transform: "scale(var(--canvas-committed-scale))", "--canvas-inverse-scale": 1 / Math.max(viewport.k, 0.05) } as React.CSSProperties}>
                    {children}
                </div>
            </div>
        </div>
    );
}