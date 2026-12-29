import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

const createCanvasImageTask = vi.fn();
const uploadImage = vi.fn();
const createVideoGenerationTask = vi.fn();
const navigate = vi.fn();
const logStoreSetItem = vi.fn();
const readStoredLogs = vi.fn();

vi.mock("react-router", () => ({
    useNavigate: () => navigate,
}));

vi.mock("@/shared/hooks/use-copy-text", () => ({
    useCopyText: () => vi.fn(),
}));

vi.mock("@/shared/auth/auth-gate", () => ({
    LOGIN_REQUIRED_MESSAGE: "请先登录",
    usesAccountProxy: () => true,
}));

vi.mock("@/shared/runtime-bridge", () => ({
    createCanvasImageTask: (...args: unknown[]) => createCanvasImageTask(...args),
    insertOrReturnAsset: vi.fn(),
}));

vi.mock("@/shared/media/image-storage", () => ({
    imageToDataUrl: vi.fn(),
    readRemoteImageFile: vi.fn(),
    uploadImage: (...args: unknown[]) => uploadImage(...args),
}));

vi.mock("@/shared/api/video", () => ({
    createVideoGenerationTask: (...args: unknown[]) => createVideoGenerationTask(...args),
}));

vi.mock("@/shared/auth/auth-session", () => ({
    refreshCurrentUser: vi.fn().mockResolvedValue(undefined),
}));

vi.mock("@/shared/lib/video-request-snapshot", () => ({
    buildVideoRequestSnapshot: ({ promptText, configValue, modelValue, taskCountValue }: any) => ({
        plan: { workflowSelected: false, effectiveCounts: { image: 0, video: 0, audio: 0 } },
        issues: [],
        snapshot: {
            workflow: false,
            text: promptText.trim(),
            model: modelValue,
            config: configValue,
            references: [],
            firstFrame: null,
            lastFrame: null,
            videoReferences: [],
            audioReferences: [],
            taskCount: taskCountValue || 1,
        },
    }),
}));

vi.mock("@/features/workbench/services/generation-history/video-history", async () => {
    const actual = await vi.importActual<typeof import("@/features/workbench/services/generation-history/video-history")>(
        "@/features/workbench/services/generation-history/video-history",
    );
    return {
        ...actual,
        logStore: { setItem: (...args: unknown[]) => logStoreSetItem(...args) },
        readStoredLogs: (...args: unknown[]) => readStoredLogs(...args),
    };
});

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { useImageGenerationActions } from "./image/use-image-generation-actions";
import { useVideoGenerationActions } from "./video/use-video-generation-actions";

beforeEach(() => {
    createCanvasImageTask.mockReset();
    uploadImage.mockReset();
    createVideoGenerationTask.mockReset();
    navigate.mockReset();
    logStoreSetItem.mockReset();
    logStoreSetItem.mockResolvedValue(undefined);
    readStoredLogs.mockReset();
    readStoredLogs.mockResolvedValue([]);
});

describe("工作台同步 submittingRef 防 Double Submit 锁", () => {
    test("生图工作台双击 generate 与 submitAnnotationEdit 在请求在途期间只建单一次，完成后可再次提交", async () => {
        let resolveFirstTask: (value: unknown) => void = () => undefined;
        createCanvasImageTask
            .mockImplementationOnce(() => new Promise((resolve) => { resolveFirstTask = resolve; }))
            .mockResolvedValueOnce({ id: "img-task-2", status: "queued", progress: 0 });
        uploadImage.mockResolvedValue({ mimeType: "image/png", url: "https://cdn.example/mask.png", storageKey: "k1" });

        const config = {
            ...defaultConfig,
            model: "gpt-image-1",
            imageModel: "gpt-image-1",
            imageChannelId: "ch-1",
            activeChannelId: "ch-1",
            count: "1",
            publicChannels: [
                {
                    id: "ch-1",
                    name: "测试渠道",
                    enabled: true,
                    models: ["gpt-image-1"],
                    modelCosts: [
                        {
                            model: "gpt-image-1",
                            capability: "image" as const,
                            protocol: "demo-image",
                            capabilityConfig: {
                                version: 1,
                                image: {
                                    size: { parameter: "size", values: ["1:1"], default: "1:1", allowCustom: false },
                                    quality: { supported: false, values: [], default: "auto" },
                                    resolution: { supported: false, values: [], default: "" },
                                    transparentBackground: { supported: false },
                                    maxOutputs: 1,
                                    references: { maxImages: 1, maskSupported: false },
                                },
                            },
                        },
                    ],
                },
            ],
        };
        const message = { success: vi.fn(), error: vi.fn(), warning: vi.fn() };
        const { result } = renderHook(() =>
            useImageGenerationActions({
                message,
                effectiveConfig: config,
                effectiveConfigRef: { current: config },
                config: { count: "1" },
                model: "gpt-image-1",
                prompt: "一只赛博柴犬",
                references: [],
                token: "user-1",
                generationCount: 1,
                isAiConfigReady: () => true,
                openConfigDialog: vi.fn(),
                updateConfig: vi.fn(),
                activeResultCategoryId: null,
                annotationEditTarget: {
                    image: { id: "img-1", dataUrl: "https://cdn.example/origin.png", mimeType: "image/png", durationMs: 100, width: 1024, height: 1024, bytes: 1024 },
                    model: "gpt-image-1",
                    channelId: "ch-1",
                    quality: "auto",
                    size: "1:1",
                    open: true,
                },
                setPrompt: vi.fn(),
                setReferences: vi.fn(),
                logs: [],
                results: [],
                setResults: vi.fn(),
                setNow: vi.fn(),
                setSelectedLogIds: vi.fn(),
                setPreviewLog: vi.fn(),
                setAnnotationEditTarget: vi.fn(),
                saveLog: vi.fn().mockResolvedValue(undefined),
            }),
        );

        let firstCall!: Promise<void>;
        await act(async () => {
            firstCall = result.current.generate();
            const duplicateCall = result.current.generate();
            const annotationDuringBusy = result.current.submitAnnotationEdit({
                prompt: "把背景改成星空",
                sourceDataUrl: "data:image/png;base64,SRC",
                annotatedDataUrl: "data:image/png;base64,AAA",
                compositeDataUrl: "data:image/png;base64,AAA",
                model: "gpt-image-1",
                channelId: "ch-1",
            });
            await Promise.all([duplicateCall, annotationDuringBusy]);
        });
        expect(createCanvasImageTask).toHaveBeenCalledTimes(1);
        expect(uploadImage).not.toHaveBeenCalled();

        await act(async () => {
            resolveFirstTask({ id: "img-task-1", status: "queued", progress: 0 });
            await firstCall;
        });

        await act(async () => {
            await result.current.submitAnnotationEdit({
                prompt: "把背景改成星空",
                sourceDataUrl: "data:image/png;base64,SRC",
                annotatedDataUrl: "data:image/png;base64,AAA",
                compositeDataUrl: "data:image/png;base64,AAA",
                model: "gpt-image-1",
                channelId: "ch-1",
            });
        });
        expect(uploadImage).toHaveBeenCalledTimes(1);
        expect(createCanvasImageTask).toHaveBeenCalledTimes(2);
    });

    test("视频工作台双击 generate 在提交在途期间只建单一次", async () => {
        let resolveFirstVideo: (value: unknown) => void = () => undefined;
        createVideoGenerationTask
            .mockImplementationOnce(() => new Promise((resolve) => { resolveFirstVideo = resolve; }))
            .mockResolvedValueOnce({ task: { id: "vid-task-2", status: "queued", progress: 0 } });

        const videoConfig = { ...defaultConfig, model: "veo-3", videoModel: "veo-3" };
        const state: any = {
            message: { success: vi.fn(), error: vi.fn(), warning: vi.fn() },
            videoConfig,
            isAiConfigReady: () => true,
            openConfigDialog: vi.fn(),
            token: "user-1",
            prompt: "无人机穿过霓虹峡谷",
            setPrompt: vi.fn(),
            negativePrompt: "",
            setResults: vi.fn(),
            setLogs: vi.fn(),
            setRunning: vi.fn(),
            setNow: vi.fn(),
            setPreviewLog: vi.fn(),
            taskCount: 1,
            videoTaskRunsRef: { current: new Map() },
            workflowSubmissionRef: { current: 0 },
            model: "veo-3",
            usesBackendVideoTasks: () => true,
            references: [],
            firstFrame: null,
            lastFrame: null,
            videoReferences: [],
            audioReferences: [],
        };
        const logActions: any = {
            persistVideoLog: vi.fn().mockResolvedValue(undefined),
            saveGenerationLog: vi.fn().mockResolvedValue(undefined),
        };

        const { result } = renderHook(() => useVideoGenerationActions({ state, logActions }));

        let firstCall!: Promise<void>;
        await act(async () => {
            firstCall = result.current.generate();
            const duplicateCall = result.current.generate();
            await duplicateCall;
        });
        expect(result.current.isSubmittingGeneration()).toBe(true);
        expect(createVideoGenerationTask).toHaveBeenCalledTimes(1);

        await act(async () => {
            resolveFirstVideo({ task: { id: "vid-task-1", status: "queued", progress: 0 } });
            await firstCall;
        });
        expect(result.current.isSubmittingGeneration()).toBe(false);

        await act(async () => {
            await result.current.generate();
        });
        expect(createVideoGenerationTask).toHaveBeenCalledTimes(2);
    });
});
