import { expect, test, vi } from "vitest";

const createGenerationTask = vi.hoisted(() =>
    vi.fn(async (body: Record<string, unknown>) => ({
        type: String(body.type || "canvas_image"),
        task: { id: "task-image-1", status: "queued", progress: 0, model: "image-model" },
    })),
);

vi.mock("@/shared/api/generation-task/generation-task", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/generation-task/generation-task")>("@/shared/api/generation-task/generation-task");
    return { ...actual, createGenerationTask };
});

vi.mock("@/shared/auth/auth-gate", async () => {
    const actual = await vi.importActual<typeof import("@/shared/auth/auth-gate")>("@/shared/auth/auth-gate");
    return { ...actual, usesAccountProxy: () => true, requireGenerationAuth: () => undefined };
});

import { createCanvasImageTask } from "@/shared/api/image";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";

test("蒙版从参考图中分离并仅携带资源键，服务端最终载荷不含内联大图", async () => {
    const cost = { model: "image-model", capability: "image", protocol: "demo-image", capabilityConfig: { version: 1, image: {} } };
    const config = {
        ...defaultConfig,
        model: "image-model",
        imageModel: "image-model",
        imageChannelId: "ch",
        activeChannelId: "ch",
        imageModels: ["image-model"],
        count: "1",
        publicChannels: [{ id: "ch", name: "测试渠道", enabled: true, models: ["image-model"], modelCosts: [cost] }],
    } as AiConfig;
    await createCanvasImageTask(
        config,
        "把背景换成海边",
        [
            { id: "ref", name: "ref.png", type: "image/png", dataUrl: "data:image/png;base64,AAAA", storageKey: "resource:img-ref" },
            { id: "mask", name: "mask.png", type: "image/png", dataUrl: "data:image/png;base64,BBBB", storageKey: "resource:img-mask", role: "mask" },
        ],
        { source: "canvas", sourceId: "project-1", nodeId: "node-1", clientTaskId: "client-image-1" },
    );
    const body = createGenerationTask.mock.calls[0]?.[0] as Record<string, unknown>;
    const input = body.input as Record<string, unknown>;
    expect(input.referenceImages).toEqual([{ storageKey: "resource:img-ref" }]);
    expect(input.mask).toEqual({ storageKey: "resource:img-mask" });
    expect(JSON.stringify(input)).not.toContain("data:image");
});
