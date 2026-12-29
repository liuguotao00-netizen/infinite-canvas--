import { useLayoutEffect, useRef, useState, type CSSProperties } from "react";
import { ChevronRight, SlidersHorizontal } from "lucide-react";

import { canvasThemes, type CanvasColorTheme } from "@/shared/lib/canvas-theme";
import {
    CANVAS_GRID_SPLIT_MAX,
    CANVAS_GRID_SPLIT_PRESETS,
    clampGridSplitSize,
    isValidGridSplit,
    type GridSplitSize,
} from "../../media/domain/grid-split";

import "./canvas-grid-split-picker.css";

function MiniGridIcon({ n }: { n: number }) {
    return (
        <span className="canvas-grid-split-mini" style={{ gridTemplateColumns: `repeat(${n}, minmax(0, 1fr))` }} aria-hidden="true">
            {Array.from({ length: n * n }, (_, index) => (
                <span key={index} />
            ))}
        </span>
    );
}

type CanvasGridSplitPickerProps = {
    colorTheme: CanvasColorTheme;
    onPick: (params: GridSplitSize) => void;
    onOpenCustomDialog?: () => void;
};

/**
 * 快捷宫格拆分浮层：
 * - 4/9/16/25 宫格一键秒拆，无需打开大弹窗；
 * - 「自定义」展开 5×5 悬停选格面板，滑过即高亮 `列 × 行`，点击立即切分；
 * - 底部保留「自由拖动分割线…」入口衔接原有精细切图弹窗。
 */
export function CanvasGridSplitPicker({ colorTheme, onPick, onOpenCustomDialog }: CanvasGridSplitPickerProps) {
    const [customOpen, setCustomOpen] = useState(false);
    const [hoverRows, setHoverRows] = useState(2);
    const [hoverCols, setHoverCols] = useState(2);
    const [flippedLeft, setFlippedLeft] = useState(false);
    const rootRef = useRef<HTMLDivElement>(null);
    const dark = colorTheme === "dark";
    const theme = canvasThemes[colorTheme];

    // 若右侧溢出视口则自动翻向父菜单左侧，避免展开 5×5 自定义盘时被裁切。
    useLayoutEffect(() => {
        const element = rootRef.current;
        if (!element) return;
        const rect = element.getBoundingClientRect();
        if (!flippedLeft && rect.right > window.innerWidth - 12) {
            setFlippedLeft(true);
        }
    }, [customOpen, flippedLeft]);

    const pick = (rows: number, columns: number) => {
        const params: GridSplitSize = { rows: clampGridSplitSize(rows), columns: clampGridSplitSize(columns) };
        if (!isValidGridSplit(params)) return;
        onPick(params);
    };

    const surfaceStyle = {
        "--grid-split-surface": dark ? "rgba(26, 26, 30, 0.94)" : "rgba(255, 255, 255, 0.95)",
        "--grid-split-border": dark ? "rgba(255, 255, 255, 0.13)" : "rgba(24, 24, 27, 0.11)",
        "--grid-split-fg": theme.node.text,
        "--grid-split-hover": dark ? "rgba(255, 255, 255, 0.10)" : "rgba(24, 24, 27, 0.06)",
        "--grid-split-shadow": dark ? "0 18px 48px rgba(0, 0, 0, 0.50)" : "0 14px 40px rgba(15, 15, 20, 0.13)",
        "--grid-split-custom-bg": dark ? "rgba(255, 255, 255, 0.03)" : "rgba(24, 24, 27, 0.025)",
        "--grid-split-cell-bg": dark ? "rgba(255, 255, 255, 0.10)" : "rgba(24, 24, 27, 0.07)",
        "--grid-split-cell-ring": dark ? "rgba(255, 255, 255, 0.18)" : "rgba(24, 24, 27, 0.15)",
    } as CSSProperties;

    return (
        <div
            ref={rootRef}
            className={`canvas-grid-split-picker${flippedLeft ? " is-flipped-left" : ""}`}
            style={surfaceStyle}
            data-canvas-no-zoom
            role="dialog"
            aria-label="快捷宫格拆图"
            onPointerDown={(event) => event.stopPropagation()}
            onMouseDown={(event) => event.stopPropagation()}
            onClick={(event) => event.stopPropagation()}
        >
            <div className="canvas-grid-split-presets">
                {CANVAS_GRID_SPLIT_PRESETS.map((preset) => (
                    <button
                        key={preset.label}
                        type="button"
                        className="canvas-grid-split-item"
                        onMouseDown={(event) => event.preventDefault()}
                        onClick={() => pick(preset.rows, preset.columns)}
                    >
                        <span className="canvas-grid-split-icon">
                            <MiniGridIcon n={preset.rows} />
                        </span>
                        <span className="canvas-grid-split-item-label">{preset.label}</span>
                    </button>
                ))}
                <button
                    type="button"
                    className={`canvas-grid-split-item${customOpen ? " is-active" : ""}`}
                    aria-expanded={customOpen}
                    onMouseDown={(event) => event.preventDefault()}
                    onClick={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                        setCustomOpen((current) => !current);
                    }}
                >
                    <span className="canvas-grid-split-icon">
                        <MiniGridIcon n={3} />
                    </span>
                    <span className="canvas-grid-split-item-label">自定义网格</span>
                    <ChevronRight className="canvas-grid-split-chevron" strokeWidth={2} aria-hidden="true" />
                </button>
                {onOpenCustomDialog ? (
                    <>
                        <div className="canvas-grid-split-divider" />
                        <button
                            type="button"
                            className="canvas-grid-split-item"
                            onMouseDown={(event) => event.preventDefault()}
                            onClick={onOpenCustomDialog}
                        >
                            <span className="canvas-grid-split-icon">
                                <SlidersHorizontal className="size-3.5 opacity-75" aria-hidden="true" />
                            </span>
                            <span className="canvas-grid-split-item-label">自由分割线…</span>
                        </button>
                    </>
                ) : null}
            </div>

            {customOpen ? (
                <div className="canvas-grid-split-custom">
                    <div className="canvas-grid-split-custom-head">
                        <span>自定义网格</span>
                        <span className="canvas-grid-split-custom-size">
                            {hoverCols} × {hoverRows}
                        </span>
                    </div>
                    <div
                        className="canvas-grid-split-board"
                        style={{ gridTemplateColumns: `repeat(${CANVAS_GRID_SPLIT_MAX}, minmax(0, 1fr))` }}
                        onPointerLeave={() => {
                            setHoverRows(2);
                            setHoverCols(2);
                        }}
                    >
                        {Array.from({ length: CANVAS_GRID_SPLIT_MAX * CANVAS_GRID_SPLIT_MAX }, (_, index) => {
                            const row = Math.floor(index / CANVAS_GRID_SPLIT_MAX) + 1;
                            const col = (index % CANVAS_GRID_SPLIT_MAX) + 1;
                            const active = row <= hoverRows && col <= hoverCols;
                            return (
                                <button
                                    key={`${row}-${col}`}
                                    type="button"
                                    className={`canvas-grid-split-cell${active ? " is-active" : ""}`}
                                    aria-label={`${col} × ${row}`}
                                    onMouseDown={(event) => event.preventDefault()}
                                    onPointerEnter={() => {
                                        setHoverRows(row);
                                        setHoverCols(col);
                                    }}
                                    onFocus={() => {
                                        setHoverRows(row);
                                        setHoverCols(col);
                                    }}
                                    onClick={() => pick(row, col)}
                                />
                            );
                        })}
                    </div>
                </div>
            ) : null}
        </div>
    );
}
