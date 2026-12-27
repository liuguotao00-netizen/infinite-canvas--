import { expect, test } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { buildContainer } from "./video-test-fixture";
import {
    planVideoProcessingRequest,
    videoDepthMaxSourceSeconds,
    videoDepthSourceError,
    videoEnhanceFpsBand,
    videoEnhanceProfile,
    videoEnhanceResolutionShortEdge,
    videoEnhanceSourceError,
    videoProcessingModels,
    videoProcessingRetryMetadata,
    videoProcessingSourceReference,
} from "./video-processing";

function videoNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "v1",
        type: CanvasNodeType.Video,
        title: "源视频",
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata: { storageKey: "resource:v1", content: "https://cdn.example/v.mp4", durationMs: 10_000, naturalWidth: 1280, naturalHeight: 720, bytes: 2048, ...metadata },
    };
}

test("增强/深度模型只按默认处理模式筛选；源规格校验给明确原因", () => {
    const config = buildContainer();
    expect(videoProcessingModels(config, "enhance")).toEqual(["enhance-1"]);
    expect(videoProcessingModels(config, "depth")).toEqual(["depth-1"]);
    expect(videoEnhanceProfile(config, "enhance-1")).toMatchObject({ defaultResolution: "1080p", maxSourceSeconds: 180, processing: { fpsPolicy: "user_select", fpsOptions: [30, 60] } });
    expect(videoDepthMaxSourceSeconds(config, "depth-1")).toBe(600);
    expect(videoEnhanceResolutionShortEdge("1080P")).toBe(1080);
    expect(videoEnhanceResolutionShortEdge("2k")).toBe(1440);
    expect(videoEnhanceResolutionShortEdge("4k")).toBe(2160);
    expect(videoEnhanceFpsBand(undefined)).toBe("le30");
    expect(videoEnhanceFpsBand(60)).toBe("le60");

    expect(videoEnhanceSourceError(videoNode(), 180)).toBe("");
    expect(videoEnhanceSourceError(videoNode({ storageKey: "", content: "" }), 180)).toContain("为空");
    expect(videoEnhanceSourceError(videoNode({ durationMs: undefined }), 180)).toContain("时长");
    expect(videoEnhanceSourceError(videoNode({ durationMs: 181_000 }), 180)).toContain("180 秒");
    expect(videoEnhanceSourceError(videoNode({ naturalWidth: 640, naturalHeight: 320 }), 180)).toContain("不受支持");
    expect(videoDepthSourceError(videoNode({ durationMs: 601_000 }), 600)).toContain("600 秒");
});

test("画质增强规划校验参数并生成命名空间 providerOptions 与处理元数据", () => {
    const config = buildContainer();
    const node = videoNode();
    const plan = planVideoProcessingRequest(config, node, { operation: "enhance", params: { model: "enhance-1", resolution: "1080p", fps: 60, bitrateLevel: "high" } });
    expect(plan).toMatchObject({
        operation: "enhance",
        model: "enhance-1",
        prompt: "画质增强（1080p）",
        seconds: 10,
        sourceNodeId: "v1",
        providerOptions: { "volcengine-mediakit-enhance-video": { fps: 60, bitrate_level: "high" } },
        metadata: { sourceNodeId: "v1", model: "enhance-1", resolution: "1080p", fps: 60, bitrateLevel: "high" },
    });
    expect(plan.config).toMatchObject({ model: "enhance-1", videoModel: "enhance-1", videoMode: "enhance", vquality: "1080p", videoSeconds: "10", videoChannelId: "ch" });
    expect(plan.source).toMatchObject({ id: "v1", durationMs: 10_000, width: 1280, height: 720, bytes: 2048, name: "源视频.mp4" });

    const exact = planVideoProcessingRequest(config, node, { operation: "enhance", params: { model: "enhance-1", resolution: "720p", fps: 30, bitrate: 8000 } });
    expect(exact.providerOptions).toEqual({ "volcengine-mediakit-enhance-video": { fps: 30, bitrate: 8000 } });
    expect(() => planVideoProcessingRequest(config, node, { operation: "enhance", params: { model: "gen", resolution: "1080p", fps: 60 } })).toThrow("不支持画质增强");
    expect(() => planVideoProcessingRequest(config, node, { operation: "enhance", params: { model: "enhance-1", resolution: "4k", fps: 60 } })).toThrow("分辨率");
    expect(() => planVideoProcessingRequest(config, node, { operation: "enhance", params: { model: "enhance-1", resolution: "1080p", fps: 45 } })).toThrow("帧率");
    expect(() => planVideoProcessingRequest(config, node, { operation: "enhance", params: { model: "enhance-1", resolution: "1080p", fps: 60, bitrate: 5 } })).toThrow("10-150000");
});

test("相对深度规划清空分辨率与尺寸并使用深度模型", () => {
    const config = buildContainer();
    const plan = planVideoProcessingRequest(config, videoNode(), { operation: "depth", params: { model: "depth-1" } });
    expect(plan).toMatchObject({ operation: "depth", model: "depth-1", prompt: "相对深度视频", seconds: 10, providerOptions: {}, metadata: { sourceNodeId: "v1", model: "depth-1" } });
    expect(plan.config).toMatchObject({ model: "depth-1", videoMode: "depth", vquality: "", size: "", videoSeconds: "10" });
    expect(() => planVideoProcessingRequest(config, videoNode({ durationMs: 601_000 }), { operation: "depth", params: { model: "depth-1" } })).toThrow("600 秒");
});

test("处理结果节点重试恢复操作类型与 providerOptions", () => {
    const config = buildContainer();
    expect(videoProcessingRetryMetadata(config, videoNode({ videoEnhance: { sourceNodeId: "v0", model: "enhance-1", resolution: "1080p", fps: 60, bitrateLevel: "low" } }))).toEqual({
        videoEditOperation: "enhance",
        providerOptions: { "volcengine-mediakit-enhance-video": { fps: 60, bitrate_level: "low" } },
    });
    expect(videoProcessingRetryMetadata(config, videoNode({ videoDepth: { sourceNodeId: "v0", model: "depth-1" } }))).toEqual({ videoEditOperation: "depth" });
    expect(videoProcessingRetryMetadata(config, videoNode())).toEqual({});
    expect(videoProcessingSourceReference(videoNode())).toMatchObject({ type: "video/mp4", url: "https://cdn.example/v.mp4" });
});
