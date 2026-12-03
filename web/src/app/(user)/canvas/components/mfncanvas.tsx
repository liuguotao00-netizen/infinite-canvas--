"use client";

import React, { useEffect, useRef, useState } from "react";

import { canvasThemes, type CanvasBackgroundMode } from "@/lib/canvas-theme";
import { useThemeStore } from "@/stores/use-theme-store";
import type { ViewportTransform } from "../types";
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
    theme,
}: {
    viewport: ViewportTransform;
    worldRef: React.RefObject<HTMLDivElement | null>;
    gridRef: React.RefObject<HTMLDivElement | null>;
    verticalGuideRef: React.RefObject<HTMLDivElement | null>;
    horizontalGuideRef: React.RefObject<HTMLDivElement | null>;
    guides: CanvasAlignmentGuides;
    backgroundMode: CanvasBackgroundMode;
}) {
    if (worldRef.current) {
        worldRef.current.style.transform = `translate3d(${viewport.x}px, ${viewport.y}px, 0) scale(${viewport.k})`;
        worldRef.current.style.setProperty("--canvas-inverse-scale", String(1 / viewport.k));
    }
    if (gridRef.current && backgroundMode !== "blank") {
        const gridSize = 48 * viewport.k;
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

export function InfiniteCanvas({ containerRef, viewport, tool, backgroundMode = "lines", alignmentGuides = {}, onViewportChange, onCanvasMouseDown, onCanvasDeselect, onCanvasDoubleClick, onContextMenu, onDrop, children }: InfiniteCanvasProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const worldRef = useRef<HTMLDivElement | null>(null);
    const gridRef = useRef<HTMLDivElement | null>(null);
    const verticalGuideRef = useRef<HTMLDivElement | null>(null);
    const horizontalGuideRef = useRef<HTMLDivElement | null>(null);
    const liveViewportRef = useRef(viewport);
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

    useEffect(() => {
        liveViewportRef.current = viewport;
        if (panState.current.isPanning) return;
        applyViewportToDom({
            viewport,
            worldRef,
            gridRef,
            verticalGuideRef,
            horizontalGuideRef,
            guides: alignmentGuides,
            backgroundMode,
        });
    }, [alignmentGuides, backgroundMode, viewport]);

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

    const handleWheel = (event: React.WheelEvent<HTMLDivElement> | WheelEvent) => {
        const target = event.target instanceof Element ? event.target : null;
        if (event instanceof WheelEvent) {
            if (!event.ctrlKey || !containerRef.current?.contains(target)) return;
            event.preventDefault();
            event.stopPropagation();
        } else if (target?.closest("[data-canvas-no-zoom],.ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown")) return;

        const currentViewport = liveViewportRef.current;
        const delta = -event.deltaY;
        const factor = Math.pow(1.1, delta / 100);
        const newScale = Math.min(Math.max(currentViewport.k * factor, 0.05), 5);
        const rect = containerRef.current?.getBoundingClientRect();
        if (!rect) return;

        const mouseX = event.clientX - rect.left;
        const mouseY = event.clientY - rect.top;
        const worldX = (mouseX - currentViewport.x) / currentViewport.k;
        const worldY = (mouseY - currentViewport.y) / currentViewport.k;
        const nextViewport = {
            x: mouseX - worldX * newScale,
            y: mouseY - worldY * newScale,
            k: newScale,
        };
        liveViewportRef.current = nextViewport;
        onViewportChange(nextViewport);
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
        if (commit) onViewportChange(liveViewportRef.current);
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
            liveViewportRef.current = nextViewport;
            applyViewportToDom({
                viewport: nextViewport,
                worldRef,
                gridRef,
                verticalGuideRef,
                horizontalGuideRef,
                guides: alignmentGuides,
                backgroundMode,
            });
        };

        const handlePointerUp = (event: PointerEvent) => {
            const state = panState.current;
            if (!state.isPanning || event.pointerId !== state.pointerId) return;
            if (!state.hasMoved && state.startedOnBackground && state.button === 0) onCanvasDeselect?.();
            if (worldRef.current) worldRef.current.style.willChange = "";
            if (gridRef.current) gridRef.current.style.willChange = "";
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
    }, [alignmentGuides, backgroundMode, containerRef, onCanvasDeselect, onViewportChange]);

    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;

        const preventWheelScroll = (event: WheelEvent) => {
            const target = event.target instanceof Element ? event.target : null;
            if (target?.closest("[data-canvas-no-zoom],.ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown")) return;
            event.preventDefault();
        };
        container.addEventListener("wheel", preventWheelScroll, { passive: false });
        document.addEventListener("wheel", handleWheel, { capture: true, passive: false });
        return () => {
            container.removeEventListener("wheel", preventWheelScroll);
            document.removeEventListener("wheel", handleWheel, true);
        };
    }, [containerRef, handleWheel]);

    const temporaryTool = isSpacePressed;
    const activeTool = temporaryTool ? (tool === "select" ? "pan" : "select") : tool;
    const cursor = isPanning ? "grabbing" : activeTool === "pan" ? "grab" : undefined;
    const gridSize = 48 * viewport.k;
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
            className={`relative h-full w-full select-none overflow-hidden touch-none ${activeTool === "pan" || isPanning ? "[&_*]:!cursor-[inherit]" : ""}`}
            style={{ background: theme.canvas.background, cursor }}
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
                className="absolute origin-top-left"
                style={{ transform: `translate3d(${viewport.x}px, ${viewport.y}px, 0) scale(${viewport.k})`, "--canvas-inverse-scale": 1 / viewport.k } as React.CSSProperties}
            >
                {children}
            </div>
        </div>
    );
}