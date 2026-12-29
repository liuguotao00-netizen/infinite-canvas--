// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { createGenerationRuntime } from "@/shared/generation-runtime";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const mocks = vi.hoisted(() => ({
    stopCanvasTask: vi.fn(),
}));

vi.mock("@/shared/api/canvas-tasks", () => ({
    stopCanvasTask: (...args: unknown[]) => mocks.stopCanvasTask(...args),
}));

vi.mock("../../use-canvas-generation-executor", () => ({
    useCanvasGenerationExecutor: () => ({
        executeGeneration: vi.fn(),
        upgradeVideoDraftInPlace: vi.fn(),
        executeRetry: vi.fn(),
        recomputeNode: vi.fn(),
        executeImageAngle: vi.fn(),
        executeImageLighting: vi.fn(),
        executeImageEmotion: vi.fn(),
        syncRunningCanvasTasks: vi.fn(),
    }),
}));

import { useCanvasNodeTasks } from "./use-canvas-node-tasks";

function createWrapper() {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    );
}

describe("useCanvasNodeTasks handleStopNode 回滚与工作流 taskId 权威写回", () => {
    beforeEach(() => {
        mocks.stopCanvasTask.mockReset();
    });

    test("刷新后停止 final_generating 样片升级任务（无内存 previousMedia）时，从 mediaVersions 回滚原样片且置 status: success", async () => {
        mocks.stopCanvasTask.mockResolvedValue({ stopped: true });
        let nodes: CanvasNodeData[] = [
            {
                id: "vid-upgrade-1",
                type: CanvasNodeType.Video,
                title: "样片节点",
                position: { x: 0, y: 0 },
                width: 320,
                height: 180,
                metadata: {
                    status: "loading",
                    clientTaskId: "client-upgrade-1",
                    taskId: "server-upgrade-1",
                    taskBackend: "account",
                    videoDraft: false,
                    videoDraftStage: "final_generating",
                    videoDraftSourceTaskId: "server-draft-1",
                    videoDraftResolution: "1080p",
                    currentMediaVersionId: "ver-1",
                    mediaVersions: [
                        {
                            id: "ver-1",
                            number: 1,
                            createdAt: "2026-12-28T00:00:00Z",
                            source: "generate",
                            media: {
                                content: "https://cdn.example/draft-1.mp4",
                                storageKey: "resource:draft-1",
                                previewContent: "https://cdn.example/draft-1.jpg",
                                durationMs: 5000,
                            },
                            generation: { taskId: "server-draft-1" },
                        },
                    ],
                },
            },
        ];
        const nodesRef = { current: nodes };
        const setNodes = vi.fn((update: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
            nodes = typeof update === "function" ? update(nodes) : update;
            nodesRef.current = nodes;
        });

        const { result } = renderHook(
            () =>
                useCanvasNodeTasks({
                    projectId: "proj-1",
                    message: { error: vi.fn(), warning: vi.fn(), info: vi.fn(), success: vi.fn() } as never,
                    historyCommitTimerRef: { current: null },
                    nodesRef,
                    nodes,
                    setNodes,
                    setConnections: vi.fn(),
                    setSelectedNodeIds: vi.fn(),
                    setSelectedConnectionId: vi.fn(),
                    setRunningNodeId: vi.fn(),
                    setDialogNodeId: vi.fn(),
                    setAngleNodeId: vi.fn(),
                    setLightingNodeId: vi.fn(),
                    connectionsRef: { current: [] },
                    generationRuntime: createGenerationRuntime(),
                    runningRequestRef: { current: null },
                    // 模拟刷新后：内存 run map 为空
                    nodeTaskRunsRef: { current: new Map() },
                }),
            { wrapper: createWrapper() },
        );

        await act(async () => {
            await result.current.handleStopNode("vid-upgrade-1");
        });

        const after = nodes[0]!;
        expect(after.metadata?.status).toBe("success");
        expect(after.metadata?.videoDraft).toBe(true);
        expect(after.metadata?.videoDraftStage).toBe("draft_ready");
        expect(after.metadata?.taskId).toBe("server-draft-1");
        expect(after.metadata?.videoDraftSourceTaskId).toBe("server-draft-1");
        expect(after.metadata?.content).toBe("https://cdn.example/draft-1.mp4");
        expect(after.metadata?.storageKey).toBe("resource:draft-1");
        expect(after.metadata?.videoDraftError).toBe("已停止生成成片");
    });

    test("停止工作流任务被拒绝（stopped: false）时回退写权威 taskId，不写废除的 videoTaskId 动态字段", async () => {
        mocks.stopCanvasTask.mockResolvedValue({ stopped: false });
        let nodes: CanvasNodeData[] = [
            {
                id: "vid-wf-1",
                type: CanvasNodeType.Video,
                title: "工作流视频",
                position: { x: 0, y: 0 },
                width: 320,
                height: 180,
                metadata: {
                    status: "loading",
                    clientTaskId: "client-wf-1",
                    taskId: "client-wf-1",
                    taskBackend: "workflow",
                },
            },
        ];
        const nodesRef = { current: nodes };
        const setNodes = vi.fn((update: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
            nodes = typeof update === "function" ? update(nodes) : update;
            nodesRef.current = nodes;
        });
        const nodeTaskRunsRef = {
            current: new Map([
                [
                    "vid-wf-1",
                    {
                        id: "client-wf-1",
                        controller: new AbortController(),
                        backend: "workflow" as const,
                        task: { id: "wf_task_999", status: "running" },
                    },
                ],
            ]),
        };

        const { result } = renderHook(
            () =>
                useCanvasNodeTasks({
                    projectId: "proj-1",
                    message: { error: vi.fn(), warning: vi.fn(), info: vi.fn(), success: vi.fn() } as never,
                    historyCommitTimerRef: { current: null },
                    nodesRef,
                    nodes,
                    setNodes,
                    setConnections: vi.fn(),
                    setSelectedNodeIds: vi.fn(),
                    setSelectedConnectionId: vi.fn(),
                    setRunningNodeId: vi.fn(),
                    setDialogNodeId: vi.fn(),
                    setAngleNodeId: vi.fn(),
                    setLightingNodeId: vi.fn(),
                    connectionsRef: { current: [] },
                    generationRuntime: createGenerationRuntime(),
                    runningRequestRef: { current: null },
                    nodeTaskRunsRef,
                }),
            { wrapper: createWrapper() },
        );

        await act(async () => {
            await result.current.handleStopNode("vid-wf-1");
        });

        const afterMeta = nodes[0]!.metadata as Record<string, unknown>;
        expect(afterMeta.status).toBe("loading");
        expect(afterMeta.taskId).toBe("wf_task_999");
        expect(afterMeta.videoTaskId).toBeUndefined();
    });
});
