// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { StrictMode, createRef } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    useResourceAccessUrl: vi.fn((_storageKey?: string | null, fallback = "", _options?: { fallbackWhileLoading?: boolean }) => fallback),
    releaseMediaElementDecoder: vi.fn(),
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (storageKey?: string | null, fallback = "", options?: { fallbackWhileLoading?: boolean }) =>
        mocks.useResourceAccessUrl(storageKey, fallback, options),
}));

vi.mock("@/shared/lib/media-decoder", async () => {
    const actual = await vi.importActual<typeof import("@/shared/lib/media-decoder")>("@/shared/lib/media-decoder");
    return {
        ...actual,
        releaseMediaElementDecoder: (media: HTMLMediaElement | null) => {
            mocks.releaseMediaElementDecoder(media);
            actual.releaseMediaElementDecoder(media);
        },
    };
});

import { ResourceAudio, ResourceVideo, ResourceVideoThumbnail } from "./resource-media";

beforeEach(() => {
    mocks.useResourceAccessUrl.mockReset().mockImplementation((_storageKey?: string | null, fallback = "") => fallback);
    mocks.releaseMediaElementDecoder.mockReset();
});

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

describe("ResourceVideo / ResourceAudio 解码器硬释放与 ref 转发", () => {
    test("ResourceVideo 切源与卸载时调用 releaseMediaElementDecoder，并正确透传 ref", () => {
        const ref = createRef<HTMLVideoElement>();
        const { rerender, unmount } = render(
            <ResourceVideo ref={ref} storageKey="resource:v1" src="/api/resources/v1/file" controls />,
        );

        const video = ref.current;
        expect(video).not.toBeNull();
        expect(video?.getAttribute("src")).toBe("/api/resources/v1/file");
        expect(mocks.releaseMediaElementDecoder).not.toHaveBeenCalled();

        rerender(<ResourceVideo ref={ref} storageKey="resource:v2" src="/api/resources/v2/file" controls />);
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledTimes(1);
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(video);
        expect(video?.getAttribute("src")).toBe("/api/resources/v2/file");

        unmount();
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledTimes(2);
        expect(mocks.releaseMediaElementDecoder).toHaveBeenLastCalledWith(video);
    });

    test("ResourceAudio 卸载时调用 releaseMediaElementDecoder 硬释放", () => {
        const ref = createRef<HTMLAudioElement>();
        const { unmount } = render(<ResourceAudio ref={ref} src="/api/resources/a1/file" controls />);

        const audio = ref.current;
        expect(audio).not.toBeNull();
        expect(audio?.getAttribute("src")).toBe("/api/resources/a1/file");

        unmount();
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledTimes(1);
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(audio);
    });

    test("StrictMode 双挂载、异步签名直链就绪/续期与 resetToken 变更时对称恢复 src 且触发 onAttach/onBeforeRelease", () => {
        let resolved = "";
        mocks.useResourceAccessUrl.mockImplementation((_key, fallback = "", options?: { fallbackWhileLoading?: boolean }) => {
            if (resolved) return resolved;
            return options?.fallbackWhileLoading === false ? "" : fallback;
        });
        const events: string[] = [];
        const ref = createRef<HTMLVideoElement>();

        const { rerender, unmount } = render(
            <StrictMode>
                <ResourceVideo
                    ref={ref}
                    storageKey="resource:strict-v1"
                    src="/api/v1/resources/strict-v1/content"
                    fallbackWhileLoading={false}
                    resetToken="t1"
                    onAttach={(_media, nextSrc) => events.push(`attach:${nextSrc}`)}
                    onBeforeRelease={(media) => events.push(`before-release:${media.getAttribute("src")}`)}
                />
            </StrictMode>,
        );
        const video = ref.current!;
        expect(video).not.toBeNull();
        // 直链加载完成前绝不写入空 src
        expect(video.getAttribute("src")).toBeNull();

        // 异步直链就绪：即便 StrictMode 触发模拟 cleanup，二次挂载必须完整恢复 src
        resolved = "https://signed.example/s1.mp4";
        rerender(
            <StrictMode>
                <ResourceVideo
                    ref={ref}
                    storageKey="resource:strict-v1"
                    src="/api/v1/resources/strict-v1/content"
                    fallbackWhileLoading={false}
                    resetToken="t1"
                    onAttach={(_media, nextSrc) => events.push(`attach:${nextSrc}`)}
                    onBeforeRelease={(media) => events.push(`before-release:${media.getAttribute("src")}`)}
                />
            </StrictMode>,
        );
        expect(video.getAttribute("src")).toBe("https://signed.example/s1.mp4");

        // 签名直链续期或 resetToken 重试：先 onBeforeRelease + 硬释放旧解码器，再挂新 src
        resolved = "https://signed.example/s2.mp4";
        rerender(
            <StrictMode>
                <ResourceVideo
                    ref={ref}
                    storageKey="resource:strict-v1"
                    src="/api/v1/resources/strict-v1/content"
                    fallbackWhileLoading={false}
                    resetToken="t2"
                    onAttach={(_media, nextSrc) => events.push(`attach:${nextSrc}`)}
                    onBeforeRelease={(media) => events.push(`before-release:${media.getAttribute("src")}`)}
                />
            </StrictMode>,
        );
        expect(video.getAttribute("src")).toBe("https://signed.example/s2.mp4");
        expect(events).toContain("before-release:https://signed.example/s1.mp4");
        expect(events).toContain("attach:https://signed.example/s2.mp4");

        unmount();
        expect(video.getAttribute("src")).toBeNull();
        expect(events[events.length - 1]).toBe("before-release:https://signed.example/s2.mp4");
    });

    test("无外部 onBeforeRelease 时，同 storageKey 签名续期自动保留 currentTime 与播放态；切换 storageKey 不误复用旧进度", () => {
        let resolved = "https://signed.example/v1?sig=1";
        mocks.useResourceAccessUrl.mockImplementation(() => resolved);

        const ref = createRef<HTMLVideoElement>();
        const { rerender } = render(
            <ResourceVideo ref={ref} storageKey="resource:same-video" src="/api/resources/same-video/file" controls />,
        );
        const video = ref.current!;
        const playSpy = vi.spyOn(video, "play").mockResolvedValue(undefined);
        Object.defineProperty(video, "duration", { configurable: true, value: 60 });
        Object.defineProperty(video, "paused", { configurable: true, get: () => false });
        Object.defineProperty(video, "ended", { configurable: true, get: () => false });
        video.currentTime = 18.5;

        // 同 storageKey 签名直链续期 -> 释放旧解码器并重载新签名 URL
        resolved = "https://signed.example/v1?sig=2";
        rerender(<ResourceVideo ref={ref} storageKey="resource:same-video" src="/api/resources/same-video/file" controls />);
        expect(video.getAttribute("src")).toBe("https://signed.example/v1?sig=2");

        // 模拟新签名直链加载完成元数据：应自动恢复到 18.5s 并继续播放
        video.currentTime = 0;
        fireEvent.loadedMetadata(video);
        expect(video.currentTime).toBeCloseTo(18.5, 2);
        expect(playSpy).toHaveBeenCalledTimes(1);

        // 切换到另一个不同 storageKey 的视频：绝不沿用上一视频进度或自动播放
        playSpy.mockClear();
        resolved = "https://signed.example/v2?sig=1";
        rerender(<ResourceVideo ref={ref} storageKey="resource:other-video" src="/api/resources/other-video/file" controls />);
        video.currentTime = 0;
        fireEvent.loadedMetadata(video);
        expect(video.currentTime).toBe(0);
        expect(playSpy).not.toHaveBeenCalled();
    });
});

describe("ResourceVideoThumbnail 轻量首帧截帧转静图并硬释放解码器", () => {
    test("同源视频首帧就绪后绘制到 canvas 转为静态 img，并立即硬释放 video 解码器", () => {
        const drawImage = vi.fn();
        const originalCreateElement = document.createElement.bind(document);
        vi.spyOn(document, "createElement").mockImplementation(((tagName: string, options?: ElementCreationOptions) => {
            const element = originalCreateElement(tagName, options);
            if (tagName.toLowerCase() === "canvas") {
                const canvas = element as HTMLCanvasElement;
                Object.defineProperty(canvas, "getContext", {
                    configurable: true,
                    value: () => ({ drawImage }),
                });
                Object.defineProperty(canvas, "toDataURL", {
                    configurable: true,
                    value: () => "data:image/jpeg;base64,FRAME_OK",
                });
            }
            return element;
        }) as typeof document.createElement);

        const onLoad = vi.fn();
        const { container } = render(
            <ResourceVideoThumbnail src="/api/resources/vid-1/file" alt="测试视频" onLoad={onLoad} />,
        );
        const video = container.querySelector("video")!;
        expect(video).not.toBeNull();
        Object.defineProperty(video, "videoWidth", { configurable: true, value: 1280 });
        Object.defineProperty(video, "videoHeight", { configurable: true, value: 720 });

        fireEvent.loadedData(video);

        expect(drawImage).toHaveBeenCalledTimes(1);
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(video);
        expect(onLoad).toHaveBeenCalledTimes(1);
        expect(container.querySelector("video")).toBeNull();
        const img = screen.getByRole("img", { name: "测试视频" });
        expect(img.getAttribute("src")).toBe("data:image/jpeg;base64,FRAME_OK");
    });

    test("跨域视频首试 crossOrigin=anonymous 失败后自动降级为普通预览并在卸载时硬释放", () => {
        const onError = vi.fn();
        const { container, unmount } = render(
            <ResourceVideoThumbnail src="https://cdn.other-domain.example/demo.mp4" alt="跨域视频" onError={onError} />,
        );
        const video = container.querySelector("video")!;
        expect(video.getAttribute("crossorigin")).toBe("anonymous");

        fireEvent.error(video);
        expect(onError).not.toHaveBeenCalled();
        expect(video.getAttribute("crossorigin")).toBeNull();
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(video);

        fireEvent.error(video);
        expect(onError).toHaveBeenCalledTimes(1);

        unmount();
        expect(mocks.releaseMediaElementDecoder).toHaveBeenLastCalledWith(video);
    });
});
