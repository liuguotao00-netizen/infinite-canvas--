"use client";

import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";

import { RESULT_VIEW_MODE_KEY, WORKBENCH_LAYOUT_KEY, WORKFLOW_BUTTON_POSITION_KEY } from "@/services/generation-history/image-history";
import type { ResultViewMode, WorkbenchLayout } from "@/services/generation-history/image-workbench-types";
import { clampWorkflowButtonPosition, defaultWorkflowButtonPosition } from "./workbench-layout";

/** 生图工作台本地偏好：布局、结果视图模式与悬浮工作流按钮位置。 */
export function useImageWorkbenchLayout() {
    const [resultViewMode, setResultViewModeState] = useState<ResultViewMode>("all");
    const [workbenchLayout, setWorkbenchLayoutState] = useState<WorkbenchLayout>("side");
    const [workflowButtonPosition, setWorkflowButtonPosition] = useState({ x: 0, y: 0 });
    const savedWorkflowButtonPositionRef = useRef<{ x: number; y: number } | null>(null);
    const workflowButtonRef = useRef<HTMLButtonElement>(null);
    const workflowButtonDragRef = useRef<{ pointerId: number; startX: number; startY: number; originX: number; originY: number; moved: boolean } | null>(null);

    useEffect(() => {
        try {
            const storedLayout = window.localStorage?.getItem(WORKBENCH_LAYOUT_KEY);
            if (storedLayout === "side" || storedLayout === "bottom") setWorkbenchLayoutState(storedLayout);
            const storedViewMode = window.localStorage?.getItem(RESULT_VIEW_MODE_KEY);
            if (storedViewMode === "all" || storedViewMode === "category") setResultViewModeState(storedViewMode);
            const storedButtonPosition = JSON.parse(window.localStorage?.getItem(WORKFLOW_BUTTON_POSITION_KEY) || "null") as { x?: number; y?: number } | null;
            if (typeof storedButtonPosition?.x === "number" && typeof storedButtonPosition?.y === "number") {
                savedWorkflowButtonPositionRef.current = { x: storedButtonPosition.x, y: storedButtonPosition.y };
            }
        } catch {
            // Local storage can be unavailable in restricted browser contexts.
        }

        const handleResize = () => {
            setWorkflowButtonPosition(clampWorkflowButtonPosition(savedWorkflowButtonPositionRef.current ?? defaultWorkflowButtonPosition()));
        };
        handleResize();
        window.addEventListener("resize", handleResize);
        return () => window.removeEventListener("resize", handleResize);
    }, []);

    const setWorkbenchLayout = (layout: WorkbenchLayout) => {
        setWorkbenchLayoutState(layout);
        try {
            window.localStorage?.setItem(WORKBENCH_LAYOUT_KEY, layout);
        } catch {
            // Keep the in-memory layout even when persistence is unavailable.
        }
    };

    const setResultViewMode = (mode: ResultViewMode) => {
        setResultViewModeState(mode);
        try {
            window.localStorage?.setItem(RESULT_VIEW_MODE_KEY, mode);
        } catch {
            // Keep current view in memory if persistence is blocked.
        }
    };

    const persistWorkflowButtonPosition = (position: { x: number; y: number }) => {
        const nextPosition = clampWorkflowButtonPosition(position);
        savedWorkflowButtonPositionRef.current = nextPosition;
        setWorkflowButtonPosition(nextPosition);
        try {
            window.localStorage?.setItem(WORKFLOW_BUTTON_POSITION_KEY, JSON.stringify(nextPosition));
        } catch {
            // Keep the drag position in memory when localStorage is unavailable.
        }
    };

    const handleWorkflowButtonPointerDown = (event: ReactPointerEvent<HTMLButtonElement>) => {
        event.currentTarget.setPointerCapture(event.pointerId);
        const origin = workflowButtonPosition.x || workflowButtonPosition.y ? workflowButtonPosition : defaultWorkflowButtonPosition();
        workflowButtonDragRef.current = { pointerId: event.pointerId, startX: event.clientX, startY: event.clientY, originX: origin.x, originY: origin.y, moved: false };
    };

    const handleWorkflowButtonPointerMove = (event: ReactPointerEvent<HTMLButtonElement>) => {
        const drag = workflowButtonDragRef.current;
        if (!drag || drag.pointerId !== event.pointerId) return;
        const dx = event.clientX - drag.startX;
        const dy = event.clientY - drag.startY;
        if (!drag.moved && Math.abs(dx) <= 4 && Math.abs(dy) <= 4) return;
        drag.moved = true;

        // 直接更新 DOM 样式，免去顶层 React State 的庞大整页重绘 Layout 卡顿。
        const nextPos = clampWorkflowButtonPosition({ x: drag.originX + dx, y: drag.originY + dy });
        if (workflowButtonRef.current) {
            workflowButtonRef.current.style.left = `${nextPos.x}px`;
            workflowButtonRef.current.style.top = `${nextPos.y}px`;
        }
    };

    const handleWorkflowButtonPointerUp = (event: ReactPointerEvent<HTMLButtonElement>) => {
        const drag = workflowButtonDragRef.current;
        if (!drag || drag.pointerId !== event.pointerId) return;
        event.currentTarget.releasePointerCapture(event.pointerId);
        if (!drag.moved) return;
        const dx = event.clientX - drag.startX;
        const dy = event.clientY - drag.startY;
        persistWorkflowButtonPosition({ x: drag.originX + dx, y: drag.originY + dy });
    };

    const wasWorkflowButtonDragged = () => workflowButtonDragRef.current?.moved === true;
    const clearWorkflowButtonDrag = () => {
        workflowButtonDragRef.current = null;
    };

    return {
        resultViewMode,
        setResultViewMode,
        workbenchLayout,
        setWorkbenchLayout,
        workflowButtonRef,
        workflowButtonPosition,
        handleWorkflowButtonPointerDown,
        handleWorkflowButtonPointerMove,
        handleWorkflowButtonPointerUp,
        wasWorkflowButtonDragged,
        clearWorkflowButtonDrag,
    };
}
