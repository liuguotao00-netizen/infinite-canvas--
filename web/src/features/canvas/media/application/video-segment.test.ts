import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { buildContainer } from "../domain/video-test-fixture";
import { createVideoSegmentService, type VideoSegmentPorts } from "./video-segment";

function videoNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "video-1",
        type: CanvasNodeType.Video,
        title: "原视频",
        position: { x: 100, y: 80 },
        width: 360,
        height: 200,
        metadata: { storageKey: "resource:video-1", content: "https://cdn.example/v.mp4", durationMs: 10_000, bytes: 4096, mimeType: "video/mp4", ...metadata },
    };
}

function fixture(source = videoNode()) {
    let latest: CanvasNodeData | undefined = source;
    let nextId = 0;
    const ports: VideoSegmentPorts = {
        resolve: vi.fn(async () => "https://cdn.example/v.mp4"),
        trimAndUpload: vi.fn(async (_url, range, options) => {
            options.onProgress?.({ phase: "encoding", percent: 55 });
            return {
                url: "https://cdn.example/clip.mp4",
                storageKey: "video:clip",
                bytes: 2048,
                mimeType: "video/mp4",
                width: 1280,
                height: 720,
                durationMs: range.endMs - range.startMs,
            };
        }),
        readCurrentNode: vi.fn(() => latest),
        commitDerived: vi.fn(() => true),
        newId: vi.fn(() => `node-${++nextId}`),
    };
    return { ports, service: createVideoSegmentService(ports), source, config: buildContainer(), setLatest: (node: CanvasNodeData | undefined) => { latest = node; } };
}

test("参考片段裁剪上传后一次事务提交片段节点、待生成节点与连线", async () => {
    const { service, ports, source, config } = fixture();
    const progress: Array<{ phase: string; percent: number }> = [];
    const result = await service.createSegment(
        source,
        config,
        { range: { startMs: 1000, endMs: 3500 }, model: "gen", operation: "reference_to_video", prompt: "重新生成这一段" },
        { signal: new AbortController().signal, onProgress: (item) => progress.push(item) },
    );
    expect(result.clipNodeId).toBe("node-1");
    expect(result.targetNodeId).toBe("node-2");
    expect(result.plan.seconds).toBe("4");
    expect(progress).toEqual([{ phase: "encoding", percent: 55 }]);
    expect(ports.trimAndUpload).toHaveBeenCalledWith("https://cdn.example/v.mp4", { startMs: 1000, endMs: 3500 }, expect.objectContaining({ filename: "原视频-片段.mp4", durationMs: 10_000 }));

    expect(ports.commitDerived).toHaveBeenCalledOnce();
    const [committedSource, children, edges] = vi.mocked(ports.commitDerived).mock.calls[0];
    expect(committedSource).toBe(source);
    expect(children.map((node) => node.type)).toEqual([CanvasNodeType.Video, CanvasNodeType.Video]);
    const [clipNode, targetNode] = children;
    expect(clipNode).toMatchObject({
        id: "node-1",
        title: "原视频 片段",
        position: { x: 100 + 360 + 96, y: 80 },
        metadata: { content: "https://cdn.example/clip.mp4", storageKey: "video:clip", status: "success", durationMs: 2500, naturalWidth: 1280, naturalHeight: 720 },
    });
    expect(targetNode).toMatchObject({
        id: "node-2",
        type: CanvasNodeType.Video,
        title: "原视频 · 参考视频生成",
        metadata: {
            status: "idle",
            generationMode: "video",
            model: "gen",
            channelId: "ch",
            prompt: "重新生成这一段",
            composerContent: "重新生成这一段",
            videoEditOperation: "reference_to_video",
            videoReferenceMode: "all",
            seconds: "4",
            size: "16:9",
        },
    });
    expect(targetNode.metadata?.generationSpec).toMatchObject({ mode: "video", prompt: "重新生成这一段" });
    expect(edges).toEqual([
        { fromId: "node-1", toId: "node-2" },
        { fromId: "video-1", toId: "node-1" },
    ]);
});

test("片段范围、模型能力、锁定和换源校验在提交前拦截", async () => {
    const { service, ports, source, config } = fixture();
    await expect(service.createSegment(source, config, { range: { startMs: 0, endMs: 50 }, model: "gen", operation: "reference_to_video" }, { signal: new AbortController().signal })).rejects.toThrow("0.1 秒");
    await expect(service.createSegment(source, config, { range: { startMs: 0, endMs: 1000 }, model: "missing", operation: "reference_to_video" }, { signal: new AbortController().signal })).rejects.toThrow("不支持参考视频");
    expect(ports.trimAndUpload).not.toHaveBeenCalled();
    const missingDuration = fixture(videoNode({ durationMs: undefined }));
    await expect(missingDuration.service.createSegment(missingDuration.source, missingDuration.config, { range: { startMs: 0, endMs: 1000 }, model: "gen", operation: "reference_to_video" }, { signal: new AbortController().signal })).rejects.toThrow("时长");

    const locked = fixture(videoNode({ locked: true }));
    await expect(locked.service.createSegment(locked.source, locked.config, { range: { startMs: 0, endMs: 1000 }, model: "gen", operation: "reference_to_video" }, { signal: new AbortController().signal })).rejects.toThrow("锁定");
    expect(locked.ports.trimAndUpload).not.toHaveBeenCalled();

    const changed = fixture();
    vi.mocked(changed.ports.trimAndUpload).mockImplementation(async () => {
        changed.setLatest(videoNode({ content: "https://cdn.example/other.mp4" }));
        return { url: "https://cdn.example/clip.mp4", storageKey: "video:clip", durationMs: 1000 };
    });
    await expect(changed.service.createSegment(changed.source, changed.config, { range: { startMs: 0, endMs: 1000 }, model: "gen", operation: "reference_to_video" }, { signal: new AbortController().signal })).rejects.toThrow("已变化");
    expect(changed.ports.commitDerived).not.toHaveBeenCalled();

    const failed = fixture();
    vi.mocked(failed.ports.commitDerived).mockReturnValue(false);
    await expect(failed.service.createSegment(failed.source, failed.config, { range: { startMs: 0, endMs: 1000 }, model: "gen", operation: "reference_to_video" }, { signal: new AbortController().signal })).rejects.toThrow("无法写入");
});
