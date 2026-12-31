import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const createGenerationTask = vi.hoisted(() =>
    vi.fn(async (body: Record<string, unknown>) => ({
        type: String(body.type || "canvas_image"),
        task: { id: "task-image-1", status: "queued", progress: 0, model: "image-model" },
    })),
);

const mockUploadImage = vi.hoisted(() => vi.fn());
const mockDeleteStoredImages = vi.hoisted(() => vi.fn());
const mockResolveImageUrl = vi.hoisted(() => vi.fn());

vi.mock("@/shared/api/generation-task/generation-task", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/generation-task/generation-task")>("@/shared/api/generation-task/generation-task");
    return { ...actual, createGenerationTask };
});

vi.mock("@/shared/auth/auth-gate", async () => {
    const actual = await vi.importActual<typeof import("@/shared/auth/auth-gate")>("@/shared/auth/auth-gate");
    return { ...actual, usesAccountProxy: () => true, requireGenerationAuth: () => undefined };
});

vi.mock("@/shared/media/image-storage", async () => {
    const actual = await vi.importActual<typeof import("@/shared/media/image-storage")>("@/shared/media/image-storage");
    return {
        ...actual,
        uploadImage: (...args: unknown[]) => mockUploadImage(...args),
        deleteStoredImages: (...args: unknown[]) => mockDeleteStoredImages(...args),
        resolveImageUrl: (...args: unknown[]) => mockResolveImageUrl(...args),
    };
});

import { createCanvasImageTask } from "@/shared/api/image";
import {
    ANNOTATION_EDIT_DEFAULT_PROMPT,
    ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT,
} from "@/shared/components/workbench/image-annotation-dialog";
import { createGenerationRuntime } from "@/shared/generation-runtime";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { installClientRuntime, resetClientRuntimeForTests } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import type { ReferenceImage } from "@/shared/types/image";
import { buildImageToolsConfig, PLAIN_IMAGE_MODEL } from "../media/domain/image-tools-test-fixture";
import type { CanvasSession } from "./[id]/hooks/use-canvas-editor";
import { useCanvasImageAnnotation } from "./[id]/hooks/use-canvas-image-annotation";
import { useCanvasImageRegionEdit } from "./[id]/hooks/use-canvas-image-region-edit";
import type { CanvasPageState } from "./[id]/hooks/use-canvas-page-state";
import type { CanvasGenerationHost } from "./canvas-generation-executor-types";
import { executeImageRetry, resolveMetadataReferences } from "./canvas-image-generation-executor";
import { readMetadataMaskUrl } from "./canvas-image-generation-shared";

function makeConfig(maxImages: number, maskSupported = false): AiConfig {
    const base = buildImageToolsConfig({ model: PLAIN_IMAGE_MODEL, imageModel: PLAIN_IMAGE_MODEL });
    const modelCosts = base.publicChannels[0].modelCosts!.map((item) => {
        if (item.model !== PLAIN_IMAGE_MODEL) return item;
        const cap = item.capabilityConfig as { image: { references: Record<string, unknown>; maxOutputs?: number } };
        return {
            ...item,
            capabilityConfig: {
                ...item.capabilityConfig,
                image: {
                    ...cap.image,
                    maxOutputs: 4,
                    references: { ...cap.image.references, maxImages, maskSupported },
                },
            },
        };
    });
    return buildImageToolsConfig({
        model: PLAIN_IMAGE_MODEL,
        imageModel: PLAIN_IMAGE_MODEL,
        publicChannels: [{ ...base.publicChannels[0], modelCosts }],
    });
}

const SOURCE_NODE: CanvasNodeData = {
    id: "source-1",
    type: CanvasNodeType.Image,
    title: "原图",
    position: { x: 0, y: 0 },
    width: 320,
    height: 240,
    metadata: {
        content: "https://cdn.example/source.png",
        storageKey: "resource:source-1",
        naturalWidth: 1000,
        naturalHeight: 800,
    },
};

function setupRetryHost(config: AiConfig, nodes: CanvasNodeData[]) {
    const state = { nodes, connections: [] as CanvasProject["connections"] };
    const nodesRef = { current: state.nodes };
    const connectionsRef = { current: state.connections };
    const setNodes = vi.fn((update: unknown) => {
        const next = typeof update === "function" ? (update as (items: CanvasNodeData[]) => CanvasNodeData[])(state.nodes) : (update as CanvasNodeData[]);
        state.nodes = next;
        nodesRef.current = next;
    });
    const host = {
        projectId: "project-retry",
        effectiveConfig: config,
        nodesRef,
        connectionsRef,
        setNodes,
        setConnections: vi.fn(),
        generationRuntime: createGenerationRuntime(),
        nodeTaskRunsRef: { current: new Map() },
        submitNodeTask: vi.fn(
            async (_nodeId: string, _id: string, request: (signal: AbortSignal, onServerTask: (backend?: "account" | "workflow") => void) => Promise<unknown>) =>
                request(new AbortController().signal, () => {}),
        ),
        isNodeTaskActive: vi.fn(() => true),
    } as unknown as CanvasGenerationHost;
    return { host, state, setNodes };
}

beforeEach(() => {
    createGenerationTask.mockClear();
    mockUploadImage.mockReset();
    mockDeleteStoredImages.mockReset();
    mockResolveImageUrl.mockReset().mockImplementation(async (storageKey: string) => `https://cdn.example/resolved/${storageKey.replace(":", "/")}.png`);
});

afterEach(() => {
    resetClientRuntimeForTests();
});

test("蒙版从参考图中分离并仅携带资源键，服务端最终载荷不含内联大图", async () => {
    const cost = { model: "image-model", capability: "image", protocol: "demo-image", capabilityConfig: { version: 1, image: {} } };
    const config = {
        ...defaultConfig,
        model: "image-model",
        imageModel: "image-model",
        imageChannelId: "ch",
        activeChannelId: "ch",
        imageModels: ["image-model"],
        count: "1",
        publicChannels: [{ id: "ch", name: "测试渠道", enabled: true, models: ["image-model"], modelCosts: [cost] }],
    } as AiConfig;
    await createCanvasImageTask(
        config,
        "把背景换成海边",
        [
            { id: "ref", name: "ref.png", type: "image/png", dataUrl: "data:image/png;base64,AAAA", storageKey: "resource:img-ref" },
            { id: "mask", name: "mask.png", type: "image/png", dataUrl: "data:image/png;base64,BBBB", storageKey: "resource:img-mask", role: "mask" },
        ],
        { source: "canvas", sourceId: "project-1", nodeId: "node-1", clientTaskId: "client-image-1" },
    );
    const body = createGenerationTask.mock.calls[0]?.[0] as Record<string, unknown>;
    const input = body.input as Record<string, unknown>;
    expect(input.referenceImages).toEqual([{ storageKey: "resource:img-ref" }]);
    expect(input.mask).toEqual({ storageKey: "resource:img-mask" });
    expect(JSON.stringify(input)).not.toContain("data:image");
});

describe("标注重试持久化与完整还原闭环（F-P0-4）", () => {
    function setupPageAndSession(config: AiConfig, onCreateTask: ReturnType<typeof vi.fn>) {
        installClientRuntime({
            session: {} as never,
            assets: {} as never,
            generation: { createCanvasImageTask: onCreateTask } as never,
            canvas: {
                canvasGenerationEffectKey: (taskId: string, nodeId: string) => `${taskId}:${nodeId}`,
            } as never,
        });
        const state = { nodes: [SOURCE_NODE] as CanvasNodeData[], connections: [] as CanvasProject["connections"] };
        const nodesRef = { current: state.nodes };
        const connectionsRef = { current: state.connections };
        const setNodes = vi.fn((update: unknown) => {
            const next = typeof update === "function" ? (update as (items: CanvasNodeData[]) => CanvasNodeData[])(state.nodes) : (update as CanvasNodeData[]);
            state.nodes = next;
            nodesRef.current = next;
        });
        const appendDerived = vi.fn((_source: CanvasNodeData, children: CanvasNodeData[]) => {
            state.nodes = [...state.nodes, ...children];
            nodesRef.current = state.nodes;
            return true;
        });
        const page = {
            projectId: "project-retry",
            effectiveConfig: config,
            isAiConfigReady: () => true,
            openConfigDialog: vi.fn(),
            message: { info: vi.fn(), error: vi.fn(), success: vi.fn(), warning: vi.fn(), loading: vi.fn(() => vi.fn()) },
            nodesRef,
            setNodes,
            connectionsRef,
            setConnections: vi.fn(),
            readCurrentProject: () => ({ id: "project-retry", nodes: state.nodes, connections: state.connections }) as unknown as CanvasProject,
            generationRuntime: createGenerationRuntime(),
            setSelectedNodeIds: vi.fn(),
            setSelectedConnectionId: vi.fn(),
            setAnnotationDialog: vi.fn(),
            setRegionEditNodeId: vi.fn(),
        };
        const session = {
            signal: new AbortController().signal,
            editor: { appendDerived },
        } as unknown as CanvasSession;
        const nodeTasks = {
            submitNodeTask: vi.fn(
                async (_nodeId: string, _id: string, request: (signal: AbortSignal, onServerTask: (backend?: "account" | "workflow") => void) => Promise<unknown>) =>
                    request(new AbortController().signal, () => {}),
            ),
            isNodeTaskActive: vi.fn(() => true),
        };
        return { page, session, nodeTasks, state };
    }

    test("单图涂鸦标注结果节点重试：持久化合成图 storageKey 完整还原，绝不丢失参考图", async () => {
        const config = makeConfig(1, false);
        const onCreateTask = vi.fn(async (_cfg: unknown, _prompt: string, _refs: ReferenceImage[], _opts: { mask?: ReferenceImage }) => ({
            id: "server-single-1",
            status: "queued",
            progress: 0,
        }));
        mockUploadImage.mockResolvedValueOnce({
            url: "https://cdn.example/composite.png",
            storageKey: "resource:anno-composite-1",
            width: 1000,
            height: 800,
            bytes: 3000,
            mimeType: "image/png",
        });

        const { page, session, nodeTasks, state } = setupPageAndSession(config, onCreateTask);
        const { result } = renderHook(() => useCanvasImageAnnotation(page as unknown as CanvasPageState, session, nodeTasks as never));

        await act(async () => {
            await result.current.submitAnnotationEdit(SOURCE_NODE, {
                sourceDataUrl: "data:image/png;base64,SRC",
                annotatedDataUrl: "data:image/png;base64,OVERLAY",
                compositeDataUrl: "data:image/png;base64,COMPOSITE",
                prompt: ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT,
                model: PLAIN_IMAGE_MODEL,
                channelId: "ch",
            });
        });

        const createdNode = state.nodes[1];
        expect(createdNode.metadata?.references).toEqual(["resource:anno-composite-1"]);

        // 模拟点击「重试」：走 resolveMetadataReferences + executeImageRetry
        const restored = await resolveMetadataReferences(createdNode.metadata!);
        expect(restored).not.toBeNull();
        expect(restored).toHaveLength(1);
        expect(restored![0]).toMatchObject({ storageKey: "resource:anno-composite-1" });

        onCreateTask.mockClear();
        const retryHost = setupRetryHost(config, state.nodes);
        await executeImageRetry(retryHost.host, {
            node: createdNode,
            retryTargetId: createdNode.id,
            retryMirrorsRoot: false,
            retryImageTaskId: "client_retry_single",
            retryStartedAt: Date.now(),
            generationConfig: config,
            retryWorkflow: false,
            requestPrompt: createdNode.metadata!.prompt!,
            rawPrompt: createdNode.metadata!.prompt!,
            isPanorama: false,
            useReferenceImages: true,
            retryImages: restored!,
            generationType: "edit",
            savedImageMetadata: createdNode.metadata,
            useCurrentImageInputs: false,
        });

        expect(onCreateTask).toHaveBeenCalledTimes(1);
        const [, , retryRefs, retryOpts] = onCreateTask.mock.calls[0];
        expect(retryRefs).toHaveLength(1);
        expect(retryRefs[0]).toMatchObject({ storageKey: "resource:anno-composite-1" });
        expect(retryOpts.mask).toBeUndefined();
        expect(retryHost.state.nodes[1].metadata?.references).toEqual(["resource:anno-composite-1"]);
    });

    test("双图涂鸦标注结果节点重试：完整保留原图 + 透明彩色标注层两张图", async () => {
        const config = makeConfig(4, false);
        const onCreateTask = vi.fn(async (_cfg: unknown, _prompt: string, _refs: ReferenceImage[], _opts: { mask?: ReferenceImage }) => ({
            id: "server-dual-1",
            status: "queued",
            progress: 0,
        }));
        mockUploadImage.mockResolvedValueOnce({
            url: "https://cdn.example/overlay.png",
            storageKey: "resource:anno-overlay-2",
            width: 1000,
            height: 800,
            bytes: 2000,
            mimeType: "image/png",
        });

        const { page, session, nodeTasks, state } = setupPageAndSession(config, onCreateTask);
        const { result } = renderHook(() => useCanvasImageAnnotation(page as unknown as CanvasPageState, session, nodeTasks as never));

        await act(async () => {
            await result.current.submitAnnotationEdit(SOURCE_NODE, {
                sourceDataUrl: "data:image/png;base64,SRC",
                annotatedDataUrl: "data:image/png;base64,OVERLAY",
                compositeDataUrl: "data:image/png;base64,COMPOSITE",
                prompt: ANNOTATION_EDIT_DEFAULT_PROMPT,
                model: PLAIN_IMAGE_MODEL,
                channelId: "ch",
            });
        });

        const createdNode = state.nodes[1];
        expect(createdNode.metadata?.references).toEqual(["resource:source-1", "resource:anno-overlay-2"]);

        const restored = await resolveMetadataReferences(createdNode.metadata!);
        expect(restored).not.toBeNull();
        expect(restored).toHaveLength(2);
        expect(restored!.map((item) => item.storageKey)).toEqual(["resource:source-1", "resource:anno-overlay-2"]);

        onCreateTask.mockClear();
        const retryHost = setupRetryHost(config, state.nodes);
        await executeImageRetry(retryHost.host, {
            node: createdNode,
            retryTargetId: createdNode.id,
            retryMirrorsRoot: false,
            retryImageTaskId: "client_retry_dual",
            retryStartedAt: Date.now(),
            generationConfig: config,
            retryWorkflow: false,
            requestPrompt: createdNode.metadata!.prompt!,
            rawPrompt: createdNode.metadata!.prompt!,
            isPanorama: false,
            useReferenceImages: true,
            retryImages: restored!,
            generationType: "edit",
            savedImageMetadata: createdNode.metadata,
            useCurrentImageInputs: false,
        });

        expect(onCreateTask).toHaveBeenCalledTimes(1);
        const [, , retryRefs, retryOpts] = onCreateTask.mock.calls[0];
        expect(retryRefs.map((item: ReferenceImage) => item.storageKey)).toEqual(["resource:source-1", "resource:anno-overlay-2"]);
        expect(retryOpts.mask).toBeUndefined();
    });

    test("区域标注带 mask 结果节点重试：完整保留原图 + 蓝色编号参考图 + 透明蒙版，并跨多次重试保留", async () => {
        const config = makeConfig(4, true);
        const onCreateTask = vi.fn(async (_cfg: unknown, _prompt: string, _refs: ReferenceImage[], _opts: { mask?: ReferenceImage }) => ({
            id: "server-region-retry-1",
            status: "queued",
            progress: 0,
        }));
        mockUploadImage
            .mockResolvedValueOnce({
                url: "https://cdn.example/region-annotated.jpg",
                storageKey: "resource:region-annotated-1",
                width: 1000,
                height: 800,
                bytes: 5000,
                mimeType: "image/jpeg",
            })
            .mockResolvedValueOnce({
                url: "https://cdn.example/region-mask.png",
                storageKey: "resource:region-mask-1",
                width: 1000,
                height: 800,
                bytes: 1200,
                mimeType: "image/png",
            });

        const { page, session, nodeTasks, state } = setupPageAndSession(config, onCreateTask);
        const { result } = renderHook(() => useCanvasImageRegionEdit(page as unknown as CanvasPageState, session, nodeTasks as never));

        await act(async () => {
            await result.current.confirm(SOURCE_NODE, {
                prompt: "@区域1 换成灯塔",
                regions: [{ index: 1, x: 100, y: 100, width: 200, height: 200 }],
                size: { width: 1000, height: 800 },
                annotatedDataUrl: "data:image/jpeg;base64,QUFB",
                maskDataUrl: "data:image/png;base64,QkJC",
                generationConfig: { count: "1", size: "1:1" },
            });
        });

        const createdNode = state.nodes[1];
        expect(createdNode.metadata?.references).toEqual(["resource:source-1", "resource:region-annotated-1"]);
        expect(readMetadataMaskUrl(createdNode.metadata)).toBe("resource:region-mask-1");

        // 模拟点击「重试」：还原内容参考图与 mask，并由 executeImageRetry 精准拆分传递
        const restored = await resolveMetadataReferences(createdNode.metadata!);
        expect(restored).not.toBeNull();
        expect(restored).toHaveLength(3);

        onCreateTask.mockClear();
        const retryHost = setupRetryHost(config, state.nodes);
        await executeImageRetry(retryHost.host, {
            node: createdNode,
            retryTargetId: createdNode.id,
            retryMirrorsRoot: false,
            retryImageTaskId: "client_retry_region",
            retryStartedAt: Date.now(),
            generationConfig: config,
            retryWorkflow: false,
            requestPrompt: createdNode.metadata!.prompt!,
            rawPrompt: createdNode.metadata!.prompt!,
            isPanorama: false,
            useReferenceImages: true,
            retryImages: restored!,
            generationType: "edit",
            savedImageMetadata: createdNode.metadata,
            useCurrentImageInputs: false,
        });

        expect(onCreateTask).toHaveBeenCalledTimes(1);
        const [, , retryRefs, retryOpts] = onCreateTask.mock.calls[0];
        expect(retryRefs.map((item: ReferenceImage) => item.storageKey)).toEqual(["resource:source-1", "resource:region-annotated-1"]);
        expect(retryOpts.mask).toMatchObject({ storageKey: "resource:region-mask-1", role: "mask" });

        // 二次重试：写回结果节点后 references 与 mask 仍完整保留
        const updatedNode = retryHost.state.nodes[1];
        expect(updatedNode.metadata?.references).toEqual(["resource:source-1", "resource:region-annotated-1"]);
        expect(readMetadataMaskUrl(updatedNode.metadata)).toBe("resource:region-mask-1");

        // 若 mask 资源丢失，resolveMetadataReferences 应返回 null 拦截残缺重试
        mockResolveImageUrl.mockImplementation(async (key: string) => (key === "resource:region-mask-1" ? "" : `https://cdn.example/${key}`));
        expect(await resolveMetadataReferences(updatedNode.metadata!)).toBeNull();
    });
});
