// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import {
    VIDEO_HOVER_DEADLINE_MS,
    VIDEO_HOVER_DELAY_MS,
    VIDEO_HOVER_PREVIEW_MS,
    bindCanvasVideoHoverPreview,
    stopCanvasVideoHoverPreview,
} from "./canvas-video-hover-preview";

function dispatchPointer(
    target: HTMLElement,
    type: "pointerenter" | "pointerleave" | "pointercancel" | "pointerdown",
    init: { pointerType?: string; buttons?: number } = {},
) {
    const event = new MouseEvent(type, { bubbles: true, cancelable: true, buttons: init.buttons ?? 0 });
    Object.defineProperty(event, "pointerType", { value: init.pointerType ?? "mouse" });
    target.dispatchEvent(event);
}

type MockIntersectionCallback = (entries: Array<{ isIntersecting: boolean }>) => void;

describe("lib/canvas-video-hover-preview", () => {
    let pauseSpy: ReturnType<typeof vi.spyOn>;
    let loadSpy: ReturnType<typeof vi.spyOn>;
    let playSpy: ReturnType<typeof vi.spyOn>;
    let reducedMotionMatches = false;
    let intersectionCallbacks: MockIntersectionCallback[] = [];
    const originalMatchMedia = window.matchMedia;
    const originalIntersectionObserver = globalThis.IntersectionObserver;

    beforeEach(() => {
        vi.useFakeTimers();
        document.body.innerHTML = "";
        reducedMotionMatches = false;
        intersectionCallbacks = [];

        pauseSpy = vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => undefined);
        loadSpy = vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => undefined);
        playSpy = vi.spyOn(HTMLMediaElement.prototype, "play").mockImplementation(() => Promise.resolve());

        Object.defineProperty(window, "matchMedia", {
            configurable: true,
            writable: true,
            value: vi.fn().mockImplementation((query: string) => ({
                matches: query.includes("prefers-reduced-motion") ? reducedMotionMatches : false,
                media: query,
                onchange: null,
                addEventListener: vi.fn(),
                removeEventListener: vi.fn(),
                addListener: vi.fn(),
                removeListener: vi.fn(),
                dispatchEvent: vi.fn(),
            })),
        });

        class MockIntersectionObserver {
            constructor(callback: MockIntersectionCallback) {
                intersectionCallbacks.push(callback);
            }
            observe() {}
            disconnect() {}
            unobserve() {}
            takeRecords() {
                return [];
            }
        }
        Object.defineProperty(globalThis, "IntersectionObserver", {
            configurable: true,
            writable: true,
            value: MockIntersectionObserver,
        });

        Object.defineProperty(document, "hidden", { configurable: true, value: false });
    });

    afterEach(() => {
        stopCanvasVideoHoverPreview();
        vi.useRealTimers();
        pauseSpy.mockRestore();
        loadSpy.mockRestore();
        playSpy.mockRestore();
        Object.defineProperty(window, "matchMedia", { configurable: true, writable: true, value: originalMatchMedia });
        Object.defineProperty(globalThis, "IntersectionObserver", {
            configurable: true,
            writable: true,
            value: originalIntersectionObserver,
        });
        Object.defineProperty(document, "hidden", { configurable: true, value: false });
        document.body.innerHTML = "";
    });

    async function flushMicrotasks() {
        for (let index = 0; index < 4; index += 1) {
            await Promise.resolve();
        }
    }

    test("350ms 延迟触发前离开不加载视频；满 350ms 后挂载静音悬停 video 并正确设置属性", async () => {
        const container = document.createElement("div");
        document.body.appendChild(container);
        const resolveSource = vi.fn(async () => "https://cdn.example/clip.mp4");
        const unbind = bindCanvasVideoHoverPreview(container, { resolveSource });

        // 提前离开：不请求播放地址，不挂载 video
        dispatchPointer(container, "pointerenter");
        vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS - 50);
        dispatchPointer(container, "pointerleave");
        vi.advanceTimersByTime(100);
        await flushMicrotasks();
        expect(resolveSource).not.toHaveBeenCalled();
        expect(container.querySelector("video")).toBeNull();

        // 悬停满 350ms
        dispatchPointer(container, "pointerenter");
        vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
        await flushMicrotasks();

        expect(resolveSource).toHaveBeenCalledTimes(1);
        const video = container.querySelector<HTMLVideoElement>('video[data-canvas-hover-preview="true"]');
        expect(video).not.toBeNull();
        expect(video?.muted).toBe(true);
        expect(video?.playsInline).toBe(true);
        expect(video?.preload).toBe("metadata");
        expect(video?.style.pointerEvents).toBe("none");
        expect(video?.style.zIndex).toBe("5");
        expect(video?.getAttribute("src")).toBe("https://cdn.example/clip.mp4");
        expect(playSpy).toHaveBeenCalledTimes(1);

        unbind();
        expect(container.querySelector("video")).toBeNull();
        expect(pauseSpy).toHaveBeenCalled();
        expect(loadSpy).toHaveBeenCalled();
    });

    test("达 3.0s（timeupdate 与 playing 定时器双保险）及 8s 兜底 deadline 自动硬释放解码器", async () => {
        const container = document.createElement("div");
        document.body.appendChild(container);
        const unbind = bindCanvasVideoHoverPreview(container, {
            resolveSource: () => "https://cdn.example/a.mp4",
        });

        // 路径 A：timeupdate >= 3s 触发停止
        dispatchPointer(container, "pointerenter");
        vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
        await flushMicrotasks();
        const videoA = container.querySelector<HTMLVideoElement>("video")!;
        expect(videoA).not.toBeNull();
        const removeAttrSpyA = vi.spyOn(videoA, "removeAttribute");
        Object.defineProperty(videoA, "currentTime", { configurable: true, value: 3.05 });
        videoA.dispatchEvent(new Event("timeupdate"));
        expect(container.querySelector("video")).toBeNull();
        expect(removeAttrSpyA).toHaveBeenCalledWith("src");

        // 路径 B：playing 后 3000ms timer 触发停止
        dispatchPointer(container, "pointerenter");
        vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
        await flushMicrotasks();
        const videoB = container.querySelector<HTMLVideoElement>("video")!;
        videoB.dispatchEvent(new Event("playing"));
        vi.advanceTimersByTime(VIDEO_HOVER_PREVIEW_MS - 1);
        expect(container.querySelector("video")).not.toBeNull();
        vi.advanceTimersByTime(1);
        expect(container.querySelector("video")).toBeNull();

        // 路径 C：一直未触发 playing（网络卡顿），8s 兜底 deadline 自动清理
        dispatchPointer(container, "pointerenter");
        vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
        await flushMicrotasks();
        expect(container.querySelector("video")).not.toBeNull();
        vi.advanceTimersByTime(VIDEO_HOVER_DEADLINE_MS - VIDEO_HOVER_DELAY_MS);
        expect(container.querySelector("video")).toBeNull();

        unbind();
    });

    test("存在主槽位 video（含暂停态）或播放中 audio 时，启动前与 350ms 到期后均严格抑制", async () => {
        const container = document.createElement("div");
        document.body.appendChild(container);
        const resolveSource = vi.fn(() => "https://cdn.example/b.mp4");
        const unbind = bindCanvasVideoHoverPreview(container, { resolveSource });

        // 1) 主槽位已挂载（暂停态）video -> 启动前直接抑制
        const mainVideo = document.createElement("video");
        Object.defineProperty(mainVideo, "paused", { configurable: true, value: true });
        document.body.appendChild(mainVideo);
        dispatchPointer(container, "pointerenter");
        vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
        await flushMicrotasks();
        expect(resolveSource).not.toHaveBeenCalled();
        mainVideo.remove();

        // 2) 进入时无主视频，但在 350ms 等待期间挂载了主视频 -> 到期后抑制
        dispatchPointer(container, "pointerenter");
        vi.advanceTimersByTime(150);
        const lateMainVideo = document.createElement("video");
        document.body.appendChild(lateMainVideo);
        vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
        await flushMicrotasks();
        expect(resolveSource).not.toHaveBeenCalled();
        lateMainVideo.remove();

        // 3) 站内存在播放中的 audio -> 抑制
        const audio = document.createElement("audio");
        Object.defineProperty(audio, "paused", { configurable: true, value: false });
        Object.defineProperty(audio, "ended", { configurable: true, value: false });
        document.body.appendChild(audio);
        dispatchPointer(container, "pointerenter");
        vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
        await flushMicrotasks();
        expect(resolveSource).not.toHaveBeenCalled();
        audio.remove();

        unbind();
    });

    test("非鼠标指针、按下按键、隐藏标签页、reduced-motion、canStart=false、拖拽/交互态均抑制", async () => {
        const viewport = document.createElement("div");
        viewport.setAttribute("data-canvas-viewport", "true");
        const container = document.createElement("div");
        viewport.appendChild(container);
        document.body.appendChild(viewport);

        let allowed = true;
        const resolveSource = vi.fn(() => "https://cdn.example/c.mp4");
        const unbind = bindCanvasVideoHoverPreview(container, {
            resolveSource,
            canStart: () => allowed,
        });

        // touch / pen / buttons !== 0
        dispatchPointer(container, "pointerenter", { pointerType: "touch" });
        dispatchPointer(container, "pointerenter", { pointerType: "pen" });
        dispatchPointer(container, "pointerenter", { pointerType: "mouse", buttons: 1 });

        // document.hidden
        Object.defineProperty(document, "hidden", { configurable: true, value: true });
        dispatchPointer(container, "pointerenter");
        Object.defineProperty(document, "hidden", { configurable: true, value: false });

        // prefers-reduced-motion
        reducedMotionMatches = true;
        dispatchPointer(container, "pointerenter");
        reducedMotionMatches = false;

        // canStart === false
        allowed = false;
        dispatchPointer(container, "pointerenter");
        allowed = true;

        // 视口交互与节点拖拽
        viewport.setAttribute("data-canvas-viewport-interacting", "true");
        dispatchPointer(container, "pointerenter");
        viewport.removeAttribute("data-canvas-viewport-interacting");

        viewport.setAttribute("data-canvas-node-dragging", "true");
        dispatchPointer(container, "pointerenter");
        viewport.removeAttribute("data-canvas-node-dragging");

        vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
        await flushMicrotasks();
        expect(resolveSource).not.toHaveBeenCalled();

        unbind();
    });

    test("滚轮、按键、离屏、属性变更、其他媒体播放及显式 stopCanvasVideoHoverPreview 均立即中断释放", async () => {
        const viewport = document.createElement("div");
        viewport.setAttribute("data-canvas-viewport", "true");
        const container = document.createElement("div");
        viewport.appendChild(container);
        document.body.appendChild(viewport);

        const unbind = bindCanvasVideoHoverPreview(container, {
            resolveSource: () => "https://cdn.example/d.mp4",
        });

        const startPreview = async () => {
            dispatchPointer(container, "pointerenter");
            vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
            await flushMicrotasks();
            expect(container.querySelector("video")).not.toBeNull();
        };

        await startPreview();
        window.dispatchEvent(new Event("wheel"));
        expect(container.querySelector("video")).toBeNull();

        await startPreview();
        window.dispatchEvent(new KeyboardEvent("keydown", { key: "Space" }));
        expect(container.querySelector("video")).toBeNull();

        await startPreview();
        window.dispatchEvent(new Event("blur"));
        expect(container.querySelector("video")).toBeNull();

        await startPreview();
        intersectionCallbacks.at(-1)?.([{ isIntersecting: false }]);
        expect(container.querySelector("video")).toBeNull();

        await startPreview();
        viewport.setAttribute("data-canvas-viewport-interacting", "true");
        await flushMicrotasks();
        expect(container.querySelector("video")).toBeNull();
        viewport.removeAttribute("data-canvas-viewport-interacting");

        await startPreview();
        const externalAudio = document.createElement("audio");
        document.body.appendChild(externalAudio);
        externalAudio.dispatchEvent(new Event("play"));
        expect(container.querySelector("video")).toBeNull();
        externalAudio.remove();

        await startPreview();
        stopCanvasVideoHoverPreview();
        expect(container.querySelector("video")).toBeNull();

        unbind();
    });

    test("单解码器租约：悬停切至新节点时立即释放旧节点悬停视频", async () => {
        const nodeA = document.createElement("div");
        const nodeB = document.createElement("div");
        document.body.append(nodeA, nodeB);

        const unbindA = bindCanvasVideoHoverPreview(nodeA, { resolveSource: () => "https://cdn.example/a.mp4" });
        const unbindB = bindCanvasVideoHoverPreview(nodeB, { resolveSource: () => "https://cdn.example/b.mp4" });

        dispatchPointer(nodeA, "pointerenter");
        vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
        await flushMicrotasks();
        expect(nodeA.querySelector("video")).not.toBeNull();

        dispatchPointer(nodeB, "pointerenter");
        expect(nodeA.querySelector("video")).toBeNull();

        vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
        await flushMicrotasks();
        expect(nodeB.querySelector("video")).not.toBeNull();
        expect(document.querySelectorAll("video")).toHaveLength(1);

        unbindA();
        unbindB();
    });
});
