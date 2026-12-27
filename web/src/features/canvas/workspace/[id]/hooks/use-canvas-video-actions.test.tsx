import { act, renderHook, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { createGenerationRuntime } from "@/shared/generation-runtime";
import { buildContainer } from "../../../media/domain/video-test-fixture";
import type { CanvasSession } from "./use-canvas-editor";
import { useCanvasVideoActions } from "./use-canvas-video-actions";
import type { CanvasPageState } from "./use-canvas-page-state";

function videoNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "v1",
        type: CanvasNodeType.Video,
        title: "视频",
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata: { storageKey: "resource:v", content: "https://cdn.example/v.mp4", durationMs: 5000, naturalWidth: 1280, naturalHeight: 720, ...metadata },
    };
}

function setup(nodes: CanvasNodeData[] = [videoNode()]) {
    const state = { nodes };
    const nodesRef = { current: nodes };
    const setNodes = vi.fn((update: unknown) => {
        const next = typeof update === "function" ? (update as (items: CanvasNodeData[]) => CanvasNodeData[])(state.nodes) : (update as CanvasNodeData[]);
        state.nodes = next;
        nodesRef.current = next;
    });
    const message = { info: vi.fn(), error: vi.fn(), success: vi.fn(), warning: vi.fn(), loading: vi.fn(() => vi.fn()) };
    const page = {
        projectId: "project-1",
        message,
        effectiveConfig: buildContainer(),
        nodes: state.nodes,
        nodesRef,
        connectionsRef: { current: [] },
        setNodes,
        setConnections: vi.fn(),
        setSelectedNodeIds: vi.fn(),
        setSelectedConnectionId: vi.fn(),
        generationRuntime: createGenerationRuntime(),
    };
    const videoFrames = { extractFrames: vi.fn(), captureFrame: vi.fn() };
    const videoSegment = { createSegment: vi.fn() };
    const appendDerived = vi.fn((_source: CanvasNodeData, children: CanvasNodeData[]) => {
        const next = [...nodesRef.current, ...children];
        state.nodes = next;
        nodesRef.current = next;
        return true;
    });
    const session = {
        signal: new AbortController().signal,
        editor: { patchNodeMetadata: vi.fn(), appendDerived },
        media: { downloadSubtitles: vi.fn(async () => {}) },
        videoFrames,
        videoSegment,
        submitVideoProcessing: vi.fn(),
    } as unknown as CanvasSession;
    const nodeTasks = {
        submitNodeTask: vi.fn(),
        isNodeTaskActive: vi.fn(() => true),
        handleStopNode: vi.fn(async () => {}),
        executeRetry: vi.fn(async () => []),
    };
    return { page, session, nodeTasks, videoFrames, videoSegment, message, setNodes, state, nodesRef, appendDerived };
}

test("截帧失败进入 failed 并提示，重试成功选中结果并回写时长；并发时拒绝重复启动", async () => {
    const ctx = setup();
    let attempts = 0;
    let release!: () => void;
    ctx.videoFrames.extractFrames.mockImplementation(async (_source: CanvasNodeData, _times: number[], options: { signal: AbortSignal }) => {
        attempts += 1;
        if (attempts === 1) {
            await new Promise<void>((resolve, reject) => {
                release = resolve;
                options.signal.addEventListener("abort", () => reject(options.signal.reason ?? new DOMException("取消", "AbortError")), { once: true });
            });
        }
        return { nodeIds: ["frame-1"], failures: [], durationMs: 6000, detail: attempts === 1 ? "失败" : "已提取 1 帧" };
    });
    const { result } = renderHook(() => useCanvasVideoActions(ctx.page as unknown as CanvasPageState, ctx.session, ctx.nodeTasks));
    let pending!: Promise<unknown>;
    act(() => {
        pending = result.current.extractFrames("v1", [1000]);
    });
    expect(result.current.task?.status).toBe("running");
    act(() => {
        void result.current.extractFrames("v1", [2000]);
    });
    expect(ctx.message.info).toHaveBeenCalledWith("已有视频任务正在执行，请稍候或取消后再试");
    await act(async () => {
        release();
        await pending;
    });
    expect(result.current.task?.status).toBe("succeeded");
    expect(ctx.setNodes).not.toHaveBeenCalled();
    expect(ctx.page.setSelectedNodeIds).toHaveBeenCalledWith(new Set(["frame-1"]));
    expect(ctx.session.editor.patchNodeMetadata).toHaveBeenCalledWith("v1", { durationMs: 6000 }, { requireSource: { storageKey: "resource:v", content: "https://cdn.example/v.mp4" } });

    const failing = setup();
    vi.mocked(failing.videoFrames.extractFrames).mockRejectedValueOnce(new Error("编码失败")).mockResolvedValueOnce({ nodeIds: ["frame-2"], failures: [], durationMs: 5000, detail: "已提取 1 帧" });
    const failedHook = renderHook(() => useCanvasVideoActions(failing.page as unknown as CanvasPageState, failing.session, failing.nodeTasks));
    await act(async () => {
        await failedHook.result.current.extractFrames("v1", [1000]);
    });
    expect(failedHook.result.current.task?.status).toBe("failed");
    expect(failedHook.result.current.task?.detail).toBe("编码失败");
    expect(failing.message.error).toHaveBeenCalledWith("编码失败");
    act(() => failedHook.result.current.retryTask());
    await waitFor(() => expect(failedHook.result.current.task?.status).toBe("succeeded"));
    expect(failing.videoFrames.extractFrames).toHaveBeenCalledTimes(2);
});

test("截帧取消后进入 cancelled 且不写入节点，重试可再次执行", async () => {
    const ctx = setup();
    ctx.videoFrames.extractFrames.mockImplementationOnce((_source: CanvasNodeData, _times: number[], options: { signal: AbortSignal }) =>
        new Promise((_resolve, reject) => options.signal.addEventListener("abort", () => reject(options.signal.reason ?? new DOMException("取消", "AbortError")), { once: true })),
    ).mockResolvedValueOnce({ nodeIds: ["frame-1"], failures: [], durationMs: 5000, detail: "ok" });
    const { result } = renderHook(() => useCanvasVideoActions(ctx.page as unknown as CanvasPageState, ctx.session, ctx.nodeTasks));
    let pending!: Promise<unknown>;
    act(() => {
        pending = result.current.extractFrames("v1", [1000]);
    });
    act(() => result.current.cancelTask());
    expect(result.current.task?.status).toBe("cancelling");
    await act(async () => {
        await pending;
    });
    expect(result.current.task?.status).toBe("cancelled");
    expect(ctx.session.editor.appendDerived).not.toHaveBeenCalled();
    act(() => result.current.retryTask());
    await waitFor(() => expect(result.current.task?.status).toBe("succeeded"));
});

test("增强任务提交失败落回结果节点错误并支持重试；提交中取消调用停止任务", async () => {
    const ctx = setup();
    ctx.nodeTasks.submitNodeTask.mockImplementation(async (_nodeId: string, _id: string, request: (signal: AbortSignal, onServerTask: (backend?: "account" | "workflow") => void) => Promise<unknown>) => request(new AbortController().signal, () => {}));
    vi.mocked(ctx.session.submitVideoProcessing).mockRejectedValueOnce(new Error("积分不足"));
    const failedHook = renderHook(() => useCanvasVideoActions(ctx.page as unknown as CanvasPageState, ctx.session, ctx.nodeTasks));
    await act(async () => {
        await failedHook.result.current.enhanceVideo("v1", { model: "enhance-1", resolution: "1080p", fps: 60, bitrateLevel: "high" });
    });
    expect(failedHook.result.current.task?.status).toBe("failed");
    expect(failedHook.result.current.task?.detail).toContain("积分不足");
    expect(ctx.message.error).toHaveBeenCalledWith("积分不足");
    expect(ctx.appendDerived).toHaveBeenCalledOnce();
    const failedNode = ctx.nodesRef.current.find((node) => node.metadata?.status === "error");
    expect(failedNode?.metadata).toMatchObject({ generationMode: "video", videoEditOperation: "enhance", model: "enhance-1", status: "error", errorDetails: "积分不足" });
    expect(failedNode?.metadata?.videoEnhance).toMatchObject({ sourceNodeId: "v1", model: "enhance-1", resolution: "1080p", fps: 60, bitrateLevel: "high" });
    act(() => failedHook.result.current.retryTask());
    expect(ctx.nodeTasks.executeRetry).toHaveBeenCalledWith(failedNode);

    const cancelCtx = setup();
    let rejectSubmit!: (error: Error) => void;
    cancelCtx.nodeTasks.submitNodeTask.mockImplementation((_nodeId: string, _id: string, request: (signal: AbortSignal) => Promise<unknown>) => {
        request(new AbortController().signal);
        return new Promise((_resolve, reject) => { rejectSubmit = reject; });
    });
    const cancelHook = renderHook(() => useCanvasVideoActions(cancelCtx.page as unknown as CanvasPageState, cancelCtx.session, cancelCtx.nodeTasks));
    let pending!: Promise<unknown>;
    act(() => {
        pending = cancelHook.result.current.depthVideo("v1", { model: "depth-1" });
    });
    await waitFor(() => expect(cancelHook.result.current.task?.nodeId).toBeTruthy());
    act(() => cancelHook.result.current.cancelTask());
    expect(cancelCtx.nodeTasks.handleStopNode).toHaveBeenCalledWith(cancelHook.result.current.task?.nodeId);
    expect(cancelHook.result.current.task?.status).toBe("cancelling");
    await act(async () => {
        rejectSubmit(new DOMException("已取消", "AbortError"));
        await pending;
    });
    expect(cancelHook.result.current.task?.status).toBe("cancelled");
});

test("字幕下载走媒体适配动作并给出成功/失败提示", async () => {
    const ctx = setup();
    const { result } = renderHook(() => useCanvasVideoActions(ctx.page as unknown as CanvasPageState, ctx.session, ctx.nodeTasks));
    await act(async () => {
        await result.current.downloadSubtitles(ctx.state.nodes[0]);
    });
    expect(ctx.session.media.downloadSubtitles).toHaveBeenCalledWith(ctx.state.nodes[0]);
    expect(ctx.message.success).toHaveBeenCalledWith("已下载字幕 SRT 文件");
    vi.mocked(ctx.session.media.downloadSubtitles).mockRejectedValueOnce(new Error("当前视频没有字幕数据"));
    await act(async () => {
        await result.current.downloadSubtitles(ctx.state.nodes[0]);
    });
    expect(ctx.message.error).toHaveBeenCalledWith("当前视频没有字幕数据");
});
