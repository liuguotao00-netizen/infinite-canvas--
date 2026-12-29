import { describe, expect, it } from "vitest";

import { defaultConfig, PUBLIC_LOGICAL_CHANNEL_ID, type AiConfig } from "@/shared/lib/model-config-pure";
import {
    buildApprovalRequotePayload,
    deriveApprovalVideoOperation,
    normalizeImageApprovalForModel,
    normalizeVideoApprovalForModel,
    resolveApprovalModelIdentity,
    toApprovalModelSelection,
    type ApprovalDraftSettings,
} from "./canvas-approval-capability";

function baseDraft(overrides: Partial<ApprovalDraftSettings> = {}): ApprovalDraftSettings {
    return {
        size: "16:9",
        imageResolution: "4K",
        quality: "high",
        count: "1",
        imageParameters: {},
        imageOutputFormat: "",
        vquality: "1080p",
        seconds: "10",
        generateAudio: true,
        watermark: false,
        fpsBand: "",
        voice: "alloy",
        audioFormat: "mp3",
        audioSpeed: "1",
        instructions: "",
        audioMode: "tts",
        ...overrides,
    };
}

function makeCatalogConfig(): AiConfig {
    return {
        ...defaultConfig,
        publicChannels: [
            {
                id: PUBLIC_LOGICAL_CHANNEL_ID,
                name: "逻辑模型",
                enabled: true,
                models: ["img-fast", "vid-short"],
                modelCosts: [
                    {
                        model: "img-fast",
                        capability: "image",
                        capabilityConfig: {
                            version: 1,
                            image: {
                                size: { parameter: "aspectRatio", values: ["1:1", "3:4"], default: "1:1", allowCustom: false },
                                resolution: { supported: true, values: ["1K", "2K"], default: "1K" },
                                quality: { supported: true, values: ["standard"], default: "standard" },
                                transparentBackground: { supported: false, default: false },
                                maxOutputs: 4,
                            },
                        },
                    },
                    {
                        model: "vid-short",
                        capability: "video",
                        capabilityConfig: {
                            version: 1,
                            video: {
                                operations: ["text_to_video", "image_to_video"],
                                defaultOperation: "text_to_video",
                                ratios: ["9:16", "1:1"],
                                defaultRatio: "9:16",
                                resolutions: ["720p"],
                                defaultResolution: "720p",
                                duration: { selection: "enum", values: [5], default: 5 },
                                generateAudio: { supported: false, default: false },
                            },
                        },
                    },
                ],
            },
        ],
    };
}

describe("canvas-approval-capability (L2 纯能力桥接)", () => {
    it("逻辑模型与渠道模型身份双向转换严禁掺入脏 modelKey", () => {
        expect(resolveApprovalModelIdentity({ logicalModelId: "logical-1" }, "ignored", true)).toEqual({
            model: "logical-1",
            channelId: PUBLIC_LOGICAL_CHANNEL_ID,
        });
        expect(toApprovalModelSelection("logical-1", PUBLIC_LOGICAL_CHANNEL_ID, true)).toEqual({
            logicalModelId: "logical-1",
        });
        expect(toApprovalModelSelection("seedance", "ch-1", false)).toEqual({
            channelId: "ch-1",
            modelKey: "seedance",
        });
    });

    it("切图片模型自动裁剪不支持的画幅/分辨率/质量", () => {
        const config = makeCatalogConfig();
        const normalized = normalizeImageApprovalForModel(
            config,
            "img-fast",
            PUBLIC_LOGICAL_CHANNEL_ID,
            baseDraft({ size: "16:9", imageResolution: "4K", quality: "high" }),
        );
        expect(normalized.size).toBe("1:1");
        expect(normalized.imageResolution).toBe("1K");
        expect(normalized.quality).toBe("standard");
    });

    it("切视频模型自动裁剪不支持的画幅/清晰度/时长并关闭不支持的同步音频", () => {
        const config = makeCatalogConfig();
        const op = deriveApprovalVideoOperation({ imageCount: 1, videoCount: 0, audioCount: 0 }, {});
        expect(op).toBe("image_to_video");
        const normalized = normalizeVideoApprovalForModel(
            config,
            "vid-short",
            PUBLIC_LOGICAL_CHANNEL_ID,
            op,
            baseDraft({ size: "16:9", vquality: "1080p", seconds: "10", generateAudio: true }),
        );
        expect(normalized.size).toBe("9:16");
        expect(normalized.vquality).toBe("720p");
        expect(normalized.seconds).toBe("5");
        expect(normalized.generateAudio).toBe(false);
    });

    it("批量审批 buildApprovalRequotePayload 规范输出 clearKeys 并校验 audioSpeed", () => {
        const videoPayload = buildApprovalRequotePayload({
            approvalId: "ap-1",
            version: 1,
            digest: "d1",
            capability: "video",
            isBatch: true,
            proposalArgs: { size: "16:9", vquality: "1080p", seconds: 5 },
            prompt: "",
            sources: [],
            selection: { logicalModelId: "vid-short" },
            draft: baseDraft({ size: "", vquality: "720p", seconds: "5" }),
            clearedBatchKeys: new Set(["size"]),
        });
        expect(videoPayload.args.size).toBeUndefined();
        expect(videoPayload.args.clearKeys).toContain("size");
        expect(videoPayload.selection).toEqual({ logicalModelId: "vid-short" });

        expect(() =>
            buildApprovalRequotePayload({
                approvalId: "ap-2",
                version: 1,
                digest: "d2",
                capability: "audio",
                isBatch: true,
                proposalArgs: {},
                prompt: "",
                sources: [],
                selection: { channelId: "ch-1", modelKey: "aud-1" },
                draft: baseDraft({ audioSpeed: "9.5" }),
                clearedBatchKeys: new Set(),
            }),
        ).toThrow(/0\.25.*4/);
    });
});
