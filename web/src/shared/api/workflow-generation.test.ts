import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    createGenerationTask: vi.fn(),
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

import { submitWorkflowTask } from "./workflow-generation";
import { defaultConfig, PUBLIC_LOGICAL_CHANNEL_ID, type AiConfig } from "@/shared/lib/model-config-pure";

function makeLogicalWorkflowConfig(): AiConfig {
    return {
        ...defaultConfig,
        model: "rh-flux-pro",
        imageModel: "rh-flux-pro",
        imageChannelId: PUBLIC_LOGICAL_CHANNEL_ID,
        activeChannelId: PUBLIC_LOGICAL_CHANNEL_ID,
        publicChannels: [
            {
                id: PUBLIC_LOGICAL_CHANNEL_ID,
                name: "前台模型",
                models: ["rh-flux-pro"],
                modelCosts: [
                    {
                        model: "rh-flux-pro",
                        capability: "image",
                        protocol: "runninghub",
                        logicalModelId: "lm-wf-img-01",
                    },
                ],
                enabled: true,
            },
        ],
    };
}

describe("submitWorkflowTask 前台逻辑模型入参", () => {
    beforeEach(() => {
        mocks.createGenerationTask.mockReset();
        mocks.createGenerationTask.mockResolvedValue({
            type: "canvas_image",
            task: { id: "wf-image-1", status: "queued", progress: 0 },
        });
    });

    test("前台模型模式下提取并透传顶层 logicalModelId", async () => {
        const result = await submitWorkflowTask({
            channelId: PUBLIC_LOGICAL_CHANNEL_ID,
            modelKey: "rh-flux-pro",
            config: makeLogicalWorkflowConfig(),
            expectedCapability: "image",
            prompt: "赛博霓虹街道",
            size: "16:9",
            source: "canvas",
            sourceId: "proj-1",
            nodeId: "node-1",
        });

        expect(result.id).toBe("wf-image-1");
        expect(mocks.createGenerationTask).toHaveBeenCalledTimes(1);
        const body = mocks.createGenerationTask.mock.calls[0]?.[0] as Record<string, unknown>;
        expect(body.logicalModelId).toBe("lm-wf-img-01");
        expect(body.type).toBe("canvas_image");
        expect(body.operation).toBe("image");
        const input = body.input as Record<string, unknown>;
        expect((input.config as Record<string, unknown>).channelId).toBeUndefined();
    });

    test("普通系统渠道工作流不传 logicalModelId，在 input.config 携带 channelId 与 model", async () => {
        const config: AiConfig = {
            ...defaultConfig,
            model: "comfy-sdxl",
            imageModel: "comfy-sdxl",
            imageChannelId: "ch-comfy-1",
            activeChannelId: "ch-comfy-1",
            publicChannels: [
                {
                    id: "ch-comfy-1",
                    name: "ComfyUI",
                    models: ["comfy-sdxl"],
                    modelCosts: [{ model: "comfy-sdxl", capability: "image", protocol: "comfyui" }],
                    enabled: true,
                },
            ],
        };

        await submitWorkflowTask({
            channelId: "ch-comfy-1",
            modelKey: "comfy-sdxl",
            config,
            expectedCapability: "image",
            prompt: "森林晨雾",
        });

        const body = mocks.createGenerationTask.mock.calls[0]?.[0] as Record<string, unknown>;
        expect(body.logicalModelId).toBeUndefined();
        const input = body.input as Record<string, unknown>;
        expect(input.config).toMatchObject({
            channelId: "ch-comfy-1",
            model: "comfy-sdxl",
        });
    });
});
