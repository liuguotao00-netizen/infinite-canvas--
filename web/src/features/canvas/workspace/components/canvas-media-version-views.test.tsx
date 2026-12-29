// @vitest-environment jsdom
import { StrictMode } from "react";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { CanvasNodeType, type CanvasMediaVersion, type CanvasNodeData } from "@/shared/types/canvas";

const mocks = vi.hoisted(() => ({
    releaseMediaElementDecoder: vi.fn(),
    resourceAccessUrlOverride: null as ((key?: string, fallback?: string, options?: { enabled?: boolean; fallbackWhileLoading?: boolean }) => string) | null,
    resourceAccessMissing: false,
    posterThumbProps: [] as Array<{ storageKey?: string; fallbackUrl?: string; previewContent?: string }>,
    imagePreviewProps: [] as Array<Record<string, unknown>>,
}));

vi.mock("antd", async () => {
    const actual = await vi.importActual<typeof import("antd")>("antd");
    return {
        ...actual,
        Image: (props: { preview?: Record<string, unknown> }) => {
            if (props.preview) mocks.imagePreviewProps.push(props.preview);
            return <div data-testid="mock-antd-image" />;
        },
    };
});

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

vi.mock("@/shared/hooks/use-resource-access-url", () => {
    const resolve = (
        key?: string,
        fallback?: string,
        options?: { enabled?: boolean; fallbackWhileLoading?: boolean },
    ) => {
        if (mocks.resourceAccessUrlOverride) return mocks.resourceAccessUrlOverride(key, fallback, options);
        return options?.enabled === false ? "" : fallback || "";
    };
    return {
        useResourceAccessUrl: resolve,
        useResourceAccessState: (
            key?: string,
            fallback?: string,
            options?: { enabled?: boolean; fallbackWhileLoading?: boolean },
        ) => ({
            url: mocks.resourceAccessMissing ? "" : resolve(key, fallback, options),
            missing: mocks.resourceAccessMissing,
        }),
    };
});

vi.mock("./canvas-media-runtime", () => ({
    useCanvasMediaRuntime: () => ({
        playback: {
            registerExternal: () => () => undefined,
            claimExternal: vi.fn(),
            hasActiveAudio: () => false,
        },
        waveform: {},
        persistNodeMetadata: () => false,
    }),
}));

vi.mock("../shared/canvas-video-poster-thumb", () => ({
    CanvasVideoPosterThumb: (props: { storageKey?: string; fallbackUrl?: string; previewContent?: string }) => {
        mocks.posterThumbProps.push(props);
        return <div data-testid="mock-video-poster-thumb" data-url={props.fallbackUrl || ""} />;
    },
}));

import { VersionLightbox, VersionStage, VersionThumb } from "./canvas-media-version-views";
import { ResourceSinglePicker } from "./canvas-video-settings-popover";
import { FullscreenPreview } from "./canvas-fullscreen-preview";

const videoNode: CanvasNodeData = {
    id: "vid-1",
    type: CanvasNodeType.Video,
    title: "测试视频",
    position: { x: 0, y: 0 },
    width: 320,
    height: 180,
    metadata: { content: "https://cdn.example/v1.mp4", storageKey: "resource:v1", status: "success" },
};

const version1: CanvasMediaVersion = {
    id: "ver-1",
    number: 1,
    createdAt: "2026-12-28T00:00:00Z",
    source: "generate",
    media: {
        content: "https://cdn.example/v1.mp4",
        storageKey: "resource:v1",
        previewContent: "https://cdn.example/v1.jpg",
    },
};

const version2: CanvasMediaVersion = {
    id: "ver-2",
    number: 2,
    createdAt: "2026-12-28T00:05:00Z",
    source: "generate",
    media: {
        content: "https://cdn.example/v2.mp4",
        storageKey: "resource:v2",
    },
};

describe("视频缩略图零直挂 <video> 与全仓 <video> 卸载硬释放解码器", () => {
    afterEach(() => {
        cleanup();
        mocks.releaseMediaElementDecoder.mockReset();
        mocks.resourceAccessUrlOverride = null;
        mocks.resourceAccessMissing = false;
        mocks.posterThumbProps.length = 0;
        mocks.imagePreviewProps.length = 0;
    });

    test("VersionThumb 渲染视频版本时走 CanvasVideoPosterThumb（绝不把 mp4 挂到 <img>），StageMedia 切版本与卸载调用 releaseMediaElementDecoder", () => {
        const { container: thumbContainer } = render(
            <VersionThumb
                node={videoNode}
                version={version1}
                selected
                current
                onHover={() => undefined}
                onSelect={() => undefined}
                onAdopt={() => undefined}
            />,
        );
        expect(screen.getByTestId("mock-video-poster-thumb")).toHaveAttribute("data-url", "https://cdn.example/v1.mp4");
        expect(thumbContainer.querySelector("img")).toBeNull();
        expect(thumbContainer.querySelector("video")).toBeNull();
        expect(mocks.posterThumbProps[0]).toMatchObject({
            storageKey: "resource:v1",
            fallbackUrl: "https://cdn.example/v1.mp4",
            previewContent: "https://cdn.example/v1.jpg",
        });

        const { container: stageContainer, rerender, unmount } = render(
            <VersionStage
                node={videoNode}
                version={version1}
                current={version1}
                comparing={false}
                onPreview={() => undefined}
            />,
        );
        const firstVideo = stageContainer.querySelector("video");
        expect(firstVideo).not.toBeNull();

        rerender(
            <VersionStage
                node={videoNode}
                version={version2}
                current={version1}
                comparing={false}
                onPreview={() => undefined}
            />,
        );
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(firstVideo);

        unmount();
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledTimes(2);
    });

    test("ResourceSinglePicker 视频缩略图改用 CanvasVideoPosterThumb，零直挂 <video>", () => {
        const { container } = render(
            <ResourceSinglePicker
                value="ref-v1"
                options={[
                    {
                        nodeId: "ref-v1",
                        kind: "video",
                        label: "参考视频 1",
                        previewUrl: "https://cdn.example/ref.mp4",
                        storageKey: "resource:ref-v1",
                    },
                ]}
                placeholder="选择参考"
                emptyText="无参考"
                theme={canvasThemes.light}
                onChange={() => undefined}
            />,
        );
        expect(screen.getByTestId("mock-video-poster-thumb")).toHaveAttribute("data-url", "https://cdn.example/ref.mp4");
        expect(container.querySelector("video")).toBeNull();
    });

    test("FullscreenPreview 视频卸载时统一调用 releaseMediaElementDecoder", () => {
        const { container, unmount } = render(
            <FullscreenPreview
                src="https://cdn.example/full.mp4"
                storageKey="resource:full"
                alt="全屏视频"
                isVideo
                onDownload={() => undefined}
                onClose={() => undefined}
            />,
        );
        const video = container.querySelector("video");
        expect(video).not.toBeNull();
        expect(video?.getAttribute("src")).toBe("https://cdn.example/full.mp4");
        unmount();
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(video);
        expect(video?.getAttribute("src")).toBeNull();
    });

    test("StrictMode 双挂载及异步签名直链更新后，FullscreenPreview 与 VersionStage 均保持有效 <video src> 不被 cleanup 清空", () => {
        let resolvedUrl = "";
        mocks.resourceAccessUrlOverride = (_key, fallback, options) => {
            if (resolvedUrl) return resolvedUrl;
            return options?.fallbackWhileLoading === false ? "" : fallback || "";
        };

        const { container, rerender, unmount } = render(
            <StrictMode>
                <FullscreenPreview
                    src="/api/v1/resources/full/content"
                    storageKey="resource:full"
                    alt="全屏视频"
                    isVideo
                    onDownload={() => undefined}
                    onClose={() => undefined}
                />
            </StrictMode>,
        );
        const fullVideo = container.querySelector("video");
        expect(fullVideo).not.toBeNull();
        // 直链加载完成前不写入空 src 并提示加载中
        expect(fullVideo?.getAttribute("src")).toBeNull();
        expect(screen.getByText("正在加载视频…")).toBeTruthy();

        // 异步拿到签名直链后，即便在 StrictMode 下 src 仍必须保持完整
        resolvedUrl = "https://signed.example/play-1.mp4";
        rerender(
            <StrictMode>
                <FullscreenPreview
                    src="/api/v1/resources/full/content"
                    storageKey="resource:full"
                    alt="全屏视频"
                    isVideo
                    onDownload={() => undefined}
                    onClose={() => undefined}
                />
            </StrictMode>,
        );
        expect(fullVideo?.getAttribute("src")).toBe("https://signed.example/play-1.mp4");

        // 播放出错时展示明确失败提示并支持重试重新加载
        fireEvent.error(fullVideo!);
        expect(screen.getByText("视频加载失败")).toBeTruthy();
        fireEvent.click(screen.getByRole("button", { name: "重试加载" }));
        expect(screen.queryByText("视频加载失败")).toBeNull();
        expect(fullVideo?.getAttribute("src")).toBe("https://signed.example/play-1.mp4");

        // 切换至下一条视频或签名直链续期后，旧解码器被释放且新 src 绝不被拔空
        resolvedUrl = "https://signed.example/play-2.mp4";
        rerender(
            <StrictMode>
                <FullscreenPreview
                    src="/api/v1/resources/full-2/content"
                    storageKey="resource:full-2"
                    alt="全屏视频 2"
                    isVideo
                    onDownload={() => undefined}
                    onClose={() => undefined}
                />
            </StrictMode>,
        );
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(fullVideo);
        expect(fullVideo?.getAttribute("src")).toBe("https://signed.example/play-2.mp4");
        unmount();
        expect(fullVideo?.getAttribute("src")).toBeNull();

        // VersionStage 在 StrictMode 双挂载与版本切换下同样保持有效 src
        mocks.resourceAccessUrlOverride = null;
        const stage = render(
            <StrictMode>
                <VersionStage
                    node={videoNode}
                    version={version1}
                    current={version1}
                    comparing={false}
                    onPreview={() => undefined}
                />
            </StrictMode>,
        );
        const stageVideo = stage.container.querySelector("video");
        expect(stageVideo?.getAttribute("src")).toBe("https://cdn.example/v1.mp4");

        stage.rerender(
            <StrictMode>
                <VersionStage
                    node={videoNode}
                    version={version2}
                    current={version1}
                    comparing={false}
                    onPreview={() => undefined}
                />
            </StrictMode>,
        );
        expect(stageVideo?.getAttribute("src")).toBe("https://cdn.example/v2.mp4");
        stage.unmount();
        expect(stageVideo?.getAttribute("src")).toBeNull();
    });

    test("FullscreenPreview 遇到 404 已清理视频资源时给出明确占位提示", () => {
        mocks.resourceAccessMissing = true;
        render(
            <FullscreenPreview
                src="/api/v1/resources/deleted/content"
                storageKey="resource:deleted"
                alt="已清理视频"
                isVideo
                onDownload={() => undefined}
                onClose={() => undefined}
            />,
        );
        expect(screen.getByText("视频素材已清理")).toBeTruthy();
    });

    test("VersionLightbox 使用 AntD 现代 preview.open 与 onOpenChange（不再使用已弃用 visible/onVisibleChange）", () => {
        const onClose = vi.fn();
        render(
            <VersionLightbox
                version={{
                    id: "img-v1",
                    number: 1,
                    createdAt: "2026-12-28T00:00:00Z",
                    source: "generate",
                    media: { content: "https://cdn.example/img.png", storageKey: "resource:img-1" },
                }}
                nodeType={CanvasNodeType.Image}
                onClose={onClose}
            />,
        );
        expect(mocks.imagePreviewProps).toHaveLength(1);
        const preview = mocks.imagePreviewProps[0]!;
        expect(preview.open).toBe(true);
        expect(preview.src).toBe("https://cdn.example/img.png");
        expect("visible" in preview).toBe(false);
        expect("onVisibleChange" in preview).toBe(false);
        expect(typeof preview.onOpenChange).toBe("function");

        (preview.onOpenChange as (open: boolean) => void)(true);
        expect(onClose).not.toHaveBeenCalled();
        (preview.onOpenChange as (open: boolean) => void)(false);
        expect(onClose).toHaveBeenCalledTimes(1);
    });
});
