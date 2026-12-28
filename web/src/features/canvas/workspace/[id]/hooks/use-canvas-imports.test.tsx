// @vitest-environment jsdom
import type { ChangeEvent } from "react";
import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { createGenerationRuntime } from "@/shared/generation-runtime";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { clearAllCanvasTransientState, getProjectUploadingProgressSnapshot } from "./use-canvas-generation-store";
import { useCanvasImports } from "./use-canvas-imports";

const uploadImageMock = vi.fn();
const uploadMediaFileMock = vi.fn();
const registerPreviewMock = vi.fn();
const releasePreviewMock = vi.fn();

vi.mock("@/shared/media/image-storage", () => ({
    resolveImageUrl: vi.fn(async () => ""),
    uploadImage: (...args: unknown[]) => uploadImageMock(...args),
}));

vi.mock("@/shared/media/file-storage", () => ({
    resolveMediaUrl: vi.fn(async () => ""),
    uploadMediaFile: (...args: unknown[]) => uploadMediaFileMock(...args),
}));

vi.mock("@/features/canvas/services/canvas-upload-preview", () => ({
    registerUploadPreview: (...args: unknown[]) => registerPreviewMock(...args),
    releaseUploadPreview: (...args: unknown[]) => releasePreviewMock(...args),
}));

function makeImageNode(id: string): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: "原图",
        position: { x: 10, y: 20 },
        width: 320,
        height: 240,
        metadata: { content: "https://cdn.example/old.png", storageKey: "resource:old" },
    };
}

function setupImports(initialNodes: CanvasNodeData[], projectId = "proj-import-guard") {
    const controller = new AbortController();
    const nodesRef = { current: initialNodes };
    const setNodes = vi.fn((update: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
        const next = typeof update === "function" ? update(nodesRef.current) : update;
        nodesRef.current = next;
    });
    const setSelectedNodeIds = vi.fn();
    const setSelectedConnectionId = vi.fn();
    const setDialogNodeId = vi.fn();
    const uploadTargetRef = { current: { nodeId: initialNodes[0]?.id } as { nodeId?: string; position?: { x: number; y: number } } | null };
    const message = { info: vi.fn(), warning: vi.fn(), error: vi.fn(), success: vi.fn(), loading: vi.fn(() => vi.fn()) };

    const hook = renderHook(() =>
        useCanvasImports(
            {
                message: message as never,
                containerRef: { current: null },
                imageInputRef: { current: null },
                assetInsertPositionRef: { current: null },
                draggedAssetPayloadRef: { current: null },
                uploadTargetRef,
                config: {} as never,
                updateProject: vi.fn(),
                nodesRef,
                setNodes,
                setInitialAgentRequest: vi.fn(),
                size: { width: 1200, height: 800 },
                setSelectedNodeIds,
                setSelectedConnectionId,
                setAssetPickerOpen: vi.fn(),
                pendingPanoramaImport: null,
                setPendingPanoramaImport: vi.fn(),
                projectLoaded: false,
                setDialogNodeId,
                consumedAgentRequestProjectRef: { current: null },
                generationRuntime: createGenerationRuntime(),
                nodeTaskRunsRef: { current: new Map() },
                projectId,
            },
            {
                signal: controller.signal,
                viewport: {
                    screenToCanvas: () => ({ x: 0, y: 0 }),
                    getCanvasCenter: () => ({ x: 0, y: 0 }),
                },
                createNode: vi.fn(),
            },
        ),
    );

    return {
        projectId,
        nodesRef,
        setNodes,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setDialogNodeId,
        uploadTargetRef,
        message,
        hook,
    };
}

describe("useCanvasImports 目标节点替换上传删节点存活守卫", () => {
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

    test("替换上传进行中删除目标节点：进度不写幽灵进度、完成不改选区也不打开设置框", async () => {
        const ctx = setupImports([makeImageNode("target-1")]);
        let onProgress!: (progress: number) => void;
        let resolveUpload!: (value: unknown) => void;
        uploadImageMock.mockImplementation((_file: File, options?: { onProgress?: (p: number) => void }) => {
            onProgress = options?.onProgress ?? (() => undefined);
            return new Promise((resolve) => {
                resolveUpload = resolve;
            });
        });

        const file = new File(["img"], "replace.png", { type: "image/png" });
        const inputEvent = {
            target: { files: [file], value: "C:\\fakepath\\replace.png" },
        } as unknown as ChangeEvent<HTMLInputElement>;

        let promise!: Promise<void>;
        await act(async () => {
            promise = ctx.hook.result.current.handleImageInputChange(inputEvent);
            await Promise.resolve();
        });

        // 删除前写入正常进度
        act(() => onProgress(0.4));
        expect(getProjectUploadingProgressSnapshot(ctx.projectId).get("target-1")).toBe(40);

        // 用户在上传中途删除目标节点
        ctx.nodesRef.current = [];

        // 进度回调发现目标节点已不存在，立即清理瞬态进度与预览
        act(() => onProgress(0.8));
        expect(getProjectUploadingProgressSnapshot(ctx.projectId).get("target-1")).toBeUndefined();
        expect(releasePreviewMock).toHaveBeenCalledWith("target-1");

        // 上传完成也不改选区、不开设置框、不复活节点
        await act(async () => {
            resolveUpload({ url: "https://cdn.example/new.png", storageKey: "resource:new", width: 800, height: 600, bytes: 100, mimeType: "image/png" });
            await promise;
        });

        expect(ctx.nodesRef.current).toHaveLength(0);
        expect(ctx.setSelectedNodeIds).not.toHaveBeenCalled();
        expect(ctx.setDialogNodeId).not.toHaveBeenCalled();
        expect(ctx.message.error).not.toHaveBeenCalled();
        expect(inputEvent.target.value).toBe("");
    });

    test("替换上传进行中删除目标节点后上传抛错：静默清理且绝不误弹上传失败 toast", async () => {
        const ctx = setupImports([makeImageNode("target-2")], "proj-import-err");
        let rejectUpload!: (error: Error) => void;
        uploadImageMock.mockImplementation(() => new Promise((_resolve, reject) => {
            rejectUpload = reject;
        }));

        const file = new File(["img"], "broken.png", { type: "image/png" });
        const inputEvent = {
            target: { files: [file], value: "broken.png" },
        } as unknown as ChangeEvent<HTMLInputElement>;

        let promise!: Promise<void>;
        await act(async () => {
            promise = ctx.hook.result.current.handleImageInputChange(inputEvent);
            await Promise.resolve();
        });

        ctx.nodesRef.current = [];

        await act(async () => {
            rejectUpload(new Error("upload 500"));
            await promise;
        });

        expect(ctx.nodesRef.current).toHaveLength(0);
        expect(ctx.message.error).not.toHaveBeenCalled();
        expect(releasePreviewMock).toHaveBeenCalledWith("target-2");
        expect(getProjectUploadingProgressSnapshot(ctx.projectId).size).toBe(0);
    });
});
