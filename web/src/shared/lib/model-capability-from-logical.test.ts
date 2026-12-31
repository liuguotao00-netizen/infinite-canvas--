import { describe, expect, test } from "vitest";

import type { PublicLogicalModel } from "@/shared/api/logical-models";
import { catalogVideoCapability, videoDurationOptions } from "@/shared/lib/catalog-capability";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { catalogImageProfile } from "@/shared/lib/model-image-capability";
import { modelCompatibilityError } from "@/shared/lib/model-selection";
import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import { catalogModelProtocol } from "@/shared/lib/model-config-pure";
import { getCustomExposedWorkflowFields } from "@/shared/lib/workflow-fields";
import { logicalModelToCatalogCost } from "./model-capability-from-logical";

function configWithLogicalModel(model: PublicLogicalModel): AiConfig {
    const cost = logicalModelToCatalogCost(model);
    return {
        ...defaultConfig,
        model: model.id,
        videoModel: model.capability === "video" ? model.id : defaultConfig.videoModel,
        imageModel: model.capability === "image" ? model.id : defaultConfig.imageModel,
        videoChannelId: "logical",
        imageChannelId: "logical",
        activeChannelId: "logical",
        publicChannels: [
            {
                id: "logical",
                name: "前台模型",
                enabled: true,
                models: [model.id],
                modelCosts: [cost],
            },
        ],
    };
}

describe("logicalModelToCatalogCost 完整投影能力规格", () => {
    test("完整投影视频逻辑模型的 2k/4k 分辨率、画幅、枚举时长、声音水印开关与音视频参考上限", () => {
        const logicalVideo: PublicLogicalModel = {
            id: "lm-video-omni-4k",
            code: "video-omni-4k",
            name: "全能视频 4K",
            capability: "video",
            available: true,
            capabilitySpec: {
                version: 1,
                capability: "video",
                operations: ["text_to_video", "image_to_video", "reference_to_video"],
                inputs: {
                    image: { min: 0, max: 6 },
                    video: { min: 0, max: 2 },
                    audio: { min: 0, max: 3 },
                },
                options: {
                    vquality: { values: ["480p", "720p", "1080p", "2k", "4k"] },
                    size: { values: ["16:9", "9:16", "21:9"] },
                    videoSeconds: { values: [5, 8, 10] },
                    videoGenerateAudio: { values: [false, true] },
                    videoWatermark: { values: [false, true] },
                },
            },
            defaultOptions: {
                vquality: "4K",
                size: "9:16",
                videoSeconds: 8,
                videoGenerateAudio: true,
                videoWatermark: true,
            },
            videoDraft: {
                resolution: "480p",
                finalResolutions: ["720p", "1080p", "4k"],
                referenceOnly: true,
            },
        };

        const config = configWithLogicalModel(logicalVideo);
        const video = catalogVideoCapability(config, logicalVideo.id, "logical");

        expect(video?.resolutions).toEqual(["480p", "720p", "1080p", "2k", "4k"]);
        expect(video?.defaultResolution).toBe("4k");
        expect(video?.ratios).toEqual(["16:9", "9:16", "21:9"]);
        expect(video?.defaultRatio).toBe("9:16");
        expect(video?.duration).toEqual({ selection: "enum", values: [5, 8, 10], default: 8 });
        expect(videoDurationOptions(video)).toEqual([5, 8, 10]);
        expect(video?.generateAudio).toEqual({ supported: true, default: true });
        expect(video?.watermark).toEqual({ supported: true, default: true });
        expect(video?.references?.maxImages).toBe(6);
        expect(video?.references?.maxVideos).toBe(2);
        expect(video?.references?.maxAudios).toBe(3);
        expect(video?.draft).toEqual({
            resolution: "480p",
            finalResolutions: ["720p", "1080p", "4k"],
            referenceOnly: true,
        });

        // 彻底根治逻辑视频模型携带参考视频/音频被默认 maxVideos=0/maxAudios=0 误拦截的 P0 缺陷
        const compatError = modelCompatibilityError(config, logicalVideo.id, {
            capability: "video",
            videoOperation: "reference_to_video",
            videoSeconds: "8",
            input: { textCount: 1, imageCount: 2, videoCount: 2, audioCount: 2, characterCount: 0 },
        });
        expect(compatError).toBe("");

        const overflowError = modelCompatibilityError(config, logicalVideo.id, {
            capability: "video",
            videoOperation: "reference_to_video",
            input: { textCount: 1, imageCount: 0, videoCount: 3, audioCount: 0, characterCount: 0 },
        });
        expect(overflowError).toBe("最多支持 2 个参考视频");
    });

    test("支持范围时长、声音关闭与视频处理（enhance/depth + fpsBand）投影", () => {
        const enhanceModel: PublicLogicalModel = {
            id: "lm-video-enhance",
            code: "video-enhance",
            name: "画质增强",
            capability: "video",
            available: true,
            capabilitySpec: {
                version: 1,
                capability: "video",
                operations: ["enhance"],
                inputs: { video: { min: 1, max: 1 } },
                options: {
                    vquality: { values: ["1080p", "2k", "4k"] },
                    videoSeconds: { min: 2, max: 12, step: 2 },
                    videoGenerateAudio: { values: [false] },
                    videoWatermark: { values: [false] },
                    fpsBand: { values: ["le30", "le60"] },
                },
            },
            defaultOptions: { videoSeconds: 6 },
        };

        const enhanceVideo = catalogVideoCapability(configWithLogicalModel(enhanceModel), enhanceModel.id, "logical");
        expect(enhanceVideo?.duration).toEqual({ selection: "range", min: 2, max: 12, step: 2, default: 6 });
        expect(enhanceVideo?.ratios).toEqual([]);
        expect(enhanceVideo?.defaultRatio).toBe("");
        expect(enhanceVideo?.generateAudio).toEqual({ supported: false, default: false });
        expect(enhanceVideo?.watermark).toEqual({ supported: false, default: false });
        expect(enhanceVideo?.references?.maxImages).toBe(0);
        expect(enhanceVideo?.references?.maxVideos).toBe(1);
        expect(enhanceVideo?.processing).toEqual({ fpsPolicy: "user_select", fpsOptions: [30, 60], maxSourceSeconds: 180 });

        const depthModel: PublicLogicalModel = {
            id: "lm-video-depth",
            code: "video-depth",
            name: "深度估计",
            capability: "video",
            available: true,
            capabilitySpec: {
                version: 1,
                capability: "video",
                operations: ["depth"],
                inputs: { video: { min: 1, max: 1 } },
                options: { fpsBand: { values: ["le30", "le60", "le120"] } },
            },
        };
        const depthVideo = catalogVideoCapability(configWithLogicalModel(depthModel), depthModel.id, "logical");
        expect(depthVideo?.resolutions).toEqual([]);
        expect(depthVideo?.ratios).toEqual([]);
        expect(depthVideo?.durationSupported).toBe(false);
        expect(depthVideo?.processing).toEqual({ fpsPolicy: "keep_source", maxSourceSeconds: 600 });
    });

    test("完整投影图片逻辑模型的尺寸预设、分辨率、质量、透明背景、输出数量与参数定义", () => {
        const logicalImage: PublicLogicalModel = {
            id: "lm-image-pro",
            code: "image-pro",
            name: "Pro 生图",
            capability: "image",
            available: true,
            capabilitySpec: {
                version: 1,
                capability: "image",
                inputs: { image: { min: 0, max: 4 }, mask: { min: 0, max: 1 } },
                imageSize: {
                    parameter: "aspect_ratio",
                    allowCustom: false,
                    defaultTier: "2k",
                    presets: [{ tier: "2k", ratio: "16:9", size: "2560x1440", width: 2560, height: 1440 }],
                },
                options: {
                    size: { values: ["1:1", "16:9"] },
                    imageResolution: { values: ["1k", "2k", "4k"] },
                    quality: { values: ["medium", "high"] },
                    transparentBackground: { values: [false, true] },
                    count: { min: 1, max: 8, step: 1 },
                },
            },
            defaultOptions: {
                size: "16:9",
                imageResolution: "4K",
                quality: "high",
                transparentBackground: true,
            },
        };

        const profile = catalogImageProfile(configWithLogicalModel(logicalImage), logicalImage.id, "logical");
        expect(profile?.references.maxImages).toBe(4);
        expect(profile?.references.maskSupported).toBe(true);
        expect(profile?.size.parameter).toBe("aspect_ratio");
        expect(profile?.size.values).toEqual(["1:1", "16:9"]);
        expect(profile?.size.default).toBe("16:9");
        expect(profile?.size.allowCustom).toBe(false);
        expect(profile?.size.presets).toEqual([{ tier: "2k", ratio: "16:9", size: "2560x1440", width: 2560, height: 1440 }]);
        expect(profile?.resolution).toEqual({ supported: true, values: ["1k", "2k", "4k"], default: "4k" });
        expect(profile?.quality).toEqual({ supported: true, values: ["medium", "high"], default: "high" });
        expect(profile?.transparentBackground).toEqual({ supported: true, default: true });
        expect(profile?.maxOutputs).toBe(8);
    });

    test("P1-22 完整投影逻辑模型视频 4 项扩展参数（promptExtend/cameraFixed/returnLastFrame/outputFormat）", () => {
        const logicalVideo: PublicLogicalModel = {
            id: "lm-video-wan",
            code: "video-wan",
            name: "万相视频逻辑模型",
            capability: "video",
            available: true,
            capabilitySpec: {
                version: 1,
                capability: "video",
                operations: ["text_to_video", "image_to_video"],
                inputs: { image: { min: 0, max: 2 } },
                options: {
                    size: { values: ["16:9", "9:16"] },
                    vquality: { values: ["720p", "1080p"] },
                    videoSeconds: { values: [5, 10] },
                    videoPromptExtend: { values: [false, true] },
                    videoCameraFixed: { values: [false, true] },
                    videoReturnLastFrame: { values: [false, true] },
                    videoOutputFormat: { values: ["mp4", "mov"] },
                },
            },
            defaultOptions: {
                size: "16:9",
                vquality: "1080p",
                videoSeconds: 5,
                videoPromptExtend: true,
                videoCameraFixed: false,
                videoReturnLastFrame: true,
                videoOutputFormat: "mov",
            },
        };

        const video = catalogVideoCapability(configWithLogicalModel(logicalVideo), logicalVideo.id, "logical");
        expect(video?.promptExtend).toEqual({ supported: true, default: true });
        expect(video?.cameraFixed).toEqual({ supported: true, default: false });
        expect(video?.returnLastFrame).toEqual({ supported: true, default: true });
        expect(video?.outputFormat).toEqual({ supported: true, values: ["mp4", "mov"], default: "mov" });
    });

    test("完整投影工作流逻辑模型的 protocol 与脱敏 workflow.fields 契约", () => {
        const logicalWorkflow: PublicLogicalModel = {
            id: "lm-comfy-portrait",
            code: "comfy-portrait",
            name: "人像精修工作流",
            capability: "image",
            available: true,
            protocol: "workflow",
            workflow: {
                kind: "workflow",
                fields: [
                    { nodeId: "6", fieldName: "text", source: "prompt", enabled: true },
                    { nodeId: "3", fieldName: "steps", fieldType: "INT", label: "采样步数", fieldValue: 20, min: 1, max: 50, step: 1, enabled: true },
                ],
            },
        };

        const cost = logicalModelToCatalogCost(logicalWorkflow);
        const config = configWithLogicalModel(logicalWorkflow);

        expect(cost.protocol).toBe("workflow");
        expect(isWorkflowProviderProtocol(catalogModelProtocol(config, logicalWorkflow.id, "logical"))).toBe(true);
        const customFields = getCustomExposedWorkflowFields(cost.capabilityConfig);
        expect(customFields).toHaveLength(1);
        expect(customFields[0]?.nodeId).toBe("3");
        expect(customFields[0]?.fieldName).toBe("steps");
    });
});
