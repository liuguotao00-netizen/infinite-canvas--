import { describe, expect, test } from "vitest";

import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasAgentRetryContext } from "@/shared/types/canvas";
import {
    buildCanvasAgentRunInputFromRetryContext,
    sanitizeCanvasAgentRetryContext,
    validateCanvasAgentRetryModels,
} from "./canvas-agent-run-request";

function retryContext(overrides: Partial<CanvasAgentRetryContext> = {}): CanvasAgentRetryContext {
    return {
        prompt: "生成海报",
        references: [{ id: "n1", type: "image", title: "主图", label: "主图" }],
        selectedNodeIds: ["n1"],
        skills: [{ id: "s1", source: "system", name: "海报" }],
        skillsSelected: true,
        textModel: "text-1",
        textChannelId: "ch-text",
        textThinkingLevel: "high",
        logicalModelId: "lm-text",
        media: { image: { modelKey: "image-1", channelId: "ch-media", size: "1024x1024" }, video: { logicalModelId: "lm-video", seconds: 5 }, audio: {} },
        maxCredits: 20,
        maxSteps: 10,
        maxGenerationTasks: 5,
        maxVideoSeconds: 30,
        enableVideoAnalysis: false,
        ...overrides,
    };
}

function config(overrides: Partial<AiConfig> = {}): AiConfig {
    return {
        model: "text-1", imageModel: "image-1", videoModel: "video-1", textModel: "text-1", audioModel: "audio-1",
        audioVoice: "", audioFormat: "", audioSpeed: "", audioInstructions: "",
        videoSeconds: "5", videoMode: "", videoNegativePrompt: "", videoMultiShot: "", videoShotType: "", videoMultiPrompt: [], videoElementList: [], vquality: "720p", videoGenerateAudio: "false", videoWatermark: "", videoCharacterOrientation: "",
        systemPrompt: "", models: [], imageModels: [], videoModels: [], textModels: [], audioModels: [], quality: "", imageParameters: {}, size: "", videoSize: "", count: "", canvasImageCount: "", systemPrompts: { image: "", video: "", text: "", workflow: "", workflowAgent: "" },
        publicChannels: [{
            id: "ch-text", models: ["text-1"], modelCosts: [{ model: "text-1", capability: "text", logicalModelId: "lm-text", capabilityConfig: { text: { thinking: { mode: "enabled", levels: ["off", "low", "medium", "high"], default: "medium" } } } }],
        }, {
            id: "ch-media", models: ["image-1"], modelCosts: [{ model: "image-1", capability: "image", logicalModelId: "lm-image" }],
        }, {
            id: "logical-only", models: [], modelCosts: [{ model: "video-1", capability: "video", logicalModelId: "lm-video" }],
        }],
        ...overrides,
    } as AiConfig;
}

describe("canvas-agent-run-request", () => {
    test("正常发送与重试共用请求构造，保留原模型/媒体/预算而只接受新的幂等键与画布版本", () => {
        const retry = retryContext();
        const input = buildCanvasAgentRunInputFromRetryContext({ conversationId: "c1", projectId: "p1", retry, expectedRevision: 7, idempotencyKey: "new-run-key" });
        expect(input).toMatchObject({
            conversationId: "c1", projectId: "p1", prompt: "生成海报",
            references: [{ id: "n1", type: "image", title: "主图", label: "主图" }],
            selectedNodeIds: ["n1"],
            selectedSkillIds: [{ id: "s1", name: "海报", source: "system" }],
            textModel: "text-1", textChannelId: "ch-text", textThinkingLevel: "high",
            maxCredits: 20, maxSteps: 10, maxGenerationTasks: 5, maxVideoSeconds: 30,
            expectedRevision: 7, idempotencyKey: "new-run-key", enableVideoAnalysis: false,
        });
        expect(input.modelSelection).toEqual({
            logicalModelId: "lm-text", textModel: "text-1", textChannelId: "ch-text",
            media: { image: { modelKey: "image-1", channelId: "ch-media", size: "1024x1024" }, video: { logicalModelId: "lm-video", seconds: 5 }, audio: {} },
        });
    });

    test("持久化快照只保留白名单字段，丢弃 Base64、凭据与未知字段", () => {
        const raw = { ...retryContext(), token: "secret", references: [{ id: "n1", type: "image", title: "主图", dataUrl: "data:image/png;base64,abc" }], media: { ...retryContext().media, image: { modelKey: "image-1", dataUrl: "secret", size: "1024x1024" } } };
        const sanitized = sanitizeCanvasAgentRetryContext(raw);
        expect(sanitized).toBeTruthy();
        expect(JSON.stringify(sanitized)).not.toContain("secret");
        expect(JSON.stringify(sanitized)).not.toContain("data:image");
        expect(sanitized?.references).toEqual([{ id: "n1", type: "image", title: "主图" }]);
        expect(sanitizeCanvasAgentRetryContext({ prompt: 1, textModel: "x", textChannelId: "y" })).toBeNull();
        expect(sanitizeCanvasAgentRetryContext("bad")).toBeNull();
    });

    test("模型、思考能力或媒体渠道失效时明确报错而不是回落到当前默认值", () => {
        expect(validateCanvasAgentRetryModels(retryContext(), config())).toBeNull();
        expect(validateCanvasAgentRetryModels(retryContext({ textModel: "removed", textChannelId: "" }), config())).toContain("已不可用");
        expect(validateCanvasAgentRetryModels(retryContext({ textThinkingLevel: "max" }), config())).toContain("思考档位");
        expect(validateCanvasAgentRetryModels(retryContext({ textThinkingLevel: "off" }), config())).toBeNull();
        expect(validateCanvasAgentRetryModels(retryContext({ media: { ...retryContext().media, image: { modelKey: "image-1", channelId: "missing-channel" } } }), config())).toContain("图片渠道");
        expect(validateCanvasAgentRetryModels(retryContext({ media: { ...retryContext().media, video: { logicalModelId: "lm-removed" } } }), config())).toContain("视频模型");
        expect(validateCanvasAgentRetryModels(retryContext({ textChannelId: "ch-media" }), config())).toContain("已不可用");
    });
});
