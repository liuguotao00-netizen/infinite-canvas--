import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { buildContainer } from "../domain/video-test-fixture";
import { createVideoProcessingService, type VideoProcessingPorts } from "./video-processing";
import type { VideoProcessingPlan } from "../domain/video-processing";

function videoNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "video-1",
        type: CanvasNodeType.Video,
        title: "原视频",
        position: { x: 10, y: 20 },
        width: 320,
        height: 180,
        metadata: { storageKey: "resource:video-1", content: "https://cdn.example/v.mp4", durationMs: 10_000, naturalWidth: 1280, naturalHeight: 720, ...metadata },
    };
}

function fixture(source = videoNode(), options: { submitError?: Error; commit?: boolean } = {}) {
    let latest: CanvasNodeData | undefined = source;
    const ports: VideoProcessingPorts = {
        readCurrentNode: vi.fn(() => latest),
        newTaskId: vi.fn(() => "client_video_task_1"),
        createResultNode: vi.fn((_origin, plan: VideoProcessingPlan, identity): CanvasNodeData => ({
            id: "result-1",
            type: CanvasNodeType.Video,
            title: `原视频 · ${plan.titleSuffix}`,
            position: { x: 0, y: 0 },
            width: 420,
            height: 236,
            metadata: {
                status: "loading" as const,
                model: plan.model,
                mode: plan.operation,
                videoEditOperation: plan.operation,
                clientTaskId: identity.clientTaskId,
                taskId: identity.clientTaskId,
                startedAt: identity.startedAt,
                ...(plan.operation === "enhance" ? { videoEnhance: plan.metadata } : { videoDepth: plan.metadata }),
            },
        })),
        commitDerived: vi.fn(() => options.commit !== false),
        submit: vi.fn(async () => {
            if (options.submitError) throw options.submitError;
        }),
        fail: vi.fn(),
    };
    return { ports, service: createVideoProcessingService(ports), source, config: buildContainer(), setLatest: (node: CanvasNodeData | undefined) => { latest = node; } };
}

test("增强处理校验通过后原子派生结果节点并提交任务，失败落回节点错误", async () => {
    const { service, ports, source, config } = fixture();
    const created: string[] = [];
    const result = await service.run(source, { operation: "enhance", params: { model: "enhance-1", resolution: "1080p", fps: 60, bitrateLevel: "high" } }, config, {
        signal: new AbortController().signal,
        onNodeCreated: (id) => created.push(id),
    });
    expect(result).toMatchObject({ nodeId: "result-1", clientTaskId: "client_video_task_1" });
    expect(created).toEqual(["result-1"]);
    expect(ports.commitDerived).toHaveBeenCalledOnce();
    expect(ports.commitDerived).toHaveBeenCalledWith(source, [expect.objectContaining({ id: "result-1", type: CanvasNodeType.Video })]);
    expect(ports.submit).toHaveBeenCalledWith(expect.objectContaining({ node: expect.objectContaining({ id: "result-1" }), source, plan: expect.objectContaining({ operation: "enhance" }) }));
    expect(ports.fail).not.toHaveBeenCalled();

    const failing = fixture(videoNode(), { submitError: new Error("积分不足") });
    await expect(failing.service.run(failing.source, { operation: "depth", params: { model: "depth-1" } }, failing.config, { signal: new AbortController().signal })).rejects.toThrow("积分不足");
    expect(failing.ports.fail).toHaveBeenCalledWith("result-1", "client_video_task_1", expect.objectContaining({ message: "积分不足" }));
});

test("能力/锁定/换源校验失败不创建节点也不提交任务；取消不伪造失败节点", async () => {
    const { service, ports, source, config } = fixture();
    await expect(service.run(source, { operation: "enhance", params: { model: "gen", resolution: "1080p", fps: 60 } }, config, { signal: new AbortController().signal })).rejects.toThrow("不支持画质增强");
    const locked = fixture(videoNode({ locked: true }));
    await expect(locked.service.run(locked.source, { operation: "depth", params: { model: "depth-1" } }, locked.config, { signal: new AbortController().signal })).rejects.toThrow("锁定");
    expect(ports.commitDerived).not.toHaveBeenCalled();

    const failedCommit = fixture(videoNode(), { commit: false });
    await expect(failedCommit.service.run(failedCommit.source, { operation: "depth", params: { model: "depth-1" } }, failedCommit.config, { signal: new AbortController().signal })).rejects.toThrow("无法写入");
    expect(failedCommit.ports.submit).not.toHaveBeenCalled();

    const changed = fixture();
    vi.mocked(changed.ports.commitDerived).mockImplementation(() => {
        changed.setLatest(videoNode({ content: "https://cdn.example/other.mp4" }));
        return false;
    });
    await expect(changed.service.run(changed.source, { operation: "depth", params: { model: "depth-1" } }, changed.config, { signal: new AbortController().signal })).rejects.toThrow("无法写入");

    const controller = new AbortController();
    controller.abort(new DOMException("已取消", "AbortError"));
    const cancelled = fixture();
    await expect(cancelled.service.run(cancelled.source, { operation: "depth", params: { model: "depth-1" } }, cancelled.config, { signal: controller.signal })).rejects.toHaveProperty("name", "AbortError");
    expect(cancelled.ports.commitDerived).not.toHaveBeenCalled();
    expect(cancelled.ports.fail).not.toHaveBeenCalled();
});
