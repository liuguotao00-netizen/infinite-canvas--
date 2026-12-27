import { act, renderHook, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import { createGenerationRuntime } from "@/shared/generation-runtime";
import { buildImageToolsConfig, LAYER_DEDICATED_MODEL, PLAIN_IMAGE_MODEL, VISION_TEXT_MODEL } from "../../../media/domain/image-tools-test-fixture";
import type { CanvasSession } from "./use-canvas-editor";
import { useCanvasImageLayerDecomposition } from "./use-canvas-image-layer-decomposition";
import type { CanvasPageState } from "./use-canvas-page-state";

function sourceNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "source",
        type: CanvasNodeType.Image,
        title: "源图",
        position: { x: 0, y: 0 },
        width: 400,
        height: 300,
        metadata: { content: "https://cdn.example/source.png", storageKey: "resource:source", naturalWidth: 1024, naturalHeight: 768, ...metadata },
    };
}

function planText() {
    return JSON.stringify({
        canPlan: true,
        layers: [
            { name: "背景", description: "底板", kind: "background", generation: { prompt: "移除主体并补全", background: "opaque" } },
            { name: "主体", description: "中央物体", kind: "object", generation: { prompt: "仅保留主体", background: "transparent" }, removeFromBackground: true },
        ],
    });
}

function setup(config = buildImageToolsConfig()) {
    const state = { node: sourceNode() };
    const message = { info: vi.fn(), error: vi.fn(), success: vi.fn(), warning: vi.fn(), loading: vi.fn(() => vi.fn()) };
    const upsertDerived = vi.fn((_source: CanvasNodeData, children: CanvasNodeData[], edges: Array<{ fromId: string; toId: string }>) => {
        void children;
        void edges;
        return true;
    });
    const page = {
        projectId: "project-1",
        effectiveConfig: config,
        message,
        setLayerDecomposeNodeId: vi.fn(),
        readCurrentProject: () => ({ id: "project-1", nodes: [state.node], connections: [] }) as unknown as CanvasProject,
        generationRuntime: createGenerationRuntime(),
        setSelectedNodeIds: vi.fn(),
        setSelectedConnectionId: vi.fn(),
        setDialogNodeId: vi.fn(),
    };
    const planImageLayers = vi.fn(async () => ({ text: planText(), taskId: "plan-task-1", model: VISION_TEXT_MODEL }));
    const runImageLayerDecompositionTask = vi.fn(
        async (input: {
            clientTaskId: string;
            onTaskCreated?: (id: string) => void;
            onProgress?: (progress: { stage?: "extract"; percent?: number; detail?: string }) => void;
            signal: AbortSignal;
        }): Promise<{ status: "succeeded" | "failed" | "stopped"; taskId?: string; resultJson?: string; outputs?: unknown[]; detail?: string }> => {
            input.onTaskCreated?.("task-1");
            input.onProgress?.({ stage: "extract", percent: 60, detail: "正在拆分图层..." });
            return { status: "succeeded", taskId: "task-1", resultJson: "{}", outputs: [] };
        },
    );
    const materializeImageLayerOutputs = vi.fn(async () => [
        { url: "https://cdn.example/l0.png", storageKey: "resource:l0", width: 1024, height: 768, assetId: "asset-0", raster: { nonempty: true, transparent: false, width: 1024, height: 768 } },
        { url: "https://cdn.example/l1.png", storageKey: "resource:l1", width: 1024, height: 768, assetId: "asset-1", raster: { nonempty: true, transparent: true, width: 1024, height: 768 } },
    ]);
    const materializeImageLayerLocal = vi.fn(async () => ({
        url: "https://cdn.example/local-1.png",
        storageKey: "resource:local-1",
        width: 1024,
        height: 768,
        raster: { nonempty: true, transparent: true, width: 1024, height: 768 },
    }));
    const session = {
        signal: new AbortController().signal,
        editor: { upsertDerived },
        inspectImageLayerSource: vi.fn(async () => ({ width: 1024, height: 768 })),
        planImageLayers,
        runImageLayerDecompositionTask,
        materializeImageLayerOutputs,
        materializeImageLayerLocal,
    } as unknown as CanvasSession;
    const hook = renderHook(() => useCanvasImageLayerDecomposition(page as unknown as CanvasPageState, session));
    return { page, session, hook, state, message, upsertDerived, planImageLayers, runImageLayerDecompositionTask, materializeImageLayerOutputs, materializeImageLayerLocal };
}

const payload = { prompt: "拆分背景与主体", plannerModel: VISION_TEXT_MODEL, regions: [], generationConfig: { model: LAYER_DEDICATED_MODEL } };

test("点击开始拆分立即关闭弹窗，无需二次报价确认，全自动连续执行并写入画布图层组", async () => {
    const ctx = setup();
    act(() => ctx.hook.result.current.open(sourceNode({ locked: true })));
    expect(ctx.message.warning).toHaveBeenCalledWith(expect.stringContaining("锁定"));
    expect(ctx.page.setLayerDecomposeNodeId).not.toHaveBeenCalled();

    const layeredOnly = buildImageToolsConfig({
        imageModels: [PLAIN_IMAGE_MODEL],
        publicChannels: [
            {
                ...buildImageToolsConfig().publicChannels[0],
                models: [VISION_TEXT_MODEL, PLAIN_IMAGE_MODEL],
                modelCosts: buildImageToolsConfig().publicChannels[0].modelCosts!.filter((item) => item.model === VISION_TEXT_MODEL || item.model === PLAIN_IMAGE_MODEL),
            },
        ],
    });
    const opened = setup(layeredOnly);
    act(() => opened.hook.result.current.open(sourceNode()));
    expect(opened.page.setLayerDecomposeNodeId).toHaveBeenCalledWith("source");

    act(() => ctx.hook.result.current.open(sourceNode()));
    expect(ctx.page.setLayerDecomposeNodeId).toHaveBeenCalledWith("source");

    act(() => {
        ctx.hook.result.current.confirm(sourceNode(), payload);
    });
    // 点击「开始拆分」立即关闭弹窗。
    expect(ctx.page.setLayerDecomposeNodeId).toHaveBeenLastCalledWith(null);

    await waitFor(() => expect(ctx.hook.result.current.task?.status).toBe("succeeded"));
    expect(ctx.upsertDerived).toHaveBeenCalledOnce();
    const [source, children, edges] = ctx.upsertDerived.mock.calls[0];
    expect(source.id).toBe("source");
    expect(children).toHaveLength(3);
    expect(children[0].metadata?.imageLayerGroup?.layers).toHaveLength(2);
    expect(edges).toHaveLength(3);
    expect(ctx.planImageLayers).toHaveBeenCalledWith(
        expect.objectContaining({
            plannerModel: VISION_TEXT_MODEL,
            projectId: "project-1",
            canvas: { width: 1024, height: 768 },
            clientTaskId: expect.stringMatching(/^layer-plan-/),
        }),
    );
    expect(ctx.runImageLayerDecompositionTask).toHaveBeenCalledWith(
        expect.objectContaining({
            projectId: "project-1",
            clientTaskId: "layer-native-plan-task-1",
            config: expect.objectContaining({ model: LAYER_DEDICATED_MODEL, count: "1" }),
        }),
    );
    expect(ctx.hook.result.current.task?.resultIds).toEqual([children[0].id, children[1].id, children[2].id]);
    expect(ctx.page.setSelectedNodeIds).toHaveBeenCalledWith(new Set([children[0].id]));
    expect(ctx.page.setDialogNodeId).toHaveBeenCalledWith(null);
    expect(ctx.message.success).toHaveBeenCalledWith("已生成 2 个图层");
});

test("失败不写入画布，原图变化后重试被拒绝，恢复原图后直接重试成功", async () => {
    const ctx = setup();
    ctx.runImageLayerDecompositionTask.mockResolvedValueOnce({ status: "failed", taskId: "task-1", detail: "上游失败" });
    act(() => {
        ctx.hook.result.current.confirm(sourceNode(), payload);
    });
    await waitFor(() => expect(ctx.hook.result.current.task?.status).toBe("failed"));
    expect(ctx.hook.result.current.task?.detail).toBe("上游失败");
    expect(ctx.upsertDerived).not.toHaveBeenCalled();
    expect(ctx.message.error).toHaveBeenCalledWith("上游失败");

    ctx.state.node = sourceNode({ content: "https://cdn.example/changed.png" });
    act(() => ctx.hook.result.current.retryTask());
    expect(ctx.hook.result.current.task?.status).toBe("failed");
    expect(ctx.hook.result.current.task?.detail).toContain("原图已变化");
    expect(ctx.runImageLayerDecompositionTask).toHaveBeenCalledTimes(1);

    ctx.state.node = sourceNode();
    act(() => ctx.hook.result.current.retryTask());
    await waitFor(() => expect(ctx.hook.result.current.task?.status).toBe("succeeded"));
    expect(ctx.upsertDerived).toHaveBeenCalledOnce();
    expect(ctx.runImageLayerDecompositionTask).toHaveBeenCalledTimes(2);
});

test("运行中重复触发被拦截，关闭弹窗不影响后台执行，取消后不写入节点并支持关闭提示", async () => {
    const ctx = setup();
    ctx.runImageLayerDecompositionTask.mockImplementationOnce((input: { signal: AbortSignal }) => {
        return new Promise((_resolve, reject) => {
            if (input.signal.aborted) {
                reject(input.signal.reason ?? new DOMException("已取消", "AbortError"));
                return;
            }
            input.signal.addEventListener("abort", () => reject(input.signal.reason ?? new DOMException("已取消", "AbortError")), { once: true });
        });
    });

    act(() => {
        ctx.hook.result.current.confirm(sourceNode(), payload);
    });
    await waitFor(() => expect(ctx.hook.result.current.task?.status).toBe("running"));

    // 重复点击或再次打开均被拦截，不重复发单。
    act(() => ctx.hook.result.current.confirm(sourceNode(), payload));
    act(() => ctx.hook.result.current.open(sourceNode()));
    expect(ctx.message.info).toHaveBeenCalledTimes(2);

    // 关闭弹窗不影响后台运行中的拆层任务。
    act(() => ctx.hook.result.current.close());
    expect(ctx.hook.result.current.task?.status).toBe("running");

    // 显式取消进入 cancelled，且不写画布。
    act(() => ctx.hook.result.current.cancelTask());
    expect(ctx.hook.result.current.task?.status).toBe("cancelling");
    await waitFor(() => expect(ctx.hook.result.current.task?.status).toBe("cancelled"));
    expect(ctx.upsertDerived).not.toHaveBeenCalled();
    expect(ctx.message.error).not.toHaveBeenCalled();

    act(() => ctx.hook.result.current.dismissTask());
    expect(ctx.hook.result.current.task).toBeNull();
});
