// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { setActiveUserScope } from "@/shared/lib/user-scope";
import {
    clearCanvasVideoTimeCache,
    readCanvasVideoTime,
    releaseVideoElementDecoder,
    rememberCanvasVideoTime,
} from "./canvas-video-playback-memory";

describe("canvas-video-playback-memory 播放进度记忆与解码器硬释放 (M1)", () => {
    beforeEach(() => {
        setActiveUserScope("user-a");
        clearCanvasVideoTimeCache();
    });

    afterEach(() => {
        clearCanvasVideoTimeCache();
        vi.restoreAllMocks();
    });

    test("按 nodeId 与 sourceKey 读写播放进度，并在 0/非法值时清理旧记录", () => {
        expect(readCanvasVideoTime("v-1", "res:1")).toBe(0);
        rememberCanvasVideoTime("v-1", "res:1", 12.5);
        expect(readCanvasVideoTime("v-1", "res:1")).toBe(12.5);

        // 非有限数值忽略不覆盖
        rememberCanvasVideoTime("v-1", "res:1", Number.NaN);
        expect(readCanvasVideoTime("v-1", "res:1")).toBe(12.5);

        // 0 或负数视作归零并移除条目
        rememberCanvasVideoTime("v-1", "res:1", 0);
        expect(readCanvasVideoTime("v-1", "res:1")).toBe(0);
    });

    test("严格执行 128 条 LRU 上限，读取命中会刷新淘汰顺序", () => {
        for (let i = 0; i < 128; i += 1) {
            rememberCanvasVideoTime(`node-${i}`, "src", i + 1);
        }
        // 读取 node-0 刷新其最近使用顺序，使 node-1 成为最久未使用项
        expect(readCanvasVideoTime("node-0", "src")).toBe(1);

        // 写入第 129 条应淘汰 node-1，保留 node-0 与新写入条目
        rememberCanvasVideoTime("node-128", "src", 129);
        expect(readCanvasVideoTime("node-1", "src")).toBe(0);
        expect(readCanvasVideoTime("node-0", "src")).toBe(1);
        expect(readCanvasVideoTime("node-128", "src")).toBe(129);
    });

    test("按 userScope 隔离播放进度，且 clearCanvasVideoTimeCache 会清空全部账号缓存", () => {
        setActiveUserScope("user-a");
        rememberCanvasVideoTime("v-1", "res:same", 8.2);
        expect(readCanvasVideoTime("v-1", "res:same")).toBe(8.2);

        setActiveUserScope("user-b");
        expect(readCanvasVideoTime("v-1", "res:same")).toBe(0);
        rememberCanvasVideoTime("v-1", "res:same", 20.4);
        expect(readCanvasVideoTime("v-1", "res:same")).toBe(20.4);

        clearCanvasVideoTimeCache();
        expect(readCanvasVideoTime("v-1", "res:same")).toBe(0);
        setActiveUserScope("user-a");
        expect(readCanvasVideoTime("v-1", "res:same")).toBe(0);
    });

    test("releaseVideoElementDecoder 顺序执行 pause / removeAttribute('src') / load 并对 null 及异常容错", () => {
        expect(() => releaseVideoElementDecoder(null)).not.toThrow();

        const order: string[] = [];
        const mockVideo = {
            pause: vi.fn(() => {
                order.push("pause");
            }),
            removeAttribute: vi.fn((attr: string) => {
                order.push(`removeAttribute:${attr}`);
            }),
            load: vi.fn(() => {
                order.push("load");
            }),
        } as unknown as HTMLVideoElement;

        releaseVideoElementDecoder(mockVideo);
        expect(order).toEqual(["pause", "removeAttribute:src", "load"]);

        // jsdom 未实现 pause/load 抛异常时不中断后续步骤
        const throwingVideo = {
            pause: vi.fn(() => {
                throw new Error("Not implemented");
            }),
            removeAttribute: vi.fn(),
            load: vi.fn(() => {
                throw new Error("Not implemented");
            }),
        } as unknown as HTMLVideoElement;
        expect(() => releaseVideoElementDecoder(throwingVideo)).not.toThrow();
        expect(throwingVideo.removeAttribute).toHaveBeenCalledWith("src");
    });
});
