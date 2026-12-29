import { describe, expect, test } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { logicalModelToCatalogCost } from "@/shared/lib/model-capability-from-logical";
import type { PublicLogicalModel } from "@/shared/api/logical-models";
import type { CatalogVideoCapability } from "@/shared/types/model-contracts";
import {
    catalogVideoCapability,
    formatVideoResolutionLabel,
    videoContractSupportsFrameReferences,
    videoDraftCapabilityFor,
    videoDraftFinalResolutions,
    videoDraftSupportsReferenceOnly,
    videoInputRoleDisplayLabel,
    videoOperationDisplayLabel,
    videoOperationInputSupport,
    videoSupportsDraftFinalize,
} from "./catalog-capability";

describe("catalog-capability video contract helpers", () => {
    test("优先按 modeLimits.inputRoles 判断首尾帧", () => {
        const video: CatalogVideoCapability = {
            operations: ["image_to_video"],
            modeLimits: { image_to_video: { maxImages: 2, inputRoles: ["first_frame", "last_frame"] } },
        };
        expect(videoContractSupportsFrameReferences(video)).toBe(true);
        expect(videoContractSupportsFrameReferences({ operations: ["text_to_video"], modeLimits: { text_to_video: { maxImages: 0, inputRoles: [] } } })).toBe(false);
    });

    test("没有 modeLimits 时按图生/全能参考操作推断首尾帧", () => {
        expect(videoContractSupportsFrameReferences({ operations: ["text_to_video", "image_to_video", "reference_to_video"] })).toBe(true);
        expect(videoContractSupportsFrameReferences({ operations: ["text_to_video"] })).toBe(false);
        expect(videoContractSupportsFrameReferences(null)).toBe(false);
    });

    test("模式与输入角色有中文合同展示名", () => {
        expect(videoOperationDisplayLabel("reference_to_video")).toBe("全能参考");
        expect(videoOperationDisplayLabel("image_to_video")).toBe("图生视频");
        expect(videoInputRoleDisplayLabel("first_frame")).toBe("首帧");
        expect(videoInputRoleDisplayLabel("last_frame")).toBe("尾帧");
        expect(videoInputRoleDisplayLabel("unknown_role")).toBe("unknown_role");
    });

    test("不同模式只开放对应输入", () => {
        const happywan: CatalogVideoCapability = { operations: ["text_to_video", "image_to_video", "reference_to_video"] };
        expect(videoOperationInputSupport(happywan, "text_to_video")).toEqual({ frames: false, images: false, videos: false, audios: false, roles: [] });
        expect(videoOperationInputSupport(happywan, "image_to_video")).toEqual({ frames: true, images: false, videos: false, audios: false, roles: [] });
        expect(videoOperationInputSupport(happywan, "reference_to_video")).toEqual({ frames: false, images: true, videos: true, audios: true, roles: [] });

        const kling: CatalogVideoCapability = {
            operations: ["reference_to_video"],
            modeLimits: { reference_to_video: { maxImages: 10, inputRoles: ["first_frame", "last_frame", "refer_image", "feature_video", "reference_audio"] } },
        };
        expect(videoOperationInputSupport(kling, "reference_to_video")).toEqual({ frames: true, images: true, videos: true, audios: true, roles: ["first_frame", "last_frame", "refer_image", "feature_video", "reference_audio"] });
    });

    test("Seedance 2.5（referenceOnly: true）正确识别样片与多分辨率升成片能力", () => {
        const seedance25: CatalogVideoCapability = {
            operations: ["text_to_video", "image_to_video", "reference_to_video"],
            draft: {
                resolution: "480p",
                finalResolutions: ["720p", "1080p", "720p", " "],
                referenceOnly: true,
            },
        };
        expect(videoSupportsDraftFinalize(seedance25)).toBe(true);
        expect(videoDraftFinalResolutions(seedance25)).toEqual(["720p", "1080p"]);
        expect(videoDraftSupportsReferenceOnly(seedance25)).toBe(true);

        const config: AiConfig = {
            ...defaultConfig,
            videoModel: "doubao-seedance-2-5-260628",
            videoChannelId: "ark-ch",
            activeChannelId: "ark-ch",
            videoModels: ["doubao-seedance-2-5-260628"],
            publicChannels: [
                {
                    id: "ark-ch",
                    name: "火山方舟",
                    enabled: true,
                    models: ["doubao-seedance-2-5-260628"],
                    modelCosts: [
                        {
                            model: "doubao-seedance-2-5-260628",
                            capability: "video",
                            protocol: "volcengine-ark-video",
                            capabilityConfig: { version: 1, video: seedance25 },
                        },
                    ],
                },
            ],
        };
        expect(videoDraftCapabilityFor(config, "doubao-seedance-2-5-260628", "ark-ch")).toEqual({
            supported: true,
            previewResolution: "480p",
            finalResolutions: ["720p", "1080p"],
            referenceOnly: true,
        });

        expect(videoSupportsDraftFinalize({ draft: null })).toBe(false);
        expect(videoSupportsDraftFinalize({ draft: { referenceOnly: true } })).toBe(false);
        expect(videoDraftSupportsReferenceOnly({ draft: { resolution: "480p", finalResolutions: ["720p"] } })).toBe(false);
        expect(videoDraftCapabilityFor(config, "other-model", "ark-ch")).toEqual({
            supported: false,
            previewResolution: "",
            finalResolutions: [],
            referenceOnly: false,
        });
    });

    test("formatVideoResolutionLabel 规范化分辨率展示标签", () => {
        expect(formatVideoResolutionLabel("480p")).toBe("480P");
        expect(formatVideoResolutionLabel("720p")).toBe("720P");
        expect(formatVideoResolutionLabel("1080p")).toBe("1080P");
        expect(formatVideoResolutionLabel("4k")).toBe("4K");
        expect(formatVideoResolutionLabel(" 2K ")).toBe("2K");
        expect(formatVideoResolutionLabel("")).toBe("");
    });

    test("logicalModelToCatalogCost 将 PublicLogicalModel.videoDraft 投影到 catalogVideoCapability", () => {
        const draftLogicalModel: PublicLogicalModel = {
            id: "lm-seedance-25",
            code: "seedance-2.5",
            name: "Seedance 2.5",
            capability: "video",
            available: true,
            capabilitySpec: {
                version: 1,
                capability: "video",
                operations: ["text_to_video", "image_to_video", "reference_to_video"],
            },
            videoDraft: {
                resolution: "480p",
                finalResolutions: ["720p", "1080p"],
                referenceOnly: true,
            },
        };
        const plainLogicalModel: PublicLogicalModel = {
            id: "lm-plain-video",
            code: "plain-video",
            name: "Plain Video",
            capability: "video",
            available: true,
            capabilitySpec: {
                version: 1,
                capability: "video",
                operations: ["text_to_video"],
            },
        };
        const config: AiConfig = {
            ...defaultConfig,
            model: "lm-seedance-25",
            videoModel: "lm-seedance-25",
            videoChannelId: "managed",
            activeChannelId: "managed",
            publicChannels: [
                {
                    id: "managed",
                    name: "前台模型",
                    enabled: true,
                    models: ["lm-seedance-25", "lm-plain-video"],
                    modelCosts: [logicalModelToCatalogCost(draftLogicalModel), logicalModelToCatalogCost(plainLogicalModel)],
                },
            ],
        };

        const videoCap = catalogVideoCapability(config, "lm-seedance-25", "managed");
        expect(videoCap?.draft).toEqual({
            resolution: "480p",
            finalResolutions: ["720p", "1080p"],
            referenceOnly: true,
        });
        expect(videoDraftCapabilityFor(config, "lm-seedance-25", "managed")).toEqual({
            supported: true,
            previewResolution: "480p",
            finalResolutions: ["720p", "1080p"],
            referenceOnly: true,
        });
        expect(videoSupportsDraftFinalize(catalogVideoCapability(config, "lm-plain-video", "managed"))).toBe(false);
    });
});
