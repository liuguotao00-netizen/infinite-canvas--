import { act, renderHook, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasSession } from "./use-canvas-editor";
import { useCanvasAudioStem } from "./use-canvas-audio-stem";
import type { CanvasPageState } from "./use-canvas-page-state";

function audioNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "audio-1",
        type: CanvasNodeType.Audio,
        title: "访谈",
        position: { x: 0, y: 0 },
        width: 340,
        height: 160,
        metadata: { storageKey: "resource:a", content: "https://cdn.example/a.mp3", bytes: 1024, durationMs: 30_000, ...metadata },
    };
}

function pageWith(nodes: CanvasNodeData[]) {
    const page = {
        projectId: "project-1",
        audioStemNodeId: null as string | null,
        setAudioStemNodeId: vi.fn(),
        nodesRef: { current: nodes },
        setSelectedNodeIds: vi.fn(),
        setSelectedConnectionId: vi.fn(),
        message: { info: vi.fn(), error: vi.fn(), success: vi.fn(), loading: vi.fn(() => vi.fn()) },
    };
    const signal = new AbortController().signal;
    return { page, signal };
}

function sessionWith(audioStem: unknown, signal: AbortSignal) {
    return { audioStem, signal } as unknown as CanvasSession;
}

test("打开分离弹窗前校验能力与来源；执行成功后选中结果并给出成功提示", async () => {
    const node = audioNode();
    const { page, signal } = pageWith([node]);
    const run = vi.fn(async (_source: CanvasNodeData, options: { onProgress?: (progress: { phase: "reading"; percent: number }) => void }) => {
        options.onProgress?.({ phase: "reading", percent: 40 });
        return { nodeIds: ["voice", "music"], detail: "ok" };
    });
    const audioStem = { capability: vi.fn(() => ({ available: true })), checkSource: vi.fn(() => node), run };
    const { result } = renderHook(() => useCanvasAudioStem(page as unknown as CanvasPageState, sessionWith(audioStem, signal)));
    vi.mocked(page.setAudioStemNodeId).mockClear();
    act(() => result.current.open(node));
    expect(audioStem.capability).toHaveBeenCalled();
    expect(page.setAudioStemNodeId).toHaveBeenCalledWith("audio-1");
    expect(result.current.error).toBe("");

    await act(async () => {
        await result.current.run("both", "audio-1");
    });
    expect(run).toHaveBeenCalledWith(node, expect.objectContaining({ selection: "both" }));
    expect(result.current.task).toMatchObject({ status: "succeeded", resultIds: ["voice", "music"] });
    expect(page.setSelectedNodeIds).toHaveBeenCalledWith(new Set(["voice"]));
    expect(page.message.success).toHaveBeenCalledWith("已生成人声与伴奏节点");
});

test("能力不可用、锁定或超限时不启动任务并明确提示", () => {
    const node = audioNode();
    const { page, signal } = pageWith([node]);
    const audioStem = { capability: vi.fn(() => ({ available: false, reason: "本机分离需要 HTTPS 或 localhost 安全环境" })), checkSource: vi.fn(), run: vi.fn() };
    const { result } = renderHook(() => useCanvasAudioStem(page as unknown as CanvasPageState, sessionWith(audioStem, signal)));
    vi.mocked(page.setAudioStemNodeId).mockClear();
    vi.mocked(page.message.error).mockClear();
    act(() => result.current.open(node));
    expect(page.message.error).toHaveBeenCalledWith("本机分离需要 HTTPS 或 localhost 安全环境");
    expect(page.setAudioStemNodeId).not.toHaveBeenCalled();

    act(() => result.current.open(audioNode({ locked: true })));
    expect(page.setAudioStemNodeId).not.toHaveBeenCalled();
    expect(audioStem.run).not.toHaveBeenCalled();

    const limited = audioNode({ bytes: 128 * 1024 * 1024 + 1 });
    const limitedPage = pageWith([limited]);
    const limitedHook = renderHook(() =>
        useCanvasAudioStem(limitedPage.page as unknown as CanvasPageState, sessionWith({ capability: () => ({ available: true }), checkSource: vi.fn(), run: vi.fn() }, limitedPage.signal)),
    );
    vi.mocked(limitedPage.page.setAudioStemNodeId).mockClear();
    act(() => limitedHook.result.current.open(limited));
    expect(limitedHook.result.current.error).toContain("128 MiB");
});

test("取消任务后进入 cancelled 并释放控制器，重试可重新执行成功", async () => {
    const node = audioNode();
    const { page, signal } = pageWith([node]);
    let calls = 0;
    const run = vi.fn((_source: CanvasNodeData, options: { signal: AbortSignal }) => {
        calls += 1;
        if (calls === 1) {
            return new Promise<{ nodeIds: string[]; detail: string }>((_resolve, reject) => {
                options.signal.addEventListener("abort", () => reject(options.signal.reason ?? new DOMException("取消", "AbortError")), { once: true });
            });
        }
        return Promise.resolve({ nodeIds: ["voice", "music"], detail: "ok" });
    });
    const audioStem = { capability: vi.fn(() => ({ available: true })), checkSource: vi.fn(() => node), run };
    const { result } = renderHook(() => useCanvasAudioStem(page as unknown as CanvasPageState, sessionWith(audioStem, signal)));

    let pending!: Promise<void>;
    act(() => {
        pending = result.current.run("both", "audio-1");
    });
    expect(result.current.task?.status).toBe("running");
    act(() => result.current.cancel());
    expect(result.current.task?.status).toBe("cancelling");
    await act(async () => {
        await pending;
    });
    expect(result.current.task?.status).toBe("cancelled");

    act(() => result.current.retry());
    await waitFor(() => expect(result.current.task?.status).toBe("succeeded"));
    expect(run).toHaveBeenCalledTimes(2);
    expect(run).toHaveBeenLastCalledWith(node, expect.objectContaining({ selection: "both" }));
});
