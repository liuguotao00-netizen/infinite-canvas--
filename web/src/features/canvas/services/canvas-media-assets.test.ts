import assert from "node:assert/strict";
import { test } from "vitest";

import type { Asset, NewAsset } from "@/shared/types/asset";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { createCanvasMediaAssetService } from "./canvas-media-assets";

function createPort(initialAssets: Asset[] = [], initialTombstones: Record<string, number> = {}) {
    let assets = [...initialAssets];
    const tombstones = { ...initialTombstones };
    let seq = 0;
    const flushPersistence = async () => undefined;
    const port = {
        getAssets: () => assets,
        addAsset: (input: NewAsset) => {
            const id = `new-${++seq}`;
            assets = [{ ...input, id, createdAt: "2026-12-20T00:00:00Z", updatedAt: "2026-12-20T00:00:00Z" } as unknown as Asset, ...assets];
            return id;
        },
        updateAsset: () => undefined,
        getTombstones: () => ({ ...tombstones }),
        readTombstones: async () => ({ ...tombstones }),
        flushPersistence,
    };
    return { port, getAssets: () => assets, tombstones, flushPersistence };
}

function asset(id: string, resourceKey: string, kind: "image" | "video" | "audio" = "image", metadata: Record<string, unknown> = {}): Asset {
    return {
        id,
        kind,
        title: "素材",
        coverUrl: "",
        tags: [],
        category: "material",
        status: "confirmed",
        source: "Canvas",
        createdAt: "2026-12-20T00:00:00Z",
        updatedAt: "2026-12-20T00:00:00Z",
        metadata: { resourceKey, ...metadata },
        data:
            kind === "image"
                ? { dataUrl: "", storageKey: resourceKey, width: 100, height: 100, bytes: 1, mimeType: "image/png" }
                : kind === "video"
                  ? { url: "", storageKey: resourceKey, width: 100, height: 100, durationMs: 1, bytes: 1, mimeType: "video/mp4" }
                  : { url: "", storageKey: resourceKey, durationMs: 1, bytes: 1, mimeType: "audio/mpeg" },
    } as unknown as Asset;
}

function makeNode(id: string, type: CanvasNodeType, metadata: Record<string, unknown>, size = { width: 100, height: 80 }): CanvasNodeData {
    return { id, type, title: "节点", position: { x: 0, y: 0 }, ...size, metadata: metadata as CanvasNodeData["metadata"] };
}

test("document 写入边界自动绑定并只处理媒体身份变化", () => {
    const { port, getAssets } = createPort();
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    const upload = makeNode("upload-1", CanvasNodeType.Image, { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" });
    const first = service.bindNodes({ canvasId: "c1", nodes: [upload], source: "canvas-upload" });
    assert.deepEqual(first.changedNodeIds, ["upload-1"]);
    assert.equal(first.registeredAssetIds.length, 1);
    const assetId = first.nodes[0]?.metadata?.assetId;
    assert.ok(assetId);
    const stored = getAssets().find((item) => item.id === assetId);
    assert.equal(stored?.metadata?.resourceKey, "resource:r1");
    assert.equal(stored?.metadata?.canvasId, "c1");

    // 仅位置变化的拖动不检查/不登记新素材。
    const moved = { ...first.nodes[0]!, position: { x: 20, y: 10 } };
    const drag = service.bindNodes({ canvasId: "c1", previousNodes: first.nodes, nodes: [moved], source: "canvas-upload" });
    assert.deepEqual(drag.changedNodeIds, []);
    assert.equal(getAssets().length, 1);

    // 同资源再次出现直接复用，不重复创建。
    const second = service.bindNodes({ canvasId: "c1", nodes: [upload], source: "sync", allowRegister: true });
    assert.equal(second.registeredAssetIds.length, 0);
    assert.equal(second.nodes[0]?.metadata?.assetId, assetId);
    assert.equal(getAssets().length, 1);
});

test("错误绑定按新资源换绑，墓碑素材不复活，未加载声明等待核实", async () => {
    const oldAsset = asset("old", "resource:r1");
    const newAsset = asset("fresh", "resource:r2");
    const { port, getAssets } = createPort([oldAsset, newAsset], { deleted: 1 });
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    await service.refreshTombstones();
    const replaced = makeNode("n1", CanvasNodeType.Image, { storageKey: "resource:r2", content: "/api/resources/r2/file", assetId: "old" });
    const rebound = service.bindNodes({ canvasId: "c1", nodes: [replaced], source: "sync", allowRegister: false });
    assert.equal(rebound.nodes[0]?.metadata?.assetId, "fresh");
    assert.deepEqual(rebound.registeredAssetIds, []);
    const repeated = service.bindNodes({ canvasId: "c1", previousNodes: [], nodes: rebound.nodes, source: "sync", allowRegister: false });
    assert.deepEqual(repeated.changedNodeIds, []);
    assert.deepEqual(repeated.registeredAssetIds, []);
    assert.equal(repeated.nodes[0]?.metadata?.assetId, "fresh");
    assert.equal(getAssets().length, 2);

    const unloaded = makeNode("n2", CanvasNodeType.Image, { storageKey: "resource:r9", assetId: "remote-asset" });
    const pending = service.bindNodes({ canvasId: "c1", nodes: [unloaded], source: "remote", allowRegister: false });
    assert.deepEqual(pending.pendingVerificationIds, ["remote-asset"]);
    assert.equal(pending.nodes[0]?.metadata?.assetId, "remote-asset");

    const deleted = makeNode("n3", CanvasNodeType.Image, { storageKey: "resource:r2", assetId: "deleted" });
    const blocked = service.bindNodes({ canvasId: "c1", nodes: [deleted], source: "canvas-manual" });
    assert.equal(blocked.blocked.length, 1);
    assert.equal(getAssets().some((item) => item.metadata?.resourceKey === "resource:r2" && item.id !== "fresh"), false);
});

test("生成节点按 taskId + outputIndex 等待物化或匹配已物化素材", async () => {
    const materialized = asset("task-out-1", "resource:r1", "image", { taskId: "task-1", outputIndex: 1 });
    const { port } = createPort([materialized]);
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    const missingOutput = makeNode("task-1-result-0", CanvasNodeType.Image, { storageKey: "resource:r1", taskId: "task-1", outputIndex: 0 });
    const pending = service.bindNodes({ canvasId: "c1", nodes: [missingOutput], source: "canvas-generation" });
    assert.deepEqual(pending.pendingMaterializationNodeIds, ["task-1-result-0"]);
    assert.deepEqual(pending.registeredAssetIds, []);

    const matched = makeNode("task-1-result-1", CanvasNodeType.Image, { storageKey: "resource:r1", taskId: "task-1", outputIndex: 1 });
    const bound = service.bindNodes({ canvasId: "c1", nodes: [matched], source: "canvas-generation" });
    assert.equal(bound.nodes[0]?.metadata?.assetId, "task-out-1");
    const registered = service.registerAsset("c1", matched, "canvas-generation", { taskId: "task-1" });
    assert.deepEqual(registered, { assetId: "task-out-1", created: false });
    assert.equal(await service.flushPersistence(), undefined);
});

test.each([
    ["上传图片", makeNode("upload", CanvasNodeType.Image, { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" }), "image"],
    ["粘贴图片", makeNode("paste", CanvasNodeType.Image, { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" }), "image"],
    ["云端替换", makeNode("replace", CanvasNodeType.Image, { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" }), "image"],
    ["导演截图", makeNode("capture", CanvasNodeType.Image, { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" }), "image"],
    ["导演视频", makeNode("director-video", CanvasNodeType.Video, { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" }), "video"],
    ["裁剪", makeNode("crop", CanvasNodeType.Image, { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" }), "image"],
    ["切图", makeNode("split", CanvasNodeType.Image, { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" }), "image"],
    ["放大", makeNode("upscale", CanvasNodeType.Image, { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" }), "image"],
    ["旋转", makeNode("rotate", CanvasNodeType.Image, { content: "/api/resources/r1/file", storageKey: "resource:r1", imageRotation: { quarterTurns: 1, original: { content: "", width: 1, height: 1 } }, status: "success" }), "image"],
    ["图层合成", makeNode("composite", CanvasNodeType.Image, { content: "/api/resources/r1/file", storageKey: "resource:r1", imageLayerGroup: { layers: [], compositeStatus: "ready" }, status: "success" }), "image"],
    ["全景图", makeNode("panorama", CanvasNodeType.Panorama, { content: "/api/resources/r1/file", storageKey: "resource:r1", panoramaProjection: "equirectangular", status: "success" }), "image"],
    ["resourceKey 元数据", makeNode("meta-ref", CanvasNodeType.Image, { content: "/api/resources/r1/file", resourceKey: "resource:r1", status: "success" }), "image"],
] as Array<[string, CanvasNodeData, "image" | "video"]>)("媒体路径矩阵：%s 首次经文档绑定写入素材", (_label, node, kind) => {
    const { port, getAssets } = createPort();
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    const result = service.bindNodes({ canvasId: "c1", nodes: [node], source: "canvas-upload" });
    assert.equal(result.changedNodeIds.length, 1);
    const assetId = result.nodes[0]?.metadata?.assetId;
    const created = getAssets().find((item) => item.id === assetId);
    assert.ok(created);
    assert.equal(created?.kind, kind);
    assert.equal(created?.metadata?.resourceKey, "resource:r1");
});

test("临时 blob/data 预览不登记，登记与批量绑定结论一致", () => {
    const { port, getAssets } = createPort();
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    for (const content of ["blob:https://cdn.example/temp", "data:image/png;base64,abc"]) {
        const temp = makeNode("temp", CanvasNodeType.Image, { content, status: "success" });
        const bound = service.bindNodes({ canvasId: "c1", nodes: [temp], source: "canvas-upload" });
        assert.deepEqual(bound.changedNodeIds, []);
        assert.deepEqual(bound.registeredAssetIds, []);
        assert.deepEqual(bound.pendingVerificationNodeIds, ["temp"]);
        assert.throws(() => service.registerAsset("c1", temp, "canvas-upload"), /没有可保存的素材内容/);
    }
    assert.equal(getAssets().length, 0);
});

test("仅资源键匹配既有素材时不新增，登记与批量绑定复用同一结论", () => {
    const existing = asset("lib-a1", "resource:r1");
    const node = makeNode("n-only-key", CanvasNodeType.Image, { storageKey: "resource:r1", content: "/api/resources/r1/file" });
    const { port, getAssets } = createPort([existing]);
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    const bound = service.bindNodes({ canvasId: "c1", nodes: [node], source: "sync", allowRegister: true });
    assert.deepEqual(bound.changedNodeIds, ["n-only-key"]);
    assert.deepEqual(bound.registeredAssetIds, []);
    assert.equal(bound.nodes[0]?.metadata?.assetId, "lib-a1");
    assert.deepEqual(service.registerAsset("c1", node, "canvas-manual"), { assetId: "lib-a1", created: false });
    assert.equal(getAssets().length, 1);
});

test("签名刷新与位置变化不重复登记或换绑", () => {
    const { port, getAssets } = createPort();
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    const node = makeNode("signed", CanvasNodeType.Image, {
        content: "https://cdn.example.com/a.png?X-Amz-Signature=old&X-Amz-Expires=60",
        status: "success",
    });
    const first = service.bindNodes({ canvasId: "c1", nodes: [node], source: "canvas-manual" });
    assert.equal(first.registeredAssetIds.length, 1);
    const assetId = first.nodes[0]?.metadata?.assetId;
    assert.ok(assetId);
    assert.equal(first.nodes[0]?.metadata?.assetId, assetId);

    const refreshed = {
        ...first.nodes[0]!,
        position: { x: 80, y: 60 },
        metadata: { ...first.nodes[0]!.metadata, content: "https://cdn.example.com/a.png?X-Amz-Signature=new&X-Amz-Expires=600" },
    };
    const second = service.bindNodes({ canvasId: "c1", previousNodes: first.nodes, nodes: [refreshed], source: "canvas-upload" });
    assert.deepEqual(second.changedNodeIds, []);
    assert.deepEqual(second.registeredAssetIds, []);
    assert.equal(getAssets().length, 1);

    const withoutPrevious = service.bindNodes({ canvasId: "c1", nodes: [refreshed], source: "sync", allowRegister: true });
    assert.deepEqual(withoutPrevious.registeredAssetIds, []);
    assert.equal(withoutPrevious.nodes[0]?.metadata?.assetId, assetId);
    assert.equal(getAssets().length, 1);
});

test("同任务多输出按显式 taskId + outputIndex 绑定，不借用其他输出素材", () => {
    const out0 = asset("task-out-0", "resource:same", "image", { taskId: "task-1", outputIndex: 0 });
    const out1 = asset("task-out-1", "resource:same", "image", { taskId: "task-1", outputIndex: 1 });
    const { port, getAssets } = createPort([out0, out1]);
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    const node0 = makeNode("left-node", CanvasNodeType.Image, { storageKey: "resource:same", taskId: "task-1", outputIndex: 0 });
    const node1 = makeNode("task-1-result-0", CanvasNodeType.Image, { storageKey: "resource:same", taskId: "task-1", outputIndex: 1 });
    const bound = service.bindNodes({ canvasId: "c1", nodes: [node0, node1], source: "canvas-generation" });
    assert.deepEqual(bound.registeredAssetIds, []);
    assert.equal(bound.nodes[0]?.metadata?.assetId, "task-out-0");
    assert.equal(bound.nodes[1]?.metadata?.assetId, "task-out-1");
    assert.deepEqual(service.registerAsset("c1", node1, "canvas-generation", { taskId: "task-1" }), { assetId: "task-out-1", created: false });

    const onlySecondPort = createPort([out1]);
    const onlySecond = createCanvasMediaAssetService({ assets: onlySecondPort.port, scope: () => "u1" });
    const pending = onlySecond.bindNodes({ canvasId: "c1", nodes: [node0], source: "canvas-generation" });
    assert.deepEqual(pending.pendingMaterializationNodeIds, ["left-node"]);
    assert.deepEqual(pending.registeredAssetIds, []);
    assert.throws(() => onlySecond.registerAsset("c1", node0, "canvas-generation", { taskId: "task-1" }), /尚未加载/);
    assert.equal(getAssets().length, 2);
});

test("节点 ID 后缀不再推断输出：同任务同资源不同 nodeId 身份一致，不同输出不误合并", () => {
    const out0 = asset("task-same-out-0", "resource:same", "image", { taskId: "task-same", outputIndex: 0 });
    const out1 = asset("task-same-out-1", "resource:same", "image", { taskId: "task-same", outputIndex: 1 });
    const { port, getAssets } = createPort([out0, out1]);
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    // 旧命名容器仍带 -result-5 且没有显式 outputIndex：按输出 0 归并到同一素材。
    const suffixNamed = makeNode("task-same-result-5", CanvasNodeType.Image, { storageKey: "resource:same", taskId: "task-same" });
    const arbitrary = makeNode("company-node", CanvasNodeType.Image, { storageKey: "resource:same", taskId: "task-same", outputIndex: 0 });
    const bound = service.bindNodes({ canvasId: "c1", nodes: [suffixNamed, arbitrary], source: "canvas-generation" });
    assert.equal(bound.nodes[0]?.metadata?.assetId, "task-same-out-0");
    assert.equal(bound.nodes[1]?.metadata?.assetId, "task-same-out-0");
    // 同一节点 ID 通过显式元数据声明输出 1 时，必须绑定输出 1 素材，不能与输出 0 混用。
    const explicitSecond = makeNode("task-same-result-5", CanvasNodeType.Image, { storageKey: "resource:same", taskId: "task-same", outputIndex: 1 });
    const boundSecond = service.bindNodes({ canvasId: "c1", nodes: [explicitSecond], source: "canvas-generation" });
    assert.equal(boundSecond.nodes[0]?.metadata?.assetId, "task-same-out-1");
    assert.equal(getAssets().length, 2);
});

test("输出序号优先读取交付回执/输出元数据，节点 ID 无 -result- 后缀也能匹配多输出", () => {
    const out0 = asset("task-meta-out-0", "resource:same", "image", { taskId: "task-meta", outputIndex: 0 });
    const out1 = asset("task-meta-out-1", "resource:same", "image", { taskId: "task-meta", outputIndex: 1 });
    const { port, getAssets } = createPort([out0, out1]);
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    const node0 = makeNode("arbitrary-left-node", CanvasNodeType.Image, {
        storageKey: "resource:same",
        taskId: "task-meta",
        deliveryReceipt: { sourceKind: "task", taskId: "task-meta", outputIndex: 0, targetNodeId: "arbitrary-left-node", intent: "replace" },
    });
    const node1 = makeNode("arbitrary-right-node", CanvasNodeType.Image, {
        storageKey: "resource:same",
        taskId: "task-meta",
        deliveryReceipt: { sourceKind: "task", taskId: "task-meta", outputIndex: 1, targetNodeId: "arbitrary-right-node", intent: "replace" },
    });
    const bound = service.bindNodes({ canvasId: "c1", nodes: [node0, node1], source: "canvas-generation" });
    assert.deepEqual(bound.registeredAssetIds, []);
    assert.equal(bound.nodes[0]?.metadata?.assetId, "task-meta-out-0");
    assert.equal(bound.nodes[1]?.metadata?.assetId, "task-meta-out-1");
    assert.equal(getAssets().length, 2);
});

test("墓碑素材不复活：批量绑定阻断且不创建新素材", async () => {
    const gone = asset("gone", "resource:r1");
    const { port, getAssets } = createPort([gone], { gone: 1 });
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    await service.refreshTombstones();
    const node = makeNode("n1", CanvasNodeType.Image, { storageKey: "resource:r1", content: "/api/resources/r1/file" });
    const bound = service.bindNodes({ canvasId: "c1", nodes: [node], source: "canvas-upload" });
    assert.equal(bound.blocked.length, 1);
    assert.equal(bound.blocked[0]?.assetId, "gone");
    assert.deepEqual(bound.registeredAssetIds, []);
    assert.equal(getAssets().length, 1);
    assert.throws(() => service.registerAsset("c1", node, "canvas-manual"), /不会自动复活/);

    const explicit = makeNode("n2", CanvasNodeType.Image, { storageKey: "resource:r1", assetId: "gone" });
    const blockedExplicit = service.bindNodes({ canvasId: "c1", nodes: [explicit], source: "sync", allowRegister: true });
    assert.equal(blockedExplicit.blocked.length, 1);
    assert.throws(() => service.registerAsset("c1", explicit, "canvas-manual"), /不会自动复活/);
    assert.equal(getAssets().length, 1);
});

test("墓碑缓存按账号 scope 隔离且不丢失", async () => {
    let currentScope = "u1";
    const scopeAssets: Record<string, Asset[]> = { u1: [], u2: [] };
    const scopeTombstones: Record<string, Record<string, number>> = { u1: { "resource:r1": 1 }, u2: {} };
    let seq = 0;
    const port = {
        getAssets: () => scopeAssets[currentScope] || [],
        addAsset: (input: NewAsset) => {
            const id = `new-${++seq}`;
            scopeAssets[currentScope] = [
                { ...input, id, createdAt: "2026-12-20T00:00:00Z", updatedAt: "2026-12-20T00:00:00Z" } as unknown as Asset,
                ...(scopeAssets[currentScope] || []),
            ];
            return id;
        },
        updateAsset: () => undefined,
        getTombstones: (scope: string) => scopeTombstones[scope] || {},
        readTombstones: async (scope: string) => scopeTombstones[scope] || {},
        flushPersistence: async () => undefined,
    };
    const service = createCanvasMediaAssetService({ assets: port, scope: () => currentScope });
    await service.refreshTombstones();
    const node = makeNode("n1", CanvasNodeType.Image, { storageKey: "resource:r1", content: "/api/resources/r1/file" });
    const first = service.bindNodes({ canvasId: "c1", nodes: [node], source: "canvas-upload" });
    assert.equal(first.blocked.length, 1);
    assert.equal(scopeAssets.u1.length, 0);

    currentScope = "u2";
    await service.refreshTombstones();
    const second = service.bindNodes({ canvasId: "c1", nodes: [node], source: "canvas-upload" });
    assert.equal(second.blocked.length, 0);
    assert.equal(second.registeredAssetIds.length, 1);
    assert.equal(scopeAssets.u2.length, 1);

    currentScope = "u1";
    const third = service.bindNodes({ canvasId: "c1", nodes: [node], source: "canvas-upload" });
    assert.equal(third.blocked.length, 1);
    assert.equal(scopeAssets.u1.length, 0);
});

test("单一真源实时生效：端口清除历史脏墓碑后，无需手动 refreshTombstones 即可立即登记与绑定", () => {
    const alive = asset("ua-alive", "resource:r1");
    const { port, tombstones } = createPort([alive], { "ua-alive": 193 });
    const service = createCanvasMediaAssetService({ assets: port, scope: () => "u1" });
    const node = makeNode("n-alive", CanvasNodeType.Image, { storageKey: "resource:r1", content: "/api/resources/r1/file", assetId: "ua-alive" });

    assert.throws(() => service.registerAsset("c1", node, "canvas-generation"), /不会自动复活/);

    // 模拟云端拉回存活素材并清除权威墓碑镜像，服务侧不持有过期影子缓存，立刻恢复放行。
    delete tombstones["ua-alive"];
    assert.deepEqual(service.registerAsset("c1", node, "canvas-generation"), { assetId: "ua-alive", created: false });
    const bound = service.bindNodes({ canvasId: "c1", nodes: [node], source: "sync", allowRegister: false });
    assert.equal(bound.blocked.length, 0);
});
