import { useCallback, useEffect } from "react";

import { CANVAS_MAX_SCALE, CANVAS_MIN_SCALE } from "@/features/canvas/lib/canvas-view-controls";
import { getCanvasNodesBounds, viewportAtScale, viewportForBounds } from "@/features/canvas/viewport/geometry";
import { useCanvasOverlayLayout } from "../../components/use-canvas-overlay-layout";
import type { CanvasFloatingNavTab } from "../../components/canvas-floating-nav";
import { isHiddenBatchChild } from "../../utils/canvas-node-helpers";
import type { CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { ViewportController } from "@/features/canvas/viewport/controller";

type CanvasViewportDeps = Pick<CanvasPageState,
    | "containerRef"
    | "currentProject"
    | "didInitialCenterRef"
    | "nodesRef"
    | "size"
    | "setSize"
    | "setContextMenu"
    | "sidePanel"
    | "setSidePanel"
    | "sidePanelTab"
    | "setSidePanelTab"
    | "viewportRef"
    | "selectedNodeIdsRef"
>;

/** 画布尺寸观察、坐标换算、视口复位/适配与缩放/侧栏切换动作。 */
export function useCanvasViewport(page: CanvasViewportDeps, controller: ViewportController) {
    const {
        containerRef,
        didInitialCenterRef,
        nodesRef,
        size,
        setSize,
        setContextMenu,
        sidePanel,
        setSidePanel,
        sidePanelTab,
        setSidePanelTab,
        viewportRef,
        selectedNodeIdsRef,
    } = page;
    const overlayBounds = useCanvasOverlayLayout(containerRef);
    const transitionViewportTo = controller.transition;

    const focusNodesInArea = useCallback(
        (targetNodes: CanvasNodeData[], maxScale = 1) => {
            const bounds = getCanvasNodesBounds(targetNodes);
            if (!bounds) return false;
            const areaWidth = Math.max(160, overlayBounds.right - overlayBounds.left);
            const areaHeight = Math.max(160, overlayBounds.bottom - overlayBounds.top);
            const next = viewportForBounds(bounds, { width: areaWidth, height: areaHeight }, { padding: 88, maxScale });
            transitionViewportTo({ ...next, x: next.x + overlayBounds.left, y: next.y + overlayBounds.top });
            setContextMenu(null);
            return true;
        },
        [overlayBounds, setContextMenu, transitionViewportTo],
    );

    useEffect(() => {
        const el = containerRef.current;
        if (!el) return;

        const updateSize = () => {
            const rect = el.getBoundingClientRect();
            setSize({ width: rect.width, height: rect.height });
            if (!didInitialCenterRef.current) {
                didInitialCenterRef.current = true;
                // 会话挂载时已经恢复项目镜头；只有没有保存坐标的空画布才需要初次居中。
                if (!page.currentProject?.viewport?.k && !nodesRef.current.length) controller.set({ x: rect.width / 2, y: rect.height / 2, k: 1 });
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

        const next = { x: size.width / 2, y: size.height / 2, k: 1 };
        controller.set(next);
        setContextMenu(null);
    }, [controller, containerRef, setContextMenu, size.height, size.width, viewportRef]);

    const fitCanvasContent = useCallback(() => {
        const currentNodes = nodesRef.current.filter((node) => !isHiddenBatchChild(node, nodesRef.current));
        if (!currentNodes.length) {
            resetViewport();
            return;
        }
        focusNodesInArea(currentNodes, 1);
    }, [focusNodesInArea, nodesRef, resetViewport]);

    const fitCanvasSelection = useCallback(() => {
        const allNodes = nodesRef.current;
        const selected = allNodes.filter((node) => selectedNodeIdsRef.current.has(node.id) && !isHiddenBatchChild(node, allNodes));
        if (!selected.length) return false;
        return focusNodesInArea(selected, 1.25);
    }, [focusNodesInArea, nodesRef, selectedNodeIdsRef]);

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
            const next = viewportAtScale(prev, size, Math.min(Math.max(scale, CANVAS_MIN_SCALE), CANVAS_MAX_SCALE));
            controller.set(next);
            setContextMenu(null);
        },
        [controller, containerRef, setContextMenu, size.height, size.width, viewportRef],
    );
    const zoomCanvasIn = useCallback(() => setZoomScale(viewportRef.current.k + 0.1), [setZoomScale]);
    const zoomCanvasOut = useCallback(() => setZoomScale(viewportRef.current.k - 0.1), [setZoomScale]);
    const zoomToActualSize = useCallback(() => {
        transitionViewportTo(viewportAtScale(viewportRef.current, size, 1));
        setContextMenu(null);
    }, [setContextMenu, size.height, size.width, transitionViewportTo, viewportRef]);

    return {
        screenToCanvas,
        getCanvasCenter,
        resetViewport,
        fitCanvasContent,
        fitCanvasSelection,
        toggleSidePanelTab,
        setZoomScale,
        zoomCanvasIn,
        zoomCanvasOut,
        zoomToActualSize,
    };
}

export type CanvasViewportModel = ReturnType<typeof useCanvasViewport>;
