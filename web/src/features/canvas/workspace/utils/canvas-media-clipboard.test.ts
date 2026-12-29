import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const mocks = vi.hoisted(() => ({
    saveAs: vi.fn(),
    resolveImageUrl: vi.fn(),
    resolveMediaUrl: vi.fn(),
}));

vi.mock("file-saver", () => ({
    saveAs: mocks.saveAs,
}));

vi.mock("@/shared/media/image-storage", () => ({
    getProxyUrl: (url: string) => url,
    resolveImageUrl: mocks.resolveImageUrl,
}));

vi.mock("@/shared/media/file-storage", () => ({
    resolveMediaUrl: mocks.resolveMediaUrl,
}));

import { batchDownloadCanvasNodesMedia, copyImageUrlAsPngToClipboard } from "./canvas-media-clipboard";

describe("canvas-media-clipboard", () => {
    const originalImage = globalThis.Image;
    const originalClipboardItem = globalThis.ClipboardItem;
    const originalClipboard = navigator.clipboard;

    beforeEach(() => {
        mocks.saveAs.mockReset();
        mocks.resolveImageUrl.mockReset();
        mocks.resolveMediaUrl.mockReset();
    });

    afterEach(() => {
        globalThis.Image = originalImage;
        globalThis.ClipboardItem = originalClipboardItem;
        Object.defineProperty(navigator, "clipboard", {
            configurable: true,
            value: originalClipboard,
        });
        vi.restoreAllMocks();
    });

    test("copyImageUrlAsPngToClipboard 绘制离屏 Canvas 并写入 image/png 到剪贴板", async () => {
        const writeMock = vi.fn(async () => undefined);
        Object.defineProperty(navigator, "clipboard", {
            configurable: true,
            value: { write: writeMock },
        });

        class MockClipboardItem {
            items: Record<string, Blob>;
            constructor(items: Record<string, Blob>) {
                this.items = items;
            }
        }
        globalThis.ClipboardItem = MockClipboardItem as unknown as typeof ClipboardItem;

        class MockImage {
            crossOrigin = "";
            naturalWidth = 640;
            naturalHeight = 360;
            onload: (() => void) | null = null;
            onerror: (() => void) | null = null;
            set src(_value: string) {
                queueMicrotask(() => this.onload?.());
            }
        }
        globalThis.Image = MockImage as unknown as typeof Image;

        const drawImage = vi.fn();
        vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
            drawImage,
        } as unknown as CanvasRenderingContext2D);
        vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation((cb, type) => {
            cb(new Blob(["png-bytes"], { type: type || "image/png" }));
        });

        await copyImageUrlAsPngToClipboard("https://cdn.example/sample.webp");

        expect(drawImage).toHaveBeenCalledTimes(1);
        expect(writeMock).toHaveBeenCalledTimes(1);
        const firstArg = (writeMock.mock.calls as unknown[][])[0]?.[0] as unknown[];
        const writtenItem = firstArg[0] as unknown as MockClipboardItem;
        expect(writtenItem.items["image/png"]).toBeInstanceOf(Blob);
        expect(writtenItem.items["image/png"].type).toBe("image/png");
    });

    test("copyImageUrlAsPngToClipboard 在空地址时拒绝", async () => {
        await expect(copyImageUrlAsPngToClipboard("   ")).rejects.toThrow("图片地址为空");
    });

    test("batchDownloadCanvasNodesMedia 顺序下载图片/视频/音频并跳过非媒体或空节点", async () => {
        mocks.resolveImageUrl.mockResolvedValue("https://cdn.example/img1.png");
        mocks.resolveMediaUrl
            .mockResolvedValueOnce("https://cdn.example/clip.mp4")
            .mockResolvedValueOnce("https://cdn.example/bgm.mp3");

        const nodes: CanvasNodeData[] = [
            {
                id: "n-img",
                type: CanvasNodeType.Image,
                title: "封面图",
                position: { x: 0, y: 0 },
                width: 300,
                height: 300,
                metadata: { storageKey: "resource:img1", mimeType: "image/png" },
            },
            {
                id: "n-text",
                type: CanvasNodeType.Text,
                title: "说明文字",
                position: { x: 0, y: 0 },
                width: 300,
                height: 150,
                metadata: { content: "纯文本" },
            },
            {
                id: "n-video",
                type: CanvasNodeType.Video,
                title: "镜头/A",
                position: { x: 0, y: 0 },
                width: 400,
                height: 225,
                metadata: { storageKey: "resource:vid1", mimeType: "video/mp4" },
            },
            {
                id: "n-empty-audio",
                type: CanvasNodeType.Audio,
                title: "空音频",
                position: { x: 0, y: 0 },
                width: 300,
                height: 120,
                metadata: {},
            },
            {
                id: "n-audio",
                type: CanvasNodeType.Audio,
                title: "配乐",
                position: { x: 0, y: 0 },
                width: 300,
                height: 120,
                metadata: { storageKey: "resource:aud1", mimeType: "audio/mpeg" },
            },
        ];

        const progressCalls: number[] = [];
        const fixedDate = new Date(2026, 11, 29);
        const result = await batchDownloadCanvasNodesMedia(nodes, {
            throttleMs: 0,
            projectTitle: "分镜/项目",
            date: fixedDate,
            onProgress: (done) => progressCalls.push(done),
        });

        expect(result).toEqual({ downloaded: 3, skipped: 2 });
        expect(progressCalls).toEqual([1, 2, 3, 4, 5]);
        expect(mocks.saveAs).toHaveBeenNthCalledWith(1, "https://cdn.example/img1.png", "分镜_项目_封面图_20261229.png");
        expect(mocks.saveAs).toHaveBeenNthCalledWith(2, "https://cdn.example/clip.mp4", "分镜_项目_镜头_A_20261229.mp4");
        expect(mocks.saveAs).toHaveBeenNthCalledWith(3, "https://cdn.example/bgm.mp3", "分镜_项目_配乐_20261229.mp3");
    });

    test("batchDownloadCanvasNodesMedia 跳过图层合成中的图片节点", async () => {
        mocks.resolveImageUrl.mockResolvedValue("https://cdn.example/layer.png");
        const updatingNode: CanvasNodeData = {
            id: "n-updating",
            type: CanvasNodeType.Image,
            title: "拆层合成中",
            position: { x: 0, y: 0 },
            width: 300,
            height: 300,
            metadata: { storageKey: "resource:img2", imageLayerGroup: { layers: [], compositeStatus: "updating" } },
        };
        const result = await batchDownloadCanvasNodesMedia([updatingNode], { throttleMs: 0 });
        expect(result).toEqual({ downloaded: 0, skipped: 1 });
        expect(mocks.saveAs).not.toHaveBeenCalled();
    });

    test("batchDownloadCanvasNodesMedia 提供 downloadNode 时委托单源下载端口并过滤不可下载节点", async () => {
        const downloadNode = vi.fn(async () => undefined);
        const nodes: CanvasNodeData[] = [
            {
                id: "n-img",
                type: CanvasNodeType.Image,
                title: "成图",
                position: { x: 0, y: 0 },
                width: 300,
                height: 300,
                metadata: { storageKey: "resource:img1", imageOutputFormat: "webp" },
            },
            {
                id: "n-updating",
                type: CanvasNodeType.Image,
                title: "合成中",
                position: { x: 0, y: 0 },
                width: 300,
                height: 300,
                metadata: { storageKey: "resource:img2", imageLayerGroup: { layers: [], compositeStatus: "updating" } },
            },
        ];
        const result = await batchDownloadCanvasNodesMedia(nodes, { throttleMs: 0, downloadNode });
        expect(result).toEqual({ downloaded: 1, skipped: 1 });
        expect(downloadNode).toHaveBeenCalledTimes(1);
        expect(downloadNode).toHaveBeenCalledWith(nodes[0]);
        expect(mocks.saveAs).not.toHaveBeenCalled();
    });
});
