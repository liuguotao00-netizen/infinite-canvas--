import { useEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type PointerEvent } from "react";

import "./thinking-depth-slider.css";

type ThinkingDepthSliderProps = {
    options: Array<{ value: string; label: string }>;
    value: string;
    onChange: (value: string) => void;
    disabled?: boolean;
    onRequestClose?: () => void;
    theme?: { text?: string; muted?: string; stroke?: string };
};

export function ThinkingDepthSlider({ options, value, onChange, disabled = false, onRequestClose, theme }: ThinkingDepthSliderProps) {
    const rangeRef = useRef<HTMLSpanElement>(null);
    const gesture = useRef<{ id: number; startX: number; offset: number } | null>(null);
    const [dragRatio, setDragRatio] = useState<number | null>(null);
    const maxIndex = Math.max(0, options.length - 1);
    const committedIndex = Math.max(0, options.findIndex((option) => option.value === value));
    const ratio = dragRatio ?? committedIndex / (maxIndex || 1);
    const previewIndex = Math.round(ratio * maxIndex);

    const resetGesture = () => {
        gesture.current = null;
        setDragRatio(null);
    };

    useEffect(() => {
        if (disabled || !onRequestClose) return;
        const handleEscape = (event: globalThis.KeyboardEvent) => {
            if (event.key !== "Escape" || !rangeRef.current?.getClientRects().length) return;
            event.preventDefault();
            event.stopPropagation();
            resetGesture();
            onRequestClose();
        };
        document.addEventListener("keydown", handleEscape, true);
        return () => document.removeEventListener("keydown", handleEscape, true);
    }, [disabled, onRequestClose]);

    const commit = (index: number) => {
        const option = options[index];
        if (!disabled && option && option.value !== value) onChange(option.value);
    };

    const ratioAt = (clientX: number) => {
        const range = rangeRef.current?.getBoundingClientRect();
        if (!range?.width) return ratio;
        return Math.max(0, Math.min(1, (clientX - range.left - (gesture.current?.offset ?? 0)) / range.width));
    };

    const handlePointerDown = (event: PointerEvent<HTMLDivElement>) => {
        if (disabled || !event.isPrimary || event.button !== 0) return;
        event.currentTarget.setPointerCapture(event.pointerId);
        event.currentTarget.focus({ preventScroll: true });
        // 从圆钮边缘按下时保留抓取点，避免圆心突然跳到指尖。
        const thumb = rangeRef.current?.querySelector(".thinking-depth-slider__thumb")?.getBoundingClientRect();
        const offset = thumb && event.clientX >= thumb.left && event.clientX <= thumb.right
            ? event.clientX - (thumb.left + thumb.width / 2) : 0;
        gesture.current = { id: event.pointerId, startX: event.clientX, offset };
    };

    const handlePointerMove = (event: PointerEvent<HTMLDivElement>) => {
        const active = gesture.current;
        if (disabled || active?.id !== event.pointerId) return;
        // 轻点走缓动；真正拖动时才让滑钮直接跟随指针。
        if (dragRatio === null && Math.abs(event.clientX - active.startX) < 2) return;
        setDragRatio(ratioAt(event.clientX));
    };

    const finishDrag = (event: PointerEvent<HTMLDivElement>) => {
        if (gesture.current?.id !== event.pointerId) return;
        const index = Math.round(ratioAt(event.clientX) * maxIndex);
        resetGesture();
        commit(index);
    };

    const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        if (disabled) return;
        let next = committedIndex;
        switch (event.key) {
            case "ArrowLeft":
            case "ArrowDown":
                next -= 1;
                break;
            case "ArrowRight":
            case "ArrowUp":
                next += 1;
                break;
            case "Home":
                next = 0;
                break;
            case "End":
                next = maxIndex;
                break;
            default:
                return;
        }
        event.preventDefault();
        commit(next);
    };

    const style = {
        "--td-position": `${ratio * 100}%`,
        "--td-ink": theme?.text,
        "--td-muted": theme?.muted,
        "--td-stroke": theme?.stroke,
    } as CSSProperties;

    return (
        <div
            className="thinking-depth-slider"
            style={style}
            data-dragging={dragRatio !== null ? "" : undefined}
            data-max={!disabled && dragRatio === null && maxIndex > 0 && committedIndex === maxIndex ? "" : undefined}
        >
            <div
                className="thinking-depth-slider__track"
                role="slider"
                tabIndex={disabled ? -1 : 0}
                aria-label="推理强度"
                aria-valuemin={0}
                aria-valuemax={maxIndex}
                aria-valuenow={previewIndex}
                aria-valuetext={options[previewIndex]?.label}
                aria-disabled={disabled}
                onPointerDown={handlePointerDown}
                onPointerMove={handlePointerMove}
                onPointerUp={finishDrag}
                onPointerCancel={resetGesture}
                onLostPointerCapture={resetGesture}
                onKeyDown={handleKeyDown}
            >
                <span className="thinking-depth-slider__rail" aria-hidden="true">
                    <span ref={rangeRef} className="thinking-depth-slider__range">
                        <span className="thinking-depth-slider__fill" />
                        {options.map((option, index) => (
                            <span
                                key={option.value}
                                className="thinking-depth-slider__dot"
                                data-on={index <= previewIndex ? "" : undefined}
                                style={{ left: `${(100 * index) / (maxIndex || 1)}%` }}
                            />
                        ))}
                        <span className="thinking-depth-slider__marker">
                            <span className="thinking-depth-slider__thumb" />
                        </span>
                    </span>
                </span>
            </div>
        </div>
    );
}
