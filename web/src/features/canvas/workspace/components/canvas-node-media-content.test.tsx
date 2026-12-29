import { StrictMode } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const accessStateMock = vi.hoisted(() => ({
    missing: false,
    url: "",
    calls: [] as Array<{ storageKey: unknown; fallbackSrc: string; options: unknown }>,
}));

const imagePreviewMock = vi.hoisted(() => ({
    previewUrl: undefined as string | undefined,
    prepareCanvasImage: vi.fn(async () => undefined),
}));

const resolveResourceDisplayUrlMock = vi.hoisted(() =>
    vi.fn(async (_storageKey?: string, fallback = "", _variant?: string) => fallback),
);

vi.mock("@/shared/api/resource-access", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/resource-access")>("@/shared/api/resource-access");
    return {
        ...actual,
        resolveResourceDisplayUrl: (...args: unknown[]) =>
            resolveResourceDisplayUrlMock(...(args as [string | undefined, string?, string?])),
    };
});

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessState: (storageKey: unknown, fallbackSrc = "", options?: { enabled?: boolean }) => {
        accessStateMock.calls.push({ storageKey, fallbackSrc, options });
        if (options?.enabled === false) return { url: "", missing: false };
        return {
            url: accessStateMock.missing ? "" : accessStateMock.url || fallbackSrc,
            missing: accessStateMock.missing,
        };
    },
    useResourceAccessUrl: (_storageKey: unknown, fallbackSrc = "") => (accessStateMock.missing ? "" : accessStateMock.url || fallbackSrc),
}));

vi.mock("@/shared/media/image-storage", async () => {
    const actual = await vi.importActual<typeof import("@/shared/media/image-storage")>("@/shared/media/image-storage");
    return {
        ...actual,
        previewUrlFor: () => imagePreviewMock.previewUrl,
    };
});

vi.mock("@/features/canvas/services/canvas-image-loader", () => ({
    prepareCanvasImage: (...args: unknown[]) => imagePreviewMock.prepareCanvasImage(...(args as [])),
}));

import { clearCanvasVideoTimeCache, readCanvasVideoTime, rememberCanvasVideoTime } from "@/features/canvas/lib/canvas-video-playback-memory";
import { stopCanvasVideoHoverPreview, VIDEO_HOVER_DELAY_MS } from "@/features/canvas/lib/canvas-video-hover-preview";
import { CanvasMediaRuntimeProvider, type CanvasMediaRuntime } from "./canvas-media-runtime";
import { AudioNodeContent, ImageNodeContent, VideoNodeContent } from "./canvas-node-media-content";

const IDLE_AUDIO_SNAPSHOT = { phase: "idle", currentTimeMs: 0, durationMs: 0 } as const;

function makeRuntime(options: { hasActiveAudio?: () => boolean } = {}): CanvasMediaRuntime {
    return {
        playback: {
            subscribe: () => () => undefined,
            getSnapshot: () => IDLE_AUDIO_SNAPSHOT,
            toggle: vi.fn(),
            seek: vi.fn(),
            stop: vi.fn(),
            hasActiveAudio: options.hasActiveAudio ?? vi.fn(() => false),
            registerExternal: () => () => undefined,
            claimExternal: vi.fn(),
        } as unknown as CanvasMediaRuntime["playback"],
        waveform: {
            load: vi.fn(async () => ({ peaks: [], durationMs: 0 })),
        } as unknown as CanvasMediaRuntime["waveform"],
        persistNodeMetadata: vi.fn(() => true),
    };
}

function makeNode(type: CanvasNodeType, metadata: CanvasNodeData["metadata"]): CanvasNodeData {
    return {
        id: `node-${type}`,
        type,
        title: "测试素材节点",
        position: { x: 0, y: 0 },
        width: 320,
        height: 240,
        metadata,
    };
}

function makeRendererProps(node: CanvasNodeData) {
    return {
        node,
        theme: canvasThemes.light,
        scale: 1,
        isSelected: false,
        isEditingContent: false,
        textareaRef: { current: null },
        onContentChange: vi.fn(),
        onStopEditing: vi.fn(),
        mentionReferences: [],
        isBatchRoot: false,
        batchCount: 0,
        batchExpanded: false,
        batchOpening: false,
        batchRecovering: false,
        onResize: vi.fn(),
    };
}

describe("画布媒体节点 404 / 断链占位（RC-09）", () => {
    test("图片节点资源返回 404 或 img 加载失败时展示「素材已清理」占位态", () => {
        accessStateMock.missing = false;
        accessStateMock.url = "";
        const node = makeNode(CanvasNodeType.Image, {
            content: "https://cdn.example/deleted-404.png",
            storageKey: "resource:missing-img",
            status: "success",
        });

        render(
            <MemoryRouter>
                <ImageNodeContent {...makeRendererProps(node)} />
            </MemoryRouter>,
        );

        const img = screen.getByAltText("测试素材节点");
        fireEvent.error(img);
        expect(screen.getByText("素材已清理")).toBeTruthy();
    });

    test("视频节点遇到 404 断链时展示「素材已清理」占位态", () => {
        accessStateMock.missing = true;
        accessStateMock.url = "";
        const node = makeNode(CanvasNodeType.Video, {
            content: "https://cdn.example/deleted-404.mp4",
            storageKey: "resource:missing-video",
            status: "success",
        });

        render(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={makeRuntime()}>
                    <VideoNodeContent {...makeRendererProps(node)} />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        expect(screen.getByText("素材已清理")).toBeTruthy();
    });

    test("音频节点资源返回 404 时展示「素材已清理」提示并禁用播放", () => {
        accessStateMock.missing = true;
        accessStateMock.url = "";
        const node = makeNode(CanvasNodeType.Audio, {
            content: "https://cdn.example/deleted-404.mp3",
            storageKey: "resource:missing-audio",
            status: "success",
        });

        render(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={makeRuntime()}>
                    <AudioNodeContent {...makeRendererProps(node)} />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        expect(screen.getByRole("alert")).toHaveTextContent("素材已清理");
        expect((screen.getByRole("button", { name: "播放 测试素材节点" }) as HTMLButtonElement).disabled).toBe(true);
    });
});

describe("单实例按需视频激活与远景缩略图护栏 (M1)", () => {
    beforeEach(() => {
        accessStateMock.missing = false;
        accessStateMock.url = "";
        accessStateMock.calls.length = 0;
        imagePreviewMock.previewUrl = undefined;
        imagePreviewMock.prepareCanvasImage.mockReset().mockResolvedValue(undefined);
        clearCanvasVideoTimeCache();
    });

    test("受控未激活态不挂载 <video>，点击播放按钮或选中按 Space 一键请求激活并自动起播", () => {
        const node = makeNode(CanvasNodeType.Video, {
            content: "https://cdn.example/demo.mp4",
            previewContent: "https://cdn.example/demo-poster.jpg",
            durationMs: 15_000,
            status: "success",
        });
        const onMediaPlayRequest = vi.fn();
        const runtime = makeRuntime();

        const { container, rerender } = render(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent
                        {...makeRendererProps(node)}
                        isSelected={true}
                        mediaActive={false}
                        onMediaPlayRequest={onMediaPlayRequest}
                    />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        // 未激活态零 <video> 解码器，展示静态封面与时长徽标
        expect(container.querySelector("video")).toBeNull();
        expect((screen.getByAltText("测试素材节点") as HTMLImageElement).src).toBe("https://cdn.example/demo-poster.jpg");
        expect(screen.getByText("00:15")).toBeInTheDocument();

        // 点击播放按钮请求激活
        fireEvent.click(screen.getByRole("button", { name: "播放" }));
        expect(onMediaPlayRequest).toHaveBeenCalledTimes(1);
        expect(onMediaPlayRequest).toHaveBeenCalledWith(node.id);

        // 选中容器按 Space 也可一键请求激活
        const root = container.firstElementChild as HTMLElement;
        fireEvent.keyDown(root, { code: "Space" });
        expect(onMediaPlayRequest).toHaveBeenCalledTimes(2);

        // 预置记忆进度后切换为激活态：挂载唯一 <video>，onLoadedMetadata 恢复进度并自动 play()，onCanPlay 后封面淡出
        rememberCanvasVideoTime(node.id, "https://cdn.example/demo.mp4", 6.4);
        rerender(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent
                        {...makeRendererProps(node)}
                        isSelected={true}
                        mediaActive={true}
                        onMediaPlayRequest={onMediaPlayRequest}
                    />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        const video = container.querySelector("video") as HTMLVideoElement;
        expect(video).not.toBeNull();
        const playSpy = vi.fn(async () => undefined);
        Object.defineProperty(video, "play", { value: playSpy, configurable: true });
        Object.defineProperty(video, "duration", { value: 15, configurable: true });

        // canplay 前封面保持 opacity-100 防黑屏
        const overlayPoster = container.querySelector("img[aria-hidden='true']") as HTMLImageElement;
        expect(overlayPoster.className).toContain("opacity-100");

        fireEvent.loadedMetadata(video);
        expect(video.currentTime).toBeCloseTo(6.4, 2);
        expect(playSpy).toHaveBeenCalledTimes(1);

        fireEvent.canPlay(video);
        expect(overlayPoster.className).toContain("opacity-0");
    });

    test("激活态失活或失选时记住 currentTime、归还解码器槽位并硬释放 src", () => {
        const node = makeNode(CanvasNodeType.Video, {
            content: "https://cdn.example/release.mp4",
            previewContent: "https://cdn.example/release-poster.jpg",
            durationMs: 20_000,
            status: "success",
        });
        const onMediaPlayRequest = vi.fn();
        const onMediaDeactivate = vi.fn();
        const runtime = makeRuntime();

        const { container, rerender } = render(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent
                        {...makeRendererProps(node)}
                        isSelected={true}
                        mediaActive={true}
                        onMediaPlayRequest={onMediaPlayRequest}
                        onMediaDeactivate={onMediaDeactivate}
                    />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        const video = container.querySelector("video") as HTMLVideoElement;
        expect(video).not.toBeNull();
        const pauseSpy = vi.fn();
        const loadSpy = vi.fn();
        const removeAttrSpy = vi.spyOn(video, "removeAttribute");
        Object.defineProperty(video, "pause", { value: pauseSpy, configurable: true });
        Object.defineProperty(video, "load", { value: loadSpy, configurable: true });
        Object.defineProperty(video, "paused", { value: true, configurable: true });
        video.currentTime = 9.75;

        // 失选且暂停态主动通知父层归还解码器
        rerender(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent
                        {...makeRendererProps(node)}
                        isSelected={false}
                        mediaActive={true}
                        onMediaPlayRequest={onMediaPlayRequest}
                        onMediaDeactivate={onMediaDeactivate}
                    />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );
        expect(onMediaDeactivate).toHaveBeenCalledWith(node.id);

        // 父层将 mediaActive 置为 false 后：cleanup 记住播放进度并调用 pause + removeAttribute('src') + load 硬释放
        rerender(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent
                        {...makeRendererProps(node)}
                        isSelected={false}
                        mediaActive={false}
                        onMediaPlayRequest={onMediaPlayRequest}
                        onMediaDeactivate={onMediaDeactivate}
                    />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        expect(container.querySelector("video")).toBeNull();
        expect(readCanvasVideoTime(node.id, "https://cdn.example/release.mp4")).toBeCloseTo(9.75, 2);
        expect(pauseSpy).toHaveBeenCalled();
        expect(removeAttrSpy).toHaveBeenCalledWith("src");
        expect(loadSpy).toHaveBeenCalled();
    });

    test("远景 renderLOD='preview' 时 ImageNodeContent 锁用缩略图且跳过高清预热，绝不改写 metadata", () => {
        imagePreviewMock.previewUrl = "blob:thumb-small";
        const node = makeNode(CanvasNodeType.Image, {
            content: "https://cdn.example/4k-original.png",
            naturalWidth: 3840,
            naturalHeight: 2160,
            status: "success",
        });

        // scale=3 使 renderedWidth*scale=960 > 768（pickImageSource 本会切高清原图），验证 preview LOD 强制锁用缩略图
        const { rerender } = render(
            <MemoryRouter>
                <ImageNodeContent {...makeRendererProps(node)} scale={3} renderLOD="preview" />
            </MemoryRouter>,
        );

        const img = screen.getByAltText("测试素材节点") as HTMLImageElement;
        expect(img.src).toBe("blob:thumb-small");
        expect(imagePreviewMock.prepareCanvasImage).not.toHaveBeenCalled();
        expect(node.metadata?.content).toBe("https://cdn.example/4k-original.png");

        // 切回 full LOD 后按正常规则升级高清原图并触发预热
        rerender(
            <MemoryRouter>
                <ImageNodeContent {...makeRendererProps(node)} scale={3} renderLOD="full" />
            </MemoryRouter>,
        );
        expect(imagePreviewMock.prepareCanvasImage).toHaveBeenCalledWith(
            "https://cdn.example/4k-original.png",
            expect.any(AbortSignal),
        );
        expect(node.metadata?.content).toBe("https://cdn.example/4k-original.png");
    });

    test("视频激活后在 loadedmetadata 完成前即刻失活，绝不用 currentTime===0 抹零历史进度", () => {
        const node = makeNode(CanvasNodeType.Video, {
            content: "https://cdn.example/quick-switch.mp4",
            previewContent: "https://cdn.example/quick-switch-poster.jpg",
            durationMs: 30_000,
            status: "success",
        });
        const runtime = makeRuntime();
        rememberCanvasVideoTime(node.id, "https://cdn.example/quick-switch.mp4", 14.5);

        const { container, rerender } = render(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent
                        {...makeRendererProps(node)}
                        isSelected={true}
                        mediaActive={true}
                        onMediaPlayRequest={vi.fn()}
                        onMediaDeactivate={vi.fn()}
                    />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        const video = container.querySelector("video") as HTMLVideoElement;
        expect(video).not.toBeNull();
        // 模拟浏览器尚未触发 loadedmetadata：readyState === 0 且 currentTime === 0
        Object.defineProperty(video, "readyState", { value: 0, configurable: true });
        video.currentTime = 0;

        // 立即切走失活：必须完整保留 14.5s 历史进度，绝不抹零
        rerender(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent
                        {...makeRendererProps(node)}
                        isSelected={false}
                        mediaActive={false}
                        onMediaPlayRequest={vi.fn()}
                        onMediaDeactivate={vi.fn()}
                    />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        expect(readCanvasVideoTime(node.id, "https://cdn.example/quick-switch.mp4")).toBeCloseTo(14.5, 2);
    });

    test("未激活视频已有 previewContent 时延迟签发 playback URL（enabled: false），激活后再签发", () => {
        const node = makeNode(CanvasNodeType.Video, {
            storageKey: "resource:vid-lazy",
            content: "https://cdn.example/lazy.mp4",
            previewContent: "https://cdn.example/lazy-poster.jpg",
            durationMs: 12_000,
            status: "success",
        });
        const runtime = makeRuntime();

        const { rerender } = render(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent
                        {...makeRendererProps(node)}
                        isSelected={false}
                        mediaActive={false}
                        onMediaPlayRequest={vi.fn()}
                    />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        expect(accessStateMock.calls.at(-1)?.options).toEqual(expect.objectContaining({ variant: "playback", enabled: false }));

        rerender(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent
                        {...makeRendererProps(node)}
                        isSelected={true}
                        mediaActive={true}
                        onMediaPlayRequest={vi.fn()}
                    />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        expect(accessStateMock.calls.at(-1)?.options).toEqual(expect.objectContaining({ variant: "playback", enabled: true }));
    });
});

function dispatchMousePointerEnter(target: HTMLElement) {
    const event = new Event("pointerenter", { bubbles: false });
    Object.defineProperties(event, {
        pointerType: { value: "mouse" },
        buttons: { value: 0 },
    });
    target.dispatchEvent(event);
}

async function flushMicrotasks() {
    await Promise.resolve();
    await Promise.resolve();
}

describe("视频悬停速览接入、旧按钮移除与只读样片徽标 (M4)", () => {
    beforeEach(() => {
        stopCanvasVideoHoverPreview();
        vi.useRealTimers();
        accessStateMock.missing = false;
        accessStateMock.url = "";
        accessStateMock.calls.length = 0;
        resolveResourceDisplayUrlMock.mockReset().mockImplementation(async (_storageKey, fallback = "") => fallback);
        clearCanvasVideoTimeCache();
    });

    test("低 LOD（hoverPreviewAllowed=false）与激活态（mediaActive=true）绝不触发悬停速览", async () => {
        vi.useFakeTimers();
        try {
            const node = makeNode(CanvasNodeType.Video, {
                storageKey: "resource:vid-hover-lowlod",
                content: "https://cdn.example/lowlod.mp4",
                previewContent: "https://cdn.example/lowlod-poster.jpg",
                durationMs: 10_000,
                status: "success",
            });
            const runtime = makeRuntime();

            const { container, rerender } = render(
                <MemoryRouter>
                    <CanvasMediaRuntimeProvider value={runtime}>
                        <VideoNodeContent
                            {...makeRendererProps(node)}
                            mediaActive={false}
                            hoverPreviewAllowed={false}
                            onMediaPlayRequest={vi.fn()}
                        />
                    </CanvasMediaRuntimeProvider>
                </MemoryRouter>,
            );

            const root = container.firstElementChild as HTMLElement;
            dispatchMousePointerEnter(root);
            vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS + 50);
            await flushMicrotasks();

            expect(container.querySelector('video[data-canvas-hover-preview="true"]')).toBeNull();
            expect(resolveResourceDisplayUrlMock).not.toHaveBeenCalled();

            // 激活态同样不触发悬停速览（主槽位已有唯一 <video>）
            rerender(
                <MemoryRouter>
                    <CanvasMediaRuntimeProvider value={runtime}>
                        <VideoNodeContent
                            {...makeRendererProps(node)}
                            mediaActive={true}
                            hoverPreviewAllowed={true}
                            onMediaPlayRequest={vi.fn()}
                        />
                    </CanvasMediaRuntimeProvider>
                </MemoryRouter>,
            );
            dispatchMousePointerEnter(root);
            vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS + 50);
            await flushMicrotasks();

            expect(container.querySelector('video[data-canvas-hover-preview="true"]')).toBeNull();
            expect(resolveResourceDisplayUrlMock).not.toHaveBeenCalled();
        } finally {
            stopCanvasVideoHoverPreview();
            vi.useRealTimers();
        }
    });

    test("正常态悬停 350ms 触发静音速览并按需签发 playback URL，点播放/放大预览时立刻硬释放且不破坏未激活懒签发", async () => {
        vi.useFakeTimers();
        const playSpy = vi.spyOn(HTMLMediaElement.prototype, "play").mockImplementation(() => Promise.resolve());
        const pauseSpy = vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => undefined);
        const loadSpy = vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => undefined);
        try {
            resolveResourceDisplayUrlMock.mockResolvedValue("https://signed.example/hover-playback.mp4");
            const node = makeNode(CanvasNodeType.Video, {
                storageKey: "resource:vid-hover-ok",
                content: "https://cdn.example/hover.mp4",
                previewContent: "https://cdn.example/hover-poster.jpg",
                durationMs: 12_000,
                status: "success",
            });
            const onMediaPlayRequest = vi.fn();
            const onViewImage = vi.fn();
            const runtime = makeRuntime();

            const { container } = render(
                <MemoryRouter>
                    <CanvasMediaRuntimeProvider value={runtime}>
                        <VideoNodeContent
                            {...makeRendererProps(node)}
                            mediaActive={false}
                            hoverPreviewAllowed={true}
                            onMediaPlayRequest={onMediaPlayRequest}
                            onViewImage={onViewImage}
                        />
                    </CanvasMediaRuntimeProvider>
                </MemoryRouter>,
            );

            // 未悬停前仍遵循懒签发策略，绝不提前请求 playback URL
            expect(accessStateMock.calls.at(-1)?.options).toEqual(expect.objectContaining({ variant: "playback", enabled: false }));
            expect(resolveResourceDisplayUrlMock).not.toHaveBeenCalled();

            const root = container.firstElementChild as HTMLElement;
            dispatchMousePointerEnter(root);
            vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS - 1);
            await flushMicrotasks();
            expect(container.querySelector('video[data-canvas-hover-preview="true"]')).toBeNull();

            vi.advanceTimersByTime(1);
            await flushMicrotasks();

            expect(resolveResourceDisplayUrlMock).toHaveBeenCalledWith("resource:vid-hover-ok", "https://cdn.example/hover.mp4", "playback");
            const hoverVideo = container.querySelector('video[data-canvas-hover-preview="true"]') as HTMLVideoElement | null;
            expect(hoverVideo).not.toBeNull();
            expect(hoverVideo?.muted).toBe(true);
            expect(hoverVideo?.getAttribute("src")).toBe("https://signed.example/hover-playback.mp4");
            expect(playSpy).toHaveBeenCalledTimes(1);

            // 点击播放立即同步硬释放悬停解码器再请求激活主播放槽位
            pauseSpy.mockClear();
            loadSpy.mockClear();
            fireEvent.click(screen.getByRole("button", { name: "播放" }));
            expect(container.querySelector('video[data-canvas-hover-preview="true"]')).toBeNull();
            expect(pauseSpy).toHaveBeenCalled();
            expect(loadSpy).toHaveBeenCalled();
            expect(onMediaPlayRequest).toHaveBeenCalledWith(node.id);

            // 再次悬停触发速览，点放大预览同样同步硬释放悬停解码器
            dispatchMousePointerEnter(root);
            vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS);
            await flushMicrotasks();
            expect(container.querySelector('video[data-canvas-hover-preview="true"]')).not.toBeNull();

            fireEvent.click(screen.getByRole("button", { name: "放大预览" }));
            expect(container.querySelector('video[data-canvas-hover-preview="true"]')).toBeNull();
            expect(onViewImage).toHaveBeenCalledWith(node);
        } finally {
            stopCanvasVideoHoverPreview();
            playSpy.mockRestore();
            pauseSpy.mockRestore();
            loadSpy.mockRestore();
            vi.useRealTimers();
        }
    });

    test("音频播放服务 hasActiveAudio() 返回 true 时直接抑制视频悬停速览（不依赖 DOM 嗅探）", async () => {
        vi.useFakeTimers();
        const hasActiveAudio = vi.fn(() => true);
        try {
            const node = makeNode(CanvasNodeType.Video, {
                content: "https://cdn.example/audio-busy.mp4",
                previewContent: "https://cdn.example/audio-busy-poster.jpg",
                durationMs: 8_000,
                status: "success",
            });
            const runtime = makeRuntime({ hasActiveAudio });

            const { container } = render(
                <MemoryRouter>
                    <CanvasMediaRuntimeProvider value={runtime}>
                        <VideoNodeContent
                            {...makeRendererProps(node)}
                            mediaActive={false}
                            hoverPreviewAllowed={true}
                            onMediaPlayRequest={vi.fn()}
                        />
                    </CanvasMediaRuntimeProvider>
                </MemoryRouter>,
            );

            dispatchMousePointerEnter(container.firstElementChild as HTMLElement);
            vi.advanceTimersByTime(VIDEO_HOVER_DELAY_MS + 50);
            await flushMicrotasks();

            expect(hasActiveAudio).toHaveBeenCalled();
            expect(container.querySelector('video[data-canvas-hover-preview="true"]')).toBeNull();
            expect(resolveResourceDisplayUrlMock).not.toHaveBeenCalled();
        } finally {
            stopCanvasVideoHoverPreview();
            vi.useRealTimers();
        }
    });

    test("彻底移除右上角旧「生成正片」按钮，并在样片节点左上角展示只读「样片」徽标", () => {
        const draftNode = makeNode(CanvasNodeType.Video, {
            content: "https://cdn.example/draft.mp4",
            previewContent: "https://cdn.example/draft-poster.jpg",
            durationMs: 5_000,
            status: "success",
            videoDraft: true,
            videoDraftStage: "draft_ready",
            videoDraftSourceTaskId: "task-draft-1",
        });
        const runtime = makeRuntime();

        const { rerender } = render(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent
                        {...makeRendererProps(draftNode)}
                        mediaActive={false}
                        onMediaPlayRequest={vi.fn()}
                    />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        // 右上角旧按钮绝不存在
        expect(screen.queryByRole("button", { name: /生成正片/ })).toBeNull();
        expect(screen.queryByText("生成正片")).toBeNull();

        // 左上角展示纯只读「样片」徽标
        const badge = screen.getByText("样片");
        expect(badge.tagName).toBe("SPAN");
        expect(badge.closest("button")).toBeNull();
        expect(screen.getByText("00:05")).toBeInTheDocument();

        // 升成片中展示只读「升成片中」徽标
        const upgradingNode = makeNode(CanvasNodeType.Video, {
            content: "https://cdn.example/draft.mp4",
            previewContent: "https://cdn.example/draft-poster.jpg",
            durationMs: 5_000,
            status: "idle",
            videoDraft: false,
            videoDraftStage: "final_generating",
            videoDraftSourceTaskId: "task-draft-1",
        });
        rerender(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent {...makeRendererProps(upgradingNode)} mediaActive={false} onMediaPlayRequest={vi.fn()} />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );
        expect(screen.getByText("升成片中")).toBeInTheDocument();

        // 成片就绪后不展示样片徽标
        const finalNode = makeNode(CanvasNodeType.Video, {
            content: "https://cdn.example/final.mp4",
            previewContent: "https://cdn.example/final-poster.jpg",
            durationMs: 5_000,
            status: "success",
            videoDraft: false,
            videoDraftStage: "final_ready",
            videoDraftResolution: "1080p",
        });
        rerender(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={runtime}>
                    <VideoNodeContent {...makeRendererProps(finalNode)} mediaActive={false} onMediaPlayRequest={vi.fn()} />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );
        expect(screen.queryByText("样片")).toBeNull();
        expect(screen.queryByText("升成片中")).toBeNull();
    });

    test("StrictMode 双挂载与签名直链续期切换后，激活态 <video src> 保持有效不被 cleanup 清空", () => {
        accessStateMock.url = "https://signed.example/video-v1.mp4";
        const node = makeNode(CanvasNodeType.Video, {
            storageKey: "resource:vid-strict",
            content: "/api/v1/resources/vid-strict/content",
            previewContent: "https://cdn.example/poster.jpg",
            durationMs: 8_000,
            status: "success",
        });
        const runtime = makeRuntime();

        const { container, rerender, unmount } = render(
            <StrictMode>
                <MemoryRouter>
                    <CanvasMediaRuntimeProvider value={runtime}>
                        <VideoNodeContent
                            {...makeRendererProps(node)}
                            isSelected={true}
                            mediaActive={true}
                            onMediaPlayRequest={vi.fn()}
                            onMediaDeactivate={vi.fn()}
                        />
                    </CanvasMediaRuntimeProvider>
                </MemoryRouter>
            </StrictMode>,
        );

        const video = container.querySelector("video") as HTMLVideoElement;
        expect(video).not.toBeNull();
        expect(video.getAttribute("src")).toBe("https://signed.example/video-v1.mp4");

        // 模拟预签名直链到期自动续期
        accessStateMock.url = "https://signed.example/video-v2.mp4";
        rerender(
            <StrictMode>
                <MemoryRouter>
                    <CanvasMediaRuntimeProvider value={runtime}>
                        <VideoNodeContent
                            {...makeRendererProps(node)}
                            isSelected={true}
                            mediaActive={true}
                            onMediaPlayRequest={vi.fn()}
                            onMediaDeactivate={vi.fn()}
                        />
                    </CanvasMediaRuntimeProvider>
                </MemoryRouter>
            </StrictMode>,
        );
        expect(video.getAttribute("src")).toBe("https://signed.example/video-v2.mp4");

        unmount();
        expect(video.getAttribute("src")).toBeNull();
    });
});
