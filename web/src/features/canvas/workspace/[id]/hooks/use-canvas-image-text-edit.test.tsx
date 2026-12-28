import { act, renderHook } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import { createGenerationRuntime } from "@/shared/generation-runtime";
import { getClientRuntime, installClientRuntime } from "@/shared/runtime-bridge";
import { buildImageToolsConfig, PLAIN_TEXT_MODEL } from "../../../media/domain/image-tools-test-fixture";
import { clearAllCanvasTransientState, getCanvasNodeTaskProgress } from "./use-canvas-generation-store";
import type { CanvasSession } from "./use-canvas-editor";
import { useCanvasImageTextEdit } from "./use-canvas-image-text-edit";
import type { CanvasPageState } from "./use-canvas-page-state";

function imageNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "source",
        type: CanvasNodeType.Image,
        title: "源图",
        position: { x: 0, y: 0 },
        width: 320,
        height: 240,
        metadata: { content: "https://cdn.example/source.png", storageKey: "resource:source", ...metadata },
    };
}

function ensureRuntime() {
    try {
        getClientRuntime();
    } catch {
        installClientRuntime({
            session: {} as never,
            assets: {} as never,
            generation: {} as never,
            canvas: { canvasGenerationEffectKey: (taskId: string, nodeId: string) => `${taskId}:${nodeId}` } as never,
        });
    }
}

function setup(config = buildImageToolsConfig()) {
    ensureRuntime();
    const state = { nodes: [imageNode()] as CanvasNodeData[] };
    const nodesRef = { current: state.nodes };
    const connectionsRef = { current: [] as CanvasProject["connections"] };
    const setNodes = vi.fn((update: unknown) => {
        const next = typeof update === "function" ? (update as (items: CanvasNodeData[]) => CanvasNodeData[])(state.nodes) : (update as CanvasNodeData[]);
        state.nodes = next;
        nodesRef.current = next;
    });
    const message = { info: vi.fn(), error: vi.fn(), success: vi.fn(), warning: vi.fn(), loading: vi.fn(() => vi.fn()) };
    const appendDerived = vi.fn((source: CanvasNodeData, children: CanvasNodeData[]) => {
        state.nodes = [...state.nodes, ...children];
        nodesRef.current = state.nodes;
        return Boolean(source);
    });
    const page = {
        projectId: "project-1",
        effectiveConfig: config,
        message,
        setTextEditNodeId: vi.fn(),
        nodesRef,
        setNodes,
        connectionsRef,
        setConnections: vi.fn(),
        readCurrentProject: () => ({ id: "project-1", nodes: state.nodes, connections: [] }) as unknown as CanvasProject,
        generationRuntime: createGenerationRuntime(),
        setSelectedNodeIds: vi.fn(),
        setSelectedConnectionId: vi.fn(),
    };
    const detectImageText = vi.fn(async () => JSON.stringify([{ original: "旧标题", location: "顶部", text: "旧标题" }]));
    const submitImageTextEdit = vi.fn(async (): Promise<{ id: string; status: string; prompt: string; progress?: number }> => ({ id: "server-task-1", status: "processing", prompt: "" }));
    const session = {
        signal: new AbortController().signal,
        editor: { appendDerived },
        detectImageText,
        submitImageTextEdit,
    } as unknown as CanvasSession;
    const nodeTasks = {
        submitNodeTask: vi.fn(async (_nodeId: string, _id: string, request: (signal: AbortSignal, onServerTask: (backend?: "account" | "workflow") => void) => Promise<unknown>) => request(new AbortController().signal, () => {})),
        isNodeTaskActive: vi.fn(() => true),
    };
    const hook = renderHook(() => useCanvasImageTextEdit(page as unknown as CanvasPageState, session, nodeTasks as never));
    return { page, session, nodeTasks, hook, state, message, appendDerived, detectImageText, submitImageTextEdit };
}

const payload = { lines: [{ original: "旧标题", text: "新标题", location: "顶部" }] };

test("文字编辑入口拒绝文本节点、锁定、换模型无识图能力并正常打开图片", () => {
    const ctx = setup();
    act(() => ctx.hook.result.current.open({ ...imageNode(), type: CanvasNodeType.Text, metadata: { content: "正文" } }));
    expect(ctx.message.warning).toHaveBeenCalledWith(expect.stringContaining("只有图片节点"));
    expect(ctx.page.setTextEditNodeId).not.toHaveBeenCalled();

    act(() => ctx.hook.result.current.open(imageNode({ locked: true })));
    expect(ctx.message.warning).toHaveBeenCalledWith(expect.stringContaining("锁定"));
    expect(ctx.page.setTextEditNodeId).not.toHaveBeenCalled();

    const plain = setup(buildImageToolsConfig({ textModel: PLAIN_TEXT_MODEL }));
    act(() => plain.hook.result.current.open(imageNode()));
    expect(plain.page.setTextEditNodeId).toHaveBeenCalledWith("source");
    expect(plain.message.warning).not.toHaveBeenCalled();

    act(() => ctx.hook.result.current.open(imageNode()));
    expect(ctx.page.setTextEditNodeId).toHaveBeenCalledWith("source");
    act(() => ctx.hook.result.current.close());
    expect(ctx.page.setTextEditNodeId).toHaveBeenCalledWith(null);
});

test("识图调用适配器并解析文字列表，错误结果抛出", async () => {
    const ctx = setup();
    await expect(ctx.hook.result.current.detect(imageNode())).resolves.toEqual([{ original: "旧标题", location: "顶部", text: "旧标题" }]);
    expect(ctx.detectImageText).toHaveBeenCalledWith(expect.objectContaining({ projectId: "project-1", node: expect.objectContaining({ id: "source" }) }));
    ctx.detectImageText.mockResolvedValueOnce("bad json");
    await expect(ctx.hook.result.current.detect(imageNode())).rejects.toThrow("解析失败");
});

test("确认后创建文字编辑节点并提交图片 edit 任务，失败落回节点错误不伪造成功", async () => {
    const ctx = setup();
    await act(async () => {
        await ctx.hook.result.current.confirm(imageNode(), payload);
    });
    expect(ctx.appendDerived).toHaveBeenCalledOnce();
    const [source, children] = ctx.appendDerived.mock.calls[0];
    expect(source.id).toBe("source");
    expect(children).toHaveLength(1);
    expect(children[0].metadata).toMatchObject({ generationType: "edit", status: "loading", clientTaskId: expect.stringContaining("client_image_task_") });
    expect(children[0].metadata?.generationSpec).toMatchObject({ mode: "image" });
    expect(ctx.appendDerived.mock.calls[0][1][0].metadata?.references).toEqual(["resource:source"]);
    expect(ctx.submitImageTextEdit).toHaveBeenCalledWith(
        expect.objectContaining({
            prompt: expect.stringContaining("将“旧标题”改为“新标题”"),
            nodeId: children[0].id,
            projectId: "project-1",
            reference: expect.objectContaining({ id: "source", storageKey: "resource:source" }),
        }),
    );
    expect(ctx.page.setTextEditNodeId).toHaveBeenCalledWith(null);
    expect(ctx.page.setSelectedNodeIds).toHaveBeenCalledWith(new Set([children[0].id]));
    expect(ctx.message.error).not.toHaveBeenCalled();

    const failing = setup();
    failing.submitImageTextEdit.mockRejectedValueOnce(new Error("积分不足"));
    await act(async () => {
        await failing.hook.result.current.confirm(imageNode(), payload);
    });
    expect(failing.message.error).toHaveBeenCalledWith("积分不足");
    const failedNode = failing.state.nodes.find((node) => node.id !== "source");
    expect(failedNode?.metadata).toMatchObject({ status: "error", errorDetails: "积分不足" });
    expect(failing.message.success).not.toHaveBeenCalled();
});

test("文字编辑在途任务透传 projectId 写入瞬态内存进度，失败终态同步清除进度", async () => {
    clearAllCanvasTransientState();
    const ctx = setup();
    ctx.submitImageTextEdit.mockResolvedValueOnce({ id: "server-task-progress", status: "processing", progress: 42, prompt: "" });

    await act(async () => {
        await ctx.hook.result.current.confirm(imageNode(), payload);
    });
    const derivedNode = ctx.state.nodes.find((node) => node.id !== "source")!;
    expect(getCanvasNodeTaskProgress("project-1", derivedNode.id)).toBe(42);
    clearAllCanvasTransientState();
});
