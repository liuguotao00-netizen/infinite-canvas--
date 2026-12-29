import { describe, expect, test } from "vitest";

import {
    buildUniformGridSplitParams,
    CANVAS_GRID_SPLIT_GAP,
    CANVAS_GRID_SPLIT_MAX,
    CANVAS_GRID_SPLIT_PRESETS,
    clampGridSplitSize,
    isValidGridSplit,
    layoutGridSplitCells,
} from "./grid-split";

describe("快捷宫格拆分纯域算法", () => {
    test("内置 4/9/16/25 宫格预设与尺寸钳位、有效性校验", () => {
        expect(CANVAS_GRID_SPLIT_PRESETS).toHaveLength(4);
        expect(CANVAS_GRID_SPLIT_MAX).toBe(5);
        expect(clampGridSplitSize(0)).toBe(1);
        expect(clampGridSplitSize(9)).toBe(5);
        expect(clampGridSplitSize(Number.NaN)).toBe(2);

        expect(isValidGridSplit({ rows: 1, columns: 1 })).toBe(false);
        expect(isValidGridSplit({ rows: 1, columns: 2 })).toBe(true);
        expect(isValidGridSplit({ rows: 3, columns: 3 })).toBe(true);
    });

    test("buildUniformGridSplitParams 生成均匀切分分割线", () => {
        expect(buildUniformGridSplitParams({ rows: 2, columns: 3 })).toEqual({
            horizontalLines: [0.5],
            verticalLines: [1 / 3, 2 / 3],
        });
    });

    test("layoutGridSplitCells 按每列最大宽度与每行最大高度整齐排布且不重叠", () => {
        const positions = layoutGridSplitCells(
            { x: 100, y: 50 },
            [
                { row: 0, column: 0, width: 200, height: 120 },
                { row: 0, column: 1, width: 260, height: 150 },
                { row: 1, column: 0, width: 240, height: 180 },
                { row: 1, column: 1, width: 220, height: 160 },
            ],
        );
        // 第 0 列最大宽 240，第 0 行最大高 150
        expect(positions).toEqual([
            { x: 100, y: 50 },
            { x: 100 + 240 + CANVAS_GRID_SPLIT_GAP, y: 50 },
            { x: 100, y: 50 + 150 + CANVAS_GRID_SPLIT_GAP },
            { x: 100 + 240 + CANVAS_GRID_SPLIT_GAP, y: 50 + 150 + CANVAS_GRID_SPLIT_GAP },
        ]);
    });
});
