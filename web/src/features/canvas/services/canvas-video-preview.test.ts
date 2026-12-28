// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { setActiveUserScope } from "@/shared/lib/user-scope";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { readCanvasVideoTime, rememberCanvasVideoTime } from "@/features/canvas/lib/canvas-video-playback-memory";
import { clearCanvasVideoPreviewCache, hydrateCanvasVideoPreview, peekCanvasVideoPreview } from "./canvas-video-preview";

const dummyNode: CanvasNodeData = {
    id: "v-1",
    type: CanvasNodeType.Video,
    title: "视频",
    position: { x: 0, y: 0 },
    width: 320,
    height: 180,
};

function stubVideoAndCanvasElements() {
    const videoTriggers: Array<{ src: string; fireLoaded: () => void; fireError: () => void }> = [];
    const originalCreateElement = document.createElement.bind(document);
    vi.spyOn(document, "createElement").mockImplementation(((tagName: string) => {
        if (tagName === "video") {
            const listeners = new Map<string, Array<() => void>>();
            const video = {
                crossOrigin: "",
                muted: false,
                playsInline: false,
                preload: "",
                src: "",
                videoWidth: 160,
                videoHeight: 90,
                addEventListener: (event: string, cb: () => void) => {
                    listeners.set(event, [...(listeners.get(event) || []), cb]);
                },
                removeEventListener: (event: string, cb: () => void) => {
                    listeners.set(event, (listeners.get(event) || []).filter((fn) => fn !== cb));
                },
                removeAttribute: vi.fn((attr: string) => {
                    if (attr === "src") video.src = "";
                }),
                load: vi.fn(() => {
                    if (!video.src) return;
                    videoTriggers.push({
                        src: video.src,
                        fireLoaded: () => {
                            (listeners.get("loadeddata") || []).forEach((fn) => fn());
                        },
                        fireError: () => {
                            (listeners.get("error") || []).forEach((fn) => fn());
                        },
                    });
                }),
            };
            return video as unknown as HTMLVideoElement;
        }
        if (tagName === "canvas") {
            return {
                width: 0,
                height: 0,
                getContext: () => ({ drawImage: vi.fn() }),
                toBlob: (cb: (blob: Blob | null) => void) => cb(new Blob(["png"], { type: "image/png" })),
            } as unknown as HTMLCanvasElement;
        }
        return originalCreateElement(tagName);
    }) as typeof document.createElement);
    return videoTriggers;
}

describe("hydrateCanvasVideoPreview 跨账号隔离、回收与防 OOM (HIGH-33)", () => {
    const createObjectURL = vi.fn();
    const revokeObjectURL = vi.fn();
    let seq = 0;

    beforeEach(() => {
        seq = 0;
        setActiveUserScope("user-a");
        clearCanvasVideoPreviewCache();
        createObjectURL.mockReset().mockImplementation(() => `blob:preview-${++seq}`);
        revokeObjectURL.mockReset();
        vi.stubGlobal("URL", Object.assign(URL, { createObjectURL, revokeObjectURL }));
    });

    afterEach(() => {
        clearCanvasVideoPreviewCache();
        vi.restoreAllMocks();
    });

    test("pending 抓帧在完成前被 64 条 LRU 淘汰时，完成后立即 revokeObjectURL 而不泄漏", async () => {
        const videoTriggers = stubVideoAndCanvasElements();

        // 发起 65 条视频预览请求：第 1 条在抓帧完成前即被 64 条 LRU 淘汰
        const firstPromise = hydrateCanvasVideoPreview(dummyNode, "https://cdn.example/video-0.mp4");
        for (let i = 1; i <= 64; i++) {
            void hydrateCanvasVideoPreview(dummyNode, `https://cdn.example/video-${i}.mp4`);
        }

        // 此时才让被淘汰的第 1 条完成 loadeddata
        videoTriggers[0]?.fireLoaded();
        const firstResult = await firstPromise;
        expect(firstResult).toBeNull();
        expect(createObjectURL).toHaveBeenCalledTimes(1);
        expect(revokeObjectURL).toHaveBeenCalledWith("blob:preview-1");
    });

    test("缓存 key 按 userScope 前缀隔离，不同账号不会复用彼此的视频封面缓存", async () => {
        const videoTriggers = stubVideoAndCanvasElements();
        const url = "https://cdn.example/shared-video.mp4";

        setActiveUserScope("user-a");
        const pA = hydrateCanvasVideoPreview(dummyNode, url);
        videoTriggers[0]?.fireLoaded();
        const coverA = await pA;
        expect(coverA).toBe("blob:preview-1");

        // 同账号命中缓存，不再新建 <video> 抓帧
        const coverA2 = await hydrateCanvasVideoPreview(dummyNode, url);
        expect(coverA2).toBe("blob:preview-1");
        expect(videoTriggers).toHaveLength(1);

        // 切换账号后即使 URL 相同也不能命中旧账号缓存
        setActiveUserScope("user-b");
        const pB = hydrateCanvasVideoPreview(dummyNode, url);
        expect(videoTriggers).toHaveLength(2);
        videoTriggers[1]?.fireLoaded();
        const coverB = await pB;
        expect(coverB).toBe("blob:preview-2");
    });

    test("登出/切号回收钩子清空全部 64 条缓存并逐一 revokeObjectURL，同时丢弃在途旧抓帧", async () => {
        const videoTriggers = stubVideoAndCanvasElements();

        const settledPromises: Array<Promise<string | null>> = [];
        for (let i = 0; i < 64; i += 1) {
            settledPromises.push(hydrateCanvasVideoPreview(dummyNode, `https://cdn.example/v-${i}.mp4`));
        }
        // 前 63 条先完成，第 64 条保持在途
        for (let i = 0; i < 63; i += 1) {
            videoTriggers[i]?.fireLoaded();
        }
        await Promise.all(settledPromises.slice(0, 63));
        expect(createObjectURL).toHaveBeenCalledTimes(63);

        // 登出/切号立即回收全部已缓存的 63 条 Blob URL
        clearCanvasVideoPreviewCache();
        expect(revokeObjectURL).toHaveBeenCalledTimes(63);

        // 第 64 条在途旧抓帧随后完成，必须立刻 revoke 且返回 null
        videoTriggers[63]?.fireLoaded();
        expect(await settledPromises[63]).toBeNull();
        expect(revokeObjectURL).toHaveBeenCalledWith("blob:preview-64");
    });

    test("视频首帧加载失败直接返回 null，严禁无上限整包下载视频回退", async () => {
        const videoTriggers = stubVideoAndCanvasElements();
        const fetchSpy = vi.fn();
        vi.stubGlobal("fetch", fetchSpy);

        const promise = hydrateCanvasVideoPreview(dummyNode, "https://cdn.example/broken-huge.mp4");
        videoTriggers[0]?.fireError();
        const result = await promise;

        expect(result).toBeNull();
        expect(fetchSpy).not.toHaveBeenCalled();
        expect(createObjectURL).not.toHaveBeenCalled();
    });

    test("peekCanvasVideoPreview 同步读取当前账号已缓存的封面，未命中或切号返回 undefined", async () => {
        const videoTriggers = stubVideoAndCanvasElements();
        const url = "https://cdn.example/peek-video.mp4";
        expect(peekCanvasVideoPreview(url)).toBeUndefined();

        const promise = hydrateCanvasVideoPreview(dummyNode, url);
        videoTriggers[0]?.fireLoaded();
        expect(await promise).toBe("blob:preview-1");
        expect(peekCanvasVideoPreview(url)).toBe("blob:preview-1");

        setActiveUserScope("user-b");
        expect(peekCanvasVideoPreview(url)).toBeUndefined();
    });

    test("clearCanvasVideoPreviewCache 联动清空播放进度记忆表", () => {
        rememberCanvasVideoTime("v-1", "res:1", 18.5);
        expect(readCanvasVideoTime("v-1", "res:1")).toBe(18.5);

        clearCanvasVideoPreviewCache();
        expect(readCanvasVideoTime("v-1", "res:1")).toBe(0);
    });
});
