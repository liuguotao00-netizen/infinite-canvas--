// @vitest-environment jsdom
import { cleanup, render } from "@testing-library/react";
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

import type { AudioAsset, VideoAsset } from "@/features/asset-state";
import { AssetDrawer } from "./asset-library-items";

beforeEach(() => {
    mocks.useResourceAccessUrl.mockReset().mockImplementation((_storageKey?: string | null, fallback = "") => fallback);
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

const VIDEO_ASSET: VideoAsset = {
    id: "drawer-video-1",
    kind: "video",
    title: "抽屉视频",
    coverUrl: "",
    tags: [],
    createdAt: "2026-12-28T00:00:00Z",
    updatedAt: "2026-12-28T00:00:00Z",
    data: {
        url: "/api/resources/drawer-v1/file",
        storageKey: "resource:drawer-v1",
        width: 1280,
        height: 720,
        bytes: 1024,
        mimeType: "video/mp4",
    },
};

const AUDIO_ASSET: AudioAsset = {
    id: "drawer-audio-1",
    kind: "audio",
    title: "抽屉音频",
    coverUrl: "",
    tags: [],
    createdAt: "2026-12-28T00:00:00Z",
    updatedAt: "2026-12-28T00:00:00Z",
    data: {
        url: "/api/resources/drawer-a1/file",
        storageKey: "resource:drawer-a1",
        bytes: 512,
        mimeType: "audio/mpeg",
    },
};

describe("AssetDrawer 媒体解码器硬释放（P0-6）", () => {
    test("关闭抽屉或切换素材时，视频与音频播放器均调用 releaseMediaElementDecoder 硬释放", () => {
        const { rerender } = render(
            <AssetDrawer asset={VIDEO_ASSET} onClose={() => undefined} onCopy={() => undefined} onDownload={() => undefined} />,
        );

        const video = document.querySelector("video");
        expect(video).not.toBeNull();
        expect(video?.getAttribute("src")).toBe("/api/resources/drawer-v1/file");

        // 切换为音频素材：原 video 卸载触发硬释放
        rerender(
            <AssetDrawer asset={AUDIO_ASSET} onClose={() => undefined} onCopy={() => undefined} onDownload={() => undefined} />,
        );
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(video);

        const audio = document.querySelector("audio");
        expect(audio).not.toBeNull();
        expect(audio?.getAttribute("src")).toBe("/api/resources/drawer-a1/file");

        // 关闭抽屉（asset=null）：audio 卸载触发硬释放
        rerender(<AssetDrawer asset={null} onClose={() => undefined} onCopy={() => undefined} onDownload={() => undefined} />);
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(audio);
    });
});
