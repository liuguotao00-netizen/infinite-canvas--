import { expect, test } from "vitest";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import type { CatalogVideoCapability } from "@/shared/types/model-contracts";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import { buildVideoRequestSnapshot } from "./video-request-snapshot";

function videoConfig(model: string, video: CatalogVideoCapability): AiConfig {
    const cost = { model, capability: "video", protocol: "demo-video", capabilityConfig: { version: 1, video } };
    return {
        ...defaultConfig,
        model: "text-model",
        videoModel: model,
        videoChannelId: "ch",
        activeChannelId: "ch",
        videoModels: [model],
        publicChannels: [{ id: "ch", name: "测试", enabled: true, models: [model], modelCosts: [cost] }],
    } as AiConfig;
}

const capability: CatalogVideoCapability = {
    operations: ["text_to_video", "image_to_video", "reference_to_video"],
    defaultOperation: "text_to_video",
    references: { maxImages: 3, maxVideos: 1, maxAudios: 1 },
    modeLimits: {
        reference_to_video: { maxImages: 2, inputRoles: ["first_frame", "last_frame", "reference_image", "reference_video", "reference_audio"] },
        text_to_video: { maxImages: 0, inputRoles: [] },
    },
};

const image = (id: string, storageKey: string): ReferenceImage => ({ id, name: `${id}.png`, type: "image/png", dataUrl: "", storageKey });
const video = (id: string, storageKey: string, durationMs?: number): ReferenceVideo => ({ id, name: `${id}.mp4`, type: "video/mp4", url: "", storageKey, ...(durationMs ? { durationMs } : {}) });
const audio = (id: string, storageKey: string): ReferenceAudio => ({ id, name: `${id}.mp3`, type: "audio/mpeg", url: "", storageKey });

test("默认模式提交使用规范有效输入并同步模式到请求配置", () => {
    const config = { ...videoConfig("model-a", capability), videoMode: "" };
    const result = buildVideoRequestSnapshot({
        promptText: " 一只猫 ",
        configValue: config,
        modelValue: "model-a",
        refs: {
            references: [image("a", "resource:a"), image("a-dup", "resource:a")],
            firstFrame: image("f", "resource:f"),
            videoReferences: [video("v", "resource:v", 3000)],
            audioReferences: [audio("au", "resource:au")],
        },
    });
    expect(result.issues).toEqual([]);
    expect(result.snapshot?.text).toBe("一只猫");
    expect(result.snapshot?.config.videoMode).toBe("reference_to_video");
    expect(result.snapshot?.references.map((item) => item.id)).toEqual(["a"]);
    expect(result.snapshot?.firstFrame?.id).toBe("f");
    expect(result.snapshot?.videoReferences.map((item) => item.id)).toEqual(["v"]);
    expect(result.snapshot?.audioReferences.map((item) => item.id)).toEqual(["au"]);
});

test("切换模式后未参与引用保留草稿并明确提示，提交不截断超限引用", () => {
    const config = { ...videoConfig("model-a", capability), videoMode: "text_to_video" };
    const refs = { references: [image("a", "resource:a")], videoReferences: [video("v", "resource:v", 3000)], audioReferences: [audio("au", "resource:au")] };
    const combined = buildVideoRequestSnapshot({ promptText: "生成", configValue: config, modelValue: "model-a", refs });
    expect(combined.snapshot?.references).toEqual([]);
    expect(combined.snapshot?.videoReferences).toEqual([]);
    expect(combined.snapshot?.audioReferences).toEqual([]);
    expect(combined.issues.some((issue) => issue.level === "warning" && issue.message.includes("已保留草稿"))).toBe(true);
    expect(refs.references).toHaveLength(1);

    const overLimit = buildVideoRequestSnapshot({
        promptText: "生成",
        configValue: { ...videoConfig("model-a", capability), videoMode: "reference_to_video" },
        modelValue: "model-a",
        refs: { references: [image("a", "resource:a"), image("b", "resource:b"), image("c", "resource:c")] },
    });
    expect(overLimit.snapshot).toBeNull();
    expect(overLimit.issues.some((issue) => issue.level === "error" && issue.message.includes("最多 2 张图片"))).toBe(true);

    const videoOverLimit = buildVideoRequestSnapshot({
        promptText: "生成",
        configValue: { ...videoConfig("model-a", capability), videoMode: "reference_to_video" },
        modelValue: "model-a",
        refs: { videoReferences: [video("v1", "resource:v1"), video("v2", "resource:v2")] },
    });
    expect(videoOverLimit.snapshot).toBeNull();
    expect(videoOverLimit.issues.some((issue) => issue.level === "error" && issue.message.includes("参考视频最多 1 个"))).toBe(true);
});

test("重试复用同一规范输入得到相同有效引用与配置", () => {
    const config = { ...videoConfig("model-a", capability), videoMode: "reference_to_video" };
    const refs = { references: [image("a", "resource:a")], videoReferences: [video("v", "resource:v", 3000)] };
    const first = buildVideoRequestSnapshot({ promptText: "生成", configValue: config, modelValue: "model-a", refs, taskCountValue: 2 });
    const retry = buildVideoRequestSnapshot({
        promptText: "生成",
        configValue: { ...config, ...first.snapshot?.config, videoMode: first.snapshot?.config.videoMode ?? config.videoMode },
        modelValue: first.snapshot?.model || "model-a",
        refs: {
            references: first.snapshot?.references || [],
            firstFrame: first.snapshot?.firstFrame || null,
            lastFrame: first.snapshot?.lastFrame || null,
            videoReferences: first.snapshot?.videoReferences || [],
            audioReferences: first.snapshot?.audioReferences || [],
        },
        taskCountValue: 1,
    });
    expect(retry.snapshot?.references).toEqual(first.snapshot?.references);
    expect(retry.snapshot?.videoReferences).toEqual(first.snapshot?.videoReferences);
    expect(retry.snapshot?.config.videoMode).toBe(first.snapshot?.config.videoMode);
    expect(retry.snapshot?.taskCount).toBe(1);
});
