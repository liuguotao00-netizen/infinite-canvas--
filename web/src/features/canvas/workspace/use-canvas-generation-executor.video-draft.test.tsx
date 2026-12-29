// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { App } from "antd";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { createGenerationRuntime } from "@/shared/generation-runtime";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";

const mocks = vi.hoisted(() => ({
    createVideoGenerationTask: vi.fn(),
    pollVideoGenerationTaskStatus: vi.fn(),
    getGenerationTask: vi.fn(),
    applyGenerationTaskResultPort: vi.fn(),
    hydrateNodeGenerationContext: vi.fn(),
}));

vi.mock("@/shared/api/video", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/video")>("@/shared/api/video");
    return {
        ...actual,
        createVideoGenerationTask: (...args: unknown[]) => mocks.createVideoGenerationTask(...args),
        pollVideoGenerationTaskStatus: (...args: unknown[]) => mocks.pollVideoGenerationTaskStatus(...args),
    };
});

vi.mock("@/shared/api/generation-task/generation-task", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/generation-task/generation-task")>(
        "@/shared/api/generation-task/generation-task",
    );
    return {
        ...actual,
        getGenerationTask: (...args: unknown[]) => mocks.getGenerationTask(...args),
    };
});

vi.mock("@/shared/auth/auth-session", () => ({
    refreshCurrentUser: vi.fn(async () => undefined),
}));

vi.mock("./components/canvas-node-generation", async () => {
    const actual = await vi.importActual<typeof import("./components/canvas-node-generation")>("./components/canvas-node-generation");
    return {
        ...actual,
        hydrateNodeGenerationContext: (...args: unknown[]) => mocks.hydrateNodeGenerationContext(...args),
    };
});

vi.mock("./canvas-generation-task-sync", async () => {
    const actual = await vi.importActual<typeof import("./canvas-generation-task-sync")>("./canvas-generation-task-sync");
    return {
        ...actual,
        applyGenerationTaskResultPort: (...args: unknown[]) => mocks.applyGenerationTaskResultPort(...args),
        shouldReportGenerationTaskPersistError: () => true,
    };
});

import { useCanvasGenerationExecutor } from "./use-canvas-generation-executor";
import { useCanvasRunningTaskSync } from "./use-canvas-running-task-sync";

function buildCatalog(): AiConfig {
    return {
        ...defaultConfig,
        model: "seedance-2.5",
        videoModel: "seedance-2.5",
        videoChannelId: "ch-sd25",
        activeChannelId: "ch-sd25",
        publicChannels: [
            {
                id: "ch-sd25",
                name: "Seedance 2.5",
                models: ["seedance-2.5", "kling-plain"],
                modelCosts: [
                    {
                        model: "seedance-2.5",
                        capability: "video",
                        capabilityConfig: {
                            video: {
                                operations: ["text_to_video", "image_to_video", "reference_to_video"],
                                defaultOperation: "reference_to_video",
                                resolutions: ["480p", "720p", "1080p"],
                                ratios: ["16:9"],
                                duration: { values: [5] },
                                references: { maxImages: 4, maxVideos: 1, maxAudios: 1 },
                                draft: { resolution: "480p", finalResolutions: ["720p", "1080p"], referenceOnly: true },
                            },
                        },
                    },
                    {
                        model: "kling-plain",
                        capability: "video",
                        capabilityConfig: {
                            video: {
                                operations: ["text_to_video", "image_to_video"],
                                resolutions: ["720p"],
                                ratios: ["16:9"],
                                duration: { values: [5] },
                                references: { maxImages: 2, maxVideos: 0, maxAudios: 0 },
                            },
                        },
                    },
                ],
            },
        ],
    };
}

describe("useCanvasGenerationExecutor & useCanvasRunningTaskSync 样片重试与轮询异常回滚", () => {
    const previousState = useConfigStore.getState();
    const wrapper = ({ children }: { children: ReactNode }) => <App>{children}</App>;

    beforeEach(() => {
        const catalog = buildCatalog();
        useConfigStore.setState({
            config: catalog,
            publicSettings: { modelChannel: { channels: catalog.publicChannels } } as never,
        });
        mocks.createVideoGenerationTask.mockReset();
        mocks.pollVideoGenerationTaskStatus.mockReset();
        mocks.getGenerationTask.mockReset();
        mocks.applyGenerationTaskResultPort.mockReset();
        mocks.hydrateNodeGenerationContext.mockReset();
    });

    afterEach(() => {
        useConfigStore.setState({
            config: previousState.config,
            publicSettings: previousState.publicSettings,
        });
    });

    test("referenceOnly 样片空提示词失败后重试放行，且正确透传 videoDraftReferenceOnly: true", async () => {
        const refImg = {
            id: "img-1",
            name: "ref.png",
            type: "image/png",
            dataUrl: "data:image/png;base64,AAA",
            storageKey: "resource:img-1",
        };
        mocks.hydrateNodeGenerationContext.mockResolvedValue({
            prompt: "",
            referenceImages: [refImg],
            firstFrame: null,
            lastFrame: null,
            referenceVideos: [],
            referenceAudios: [],
        });
        mocks.getGenerationTask.mockResolvedValue({
            type: "canvas_video",
            task: { id: "failed-draft-1", status: "failed", canRecoverMedia: false },
        });
        mocks.createVideoGenerationTask.mockResolvedValue({
            task: { id: "server-retry-draft", status: "queued", model: "seedance-2.5", draft: true },
            pollId: "server-retry-draft",
            startedAt: Date.now(),
            requestBody: {},
        });
        mocks.applyGenerationTaskResultPort.mockResolvedValue("applied");

        const failedDraftNode: CanvasNodeData = {
            id: "vid-ref-only",
            type: CanvasNodeType.Video,
            title: "仅参考样片",
            position: { x: 0, y: 0 },
            width: 320,
            height: 180,
            metadata: {
                status: "error",
                errorDetails: "上游超时",
                model: "seedance-2.5",
                channelId: "ch-sd25",
                mode: "draft",
                vquality: "480p",
                videoDraft: true,
                videoDraftReferenceOnly: true,
                taskId: "failed-draft-1",
                generationSpec: {
                    version: 1,
                    mode: "video",
                    prompt: "",
                    options: {},
                    referenceBindings: [],
                    textInputMode: "prompt-only",
                },
            },
        };
        let nodes: CanvasNodeData[] = [failedDraftNode];
        const nodesRef = { current: nodes };
        const setNodes = vi.fn((update: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
            nodes = typeof update === "function" ? update(nodes) : update;
            nodesRef.current = nodes;
        });

        const { result } = renderHook(
            () =>
                useCanvasGenerationExecutor({
                    projectId: "proj-1",
                    generationRuntime: createGenerationRuntime(),
                    nodesRef,
                    connectionsRef: { current: [] as CanvasConnection[] },
                    runningRequestRef: { current: null },
                    nodeTaskRunsRef: { current: new Map() },
                    historyCommitTimerRef: { current: null },
                    setNodes,
                    setConnections: vi.fn(),
                    setSelectedNodeIds: vi.fn(),
                    setSelectedConnectionId: vi.fn(),
                    setDialogNodeId: vi.fn(),
                    setRunningNodeId: vi.fn(),
                    setAngleNodeId: vi.fn(),
                    setLightingNodeId: vi.fn(),
                    submitNodeTask: async (_nodeId, _id, req) => req(new AbortController().signal, () => undefined),
                    isNodeTaskActive: () => true,
                    handleStopNode: async () => undefined,
                    rememberNodeTask: (_n, _i, task) => task,
                }),
            { wrapper },
        );

        await act(async () => {
            await result.current.executeRetry(failedDraftNode);
        });

        expect(mocks.createVideoGenerationTask).toHaveBeenCalledTimes(1);
        const [cfgArg, promptArg, , , optionsArg] = mocks.createVideoGenerationTask.mock.calls[0]! as [
            AiConfig,
            string,
            unknown,
            unknown,
            Record<string, unknown>,
        ];
        expect(cfgArg.videoMode).toBe("draft");
        expect(promptArg).toBe("");
        expect(optionsArg.videoDraftReferenceOnly).toBe(true);
        expect(nodes[0]?.metadata?.videoDraftReferenceOnly).toBe(true);
    });

    test("轮询视频结果落盘持久化抛错时，若节点处于 final_generating 则回滚原样片（status: success, videoDraftStage: draft_ready）", async () => {
        mocks.pollVideoGenerationTaskStatus.mockResolvedValue({
            id: "server-final-err",
            status: "succeeded",
            model: "seedance-2.5",
            url: "https://cdn.example/final.mp4",
        });
        mocks.applyGenerationTaskResultPort.mockRejectedValue(new Error("本地存储写入失败"));

        const upgradingNode: CanvasNodeData = {
            id: "vid-poll-1",
            type: CanvasNodeType.Video,
            title: "升级中节点",
            position: { x: 0, y: 0 },
            width: 320,
            height: 180,
            metadata: {
                status: "loading",
                model: "seedance-2.5",
                channelId: "ch-sd25",
                clientTaskId: "client-final-poll",
                taskId: "server-final-err",
                videoDraft: false,
                videoDraftStage: "final_generating",
                videoDraftSourceTaskId: "server-draft-orig",
                videoDraftResolution: "1080p",
                currentMediaVersionId: "ver-orig",
                mediaVersions: [
                    {
                        id: "ver-orig",
                        number: 1,
                        createdAt: "2026-12-28T00:00:00Z",
                        source: "generate",
                        media: {
                            content: "https://cdn.example/draft-orig.mp4",
                            storageKey: "resource:draft-orig",
                            previewContent: "https://cdn.example/draft-orig.jpg",
                            durationMs: 5000,
                        },
                        generation: { taskId: "server-draft-orig" },
                    },
                ],
            },
        };
        let nodes: CanvasNodeData[] = [upgradingNode];
        const nodesRef = { current: nodes };
        const setNodes = vi.fn((update: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
            nodes = typeof update === "function" ? update(nodes) : update;
            nodesRef.current = nodes;
        });

        const runtime = createGenerationRuntime();
        const { result } = renderHook(() =>
            useCanvasRunningTaskSync({
                projectId: "proj-1",
                generationRuntime: runtime,
                effectiveConfig: buildCatalog(),
                isAiConfigReady: () => true,
                nodesRef,
                connectionsRef: { current: [] },
                nodeTaskRunsRef: { current: new Map() },
                setNodes,
                setConnections: vi.fn(),
                handleStopNode: async () => undefined,
                isNodeTaskActive: () => true,
                rememberNodeTask: (_n, _i, task) => task,
            }),
        );

        await act(async () => {
            result.current();
            await new Promise((resolve) => setTimeout(resolve, 20));
        });

        expect(mocks.pollVideoGenerationTaskStatus).toHaveBeenCalledTimes(1);
        expect(mocks.applyGenerationTaskResultPort).toHaveBeenCalledTimes(1);
        const after = nodes[0]!;
        expect(after.metadata?.status).toBe("success");
        expect(after.metadata?.videoDraft).toBe(true);
        expect(after.metadata?.videoDraftStage).toBe("draft_ready");
        expect(after.metadata?.taskId).toBe("server-draft-orig");
        expect(after.metadata?.content).toBe("https://cdn.example/draft-orig.mp4");
        expect(after.metadata?.videoDraftError).toBe("本地存储写入失败");
    });

    test("全局 videoMode 为 draft 时，节点显式关闭 videoDraft=false 后执行器不走样片、不创建样片兄弟节点", async () => {
        const globalDraftCatalog: AiConfig = { ...buildCatalog(), videoMode: "draft" };
        useConfigStore.setState({
            config: globalDraftCatalog,
            publicSettings: { modelChannel: { channels: globalDraftCatalog.publicChannels } } as never,
        });
        mocks.hydrateNodeGenerationContext.mockResolvedValue({
            prompt: "城市航拍",
            referenceImages: [],
            firstFrame: null,
            lastFrame: null,
            referenceVideos: [],
            referenceAudios: [],
        });
        mocks.createVideoGenerationTask.mockResolvedValue({
            task: { id: "server-normal-1", status: "queued", model: "seedance-2.5", draft: false },
            pollId: "server-normal-1",
            startedAt: Date.now(),
            requestBody: {},
        });
        mocks.applyGenerationTaskResultPort.mockResolvedValue("applied");

        const existingVideoNode: CanvasNodeData = {
            id: "vid-no-draft",
            type: CanvasNodeType.Video,
            title: "已有视频",
            position: { x: 0, y: 0 },
            width: 320,
            height: 180,
            metadata: {
                status: "success",
                taskId: "prev-video-task-1",
                content: "https://cdn.example/old.mp4",
                storageKey: "resource:old",
                model: "seedance-2.5",
                channelId: "ch-sd25",
                videoDraft: false,
                generationSpec: {
                    version: 1,
                    mode: "video",
                    prompt: "城市航拍",
                    options: {},
                    referenceBindings: [],
                    textInputMode: "prompt-only",
                },
            },
        };
        let nodes: CanvasNodeData[] = [existingVideoNode];
        const nodesRef = { current: nodes };
        const setNodes = vi.fn((update: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
            nodes = typeof update === "function" ? update(nodes) : update;
            nodesRef.current = nodes;
        });

        const { result } = renderHook(
            () =>
                useCanvasGenerationExecutor({
                    projectId: "proj-1",
                    generationRuntime: createGenerationRuntime(),
                    nodesRef,
                    connectionsRef: { current: [] as CanvasConnection[] },
                    runningRequestRef: { current: null },
                    nodeTaskRunsRef: { current: new Map() },
                    historyCommitTimerRef: { current: null },
                    setNodes,
                    setConnections: vi.fn(),
                    setSelectedNodeIds: vi.fn(),
                    setSelectedConnectionId: vi.fn(),
                    setDialogNodeId: vi.fn(),
                    setRunningNodeId: vi.fn(),
                    setAngleNodeId: vi.fn(),
                    setLightingNodeId: vi.fn(),
                    submitNodeTask: async (_nodeId, _id, req) => req(new AbortController().signal, () => undefined),
                    isNodeTaskActive: () => true,
                    handleStopNode: async () => undefined,
                    rememberNodeTask: (_n, _i, task) => task,
                }),
            { wrapper },
        );

        await act(async () => {
            await result.current.executeGeneration("vid-no-draft", "video", "城市航拍");
        });

        expect(mocks.createVideoGenerationTask).toHaveBeenCalledTimes(1);
        const [cfgArg] = mocks.createVideoGenerationTask.mock.calls[0]! as [AiConfig];
        expect(cfgArg.videoMode).not.toBe("draft");
        // 未创建样片兄弟节点，且原地更新节点 videoDraft 为 false
        expect(nodes).toHaveLength(1);
        expect(nodes[0]?.id).toBe("vid-no-draft");
        expect(nodes[0]?.metadata?.videoDraft).toBe(false);
        expect(nodes[0]?.metadata?.mode).not.toBe("draft");
    });
});
