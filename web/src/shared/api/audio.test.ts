import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    createGenerationTask: vi.fn(),
    usesAccountProxy: vi.fn(() => true),
}));

vi.mock("@/shared/auth/auth-gate", () => ({
    LOGIN_REQUIRED_MESSAGE: "请先登录",
    requireGenerationAuth: vi.fn(),
    usesAccountProxy: () => mocks.usesAccountProxy(),
}));

vi.mock("@/shared/api/generation-task/generation-task", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/generation-task/generation-task")>(
        "@/shared/api/generation-task/generation-task",
    );
    return {
        ...actual,
        createGenerationTask: (...args: unknown[]) => mocks.createGenerationTask(...args),
    };
});

import { createCanvasAudioTask } from "./audio";
import { defaultConfig, PUBLIC_LOGICAL_CHANNEL_ID, type AiConfig } from "@/shared/lib/model-config-pure";

function makeLogicalAudioConfig(): AiConfig {
    return {
        ...defaultConfig,
        model: "tts-logical-v1",
        audioModel: "tts-logical-v1",
        audioChannelId: PUBLIC_LOGICAL_CHANNEL_ID,
        activeChannelId: PUBLIC_LOGICAL_CHANNEL_ID,
        audioVoice: "nova",
        audioFormat: "mp3",
        audioSpeed: "1.2",
        audioLanguage: "zh",
        publicChannels: [
            {
                id: PUBLIC_LOGICAL_CHANNEL_ID,
                name: "前台模型",
                models: ["tts-logical-v1"],
                modelCosts: [
                    {
                        model: "tts-logical-v1",
                        capability: "audio",
                        logicalModelId: "lm-audio-001",
                        logicalCapabilitySpec: {
                            options: {
                                audioVoice: true,
                                audioFormat: true,
                                audioSpeed: true,
                            },
                        },
                    },
                ],
                enabled: true,
            },
        ],
    };
}

describe("createCanvasAudioTask 前台逻辑模型入参", () => {
    beforeEach(() => {
        mocks.createGenerationTask.mockReset();
        mocks.usesAccountProxy.mockReturnValue(true);
        mocks.createGenerationTask.mockResolvedValue({
            type: "canvas_audio",
            task: { id: "task-audio-1", status: "queued" },
        });
    });

    test("前台模型模式下传递顶层 logicalModelId 与 input.capabilityOptions，且 config 不夹带渠道 ID", async () => {
        const config = makeLogicalAudioConfig();
        await createCanvasAudioTask(config, "你好世界", {
            sourceId: "proj-1",
            nodeId: "node-1",
            clientTaskId: "client-audio-1",
        });

        expect(mocks.createGenerationTask).toHaveBeenCalledTimes(1);
        const body = mocks.createGenerationTask.mock.calls[0]?.[0] as Record<string, unknown>;
        expect(body.type).toBe("canvas_audio");
        expect(body.operation).toBe("audio");
        expect(body.logicalModelId).toBe("lm-audio-001");
        const input = body.input as Record<string, unknown>;
        expect(input.capabilityOptions).toEqual({
            audioVoice: "nova",
            audioFormat: "mp3",
            audioSpeed: 1.2,
        });
        expect((input.config as Record<string, unknown>).channelId).toBeUndefined();
    });

    test("普通系统渠道模式下不传 logicalModelId，在 input.config 中保留 channelId 与 model", async () => {
        const config: AiConfig = {
            ...defaultConfig,
            model: "gpt-4o-mini-tts",
            audioModel: "gpt-4o-mini-tts",
            audioChannelId: "ch-audio-1",
            activeChannelId: "ch-audio-1",
            publicChannels: [
                {
                    id: "ch-audio-1",
                    name: "系统音频渠道",
                    models: ["gpt-4o-mini-tts"],
                    modelCosts: [{ model: "gpt-4o-mini-tts", capability: "audio" }],
                    enabled: true,
                },
            ],
        };

        await createCanvasAudioTask(config, "普通合成");

        expect(mocks.createGenerationTask).toHaveBeenCalledTimes(1);
        const body = mocks.createGenerationTask.mock.calls[0]?.[0] as Record<string, unknown>;
        expect(body.logicalModelId).toBeUndefined();
        const input = body.input as Record<string, unknown>;
        expect(input.capabilityOptions).toBeUndefined();
        expect(input.config).toMatchObject({
            channelId: "ch-audio-1",
            model: "gpt-4o-mini-tts",
        });
    });
});
