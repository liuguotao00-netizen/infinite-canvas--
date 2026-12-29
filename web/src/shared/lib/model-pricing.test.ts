import { describe, expect, test } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { modelQuoteRequest } from "./model-pricing";

function videoConfigWithDraft(overrides: Partial<AiConfig> = {}, logicalModelId?: string): AiConfig {
    return {
        ...defaultConfig,
        model: "seedance-2.5",
        videoModel: "seedance-2.5",
        videoChannelId: "ark-ch",
        activeChannelId: "ark-ch",
        size: "16:9",
        videoSize: "16:9",
        videoSeconds: "5",
        vquality: "1080p",
        videoGenerateAudio: "true",
        publicChannels: [
            {
                id: "ark-ch",
                name: "火山方舟",
                enabled: true,
                models: ["seedance-2.5"],
                modelCosts: [
                    {
                        model: "seedance-2.5",
                        capability: "video",
                        protocol: "volcengine-ark-video",
                        ...(logicalModelId ? { logicalModelId } : {}),
                        billingMode: "per_second",
                        capabilityConfig: {
                            version: 1,
                            video: {
                                operations: ["text_to_video", "image_to_video", "reference_to_video"],
                                defaultOperation: "text_to_video",
                                ratios: ["16:9", "9:16"],
                                defaultRatio: "16:9",
                                resolutions: ["480p", "720p", "1080p", "4k"],
                                defaultResolution: "720p",
                                duration: { selection: "enum", values: [5, 10], default: 5 },
                                generateAudio: { supported: true, default: true },
                                watermark: { supported: false, default: false },
                                references: { maxImages: 4, maxVideos: 2, maxAudios: 1 },
                                draft: {
                                    resolution: "480p",
                                    finalResolutions: ["720p", "1080p", "4k"],
                                    referenceOnly: true,
                                },
                            },
                        },
                    },
                ],
            },
        ],
        ...overrides,
    };
}

describe("modelQuoteRequest 视频样片报价与帧率/操作契约", () => {
    test("videoMode === draft 时自动附带 videoDraft: { create: true } 并将 vquality 对齐到样片分辨率 480p", () => {
        const config = videoConfigWithDraft({ videoMode: "draft", vquality: "4k" });
        const req = modelQuoteRequest(config, "seedance-2.5", "video", {
            capability: "video",
            input: { textCount: 1, imageCount: 0, videoCount: 0, audioCount: 0, characterCount: 0 },
        });

        expect(req?.channelId).toBe("ark-ch");
        expect(req?.intent.videoDraft).toEqual({ create: true });
        expect(req?.intent.options?.vquality).toBe("480p");
        expect(req?.intent.operation).toBe("text_to_video");
    });

    test("逻辑模型样片报价与升成片报价均精准透传 videoDraft 与目标分辨率", () => {
        const draftConfig = videoConfigWithDraft({ videoMode: "draft", vquality: "1080p" }, "lm-seedance-25");
        const draftReq = modelQuoteRequest(draftConfig, "seedance-2.5", "video");
        expect(draftReq?.logicalModelId).toBe("lm-seedance-25");
        expect(draftReq?.intent.videoDraft).toEqual({ create: true });
        expect(draftReq?.intent.options?.vquality).toBe("480p");

        const finalizeReq = modelQuoteRequest(
            videoConfigWithDraft({ videoMode: "", vquality: "4k" }, "lm-seedance-25"),
            "seedance-2.5",
            "video",
            undefined,
            { taskId: "task-draft-99" },
        );
        expect(finalizeReq?.intent.videoDraft).toEqual({ taskId: "task-draft-99" });
        expect(finalizeReq?.intent.options?.vquality).toBe("4k");
    });

    test("精确整数 fps 在报价请求中保留 fps 并派生 fpsBand，参考视频输入采用规范 reference_to_video", () => {
        const enhanceConfig: AiConfig = {
            ...defaultConfig,
            model: "enhance-v1",
            videoModel: "enhance-v1",
            videoChannelId: "ch-1",
            activeChannelId: "ch-1",
            vquality: "4k",
            videoSeconds: "8",
            fpsBand: "24",
            publicChannels: [
                {
                    id: "ch-1",
                    name: "增强渠道",
                    enabled: true,
                    models: ["enhance-v1"],
                    modelCosts: [
                        {
                            model: "enhance-v1",
                            capability: "video",
                            billingMode: "per_second",
                            capabilityConfig: {
                                version: 1,
                                video: {
                                    operations: ["enhance"],
                                    defaultOperation: "enhance",
                                    resolutions: ["1080p", "4k"],
                                    defaultResolution: "1080p",
                                    processing: { fpsPolicy: "user_select", fpsOptions: [24, 30, 60], maxSourceSeconds: 180 },
                                },
                            },
                        },
                    ],
                },
            ],
        };

        const enhanceReq = modelQuoteRequest(enhanceConfig, "enhance-v1", "video", {
            capability: "video",
            videoOperation: "enhance",
            input: { textCount: 0, imageCount: 0, videoCount: 1, audioCount: 0, characterCount: 0, videoDurationsMs: [8000] },
        });
        expect(enhanceReq?.intent.options?.fps).toBe(24);
        expect(enhanceReq?.intent.options?.fpsBand).toBe("le30");

        const refReq = modelQuoteRequest(videoConfigWithDraft({ videoMode: "" }), "seedance-2.5", "video", {
            capability: "video",
            input: { textCount: 1, imageCount: 0, videoCount: 1, audioCount: 0, characterCount: 0, videoDurationsMs: [5000] },
        });
        expect(refReq?.intent.operation).toBe("reference_to_video");
    });

    test("不支持样片的视频模型即使残留 videoMode === draft 也不推导 videoDraft: { create: true } 且保留原清晰度", () => {
        const plainConfig: AiConfig = {
            ...defaultConfig,
            model: "veo-plain",
            videoModel: "veo-plain",
            videoChannelId: "ch-veo",
            activeChannelId: "ch-veo",
            size: "16:9",
            videoSize: "16:9",
            videoSeconds: "5",
            vquality: "1080p",
            videoMode: "draft",
            publicChannels: [
                {
                    id: "ch-veo",
                    name: "Veo",
                    enabled: true,
                    models: ["veo-plain"],
                    modelCosts: [
                        {
                            model: "veo-plain",
                            capability: "video",
                            billingMode: "per_second",
                            capabilityConfig: {
                                version: 1,
                                video: {
                                    operations: ["text_to_video"],
                                    defaultOperation: "text_to_video",
                                    ratios: ["16:9"],
                                    defaultRatio: "16:9",
                                    resolutions: ["720p", "1080p"],
                                    defaultResolution: "720p",
                                    duration: { selection: "enum", values: [5], default: 5 },
                                },
                            },
                        },
                    ],
                },
            ],
        };

        const req = modelQuoteRequest(plainConfig, "veo-plain", "video", {
            capability: "video",
            input: { textCount: 1, imageCount: 0, videoCount: 0, audioCount: 0, characterCount: 0 },
        });
        expect(req?.intent.videoDraft).toBeUndefined();
        expect(req?.intent.options?.vquality).toBe("1080p");
    });
});
