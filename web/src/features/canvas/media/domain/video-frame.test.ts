import { expect, test } from "vitest";
import { formatVideoFrameTime, normalizeVideoFrameTimes, planVideoFrameExtraction, planVideoFrameGridLayout, resolveVideoFramePositionTime } from "./video-frame";

test("时间点规划收敛边界、去重排序并拒绝非法输入", () => {
    expect(normalizeVideoFrameTimes([3000, -1, 999, 1500, 1500.4, Number.NaN], 2000)).toEqual([999, 1500, 1999]);
    expect(normalizeVideoFrameTimes([0], 0)).toEqual([]);
    expect(planVideoFrameExtraction([3000, 0, 1500, 3000], { durationMs: 4000 })).toEqual([0, 1500, 3000]);
    expect(planVideoFrameExtraction([100, 50, 50.4])).toEqual([50, 100]);
    expect(() => planVideoFrameExtraction([], { durationMs: 4000 })).toThrow("至少选择");
    expect(() => planVideoFrameExtraction([-1], { durationMs: 4000 })).toThrow("非负");
    expect(() => planVideoFrameExtraction([Number.NaN], { durationMs: 4000 })).toThrow("非负");
    expect(() => planVideoFrameExtraction([1000], { durationMs: 0 })).toThrow("时长");
    expect(() => planVideoFrameExtraction([0, 1000, 2000], { durationMs: 4000, maxFrames: 2 })).toThrow("最多提取 2 帧");
});

test("首帧/尾帧/当前帧统一时间解析并校验当前位置", () => {
    expect(resolveVideoFramePositionTime("first", undefined, 5000)).toBe(0);
    expect(resolveVideoFramePositionTime("last", undefined, 5000)).toBe(4999);
    expect(resolveVideoFramePositionTime("current", 1200.4, 5000)).toBe(1200);
    expect(resolveVideoFramePositionTime("current", 9999, 5000)).toBe(4999);
    expect(() => resolveVideoFramePositionTime("current", undefined, 5000)).toThrow("播放位置");
    expect(() => resolveVideoFramePositionTime("first", undefined, 0)).toThrow("时长");
    expect(formatVideoFrameTime(65_432)).toBe("01:05.432");
    expect(formatVideoFrameTime(3_665_432)).toBe("1:01:05.432");
});

test("多帧节点三列网格布局保持比例并在源节点右侧排列", () => {
    const layouts = planVideoFrameGridLayout({ position: { x: 10, y: 20 }, width: 200, height: 100 }, [
        { width: 1000, height: 500 },
        { width: 500, height: 1000 },
    ]);
    expect(layouts).toHaveLength(2);
    expect(layouts[0].width).toBe(420);
    expect(layouts[0].height).toBe(210);
    expect(layouts[0].position.x).toBe(10 + 200 + 96 + (420 - 420) / 2);
    expect(layouts[1].position.x).toBe(10 + 200 + 96 + 420 + 24 + (420 - 210) / 2);
    expect(layouts[1].position.y).toBe(20);
});
