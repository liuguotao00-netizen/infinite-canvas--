// @vitest-environment jsdom
import { describe, expect, test, vi } from "vitest";

import { releaseMediaElementDecoder } from "./media-decoder";

describe("releaseMediaElementDecoder 全局唯一媒体解码器硬释放原语", () => {
    test("顺序执行 pause / removeAttribute('src') / load 并对 null 及异常容错", () => {
        expect(() => releaseMediaElementDecoder(null)).not.toThrow();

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

        releaseMediaElementDecoder(mockVideo);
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
        expect(() => releaseMediaElementDecoder(throwingVideo)).not.toThrow();
        expect(throwingVideo.removeAttribute).toHaveBeenCalledWith("src");
    });
});
