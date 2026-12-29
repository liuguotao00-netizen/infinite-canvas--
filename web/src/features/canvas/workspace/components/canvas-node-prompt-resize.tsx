import { useCallback, useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent } from "react";
import { Popover, Slider, Tooltip } from "antd";
import { RotateCcw, Type } from "lucide-react";

import {
    clampPromptFontSize,
    clampPromptInputHeight,
    clampPromptModalSize,
    PROMPT_FONT_SIZE_DEFAULT,
    PROMPT_FONT_SIZE_MAX,
    PROMPT_FONT_SIZE_MIN,
    PROMPT_INPUT_MAX_HEIGHT,
    PROMPT_INPUT_MIN_HEIGHT,
} from "@/features/canvas/lib/canvas-prompt-editor-size";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";

const PROMPT_FONT_SIZE_STORAGE_KEY = "mfn:canvas:prompt-font-size";
const PROMPT_FONT_SIZE_EVENT = "mfn:canvas:prompt-font-size-change";

function readStoredPromptFontSize(): number {
    if (typeof window === "undefined") return PROMPT_FONT_SIZE_DEFAULT;
    try {
        const raw = window.localStorage.getItem(PROMPT_FONT_SIZE_STORAGE_KEY);
        if (!raw) return PROMPT_FONT_SIZE_DEFAULT;
        return clampPromptFontSize(Number(raw));
    } catch {
        return PROMPT_FONT_SIZE_DEFAULT;
    }
}

function writeStoredPromptFontSize(next: number): number {
    const clamped = clampPromptFontSize(next);
    if (typeof window !== "undefined") {
        try {
            window.localStorage.setItem(PROMPT_FONT_SIZE_STORAGE_KEY, String(clamped));
        } catch {
            // 隐私模式下忽略写入失败。
        }
        window.dispatchEvent(new CustomEvent<number>(PROMPT_FONT_SIZE_EVENT, { detail: clamped }));
    }
    return clamped;
}

/** 提示词编辑器字号偏好 Hook（localStorage 持久化与跨实例实时同步，严格隔离在 UI 层）。 */
export function useCanvasPromptFontSize() {
    const [fontSize, setFontSizeState] = useState<number>(readStoredPromptFontSize);

    useEffect(() => {
        const onSync = (event: Event) => {
            const detail = (event as CustomEvent<number>).detail;
            setFontSizeState(typeof detail === "number" ? clampPromptFontSize(detail) : readStoredPromptFontSize());
        };
        window.addEventListener(PROMPT_FONT_SIZE_EVENT, onSync);
        window.addEventListener("storage", onSync);
        return () => {
            window.removeEventListener(PROMPT_FONT_SIZE_EVENT, onSync);
            window.removeEventListener("storage", onSync);
        };
    }, []);

    const setFontSize = useCallback((next: number) => {
        const clamped = writeStoredPromptFontSize(next);
        setFontSizeState(clamped);
    }, []);

    return { fontSize, setFontSize };
}

/** 紧凑提示词输入框底边高度拖拽条（支持指针拖动与上下方向键无障碍调节）。 */
export function PromptHeightResizeHandle({
    height,
    onResize,
}: {
    height: number;
    onResize: (height: number) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const dragRef = useRef<{ pointerId: number; startY: number; startHeight: number } | null>(null);

    const finish = (event: ReactPointerEvent<HTMLButtonElement>) => {
        if (dragRef.current?.pointerId !== event.pointerId) return;
        if (event.currentTarget.hasPointerCapture(event.pointerId)) {
            event.currentTarget.releasePointerCapture(event.pointerId);
        }
        dragRef.current = null;
    };

    const handleKeyDown = (event: ReactKeyboardEvent<HTMLButtonElement>) => {
        if (event.key === "ArrowUp") {
            event.preventDefault();
            onResize(clampPromptInputHeight(height - 16));
        } else if (event.key === "ArrowDown") {
            event.preventDefault();
            onResize(clampPromptInputHeight(height + 16));
        } else if (event.key === "Home") {
            event.preventDefault();
            onResize(PROMPT_INPUT_MIN_HEIGHT);
        } else if (event.key === "End") {
            event.preventDefault();
            onResize(PROMPT_INPUT_MAX_HEIGHT);
        }
    };

    return (
        <button
            type="button"
            role="separator"
            aria-orientation="horizontal"
            aria-label="拖动调整提示词输入框高度"
            aria-valuemin={PROMPT_INPUT_MIN_HEIGHT}
            aria-valuemax={PROMPT_INPUT_MAX_HEIGHT}
            aria-valuenow={Math.round(height)}
            title="拖动调整输入区高度"
            className="group flex h-2.5 w-full cursor-ns-resize items-center justify-center rounded-full focus-visible:outline-none"
            onKeyDown={handleKeyDown}
            onPointerDown={(event) => {
                if (event.button !== 0) return;
                event.preventDefault();
                event.stopPropagation();
                dragRef.current = { pointerId: event.pointerId, startY: event.clientY, startHeight: height };
                event.currentTarget.setPointerCapture(event.pointerId);
            }}
            onPointerMove={(event) => {
                const drag = dragRef.current;
                if (!drag || drag.pointerId !== event.pointerId) return;
                if ((event.buttons & 1) === 0) {
                    finish(event);
                    return;
                }
                onResize(clampPromptInputHeight(drag.startHeight + event.clientY - drag.startY));
            }}
            onPointerUp={finish}
            onPointerCancel={finish}
            onLostPointerCapture={(event) => {
                if (dragRef.current?.pointerId === event.pointerId) dragRef.current = null;
            }}
        >
            <span
                aria-hidden="true"
                className="h-[3px] w-9 rounded-full opacity-25 transition-all group-hover:w-14 group-hover:opacity-60 group-focus-visible:opacity-75"
                style={{ background: theme.node.muted }}
            />
        </button>
    );
}

/** 放大提示词弹窗的右边与底边拖拽缩放手柄（居中弹窗对称放大，实时钳位至视口安全区）。 */
export function PromptModalResizeHandles({
    size,
    measure,
    onResize,
}: {
    size: { width: number; height: number } | null;
    measure: () => { width: number; height: number };
    onResize: (next: { width: number; height: number }) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const dragRef = useRef<{
        pointerId: number;
        axis: "width" | "height";
        start: number;
        base: { width: number; height: number };
    } | null>(null);

    const clampViewport = (raw: { width: number; height: number }) =>
        clampPromptModalSize(raw, { width: window.innerWidth, height: window.innerHeight });

    const finish = (event: ReactPointerEvent<HTMLButtonElement>) => {
        if (dragRef.current?.pointerId !== event.pointerId) return;
        if (event.currentTarget.hasPointerCapture(event.pointerId)) {
            event.currentTarget.releasePointerCapture(event.pointerId);
        }
        dragRef.current = null;
    };

    const start = (axis: "width" | "height", event: ReactPointerEvent<HTMLButtonElement>) => {
        if (event.button !== 0 || !event.isPrimary) return;
        event.preventDefault();
        event.stopPropagation();
        const base = size ?? measure();
        dragRef.current = {
            pointerId: event.pointerId,
            axis,
            start: axis === "width" ? event.clientX : event.clientY,
            base,
        };
        onResize(clampViewport(base));
        event.currentTarget.setPointerCapture(event.pointerId);
    };

    const move = (event: ReactPointerEvent<HTMLButtonElement>) => {
        const drag = dragRef.current;
        if (!drag || drag.pointerId !== event.pointerId) return;
        if ((event.buttons & 1) === 0) {
            finish(event);
            return;
        }
        event.preventDefault();
        event.stopPropagation();
        const pointer = drag.axis === "width" ? event.clientX : event.clientY;
        const delta = 2 * (pointer - drag.start);
        onResize(clampViewport({ ...drag.base, [drag.axis]: drag.base[drag.axis] + delta }));
    };

    const handleKey = (axis: "width" | "height", event: ReactKeyboardEvent<HTMLButtonElement>) => {
        const dec = axis === "width" ? event.key === "ArrowLeft" : event.key === "ArrowUp";
        const inc = axis === "width" ? event.key === "ArrowRight" : event.key === "ArrowDown";
        if (!dec && !inc) return;
        event.preventDefault();
        event.stopPropagation();
        const base = size ?? measure();
        const step = event.shiftKey ? 80 : 24;
        onResize(clampViewport({ ...base, [axis]: base[axis] + (inc ? step : -step) }));
    };

    return (
        <>
            <button
                type="button"
                role="separator"
                aria-orientation="vertical"
                aria-label="拖动调整提示词弹窗宽度"
                title="拖动调整弹窗宽度"
                className="group absolute bottom-4 right-0 top-4 z-20 flex w-2.5 cursor-ew-resize items-center justify-center focus-visible:outline-none"
                onKeyDown={(event) => handleKey("width", event)}
                onPointerDown={(event) => start("width", event)}
                onPointerMove={move}
                onPointerUp={finish}
                onPointerCancel={finish}
                onLostPointerCapture={(event) => {
                    if (dragRef.current?.pointerId === event.pointerId) dragRef.current = null;
                }}
            >
                <span
                    aria-hidden="true"
                    className="h-10 w-[3px] rounded-full opacity-0 transition-opacity group-hover:opacity-55 group-focus-visible:opacity-75"
                    style={{ background: theme.node.muted }}
                />
            </button>
            <button
                type="button"
                role="separator"
                aria-orientation="horizontal"
                aria-label="拖动调整提示词弹窗高度"
                title="拖动调整弹窗高度"
                className="group absolute bottom-0 left-4 right-4 z-20 flex h-2.5 cursor-ns-resize items-center justify-center focus-visible:outline-none"
                onKeyDown={(event) => handleKey("height", event)}
                onPointerDown={(event) => start("height", event)}
                onPointerMove={move}
                onPointerUp={finish}
                onPointerCancel={finish}
                onLostPointerCapture={(event) => {
                    if (dragRef.current?.pointerId === event.pointerId) dragRef.current = null;
                }}
            >
                <span
                    aria-hidden="true"
                    className="h-[3px] w-10 rounded-full opacity-0 transition-opacity group-hover:opacity-55 group-focus-visible:opacity-75"
                    style={{ background: theme.node.muted }}
                />
            </button>
        </>
    );
}

/** 提示词编辑器字号调节浮层（12px~20px，纯黑白灰高对比克制风格）。 */
export function PromptFontSizeControl({
    fontSize,
    onChange,
}: {
    fontSize: number;
    onChange: (next: number) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [open, setOpen] = useState(false);

    return (
        <Popover
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="topRight"
            arrow={false}
            content={
                <div
                    className="w-48 space-y-2 p-0.5 text-xs"
                    style={{ color: theme.node.text }}
                    data-canvas-no-zoom
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                >
                    <div className="flex items-center justify-between">
                        <span className="font-medium">提示词字号</span>
                        <span className="tabular-nums opacity-70">{fontSize}px</span>
                    </div>
                    <Slider
                        min={PROMPT_FONT_SIZE_MIN}
                        max={PROMPT_FONT_SIZE_MAX}
                        step={1}
                        value={fontSize}
                        tooltip={{ open: false }}
                        onChange={(value) => onChange(value)}
                    />
                    <div className="flex items-center justify-between text-[11px]" style={{ color: theme.node.muted }}>
                        <span>{PROMPT_FONT_SIZE_MIN}px</span>
                        <button
                            type="button"
                            disabled={fontSize === PROMPT_FONT_SIZE_DEFAULT}
                            onClick={() => onChange(PROMPT_FONT_SIZE_DEFAULT)}
                            className="inline-flex cursor-pointer items-center gap-1 rounded px-1.5 py-0.5 transition hover:bg-black/5 disabled:cursor-not-allowed disabled:opacity-40 dark:hover:bg-white/10"
                        >
                            <RotateCcw className="size-3" aria-hidden="true" />
                            <span>默认</span>
                        </button>
                        <span>{PROMPT_FONT_SIZE_MAX}px</span>
                    </div>
                </div>
            }
        >
            <Tooltip title={`提示词字号 (${fontSize}px)`}>
                <button
                    type="button"
                    aria-label="调整提示词字号"
                    className="grid size-7 shrink-0 cursor-pointer place-items-center rounded-full transition-colors hover:bg-black/[0.06] dark:hover:bg-white/[0.08]"
                    style={{ color: theme.node.muted }}
                >
                    <Type className="size-3.5" />
                </button>
            </Tooltip>
        </Popover>
    );
}
