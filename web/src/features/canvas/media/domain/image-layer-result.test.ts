import { expect, test } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { parseImageLayerPlan } from "./image-layer-plan";
import {
    buildImageLayerResultGroup,
    buildImageLayerTaskMetadata,
    imageLayerDecompositionSourceIdentity,
    reconcileImageLayerGroup,
    type ImageLayerResultEntry,
    type ReconcileImageLayerGroupResult,
} from "./image-layer-result";
import { buildImageToolsConfig, LAYER_DEDICATED_MODEL } from "./image-tools-test-fixture";

const source: CanvasNodeData = {
    id: "source",
    type: CanvasNodeType.Image,
    title: "源图",
    position: { x: 100, y: 100 },
    width: 200,
    height: 150,
    metadata: { content: "https://cdn.example/source.png", storageKey: "resource:source", locked: false },
};

function plan() {
    return parseImageLayerPlan(
        JSON.stringify({
            canPlan: true,
            layers: [
                { name: "背景", description: "完整底板", kind: "background", generation: { prompt: "移除主体并补全背景", background: "opaque" } },
                { name: "主体", description: "中央物体", kind: "object", generation: { prompt: "仅保留主体轮廓", background: "transparent" }, removeFromBackground: true },
            ],
        }),
    );
}

function image(index: number, overrides: Record<string, unknown> = {}) {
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

test("任务元数据构造 GenerationSpec、layerDecomposition、流程图与层计划请求", () => {
    const config = buildImageToolsConfig();
    const metadata = buildImageLayerTaskMetadata({
        sourceNodeId: "source",
        prompt: "拆分图层",
        config: { ...config, model: LAYER_DEDICATED_MODEL, imageModel: LAYER_DEDICATED_MODEL, count: "1" },
        canvas: { width: 1024, height: 768 },
        startedAt: "2026-12-22T00:00:00.000Z",
        plannerModel: "vision-text",
        planningTaskId: "plan-task-1",
        total: 2,
        plan: plan(),
        requestNodeIds: ["root:layer:0", "root:layer:1"],
    });
    expect(metadata.generationSpec).toMatchObject({ mode: "image", prompt: "拆分图层", modelSelection: { kind: "channel", channelId: "ch", modelKey: LAYER_DEDICATED_MODEL } });
    expect(metadata.layerDecomposition).toEqual({ sourceNodeId: "source", canvas: { width: 1024, height: 768 } });
    expect(metadata.imageLayerWorkflow).toEqual({
        sourceNodeId: "source",
        startedAt: "2026-12-22T00:00:00.000Z",
        stage: "extract",
        total: 2,
        plannerModel: "vision-text",
        planningTaskId: "plan-task-1",
    });
    expect(metadata.experimentalLayerPlan?.requests.map((request) => request.nodeId)).toEqual(["root:layer:0", "root:layer:1"]);
    expect(metadata.experimentalLayerPlan?.requests[0].generation).toMatchObject({ background: "opaque" });
});

test("结果组节点一次派生：根节点收纳图层组，子层保留图片、元数据与顺序", () => {
    const config = buildImageToolsConfig();
    const generated = buildImageLayerResultGroup({
        source,
        rootId: "root",
        taskId: "task-1",
        prompt: "拆分图层",
        config: { ...config, model: LAYER_DEDICATED_MODEL, imageModel: LAYER_DEDICATED_MODEL, count: "1" },
        canvas: { width: 1024, height: 768 },
        plan: plan(),
        plannerModel: "vision-text",
        planningTaskId: "plan-task-1",
        startedAt: 1_700_000_000_000,
        entries: [
            { index: 0, status: "success", image: image(0) },
            { index: 1, status: "success", image: image(1), target: "主体：中央物体" },
        ],
    });
    expect(generated.edges).toEqual([
        { fromId: "source", toId: "root" },
        { fromId: "root", toId: "root:layer:0" },
        { fromId: "root", toId: "root:layer:1" },
    ]);
    expect(generated.layerIds).toEqual(["root:layer:0", "root:layer:1"]);
    expect(generated.root.metadata).toMatchObject({
        status: "success",
        isBatchRoot: true,
        batchChildIds: ["root:layer:0", "root:layer:1"],
        generationType: "edit",
        layerDecomposition: { sourceNodeId: "source", canvas: { width: 1024, height: 768 } },
        imageLayerGroup: {
            width: 1024,
            height: 768,
            compositeStatus: "idle",
            layers: [
                { nodeId: "root:layer:0", x: 0, y: 0, visible: true },
                { nodeId: "root:layer:1", x: 0, y: 0, visible: true },
            ],
        },
        imageLayerWorkflow: { sourceNodeId: "source", stage: "extract", total: 2, plannerModel: "vision-text" },
    });
    expect(generated.root.metadata?.generationSpec).toMatchObject({ mode: "image", prompt: "拆分图层" });
    expect(generated.children[0]).toMatchObject({
        id: "root:layer:0",
        type: CanvasNodeType.Image,
        title: "背景",
        metadata: {
            status: "success",
            content: "https://cdn.example/layer-0.png",
            storageKey: "resource:layer-0",
            assetId: "asset-0",
            naturalWidth: 1024,
            naturalHeight: 768,
            batchRootId: "root",
            imageLayer: { groupId: "root", outputIndex: 0, kind: "base" },
        },
    });
    expect(generated.children[1].title).toBe("主体");
    expect(generated.children[1].metadata).toMatchObject({
        status: "success",
        imageLayer: { groupId: "root", outputIndex: 1, kind: "transparent" },
    });
    expect(generated.children[1].metadata?.generationSpec).toMatchObject({ mode: "image", prompt: "仅保留主体轮廓" });
    expect(generated.children[0].position.x).toBeGreaterThan(generated.root.position.x);
});

test("结果组 reconcile 保留失败层身份并标记 incomplete，全部失败时抛错", () => {
    const config = buildImageToolsConfig();
    const failedEntry: ImageLayerResultEntry = { index: 1, status: "error", target: "主体：中央物体", error: "上游失败" };
    const group: ReconcileImageLayerGroupResult = reconcileImageLayerGroup({
        rootId: "root",
        entries: [{ index: 0, status: "success", image: image(0) }, failedEntry],
        canvas: { width: 1024, height: 768 },
        plan: plan(),
    });
    expect(group.incomplete).toEqual({ completed: 1, total: 2, failed: 1, missingBackground: false });
    expect(group.failedLayers).toEqual([expect.objectContaining({ index: 1, nodeId: "root:layer:1", error: "上游失败" })]);
    expect(group.group.layers.map((layer) => layer.nodeId)).toEqual(["root:layer:0"]);
    const generated = buildImageLayerResultGroup({
        source,
        rootId: "root",
        prompt: "拆分图层",
        config,
        canvas: { width: 1024, height: 768 },
        plan: plan(),
        plannerModel: "vision-text",
        startedAt: 1_700_000_000_000,
        entries: [{ index: 0, status: "success", image: image(0) }, failedEntry],
    });
    expect(generated.incomplete).toEqual({ completed: 1, total: 2, failed: 1, missingBackground: false });
    expect(generated.root.metadata?.errorDetails).toContain("1/2");
    expect(generated.children[1].metadata).toMatchObject({ status: "error", errorDetails: "上游失败", batchRootId: "root" });

    const missingBackground = reconcileImageLayerGroup({
        rootId: "root",
        entries: [
            { index: 0, status: "error", error: "背景失败" },
            { index: 1, status: "success", image: image(1) },
        ],
        canvas: { width: 1024, height: 768 },
    }).incomplete;
    expect(missingBackground).toEqual({ completed: 1, total: 2, failed: 1, missingBackground: true });

    expect(() => reconcileImageLayerGroup({ rootId: "root", entries: [{ index: 0, status: "error", error: "失败" }], canvas: { width: 1024, height: 768 } })).toThrow("没有已验收的图层");
    expect(() => reconcileImageLayerGroup({ rootId: "root", entries: [], canvas: { width: 1024, height: 768 } })).toThrow("图层结果为空");
    expect(() =>
        reconcileImageLayerGroup({
            rootId: "root",
            entries: [
                { index: 0, status: "success", image: image(0) },
                { index: 0, status: "success", image: image(1) },
            ],
            canvas: { width: 1024, height: 768 },
        }),
    ).toThrow("索引重复");
});

test("透明空图层、尺寸不一致和缺图地址按失败层恢复，保留其余可用层", () => {
    const reconcile = reconcileImageLayerGroup({
        rootId: "root",
        entries: [
            { index: 0, status: "success", image: image(0) },
            { index: 1, status: "success", image: image(1, { raster: { nonempty: false, transparent: true, width: 1024, height: 768 } }) },
            { index: 2, status: "success", image: image(2, { width: 512, height: 512 }) },
            { index: 3, status: "success", image: image(3, { url: "", storageKey: "" }) },
        ],
        canvas: { width: 1024, height: 768 },
    });
    expect(reconcile.orderedLayers.map((layer) => layer.nodeId)).toEqual(["root:layer:0"]);
    expect(reconcile.failedLayers).toEqual([
        expect.objectContaining({ index: 1, error: "提取结果是完全透明的空图层" }),
        expect.objectContaining({ index: 2, error: expect.stringContaining("图层尺寸不一致") }),
        expect.objectContaining({ index: 3, error: "图层结果缺少图片地址" }),
    ]);
    expect(reconcile.incomplete).toMatchObject({ completed: 1, total: 4, failed: 3 });
    expect(() =>
        reconcileImageLayerGroup({
            rootId: "root",
            entries: [{ index: 0, status: "success", image: image(0, { raster: { nonempty: false } }) }],
            canvas: { width: 1024, height: 768 },
        }),
    ).toThrow("没有已验收的图层");
});

test("已有图层组顺序与可见性在重新归并时保留，新增层按索引追加", () => {
    const previousGroup = {
        width: 1024,
        height: 768,
        compositeStatus: "ready" as const,
        layers: [
            { nodeId: "root:layer:1", x: 0, y: 0, visible: false },
            { nodeId: "root:layer:0", x: 0, y: 0, visible: true },
        ],
    };
    const result = reconcileImageLayerGroup({
        rootId: "root",
        entries: [
            { index: 0, status: "success", image: image(0) },
            { index: 1, status: "success", image: image(1) },
            { index: 2, status: "success", image: image(2) },
        ],
        canvas: { width: 1024, height: 768 },
        previousGroup,
    });
    expect(result.orderedLayers.map((layer) => layer.nodeId)).toEqual(["root:layer:1", "root:layer:0", "root:layer:2"]);
    expect(result.group.layers).toEqual([
        { nodeId: "root:layer:1", x: 0, y: 0, visible: false },
        { nodeId: "root:layer:0", x: 0, y: 0, visible: true },
        { nodeId: "root:layer:2", x: 0, y: 0, visible: true },
    ]);
    expect(result.group.compositeStatus).toBe("idle");
    expect(result.incomplete).toBeUndefined();
    expect(imageLayerDecompositionSourceIdentity(source.metadata)).not.toBe(imageLayerDecompositionSourceIdentity({ ...source.metadata, storageKey: "resource:other" }));
});

test("前景图层缺少透明通道时作为失败层验收，不冒充透明层或背景层", () => {
    const result = reconcileImageLayerGroup({
        rootId: "root",
        entries: [
            { index: 0, status: "success", image: image(0) },
            { index: 1, status: "success", image: image(1, { raster: { nonempty: true, transparent: false, width: 1024, height: 768 } }) },
        ],
        canvas: { width: 1024, height: 768 },
    });
    expect(result.orderedLayers.map((layer) => layer.nodeId)).toEqual(["root:layer:0"]);
    expect(result.failedLayers[0]).toMatchObject({ index: 1, error: expect.stringContaining("缺少透明通道") });
    expect(result.incomplete).toMatchObject({ completed: 1, total: 2, failed: 1 });
});
