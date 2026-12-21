"use client";

import { useCallback, useEffect } from "react";

import { applyCanvasLiveViewport } from "@/features/canvas/lib/canvas-live-viewport";
import { CANVAS_MAX_SCALE, CANVAS_MIN_SCALE } from "@/features/canvas/lib/canvas-view-controls";
import type { CanvasFloatingNavTab } from "../../components/canvas-floating-nav";
import { isHiddenBatchChild } from "../../utils/canvas-node-helpers";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasViewportDeps = Pick<CanvasPageState,
    | "containerRef"
    | "didInitialCenterRef"
    | "nodesRef"
    | "setViewport"
    | "size"
    | "setSize"
    | "setContextMenu"
    | "sidePanel"
    | "setSidePanel"
    | "sidePanelTab"
    | "setSidePanelTab"
    | "viewportRef"
>;

/** 画布尺寸观察、坐标换算、视口复位/适配与缩放/侧栏切换动作。 */
export function useCanvasViewport(page: CanvasViewportDeps) {
    const {
        containerRef,
        didInitialCenterRef,
        nodesRef,
        setViewport,
        size,
        setSize,
        setContextMenu,
        sidePanel,
        setSidePanel,
        sidePanelTab,
        setSidePanelTab,
        viewportRef,
    } = page;

    useEffect(() => {
        const el = containerRef.current;
        if (!el) return;

        const updateSize = () => {
            const rect = el.getBoundingClientRect();
            setSize({ width: rect.width, height: rect.height });
            if (!didInitialCenterRef.current) {
                didInitialCenterRef.current = true;
                setViewport({ x: rect.width / 2, y: rect.height / 2, k: 1 });
            }
        };

        updateSize();
        const resizeObserver = new ResizeObserver(updateSize);
        resizeObserver.observe(el);
        return () => resizeObserver.disconnect();
    }, []);

    const screenToCanvas = useCallback((clientX: number, clientY: number) => {
        const rect = containerRef.current?.getBoundingClientRect();
        const currentViewport = viewportRef.current;
        const localX = clientX - (rect?.left || 0);
        const localY = clientY - (rect?.top || 0);

        return {
            x: (localX - currentViewport.x) / currentViewport.k,
            y: (localY - currentViewport.y) / currentViewport.k,
        };
    }, []);

    const getCanvasCenter = useCallback(() => {
        const rect = containerRef.current?.getBoundingClientRect();
        return screenToCanvas((rect?.left || 0) + (rect?.width || size.width) / 2 + Math.random() * 360 - 180, (rect?.top || 0) + (rect?.height || size.height) / 2 + Math.random() * 240 - 120);
    }, [screenToCanvas, size.height, size.width]);

    const resetViewport = useCallback(() => {
        setViewport({ x: size.width / 2, y: size.height / 2, k: 1 });
        setContextMenu(null);
    }, [size.height, size.width]);

    const fitCanvasContent = useCallback(() => {
        const currentNodes = nodesRef.current.filter((node) => !isHiddenBatchChild(node, nodesRef.current));
        if (!currentNodes.length) {
            resetViewport();
            return;
        }
        let minX = Infinity;
        let minY = Infinity;
        let maxX = -Infinity;
        let maxY = -Infinity;
        for (const node of currentNodes) {
            minX = Math.min(minX, node.position.x);
            minY = Math.min(minY, node.position.y);
            maxX = Math.max(maxX, node.position.x + node.width);
            maxY = Math.max(maxY, node.position.y + node.height);
        }
        const padding = 80;
        const contentWidth = Math.max(maxX - minX + padding * 2, 1);
        const contentHeight = Math.max(maxY - minY + padding * 2, 1);
        const k = Math.min(Math.max(Math.min(size.width / contentWidth, size.height / contentHeight), 0.05), 2);
        const centerX = (minX + maxX) / 2;
        const centerY = (minY + maxY) / 2;
        setViewport({ x: size.width / 2 - centerX * k, y: size.height / 2 - centerY * k, k });
        setContextMenu(null);
    }, [resetViewport, size.height, size.width]);

    const toggleSidePanelTab = useCallback((tab: CanvasFloatingNavTab) => {
        if (sidePanel.open && sidePanelTab === tab) {
            setSidePanel((current) => ({ ...current, open: false }));
            return;
        }
        setSidePanelTab(tab);
        setSidePanel((current) => ({ ...current, open: true }));
    }, [sidePanel.open, sidePanelTab]);

    const setZoomScale = useCallback(
        (scale: number) => {
            const prev = viewportRef.current;
            const nextScale = Math.min(Math.max(scale, CANVAS_MIN_SCALE), CANVAS_MAX_SCALE);
            const next = {
                x: size.width / 2 - ((size.width / 2 - prev.x) / prev.k) * nextScale,
                y: size.height / 2 - ((size.height / 2 - prev.y) / prev.k) * nextScale,
                k: nextScale,
            };
            viewportRef.current = next;
            applyCanvasLiveViewport(containerRef.current, next);
            setViewport(next);
            setContextMenu(null);
        },
        [size.height, size.width],
    );
    const zoomCanvasIn = useCallback(() => setZoomScale(viewportRef.current.k + 0.1), [setZoomScale]);
    const zoomCanvasOut = useCallback(() => setZoomScale(viewportRef.current.k - 0.1), [setZoomScale]);
    const zoomToActualSize = useCallback(() => setZoomScale(1), [setZoomScale]);

    return {
        screenToCanvas,
        getCanvasCenter,
        resetViewport,
        fitCanvasContent,
        toggleSidePanelTab,
        setZoomScale,
        zoomCanvasIn,
        zoomCanvasOut,
        zoomToActualSize,
    };
}

export type CanvasViewportModel = ReturnType<typeof useCanvasViewport>;
