import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata, type CanvasProject } from "@/shared/types/canvas";
import { applyCanvasOperationsToProject, buildCanvasOperations } from "../lib/canvas-operations";
import { mergeRemoteCanvasSnapshot } from "../services/sync/hydrate";
import { applyCanvasImageTaskUpdate } from "../workspace/canvas-generation-task-image";
import { createCanvasNode } from "../workspace/utils/canvas-node-helpers";
import { imageNodeSizeFromRatio } from "../workspace/utils/canvas-node-size";
import { retryGeneration } from "./application/retry";
import { canRetryGeneration, generationFailure, generationPromptFingerprint, generationRunAdmission, summarizeBatch, unchangedModeratedPrompt } from "./domain/batch";
import { buildGenerationConfig } from "./domain/config";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { synchronizeGenerationSpec } from "../lib/generation-contract";
import { getGenerationResourceNodes } from "../workspace/utils/canvas-resource-references";

function image(id: string, metadata: CanvasNodeMetadata): CanvasNodeData {
    return { id, title: id, type: CanvasNodeType.Image, position: { x: 0, y: 0 }, width: 100, height: 100, metadata };
}

const batch = () => [
    image("root", { isBatchRoot: true, batchChildIds: ["a", "a", "b", "c", "d", "e"], primaryImageId: "b", status: "success" }),
    image("a", { batchRootId: "root", status: "error", taskId: "a" }),
    image("b", { batchRootId: "root", status: "success", storageKey: "resource:ok" }),
    image("c", { batchRootId: "root", status: "error", taskId: "c" }),
    image("d", { batchRootId: "root", status: "loading" }),
    image("e", { batchRootId: "other", status: "error" }),
];

test("审核失败与尺寸来源经任务投影、增量 JSON 重放和远端回读后仍生效", async () => {
    const base: CanvasProject = {
        id: "test", title: "测试", revision: 1, createdAt: "2026-01-01T00:00:00Z", updatedAt: "2026-01-01T00:00:00Z",
        nodes: batch(), connections: [], chatSessions: [], activeChatId: null, agentConfig: null, autoTitlePending: false,
        backgroundMode: "lines", showImageInfo: true, viewport: { x: 0, y: 0, k: 1 }, sidePanel: { open: false, width: 280 }, agentPanel: { open: false, width: 390 },
    };
    const nodes = applyCanvasImageTaskUpdate(base.nodes, "c", { id: "c", status: "failed", taskFacts: { code: "content_filtered", canRetry: true } }, Date.now(), { width: 100, height: 100 });
    nodes[0] = { ...nodes[0], metadata: { ...nodes[0].metadata, imageSizeSource: "user" } };
    const ops = buildCanvasOperations(base, { ...base, nodes });
    const remote = applyCanvasOperationsToProject(base, JSON.parse(JSON.stringify(ops)), 2);
    const read = mergeRemoteCanvasSnapshot([base], [remote]).merged[0].nodes;
    expect(read[0].metadata?.imageSizeSource).toBe("user");
    expect(summarizeBatch(read[0], read)).toEqual({ total: 4, failed: 2, retryable: [read[1]] });
    const submit = vi.fn(async () => {});
    const inspect = vi.fn(async () => ({ status: "failed", taskFacts: { canRetry: true } }));
    const ports = { nodes: () => read, inspect, recover: vi.fn(), patch: vi.fn(), submit };
    await retryGeneration(read[0], ports);
    await retryGeneration(read[3], ports);
    expect(inspect).toHaveBeenCalledExactlyOnceWith("a");
    expect(submit).toHaveBeenCalledExactlyOnceWith(read[1]);
});

test("回读发现禁重试、任务身份变更、恢复失败时都不重建任务", async () => {
    const nodes = batch();
    const ports = { nodes: () => nodes, recover: vi.fn(async () => { throw new Error("恢复失败"); }), patch: vi.fn(), submit: vi.fn() };
    await retryGeneration(nodes[0], { ...ports, inspect: async (id) => {
        if (id === "a") nodes[1] = image("a", { status: "error", taskId: "new", batchRootId: "root" });
        return { status: "failed", taskFacts: { canRetry: id === "a" } };
    } });
    expect(ports.patch).toHaveBeenCalledExactlyOnceWith(nodes[3], { generationFailure: { retryable: false } });
    await expect(retryGeneration(nodes[1], { ...ports, inspect: async () => ({ status: "failed", canRecoverMedia: true }) })).rejects.toThrow("恢复失败");
    expect(ports.submit).not.toHaveBeenCalled();
});

test("按入边顺序读取仅有 storageKey 的自然尺寸；保留分辨率档和用户选定比例", () => {
    const config: AiConfig = { ...defaultConfig, model: "draw", imageModel: "draw", imageChannelId: "ch", publicChannels: [{
        id: "ch", models: ["draw"], modelCosts: [{ model: "draw", capability: "image", protocol: "openai-image", capabilityConfig: { version: 1, image: {
            size: { parameter: "aspect_ratio", values: ["auto", "1:1", "16:9", "9:16"], default: "1:1", allowCustom: false },
            resolution: { supported: true, values: ["1k", "2k"], default: "1k" },
        } } }],
    }] };
    const node = synchronizeGenerationSpec(image("n", { imageSizeSource: "default" }), { size: "1:1", imageResolution: "2k" });
    const first = image("first", { storageKey: "resource:source", naturalWidth: 600, naturalHeight: 1000 });
    const inputs = getGenerationResourceNodes("n", [node, image("second", { content: "url" }), first], [
        { id: "1", fromNodeId: "second", toNodeId: "n", referenceOrder: 2 }, { id: "2", fromNodeId: "first", toNodeId: "n", referenceOrder: 1 },
    ]);
    expect(buildGenerationConfig(config, node, "image", inputs)).toMatchObject({ size: "9:16", imageResolution: "2k" });
    const explicit = synchronizeGenerationSpec(node, { imageSizeSource: "user", size: "16:9" });
    expect(buildGenerationConfig(config, explicit, "image", inputs).size).toBe("16:9");
    expect(buildGenerationConfig(config, synchronizeGenerationSpec(explicit, { size: "auto" }), "image", inputs).size).toBe("auto");
});

function drawConfig(profile: Record<string, unknown> = {
    size: { parameter: "aspect_ratio", values: ["auto", "1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3"], default: "1:1", allowCustom: false },
    resolution: { supported: true, values: ["1k", "2k"], default: "1k" },
}): AiConfig {
    return {
        ...defaultConfig,
        model: "draw",
        imageModel: "draw",
        imageChannelId: "ch",
        publicChannels: [{
            id: "ch",
            models: ["draw"],
            modelCosts: [{ model: "draw", capability: "image", protocol: "openai-image", capabilityConfig: { version: 1, image: profile } }],
        }],
    };
}

function withReference(id: string, width: number, height: number, extra: CanvasNodeMetadata = {}): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width, height, metadata: { content: `/${id}.png`, storageKey: `resource:${id}`, naturalWidth: width, naturalHeight: height, ...extra } };
}

test("参考图比例覆盖横竖方与非标准比例，模型无尺寸参数时保持配置", () => {
    const node = synchronizeGenerationSpec(image("n", { imageSizeSource: "default" }), { size: "1:1" });
    const cases: Array<[number, number, string]> = [
        [1600, 900, "16:9"],
        [900, 1600, "9:16"],
        [1000, 1000, "1:1"],
        [1200, 1000, "4:3"],
        [800, 1000, "3:4"],
        [700, 1000, "2:3"],
    ];
    for (const [width, height, expected] of cases) {
        const inputs = [withReference("ref", width, height)];
        expect(buildGenerationConfig(drawConfig(), node, "image", inputs).size).toBe(expected);
    }
    const noSize = drawConfig({ size: { parameter: "none", values: [], default: "auto", allowCustom: false }, resolution: { supported: true, values: ["1k"], default: "1k" } });
    expect(buildGenerationConfig(noSize, node, "image", [withReference("ref", 600, 1000)]).size).toBe("auto");
});

test("nine_grid 工具令牌按预设覆盖参考图比例，original 保留参考比例且用户选择优先", () => {
    const reference = withReference("ref", 600, 1000);
    const withToken = (token: string, source: CanvasNodeMetadata["imageSizeSource"] = "default", size = "1:1") =>
        synchronizeGenerationSpec(image("n", { imageSizeSource: source }), { composerContent: token, size });
    expect(buildGenerationConfig(drawConfig(), withToken("@[tool:nine_grid:1000090:九宫格:Clapperboard]"), "image", [reference]).size).toBe("16:9");
    expect(buildGenerationConfig(drawConfig(), withToken("@[tool:nine_grid:79:九宫格:Grid3x3]"), "image", [reference]).size).toBe("9:16");
    expect(buildGenerationConfig(drawConfig(), withToken("@[tool:nine_grid:1000090:九宫格:Clapperboard]", "user", "1:1"), "image", [reference]).size).toBe("1:1");
});

test("新建配置节点默认跟随参考图比例；预留尺寸来源为 default", () => {
    const configNode = createCanvasNode(CanvasNodeType.Config, { x: 0, y: 0 }, { model: "draw", size: "1:1", count: 1 });
    expect(configNode.metadata?.imageSizeSource).toBe("default");
    expect(configNode.metadata?.generationSpec?.mode).toBe("image");
    expect(buildGenerationConfig(drawConfig(), configNode, "image", [withReference("ref", 600, 1000)]).size).toBe("9:16");
    expect(buildGenerationConfig(drawConfig(), configNode, "image", [withReference("ref", 1600, 900)]).size).toBe("16:9");
});

test("图片执行器结果尺寸回读与配置占位尺寸一致并记录真实自然尺寸", () => {
    for (const [size, width, height] of [["16:9", 1600, 900], ["9:16", 900, 1600], ["1:1", 1024, 1024], ["4:3", 1200, 900]] as const) {
        const node = image("n", { size, status: "loading" });
        const placeholder = imageNodeSizeFromRatio(size);
        const task = {
            id: "task-1",
            status: "succeeded",
            resultJson: JSON.stringify({ mode: "image", media: [{ mediaType: "image", dataUrl: "https://cdn.example/out.png", storageKey: "resource:out", width, height, mimeType: "image/png" }] }),
            outputs: [{ outputIndex: 0, mediaType: "image", providerArtifactRef: "resource:out" }],
        };
        const [applied] = applyCanvasImageTaskUpdate([node], "n", task as never, Date.now(), placeholder || { width: 420, height: 236 });
        expect(applied.width).toBeCloseTo(placeholder!.width, 4);
        expect(applied.height).toBeCloseTo(placeholder!.height, 4);
        expect(applied.width / applied.height).toBeCloseTo(width / height, 4);
        expect(applied.metadata?.naturalWidth).toBe(width);
        expect(applied.metadata?.naturalHeight).toBe(height);
        expect(applied.metadata?.size).toBe(size);
        expect(applied.metadata?.generationFailure).toBeUndefined();
    }
});

test("审核失败记录提示词指纹：提示词未变禁重试，变化后允许；非审核失败不受提示词影响", () => {
    const failure = generationFailure({ reason: "content_filtered", canRetry: true }, "  一只猫  ");
    expect(failure).toEqual({ code: "content_filtered", retryable: false, promptFingerprint: generationPromptFingerprint("一只猫") });
    const failed = image("n", { status: "error", prompt: "一只猫", generationFailure: failure });
    expect(canRetryGeneration(failed)).toBe(false);
    expect(unchangedModeratedPrompt(failed.metadata, "一只猫")).toBe(true);
    expect(unchangedModeratedPrompt(failed.metadata, "一只狗")).toBe(false);
    expect(canRetryGeneration({ ...failed, metadata: { ...failed.metadata, prompt: "一只狗" } })).toBe(true);
    const reconcile = image("r", { status: "error", prompt: "一只猫", generationFailure: generationFailure({ reason: "submission_reconcile_required" }, "一只猫") });
    expect(canRetryGeneration({ ...reconcile, metadata: { ...reconcile.metadata, prompt: "一只狗" } })).toBe(false);
});

test("审核失败指纹经任务投影、远端同步与回读保留", () => {
    const task = { id: "c", status: "failed", prompt: "bad prompt", resultJson: JSON.stringify({ mode: "image" }), taskFacts: { code: "content_filtered", canRetry: true } };
    const nodes = applyCanvasImageTaskUpdate([image("c", { status: "loading" })], "c", task as never, Date.now(), { width: 100, height: 100 });
    const failure = nodes[0]?.metadata?.generationFailure;
    expect(failure).toEqual({ code: "content_filtered", retryable: false, promptFingerprint: generationPromptFingerprint("bad prompt") });
    const base: CanvasProject = {
        id: "test", title: "测试", revision: 1, createdAt: "2026-01-01T00:00:00Z", updatedAt: "2026-01-01T00:00:00Z",
        nodes: [image("c", { status: "loading" })], connections: [], chatSessions: [], activeChatId: null, agentConfig: null, autoTitlePending: false,
        backgroundMode: "lines", showImageInfo: true, viewport: { x: 0, y: 0, k: 1 }, sidePanel: { open: false, width: 280 }, agentPanel: { open: false, width: 390 },
    };
    const ops = buildCanvasOperations(base, { ...base, nodes });
    const remote = applyCanvasOperationsToProject(base, JSON.parse(JSON.stringify(ops)), 2);
    const read = mergeRemoteCanvasSnapshot([base], [remote]).merged[0]!.nodes[0]!;
    expect(read.metadata?.generationFailure).toEqual(failure);
    expect(canRetryGeneration({ ...read, metadata: { ...read.metadata, prompt: "bad prompt" } })).toBe(false);
    expect(canRetryGeneration({ ...read, metadata: { ...read.metadata, prompt: "new prompt" } })).toBe(true);
});

test("批次部分/全部失败只重试失败子项，审核未改提示词子项被排除", async () => {
    const fingerprint = generationPromptFingerprint("bad");
    const partial = [
        image("root", { isBatchRoot: true, batchChildIds: ["a", "b", "c", "d"], status: "error" }),
        image("a", { batchRootId: "root", status: "error", taskId: "a", prompt: "ok" }),
        image("b", { batchRootId: "root", status: "success", taskId: "b" }),
        image("c", { batchRootId: "root", status: "error", taskId: "c", prompt: "bad", generationFailure: { code: "content_filtered", retryable: false, promptFingerprint: fingerprint } }),
        image("d", { batchRootId: "root", status: "loading", taskId: "d" }),
        image("other", { batchRootId: "other", status: "error", taskId: "e" }),
    ];
    expect(summarizeBatch(partial[0], partial).retryable.map((item) => item.id)).toEqual(["a"]);
    partial[3] = { ...partial[3], metadata: { ...partial[3].metadata, prompt: "changed" } };
    expect(summarizeBatch(partial[0], partial).retryable.map((item) => item.id)).toEqual(["a", "c"]);

    const allFailed = [
        image("all", { isBatchRoot: true, batchChildIds: ["x", "y"], status: "error" }),
        image("x", { batchRootId: "all", status: "error", taskId: "x" }),
        image("y", { batchRootId: "all", status: "error", taskId: "y" }),
    ];
    const submit = vi.fn(async (_node: CanvasNodeData) => {});
    const inspect = vi.fn(async (_id: string) => ({ status: "failed", taskFacts: { canRetry: true } }));
    await retryGeneration(allFailed[0], { nodes: () => allFailed, inspect, recover: vi.fn(), patch: vi.fn(), submit });
    expect(inspect).toHaveBeenCalledTimes(2);
    expect(submit).toHaveBeenCalledTimes(2);
    expect(submit.mock.calls.map(([node]) => node.id).sort()).toEqual(["x", "y"]);

    const blocked = image("blocked", { status: "error", taskId: "t", prompt: "bad", generationFailure: { code: "content_filtered", retryable: false, promptFingerprint: fingerprint } });
    const blockedInspect = vi.fn();
    await retryGeneration(blocked, { nodes: () => [blocked], inspect: blockedInspect, recover: vi.fn(), patch: vi.fn(), submit: vi.fn() });
    expect(blockedInspect).not.toHaveBeenCalled();

    const allowed = { ...blocked, metadata: { ...blocked.metadata, prompt: "changed" } };
    const changedInspect = vi.fn(async (_id: string) => ({ status: "failed", taskFacts: { code: "content_filtered", canRetry: true } }));
    const changedSubmit = vi.fn(async (_node: CanvasNodeData) => {});
    await retryGeneration(allowed, { nodes: () => [allowed], inspect: changedInspect, recover: vi.fn(), patch: vi.fn(), submit: changedSubmit });
    expect(changedInspect).toHaveBeenCalledWith("t");
    expect(changedSubmit).toHaveBeenCalledWith(allowed);
});

test("主动重算与失败重试准入分离并共用执行器；只按真实回执返回提交/恢复/跳过/失败", async () => {
    const success = image("ok", { status: "success", content: "resource:ok", storageKey: "resource:ok", prompt: "重新生成", model: "m", channelId: "ch" });
    expect(generationRunAdmission(success, "retry")).toMatchObject({ allowed: false });
    expect(generationRunAdmission(success, "recompute")).toEqual({ allowed: true });
    expect(generationRunAdmission({ ...success, metadata: { ...success.metadata, locked: true } }, "recompute")).toMatchObject({ allowed: false, reason: expect.stringContaining("锁定") });
    const video = { id: "v", title: "v", type: CanvasNodeType.Video, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { status: "success" as const, storageKey: "resource:v", model: "m" } };
    expect(generationRunAdmission(video, "recompute")).toMatchObject({ allowed: false, reason: "缺少提示词，待补充后报价" });

    const skipped = await retryGeneration(success, { nodes: () => [success], inspect: vi.fn(), recover: vi.fn(), patch: vi.fn(), submit: vi.fn() });
    expect(skipped).toEqual([{ nodeId: "ok", intent: "retry", status: "skipped", reason: "仅失败或已停止的任务可重试" }]);

    const submit = vi.fn(async (node: CanvasNodeData) => ({ status: "submitted" as const, taskId: `task-${node.id}` }));
    const submitted = await retryGeneration(success, { nodes: () => [success], inspect: vi.fn(), recover: vi.fn(), patch: vi.fn(), submit }, { intent: "recompute" });
    expect(submit).toHaveBeenCalledOnce();
    expect(submit).toHaveBeenCalledWith(success);
    expect(submitted).toEqual([{ nodeId: "ok", intent: "recompute", status: "submitted", taskId: "task-ok" }]);

    const failed = image("err", { status: "error", taskId: "server-task", prompt: "p" });
    const recoverResult = await retryGeneration(failed, {
        nodes: () => [failed],
        inspect: async () => ({ status: "failed", canRecoverMedia: true }),
        recover: vi.fn(async () => undefined),
        patch: vi.fn(),
        submit: vi.fn(),
    });
    expect(recoverResult).toEqual([{ nodeId: "err", intent: "retry", status: "recovered", taskId: "server-task" }]);

    const failedSubmit = await retryGeneration(success, {
        nodes: () => [success],
        inspect: vi.fn(),
        recover: vi.fn(),
        patch: vi.fn(),
        submit: async () => ({ status: "failed", reason: "模型额度不足" }),
    }, { intent: "recompute" });
    expect(failedSubmit).toEqual([{ nodeId: "ok", intent: "recompute", status: "failed", reason: "模型额度不足" }]);
});

test("buildGenerationConfig 统一裁决视频样片模式：节点显式 videoDraft=false 绝不继承全局 draft", () => {
    const globalDraftConfig: AiConfig = {
        ...defaultConfig,
        model: "seedance-2.5",
        videoModel: "seedance-2.5",
        videoChannelId: "ch-v",
        activeChannelId: "ch-v",
        videoMode: "draft",
        publicChannels: [
            {
                id: "ch-v",
                models: ["seedance-2.5"],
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
                ],
            },
        ],
    };
    const videoNode = (metadata: CanvasNodeMetadata): CanvasNodeData => ({
        id: "vid-cfg",
        title: "视频",
        type: CanvasNodeType.Video,
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata,
    });

    // 全局为 draft 时，节点显式关样片（无 mode 或残留 mode: "draft"）都不得继承全局 draft
    expect(buildGenerationConfig(globalDraftConfig, videoNode({ videoDraft: false }), "video").videoMode).toBe("");
    expect(buildGenerationConfig(globalDraftConfig, videoNode({ videoDraft: false, mode: "draft" }), "video").videoMode).toBe("");
    // 节点显式关样片且指定合法非 draft 模式时保留该模式
    expect(buildGenerationConfig(globalDraftConfig, videoNode({ videoDraft: false, mode: "image_to_video" }), "video").videoMode).toBe("image_to_video");
    // 全局非 draft 且节点显式关样片时可继承全局非 draft 模式
    expect(buildGenerationConfig({ ...globalDraftConfig, videoMode: "image_to_video" }, videoNode({ videoDraft: false }), "video").videoMode).toBe("image_to_video");
    // 节点显式开样片时优先为 draft
    expect(buildGenerationConfig({ ...globalDraftConfig, videoMode: "" }, videoNode({ videoDraft: true }), "video").videoMode).toBe("draft");
    // 未显式声明 videoDraft 时沿用原回落顺序
    expect(buildGenerationConfig(globalDraftConfig, videoNode({}), "video").videoMode).toBe("draft");
});

test("buildGenerationConfig 完整读回画布视频节点与配置节点的 meta.fpsBand 并按需回落全局 fpsBand", () => {
    const enhanceGlobalConfig: AiConfig = {
        ...defaultConfig,
        model: "video-enhance-pro",
        videoModel: "video-enhance-pro",
        videoChannelId: "ch-enh",
        activeChannelId: "ch-enh",
        fpsBand: "30",
        publicChannels: [
            {
                id: "ch-enh",
                models: ["video-enhance-pro"],
                modelCosts: [
                    {
                        model: "video-enhance-pro",
                        capability: "video",
                        protocol: "volcengine-mediakit-enhance-video",
                        capabilityConfig: {
                            version: 1,
                            video: {
                                operations: ["enhance"],
                                defaultOperation: "enhance",
                                resolutions: ["1080p", "4k"],
                                defaultResolution: "1080p",
                                processing: { fpsPolicy: "user_select", fpsOptions: [24, 30, 60], maxSourceSeconds: 180 },
                            },
                        },
                    },
                ],
            },
        ],
    };
    const videoNode: CanvasNodeData = {
        id: "vid-fps",
        title: "增强视频",
        type: CanvasNodeType.Video,
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata: { model: "video-enhance-pro", channelId: "ch-enh", mode: "enhance", fpsBand: "24" },
    };
    const configNode = createCanvasNode(CanvasNodeType.Config, { x: 0, y: 0 }, {
        generationMode: "video",
        model: "video-enhance-pro",
        channelId: "ch-enh",
        fpsBand: "60",
    });

    // 节点显式 fpsBand 优先于全局 fpsBand，经 resolvedMediaConfig 后不丢失
    expect(buildGenerationConfig(enhanceGlobalConfig, videoNode, "video").fpsBand).toBe("24");
    expect(buildGenerationConfig(enhanceGlobalConfig, configNode, "video").fpsBand).toBe("60");

    // 节点未设置 fpsBand 时回落全局 fpsBand
    expect(buildGenerationConfig(enhanceGlobalConfig, { ...videoNode, metadata: { model: "video-enhance-pro", channelId: "ch-enh" } }, "video").fpsBand).toBe("30");
    // 节点与全局均未设置时不伪造默认帧率
    expect(buildGenerationConfig({ ...enhanceGlobalConfig, fpsBand: undefined }, { ...videoNode, metadata: { model: "video-enhance-pro", channelId: "ch-enh" } }, "video").fpsBand).toBeUndefined();
});
