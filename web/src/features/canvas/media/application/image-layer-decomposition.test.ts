import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    createImageLayerDecompositionService,
    type ImageLayerDecompositionPorts,
    type ImageLayerMaterializedImage,
} from "./image-layer-decomposition";
import {
    buildImageToolsConfig,
    LAYER_DEDICATED_MODEL,
    PLAIN_IMAGE_MODEL,
    PLAIN_TEXT_MODEL,
    VISION_TEXT_MODEL,
} from "../domain/image-tools-test-fixture";

function imageNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "source",
        type: CanvasNodeType.Image,
        title: "原图",
        position: { x: 0, y: 0 },
        width: 320,
        height: 240,
        metadata: { content: "https://cdn.example/source.png", storageKey: "resource:source", naturalWidth: 1024, naturalHeight: 768, ...metadata },
    };
}

function planText(overrides: Record<string, unknown> = {}) {
    return JSON.stringify({
        canPlan: true,
        layout: "composition",
        reasoning: { structure: "产品海报", editingGoal: "分离主体", strategy: "背景修补" },
        layers: [
            { name: "背景", description: "完整底板", kind: "background", generation: { prompt: "移除主体并补全底板", background: "opaque" }, editUnit: "group", removeFromBackground: false },
            { name: "主体", description: "中央产品", kind: "object", generation: { prompt: "仅保留主体轮廓", background: "transparent" }, editUnit: "object", removeFromBackground: true, bbox: [200, 100, 800, 900] },
        ],
        ...overrides,
    });
}

function layeredPlanText() {
    return JSON.stringify({
        canPlan: true,
        layout: "composition",
        reasoning: { structure: "产品海报", editingGoal: "分离背景与主体", strategy: "底板修补 + 原像素提取" },
        layers: [
            { name: "背景", description: "完整底板", kind: "background", generation: { prompt: "移除主体并补全底板", background: "opaque" }, editUnit: "group", removeFromBackground: false },
            {
                name: "主体",
                description: "中央产品",
                kind: "object",
                generation: { prompt: "仅保留主体", background: "transparent" },
                editUnit: "object",
                removeFromBackground: true,
                bbox: [200, 100, 800, 900],
                extraction: { method: "source-region", shape: "rect" },
            },
        ],
    });
}

function materializedImage(index: number, overrides: Partial<ImageLayerMaterializedImage> = {}): ImageLayerMaterializedImage {
    return {
        url: `https://cdn.example/layer-${index}.png`,
        storageKey: `resource:layer-${index}`,
        width: 1024,
        height: 768,
        bytes: 100 + index,
        mimeType: "image/png",
        assetId: `asset-${index}`,
        raster: { nonempty: true, transparent: index > 0, width: 1024, height: 768 },
        ...overrides,
    };
}

function fixture(overrides: Partial<ImageLayerDecompositionPorts> = {}) {
    let latest: CanvasNodeData | undefined = imageNode();
    let sequence = 0;
    const ports: ImageLayerDecompositionPorts = {
        readCurrentNode: vi.fn(() => latest),
        inspectSource: vi.fn(async () => ({ width: 1024, height: 768 })),
        plan: vi.fn(async (input) => {
            input.onTaskCreated?.("plan-task-1");
            return { text: planText(), taskId: "plan-task-1", model: VISION_TEXT_MODEL };
        }),
        submitTask: vi.fn(async (input) => {
            input.onTaskCreated?.("task-1");
            input.onProgress?.({ stage: "extract", percent: 60, detail: "正在拆分图层..." });
            return { status: "succeeded" as const, taskId: "task-1", resultJson: "{}", outputs: [] };
        }),
        materialize: vi.fn(async () => [materializedImage(0), materializedImage(1)]),
        materializeLocal: vi.fn(async () => materializedImage(1, { url: "https://cdn.example/local-1.png", storageKey: "resource:local-1", assetId: undefined })),
        commitDerived: vi.fn(() => true),
        newTaskId: vi.fn(() => `root-${++sequence}`),
        ...overrides,
    };
    return {
        ports,
        service: createImageLayerDecompositionService(ports),
        config: buildImageToolsConfig(),
        setLatest: (node: CanvasNodeData | undefined) => {
            latest = node;
        },
    };
}

function payload(overrides: Partial<Parameters<ReturnType<typeof createImageLayerDecompositionService>["run"]>[1]> = {}) {
    return {
        prompt: "拆分背景与主体",
        plannerModel: VISION_TEXT_MODEL,
        regions: [] as Array<[number, number, number, number]>,
        generationConfig: { model: LAYER_DEDICATED_MODEL },
        ...overrides,
    };
}

test("原生拆层链路：普通 canvas_text 规划后直接提交单个普通 canvas_image 任务并原子写入画布", async () => {
    const ctx = fixture();
    const progress: Array<{ stage?: string; percent?: number; detail?: string }> = [];
    const created: string[] = [];
    const planningTaskIds: string[] = [];
    const result = await ctx.service.run(imageNode(), payload({ regions: [[10, 20, 500, 600]] }), ctx.config, {
        signal: new AbortController().signal,
        onProgress: (item) => progress.push(item),
        onNodeCreated: (id) => created.push(id),
        onPlanningTaskCreated: (id) => planningTaskIds.push(id),
    });

    expect(planningTaskIds).toEqual(["plan-task-1"]);
    expect(ctx.ports.inspectSource).toHaveBeenCalledOnce();
    expect(ctx.ports.plan).toHaveBeenCalledWith(
        expect.objectContaining({
            plannerModel: VISION_TEXT_MODEL,
            prompt: expect.stringContaining("区域1 <bbox>10 20 500 600</bbox>"),
            canvas: { width: 1024, height: 768 },
            clientTaskId: "layer-plan-root-1",
        }),
    );

    const submitInput = vi.mocked(ctx.ports.submitTask).mock.calls[0][0];
    expect(submitInput.config).toMatchObject({ model: LAYER_DEDICATED_MODEL, imageModel: LAYER_DEDICATED_MODEL, count: "1", imageChannelId: "ch" });
    expect(submitInput.taskPrompt).toContain("按以下独立图层规划拆分参考图片");
    expect(submitInput.taskPrompt).toContain("拆分背景与主体");
    expect(submitInput.layerCount).toBe(2);
    expect(submitInput.clientTaskId).toBe("layer-native-plan-task-1");
    expect(submitInput).not.toHaveProperty("executionPlan");

    expect(ctx.ports.materialize).toHaveBeenCalledWith(expect.objectContaining({ taskId: "task-1", prompt: submitInput.taskPrompt }));
    expect(progress[0]).toMatchObject({ stage: "planning" });
    expect(progress.some((item) => item.stage === "extract" && (item.percent || 0) >= 60)).toBe(true);
    expect(progress.at(-1)).toMatchObject({ percent: 100 });
    expect(created).toEqual(["root-1"]);
    expect(ctx.ports.commitDerived).toHaveBeenCalledOnce();

    const [committedSource, children, edges] = vi.mocked(ctx.ports.commitDerived).mock.calls[0];
    expect(committedSource.id).toBe("source");
    expect(children.map((node) => node.id)).toEqual(["root-1", "root-1:layer:0", "root-1:layer:1"]);
    expect(edges).toEqual([
        { fromId: "source", toId: "root-1" },
        { fromId: "root-1", toId: "root-1:layer:0" },
        { fromId: "root-1", toId: "root-1:layer:1" },
    ]);
    expect(children[0].metadata).toMatchObject({
        status: "success",
        isBatchRoot: true,
        batchChildIds: ["root-1:layer:0", "root-1:layer:1"],
        layerDecomposition: { sourceNodeId: "source", canvas: { width: 1024, height: 768 } },
        imageLayerWorkflow: { sourceNodeId: "source", stage: "extract", total: 2, plannerModel: VISION_TEXT_MODEL, planningTaskId: "plan-task-1" },
        imageLayerGroup: { width: 1024, height: 768, layers: [{ nodeId: "root-1:layer:0" }, { nodeId: "root-1:layer:1" }] },
    });
    expect(result.rootId).toBe("root-1");
    expect(result.layerIds).toEqual(["root-1:layer:0", "root-1:layer:1"]);
    expect(result.incomplete).toBeUndefined();
});

test("能力/参数/来源校验失败不规划、不提交任务、不写画布", async () => {
    const ctx = fixture();
    await expect(ctx.service.run(imageNode(), payload({ plannerModel: PLAIN_TEXT_MODEL }), ctx.config, { signal: new AbortController().signal })).rejects.toThrow("识图");
    await expect(ctx.service.run(imageNode(), payload({ generationConfig: { model: PLAIN_TEXT_MODEL } }), ctx.config, { signal: new AbortController().signal })).rejects.toThrow("支持图层拆分");
    await expect(ctx.service.run(imageNode(), payload({ prompt: " " }), ctx.config, { signal: new AbortController().signal })).rejects.toThrow("请填写拆层要求");
    await expect(ctx.service.run(imageNode(), payload({ regions: [[0, 0, 1, 1]] }), ctx.config, { signal: new AbortController().signal })).rejects.toThrow("框选区域坐标无效");
    expect(ctx.ports.plan).not.toHaveBeenCalled();
    expect(ctx.ports.submitTask).not.toHaveBeenCalled();
    expect(ctx.ports.commitDerived).not.toHaveBeenCalled();

    const locked = fixture();
    locked.setLatest(imageNode({ locked: true }));
    await expect(locked.service.run(imageNode(), payload(), locked.config, { signal: new AbortController().signal })).rejects.toThrow("锁定");
    expect(locked.ports.inspectSource).not.toHaveBeenCalled();

    const empty = fixture();
    empty.setLatest(imageNode({ content: "", storageKey: "" }));
    await expect(empty.service.run(imageNode({ content: "", storageKey: "" }), payload(), empty.config, { signal: new AbortController().signal })).rejects.toThrow("没有可用原件");

    const changed = fixture();
    changed.setLatest(imageNode({ content: "https://cdn.example/other.png" }));
    await expect(changed.service.run(imageNode(), payload(), changed.config, { signal: new AbortController().signal })).rejects.toThrow("原图已变化");
    expect(changed.ports.plan).not.toHaveBeenCalled();
});

test("规划失败、任务失败或取消、物化失败均不写入图层结果", async () => {
    const invalidPlan = fixture({ plan: vi.fn(async () => ({ text: "不是 JSON", taskId: "p" })) });
    await expect(invalidPlan.service.run(imageNode(), payload(), invalidPlan.config, { signal: new AbortController().signal })).rejects.toThrow("JSON");
    expect(invalidPlan.ports.submitTask).not.toHaveBeenCalled();
    expect(invalidPlan.ports.commitDerived).not.toHaveBeenCalled();

    const cannotPlan = fixture({ plan: vi.fn(async () => ({ text: JSON.stringify({ canPlan: false, reason: "图片不可读" }), taskId: "p" })) });
    await expect(cannotPlan.service.run(imageNode(), payload(), cannotPlan.config, { signal: new AbortController().signal })).rejects.toThrow("图片不可读");
    expect(cannotPlan.ports.commitDerived).not.toHaveBeenCalled();

    const failed = fixture({ submitTask: vi.fn(async () => ({ status: "failed" as const, taskId: "task-1", detail: "上游失败" })) });
    await expect(failed.service.run(imageNode(), payload(), failed.config, { signal: new AbortController().signal })).rejects.toThrow("上游失败");
    expect(failed.ports.materialize).not.toHaveBeenCalled();
    expect(failed.ports.commitDerived).not.toHaveBeenCalled();

    const stopped = fixture({ submitTask: vi.fn(async () => ({ status: "stopped" as const, taskId: "task-1" })) });
    await expect(stopped.service.run(imageNode(), payload(), stopped.config, { signal: new AbortController().signal })).rejects.toHaveProperty("name", "AbortError");
    expect(stopped.ports.commitDerived).not.toHaveBeenCalled();

    const controller = new AbortController();
    const cancelled = fixture({
        submitTask: vi.fn(async (input) => {
            controller.abort(new DOMException("已取消", "AbortError"));
            input.signal.throwIfAborted();
            return { status: "succeeded" as const, taskId: "task-1" };
        }),
    });
    await expect(cancelled.service.run(imageNode(), payload(), cancelled.config, { signal: controller.signal })).rejects.toHaveProperty("name", "AbortError");
    expect(cancelled.ports.commitDerived).not.toHaveBeenCalled();

    const noImages = fixture({ materialize: vi.fn(async () => []) });
    await expect(noImages.service.run(imageNode(), payload(), noImages.config, { signal: new AbortController().signal })).rejects.toThrow("没有返回图片");
    expect(noImages.ports.commitDerived).not.toHaveBeenCalled();
});

test("任务等待期间原件变更或锁定禁止回写，提交派生失败不伪造成功", async () => {
    const changed = fixture();
    vi.mocked(changed.ports.submitTask).mockImplementation(async () => {
        changed.setLatest(imageNode({ content: "https://cdn.example/replaced.png" }));
        return { status: "succeeded", taskId: "task-1" };
    });
    await expect(changed.service.run(imageNode(), payload(), changed.config, { signal: new AbortController().signal })).rejects.toThrow("原图已变化");
    expect(changed.ports.commitDerived).not.toHaveBeenCalled();

    const locked = fixture();
    vi.mocked(locked.ports.plan).mockImplementation(async () => {
        locked.setLatest(imageNode({ locked: true }));
        return { text: planText(), taskId: "plan-task-1" };
    });
    await expect(locked.service.run(imageNode(), payload(), locked.config, { signal: new AbortController().signal })).rejects.toThrow("锁定");
    expect(locked.ports.submitTask).not.toHaveBeenCalled();
    expect(locked.ports.commitDerived).not.toHaveBeenCalled();

    const writeRejected = fixture({ commitDerived: vi.fn(() => false) });
    await expect(writeRejected.service.run(imageNode(), payload(), writeRejected.config, { signal: new AbortController().signal })).rejects.toThrow("无法写入");
});

test("部分无效图层按失败层记录并标记 incomplete，全部失败时不提交", async () => {
    const partial = fixture({
        materialize: vi.fn(async () => [materializedImage(0), materializedImage(1, { raster: { nonempty: false, transparent: true } })]),
    });
    const result = await partial.service.run(imageNode(), payload(), partial.config, { signal: new AbortController().signal });
    expect(result.incomplete).toEqual({ completed: 1, total: 2, failed: 1, missingBackground: false });
    expect(result.layerIds).toEqual(["root-1:layer:0"]);
    const children = vi.mocked(partial.ports.commitDerived).mock.calls[0][1];
    expect(children[2].metadata).toMatchObject({ status: "error", errorDetails: "提取结果是完全透明的空图层", batchRootId: "root-1" });

    const invalid = fixture({
        materialize: vi.fn(async () => [
            materializedImage(0, { raster: { nonempty: false, transparent: true } }),
            materializedImage(1, { raster: { nonempty: false, transparent: true } }),
        ]),
    });
    await expect(invalid.service.run(imageNode(), payload(), invalid.config, { signal: new AbortController().signal })).rejects.toThrow("没有已验收的图层");
    expect(invalid.ports.commitDerived).not.toHaveBeenCalled();
});

test("并发重复提交被拒绝，结束后允许再次执行", async () => {
    let release!: () => void;
    const pending = new Promise<void>((resolve) => {
        release = resolve;
    });
    const ctx = fixture();
    vi.mocked(ctx.ports.submitTask).mockImplementation(async () => {
        await pending;
        return { status: "succeeded", taskId: "task-1", resultJson: "{}", outputs: [] };
    });
    const first = ctx.service.run(imageNode(), payload(), ctx.config, { signal: new AbortController().signal });
    await vi.waitFor(() => expect(ctx.ports.submitTask).toHaveBeenCalledTimes(1));
    await expect(ctx.service.run(imageNode(), payload(), ctx.config, { signal: new AbortController().signal })).rejects.toThrow("已有图层拆分任务正在执行");
    release();
    await expect(first).resolves.toMatchObject({ rootId: "root-1" });
    vi.mocked(ctx.ports.submitTask).mockImplementation(async () => ({ status: "succeeded", taskId: "task-2", resultJson: "{}", outputs: [] }));
    await expect(ctx.service.run(imageNode(), payload(), ctx.config, { signal: new AbortController().signal })).resolves.toMatchObject({ rootId: "root-2" });
});

test("通用参考图模型分流执行：source-region 前端零成本裁切，generate 携带稳定幂等 clientTaskId 直交普通任务", async () => {
    const ctx = fixture({ plan: vi.fn(async () => ({ text: layeredPlanText(), taskId: "plan-task-1" })) });
    const result = await ctx.service.run(imageNode(), payload({ generationConfig: { model: PLAIN_IMAGE_MODEL } }), ctx.config, {
        signal: new AbortController().signal,
    });
    expect(ctx.ports.plan).toHaveBeenCalledOnce();
    expect(ctx.ports.submitTask).toHaveBeenCalledOnce();
    const submit = vi.mocked(ctx.ports.submitTask).mock.calls[0][0];
    expect(submit.layerCount).toBe(1);
    expect(submit.clientTaskId).toBe("layer-gen-plan-task-1-0");
    expect(submit.config).toMatchObject({ model: PLAIN_IMAGE_MODEL, count: "1", transparentBackground: "false" });
    expect(submit.taskPrompt).toContain("alpha=255");
    expect(submit.taskPrompt).toContain("移除主体并补全底板");

    expect(ctx.ports.materializeLocal).toHaveBeenCalledOnce();
    expect(vi.mocked(ctx.ports.materializeLocal).mock.calls[0][0].extraction).toEqual({
        method: "source-region",
        region: { bbox: [200, 100, 800, 900], shape: "rect" },
    });
    expect(ctx.ports.commitDerived).toHaveBeenCalledOnce();
    const [, children] = vi.mocked(ctx.ports.commitDerived).mock.calls[0];
    expect(children[1].metadata).toMatchObject({ status: "success", taskId: "task-1", content: "https://cdn.example/layer-0.png" });
    expect(children[2].metadata).toMatchObject({ status: "success", content: "https://cdn.example/local-1.png", storageKey: "resource:local-1" });
    expect(result.incomplete).toBeUndefined();
    expect(result.images).toHaveLength(2);
});

test("五层海报通用模型拆分：两层原像素零成本提取 + 三层携带稳定 clientTaskId 生成，单层失败保留其他成功层", async () => {
    const fiveLayerPlan = JSON.stringify({
        canPlan: true,
        layout: "composition",
        reasoning: { structure: "五层海报", editingGoal: "拆出标记、文字与主体", strategy: "两层原像素 + 三层生成" },
        layers: [
            { name: "背景", description: "完整底板", kind: "background", generation: { prompt: "移除主体并补全底板", background: "opaque" }, editUnit: "group", removeFromBackground: false },
            { name: "标志", description: "左上标志", kind: "object", generation: { prompt: "标志透明层", background: "transparent" }, editUnit: "object", removeFromBackground: true, bbox: [100, 100, 300, 250], extraction: { method: "source-region", shape: "rect" } },
            { name: "文字", description: "底部文字", kind: "object", generation: { prompt: "文字透明层", background: "transparent" }, editUnit: "text", removeFromBackground: true, bbox: [100, 700, 900, 900], extraction: { method: "source-region", shape: "rect" } },
            { name: "主体", description: "中央主体", kind: "object", generation: { prompt: "仅保留主体轮廓", background: "transparent" }, editUnit: "object", removeFromBackground: true, bbox: [300, 250, 700, 800] },
            { name: "装饰", description: "右侧装饰", kind: "object", generation: { prompt: "仅保留装饰元素", background: "transparent" }, editUnit: "decoration", removeFromBackground: true, bbox: [700, 300, 900, 700] },
        ],
    });
    let generateCalls = 0;
    const ctx = fixture({
        plan: vi.fn(async () => ({ text: fiveLayerPlan, taskId: "plan-task-5" })),
        submitTask: vi.fn(async () => {
            generateCalls++;
            if (generateCalls === 3) return { status: "failed" as const, taskId: "task-deco-failed", detail: "装饰层上游失败" };
            return { status: "succeeded" as const, taskId: `task-gen-${generateCalls}`, resultJson: "{}", outputs: [] };
        }),
        materialize: vi.fn(async (input) => [materializedImage(/仅保留/.test(input.prompt) ? 1 : 0)]),
    });
    const result = await ctx.service.run(imageNode(), payload({ generationConfig: { model: PLAIN_IMAGE_MODEL } }), ctx.config, {
        signal: new AbortController().signal,
    });
    expect(ctx.ports.plan).toHaveBeenCalledOnce();
    expect(ctx.ports.submitTask).toHaveBeenCalledTimes(3);
    expect(ctx.ports.materializeLocal).toHaveBeenCalledTimes(2);
    expect(vi.mocked(ctx.ports.submitTask).mock.calls.map((call) => call[0].clientTaskId)).toEqual([
        "layer-gen-plan-task-5-0",
        "layer-gen-plan-task-5-3",
        "layer-gen-plan-task-5-4",
    ]);
    expect(result.incomplete).toMatchObject({ completed: 4, total: 5, failed: 1 });
    expect(result.layerIds).toHaveLength(4);
});

test("通用模型不支持透明背景时自动追加去背景任务，无可用去背景模型时明确报错", async () => {
    const base = buildImageToolsConfig();
    const noTransparentPlain = base.publicChannels[0].modelCosts!.map((item) => {
        if (item.model !== PLAIN_IMAGE_MODEL) return item;
        const capability = item.capabilityConfig as { image: Record<string, unknown> };
        return { ...item, capabilityConfig: { ...item.capabilityConfig, image: { ...capability.image, transparentBackground: { supported: false, default: false } } } };
    });
    const twoGeneratePlan = JSON.stringify({
        canPlan: true,
        layout: "composition",
        reasoning: { structure: "两层海报", editingGoal: "背景+主体", strategy: "逐层生成" },
        layers: [
            { name: "背景", description: "底板", kind: "background", generation: { prompt: "移除主体并补全底板", background: "opaque" }, editUnit: "group", removeFromBackground: false },
            { name: "主体", description: "中央主体", kind: "object", generation: { prompt: "仅保留主体轮廓", background: "transparent" }, editUnit: "object", removeFromBackground: true, bbox: [200, 100, 800, 900] },
        ],
    });

    // 目录中完全没有支持透明输出的模型时明确报错。
    const noRemovalConfig = buildImageToolsConfig({
        imageModels: [PLAIN_IMAGE_MODEL],
        publicChannels: [
            {
                ...base.publicChannels[0],
                models: [VISION_TEXT_MODEL, PLAIN_IMAGE_MODEL],
                modelCosts: noTransparentPlain.filter((item) => item.model === VISION_TEXT_MODEL || item.model === PLAIN_IMAGE_MODEL),
            },
        ],
    });
    const blocked = fixture({ plan: vi.fn(async () => ({ text: twoGeneratePlan, taskId: "plan-task-no-rmbg" })) });
    await expect(
        blocked.service.run(imageNode(), payload({ generationConfig: { model: PLAIN_IMAGE_MODEL } }), noRemovalConfig, { signal: new AbortController().signal }),
    ).rejects.toThrow(/不支持透明背景输出/);
    expect(blocked.ports.submitTask).not.toHaveBeenCalled();

    // 目录中有支持透明输出的模型时自动衔接去背景，且携带稳定 clientTaskId。
    const withRemovalConfig = buildImageToolsConfig({ publicChannels: [{ ...base.publicChannels[0], modelCosts: noTransparentPlain }] });
    const ctx = fixture({
        plan: vi.fn(async () => ({ text: twoGeneratePlan, taskId: "plan-task-post" })),
        submitTask: vi.fn(async () => ({ status: "succeeded" as const, taskId: "task-post", resultJson: "{}", outputs: [] })),
        materialize: vi.fn(async (input) => [
            materializedImage(/移除图片背景/.test(input.prompt) ? 1 : 0, {
                raster: { nonempty: true, transparent: /移除图片背景/.test(input.prompt), width: 1024, height: 768 },
            }),
        ]),
    });
    const result = await ctx.service.run(imageNode(), payload({ generationConfig: { model: PLAIN_IMAGE_MODEL } }), withRemovalConfig, {
        signal: new AbortController().signal,
    });
    const calls = vi.mocked(ctx.ports.submitTask).mock.calls.map((call) => call[0]);
    expect(calls).toHaveLength(3);
    expect(calls[0]).toMatchObject({ clientTaskId: "layer-gen-plan-task-post-0", config: expect.objectContaining({ model: PLAIN_IMAGE_MODEL, transparentBackground: "false" }) });
    expect(calls[1]).toMatchObject({ clientTaskId: "layer-gen-plan-task-post-1", config: expect.objectContaining({ model: PLAIN_IMAGE_MODEL, transparentBackground: "false" }) });
    expect(calls[2]).toMatchObject({
        clientTaskId: "layer-rmbg-plan-task-post-1",
        config: expect.objectContaining({ model: LAYER_DEDICATED_MODEL, transparentBackground: "true" }),
        reference: { url: "https://cdn.example/layer-0.png", storageKey: "resource:layer-0", mimeType: "image/png", title: "主体 前景" },
    });
    expect(calls[2].taskPrompt).toContain("移除图片背景");
    expect(result.incomplete).toBeUndefined();
    expect(result.layerIds).toHaveLength(2);
});
