// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import type { GenerationLog } from "@/features/workbench/services/generation-history/video-workbench-types";

const mocks = vi.hoisted(() => ({
    createVideoGenerationTask: vi.fn(),
    logStoreSetItem: vi.fn(async () => undefined),
    readStoredLogs: vi.fn(async () => []),
}));

vi.mock("@/shared/api/video", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/video")>("@/shared/api/video");
    return {
        ...actual,
        createVideoGenerationTask: (...args: unknown[]) => mocks.createVideoGenerationTask(...args),
    };
});

vi.mock("@/shared/auth/auth-session", () => ({
    refreshCurrentUser: vi.fn(async () => undefined),
}));

vi.mock("@/features/workbench/services/generation-history/video-history", async () => {
    const actual = await vi.importActual<typeof import("@/features/workbench/services/generation-history/video-history")>(
        "@/features/workbench/services/generation-history/video-history",
    );
    return {
        ...actual,
        logStore: { ...actual.logStore, setItem: mocks.logStoreSetItem },
        readStoredLogs: mocks.readStoredLogs,
    };
});

import { useVideoGenerationActions } from "./use-video-generation-actions";
import { useVideoHistoryActions } from "./use-video-history-actions";
import type { VideoPageState } from "./use-video-page-state";
import type { VideoLogActions } from "./use-video-log-actions";
import type { VideoResultActions } from "./use-video-result-actions";

function draftConfig(): AiConfig {
    return {
        ...defaultConfig,
        model: "seedance-2.5",
        videoModel: "seedance-2.5",
        videoChannelId: "ch-sd25",
        activeChannelId: "ch-sd25",
        vquality: "480p",
        videoMode: "draft",
        publicChannels: [
            {
                id: "ch-sd25",
                name: "Seedance 2.5",
                models: ["seedance-2.5"],
                modelCosts: [
                    {
                        model: "seedance-2.5",
                        capability: "video",
                        capabilityConfig: {
                            video: {
                                operations: ["text_to_video", "image_to_video", "reference_to_video"],
                                defaultOperation: "reference_to_video",
                                resolutions: ["480p", "720p", "1080p", "4k"],
                                ratios: ["16:9"],
                                duration: { values: [5] },
                                references: { maxImages: 4, maxVideos: 1, maxAudios: 1 },
                                draft: { resolution: "480p", finalResolutions: ["720p", "1080p", "4k"], referenceOnly: true },
                            },
                        },
                    },
                ],
            },
        ],
    };
}

function makeHarness(config: AiConfig, references: ReferenceImage[] = []) {
    const state = {
        message: { error: vi.fn(), warning: vi.fn(), success: vi.fn(), info: vi.fn() },
        effectiveConfig: config,
        updateConfig: vi.fn(),
        videoConfig: config,
        isAiConfigReady: () => true,
        openConfigDialog: vi.fn(),
        token: "user-1",
        prompt: "",
        setPrompt: vi.fn(),
        negativePrompt: "",
        setNegativePrompt: vi.fn(),
        setResults: vi.fn(),
        setLogs: vi.fn(),
        setRunning: vi.fn(),
        setNow: vi.fn(),
        setPreviewLog: vi.fn(),
        taskCount: 1,
        generationRuntime: { isPolling: () => false },
        videoTaskRunsRef: { current: new Map() },
        workflowSubmissionRef: { current: 0 },
        logsRef: { current: [] as GenerationLog[] },
        effectiveConfigRef: { current: config },
        model: "seedance-2.5",
        usesBackendVideoTasks: () => true,
        references,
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

    const logActions = {
        persistVideoLog: vi.fn(async () => undefined),
        saveGenerationLog: vi.fn(async () => undefined),
        finalizeGenerationLog: vi.fn(async () => undefined),
    } as unknown as VideoLogActions;

    const resultActions = {
        stopVideoTask: vi.fn(async () => undefined),
    } as unknown as VideoResultActions;

    return { state, logActions, resultActions };
}

describe("视频工作台样片 referenceOnly 与多分辨率升成片动作", () => {
    beforeEach(() => {
        mocks.createVideoGenerationTask.mockReset().mockResolvedValue({
            task: { id: "server-video-1", status: "queued", model: "seedance-2.5" },
            pollId: "server-video-1",
            startedAt: Date.now(),
            requestBody: {},
        });
        mocks.logStoreSetItem.mockClear();
        mocks.readStoredLogs.mockClear();
    });

    test("样片模式 + referenceOnly + 有参考图且提示词为空时放行生成，并透传 videoDraftReferenceOnly: true", async () => {
        const ref: ReferenceImage = {
            id: "ref-1",
            name: "scene.png",
            type: "image/png",
            dataUrl: "data:image/png;base64,AAA",
            storageKey: "resource:scene-1",
        };
        const { state, logActions } = makeHarness(draftConfig(), [ref]);
        const { result } = renderHook(() => useVideoGenerationActions({ state, logActions }));

        await act(async () => {
            await result.current.generate();
        });

        expect(mocks.createVideoGenerationTask).toHaveBeenCalledTimes(1);
        const [, promptArg, , , optionsArg] = mocks.createVideoGenerationTask.mock.calls[0]!;
        expect(promptArg).toBe("");
        expect(optionsArg).toMatchObject({
            source: "video-workbench",
            videoDraftReferenceOnly: true,
        });
    });

    test("retryGenerationLog 升成片透传指定 finalizeResolution，清空旧样片 480p 与 videoMode: draft，并支持空提示词样片升级", async () => {
        const config = draftConfig();
        const { state, logActions, resultActions } = makeHarness(config);
        const { result } = renderHook(() => {
            const generationActions = useVideoGenerationActions({ state, logActions });
            const historyActions = useVideoHistoryActions({ state, logActions, generationActions, resultActions });
            return { generationActions, historyActions };
        });

        const draftLog: GenerationLog = {
            id: "log-draft-empty-prompt",
            createdAt: Date.now(),
            title: "未命名",
            prompt: "",
            time: "2026/12/28 10:00:00",
            model: "seedance-2.5",
            config: {
                activeChannelId: "ch-sd25",
                videoChannelId: "ch-sd25",
                model: "seedance-2.5",
                videoModel: "seedance-2.5",
                size: "16:9",
                vquality: "480p",
                videoSeconds: "5",
                videoMode: "draft",
                videoNegativePrompt: "",
                videoMultiShot: "false",
                videoShotType: "intelligence",
                videoMultiPrompt: [],
                videoElementList: [],
                videoGenerateAudio: "false",
                videoWatermark: "false",
                videoCharacterOrientation: "image",
            },
            references: [],
            firstFrame: null,
            lastFrame: null,
            videoReferences: [],
            audioReferences: [],
            durationMs: 3000,
            status: "成功",
            taskBackend: "account",
            task: { id: "task-draft-99", sourceId: "orig-src-99", status: "succeeded", model: "seedance-2.5", draft: true },
        };

        await act(async () => {
            result.current.historyActions.retryGenerationLog(draftLog, "task-draft-99", "4k");
            await Promise.resolve();
        });

        expect(mocks.createVideoGenerationTask).toHaveBeenCalledTimes(1);
        const [configArg, promptArg, , , optionsArg] = mocks.createVideoGenerationTask.mock.calls[0]! as [
            AiConfig,
            string,
            unknown,
            unknown,
            Record<string, unknown>,
        ];
        expect(configArg.vquality).toBe("4k");
        expect(configArg.videoMode).not.toBe("draft");
        expect(promptArg).toBe("生成 4K 成片");
        expect(optionsArg).toMatchObject({
            source: "video-workbench",
            sourceId: "orig-src-99",
            draftTaskId: "task-draft-99",
            finalizeResolution: "4k",
        });
        expect(optionsArg.videoDraftReferenceOnly).toBeUndefined();
    });
});
