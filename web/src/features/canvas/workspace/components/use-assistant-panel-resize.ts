import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";

import type { AssistantPanelStore } from "../agent/hooks/assistant-panel-store";

const PANEL_MOTION_MS = 500;

type UseAssistantPanelResizeOptions = {
    panelStore: AssistantPanelStore;
    onWidthChange: (width: number) => void;
    onCollapseStart: () => void;
    onCollapse: () => void;
};

/**
 * 助手面板尺寸与全屏放大布局 Hook（右侧停靠 ↔ 全屏居中放大 + 画布预览窗）：
 * - 停靠态：拖左边缘改宽与平滑收起；
 * - 全屏态：进入全屏自动打开可拖拽画布预览窗，退出全屏自动还原右侧停靠；
 * - 卸载时自动清理收起定时器与全局指针监听，杜绝内存与光标样式泄漏。
 */
export function useAssistantPanelResize({
    panelStore,
    onWidthChange,
    onCollapseStart,
    onCollapse,
}: UseAssistantPanelResizeOptions) {
    const collapseTimerRef = useRef<number | null>(null);
    const activeDragCleanupRef = useRef<(() => void) | null>(null);

    const [isExpanded, setIsExpanded] = useState(false);
    const [previewOpen, setPreviewOpen] = useState(false);

    useEffect(() => {
        return () => {
            if (collapseTimerRef.current !== null) {
                window.clearTimeout(collapseTimerRef.current);
                collapseTimerRef.current = null;
            }
            activeDragCleanupRef.current?.();
            activeDragCleanupRef.current = null;
        };
    }, []);

    const toggleExpanded = useCallback(() => {
        setIsExpanded((current) => {
            const next = !current;
            setPreviewOpen(next);
            return next;
        });
    }, []);

    const exitExpanded = useCallback(() => {
        setIsExpanded(false);
        setPreviewOpen(false);
    }, []);

    const openPreview = useCallback(() => {
        setPreviewOpen(true);
    }, []);

    const closePreview = useCallback(() => {
        setPreviewOpen(false);
    }, []);

    const startResize = useCallback(
        (event: ReactPointerEvent<HTMLButtonElement>) => {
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
        },
        [onWidthChange, panelStore],
    );

    const collapse = useCallback(() => {
        if (collapseTimerRef.current !== null) return;
        panelStore.getState().setClosing(true);
        setIsExpanded(false);
        setPreviewOpen(false);
        onCollapseStart();
        collapseTimerRef.current = window.setTimeout(() => {
            collapseTimerRef.current = null;
            onCollapse();
        }, PANEL_MOTION_MS);
    }, [onCollapse, onCollapseStart, panelStore]);

    return {
        isExpanded,
        previewOpen,
        toggleExpanded,
        exitExpanded,
        openPreview,
        closePreview,
        startResize,
        collapse,
    };
}
