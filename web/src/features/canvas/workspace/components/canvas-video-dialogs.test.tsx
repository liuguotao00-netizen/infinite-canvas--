// @vitest-environment jsdom
import { StrictMode } from "react";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";

import { buildContainer } from "../../media/domain/video-test-fixture";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const mocks = vi.hoisted(() => ({
    releaseMediaElementDecoder: vi.fn(),
    resolvedUrl: "",
}));

vi.mock("antd", async () => {
    const actual = await vi.importActual<typeof import("antd")>("antd");
    return {
        ...actual,
        Modal: ({ open, title, children }: { open?: boolean; title?: React.ReactNode; children?: React.ReactNode }) =>
            open ? (
                <div role="dialog" aria-label={typeof title === "string" ? title : "modal"}>
                    {children}
                </div>
            ) : null,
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

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (
        _storageKey?: string | null,
        fallback = "",
        options?: { enabled?: boolean; fallbackWhileLoading?: boolean },
    ) => {
        if (options?.enabled === false) return "";
        if (mocks.resolvedUrl) return mocks.resolvedUrl;
        return options?.fallbackWhileLoading === false ? "" : fallback;
    },
}));

import { CanvasVideoFrameDialog } from "./canvas-video-frame-dialog";
import { CanvasVideoSegmentDialog } from "./canvas-video-segment-dialog";

const storageOnlyVideoNode: CanvasNodeData = {
    id: "vid-storage-only",
    type: CanvasNodeType.Video,
    title: "云端视频节点",
    position: { x: 0, y: 0 },
    width: 320,
    height: 180,
    metadata: {
        storageKey: "resource:cloud-video-1",
        durationMs: 10_000,
        status: "success",
    },
};

describe("视频抽帧与选片段弹窗统一通过 useResourceAccessUrl + ResourceVideo 托管", () => {
    afterEach(() => {
        cleanup();
        mocks.releaseMediaElementDecoder.mockReset();
        mocks.resolvedUrl = "";
    });

    test("CanvasVideoFrameDialog 仅带 storageKey 时可正常打开、等待签名直链、StrictMode 下保持 src 且关闭硬释放", () => {
        const { container, rerender, unmount } = render(
            <StrictMode>
                <CanvasVideoFrameDialog
                    node={storageOnlyVideoNode}
                    open
                    onClose={() => undefined}
                    onConfirm={() => undefined}
                />
            </StrictMode>,
        );
        expect(screen.getByRole("dialog")).toBeTruthy();
        expect(screen.getByText("正在加载视频…")).toBeTruthy();
        expect(container.querySelector("video")).toBeNull();

        mocks.resolvedUrl = "https://signed.example/frame-source.mp4";
        rerender(
            <StrictMode>
                <CanvasVideoFrameDialog
                    node={storageOnlyVideoNode}
                    open
                    onClose={() => undefined}
                    onConfirm={() => undefined}
                />
            </StrictMode>,
        );
        const video = container.querySelector("video");
        expect(video).not.toBeNull();
        expect(video?.getAttribute("src")).toBe("https://signed.example/frame-source.mp4");

        unmount();
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(video);
        expect(video?.getAttribute("src")).toBeNull();
    });

    test("CanvasVideoSegmentDialog 仅带 storageKey 时可正常打开、等待签名直链、StrictMode 下保持 src 且关闭硬释放", () => {
        const { container, rerender, unmount } = render(
            <StrictMode>
                <CanvasVideoSegmentDialog
                    node={storageOnlyVideoNode}
                    open
                    config={buildContainer()}
                    onClose={() => undefined}
                    onConfirm={() => undefined}
                />
            </StrictMode>,
        );
        expect(screen.getByRole("dialog")).toBeTruthy();
        expect(screen.getByText("正在加载视频…")).toBeTruthy();
        expect(container.querySelector("video")).toBeNull();

        mocks.resolvedUrl = "https://signed.example/segment-source.mp4";
        rerender(
            <StrictMode>
                <CanvasVideoSegmentDialog
                    node={storageOnlyVideoNode}
                    open
                    config={buildContainer()}
                    onClose={() => undefined}
                    onConfirm={() => undefined}
                />
            </StrictMode>,
        );
        const video = container.querySelector("video");
        expect(video).not.toBeNull();
        expect(video?.getAttribute("src")).toBe("https://signed.example/segment-source.mp4");

        unmount();
        expect(mocks.releaseMediaElementDecoder).toHaveBeenCalledWith(video);
        expect(video?.getAttribute("src")).toBeNull();
    });
});
