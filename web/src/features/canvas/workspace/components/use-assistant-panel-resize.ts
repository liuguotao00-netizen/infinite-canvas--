import { useCallback, useEffect, useRef, type PointerEvent as ReactPointerEvent } from "react";

import type { AssistantPanelStore } from "../agent/hooks/assistant-panel-store";

const PANEL_MOTION_MS = 500;

type UseAssistantPanelResizeOptions = {
    panelStore: AssistantPanelStore;
    onWidthChange: (width: number) => void;
    onCollapseStart: () => void;
    onCollapse: () => void;
};

/**
 * 助手面板拖拽改宽与平滑收起 Hook：
 * 卸载时自动清理未完成的收起定时器与全局拖拽监听/光标样式，防止内存与 DOM 样式泄漏。
 */
export function useAssistantPanelResize({
    panelStore,
    onWidthChange,
    onCollapseStart,
    onCollapse,
}: UseAssistantPanelResizeOptions) {
    const collapseTimerRef = useRef<number | null>(null);
    const activeDragCleanupRef = useRef<(() => void) | null>(null);

    useEffect(() => () => {
        if (collapseTimerRef.current !== null) {
            window.clearTimeout(collapseTimerRef.current);
            collapseTimerRef.current = null;
        }
        activeDragCleanupRef.current?.();
        activeDragCleanupRef.current = null;
    }, []);

    const startResize = useCallback((event: ReactPointerEvent<HTMLButtonElement>) => {
        event.preventDefault();
        event.stopPropagation();
        activeDragCleanupRef.current?.();
        const target = event.currentTarget;
        const pointerId = event.pointerId;
        target.setPointerCapture(pointerId);

        const move = (moveEvent: PointerEvent) => {
            if (moveEvent.pointerId !== pointerId) return;
            onWidthChange(Math.min(760, Math.max(320, window.innerWidth - moveEvent.clientX)));
        };

        const cleanup = () => {
            panelStore.getState().setResizing(false);
            document.body.style.cursor = "";
            document.body.style.userSelect = "";
            target.removeEventListener("pointermove", move);
            target.removeEventListener("pointerup", stop);
            target.removeEventListener("pointercancel", stop);
            try {
                target.releasePointerCapture(pointerId);
            } catch {
                /* already released */
            }
            if (activeDragCleanupRef.current === cleanup) {
                activeDragCleanupRef.current = null;
            }
        };

        const stop = (upEvent: PointerEvent) => {
            if (upEvent.pointerId !== pointerId) return;
            cleanup();
        };

        activeDragCleanupRef.current = cleanup;
        panelStore.getState().setResizing(true);
        document.body.style.cursor = "col-resize";
        document.body.style.userSelect = "none";
        target.addEventListener("pointermove", move);
        target.addEventListener("pointerup", stop);
        target.addEventListener("pointercancel", stop);
    }, [onWidthChange, panelStore]);

    const collapse = useCallback(() => {
        panelStore.getState().setClosing(true);
        onCollapseStart();
        if (collapseTimerRef.current !== null) {
            window.clearTimeout(collapseTimerRef.current);
        }
        collapseTimerRef.current = window.setTimeout(() => {
            collapseTimerRef.current = null;
            onCollapse();
        }, PANEL_MOTION_MS);
    }, [onCollapse, onCollapseStart, panelStore]);

    return { startResize, collapse };
}
