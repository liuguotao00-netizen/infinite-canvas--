import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";

import { placeCanvasFloatingToolPanel } from "@/features/canvas/lib/canvas-overlay-layout";
import type { CanvasNodeData, Position, ViewportTransform } from "@/shared/types/canvas";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";
import { useCanvasOverlayLayout } from "./use-canvas-overlay-layout";

type CanvasFloatingToolOverlayProps = {
    overlayKey: string;
    node: CanvasNodeData;
    viewport: ViewportTransform;
    containerRef: RefObject<HTMLDivElement | null>;
    panelWidth: number;
    estimatedHeight: number;
    onClose: () => void;
    children: ReactNode;
};

/**
 * 业务无关的画布内无暗罩悬浮工具面板壳（供 3D 视角球、AI 打光等编辑器统一挂载）：
 * - 零全屏暗罩，调节参数时仍可直接观察画布其余参考节点；
 * - 智能锚定在目标节点右侧（空间不足自动左翻，再不足钳位至画布安全区）；
 * - 支持通过面板内 `[data-floating-drag-handle]` 标题栏自由拖动，按 `Esc` 关闭。
 */
export function CanvasFloatingToolOverlay({
    overlayKey,
    node,
    viewport,
    containerRef,
    panelWidth,
    estimatedHeight,
    onClose,
    children,
}: CanvasFloatingToolOverlayProps) {
    const bounds = useCanvasOverlayLayout(containerRef);
    const layer = useCanvasOverlayLayer(overlayKey);
    const panelRef = useRef<HTMLDivElement>(null);
    const dragRef = useRef<{ pointerId: number; startX: number; startY: number; origin: Position } | null>(null);
    const [manualOffset, setManualOffset] = useState<Position>({ x: 0, y: 0 });
    const [measuredHeight, setMeasuredHeight] = useState<number>(estimatedHeight);

    useEffect(() => {
        setManualOffset({ x: 0, y: 0 });
    }, [node.id, overlayKey]);

    useLayoutEffect(() => {
        const panel = panelRef.current;
        if (!panel) return;
        const measure = () => {
            const next = panel.scrollHeight || estimatedHeight;
            setMeasuredHeight((current) => (Math.abs(current - next) < 2 ? current : next));
        };
        measure();
        if (typeof ResizeObserver === "undefined") return;
        const observer = new ResizeObserver(measure);
        observer.observe(panel);
        return () => observer.disconnect();
    }, [estimatedHeight]);

    useEffect(() => {
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            // 若内部打开了子弹窗（如打光模板设置 Modal），先让 Antd Modal 消费 Esc。
            if (document.querySelector(".ant-modal-root .ant-modal")) return;
            event.preventDefault();
            event.stopPropagation();
            onClose();
        };
        window.addEventListener("keydown", handleKeyDown, true);
        return () => window.removeEventListener("keydown", handleKeyDown, true);
    }, [onClose]);

    const placement = placeCanvasFloatingToolPanel(
        node,
        viewport,
        bounds,
        { width: panelWidth, height: measuredHeight },
        manualOffset,
    );

    return (
        <div
            ref={panelRef}
            data-canvas-no-zoom
            data-canvas-floating-tool={overlayKey}
            className="absolute overflow-y-auto overscroll-contain rounded-2xl shadow-2xl"
            style={{
                left: 0,
                top: 0,
                width: placement.width,
                maxHeight: placement.maxHeight,
                transform: `translate3d(${placement.left}px, ${placement.top}px, 0)`,
                zIndex: layer.zIndex,
            }}
            onPointerDownCapture={layer.activate}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => {
                event.stopPropagation();
                if (event.button !== 0) return;
                const target = event.target instanceof Element ? event.target : null;
                const handle = target?.closest("[data-floating-drag-handle]");
                if (!handle || target?.closest("button, input, textarea, select, a, [role='slider']")) return;
                event.preventDefault();
                dragRef.current = {
                    pointerId: event.pointerId,
                    startX: event.clientX,
                    startY: event.clientY,
                    origin: manualOffset,
                };
                event.currentTarget.setPointerCapture(event.pointerId);
            }}
            onPointerMove={(event) => {
                const drag = dragRef.current;
                if (!drag || drag.pointerId !== event.pointerId) return;
                if ((event.buttons & 1) === 0) {
                    dragRef.current = null;
                    return;
                }
                setManualOffset({
                    x: drag.origin.x + (event.clientX - drag.startX),
                    y: drag.origin.y + (event.clientY - drag.startY),
                });
            }}
            onPointerUp={(event) => {
                if (dragRef.current?.pointerId !== event.pointerId) return;
                if (event.currentTarget.hasPointerCapture(event.pointerId)) {
                    event.currentTarget.releasePointerCapture(event.pointerId);
                }
                dragRef.current = null;
            }}
            onPointerCancel={() => {
                dragRef.current = null;
            }}
            onWheel={(event) => event.stopPropagation()}
        >
            {children}
        </div>
    );
}
