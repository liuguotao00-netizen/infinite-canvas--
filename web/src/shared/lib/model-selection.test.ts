import { describe, expect, test } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { applyModelSelection, canvasModelSelectionPatch } from "./model-selection";

function buildConfig(): AiConfig {
    return {
        ...defaultConfig,
        model: "seedance-2.5",
        videoModel: "seedance-2.5",
        videoChannelId: "ch-1",
        activeChannelId: "ch-1",
        videoMode: "draft",
        publicChannels: [
            {
                id: "ch-1",
                name: "视频渠道",
                models: ["seedance-2.5", "seedance-1.5", "kling-plain"],
                modelCosts: [
                    {
                        model: "seedance-2.5",
                        capability: "video",
                        capabilityConfig: {
                            video: {
                                operations: ["text_to_video", "image_to_video"],
                                resolutions: ["480p", "720p", "1080p"],
                                ratios: ["16:9"],
                                duration: { values: [5] },
                                draft: { resolution: "480p", finalResolutions: ["720p", "1080p"], referenceOnly: true },
                            },
                        },
                    },
                    {
                        model: "seedance-1.5",
                        capability: "video",
                        capabilityConfig: {
                            video: {
                                operations: ["text_to_video", "image_to_video"],
                                resolutions: ["480p", "720p"],
                                ratios: ["16:9"],
                                duration: { values: [5] },
                                draft: { resolution: "480p", finalResolutions: ["720p"], referenceOnly: false },
                            },
                        },
                    },
                    {
                        model: "kling-plain",
                        capability: "video",
                        capabilityConfig: {
                            video: {
                                operations: ["text_to_video", "image_to_video"],
                                resolutions: ["720p", "1080p"],
                                ratios: ["16:9"],
                                duration: { values: [5] },
                            },
                        },
                    },
                ],
            },
        ],
    };
}

describe("model-selection 切换视频模型时样片状态清理", () => {
    test("切换到不支持样片的模型时清除 videoMode: draft 及画布 videoDraft / videoDraftReferenceOnly", () => {
        const config = buildConfig();
        const applied = applyModelSelection(config, "kling-plain", "ch-1", "video");
        expect(applied.videoMode).toBe("");

        const canvasPatch = canvasModelSelectionPatch(config, "kling-plain", "ch-1", "video");
        expect(canvasPatch.mode).toBe("");
        expect(canvasPatch.videoDraft).toBe(false);
        expect(Object.prototype.hasOwnProperty.call(canvasPatch, "videoDraftReferenceOnly")).toBe(true);
        expect(canvasPatch.videoDraftReferenceOnly).toBeUndefined();
    });

    test("切换到支持样片但不支持 referenceOnly 的模型时保留 draft 模式与 mode 且不擦除，仅清理 videoDraftReferenceOnly", () => {
        const config = buildConfig();
        const applied = applyModelSelection(config, "seedance-1.5", "ch-1", "video");
        expect(applied.videoMode).toBeUndefined();
        expect(Object.prototype.hasOwnProperty.call(applied, "videoMode")).toBe(false);

        const canvasPatch = canvasModelSelectionPatch(config, "seedance-1.5", "ch-1", "video");
        expect(Object.prototype.hasOwnProperty.call(canvasPatch, "mode")).toBe(false);
        expect(canvasPatch.videoDraft).toBeUndefined();
        expect(Object.prototype.hasOwnProperty.call(canvasPatch, "videoDraftReferenceOnly")).toBe(true);
        expect(canvasPatch.videoDraftReferenceOnly).toBeUndefined();

        const mergedMetadata = {
            videoDraft: true,
            mode: "draft",
            videoDraftReferenceOnly: true,
            ...canvasPatch,
        };
        expect(mergedMetadata.videoDraft).toBe(true);
        expect(mergedMetadata.mode).toBe("draft");
        expect(mergedMetadata.videoDraftReferenceOnly).toBeUndefined();
    });

    test("切换到支持 referenceOnly 样片的模型时不输出 mode 键且保留原样片模式", () => {
        const config = buildConfig();
        const applied = applyModelSelection(config, "seedance-2.5", "ch-1", "video");
        expect(applied.videoMode).toBeUndefined();

        const canvasPatch = canvasModelSelectionPatch(config, "seedance-2.5", "ch-1", "video");
        expect(Object.prototype.hasOwnProperty.call(canvasPatch, "mode")).toBe(false);
        expect(canvasPatch.videoDraft).toBeUndefined();
        expect(Object.prototype.hasOwnProperty.call(canvasPatch, "videoDraftReferenceOnly")).toBe(false);

        const mergedMetadata = {
            videoDraft: true,
            mode: "draft",
            videoDraftReferenceOnly: true,
            ...canvasPatch,
        };
        expect(mergedMetadata.videoDraft).toBe(true);
        expect(mergedMetadata.mode).toBe("draft");
        expect(mergedMetadata.videoDraftReferenceOnly).toBe(true);
    });
});
