import { afterEach, describe, expect, test, vi } from "vitest";

import {
    persistCanvasAgentCameraFollow,
    readCanvasAgentCameraFollow,
    subscribeCanvasAgentCameraFollow,
} from "@/features/canvas/lib/canvas-agent-camera-follow";

afterEach(() => {
    window.localStorage.clear();
    vi.restoreAllMocks();
});

describe("canvas-agent-camera-follow", () => {
    test("默认开启，写入 false/true 后持久化并正确读取", () => {
        expect(readCanvasAgentCameraFollow()).toBe(true);

        persistCanvasAgentCameraFollow(false);
        expect(readCanvasAgentCameraFollow()).toBe(false);

        persistCanvasAgentCameraFollow(true);
        expect(readCanvasAgentCameraFollow()).toBe(true);
    });

    test("订阅方同步接收同页切换与跨标签页 storage 变更", () => {
        const listener = vi.fn();
        const unsubscribe = subscribeCanvasAgentCameraFollow(listener);

        persistCanvasAgentCameraFollow(false);
        expect(listener).toHaveBeenCalledTimes(1);

        window.dispatchEvent(new StorageEvent("storage", { key: "canvas-agent-camera-follow:v1", newValue: "1" }));
        expect(listener).toHaveBeenCalledTimes(2);

        // 其他无关 key 不误触
        window.dispatchEvent(new StorageEvent("storage", { key: "unrelated-key", newValue: "x" }));
        expect(listener).toHaveBeenCalledTimes(2);

        unsubscribe();
        persistCanvasAgentCameraFollow(true);
        expect(listener).toHaveBeenCalledTimes(2);
    });

    test("localStorage 读写抛出异常时安全回退且不崩溃", () => {
        vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
            throw new Error("storage blocked");
        });
        vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
            throw new Error("quota exceeded");
        });

        expect(readCanvasAgentCameraFollow()).toBe(true);
        const listener = vi.fn();
        const unsubscribe = subscribeCanvasAgentCameraFollow(listener);
        expect(() => persistCanvasAgentCameraFollow(false)).not.toThrow();
        expect(listener).toHaveBeenCalledTimes(1);
        unsubscribe();
    });
});
