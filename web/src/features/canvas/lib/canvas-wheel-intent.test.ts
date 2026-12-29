import { describe, expect, test } from "vitest";

import { createCanvasWheelIntent } from "./canvas-wheel-intent";

describe("画布滚轮意图仲裁（160ms 悬停冷静期 + 180ms 手势锁）", () => {
    test("指针刚划过可滚动节点不足 160ms 不劫持画布滚轮；静止停满 160ms 后归内部滚动", () => {
        const intent = createCanvasWheelIntent<string>();
        const point = { clientX: 200, clientY: 200 };

        // t=0 移入节点，t=80 (<160ms) 发起滚轮 → 仍归画布
        intent.move("text-node-1", point, 0);
        expect(intent.resolve("text-node-1", point, 80, false)).toBe("canvas");

        // 连续惯性尾巴 (<180ms) 继续归画布，绝不被半路劫持
        expect(intent.resolve("text-node-1", point, 180, false)).toBe("canvas");
        expect(intent.resolve("text-node-1", point, 260, false)).toBe("canvas");

        // 停顿超过 180ms 手势结束，且指针已在节点内静止超过 160ms → 新手势归节点内部滚动
        expect(intent.resolve("text-node-1", point, 460, false)).toBe("scroll");

        // 同一次滚动手势内微小抖动（<=6px）不打断内部滚动
        expect(intent.resolve("text-node-1", { clientX: 203, clientY: 202 }, 520, false)).toBe("scroll");

        // forceCanvas（双指捏合 / Ctrl+滚轮 / 横向滑动）强制交还画布
        expect(intent.resolve("text-node-1", point, 540, true)).toBe("canvas");
    });

    test("指针在节点内大幅移动超过 6px 会重新计时 160ms 悬停冷静期", () => {
        const intent = createCanvasWheelIntent<string>();
        intent.move("text-node-1", { clientX: 100, clientY: 100 }, 0);
        // t=150 大幅移动 30px → 重新计时
        intent.move("text-node-1", { clientX: 130, clientY: 100 }, 150);
        expect(intent.resolve("text-node-1", { clientX: 130, clientY: 100 }, 240, false)).toBe("canvas");
        // 等待手势空闲且满 160ms 后允许滚动
        expect(intent.resolve("text-node-1", { clientX: 130, clientY: 100 }, 450, false)).toBe("scroll");
    });
});
