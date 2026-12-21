import assert from "node:assert/strict";
import { test } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { buildNodeConfig } from "./components/canvas-node-prompt-config";
import { buildGenerationConfig } from "./canvas-generation-task-types";

const happywanCapability = {
    version: 1,
    video: {
        ratios: ["adaptive", "16:9", "1:1"],
        defaultRatio: "adaptive",
        resolutions: ["720p", "1080p"],
        defaultResolution: "1080p",
        duration: { selection: "range", min: 1, max: 45, step: 1, default: 6 },
        generateAudio: { supported: true, default: true },
    },
};

function videoConfig(): AiConfig {
    return {
        ...defaultConfig,
        model: "deepseek",
        textModel: "deepseek",
        imageModel: "qwen-image",
        videoModel: "happywan",
        size: "1:1",
        videoSize: "16:9",
        vquality: "720p",
        videoSeconds: "6",
        videoChannelId: "ch",
        publicChannels: [
            {
                id: "ch",
                models: ["deepseek", "qwen-image", "happywan"],
                modelCosts: [{ model: "happywan", capability: "video", protocol: "dashscope-happywan-video", capabilityConfig: happywanCapability }],
            },
        ],
    };
}

test("视频生成默认画幅从 videoSize 读取，不误用图片 size", () => {
    const config = buildGenerationConfig(videoConfig(), undefined, "video");
    assert.equal(config.size, "16:9");
    assert.equal(config.videoSize, "16:9");
    assert.equal(config.vquality, "720p");
});

test("视频节点默认使用全局视频画幅、分辨率与时长", () => {
    const node = { id: "video-1", type: CanvasNodeType.Video, title: "视频", position: { x: 0, y: 0 }, width: 320, height: 320, metadata: { status: "idle" } } as CanvasNodeData;
    const config = buildNodeConfig(videoConfig(), node, "video");
    assert.equal(config.size, "16:9");
    assert.equal(config.videoSize, "16:9");
    assert.equal(config.vquality, "720p");
    assert.equal(config.videoSeconds, "6");
});
