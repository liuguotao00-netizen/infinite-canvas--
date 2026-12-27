import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import type { CapturedVideoFrame, VideoFrameCaptureRequest, VideoFramePorts } from "./video-frames";
import { createVideoFrameService } from "./video-frames";

function videoNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "video-1",
        type: CanvasNodeType.Video,
        title: "原视频",
        position: { x: 100, y: 50 },
        width: 320,
        height: 180,
        metadata: { storageKey: "resource:video-1", content: "https://cdn.example/v.mp4", durationMs: 5000, ...metadata },
    };
}

function fixture(source = videoNode()) {
    let latest: CanvasNodeData | undefined = source;
    const frames: CapturedVideoFrame[] = [];
    const ports: VideoFramePorts = {
        resolve: vi.fn(async () => "https://cdn.example/v.mp4"),
        capture: vi.fn(async (_url, request: VideoFrameCaptureRequest, _signal, onProgress) => {
            const times = request.position ? [request.position === "first" ? 0 : 4999] : request.timesMs || [];
            const result = {
                durationMs: 5000,
                frames: times.map((timeMs) => ({ timeMs, image: { url: `blob:${timeMs}`, storageKey: `image:${timeMs}`, width: 640, height: 360, bytes: 100, mimeType: "image/png" } })),
                failures: [],
            };
            times.forEach((_time, index) => onProgress?.({ phase: "uploading", completed: index + 1, total: times.length }));
            return result;
        }),
        createNodes: vi.fn((_origin: CanvasNodeData, items: CapturedVideoFrame[]) => items.map((item) => {
            const node: CanvasNodeData = {
                id: `frame-${item.timeMs}`,
                type: CanvasNodeType.Image,
                title: `画面 ${item.timeMs}`,
                position: { x: 0, y: 0 },
                width: 320,
                height: 180,
                metadata: { content: item.image.url, videoFrameTimeMs: item.timeMs, videoFrameSourceNodeId: source.id },
            };
            frames.push(item);
            return node;
        })),
        readCurrentNode: vi.fn(() => latest),
        commitDerived: vi.fn(() => true),
    };
    return { ports, service: createVideoFrameService(ports), source, setLatest: (node: CanvasNodeData | undefined) => { latest = node; } };
}

test("多帧提取按规划时间点截取并通过一次事务提交节点与连边", async () => {
    const { service, ports, source } = fixture();
    const progress: number[] = [];
    const result = await service.extractFrames(source, [4000, 1000, 1000], { signal: new AbortController().signal, onProgress: (item) => progress.push(item.completed) });
    expect(result.nodeIds).toEqual(["frame-1000", "frame-4000"]);
    expect(result.durationMs).toBe(5000);
    expect(result.detail).toContain("2 帧");
    expect(progress).toEqual([1, 2]);
    expect(ports.capture).toHaveBeenCalledWith("https://cdn.example/v.mp4", { timesMs: [1000, 4000], durationMs: 5000 }, expect.any(AbortSignal), expect.any(Function));
    expect(ports.commitDerived).toHaveBeenCalledOnce();
    const [committedSource, children] = vi.mocked(ports.commitDerived).mock.calls[0];
    expect(committedSource).toBe(source);
    expect(children.map((node) => node.id)).toEqual(["frame-1000", "frame-4000"]);
    expect(source.metadata).toEqual({ storageKey: "resource:video-1", content: "https://cdn.example/v.mp4", durationMs: 5000 });
});

test("单帧首尾帧复用同一服务，当前位置缺失、锁定、换源在提交前拒绝", async () => {
    const { service, ports, source } = fixture();
    const first = await service.captureFrame(source, "first", { signal: new AbortController().signal });
    expect(first.nodeIds).toEqual(["frame-0"]);
    expect(ports.capture).toHaveBeenLastCalledWith("https://cdn.example/v.mp4", { timesMs: [0], durationMs: 5000 }, expect.any(AbortSignal), undefined);
    await expect(service.captureFrame(source, "current", { signal: new AbortController().signal })).rejects.toThrow("播放位置");
    expect(ports.capture).toHaveBeenCalledTimes(1);

    const locked = fixture(videoNode({ locked: true }));
    await expect(locked.service.captureFrame(locked.source, "first", { signal: new AbortController().signal })).rejects.toThrow("锁定");
    expect(locked.ports.resolve).not.toHaveBeenCalled();

    const changed = fixture();
    vi.mocked(changed.ports.capture).mockImplementation(async () => {
        changed.setLatest(videoNode({ content: "https://cdn.example/new.mp4" }));
        return { durationMs: 5000, frames: [{ timeMs: 0, image: { url: "blob:0", width: 10, height: 10 } }], failures: [] };
    });
    await expect(changed.service.extractFrames(changed.source, [0], { signal: new AbortController().signal })).rejects.toThrow("已变化");
    expect(changed.ports.commitDerived).not.toHaveBeenCalled();

    const failedCommit = fixture();
    vi.mocked(failedCommit.ports.commitDerived).mockReturnValue(false);
    await expect(failedCommit.service.extractFrames(failedCommit.source, [0], { signal: new AbortController().signal })).rejects.toThrow("无法写入");
});

test("部分帧失败只提交成功帧；全部失败与取消不提交半成品", async () => {
    const partial = fixture();
    vi.mocked(partial.ports.capture).mockResolvedValue({
        durationMs: 5000,
        frames: [{ timeMs: 1000, image: { url: "blob:1", width: 10, height: 10 } }],
        failures: [{ timeMs: 2000, error: "定位失败" }],
    });
    const result = await partial.service.extractFrames(partial.source, [1000, 2000], { signal: new AbortController().signal });
    expect(result.nodeIds).toEqual(["frame-1000"]);
    expect(result.failures).toHaveLength(1);
    expect(result.detail).toContain("1 帧未成功");

    const none = fixture();
    vi.mocked(none.ports.capture).mockResolvedValue({ durationMs: 5000, frames: [], failures: [{ timeMs: 1000, error: "无法读取画面" }] });
    await expect(none.service.extractFrames(none.source, [1000], { signal: new AbortController().signal })).rejects.toThrow("无法读取画面");
    expect(none.ports.createNodes).not.toHaveBeenCalled();

    const controller = new AbortController();
    controller.abort(new DOMException("已取消", "AbortError"));
    const cancelled = fixture();
    await expect(cancelled.service.extractFrames(cancelled.source, [1000], { signal: controller.signal })).rejects.toHaveProperty("name", "AbortError");
    expect(cancelled.ports.capture).not.toHaveBeenCalled();
    expect(cancelled.ports.commitDerived).not.toHaveBeenCalled();
});
