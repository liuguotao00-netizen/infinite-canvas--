import { expect, test } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { buildContainer } from "./video-test-fixture";
import { videoNodeToolReasons } from "./video-tools";

function videoNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "v1",
        type: CanvasNodeType.Video,
        title: "视频",
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata: { storageKey: "resource:v1", content: "https://cdn.example/v.mp4", durationMs: 10_000, naturalWidth: 1280, naturalHeight: 720, ...metadata },
    };
}

test("视频工具禁用原因覆盖锁定、空节点、模型缺失与字幕数据", () => {
    const config = buildContainer();
    expect(videoNodeToolReasons(videoNode(), config)).toEqual({ subtitles: "当前视频没有字幕数据" });
    expect(videoNodeToolReasons(videoNode({ subtitleEntries: [{ index: 1, startMs: 0, endMs: 1000, text: "字幕" }] }), config)).toEqual({});
    const locked = videoNodeToolReasons(videoNode({ locked: true }), config);
    expect(locked.frames).toContain("锁定");
    expect(locked.segment).toContain("锁定");
    expect(locked.enhance).toContain("锁定");
    expect(locked.depth).toContain("锁定");
    expect(locked.subtitles).toBe("当前视频没有字幕数据");

    const empty = videoNode({ content: "", storageKey: "" });
    expect(videoNodeToolReasons(empty, config).frames).toContain("为空");

    const noModels = { ...config, models: [], videoModels: [], publicChannels: [] };
    const reasons = videoNodeToolReasons(videoNode(), noModels);
    expect(reasons.segment).toContain("参考");
    expect(reasons.enhance).toContain("增强模型");
    expect(reasons.depth).toContain("深度模型");

    const missingDuration = videoNode({ durationMs: undefined });
    expect(videoNodeToolReasons(missingDuration, config).enhance).toContain("时长");
    expect(videoNodeToolReasons(missingDuration, config).depth).toContain("时长");
    expect(videoNodeToolReasons({ ...videoNode(), type: CanvasNodeType.Image }, config).frames).toContain("仅视频");
});
