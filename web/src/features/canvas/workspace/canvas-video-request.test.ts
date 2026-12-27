import { beforeEach, expect, test, vi } from "vitest";

const createGenerationTask = vi.hoisted(() =>
    vi.fn(async (body: Record<string, unknown>) => ({
        type: String(body.type || "video"),
        task: { id: "task-parity-1", status: "queued", progress: 0, model: "video-model" },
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

import { createVideoGenerationTask } from "@/shared/api/video";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import type { CatalogVideoCapability } from "@/shared/types/model-contracts";
import { buildVideoRequestSnapshot, type VideoRequestSnapshot } from "@/shared/lib/video-request-snapshot";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import type { ReferenceImage } from "@/shared/types/image";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { buildGenerationConfig } from "@/features/canvas/generation/domain/config";
import { buildNodeGenerationContext } from "./components/canvas-node-generation";
import { buildCanvasVideoSnapshot, planCanvasVideoPanelInput } from "./canvas-video-request";

const videoCapability: CatalogVideoCapability = {
    operations: ["text_to_video", "image_to_video", "reference_to_video"],
    defaultOperation: "reference_to_video",
    references: { maxImages: 6, maxVideos: 2, maxAudios: 2, maxTotalVideoDurationSeconds: 15, maxTotalAudioDurationSeconds: 15 },
    modeLimits: {
        reference_to_video: { maxImages: 4, inputRoles: ["first_frame", "last_frame", "reference_image", "reference_video", "reference_audio"] },
        image_to_video: { maxImages: 2, inputRoles: ["first_frame", "last_frame"] },
        text_to_video: { maxImages: 0, inputRoles: [] },
    },
    draft: { resolution: "480p", finalResolutions: ["720p"] },
};

function makeConfig(model: string, video: CatalogVideoCapability, overrides: Partial<AiConfig> = {}): AiConfig {
    const cost = { model, capability: "video", protocol: "demo-video", capabilityConfig: { version: 1, video } };
    return {
        ...defaultConfig,
        model: "text-model",
        videoModel: model,
        videoChannelId: "ch",
        activeChannelId: "ch",
        videoModels: [model],
        videoSeconds: "5",
        vquality: "720p",
        size: "16:9",
        publicChannels: [{ id: "ch", name: "测试渠道", enabled: true, models: [model], modelCosts: [cost] }],
        ...overrides,
    } as AiConfig;
}

function canvasImage(id: string, storageKey: string, extra: Partial<CanvasNodeData["metadata"]> = {}): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { storageKey, content: "", ...extra } };
}

function canvasVideo(id: string, storageKey: string, extra: Partial<CanvasNodeData["metadata"]> = {}): CanvasNodeData {
    return { id, type: CanvasNodeType.Video, title: id, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { storageKey, content: "", durationMs: 3000, ...extra } };
}

function canvasAudio(id: string, storageKey: string): CanvasNodeData {
    return { id, type: CanvasNodeType.Audio, title: id, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { storageKey, content: "", durationMs: 2000 } };
}

function imageRef(id: string, storageKey: string): ReferenceImage {
    return { id, name: `${id}.png`, type: "image/png", dataUrl: "", storageKey };
}

function videoRef(id: string, storageKey: string, durationMs?: number): ReferenceVideo {
    return { id, name: `${id}.mp4`, type: "video/mp4", url: "", storageKey, ...(durationMs ? { durationMs } : {}) };
}

function audioRef(id: string, storageKey: string): ReferenceAudio {
    return { id, name: `${id}.mp3`, type: "audio/mpeg", url: "", storageKey };
}

function requestBody(callIndex: number) {
    return createGenerationTask.mock.calls[callIndex]?.[0] as Record<string, unknown>;
}

async function captureTaskBody(snapshot: VideoRequestSnapshot, source: "canvas" | "video-workbench"): Promise<Record<string, unknown>> {
    await createVideoGenerationTask(snapshot.config, snapshot.text, {
        references: snapshot.references,
        firstFrame: snapshot.firstFrame,
        lastFrame: snapshot.lastFrame,
        videoReferences: snapshot.videoReferences,
        audioReferences: snapshot.audioReferences,
    }, undefined, {
        source,
        sourceId: "project-1",
        nodeId: source === "canvas" ? "video" : undefined,
        clientTaskId: "client-parity-1",
    });
    return requestBody(createGenerationTask.mock.calls.length - 1) as Record<string, unknown>;
}

beforeEach(() => {
    createGenerationTask.mockClear();
});

test("画布与工作台首次提交/重试的规范快照与最终 HTTP 请求完全一致（首尾帧/音频/重复引用/仅资源键）", async () => {
    const config = makeConfig("video-model", videoCapability);
    const target: CanvasNodeData = {
        id: "video",
        type: CanvasNodeType.Video,
        title: "目标视频",
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata: { videoReferenceMode: "all", firstFrameNodeId: "first", lastFrameNodeId: "last", seconds: "5", vquality: "720p", size: "16:9" },
    };
    const nodes: CanvasNodeData[] = [
        target,
        canvasImage("ref", "resource:img-ref"),
        canvasImage("ref-dup", "resource:img-ref"),
        canvasImage("first", "resource:frame-first"),
        canvasImage("last", "resource:frame-last"),
        canvasVideo("clip", "resource:video-ref"),
        canvasAudio("music", "resource:audio-ref"),
    ];
    const connections: CanvasConnection[] = [
        { id: "c-ref", fromNodeId: "ref", toNodeId: "video", referenceOrder: 0 },
        { id: "c-dup", fromNodeId: "ref-dup", toNodeId: "video", referenceOrder: 1 },
        { id: "c-first", fromNodeId: "first", toNodeId: "video", referenceOrder: 2 },
        { id: "c-last", fromNodeId: "last", toNodeId: "video", referenceOrder: 3 },
        { id: "c-video", fromNodeId: "clip", toNodeId: "video", referenceOrder: 4 },
        { id: "c-audio", fromNodeId: "music", toNodeId: "video", referenceOrder: 5 },
    ];
    const context = buildNodeGenerationContext("video", nodes, connections, "镜头缓慢推进");
    const canvasConfig = buildGenerationConfig(config, target, "video", []);
    const canvasSnapshot = buildCanvasVideoSnapshot({ config: canvasConfig, node: target, context, workflow: false, prompt: "镜头缓慢推进" });
    expect(canvasSnapshot.snapshot).not.toBeNull();

    const workbench = buildVideoRequestSnapshot({
        promptText: "镜头缓慢推进",
        configValue: canvasConfig,
        modelValue: canvasConfig.model,
        refs: {
            // 工作台保留原始重复引用，规范计划与画布有效输入收敛到同一份引用与顺序。
            references: [...context.referenceImages, { ...context.referenceImages[0], id: "ref-dup" }],
            firstFrame: context.firstFrame,
            lastFrame: context.lastFrame,
            videoReferences: context.referenceVideos,
            audioReferences: context.referenceAudios,
        },
        taskCountValue: 1,
    });
    expect(workbench.snapshot).not.toBeNull();
    expect(canvasSnapshot.snapshot).toEqual(workbench.snapshot);
    expect(canvasSnapshot.snapshot?.references.map((item) => item.storageKey)).toEqual(["resource:img-ref"]);
    expect(canvasSnapshot.snapshot?.firstFrame?.storageKey).toBe("resource:frame-first");
    expect(canvasSnapshot.snapshot?.lastFrame?.storageKey).toBe("resource:frame-last");
    expect(canvasSnapshot.snapshot?.audioReferences.map((item) => item.storageKey)).toEqual(["resource:audio-ref"]);
    expect(canvasSnapshot.plan.unusedMessage).toBe("");

    const canvasBody = await captureTaskBody(canvasSnapshot.snapshot!, "canvas");
    const workbenchBody = await captureTaskBody(workbench.snapshot!, "video-workbench");
    expect(canvasBody.operation).toBe(workbenchBody.operation);
    expect(canvasBody.prompt).toBe(workbenchBody.prompt);
    expect(canvasBody.input).toEqual(workbenchBody.input);
    const input = canvasBody.input as Record<string, unknown>;
    expect(input.referenceImages).toEqual([
        { storageKey: "resource:img-ref" },
        { storageKey: "resource:frame-first", role: "first_frame" },
        { storageKey: "resource:frame-last", role: "last_frame" },
    ]);
    expect(input.referenceVideos).toEqual([expect.objectContaining({ storageKey: "resource:video-ref", durationMs: 3000 })]);
    expect(input.referenceAudios).toEqual([expect.objectContaining({ storageKey: "resource:audio-ref", durationMs: 2000 })]);
    expect(JSON.stringify(canvasBody)).not.toContain("data:image");

    // 失败重试：节点元数据与有效输入不变时得到同一快照与同一最终请求体。
    const retrySnapshot = buildCanvasVideoSnapshot({
        config: buildGenerationConfig(config, target, "video", []),
        node: target,
        context,
        workflow: false,
        prompt: "镜头缓慢推进",
        operationOverride: target.metadata?.videoEditOperation,
        referenceImages: context.referenceImages,
    });
    expect(retrySnapshot.snapshot).toEqual(canvasSnapshot.snapshot);
    const retryBody = await captureTaskBody(retrySnapshot.snapshot!, "canvas");
    expect(retryBody.input).toEqual(canvasBody.input);
    expect(retryBody.operation).toBe(canvasBody.operation);
    const workbenchRetry = buildVideoRequestSnapshot({
        promptText: workbench.snapshot!.text,
        configValue: { ...workbench.snapshot!.config },
        modelValue: workbench.snapshot!.model,
        refs: {
            references: workbench.snapshot!.references,
            firstFrame: workbench.snapshot!.firstFrame,
            lastFrame: workbench.snapshot!.lastFrame,
            videoReferences: workbench.snapshot!.videoReferences,
            audioReferences: workbench.snapshot!.audioReferences,
        },
        taskCountValue: 1,
    });
    expect(workbenchRetry.snapshot).toEqual(workbench.snapshot);
    const workbenchRetryBody = await captureTaskBody(workbenchRetry.snapshot!, "video-workbench");
    expect(workbenchRetryBody.input).toEqual(canvasBody.input);
    expect(workbenchRetryBody.operation).toBe(canvasBody.operation);
});

test("模型换线后画布与工作台同步收紧支持、限额、有效时长与未参与引用提示", async () => {
    const narrow: CatalogVideoCapability = {
        operations: ["reference_to_video"],
        defaultOperation: "reference_to_video",
        references: { maxImages: 2, maxVideos: 1, maxAudios: 0, maxTotalVideoDurationSeconds: 15 },
        modeLimits: { reference_to_video: { maxImages: 2, inputRoles: ["first_frame", "last_frame", "reference_video"] } },
    };
    const configA = makeConfig("video-a", videoCapability);
    const configB = makeConfig("video-b", narrow);
    configB.videoModels = ["video-b"];
    const refs = {
        references: [imageRef("ref", "resource:img-ref"), imageRef("ref2", "resource:img-ref-2")],
        firstFrame: imageRef("first", "resource:frame-first"),
        lastFrame: imageRef("last", "resource:frame-last"),
        videoReferences: [videoRef("clip", "resource:video-ref", 1500)],
        audioReferences: [audioRef("music", "resource:audio-ref")],
    };
    const planA = planCanvasVideoPanelInput(configA, "video-a", { id: "video", type: CanvasNodeType.Video, title: "v", position: { x: 0, y: 0 }, width: 1, height: 1, metadata: {} }, {
        references: [
            { kind: "image", role: "reference", nodeId: "ref", storageKey: "resource:img-ref" },
            { kind: "image", role: "first-frame", nodeId: "first", storageKey: "resource:frame-first" },
            { kind: "video", nodeId: "clip", storageKey: "resource:video-ref", durationMs: 1500 },
            { kind: "audio", nodeId: "music", storageKey: "resource:audio-ref" },
        ],
    }, "reference_to_video");
    expect(planA.effectiveCounts).toMatchObject({ image: 2, video: 1, audio: 1 });
    expect(planA.referenceVideoSeconds).toBe(2);

    const canvasB = buildCanvasVideoSnapshot({
        config: { ...configB, model: "video-b" },
        node: { id: "video", type: CanvasNodeType.Video, title: "v", position: { x: 0, y: 0 }, width: 1, height: 1, metadata: {} },
        context: {
            prompt: "生成",
            referenceImages: refs.references,
            firstFrame: refs.firstFrame,
            lastFrame: refs.lastFrame,
            mask: null,
            referenceVideos: refs.videoReferences,
            referenceAudios: refs.audioReferences,
            textCount: 0,
            imageCount: 4,
            videoCount: 1,
            audioCount: 1,
        },
        workflow: false,
        prompt: "生成",
    });
    const workbenchB = buildVideoRequestSnapshot({ promptText: "生成", configValue: { ...configB, model: "video-b" }, modelValue: "video-b", refs });
    expect(canvasB.snapshot).toEqual(workbenchB.snapshot);
    expect(canvasB.plan.effectiveCounts).toEqual({ image: 2, video: 1, audio: 0, text: 0 });
    expect(canvasB.plan.unused.references).toHaveLength(2);
    expect(canvasB.plan.unused.frames).toHaveLength(0);
    expect(canvasB.plan.unused.audioReferences).toHaveLength(1);
    expect(canvasB.plan.referenceVideoSeconds).toBe(2);
    expect(canvasB.issues.some((issue) => issue.level === "warning" && issue.message.includes("已保留草稿"))).toBe(true);
    expect(workbenchB.issues.map((issue) => issue.message)).toEqual(canvasB.issues.map((issue) => issue.message));

    const bodyA = await captureTaskBody(canvasB.snapshot!, "canvas");
    const workbenchAB = buildVideoRequestSnapshot({
        promptText: "生成",
        configValue: { ...configB, model: "video-b" },
        modelValue: "video-b",
        refs,
    });
    const bodyB = await captureTaskBody(workbenchAB.snapshot!, "video-workbench");
    expect(bodyB.operation).toBe(bodyA.operation);
    expect(bodyB.input).toEqual(bodyA.input);
    const input = bodyB.input as Record<string, unknown>;
    expect(input.referenceImages).toEqual([
        { storageKey: "resource:frame-first", role: "first_frame" },
        { storageKey: "resource:frame-last", role: "last_frame" },
    ]);
    expect(input.referenceVideos).toEqual([expect.objectContaining({ storageKey: "resource:video-ref", durationMs: 1500 })]);
    expect(input.referenceAudios).toEqual([]);
    expect((input.metadata as Record<string, unknown>).videoEditOperation).toBe("reference_to_video");
});

test("模式切换保留草稿并提示未参与引用；草稿模式画布与工作台最终请求一致", async () => {
    const config = makeConfig("video-model", videoCapability);
    const baseRefs = [
        { kind: "image", role: "reference", nodeId: "ref", title: "参考图", storageKey: "resource:img-ref" },
        { kind: "image", role: "first-frame", nodeId: "first", title: "首帧", storageKey: "resource:frame-first" },
        { kind: "video", nodeId: "clip", title: "视频", storageKey: "resource:video-ref", durationMs: 3000 },
        { kind: "audio", nodeId: "music", title: "音频", storageKey: "resource:audio-ref", durationMs: 2000 },
    ];
    const textPlan = planCanvasVideoPanelInput(config, "video-model", { id: "video", type: CanvasNodeType.Video, title: "v", position: { x: 0, y: 0 }, width: 1, height: 1, metadata: { videoReferenceMode: "text" } }, { references: baseRefs }, "text_to_video");
    expect(textPlan.quoteOperation).toBe("text_to_video");
    expect(textPlan.effectiveCounts).toEqual({ image: 0, video: 0, audio: 0, text: 0 });
    expect(textPlan.unusedMessage).toContain("已保留草稿");
    expect(textPlan.unused.references).toHaveLength(1);
    expect(textPlan.unused.frames).toHaveLength(1);
    expect(textPlan.unused.videoReferences).toHaveLength(1);
    expect(textPlan.unused.audioReferences).toHaveLength(1);

    const backPlan = planCanvasVideoPanelInput(config, "video-model", { id: "video", type: CanvasNodeType.Video, title: "v", position: { x: 0, y: 0 }, width: 1, height: 1, metadata: { videoReferenceMode: "all" } }, { references: baseRefs }, "reference_to_video");
    expect(backPlan.effectiveCounts).toMatchObject({ image: 2, video: 1, audio: 1 });
    expect(backPlan.unusedMessage).toBe("");

    const draftConfig = { ...config, videoMode: "draft" } as AiConfig;
    const draftSnapshot = buildVideoRequestSnapshot({
        promptText: "草稿预览",
        configValue: draftConfig,
        modelValue: "video-model",
        refs: { references: [imageRef("ref", "resource:img-ref")] },
        operation: "reference_to_video",
    });
    expect(draftSnapshot.snapshot?.config.videoMode).toBe("draft");
    expect(draftSnapshot.snapshot?.operation).toBe("reference_to_video");
    const draftContext = {
        prompt: "草稿预览",
        referenceImages: [imageRef("ref", "resource:img-ref")],
        firstFrame: null,
        lastFrame: null,
        mask: null,
        referenceVideos: [],
        referenceAudios: [],
        textCount: 0,
        imageCount: 1,
        videoCount: 0,
        audioCount: 0,
    };
    const canvasDraft = buildCanvasVideoSnapshot({
        config: { ...draftConfig, model: "video-model" },
        node: { id: "video", type: CanvasNodeType.Video, title: "视频", position: { x: 0, y: 0 }, width: 1, height: 1, metadata: { videoReferenceMode: "all" } },
        context: draftContext,
        workflow: false,
        prompt: "草稿预览",
    });
    expect(canvasDraft.snapshot).toEqual(draftSnapshot.snapshot);
    const taskBody = await captureTaskBody(draftSnapshot.snapshot!, "video-workbench");
    const input = taskBody.input as Record<string, unknown>;
    expect(input.metadata).toMatchObject({ videoDraft: true });
});
