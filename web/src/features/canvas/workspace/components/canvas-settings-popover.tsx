import { useCallback, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Button } from "antd";
import { Settings2 } from "lucide-react";

import {
    subscribeCanvasGraphicsViewportPreview,
    subscribeCanvasNodeDragPreview,
    subscribeCanvasViewportPreview,
} from "@/features/canvas/viewport/live";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";

export type CanvasSettingsPlacement =
    | "topLeft"
    | "top"
    | "topRight"
    | "bottomLeft"
    | "bottom"
    | "bottomRight";

type CanvasSettingsPopoverProps = {
    summary: ReactNode;
    ariaLabel?: string;
    width?: number;
    placement?: CanvasSettingsPlacement;
    buttonClassName?: string;
    buttonIcon?: ReactNode;
    onOpenChange?: (open: boolean) => void;
    children: ReactNode;
};

const POPOVER_GAP = 8;
const VIEWPORT_MARGIN = 12;
const MIN_PANEL_HEIGHT = 240;
const FLIP_THRESHOLD_HEIGHT = 220;
const OUTSIDE_EXEMPT_SELECTOR = ".ant-select-dropdown,.ant-popover,.ant-tooltip,.ant-picker-dropdown,.ant-dropdown";

function resolveAnchorPosition(
    rect: DOMRect,
    placement: CanvasSettingsPlacement,
    width: number,
    panelHeight: number,
) {
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const clampedWidth = Math.min(width, Math.max(220, vw - VIEWPORT_MARGIN * 2));
    const alignRight = placement.endsWith("Right");
    const alignCenter = placement === "top" || placement === "bottom";
    const rawLeft = alignCenter
        ? rect.left + rect.width / 2 - clampedWidth / 2
        : alignRight
          ? rect.right - clampedWidth
          : rect.left;
    const left = Math.max(VIEWPORT_MARGIN, Math.min(vw - clampedWidth - VIEWPORT_MARGIN, rawLeft));

    const spaceAbove = rect.top - VIEWPORT_MARGIN - POPOVER_GAP;
    const spaceBelow = vh - rect.bottom - VIEWPORT_MARGIN - POPOVER_GAP;
    const preferTop = placement.startsWith("top");
    const placeTop = preferTop
        ? spaceAbove >= Math.min(panelHeight, FLIP_THRESHOLD_HEIGHT) || spaceAbove >= spaceBelow
        : spaceBelow < Math.min(panelHeight, FLIP_THRESHOLD_HEIGHT) && spaceAbove > spaceBelow;

    const availableHeight = placeTop ? spaceAbove : spaceBelow;
    const maxHeight = Math.max(MIN_PANEL_HEIGHT, Math.min(vh - VIEWPORT_MARGIN * 2, availableHeight));
    const actualHeight = Math.min(panelHeight || maxHeight, maxHeight);
    const rawTop = placeTop ? rect.top - POPOVER_GAP - actualHeight : rect.bottom + POPOVER_GAP;
    const top = Math.max(VIEWPORT_MARGIN, Math.min(vh - VIEWPORT_MARGIN - actualHeight, rawTop));

    return { left, top, width: clampedWidth, maxHeight };
}

/**
 * 画布节点提示词栏统一设置弹层基座（图/视/音唯一锚定实现）：
 * - 打开期间实时订阅画布视口平移/缩放与节点拖拽 preview，直接通过 DOM 样式同步坐标（零 React 重渲染）；
 * - 自动按视口剩余空间翻转上下方向并防裁切，统一隔离滚轮与外部点击/Escape 关闭。
 */
export function CanvasSettingsPopover({
    summary,
    ariaLabel,
    width = 356,
    placement = "topLeft",
    buttonClassName,
    buttonIcon,
    onOpenChange,
    children,
}: CanvasSettingsPopoverProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const triggerRef = useRef<HTMLSpanElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);

    const updateOpen = useCallback(
        (nextOpen: boolean) => {
            setOpen(nextOpen);
            onOpenChange?.(nextOpen);
        },
        [onOpenChange],
    );

    useLayoutEffect(() => {
        if (!open) return;
        const trigger = triggerRef.current;
        const panel = panelRef.current;
        if (!trigger || !panel) return;

        let rafId: number | null = null;
        const syncPosition = () => {
            rafId = null;
            const currentTrigger = triggerRef.current;
            const currentPanel = panelRef.current;
            if (!currentTrigger || !currentPanel || !currentTrigger.isConnected) return;
            const rect = currentTrigger.getBoundingClientRect();
            if (rect.width === 0 && rect.height === 0) return;
            const measuredHeight = currentPanel.scrollHeight || currentPanel.offsetHeight || 320;
            const pos = resolveAnchorPosition(rect, placement, width, measuredHeight);
            currentPanel.style.width = `${pos.width}px`;
            currentPanel.style.maxHeight = `${pos.maxHeight}px`;
            currentPanel.style.transform = `translate3d(${Math.round(pos.left)}px, ${Math.round(pos.top)}px, 0)`;
        };

        const scheduleSync = () => {
            if (rafId !== null) return;
            rafId = window.requestAnimationFrame(syncPosition);
        };

        // 首次同步立即落位，避免首帧闪烁在 (0, 0)。
        syncPosition();

        const viewportEl = trigger.closest<HTMLDivElement>("[data-canvas-viewport]");
        const stopViewport = viewportEl ? subscribeCanvasViewportPreview(viewportEl, scheduleSync) : undefined;
        const stopGraphicsViewport = viewportEl ? subscribeCanvasGraphicsViewportPreview(viewportEl, scheduleSync) : undefined;
        const stopNodeDrag = viewportEl ? subscribeCanvasNodeDragPreview(viewportEl, scheduleSync) : undefined;

        const resizeObserver =
            typeof ResizeObserver !== "undefined"
                ? new ResizeObserver(() => {
                      scheduleSync();
                  })
                : null;
        resizeObserver?.observe(trigger);
        resizeObserver?.observe(panel);

        const closeOnOutsidePointer = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (target instanceof Element && target.closest(OUTSIDE_EXEMPT_SELECTOR)) return;
            if (triggerRef.current?.contains(target) || panelRef.current?.contains(target)) return;
            if (document.activeElement instanceof HTMLElement && panelRef.current?.contains(document.activeElement)) {
                document.activeElement.blur();
            }
            updateOpen(false);
        };

        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            event.stopPropagation();
            updateOpen(false);
        };

        window.addEventListener("resize", scheduleSync);
        window.addEventListener("scroll", scheduleSync, true);
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        window.addEventListener("keydown", closeOnEscape, true);

        return () => {
            if (rafId !== null) window.cancelAnimationFrame(rafId);
            stopViewport?.();
            stopGraphicsViewport?.();
            stopNodeDrag?.();
            resizeObserver?.disconnect();
            window.removeEventListener("resize", scheduleSync);
            window.removeEventListener("scroll", scheduleSync, true);
            window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
            window.removeEventListener("keydown", closeOnEscape, true);
        };
    }, [open, placement, updateOpen, width]);

    return (
        <>
            <span ref={triggerRef} className="inline-flex min-w-0">
                <Button
                    size="small"
                    type="text"
                    aria-label={ariaLabel}
                    aria-expanded={open}
                    className={
                        buttonClassName ||
                        "!h-[30px] !max-w-[200px] !justify-start !rounded-full !bg-transparent !px-2.5 !text-xs hover:!bg-[rgb(24_24_27/0.055)] dark:hover:!bg-[rgb(255_255_255/0.07)]"
                    }
                    style={{ color: theme.node.muted }}
                    icon={buttonIcon || <Settings2 className="size-3.5" />}
                    onClick={() => updateOpen(!open)}
                >
                    <span className="truncate">{summary}</span>
                </Button>
            </span>
            {open && typeof document !== "undefined"
                ? createPortal(
                      <div
                          ref={panelRef}
                          role="dialog"
                          aria-label={ariaLabel || "参数设置"}
                          data-canvas-no-zoom
                          data-canvas-wheel-scroll
                          data-canvas-settings-popover
                          className={`canvas-image-settings-popover ${CANVAS_GLASS_BACKDROP_CLASS}`}
                          style={{
                              position: "fixed",
                              left: 0,
                              top: 0,
                              zIndex: 1200,
                              width,
                              background: theme.toolbar.glass,
                              border: `1px solid ${theme.toolbar.glassBorder}`,
                              borderRadius: 18,
                              boxShadow: "0 18px 54px rgba(24, 24, 27, 0.16)",
                              padding: 18,
                              overflowY: "auto",
                              color: theme.node.text,
                          }}
                          onPointerDown={(event) => event.stopPropagation()}
                          onMouseDown={(event) => event.stopPropagation()}
                          onWheel={(event) => event.stopPropagation()}
                          onClick={(event) => event.stopPropagation()}
                      >
                          {children}
                      </div>,
                      document.body,
                  )
                : null}
        </>
    );
}
