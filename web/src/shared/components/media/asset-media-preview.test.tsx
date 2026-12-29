// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    useResourceAccessUrl: vi.fn((_storageKey?: string | null, fallback = "", _options?: unknown) => fallback),
    releaseMediaElementDecoder: vi.fn(),
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (storageKey?: string | null, fallback = "", options?: unknown) =>
        mocks.useResourceAccessUrl(storageKey, fallback, options),
}));

vi.mock("@/shared/lib/media-decoder", () => ({
    releaseMediaElementDecoder: (media: HTMLMediaElement | null) => mocks.releaseMediaElementDecoder(media),
}));

vi.mock("@/shared/components/media/cached-resource-image", () => ({
    CachedResourceImage: ({
        storageKey,
        src,
        alt,
        onError,
    }: {
        storageKey?: string;
        src?: string;
        alt: string;
        onError?: () => void;
    }) => <img data-testid="cached-cover-img" data-storage-key={storageKey || ""} src={src} alt={alt} onError={onError} />,
}));

import type { VideoAsset } from "@/shared/types/asset";
import { AssetMediaPreview } from "./asset-media-preview";

function makeVideoAsset(overrides?: Partial<VideoAsset>): VideoAsset {
    return {
        id: "asset-v-1",
        kind: "video",
        title: "航拍视频",
        coverUrl: "",
        tags: [],
        createdAt: "2026-12-28T00:00:00Z",
        updatedAt: "2026-12-28T00:00:00Z",
        data: {
            url: "/api/resources/vid-1/file",
            storageKey: "resource:vid-1",
            width: 1280,
            height: 720,
            bytes: 2048,
            mimeType: "video/mp4",
        },
        ...overrides,
    };
}

beforeEach(() => {
    mocks.useResourceAccessUrl.mockReset().mockImplementation((_storageKey?: string | null, fallback = "") => fallback);
    mocks.releaseMediaElementDecoder.mockReset();
});

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

describe("AssetMediaPreview 解码器硬释放与防多路视频常驻", () => {
    test("带独立封面的视频卡片直接渲染静态封面图，不挂载 video 解码器；封面失效时自动降级视频首帧", () => {
        const asset = makeVideoAsset({ coverUrl: "/api/resources/poster-1/file" });
        const { container } = render(<AssetMediaPreview asset={asset} alt="航拍视频" />);

        expect(container.querySelector("video")).toBeNull();
        const coverImg = screen.getByTestId("cached-cover-img");
        expect(coverImg.getAttribute("src")).toBe("/api/resources/poster-1/file");
        expect(coverImg.getAttribute("data-storage-key")).toBe("resource:poster-1");

        // 封面图报错时降级渲染视频首帧预览
        fireEvent.error(coverImg);
        const video = container.querySelector("video");
        expect(video).not.toBeNull();
        expect(video?.getAttribute("src")).toBe("/api/resources/vid-1/file");
    });

    test("无封面视频卡片首帧加载后截帧转静态 img 并立刻硬释放 video；无法截帧时卸载仍硬释放", () => {
        const originalCreateElement = document.createElement.bind(document);
        vi.spyOn(document, "createElement").mockImplementation(((tagName: string, options?: ElementCreationOptions) => {
            const element = originalCreateElement(tagName, options);
            if (tagName.toLowerCase() === "canvas") {
                const canvas = element as HTMLCanvasElement;
                Object.defineProperty(canvas, "getContext", {
                    configurable: true,
                    value: () => ({ drawImage: vi.fn() }),
                });
                Object.defineProperty(canvas, "toDataURL", {
                    configurable: true,
                    value: () => "data:image/jpeg;base64,VIDEO_THUMB",
                });
            }
            return element;
        }) as typeof document.createElement);

        const asset = makeVideoAsset({ coverUrl: "" });
        const { container } = render(<AssetMediaPreview asset={asset} alt="无封面视频" />);
        const video = container.querySelector("video")!;
        expect(video).not.toBeNull();
        Object.defineProperty(video, "videoWidth", { configurable: true, value: 1920 });
        Object.defineProperty(video, "videoHeight", { configurable: true, value: 1080 });

        fireEvent.loadedData(video);

        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(video);
        expect(container.querySelector("video")).toBeNull();
        expect(screen.getByRole("img", { name: "无封面视频" }).getAttribute("src")).toBe("data:image/jpeg;base64,VIDEO_THUMB");
    });

    test("截帧降级保留 video 时，切源与卸载均调用 releaseMediaElementDecoder", () => {
        const asset1 = makeVideoAsset({
            id: "v1",
            data: { url: "/api/resources/v1/file", storageKey: "resource:v1", width: 1280, height: 720, bytes: 1, mimeType: "video/mp4" },
        });
        const asset2 = makeVideoAsset({
            id: "v2",
            data: { url: "/api/resources/v2/file", storageKey: "resource:v2", width: 1280, height: 720, bytes: 1, mimeType: "video/mp4" },
        });
        const { container, rerender, unmount } = render(<AssetMediaPreview asset={asset1} alt="视频1" />);
        const video = container.querySelector("video")!;
        expect(video.getAttribute("src")).toBe("/api/resources/v1/file");

        rerender(<AssetMediaPreview asset={asset2} alt="视频2" />);
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(video);
        expect(video.getAttribute("src")).toBe("/api/resources/v2/file");

        unmount();
        expect(mocks.releaseMediaElementDecoder).toHaveBeenLastCalledWith(video);
    });
});
