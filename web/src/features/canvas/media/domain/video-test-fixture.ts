import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";

const videoBase = {
    ratios: ["16:9", "9:16"],
    defaultRatio: "16:9",
    resolutions: ["720p", "1080p"],
    defaultResolution: "720p",
    durationSupported: true,
    duration: { selection: "enum", values: [4, 5, 8, 10], default: 5 },
    generateAudio: { supported: true, default: false },
    watermark: { supported: true, default: false },
    references: { maxImages: 0, maxVideos: 1, maxAudios: 0, minImages: 0 },
};

/** 测试用视频目录：普通生成、画质增强与相对深度三种模型能力。 */
export function buildContainer(): AiConfig {
    return {
        ...defaultConfig,
        model: "gen",
        videoModel: "gen",
        models: ["gen", "enhance-1", "depth-1"],
        videoModels: ["gen", "enhance-1", "depth-1"],
        activeChannelId: "ch",
        videoChannelId: "ch",
        publicChannels: [{
            id: "ch",
            name: "测试渠道",
            enabled: true,
            models: ["gen", "enhance-1", "depth-1"],
            modelCosts: [
                {
                    model: "gen",
                    capability: "video",
                    protocol: "openai-video",
                    capabilityConfig: { version: 1, video: { ...videoBase, operations: ["text_to_video", "reference_to_video"], defaultOperation: "text_to_video" } },
                },
                {
                    model: "enhance-1",
                    capability: "video",
                    protocol: "volcengine-mediakit-enhance-video",
                    capabilityConfig: {
                        version: 1,
                        video: {
                            ...videoBase,
                            operations: ["enhance"],
                            defaultOperation: "enhance",
                            resolutions: ["720p", "1080p", "2k"],
                            defaultResolution: "1080p",
                            durationSupported: false,
                            processing: { fpsPolicy: "user_select", fpsOptions: [30, 60], maxSourceSeconds: 180 },
                        },
                    },
                },
                {
                    model: "depth-1",
                    capability: "video",
                    protocol: "volcengine-mediakit-video-depth",
                    capabilityConfig: {
                        version: 1,
                        video: {
                            ...videoBase,
                            operations: ["depth"],
                            defaultOperation: "depth",
                            resolutions: [],
                            durationSupported: false,
                            processing: { fpsPolicy: "keep_source", maxSourceSeconds: 600 },
                        },
                    },
                },
            ],
        }],
    } as AiConfig;
}
