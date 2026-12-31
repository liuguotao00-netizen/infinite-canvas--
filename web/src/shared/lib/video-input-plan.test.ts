import { expect, test } from "vitest";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import type { CatalogVideoCapability } from "@/shared/types/model-contracts";
import { planVideoInput, validateVideoInput } from "./video-input-plan";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceVideo, ReferenceAudio } from "@/shared/types/media";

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

function image(id: string, storageKey?: string, extra: Partial<ReferenceImage> = {}): ReferenceImage {
    return { id, name: `${id}.png`, type: "image/png", dataUrl: "", ...(storageKey ? { storageKey } : {}), ...extra };
}

function video(id: string, storageKey: string, durationMs?: number): ReferenceVideo {
    return { id, name: `${id}.mp4`, type: "video/mp4", url: "", storageKey, ...(durationMs !== undefined ? { durationMs } : {}) };
}

function audio(id: string, storageKey: string): ReferenceAudio {
    return { id, name: `${id}.mp3`, type: "audio/mpeg", url: "", storageKey };
}

const referenceCapability: CatalogVideoCapability = {
    operations: ["text_to_video", "image_to_video", "reference_to_video"],
    defaultOperation: "text_to_video",
    references: { maxImages: 9, maxVideos: 3, maxAudios: 2 },
    modeLimits: {
        reference_to_video: { maxImages: 3, inputRoles: ["first_frame", "last_frame", "reference_image", "reference_video", "reference_audio"] },
        image_to_video: { maxImages: 2, inputRoles: ["first_frame", "last_frame"] },
        text_to_video: { maxImages: 0, inputRoles: [] },
    },
};

test("默认模式优先展示可承载素材的操作，并使用模式与模型上限交集", () => {
    const config = { ...videoConfig("model-a", referenceCapability), videoMode: "" };
    const plan = planVideoInput(config, "model-a", {
        references: [image("a", "resource:a"), image("b", "resource:b"), image("c", "resource:c"), image("d", "resource:d")],
        firstFrame: image("f", "resource:f"),
        videoReferences: [video("v", "resource:v", 3000)],
        audioReferences: [audio("au", "resource:au")],
    });
    expect(plan.selectedOperation).toBe("reference_to_video");
    expect(plan.support).toMatchObject({ frames: true, images: true, videos: true, audios: true });
    expect(plan.imageLimit).toBe(3);
    expect(plan.effectiveCounts).toMatchObject({ image: 5, video: 1, audio: 1 });
    expect(validateVideoInput(plan)).toContain("当前模式最多 3 张图片（含首尾帧），当前 5 张");
    expect(plan.referenceVideoDurationsMs).toEqual([3000]);
    expect(plan.referenceVideoSeconds).toBe(3);
});

test("模型上限低于模式上限时取模型上限，图生视频只展示首尾帧输入", () => {    const capability: CatalogVideoCapability = {
        operations: ["text_to_video", "image_to_video"],
        defaultOperation: "text_to_video",
        references: { maxImages: 2, maxVideos: 0, maxAudios: 0 },
        modeLimits: { image_to_video: { maxImages: 5, inputRoles: ["first_frame", "last_frame"] } },
    };
    const config = videoConfig("model-frames", capability);
    const plan = planVideoInput(config, "model-frames", {
        references: [image("a", "resource:a")],
        firstFrame: image("f", "resource:f"),
    });
    expect(plan.selectedOperation).toBe("image_to_video");
    expect(plan.imageLimit).toBe(2);
    expect(plan.support).toMatchObject({ frames: true, images: false, videos: false, audios: false });
    expect(plan.effective.references).toEqual([]);
    expect(plan.unused.references.map((item) => item.id)).toEqual(["a"]);
    expect(plan.unused.frames).toEqual([]);
    expect(plan.effectiveCounts.image).toBe(1);
    expect(plan.unusedMessage).toContain("参考图");
});

test("切换模式保留未参与引用草稿且报价只计实际使用资源", () => {
    const config = videoConfig("model-a", referenceCapability);
    const refs = {
        references: [image("a", "resource:a"), image("a-dup", "resource:a")],
        firstFrame: image("f", "resource:f"),
        videoReferences: [video("v1", "resource:v1", 2500), video("v2", "resource:v2", 4500)],
        audioReferences: [audio("au", "resource:au")],
    };
    const referencePlan = planVideoInput({ ...config, videoMode: "reference_to_video" }, "model-a", refs);
    expect(referencePlan.duplicateCount).toBe(1);
    expect(referencePlan.effective.references.map((item) => item.id)).toEqual(["a"]);
    expect(referencePlan.effectiveCounts).toMatchObject({ image: 2, video: 2, audio: 1 });
    expect(referencePlan.referenceVideoDurationsMs).toEqual([2500, 4500]);
    expect(referencePlan.referenceVideoSeconds).toBe(8);
    expect(referencePlan.quoteOperation).toBe("reference_to_video");

    const textPlan = planVideoInput({ ...config, videoMode: "text_to_video" }, "model-a", refs);
    expect(textPlan.effectiveCounts).toMatchObject({ image: 0, video: 0, audio: 0 });
    expect(textPlan.quoteOperation).toBe("text_to_video");
    expect(textPlan.unused.references.map((item) => item.id)).toEqual(["a"]);
    expect(textPlan.unused.frames.map((item) => item.id)).toEqual(["f"]);
    expect(textPlan.unused.videoReferences.map((item) => item.id)).toEqual(["v1", "v2"]);
    expect(textPlan.unused.audioReferences.map((item) => item.id)).toEqual(["au"]);
    expect(textPlan.unusedMessage).toContain("已保留草稿");
    expect(textPlan.referenceVideoDurationsMs).toBeUndefined();

    const backPlan = planVideoInput({ ...config, videoMode: "reference_to_video" }, "model-a", refs);
    expect(backPlan.effective.references.map((item) => item.id)).toEqual(["a"]);
    expect(backPlan.unusedMessage).toBe("");
});

test("无媒体引用时按实际输入推导文生视频，未知参考视频时长不进入准确报价", () => {
    const config = { ...videoConfig("model-a", referenceCapability), videoMode: "reference_to_video" };
    const noRefs = planVideoInput(config, "model-a", {});
    expect(noRefs.quoteOperation).toBe("text_to_video");
    expect(noRefs.effectiveCounts).toEqual({ image: 0, video: 0, audio: 0, text: 0 });
    const unknown = planVideoInput(config, "model-a", { videoReferences: [video("v", "resource:v", 2000), video("v2", "resource:v2")] });
    expect(unknown.effectiveCounts.video).toBe(2);
    expect(unknown.referenceVideoDurationsMs).toBeUndefined();
    expect(unknown.referenceVideoSeconds).toBeUndefined();
});

test("参考视频有效时长逐段向上取整，与服务端报价/预占/结算一致", () => {
    const config = { ...videoConfig("model-a", referenceCapability), videoMode: "reference_to_video" };
    const plan = planVideoInput(config, "model-a", { videoReferences: [video("v1", "resource:v1", 1500), video("v2", "resource:v2", 1500)] });
    expect(plan.referenceVideoDurationsMs).toEqual([1500, 1500]);
    expect(plan.referenceVideoSeconds).toBe(4);
});

test("模型换线后模式支持、限额与未参与引用同步更新", () => {
    const configA = videoConfig("model-a", referenceCapability);
    const configB = videoConfig("model-b", {
        operations: ["reference_to_video"],
        defaultOperation: "reference_to_video",
        references: { maxImages: 2, maxVideos: 1, maxAudios: 0 },
        modeLimits: { reference_to_video: { maxImages: 2, inputRoles: ["reference_image", "feature_video"] } },
    });
    const refs = { references: [image("a", "resource:a")], videoReferences: [video("v", "resource:v", 1000)], audioReferences: [audio("au", "resource:au")] };
    const planA = planVideoInput(configA, "model-a", refs);
    const planB = planVideoInput(configB, "model-b", refs);
    expect(planA.support.audios).toBe(true);
    expect(planB.support.audios).toBe(false);
    expect(planB.unused.audioReferences.map((item) => item.id)).toEqual(["au"]);
    expect(planB.imageLimit).toBe(2);
    expect(planA.imageLimit).toBe(3);
    expect(planB.effective.videoReferences).toHaveLength(1);
});

test("模型未声明图片上限时模式 maxImages 不得放宽（与服务端预检一致）", () => {
    const capability: CatalogVideoCapability = {
        operations: ["reference_to_video"],
        defaultOperation: "reference_to_video",
        references: { maxImages: 0, maxVideos: 1, maxAudios: 0 },
        modeLimits: { reference_to_video: { maxImages: 5, inputRoles: ["reference_image"] } },
    };
    const config = { ...videoConfig("model-zero", capability), videoMode: "reference_to_video" };
    const plan = planVideoInput(config, "model-zero", { references: [image("a", "resource:a")] });
    expect(plan.imageLimit).toBe(0);
    expect(validateVideoInput(plan)).toContain("当前模式不支持图片引用");
});

test("P1-25 开启服务端图片自动压缩时对 PNG/JPEG/WebP 放宽单图门槛至 32MiB，超限与非位图仍拦截", () => {
    const capability: CatalogVideoCapability = {
        operations: ["reference_to_video"],
        defaultOperation: "reference_to_video",
        references: { maxImages: 3, maxImageBytes: 10 * 1024 * 1024, maxVideos: 0, maxAudios: 0 },
        modeLimits: { reference_to_video: { maxImages: 3, inputRoles: ["reference_image"] } },
    };
    const baseConfig = { ...videoConfig("model-img-limit", capability), videoMode: "reference_to_video" };
    const photo25MB = { ...image("p1", "resource:p1"), name: "hero.jpg", type: "image/jpeg", bytes: 25 * 1024 * 1024 };
    const photo33MB = { ...image("p2", "resource:p2"), name: "huge.png", type: "image/png", bytes: 33 * 1024 * 1024 };
    const gif15MB = { ...image("g1", "resource:g1"), name: "anim.gif", type: "image/gif", bytes: 15 * 1024 * 1024 };

    // 未开启压缩：25MB JPEG 按模型 10MB 拦截
    const planDisabled = planVideoInput(baseConfig, "model-img-limit", { references: [photo25MB] }, { imageCompressEnabled: false });
    expect(validateVideoInput(planDisabled)).toEqual(["参考图「hero.jpg」超过 10MB"]);

    // 开启压缩：25MB JPEG 放行（<= 32MiB）
    const planEnabled = planVideoInput(baseConfig, "model-img-limit", { references: [photo25MB] }, { imageCompressEnabled: true });
    expect(validateVideoInput(planEnabled)).toEqual([]);

    // 开启压缩但超过 32MiB：报错并提示具体文件名与 32MB
    const planTooBig = planVideoInput(baseConfig, "model-img-limit", { references: [photo33MB] }, { imageCompressEnabled: true });
    expect(validateVideoInput(planTooBig)).toEqual(["参考图「huge.png」超过 32MB"]);

    // 开启压缩但非可压缩位图（GIF）：仍按模型 10MB 拦截
    const planGif = planVideoInput(baseConfig, "model-img-limit", { references: [gif15MB] }, { imageCompressEnabled: true });
    expect(validateVideoInput(planGif)).toEqual(["参考图「anim.gif」超过 10MB"]);
});
