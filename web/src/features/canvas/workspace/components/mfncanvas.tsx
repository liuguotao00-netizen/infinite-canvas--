import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

import { applyCanvasLiveViewport } from "@/features/canvas/viewport/live";
import { CANVAS_CONNECTION_HIT_BLOCKER_SELECTOR } from "@/features/canvas/lib/canvas-connection-geometry";
import { resolveCanvasPointerIntent } from "@/features/canvas/lib/canvas-selection";
import { CANVAS_MAX_SCALE, CANVAS_MIN_SCALE } from "@/features/canvas/lib/canvas-view-controls";
import { isDiscreteCanvasWheel } from "@/features/canvas/lib/canvas-wheel";
import { canvasWheelBelongsToViewport, canvasWheelIntentTarget } from "@/features/canvas/viewport/browser";
import { createCanvasWheelIntent } from "@/features/canvas/lib/canvas-wheel-intent";
import { canvasThemes, type CanvasBackgroundMode } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { ViewportTransform } from "@/shared/types/canvas";

import { ViewportController } from "@/features/canvas/viewport/controller";
import { browserViewport, guardZoom } from "@/features/canvas/viewport/browser";
import { InteractionCoordinator } from "@/features/canvas/interaction/coordinator";
import { bindInteractions } from "@/features/canvas/interaction/browser";
import { createContext } from "react";

export const CanvasInteractionContext = createContext<InteractionCoordinator | null>(null);

type InfiniteCanvasProps = {
    controller?: ViewportController;
    containerRef: React.RefObject<HTMLDivElement | null>;
    viewport: ViewportTransform;
    tool: "select" | "pan";
    backgroundMode?: CanvasBackgroundMode;
    onViewportChange?: (viewport: ViewportTransform) => void;
    onCanvasMouseDown?: (event: React.PointerEvent<HTMLDivElement>) => void;
    onCanvasDeselect?: () => void;
    onCanvasDoubleClick?: (event: React.MouseEvent<HTMLDivElement>) => void;
    onContextMenu?: (event: React.MouseEvent) => void;
    onDrop?: (event: React.DragEvent<HTMLDivElement>) => void;
    onFileDragEnter?: (event: React.DragEvent<HTMLDivElement>) => void;
    onFileDragLeave?: (event: React.DragEvent<HTMLDivElement>) => void;
    onFileDragOver?: (event: React.DragEvent<HTMLDivElement>) => void;
    /** 纯数学几何连线命中查询（客户端坐标 -> 命中的最近 connectionId）。 */
    hitTestConnection?: (clientX: number, clientY: number) => string | null;
    /** 左键命中连线时的选中回调，阻断背景框选与取消选中。 */
    onConnectionSelect?: (connectionId: string) => void;
    /** pan 工具下是否允许点击/选择节点（分享只读页需要点击节点高亮关联）。 */
    allowNodeInteractionInPan?: boolean;
    children: React.ReactNode;
};

export function InfiniteCanvas({ controller: supplied, containerRef, viewport, tool, backgroundMode = "lines", onViewportChange, onCanvasMouseDown, onCanvasDeselect, onCanvasDoubleClick, onContextMenu, onDrop, onFileDragEnter, onFileDragLeave, onFileDragOver, hitTestConnection, onConnectionSelect, allowNodeInteractionInPan = false, children }: InfiniteCanvasProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const onViewportChangeRef = useRef(onViewportChange);
    const onCanvasDeselectRef = useRef(onCanvasDeselect);
    const handleWheelRef = useRef<(event: WheelEvent) => void>(() => undefined);
    const sharedView = useRef(viewport);
    onViewportChangeRef.current = onViewportChange;
    onCanvasDeselectRef.current = onCanvasDeselect;
    // 公开分享页没有编辑器，按页面创建同一实现的只读镜头。
    const [sharedController] = useState(() => supplied ?? new ViewportController(new InteractionCoordinator(), browserViewport(containerRef, sharedView, (next) => onViewportChangeRef.current?.(next))));
    const controller = supplied ?? sharedController;
    useEffect(() => supplied ? undefined : bindInteractions(controller.interaction), [supplied, controller]);
    const manual = useRef<ReturnType<ViewportController["manual"]>>(undefined);
    const syncTimerRef = useRef<number | null>(null);
    const suppressNextContextMenuRef = useRef(false);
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
    const touchPointsRef = useRef(new Map<number, { x: number; y: number }>());
    const pinchStateRef = useRef({ active: false, pointerIds: [-1, -1], initialDistance: 1, worldX: 0, worldY: 0, initialScale: viewport.k });
    const [isSpacePressed, setIsSpacePressed] = useState(false);
    const [isPanning, setIsPanning] = useState(false);
    const wheelIntentRef = useRef(createCanvasWheelIntent<Element>());

    const clearManual = useCallback(() => {
        if (syncTimerRef.current !== null) window.clearTimeout(syncTimerRef.current);
        syncTimerRef.current = null;
        manual.current = undefined;
        const container = containerRef.current;
        for (const id of [panState.current.pointerId, ...pinchStateRef.current.pointerIds]) {
            if (id >= 0 && container?.hasPointerCapture(id)) container.releasePointerCapture(id);
        }
        panState.current.isPanning = false;
        panState.current.pointerId = -1;
        pinchStateRef.current.active = false;
        pinchStateRef.current.pointerIds = [-1, -1];
        touchPointsRef.current.clear();
        setIsPanning(false);
        document.body.style.cursor = "";
    }, [containerRef]);
    useLayoutEffect(() => {
        if (controller.interaction.current) return;
        sharedView.current = viewport;
        applyCanvasLiveViewport(containerRef.current, viewport, false);
    }, [containerRef, controller, viewport]);
    const wheel = (next: ViewportTransform) => {
        if (manual.current?.lease.kind === "pan") return;
        const session = manual.current ?? controller.manual("wheel", null, clearManual);
        if (!session) return;
        manual.current = session;
        session.update(next);
        if (syncTimerRef.current !== null) clearTimeout(syncTimerRef.current);
        syncTimerRef.current = window.setTimeout(session.finish, 120);
    };

    useEffect(() => {
        const shouldIgnoreSpaceTarget = (eventTarget: EventTarget | null) => {
            if (
                eventTarget instanceof HTMLInputElement
                || eventTarget instanceof HTMLTextAreaElement
                || eventTarget instanceof HTMLSelectElement
                || eventTarget instanceof HTMLButtonElement
                || eventTarget instanceof HTMLAnchorElement
            ) {
                return true;
            }
            const element = eventTarget instanceof Element ? eventTarget : null;
            return Boolean(element?.closest("button, a[href], [role='button'], [contenteditable='true'], .ant-modal, [role='dialog'], [data-slot='tool-call'] button"));
        };
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.code !== "Space") return;
            if (shouldIgnoreSpaceTarget(event.target)) return;
            event.preventDefault();
            setIsSpacePressed(true);
        };

        const handleKeyUp = (event: KeyboardEvent) => {
            if (event.code === "Space") {
                if (!shouldIgnoreSpaceTarget(event.target)) event.preventDefault();
                setIsSpacePressed(false);
            }
        };

        const handleBlur = () => {
            wheelIntentRef.current.reset();
            setIsSpacePressed(false);
            touchPointsRef.current.clear();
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

    const handleWheel = (event: WheelEvent) => {
        if (guardZoom(event)) return;
        const target = event.target instanceof Element ? event.target : null;
        const container = containerRef.current;
        if (!container || !canvasWheelBelongsToViewport(target, container)) return;
        if (target?.closest(".ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown,[role='dialog'],[role='menu'],[role='listbox'],[data-canvas-resource-mention-menu]")) return;

        const native = event;
        const deltaMode = native.deltaMode ?? 0;
        const deltaX = wheelDeltaToPixels(event.deltaX, deltaMode);
        const deltaY = wheelDeltaToPixels(event.deltaY, deltaMode);
        const absX = Math.abs(deltaX);
        const absY = Math.abs(deltaY);
        const isPinchZoom = event.ctrlKey || event.metaKey;
        const intentTarget = canvasWheelIntentTarget(target);
        const forceCanvas = isPinchZoom || event.shiftKey || absX > absY;
        const wheelOwner = wheelIntentRef.current.resolve(intentTarget, { clientX: event.clientX, clientY: event.clientY }, performance.now(), forceCanvas);
        if (intentTarget && wheelOwner === "scroll") return;
        if (!intentTarget && target?.closest(WHEEL_IGNORE_SELECTOR) && !isPinchZoom) {
            if (event.shiftKey || absX > absY) event.preventDefault();
            return;
        }
        const looksLikeMouseWheel = isDiscreteCanvasWheel(event.deltaY, deltaMode);
        const looksLikeTrackpadPan = !isPinchZoom && (event.shiftKey || absX > 0 || (!looksLikeMouseWheel && absY > 0));

        event.preventDefault();
        if (event instanceof WheelEvent) event.stopPropagation();

        const currentViewport = manual.current?.view ?? controller.current;
        if (looksLikeTrackpadPan) {
            const panX = event.shiftKey && absX < 1 ? deltaY : deltaX;
            const panY = event.shiftKey && absX < 1 ? 0 : deltaY;
            wheel({
                x: currentViewport.x - panX,
                y: currentViewport.y - panY,
                k: currentViewport.k,
            });
            return;
        }

        const zoomDelta = isPinchZoom && !looksLikeMouseWheel ? 24 : 72;
        const factor = Math.pow(1.1, -deltaY / zoomDelta);
        const newScale = Math.min(Math.max(currentViewport.k * factor, CANVAS_MIN_SCALE), CANVAS_MAX_SCALE);
        const rect = container.getBoundingClientRect();
        const mouseX = event.clientX - rect.left;
        const mouseY = event.clientY - rect.top;
        const worldX = (mouseX - currentViewport.x) / currentViewport.k;
        const worldY = (mouseY - currentViewport.y) / currentViewport.k;
        wheel({
            x: mouseX - worldX * newScale,
            y: mouseY - worldY * newScale,
            k: newScale,
        });
    };
    handleWheelRef.current = (event) => {
        if (!(event instanceof WheelEvent)) return;
        handleWheel(event);
    };

    const beginPan = (event: React.PointerEvent<HTMLDivElement>, startedOnBackground: boolean) => {
        event.preventDefault();
        event.stopPropagation();
        const session = controller.manual("pan", event.pointerId, clearManual);
        if (!session) return;
        manual.current = session;
        try {
            event.currentTarget.setPointerCapture?.(event.pointerId);
        } catch {
            // 合成或已失效指针不支持捕获时忽略异常，避免租约泄露卡死交互。
        }
        const current = session.view;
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
        setIsPanning(true);
        document.body.style.cursor = "grabbing";
    };

    const handlePointerDownCapture = (event: React.PointerEvent<HTMLDivElement>) => {
        if (event.pointerType === "touch") {
            const target = event.target instanceof Element ? event.target : null;
            if (target?.closest("input,textarea,select,button,a[href],[contenteditable='true']")) return;
            touchPointsRef.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
            if (touchPointsRef.current.size >= 2) {
                const [[firstId, first], [secondId, second]] = [...touchPointsRef.current.entries()];
                event.preventDefault();
                event.stopPropagation();
                if (pinchStateRef.current.active) return;
                const owner = controller.interaction.current;
                if (owner?.pointerId === firstId && (owner.kind === "pan" || owner.kind === "selection" || owner.kind === "drag")) owner.cancel();
                const session = controller.manual("pan", firstId, clearManual);
                if (!session) return;
                manual.current = session;
                touchPointsRef.current.set(firstId, first);
                touchPointsRef.current.set(secondId, second);
                try {
                    event.currentTarget.setPointerCapture?.(firstId);
                    event.currentTarget.setPointerCapture?.(secondId);
                } catch {
                    // 忽略合成或已释放触控指针的 capture 异常，保持双指缩放正常收尾。
                }
                const rect = event.currentTarget.getBoundingClientRect();
                const current = controller.current;
                const centerX = (first.x + second.x) / 2 - rect.left;
                const centerY = (first.y + second.y) / 2 - rect.top;
                pinchStateRef.current = {
                    active: true,
                    pointerIds: [firstId, secondId],
                    initialDistance: Math.max(Math.hypot(second.x - first.x, second.y - first.y), 1),
                    worldX: (centerX - current.x) / current.k,
                    worldY: (centerY - current.y) / current.k,
                    initialScale: current.k,
                };
                panState.current = { ...panState.current, isPanning: false, pointerId: -1, button: -1 };
                setIsPanning(true);
            }
            return;
        }
        if (event.button === 0 && (isSpacePressed || tool === "pan") && !allowNodeInteractionInPan) {
            const target = event.target as Element;
            if (target.closest("[data-node-id]") && !target.closest("[data-canvas-no-zoom],textarea,input,button,[contenteditable='true']")) beginPan(event, false);
            return;
        }
        // 在 Group 空白背板上直接左键点击经过其内部的连线时，先于 Group 节点的 pointerDown 捕获并选中连线，
        // 同时绝不抢普通节点、分组标题栏、缩放手柄与重连手柄的交互。
        if (event.button === 0 && !(isSpacePressed || tool === "pan") && hitTestConnection && onConnectionSelect) {
            const target = event.target instanceof Element ? event.target : null;
            if (
                target?.closest('[data-node-id][data-node-type="group"]') &&
                !target.closest(`${CANVAS_CONNECTION_HIT_BLOCKER_SELECTOR},[data-resize-handle],[data-connection-reconnect-handle],[data-connection-create-menu]`)
            ) {
                const hitConnectionId = hitTestConnection(event.clientX, event.clientY);
                if (hitConnectionId) {
                    event.preventDefault();
                    event.stopPropagation();
                    onConnectionSelect(hitConnectionId);
                    return;
                }
            }
        }
        if (event.button !== 1) return;
        const target = event.target instanceof Element ? event.target : null;
        if (target?.closest("[data-canvas-no-zoom],.ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown")) return;
        const isBackgroundClick = !target?.closest("[data-node-id],[data-connection-id]");
        beginPan(event, isBackgroundClick);
    };

    const handlePointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
        suppressNextContextMenuRef.current = false;
        if (event.button === 1 || pinchStateRef.current.active) return;
        const target = event.target instanceof Element ? event.target : null;
        const activeTool = isSpacePressed ? "pan" : tool;
        const hitUiTarget = Boolean(
            target?.closest(`${CANVAS_CONNECTION_HIT_BLOCKER_SELECTOR},[data-resize-handle],[data-connection-reconnect-handle],[data-connection-create-menu]`),
        );
        const domConnectionId = hitUiTarget ? null : (target?.closest<HTMLElement>("[data-connection-id]")?.dataset.connectionId ?? null);
        const hitConnectionId = hitUiTarget ? null : (domConnectionId || hitTestConnection?.(event.clientX, event.clientY) || null);
        const isBackgroundClick = !target?.closest("[data-node-id],[data-connection-id],[data-connection-reconnect-handle]") && !hitConnectionId;
        if (event.pointerType === "touch" && !event.isPrimary) return;
        if (event.button === 0 && activeTool !== "pan" && hitConnectionId && onConnectionSelect) {
            // 左键直接命中连线时立即选中并阻断背景框选/取消选中（无需依赖静态 SVG 命中 DOM）。
            event.preventDefault();
            event.stopPropagation();
            onConnectionSelect(hitConnectionId);
            return;
        }
        const panFromNode = activeTool === "pan" && !allowNodeInteractionInPan;
        const intent = resolveCanvasPointerIntent({
            altKey: event.altKey,
            background: isBackgroundClick || panFromNode,
            boxSelectEnabled: activeTool === "select",
            button: event.button,
            ctrlKey: event.ctrlKey,
            metaKey: event.metaKey,
            pointerType: event.pointerType,
            shiftKey: event.shiftKey,
            spacePressed: isSpacePressed,
        });
        if (intent === "ignore") return;
        if (target?.closest("[data-canvas-no-zoom]") && intent !== "pan") return;
        if (target?.closest("[data-connection-create-menu]")) return;
        if (event.button === 0 && isBackgroundClick && document.activeElement instanceof HTMLElement && (document.activeElement.isContentEditable || document.activeElement instanceof HTMLMediaElement)) document.activeElement.blur();

        if (intent === "pan") {
            if (event.button === 2 && !isBackgroundClick) return;
            if (allowNodeInteractionInPan && !isBackgroundClick) return;
            if (event.pointerType === "touch" && !event.isPrimary) return;
            beginPan(event, isBackgroundClick);
            return;
        }

        if (event.button !== 0 || !isBackgroundClick) return;
        event.preventDefault();
        onCanvasMouseDown?.(event);
    };

    const handleDoubleClick = (event: React.MouseEvent<HTMLDivElement>) => {
        const target = event.target instanceof Element ? event.target : null;
        if (target?.closest("[data-canvas-no-zoom],[data-node-id],[data-connection-id],[data-connection-reconnect-handle],[data-connection-create-menu]")) return;
        if (hitTestConnection?.(event.clientX, event.clientY)) return;
        onCanvasDoubleClick?.(event);
    };

    useEffect(() => {
        const handlePointerMove = (event: PointerEvent) => {
            const container = containerRef.current;
            if (!container) return;
            if (event.pointerType === "touch" && touchPointsRef.current.has(event.pointerId)) {
                touchPointsRef.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
                const pinch = pinchStateRef.current;
                if (pinch.active) {
                    const first = touchPointsRef.current.get(pinch.pointerIds[0]);
                    const second = touchPointsRef.current.get(pinch.pointerIds[1]);
                    const rect = container.getBoundingClientRect();
                    if (!first || !second) return;
                    event.preventDefault();
                    const centerX = (first.x + second.x) / 2 - rect.left;
                    const centerY = (first.y + second.y) / 2 - rect.top;
                    const distance = Math.max(Math.hypot(second.x - first.x, second.y - first.y), 1);
                    const scale = Math.min(Math.max(pinch.initialScale * (distance / pinch.initialDistance), CANVAS_MIN_SCALE), CANVAS_MAX_SCALE);
                    manual.current?.update({ x: centerX - pinch.worldX * scale, y: centerY - pinch.worldY * scale, k: scale });
                    return;
                }
            }

            const state = panState.current;
            if (!state.isPanning || event.pointerId !== state.pointerId) return;
            const dx = event.clientX - state.startX;
            const dy = event.clientY - state.startY;
            if (Math.abs(dx) > 3 || Math.abs(dy) > 3) {
                state.hasMoved = true;
                if (state.button === 2) suppressNextContextMenuRef.current = true;
            }
            if (!state.hasMoved) return;
            if (state.button === 2) event.preventDefault();
            manual.current?.update({
                x: state.initialX + dx,
                y: state.initialY + dy,
                k: controller.current.k,
            });
        };

        const handlePointerUp = (event: PointerEvent) => {
            if (event.pointerType === "touch" && pinchStateRef.current.active && pinchStateRef.current.pointerIds.includes(event.pointerId)) {
                if (event.type === "pointercancel") manual.current?.lease.cancel();
                else manual.current?.finish();
                return;
            }
            if (event.pointerType === "touch") touchPointsRef.current.delete(event.pointerId);
            const state = panState.current;
            if (!state.isPanning || event.pointerId !== state.pointerId) return;
            if (!state.hasMoved && state.startedOnBackground && state.button === 0) onCanvasDeselectRef.current?.();
            if (event.type === "pointercancel") {
                manual.current?.lease.cancel();
                return;
            }
            if (state.button === 2 && state.hasMoved) event.preventDefault();
            manual.current?.finish();
        };

        window.addEventListener("pointermove", handlePointerMove);
        window.addEventListener("pointerup", handlePointerUp);
        window.addEventListener("pointercancel", handlePointerUp);
        return () => {
            window.removeEventListener("pointermove", handlePointerMove);
            window.removeEventListener("pointerup", handlePointerUp);
            window.removeEventListener("pointercancel", handlePointerUp);
            document.body.style.cursor = "";
            manual.current?.lease.cancel();
        };
    }, [controller, containerRef]);

    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;

        const handleWheelPointerMove = (event: PointerEvent) => {
            const target = event.target instanceof Element ? event.target : null;
            const belongs = canvasWheelBelongsToViewport(target, container);
            const promptEditorModal = target?.closest(".canvas-prompt-editor-modal");
            const popup = target?.closest(
                ".ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown,[role='dialog'],[role='menu'],[role='listbox'],[data-canvas-resource-mention-menu]",
            );
            const intentTarget = belongs && (!popup || promptEditorModal) ? canvasWheelIntentTarget(target) : null;
            wheelIntentRef.current.move(intentTarget, { clientX: event.clientX, clientY: event.clientY }, performance.now());
        };
        const preventWheelScroll = (event: WheelEvent) => {
            const target = event.target instanceof Element ? event.target : null;
            if (target?.closest("[data-canvas-no-zoom],[data-canvas-wheel-intent],.ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown")) return;
            event.preventDefault();
        };
        const handleDocumentWheel = (event: WheelEvent) => handleWheelRef.current(event);
        window.addEventListener("pointermove", handleWheelPointerMove, true);
        container.addEventListener("wheel", preventWheelScroll, { passive: false });
        document.addEventListener("wheel", handleDocumentWheel, { capture: true, passive: false });
        return () => {
            window.removeEventListener("pointermove", handleWheelPointerMove, true);
            container.removeEventListener("wheel", preventWheelScroll);
            document.removeEventListener("wheel", handleDocumentWheel, true);
        };
    }, [containerRef]);

    const activeTool = isSpacePressed ? "pan" : tool;
    const cursor = isPanning ? "grabbing" : activeTool === "pan" ? "grab" : undefined;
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
            className={`relative h-full w-full select-none overflow-hidden touch-none data-[canvas-connection-hover=true]:cursor-pointer ${activeTool === "pan" || isPanning ? "[&_*]:!cursor-[inherit]" : ""}`}
            style={{ background: theme.canvas.background, cursor, overscrollBehavior: "none", "--canvas-committed-scale": viewport.k, "--canvas-live-scale": viewport.k, "--canvas-live-inverse-scale": 1 / Math.max(viewport.k, 0.05) } as React.CSSProperties}
            onPointerDown={handlePointerDown}
            onPointerDownCapture={handlePointerDownCapture}
            onDoubleClick={handleDoubleClick}
            onContextMenuCapture={(event) => {
                if (suppressNextContextMenuRef.current || !hitTestConnection || !onContextMenu) return;
                const target = event.target instanceof Element ? event.target : null;
                if (
                    target?.closest('[data-node-id][data-node-type="group"]') &&
                    !target.closest(`${CANVAS_CONNECTION_HIT_BLOCKER_SELECTOR},[data-resize-handle],[data-connection-id],[data-connection-reconnect-handle]`)
                ) {
                    const hitConnectionId = hitTestConnection(event.clientX, event.clientY);
                    if (hitConnectionId) {
                        event.stopPropagation();
                        onContextMenu(event);
                    }
                }
            }}
            onContextMenu={(event) => {
                if (suppressNextContextMenuRef.current) {
                    suppressNextContextMenuRef.current = false;
                    event.preventDefault();
                    return;
                }
                onContextMenu?.(event);
            }}
            onAuxClick={(event) => {
                if (event.button === 1) event.preventDefault();
            }}
            onDragEnter={(event) => {
                onFileDragEnter?.(event);
            }}
            onDragLeave={(event) => {
                onFileDragLeave?.(event);
            }}
            onDragOver={(event) => {
                event.preventDefault();
                onFileDragOver?.(event);
            }}
            onDrop={onDrop}
        >
            {backgroundMode !== "blank" ? (
                <div
                    data-canvas-grid-layer
                    data-canvas-grid-base="32"
                    className="pointer-events-none absolute inset-0 opacity-40"
                    style={{ backgroundImage, backgroundSize: "32px 32px" }}
                />
            ) : null}
            <div data-canvas-world-layer className="absolute z-10 origin-top-left">
                <div className="absolute origin-top-left" style={{ transform: "scale(var(--canvas-committed-scale))", "--canvas-inverse-scale": 1 / Math.max(viewport.k, 0.05) } as React.CSSProperties}>
                    <CanvasInteractionContext.Provider value={controller.interaction}>{children}</CanvasInteractionContext.Provider>
                </div>
            </div>
        </div>
    );
}

function wheelDeltaToPixels(delta: number, deltaMode: number) {
    if (deltaMode === 1) return delta * 16;
    if (deltaMode === 2) return delta * 720;
    return delta;
}