// @vitest-environment jsdom
import { cleanup, render } from "@testing-library/react";
import { App } from "antd";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    useResourceAccessUrl: vi.fn((storageKey?: string | null, fallback = "", _options?: unknown) => {
        if (storageKey === "resource:video-mp4-1") return "https://signed.example/video-1.mp4";
        if (storageKey === "resource:audio-mp3-1") return "https://signed.example/audio-1.mp3";
        if (storageKey === "resource:cover-img-1") return "https://signed.example/cover-1.jpg";
        return fallback;
    }),
    releaseMediaElementDecoder: vi.fn(),
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (storageKey?: string | null, fallback = "", options?: unknown) =>
        mocks.useResourceAccessUrl(storageKey, fallback, options),
}));

vi.mock("@/shared/lib/media-decoder", () => ({
    releaseMediaElementDecoder: (media: HTMLMediaElement | null) => mocks.releaseMediaElementDecoder(media),
}));

import type { AudioAsset, VideoAsset } from "@/features/asset-state";
import { AssetFormModal } from "./asset-form-modal";

beforeEach(() => {
    mocks.useResourceAccessUrl.mockClear();
    mocks.releaseMediaElementDecoder.mockReset();
    if (!window.matchMedia) {
        Object.defineProperty(window, "matchMedia", {
            configurable: true,
            value: () => ({
                matches: false,
                media: "",
                onchange: null,
                addListener: vi.fn(),
                removeListener: vi.fn(),
                addEventListener: vi.fn(),
                removeEventListener: vi.fn(),
                dispatchEvent: vi.fn(),
            }),
        });
    }
});

afterEach(() => {
    cleanup();
});

const VIDEO_ASSET_WITH_COVER: VideoAsset = {
    id: "asset-video-1",
    kind: "video",
    title: "带封面视频",
    coverUrl: "https://cdn.example/poster.jpg",
    tags: ["演示"],
    createdAt: "2026-12-28T00:00:00Z",
    updatedAt: "2026-12-28T00:00:00Z",
    data: {
        url: "/api/resources/video-mp4-1/file",
        storageKey: "resource:video-mp4-1",
        width: 1920,
        height: 1080,
        bytes: 4096,
        mimeType: "video/mp4",
    },
};

const AUDIO_ASSET_WITH_RESOURCE_COVER: AudioAsset = {
    id: "asset-audio-1",
    kind: "audio",
    title: "带资源封面音频",
    coverUrl: "/api/resources/cover-img-1/file",
    tags: [],
    createdAt: "2026-12-28T00:00:00Z",
    updatedAt: "2026-12-28T00:00:00Z",
    data: {
        url: "/api/resources/audio-mp3-1/file",
        storageKey: "resource:audio-mp3-1",
        bytes: 1024,
        mimeType: "audio/mpeg",
    },
};

describe("AssetFormModal 封面裂图根治（P0-5）与媒体解码器硬释放（P0-6）", () => {
    test("带外部封面 URL 的视频素材编辑弹窗：<img> 仅展示封面 URL，绝不把视频 storageKey 签名直链挂给 <img>", () => {
        render(
            <App>
                <AssetFormModal open asset={VIDEO_ASSET_WITH_COVER} onClose={() => undefined} />
            </App>,
        );

        const img = document.querySelector("img");
        expect(img).not.toBeNull();
        expect(img?.getAttribute("src")).toBe("https://cdn.example/poster.jpg");
        expect(img?.getAttribute("src")).not.toContain(".mp4");
        expect(document.querySelector("video")).toBeNull();
    });

    test("带同源资源封面的音频素材编辑弹窗：<img> 仅解析封面自己的 resource key，绝不误用音频 storageKey", () => {
        render(
            <App>
                <AssetFormModal open asset={AUDIO_ASSET_WITH_RESOURCE_COVER} onClose={() => undefined} />
            </App>,
        );

        const img = document.querySelector("img");
        expect(img).not.toBeNull();
        expect(img?.getAttribute("src")).toBe("https://signed.example/cover-1.jpg");
        expect(img?.getAttribute("src")).not.toContain(".mp3");
    });

    test("无封面视频素材使用 ResourceVideo 预览并在关闭弹窗卸载时调用 releaseMediaElementDecoder 硬释放", () => {
        const videoNoCover: VideoAsset = {
            ...VIDEO_ASSET_WITH_COVER,
            id: "asset-video-nocover",
            coverUrl: "",
        };
        const { unmount } = render(
            <App>
                <AssetFormModal open asset={videoNoCover} onClose={() => undefined} />
            </App>,
        );

        const video = document.querySelector("video");
        expect(video).not.toBeNull();
        expect(video?.getAttribute("src")).toBe("https://signed.example/video-1.mp4");

        unmount();
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(video);
    });
});
