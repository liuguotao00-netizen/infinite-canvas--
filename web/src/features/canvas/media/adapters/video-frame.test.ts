// @vitest-environment jsdom
import { afterEach, describe, expect, test, vi } from "vitest";

import { captureVideoFrameBlobs } from "./video-frame";

describe("captureVideoFrameBlobs AbortSignal 响应 (W5-05)", () => {
    afterEach(() => {
        vi.restoreAllMocks();
    });

    test("等待视频加载期间触发 AbortSignal 立即中止并清理 video 元素，不等待 20s 超时", async () => {
        const removeAttribute = vi.fn();
        const pause = vi.fn();
        const load = vi.fn();
        const removeEventListener = vi.fn();
        const originalCreateElement = document.createElement.bind(document);
        vi.spyOn(document, "createElement").mockImplementation(((tagName: string) => {
            if (tagName === "video") {
                return {
                    crossOrigin: "",
                    muted: false,
                    playsInline: false,
                    preload: "",
                    src: "",
                    duration: 10,
                    videoWidth: 1280,
                    videoHeight: 720,
                    addEventListener: vi.fn(),
                    removeEventListener,
                    removeAttribute,
                    pause,
                    load,
                } as unknown as HTMLVideoElement;
            }
            return originalCreateElement(tagName);
        }) as typeof document.createElement);

        const controller = new AbortController();
        const startedAt = Date.now();
        const pending = captureVideoFrameBlobs("https://cdn.example/clip.mp4", { timesMs: [500] }, controller.signal);
        controller.abort(new DOMException("用户取消", "AbortError"));

        await expect(pending).rejects.toThrow(/取消|Abort/i);
        expect(Date.now() - startedAt).toBeLessThan(1000);
        expect(pause).toHaveBeenCalled();
        expect(removeAttribute).toHaveBeenCalledWith("src");
        expect(removeEventListener).toHaveBeenCalledWith("loadedmetadata", expect.any(Function));
    });
});
