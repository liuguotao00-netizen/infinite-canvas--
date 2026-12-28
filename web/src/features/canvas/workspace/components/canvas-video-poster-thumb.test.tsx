// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

const videoPreviewMocks = vi.hoisted(() => ({
    peek: vi.fn<(source: string) => string | undefined>(),
    hydrate: vi.fn<(_node: unknown, source: string) => Promise<string | null>>(),
}));

const resourceAccessMock = vi.hoisted(() => ({
    useResourceAccessUrl: vi.fn<(storageKey?: string | null, fallback?: string, options?: { enabled?: boolean }) => string>(),
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (storageKey?: string | null, fallback = "", options?: { enabled?: boolean }) =>
        resourceAccessMock.useResourceAccessUrl(storageKey, fallback, options),
}));

vi.mock("@/features/canvas/services/canvas-video-preview", () => ({
    peekCanvasVideoPreview: (source: string) => videoPreviewMocks.peek(source),
    hydrateCanvasVideoPreview: (node: unknown, source: string) => videoPreviewMocks.hydrate(node, source),
}));

import { CanvasVideoPosterThumb } from "./canvas-video-poster-thumb";

describe("CanvasVideoPosterThumb 静态视频封面组件 (M1)", () => {
    beforeEach(() => {
        videoPreviewMocks.peek.mockReset().mockReturnValue(undefined);
        videoPreviewMocks.hydrate.mockReset().mockResolvedValue(null);
        resourceAccessMock.useResourceAccessUrl.mockReset().mockImplementation((_storageKey, fallback = "", options) =>
            options?.enabled === false ? "" : fallback,
        );
    });

    test("传入 previewContent 时直出静态 <img>、绝不渲染 <video> 且跳过 URL 解析与抓帧", () => {
        const { container } = render(
            <CanvasVideoPosterThumb
                storageKey="resource:vid-1"
                fallbackUrl="https://cdn.example/video.mp4"
                previewContent="https://cdn.example/poster.jpg"
                alt="视频封面"
                className="h-9 w-11"
                fallbackIcon={<span data-testid="fallback-icon">fallback</span>}
            />,
        );

        expect(container.querySelector("video")).toBeNull();
        const img = screen.getByAltText("视频封面") as HTMLImageElement;
        expect(img.src).toBe("https://cdn.example/poster.jpg");
        expect(img.getAttribute("loading")).toBe("lazy");
        expect(img.getAttribute("decoding")).toBe("async");
        expect(resourceAccessMock.useResourceAccessUrl).toHaveBeenCalledWith(
            "resource:vid-1",
            "https://cdn.example/video.mp4",
            expect.objectContaining({ enabled: false }),
        );
        expect(videoPreviewMocks.hydrate).not.toHaveBeenCalled();
    });

    test("同步命中 peekCanvasVideoPreview 缓存时立刻渲染 <img> 且不再发起异步抓帧", () => {
        videoPreviewMocks.peek.mockReturnValue("blob:cached-poster");
        const { container } = render(
            <CanvasVideoPosterThumb
                fallbackUrl="https://cdn.example/video-cached.mp4"
                alt="缓存封面"
                className="size-9"
                fallbackIcon={<span data-testid="fallback-icon">fallback</span>}
            />,
        );

        expect(container.querySelector("video")).toBeNull();
        expect((screen.getByAltText("缓存封面") as HTMLImageElement).src).toBe("blob:cached-poster");
        expect(videoPreviewMocks.hydrate).not.toHaveBeenCalled();
    });

    test("缓存未命中时先展示兜底图标，异步抓帧成功后切换静态 <img>，出错时退回兜底图标", async () => {
        let resolveCapture!: (url: string | null) => void;
        videoPreviewMocks.hydrate.mockImplementation(
            () =>
                new Promise<string | null>((resolve) => {
                    resolveCapture = resolve;
                }),
        );

        const { container } = render(
            <CanvasVideoPosterThumb
                fallbackUrl="https://cdn.example/video-async.mp4"
                alt="异步封面"
                className="size-9"
                fallbackIcon={<span data-testid="fallback-icon">fallback</span>}
            />,
        );

        expect(container.querySelector("video")).toBeNull();
        expect(screen.getByTestId("fallback-icon")).toBeInTheDocument();

        resolveCapture("blob:captured-frame");
        const img = (await screen.findByAltText("异步封面")) as HTMLImageElement;
        expect(img.src).toBe("blob:captured-frame");
        expect(container.querySelector("video")).toBeNull();

        fireEvent.error(img);
        await waitFor(() => {
            expect(screen.getByTestId("fallback-icon")).toBeInTheDocument();
        });
    });

    test("缓存的 blob: 封面因 LRU 淘汰触发 onError 时自动重抓恢复新封面，绝不裂图", async () => {
        videoPreviewMocks.peek.mockReturnValueOnce("blob:revoked-poster").mockReturnValue(undefined);
        videoPreviewMocks.hydrate.mockResolvedValueOnce("blob:fresh-poster");

        render(
            <CanvasVideoPosterThumb
                fallbackUrl="https://cdn.example/video-lru.mp4"
                alt="LRU恢复封面"
                className="size-9"
                fallbackIcon={<span data-testid="fallback-icon">fallback</span>}
            />,
        );

        const staleImg = screen.getByAltText("LRU恢复封面") as HTMLImageElement;
        expect(staleImg.src).toBe("blob:revoked-poster");

        // 模拟 blob: 封面已被 LRU revokeObjectURL 淘汰导致加载失败
        fireEvent.error(staleImg);

        // 自动重新触发 hydrateCanvasVideoPreview 并恢复新封面 <img>
        await waitFor(() => {
            const recovered = screen.getByAltText("LRU恢复封面") as HTMLImageElement;
            expect(recovered.src).toBe("blob:fresh-poster");
        });
        expect(videoPreviewMocks.hydrate).toHaveBeenCalledTimes(1);

        // 若重抓后的封面再次失败，不再无限循环而是优雅退回兜底图标
        fireEvent.error(screen.getByAltText("LRU恢复封面"));
        await waitFor(() => {
            expect(screen.getByTestId("fallback-icon")).toBeInTheDocument();
        });
        expect(videoPreviewMocks.hydrate).toHaveBeenCalledTimes(1);
    });
});
