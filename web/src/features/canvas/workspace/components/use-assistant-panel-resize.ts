import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";

import {
    AGENT_DOCK_MIN_VIEWPORT,
    clampAgentFloatingBounds,
    defaultAgentFloatingBounds,
    readAgentPanelDockPreference,
    resolveEffectiveAgentDockMode,
    writeAgentPanelDockPreference,
    type AgentFloatingBounds,
    type AgentPanelDockMode,
} from "../agent/core/agent-panel-dock";
import type { AssistantPanelStore } from "../agent/hooks/assistant-panel-store";

const PANEL_MOTION_MS = 500;

type UseAssistantPanelResizeOptions = {
    panelStore: AssistantPanelStore;
    width: number;
    onWidthChange: (width: number) => void;
    onCollapseStart: () => void;
    onCollapse: () => void;
};

/**
 * 助手面板尺寸与双形态布局 Hook（右侧停靠 + 自由浮动）：
 * - 停靠态：拖左边缘改宽与平滑收起；
 * - 浮动态：拖顶栏移动位置、拖右下角调尺寸、窗口缩放自动 clamp 回视口内；
 * - 卸载时自动清理收起定时器与全局指针监听，杜绝内存与光标样式泄漏。
 */
export function useAssistantPanelResize({
    panelStore,
    width,
    onWidthChange,
    onCollapseStart,
    onCollapse,
}: UseAssistantPanelResizeOptions) {
    const collapseTimerRef = useRef<number | null>(null);
    const activeDragCleanupRef = useRef<(() => void) | null>(null);

    const [dockPreference, setDockPreference] = useState<AgentPanelDockMode>(() => readAgentPanelDockPreference());
    const [viewportSize, setViewportSize] = useState(() => ({
        width: typeof window === "undefined" ? 1440 : window.innerWidth,
        height: typeof window === "undefined" ? 900 : window.innerHeight,
    }));
    const [floatingBounds, setFloatingBounds] = useState<AgentFloatingBounds>(() =>
        defaultAgentFloatingBounds(
            typeof window === "undefined" ? 1440 : window.innerWidth,
            typeof window === "undefined" ? 900 : window.innerHeight,
            width,
        ),
    );

    useEffect(() => {
        if (typeof window === "undefined") return;
        const onResize = () => {
            const nextWidth = window.innerWidth;
            const nextHeight = window.innerHeight;
            setViewportSize({ width: nextWidth, height: nextHeight });
            setFloatingBounds((prev) => clampAgentFloatingBounds(prev, nextWidth, nextHeight));
        };
        window.addEventListener("resize", onResize);
        return () => {
            window.removeEventListener("resize", onResize);
            if (collapseTimerRef.current !== null) {
                window.clearTimeout(collapseTimerRef.current);
                collapseTimerRef.current = null;
            }
            activeDragCleanupRef.current?.();
            activeDragCleanupRef.current = null;
        };
    }, []);

    const canDock = viewportSize.width >= AGENT_DOCK_MIN_VIEWPORT;
    const isFloating = resolveEffectiveAgentDockMode(dockPreference, viewportSize.width) === "floating";

    const toggleDockMode = useCallback(() => {
        setDockPreference((current) => {
            const next: AgentPanelDockMode = current === "floating" ? "docked" : "floating";
            writeAgentPanelDockPreference(next);
            if (next === "floating") {
                setFloatingBounds(defaultAgentFloatingBounds(window.innerWidth, window.innerHeight, width));
            }
            return next;
        });
    }, [width]);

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

    const startFloatingMove = useCallback(
        (event: ReactPointerEvent<HTMLDivElement>) => {
            if (!isFloating || event.button !== 0) return;
            const target = event.target as HTMLElement | null;
            if (target?.closest("button,input,textarea,a,[role='button']")) return;
            event.preventDefault();
            activeDragCleanupRef.current?.();
            const originX = event.clientX;
            const originY = event.clientY;
            const initial = floatingBounds;

            const onMove = (moveEvent: PointerEvent) => {
                setFloatingBounds(
                    clampAgentFloatingBounds(
                        {
                            ...initial,
                            x: initial.x + (moveEvent.clientX - originX),
                            y: initial.y + (moveEvent.clientY - originY),
                        },
                        window.innerWidth,
                        window.innerHeight,
                    ),
                );
            };

            const cleanup = () => {
                document.body.style.userSelect = "";
                window.removeEventListener("pointermove", onMove);
                window.removeEventListener("pointerup", cleanup);
                window.removeEventListener("pointercancel", cleanup);
                if (activeDragCleanupRef.current === cleanup) activeDragCleanupRef.current = null;
            };

            activeDragCleanupRef.current = cleanup;
            document.body.style.userSelect = "none";
            window.addEventListener("pointermove", onMove);
            window.addEventListener("pointerup", cleanup);
            window.addEventListener("pointercancel", cleanup);
        },
        [floatingBounds, isFloating],
    );

    const startFloatingResize = useCallback(
        (event: ReactPointerEvent<HTMLButtonElement>) => {
            if (!isFloating || event.button !== 0) return;
            event.preventDefault();
            event.stopPropagation();
            activeDragCleanupRef.current?.();
            const originX = event.clientX;
            const originY = event.clientY;
            const initial = floatingBounds;

            const onMove = (moveEvent: PointerEvent) => {
                setFloatingBounds(
                    clampAgentFloatingBounds(
                        {
                            ...initial,
                            width: initial.width + (moveEvent.clientX - originX),
                            height: initial.height + (moveEvent.clientY - originY),
                        },
                        window.innerWidth,
                        window.innerHeight,
                    ),
                );
            };

            const cleanup = () => {
                document.body.style.cursor = "";
                document.body.style.userSelect = "";
                window.removeEventListener("pointermove", onMove);
                window.removeEventListener("pointerup", cleanup);
                window.removeEventListener("pointercancel", cleanup);
                if (activeDragCleanupRef.current === cleanup) activeDragCleanupRef.current = null;
            };

            activeDragCleanupRef.current = cleanup;
            document.body.style.cursor = "nwse-resize";
            document.body.style.userSelect = "none";
            window.addEventListener("pointermove", onMove);
            window.addEventListener("pointerup", cleanup);
            window.addEventListener("pointercancel", cleanup);
        },
        [floatingBounds, isFloating],
    );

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

    return {
        startResize,
        collapse,
        canDock,
        isFloating,
        floatingBounds,
        toggleDockMode,
        startFloatingMove,
        startFloatingResize,
    };
}
