// @vitest-environment jsdom
import { cleanup, fireEvent, render, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";

const mocks = vi.hoisted(() => ({
    getPublicCanvasShare: vi.fn(),
}));

vi.mock("../services/api/canvas-share", () => ({
    getPublicCanvasShare: mocks.getPublicCanvasShare,
}));

vi.mock("./components/canvas-leafer-graphics-layer", () => ({
    CanvasLeaferGraphicsLayer: () => <div data-testid="mock-leafer-layer" />,
}));

vi.mock("./components/canvas-zoom-controls", () => ({
    CanvasZoomControls: () => <div data-testid="mock-zoom-controls" />,
}));

vi.mock("./components/canvas-text-editor-modal", () => ({
    CanvasTextEditorModal: () => null,
}));

vi.mock("./components/canvas-fullscreen-preview", () => ({
    FullscreenPreview: () => null,
}));

vi.mock("../media/adapters/playback-channel", () => ({
    createBrowserAudioPlaybackChannel: () => ({
        play: vi.fn(),
        pause: vi.fn(),
        stop: vi.fn(),
        seek: vi.fn(),
        setVolume: vi.fn(),
        subscribe: () => () => undefined,
        dispose: vi.fn(),
    }),
}));

vi.mock("../media/adapters/waveform", () => ({
    createBrowserAudioWaveformPort: () => ({
        load: vi.fn(async () => []),
    }),
}));

import SharedCanvasPage from "./shared-canvas-page";

function makeSharedMediaProject(): CanvasProject {
    return {
        id: "proj-shared-readonly",
        title: "公开分享媒体展示测试",
        revision: 1,
        createdAt: "2026-12-28T00:00:00Z",
        updatedAt: "2026-12-28T00:00:00Z",
        viewport: { x: 0, y: 0, k: 1 },
        backgroundMode: "lines",
        connectionStyle: "step",
        showImageInfo: true,
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        autoTitlePending: false,
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: false, width: 390 },
        nodes: [
            {
                id: "shared-img",
                type: CanvasNodeType.Image,
                title: "分享图片",
                position: { x: 60, y: 80 },
                width: 260,
                height: 260,
                metadata: {
                    status: "success",
                    // 模拟后端公开分享投影：剥离 storageKey，仅保留公开资源 URL 与自然尺寸
                    content: "/api/public/canvas-shares/tok-ro/resources/res-img-1/file",
                    naturalWidth: 1024,
                    naturalHeight: 1024,
                },
            },
            {
                id: "shared-img-no-size",
                type: CanvasNodeType.Image,
                title: "无尺寸分享图",
                position: { x: 360, y: 80 },
                width: 220,
                height: 220,
                metadata: {
                    status: "success",
                    content: "/api/public/canvas-shares/tok-ro/resources/res-img-2/file",
                },
            },
            {
                id: "shared-draft-vid",
                type: CanvasNodeType.Video,
                title: "分享样片视频",
                position: { x: 620, y: 80 },
                width: 300,
                height: 180,
                metadata: {
                    status: "success",
                    content: "/api/public/canvas-shares/tok-ro/resources/res-vid-1/file",
                    naturalWidth: 1280,
                    naturalHeight: 720,
                    videoDraft: true,
                    videoDraftStage: "draft_ready",
                },
            },
        ],
        connections: [],
    };
}

describe("SharedCanvasPage 真实节点渲染：隐藏未上传误报与只读样片徽标", () => {
    beforeEach(() => {
        mocks.getPublicCanvasShare.mockReset();
    });

    afterEach(cleanup);

    it("showImageInfo=true 时仅展示干净尺寸不误报「未上传」，且视频样片展示只读「样片」徽标无升级按钮", async () => {
        mocks.getPublicCanvasShare.mockResolvedValue({ project: makeSharedMediaProject() });

        const { container } = render(
            <MemoryRouter initialEntries={["/share/tok-ro"]}>
                <Routes>
                    <Route path="/share/:token" element={<SharedCanvasPage />} />
                </Routes>
            </MemoryRouter>,
        );

        await waitFor(() => {
            expect(container.querySelector('[data-node-id="shared-img"]')).not.toBeNull();
        });

        // 1. 有尺寸分享图片：悬停展示尺寸，绝不显示「未上传」
        const imgNode = container.querySelector('[data-node-id="shared-img"]') as HTMLElement;
        fireEvent.mouseEnter(imgNode);
        const imgOverlay = imgNode.querySelector("[data-media-bottom-info-overlay]") as HTMLElement;
        expect(imgOverlay).not.toBeNull();
        expect(imgOverlay.textContent).toContain("尺寸：1024x1024");
        expect(imgOverlay.textContent).not.toContain("未上传");
        expect(imgOverlay.textContent).not.toContain("已上传");

        // 2. 无尺寸分享图片：不渲染空的底部信息条
        const noSizeNode = container.querySelector('[data-node-id="shared-img-no-size"]') as HTMLElement;
        fireEvent.mouseEnter(noSizeNode);
        expect(noSizeNode.querySelector("[data-media-bottom-info-overlay]")).toBeNull();

        // 3. 分享样片视频：左上角展示只读「样片」徽标、底部仅展示尺寸、绝无「未上传」与升级按钮
        const vidNode = container.querySelector('[data-node-id="shared-draft-vid"]') as HTMLElement;
        fireEvent.mouseEnter(vidNode);
        const draftBadge = vidNode.querySelector('[data-video-draft-badge="draft"]');
        expect(draftBadge).not.toBeNull();
        expect(draftBadge?.textContent).toBe("样片");
        const vidOverlay = vidNode.querySelector("[data-media-bottom-info-overlay]") as HTMLElement;
        expect(vidOverlay).not.toBeNull();
        expect(vidOverlay.textContent).toContain("尺寸：1280x720");
        expect(vidOverlay.textContent).not.toContain("未上传");

        // 全页不得包含任何「未上传」误报或可编辑/升级成片按钮
        expect(container.textContent).not.toContain("未上传");
        expect(container.textContent).not.toContain("生成成片");
        expect(container.textContent).not.toContain("升级成片");
    });
});
