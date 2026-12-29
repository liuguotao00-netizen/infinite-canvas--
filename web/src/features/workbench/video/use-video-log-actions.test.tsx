// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    confirmHideTasksAndDeleteHistory: vi.fn(async (..._args: unknown[]) => true),
    deleteVideoGenerationLogs: vi.fn(async (..._args: unknown[]) => undefined),
    deleteVideoGenerationTask: vi.fn(async (..._args: unknown[]) => undefined),
    deleteStoredMedia: vi.fn(async (..._args: unknown[]) => undefined),
    deleteStoredImages: vi.fn(async (..._args: unknown[]) => undefined),
    writeGenerationHistoryTombstones: vi.fn(async (..._args: unknown[]) => undefined),
    logStoreRemoveItem: vi.fn(async (..._args: unknown[]) => undefined),
    insertOrReturnAsset: vi.fn(async (..._args: unknown[]) => ({ asset: { id: "asset-v1" }, created: true })),
}));

vi.mock("@/shared/lib/generation-history-hide", () => ({
    confirmHideTasksAndDeleteHistory: (...args: unknown[]) => mocks.confirmHideTasksAndDeleteHistory(...args),
}));

vi.mock("@/shared/api/generation-logs", () => ({
    deleteVideoGenerationLogs: (...args: unknown[]) => mocks.deleteVideoGenerationLogs(...args),
}));

vi.mock("@/shared/api/video", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/video")>("@/shared/api/video");
    return {
        ...actual,
        deleteVideoGenerationTask: (...args: unknown[]) => mocks.deleteVideoGenerationTask(...args),
    };
});

vi.mock("@/shared/media/file-storage", async () => {
    const actual = await vi.importActual<typeof import("@/shared/media/file-storage")>("@/shared/media/file-storage");
    return {
        ...actual,
        deleteStoredMedia: (...args: unknown[]) => mocks.deleteStoredMedia(...args),
    };
});

vi.mock("@/shared/media/image-storage", async () => {
    const actual = await vi.importActual<typeof import("@/shared/media/image-storage")>("@/shared/media/image-storage");
    return {
        ...actual,
        deleteStoredImages: (...args: unknown[]) => mocks.deleteStoredImages(...args),
    };
});

vi.mock("@/shared/lib/generation-history-tombstones", async () => {
    const actual = await vi.importActual<typeof import("@/shared/lib/generation-history-tombstones")>(
        "@/shared/lib/generation-history-tombstones",
    );
    return {
        ...actual,
        writeGenerationHistoryTombstones: (...args: unknown[]) => mocks.writeGenerationHistoryTombstones(...args),
    };
});

vi.mock("@/shared/runtime-bridge", async () => {
    const actual = await vi.importActual<typeof import("@/shared/runtime-bridge")>("@/shared/runtime-bridge");
    return {
        ...actual,
        insertOrReturnAsset: (...args: unknown[]) => mocks.insertOrReturnAsset(...args),
    };
});

vi.mock("@/features/workbench/services/generation-history/video-history", async () => {
    const actual = await vi.importActual<typeof import("@/features/workbench/services/generation-history/video-history")>(
        "@/features/workbench/services/generation-history/video-history",
    );
    return {
        ...actual,
        logStore: { ...actual.logStore, removeItem: mocks.logStoreRemoveItem },
    };
});

import { defaultConfig } from "@/shared/lib/model-config-pure";
import type { GenerationLog, GenerationResult } from "@/features/workbench/services/generation-history/video-workbench-types";
import type { VideoPageState } from "./use-video-page-state";
import { useVideoLogActions } from "./use-video-log-actions";
import { useVideoHistoryActions } from "./use-video-history-actions";
import { useVideoResultActions } from "./use-video-result-actions";

function makeBaseConfig(videoMode = ""): GenerationLog["config"] {
    return {
        activeChannelId: "ch-1",
        videoChannelId: "ch-1",
        model: "seedance-2.5",
        videoModel: "seedance-2.5",
        size: "16:9",
        vquality: "720p",
        videoSeconds: "5",
        videoMode,
        videoNegativePrompt: "",
        videoMultiShot: "false",
        videoShotType: "intelligence",
        videoMultiPrompt: [],
        videoElementList: [],
        videoGenerateAudio: "false",
        videoWatermark: "false",
        videoCharacterOrientation: "video",
    };
}

function makeLog(id: string, prompt: string, videoMode = ""): GenerationLog {
    return {
        id,
        createdAt: 1_700_000_000_000,
        title: prompt,
        prompt,
        time: "2026/12/28 10:00:00",
        model: "seedance-2.5",
        config: makeBaseConfig(videoMode),
        references: [],
        firstFrame: null,
        lastFrame: null,
        videoReferences: [],
        audioReferences: [],
        durationMs: 2000,
        status: "成功",
        task: { id: `task-${id}`, status: "succeeded", model: "seedance-2.5" },
        video: {
            id: `video-${id}`,
            url: `/api/resources/v-${id}/file`,
            storageKey: `resource:v-${id}`,
            durationMs: 5000,
            width: 1280,
            height: 720,
            bytes: 1024,
            mimeType: "video/mp4",
        },
    };
}

beforeEach(() => {
    mocks.confirmHideTasksAndDeleteHistory.mockClear().mockResolvedValue(true);
    mocks.deleteVideoGenerationLogs.mockClear();
    mocks.deleteVideoGenerationTask.mockClear();
    mocks.deleteStoredMedia.mockClear();
    mocks.deleteStoredImages.mockClear();
    mocks.writeGenerationHistoryTombstones.mockClear();
    mocks.logStoreRemoveItem.mockClear();
    mocks.insertOrReturnAsset.mockClear();
});

describe("视频工作台周边交互 Bug 回归验证（P1-11）", () => {
    test("deleteSelectedLogs 使用参数 ids 移除结果卡，且删除当前 previewLog 时保留其他在途 pending/stopping 任务", async () => {
        const previewLog = makeLog("log-preview", "要删除的预览日志");
        const otherLog = makeLog("log-other", "保留的日志");
        const previewResult: GenerationResult = {
            id: "log-preview",
            taskLogId: "log-preview",
            status: "success",
            createdAt: 1,
            prompt: "要删除的预览日志",
            model: "seedance-2.5",
            config: makeBaseConfig(),
            references: [],
            firstFrame: null,
            lastFrame: null,
            videoReferences: [],
            audioReferences: [],
            task: previewLog.task,
            video: previewLog.video,
        };
        const pendingResult: GenerationResult = {
            id: "log-pending",
            taskLogId: "log-pending",
            status: "pending",
            createdAt: 2,
            prompt: "仍在生成中的任务",
            model: "seedance-2.5",
            config: makeBaseConfig(),
            references: [],
            firstFrame: null,
            lastFrame: null,
            videoReferences: [],
            audioReferences: [],
        };
        const stoppingResult: GenerationResult = {
            id: "log-stopping",
            taskLogId: "log-stopping",
            status: "stopping",
            createdAt: 3,
            prompt: "正在停止中的任务",
            model: "seedance-2.5",
            config: makeBaseConfig(),
            references: [],
            firstFrame: null,
            lastFrame: null,
            videoReferences: [],
            audioReferences: [],
        };
        const staleSuccessResult: GenerationResult = {
            ...previewResult,
            id: "log-other-success",
            taskLogId: "log-other",
        };

        let currentResults: GenerationResult[] = [previewResult, pendingResult, stoppingResult, staleSuccessResult];
        const setResults = vi.fn((updater: GenerationResult[] | ((prev: GenerationResult[]) => GenerationResult[])) => {
            currentResults = typeof updater === "function" ? updater(currentResults) : updater;
        });
        const setPreviewLog = vi.fn();

        const state = {
            message: { error: vi.fn(), warning: vi.fn(), success: vi.fn() },
            modal: {},
            updateConfig: vi.fn(),
            token: "user-1",
            setPrompt: vi.fn(),
            setNegativePrompt: vi.fn(),
            results: currentResults,
            setResults,
            logs: [previewLog, otherLog],
            setLogs: vi.fn(),
            // 故意让闭包 selectedLogIds 为空，验证按参数 ids 生效！
            selectedLogIds: [],
            setSelectedLogIds: vi.fn(),
            previewLog,
            setPreviewLog,
            videoTaskRunsRef: { current: new Map() },
            logsRef: { current: [previewLog, otherLog] },
            effectiveConfigRef: { current: defaultConfig },
            usesBackendVideoTasks: () => false,
            references: [],
            setReferences: vi.fn(),
            firstFrame: null,
            setFirstFrame: vi.fn(),
            lastFrame: null,
            setLastFrame: vi.fn(),
            videoReferences: [],
            setVideoReferences: vi.fn(),
            audioReferences: [],
            setAudioReferences: vi.fn(),
        } as unknown as VideoPageState;

        const { result } = renderHook(() => useVideoLogActions(state));
        await act(async () => {
            await result.current.deleteSelectedLogs(["log-preview"]);
        });

        expect(setPreviewLog).toHaveBeenCalledWith(null);
        expect(currentResults.map((item) => item.id)).toEqual(["log-pending", "log-stopping"]);
    });

    test("saveResultToAssets 优先取 log/result 自身 prompt，不串用输入框草稿；载入普通视频历史/结果显式退出 draft 模式", () => {
        const normalLog = makeLog("log-normal", "雪山日出延时摄影", "");
        const normalResult: GenerationResult = {
            id: "res-normal",
            taskLogId: "log-normal",
            status: "success",
            createdAt: 1,
            prompt: "雪山日出延时摄影",
            model: "seedance-2.5",
            config: makeBaseConfig(""),
            references: [],
            firstFrame: null,
            lastFrame: null,
            videoReferences: [],
            audioReferences: [],
            task: normalLog.task,
            video: normalLog.video,
        };
        const updateConfig = vi.fn();
        const state = {
            message: { error: vi.fn(), warning: vi.fn(), success: vi.fn(), loading: vi.fn(() => vi.fn()) },
            effectiveConfig: { ...defaultConfig, videoMode: "draft" },
            videoConfig: { ...defaultConfig, videoMode: "draft" },
            model: "seedance-2.5",
            updateConfig,
            isAiConfigReady: () => true,
            prompt: "用户正在写的新草稿（不应串入素材）",
            setPrompt: vi.fn(),
            setNegativePrompt: vi.fn(),
            results: [normalResult],
            setResults: vi.fn(),
            logs: [normalLog],
            setLogs: vi.fn(),
            setAssetPickerOpen: vi.fn(),
            assetPickerTarget: null,
            elementPickerIndex: 0,
            setPreviewLog: vi.fn(),
            generationRuntime: { isPolling: () => false },
            videoTaskRunsRef: { current: new Map() },
            historySyncRef: { current: Promise.resolve() },
            logsRef: { current: [normalLog] },
            effectiveConfigRef: { current: { ...defaultConfig, videoMode: "draft" } },
            usesBackendVideoTasks: () => true,
            references: [],
            setReferences: vi.fn(),
            firstFrame: null,
            setFirstFrame: vi.fn(),
            lastFrame: null,
            setLastFrame: vi.fn(),
            videoReferences: [],
            setVideoReferences: vi.fn(),
            audioReferences: [],
            setAudioReferences: vi.fn(),
        } as unknown as VideoPageState;

        const { result } = renderHook(() => {
            const logActions = useVideoLogActions(state);
            const resultActions = useVideoResultActions({
                state,
                logActions,
                refActions: { updateElementReferences: vi.fn() } as never,
            });
            const historyActions = useVideoHistoryActions({
                state,
                logActions,
                generationActions: {
                    buildRequestSnapshot: vi.fn(),
                    isSubmittingGeneration: () => false,
                    submitGenerationSnapshot: vi.fn(),
                } as never,
                resultActions,
            });
            return { resultActions, historyActions };
        });

        act(() => {
            result.current.resultActions.saveResultToAssets(normalLog.video!);
        });
        expect(mocks.insertOrReturnAsset).toHaveBeenCalledWith(
            expect.objectContaining({
                task: expect.objectContaining({
                    prompt: "雪山日出延时摄影",
                }),
            }),
        );

        act(() => {
            result.current.historyActions.previewGenerationLog(normalLog);
        });
        expect(updateConfig).toHaveBeenCalledWith("videoMode", "");

        updateConfig.mockClear();
        act(() => {
            result.current.resultActions.previewGenerationResult(normalResult);
        });
        expect(updateConfig).toHaveBeenCalledWith("videoMode", "");
    });
});
