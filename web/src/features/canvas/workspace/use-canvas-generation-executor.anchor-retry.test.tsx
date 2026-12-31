// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { App } from "antd";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { readNodeGenerationSpec } from "@/features/canvas/lib/generation-contract";
import { createGenerationRuntime } from "@/shared/generation-runtime";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";

const mocks = vi.hoisted(() => ({
    createCanvasImageTask: vi.fn(),
    getGenerationTask: vi.fn(),
}));

vi.mock("@/shared/runtime-bridge", async () => {
    const actual = await vi.importActual<typeof import("@/shared/runtime-bridge")>("@/shared/runtime-bridge");
    return {
        ...actual,
        createCanvasImageTask: (...args: unknown[]) => mocks.createCanvasImageTask(...args),
        canvasGenerationEffectKey: (taskId: string, nodeId: string) => `${taskId}:${nodeId}`,
        isCanvasGenerationDurableAckError: () => false,
        consumeGenerationTaskNode: async (
            task: { outputs?: unknown[] },
            _nodeId: string,
            _outputIndex: number,
            handler: (ctx: { task: unknown; output: unknown; signal?: AbortSignal }) => Promise<void>,
            opts?: { signal?: AbortSignal },
        ) => {
            await handler({
                task,
                output: task.outputs?.[0] ?? { outputIndex: 0, mediaType: "image" },
                signal: opts?.signal,
            });
        },
        applyCanvasGenerationTaskNodeEffect: async (effect: {
            nodesRef: { current: CanvasNodeData[] };
            setNodes: (updater: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => void;
            appliedNodes: CanvasNodeData[];
            connections?: CanvasConnection[];
            setConnections: (updater: CanvasConnection[] | ((prev: CanvasConnection[]) => CanvasConnection[])) => void;
        }) => {
            effect.nodesRef.current = effect.appliedNodes;
            effect.setNodes(effect.appliedNodes);
            if (effect.connections) {
                effect.setConnections(effect.connections);
            }
        },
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

vi.mock("./canvas-generation-context", async () => {
    const actual = await vi.importActual<typeof import("./canvas-generation-context")>(
        "./canvas-generation-context",
    );
    return {
        ...actual,
        hydrateNodeGenerationContext: vi.fn(async (ctx) => ctx),
    };
});

import { useCanvasGenerationExecutor } from "./use-canvas-generation-executor";
import type { CanvasNodeTaskRun } from "./canvas-generation-task-types";

function buildImageCatalog(): AiConfig {
    return {
        ...defaultConfig,
        model: "qwen-image-3.0",
        imageChannelId: "ch-img",
        activeChannelId: "ch-img",
        size: "1:1",
        publicChannels: [
            {
                id: "ch-img",
                name: "Image Channel",
                models: ["qwen-image-3.0"],
                modelCosts: [
                    {
                        model: "qwen-image-3.0",
                        capability: "image",
                    },
                ],
            },
        ],
    };
}

describe("useCanvasGenerationExecutor 画布手动生成与失败重试单源契约", () => {
    const previousState = useConfigStore.getState();
    const wrapper = ({ children }: { children: ReactNode }) => <App>{children}</App>;

    beforeEach(() => {
        const catalog = buildImageCatalog();
        useConfigStore.setState({
            config: catalog,
            publicSettings: { modelChannel: { channels: catalog.publicChannels } } as never,
        });
        mocks.createCanvasImageTask.mockReset();
        mocks.getGenerationTask.mockReset();
    });

    afterEach(() => {
        useConfigStore.setState(previousState);
    });

    test("Agent 创建的失败图片节点重试与原地生成：API 请求携带锚点词与全部激活图、跳过分镜备注，且绝不污染 composerContent 或清空 referenceBindings", async () => {
        const rawPrompt = "极简浅灰石膏台座上的雾霾蓝磨砂保温杯，侧窗柔光";
        const productNode: CanvasNodeData = {
            id: "prod-1",
            type: CanvasNodeType.Product,
            title: "磨砂保温杯",
            position: { x: 0, y: 0 },
            width: 280,
            height: 360,
            metadata: {
                productCard: {
                    name: "磨砂保温杯",
                    visualAnchor: "雾霾蓝磨砂圆柱杯身，银色顶环",
                    verifiedSpecs: "316不锈钢 · 450ml",
                    sellingPoints: ["长效保温", "密封防漏"],
                    avoidClaims: "禁止虚构医疗功效",
                    activeImageIds: ["front", "detail"],
                    images: [
                        { id: "front", angle: "front", storageKey: "resource:cup-front", previewUrl: "/cup-front.png" },
                        { id: "detail", angle: "detail", storageKey: "resource:cup-detail", previewUrl: "/cup-detail.png" },
                    ],
                },
            },
        };
        const storyboardNode: CanvasNodeData = {
            id: "txt-plan-1",
            type: CanvasNodeType.Text,
            title: "分镜1备注",
            position: { x: 0, y: 420 },
            width: 300,
            height: 180,
            metadata: {
                content: "生成方式：generate_image\n内部策划说明：第1屏首图，勿拼入生图提示词",
            },
        };
        const failedShotNode: CanvasNodeData = {
            id: "img-shot-1",
            type: CanvasNodeType.Image,
            title: "第1屏主图",
            position: { x: 420, y: 120 },
            width: 360,
            height: 360,
            metadata: {
                prompt: rawPrompt,
                composerContent: rawPrompt,
                status: "error",
                errorDetails: "上游超时",
                model: "qwen-image-3.0",
                channelId: "ch-img",
                size: "1:1",
                generationSpec: {
                    version: 1,
                    mode: "image",
                    prompt: rawPrompt,
                    modelSelection: { kind: "channel", channelId: "ch-img", modelKey: "qwen-image-3.0" },
                    options: { size: "1:1" },
                    textInputMode: "prompt-only",
                    referenceBindings: [
                        { id: "prod-1", nodeId: "prod-1", mediaType: "image", role: "reference", order: 0, resolution: "latest" },
                        { id: "txt-plan-1", nodeId: "txt-plan-1", mediaType: "text", role: "source-text", order: 1, resolution: "latest" },
                    ],
                },
            },
        };

        const nodesRef = { current: [productNode, storyboardNode, failedShotNode] as CanvasNodeData[] };
        const connectionsRef = {
            current: [
                { id: "e1", fromNodeId: "prod-1", toNodeId: "img-shot-1", referenceOrder: 0 },
                { id: "e2", fromNodeId: "txt-plan-1", toNodeId: "img-shot-1", referenceOrder: 1 },
            ] as CanvasConnection[],
        };
        const runningRequestRef = { current: null as number | null };
        const nodeTaskRunsRef = { current: new Map<string, CanvasNodeTaskRun>() };
        const historyCommitTimerRef = { current: null as ReturnType<typeof setTimeout> | null };
        const generationRuntime = createGenerationRuntime();

        const setNodes = (updater: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
            nodesRef.current = typeof updater === "function" ? updater(nodesRef.current) : updater;
        };
        const setConnections = (updater: CanvasConnection[] | ((prev: CanvasConnection[]) => CanvasConnection[])) => {
            connectionsRef.current = typeof updater === "function" ? updater(connectionsRef.current) : updater;
        };

        mocks.createCanvasImageTask.mockResolvedValue({
            id: "srv-img-task-1",
            status: "succeeded",
            urls: ["/generated-1.png"],
            storageKey: "resource:gen-1",
            imageStorage: [{ url: "/generated-1.png", storageKey: "resource:gen-1", width: 1024, height: 1024, bytes: 1200, mimeType: "image/png" }],
        });

        const { result } = renderHook(
            () =>
                useCanvasGenerationExecutor({
                    projectId: "proj-retry-1",
                    generationRuntime,
                    nodesRef,
                    connectionsRef,
                    runningRequestRef,
                    nodeTaskRunsRef,
                    historyCommitTimerRef,
                    setNodes,
                    setConnections,
                    setSelectedNodeIds: vi.fn(),
                    setSelectedConnectionId: vi.fn(),
                    setDialogNodeId: vi.fn(),
                    setRunningNodeId: vi.fn(),
                    setAngleNodeId: vi.fn(),
                    setLightingNodeId: vi.fn(),
                    submitNodeTask: async (_targetNodeId, _clientTaskId, runner) =>
                        runner(new AbortController().signal, () => undefined),
                    isNodeTaskActive: () => true,
                    handleStopNode: vi.fn(async () => undefined),
                    rememberNodeTask: (_nodeId, _id, task) => task,
                }),
            { wrapper },
        );

        // 1. 执行失败重试（executeRetry）
        await act(async () => {
            const receipts = await result.current.executeRetry(failedShotNode);
            expect(receipts[0]).toMatchObject({ nodeId: "img-shot-1", intent: "retry", status: "submitted" });
        });

        expect(mocks.createCanvasImageTask).toHaveBeenCalledTimes(1);
        const [, apiPrompt1, apiRefImages1] = mocks.createCanvasImageTask.mock.calls[0]!;
        expect(apiPrompt1).toContain(rawPrompt);
        expect(apiPrompt1).toContain("【商品锚点】磨砂保温杯");
        expect(apiPrompt1).toContain("【外观视觉锚点】雾霾蓝磨砂圆柱杯身，银色顶环");
        expect(apiPrompt1).not.toContain("生成方式：generate_image");
        expect(apiPrompt1).not.toContain("内部策划说明");
        expect((apiRefImages1 as Array<{ storageKey?: string }>).map((r) => r.storageKey)).toEqual([
            "resource:cup-front",
            "resource:cup-detail",
        ]);

        const afterRetryNode = nodesRef.current.find((n) => n.id === "img-shot-1")!;
        expect(afterRetryNode.metadata?.prompt).toBe(rawPrompt);
        expect(afterRetryNode.metadata?.composerContent).toBe(rawPrompt);
        const specAfterRetry = readNodeGenerationSpec(afterRetryNode);
        expect(specAfterRetry?.prompt).toBe(rawPrompt);
        expect(specAfterRetry?.textInputMode).toBe("prompt-only");
        expect(specAfterRetry?.referenceBindings.map((b) => b.nodeId)).toEqual(["prod-1", "txt-plan-1"]);

        // 2. 再次对该节点执行原地重新生成（executeGeneration），同样保持干净 rawPrompt 与完整 referenceBindings
        mocks.createCanvasImageTask.mockClear();
        await act(async () => {
            await result.current.executeGeneration("img-shot-1", "image", rawPrompt);
        });

        expect(mocks.createCanvasImageTask).toHaveBeenCalledTimes(1);
        const [, apiPrompt2, apiRefImages2] = mocks.createCanvasImageTask.mock.calls[0]!;
        expect(apiPrompt2).toContain("【商品锚点】磨砂保温杯");
        expect(apiPrompt2).not.toContain("生成方式：generate_image");
        expect((apiRefImages2 as Array<{ storageKey?: string }>).map((r) => r.storageKey)).toEqual([
            "resource:cup-front",
            "resource:cup-detail",
        ]);

        const afterRegenNode = nodesRef.current.find((n) => n.id === "img-shot-1")!;
        expect(afterRegenNode.metadata?.prompt).toBe(rawPrompt);
        expect(afterRegenNode.metadata?.composerContent).toBe(rawPrompt);
        const specAfterRegen = readNodeGenerationSpec(afterRegenNode);
        expect(specAfterRegen?.prompt).toBe(rawPrompt);
        expect(specAfterRegen?.textInputMode).toBe("prompt-only");
        expect(specAfterRegen?.referenceBindings.map((b) => b.nodeId)).toEqual(["prod-1", "txt-plan-1"]);
    });
});
