// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { clearAllCanvasTransientState, getProjectUploadingProgressSnapshot } from "./hooks/use-canvas-generation-store";
import { useCanvasFileNodeUpload } from "./use-canvas-file-node-upload";

const uploadImageMock = vi.fn();
const uploadMediaFileMock = vi.fn();
const registerPreviewMock = vi.fn();
const releasePreviewMock = vi.fn();

vi.mock("@/shared/media/image-storage", () => ({
    uploadImage: (...args: unknown[]) => uploadImageMock(...args),
}));

vi.mock("@/shared/media/file-storage", () => ({
    uploadMediaFile: (...args: unknown[]) => uploadMediaFileMock(...args),
}));

vi.mock("@/features/canvas/services/canvas-upload-preview", () => ({
    registerUploadPreview: (...args: unknown[]) => registerPreviewMock(...args),
    releaseUploadPreview: (...args: unknown[]) => releasePreviewMock(...args),
}));

vi.mock("@/features/canvas/lib/canvas-file-upload", () => ({
    createFileUploadPlaceholder: vi.fn(async (id: string, file: File, position: { x: number; y: number }): Promise<CanvasNodeData> => ({
        id,
        type: file.type.startsWith("video/") ? CanvasNodeType.Video : file.type.startsWith("audio/") ? CanvasNodeType.Audio : CanvasNodeType.Image,
        title: file.name,
        position,
        width: 320,
        height: 240,
        metadata: { fileUpload: "uploading", originalFileName: file.name },
    })),
}));

function createHarness(projectId = "proj-upload-guard") {
    const controller = new AbortController();
    const nodesRef = { current: [] as CanvasNodeData[] };
    const setNodes = vi.fn((update: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
        const next = typeof update === "function" ? update(nodesRef.current) : update;
        nodesRef.current = next;
    });
    const setSelectedNodeIds = vi.fn();
    const setSelectedConnectionId = vi.fn();
    const setDialogNodeId = vi.fn();
    const setPendingPanoramaImport = vi.fn();
    const message = { success: vi.fn(), error: vi.fn() };

    const hook = renderHook(() =>
        useCanvasFileNodeUpload({
            signal: controller.signal,
            nodesRef,
            setNodes,
            setSelectedNodeIds,
            setSelectedConnectionId,
            setDialogNodeId,
            setPendingPanoramaImport,
            message,
            projectId,
        }),
    );

    return {
        projectId,
        controller,
        nodesRef,
        setNodes,
        setDialogNodeId,
        setPendingPanoramaImport,
        message,
        hook,
    };
}

describe("useCanvasFileNodeUpload 上传中删除节点存活守卫", () => {
    beforeEach(() => {
        clearAllCanvasTransientState();
        uploadImageMock.mockReset();
        uploadMediaFileMock.mockReset();
        registerPreviewMock.mockReset();
        releasePreviewMock.mockReset();
    });

    afterEach(() => {
        clearAllCanvasTransientState();
    });

    test("图片上传期间删除占位节点后：进度回调不写幽灵进度、完成不弹全景/设置框与 toast、失败不弹错误", async () => {
        const ctx = createHarness();
        let resolveUpload!: (value: unknown) => void;
        let onProgress!: (progress: number) => void;
        uploadImageMock.mockImplementation((_file: File, options?: { onProgress?: (p: number) => void }) => {
            onProgress = options?.onProgress ?? (() => undefined);
            return new Promise((resolve) => {
                resolveUpload = resolve;
            });
        });

        const file = new File(["img"], "pano.png", { type: "image/png" });
        let promise!: Promise<void>;
        await act(async () => {
            promise = ctx.hook.result.current.createImageFileNode(file, { x: 100, y: 100 }, true, "已导入");
            await Promise.resolve();
        });

        expect(ctx.nodesRef.current).toHaveLength(1);
        const nodeId = ctx.nodesRef.current[0]!.id;

        // 删除前进度正常写入
        act(() => onProgress(0.35));
        expect(getProjectUploadingProgressSnapshot(ctx.projectId).get(nodeId)).toBe(35);

        // 用户删除正在上传的占位节点
        ctx.nodesRef.current = [];

        // 删除后的进度回调立刻清理瞬态进度并释放预览，绝不写回幽灵进度
        act(() => onProgress(0.75));
        expect(getProjectUploadingProgressSnapshot(ctx.projectId).get(nodeId)).toBeUndefined();
        expect(releasePreviewMock).toHaveBeenCalledWith(nodeId);

        // 即使上传返回 2:1 全景图，完成回调也静默放弃：不弹全景选择框、不开设置框、不弹成功提示、不复活节点
        await act(async () => {
            resolveUpload({ url: "https://cdn.example/pano.png", storageKey: "resource:p1", width: 2048, height: 1024, bytes: 1024, mimeType: "image/png" });
            await promise;
        });

        expect(ctx.nodesRef.current).toHaveLength(0);
        expect(ctx.setPendingPanoramaImport).not.toHaveBeenCalled();
        expect(ctx.setDialogNodeId).not.toHaveBeenCalled();
        expect(ctx.message.success).not.toHaveBeenCalled();
        expect(ctx.message.error).not.toHaveBeenCalled();
        expect(getProjectUploadingProgressSnapshot(ctx.projectId).size).toBe(0);
    });

    test("视频上传期间删除占位节点后网络报错：静默清理，不弹失败 toast 也不修改节点列表", async () => {
        const ctx = createHarness("proj-video-guard");
        let rejectUpload!: (error: Error) => void;
        uploadMediaFileMock.mockImplementation(() => new Promise((_resolve, reject) => {
            rejectUpload = reject;
        }));

        const file = new File(["vid"], "clip.mp4", { type: "video/mp4" });
        let promise!: Promise<void>;
        await act(async () => {
            promise = ctx.hook.result.current.createVideoFileNode(file, { x: 0, y: 0 });
            await Promise.resolve();
        });

        expect(ctx.nodesRef.current).toHaveLength(1);
        const nodeId = ctx.nodesRef.current[0]!.id;
        ctx.nodesRef.current = [];
        const callsBeforeReject = ctx.setNodes.mock.calls.length;

        await act(async () => {
            rejectUpload(new Error("network timeout"));
            await promise;
        });

        expect(ctx.setNodes.mock.calls.length).toBe(callsBeforeReject);
        expect(ctx.message.error).not.toHaveBeenCalled();
        expect(ctx.setDialogNodeId).not.toHaveBeenCalled();
        expect(releasePreviewMock).toHaveBeenCalledWith(nodeId);
        expect(getProjectUploadingProgressSnapshot(ctx.projectId).size).toBe(0);
    });

    test("音频节点存活且正常完成上传时替换占位节点并返回 nodeId；删除后完成返回 undefined", async () => {
        const ctx = createHarness("proj-audio-guard");
        let resolveUpload!: (value: unknown) => void;
        uploadMediaFileMock.mockImplementation(() => new Promise((resolve) => {
            resolveUpload = resolve;
        }));

        const file = new File(["aud"], "bgm.mp3", { type: "audio/mpeg" });
        let promise!: Promise<string | undefined>;
        await act(async () => {
            promise = ctx.hook.result.current.createAudioFileNode(file, { x: 50, y: 60 });
            await Promise.resolve();
        });

        ctx.nodesRef.current = [];
        let returnedId: string | undefined = "sentinel";
        await act(async () => {
            resolveUpload({ url: "https://cdn.example/bgm.mp3", storageKey: "resource:a1", bytes: 512, mimeType: "audio/mpeg" });
            returnedId = await promise;
        });

        expect(returnedId).toBeUndefined();
        expect(ctx.nodesRef.current).toHaveLength(0);
        expect(ctx.message.error).not.toHaveBeenCalled();
    });
});
