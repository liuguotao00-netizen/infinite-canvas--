import assert from "node:assert/strict";
import { test } from "vitest";

import type { Asset } from "@/shared/types/asset";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { canvasNodeMediaIdentity, canvasNodeToAsset, normalizeCanvasMediaResourceKey } from "./canvas-node-asset";
import { decideCanvasMediaBinding } from "./canvas-media-asset-policy";

function imageAsset(id: string, resourceKey: string, metadata: Record<string, unknown> = {}, coverUrl = ""): Asset {
    return {
        id,
        kind: "image",
        title: "图片",
        coverUrl: coverUrl || `/api/resources/${resourceKey.replace("resource:", "")}/file`,
        tags: [],
        category: "material",
        status: "confirmed",
        source: "Canvas",
        createdAt: "2026-12-20T00:00:00Z",
        updatedAt: "2026-12-20T00:00:00Z",
        metadata: { resourceKey, ...metadata },
        data: { dataUrl: "", storageKey: resourceKey, width: 100, height: 100, bytes: 1, mimeType: "image/png" },
    } as unknown as Asset;
}

function imageNode(id: string, resourceKey: string, extra: Record<string, unknown> = {}): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: "节点",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: `/api/resources/${resourceKey.replace("resource:", "")}/file`, storageKey: resourceKey, status: "success", ...extra },
    };
}

test("资源身份统一识别本地键、resource:<id>、资源 URL 与临时 URL", () => {
    assert.equal(normalizeCanvasMediaResourceKey("resource:r1"), "resource:r1");
    assert.equal(normalizeCanvasMediaResourceKey("/api/resources/r1/file?proxy=1"), "resource:r1");
    assert.equal(normalizeCanvasMediaResourceKey("image:u1:abc"), "image:u1:abc");
    assert.equal(normalizeCanvasMediaResourceKey("blob:https://example/1"), undefined);
    assert.equal(normalizeCanvasMediaResourceKey("data:image/png;base64,abc"), undefined);
    const identity = canvasNodeMediaIdentity({ ...imageNode("n1", "resource:r1"), metadata: { content: "blob:x", storageKey: "resource:r1" } });
    assert.equal(identity.resourceKey, "resource:r1");
    assert.equal(identity.media, true);
});

test("六类事实：matched/unloaded/missing/mismatched/deleted/pending_materialization", () => {
    const assets = [imageAsset("a1", "resource:r1"), imageAsset("a2", "resource:r2")];

    const matched = decideCanvasMediaBinding({ canvasId: "c", node: imageNode("n1", "resource:r1", { assetId: "a1" }), assets });
    assert.equal(matched.skipped, false);
    if (!matched.skipped) {
        assert.equal(matched.fact, "matched");
        assert.equal(matched.assetId, "a1");
    }

    // 临时展示 URL 变化但稳定资源键一致：不换绑。
    const stable = decideCanvasMediaBinding({ canvasId: "c", node: imageNode("n1", "resource:r1", { assetId: "a1", content: "blob:temporary" }), assets });
    assert.equal(stable.skipped, false);
    if (!stable.skipped) assert.equal(stable.fact, "matched");

    // 明确声明但本地未加载：等待核实，不清空声明、不重复登记。
    const unloaded = decideCanvasMediaBinding({ canvasId: "c", node: imageNode("n2", "resource:r9", { assetId: "a9" }), assets });
    assert.equal(unloaded.skipped, false);
    if (!unloaded.skipped) {
        assert.equal(unloaded.fact, "unloaded");
        assert.equal(unloaded.assetId, "a9");
    }

    // 缺失绑定：新上传/派生允许登记；远端恢复/同步需先核实。
    const missing = decideCanvasMediaBinding({ canvasId: "c", node: imageNode("n3", "resource:r3"), assets, allowRegister: true });
    assert.equal(missing.skipped, false);
    if (!missing.skipped) assert.equal(missing.fact, "missing");
    const verifyFirst = decideCanvasMediaBinding({ canvasId: "c", node: imageNode("n3", "resource:r3"), assets, allowRegister: false });
    assert.equal(verifyFirst.skipped, false);
    if (!verifyFirst.skipped) {
        assert.equal(verifyFirst.fact, "missing");
        assert.equal(verifyFirst.action, "keep-unstable-preview");
    }

    // 主媒体冲突：旧资产封面指向新资源也不能放行，按新资源明确替换。
    const coverAsset = imageAsset("a-cover", "resource:r1", {}, "/api/resources/r2/file");
    const mismatch = decideCanvasMediaBinding({
        canvasId: "c",
        node: imageNode("n4", "resource:r2", { assetId: "a-cover" }),
        assets: [coverAsset, imageAsset("a2", "resource:r2")],
    });
    assert.equal(mismatch.skipped, false);
    if (!mismatch.skipped) {
        assert.equal(mismatch.fact, "mismatched");
        assert.equal(mismatch.action, "rebind");
        assert.equal(mismatch.assetId, "a2");
    }

    const deleted = decideCanvasMediaBinding({
        canvasId: "c",
        node: imageNode("n5", "resource:r1", { assetId: "a1" }),
        assets: [imageAsset("a1", "resource:r1")],
        tombstones: { a1: 1 },
    });
    assert.equal(deleted.skipped, false);
    if (!deleted.skipped) {
        assert.equal(deleted.fact, "deleted");
        assert.equal(deleted.action, "block");
    }

    const pending = decideCanvasMediaBinding({ canvasId: "c", node: imageNode("n6", "resource:r6", { taskId: "task-1" }), assets });
    assert.equal(pending.skipped, false);
    if (!pending.skipped) {
        assert.equal(pending.fact, "pending_materialization");
        assert.equal(pending.outputIndex, 0);
    }
});

test("生成结果按显式 taskId + outputIndex 匹配，不跨输出借用", () => {
    const assets = [imageAsset("out-1", "resource:r1", { taskId: "task-1", outputIndex: 1 })];
    const second = decideCanvasMediaBinding({ canvasId: "c", node: imageNode("task-1-result-1", "resource:r1", { taskId: "task-1", outputIndex: 1 }), assets });
    assert.equal(second.skipped, false);
    if (!second.skipped) {
        assert.equal(second.fact, "matched");
        assert.equal(second.assetId, "out-1");
    }
    const first = decideCanvasMediaBinding({ canvasId: "c", node: imageNode("task-1-result-0", "resource:r1", { taskId: "task-1", outputIndex: 0 }), assets });
    assert.equal(first.skipped, false);
    if (!first.skipped) {
        assert.equal(first.fact, "pending_materialization");
        assert.equal(first.outputIndex, 0);
    }
    // 节点 ID 后缀不再推断输出序号：缺少显式 outputIndex 一律按输出 0，不误配到输出 1。
    const suffixOnly = decideCanvasMediaBinding({ canvasId: "c", node: imageNode("task-1-result-1", "resource:r1", { taskId: "task-1" }), assets });
    assert.equal(suffixOnly.skipped, false);
    if (!suffixOnly.skipped) {
        assert.equal(suffixOnly.fact, "pending_materialization");
        assert.equal(suffixOnly.outputIndex, 0);
    }
});

test("文本节点与空占位不自动入库", () => {
    const textNode: CanvasNodeData = { id: "t1", type: CanvasNodeType.Text, title: "文本", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "hello" } };
    const skippedText = decideCanvasMediaBinding({ canvasId: "c", node: textNode, assets: [] });
    assert.equal(skippedText.skipped, true);
    if (skippedText.skipped) assert.equal(skippedText.reason, "not-media");
    const placeholder: CanvasNodeData = { id: "i1", type: CanvasNodeType.Image, title: "占位", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: {} };
    const skippedPlaceholder = decideCanvasMediaBinding({ canvasId: "c", node: placeholder, assets: [] });
    assert.equal(skippedPlaceholder.skipped, true);
    if (skippedPlaceholder.skipped) assert.equal(skippedPlaceholder.reason, "empty-placeholder");
});

test("临时 blob/data 预览不登记，http(s) 签名刷新身份稳定，纯文本正文不误判", () => {
    const signedA = "https://cdn.example.com/media/a.png?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Signature=old&X-Amz-Expires=60";
    const signedB = "https://cdn.example.com/media/a.png?X-Amz-Expires=300&X-Amz-Signature=new&X-Amz-Algorithm=AWS4-HMAC-SHA256";
    assert.equal(normalizeCanvasMediaResourceKey(signedA), "https://cdn.example.com/media/a.png");
    assert.equal(normalizeCanvasMediaResourceKey(signedA), normalizeCanvasMediaResourceKey(signedB));
    assert.equal(normalizeCanvasMediaResourceKey("resource:r1?sig=old"), "resource:r1");
    assert.equal(normalizeCanvasMediaResourceKey("https://cdn.example.com/a.png?v=1&w=2"), normalizeCanvasMediaResourceKey("https://cdn.example.com/a.png?w=2&v=1"));
    assert.notEqual(normalizeCanvasMediaResourceKey("https://cdn.example.com/a.png?v=1"), normalizeCanvasMediaResourceKey("https://cdn.example.com/a.png?v=2"));
    assert.equal(normalizeCanvasMediaResourceKey("这是一段纯文本正文，不是资源地址"), undefined);
    assert.equal(normalizeCanvasMediaResourceKey("plain text body"), undefined);
    assert.equal(normalizeCanvasMediaResourceKey("data:image/png;base64,abc"), undefined);
    assert.equal(normalizeCanvasMediaResourceKey("blob:https://cdn.example/1"), undefined);

    const blobIdentity = canvasNodeMediaIdentity({ ...imageNode("n-blob", "resource:r1"), metadata: { content: "blob:https://cdn.example/1" } });
    assert.equal(blobIdentity.media, true);
    assert.equal(blobIdentity.resourceKey, undefined);
    assert.equal(blobIdentity.ephemeral, true);
    const dataIdentity = canvasNodeMediaIdentity({ ...imageNode("n-data", "resource:r1"), metadata: { content: "data:image/png;base64,abc" } });
    assert.equal(dataIdentity.resourceKey, undefined);
    assert.equal(dataIdentity.ephemeral, true);

    const preview = decideCanvasMediaBinding({
        canvasId: "c",
        node: { ...imageNode("n-temp", "resource:r1"), metadata: { content: "blob:https://cdn.example/temp" } },
        assets: [],
        allowRegister: true,
    });
    assert.equal(preview.skipped, false);
    if (!preview.skipped) {
        assert.equal(preview.fact, "missing");
        assert.equal(preview.action, "keep-unstable-preview");
    }

    const textNode: CanvasNodeData = { id: "t1", type: CanvasNodeType.Text, title: "文本", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "https://cdn.example.com/a.png?sig=1" } };
    assert.equal(canvasNodeMediaIdentity(textNode).media, false);
    assert.equal(decideCanvasMediaBinding({ canvasId: "c", node: textNode, assets: [] }).skipped, true);
});

test("仅资源键匹配既有素材直接复用，不触发重新登记", () => {
    const existing = imageAsset("lib-a1", "resource:r1");
    const node = imageNode("n-only-key", "resource:r1");
    const decision = decideCanvasMediaBinding({ canvasId: "c", node, assets: [existing], allowRegister: true });
    assert.equal(decision.skipped, false);
    if (!decision.skipped) {
        assert.equal(decision.fact, "matched");
        assert.equal(decision.assetId, "lib-a1");
        assert.equal(decision.rebind, true);
    }
    const signedNode = imageNode("n-signed", "resource:r1");
    signedNode.metadata = { content: "https://cdn.example.com/a.png?X-Amz-Signature=old&X-Amz-Expires=60", storageKey: undefined, status: "success" } as CanvasNodeData["metadata"];
    const signedAsset = imageAsset("signed-a1", "https://cdn.example.com/a.png");
    const matchedSigned = decideCanvasMediaBinding({ canvasId: "c", node: signedNode, assets: [signedAsset], allowRegister: true });
    assert.equal(matchedSigned.skipped, false);
    if (!matchedSigned.skipped) {
        assert.equal(matchedSigned.fact, "matched");
        assert.equal(matchedSigned.assetId, "signed-a1");
    }
    const refreshed = { ...signedNode, metadata: { ...signedNode.metadata, content: "https://cdn.example.com/a.png?X-Amz-Signature=new&X-Amz-Expires=300" } };
    const refreshedDecision = decideCanvasMediaBinding({ canvasId: "c", node: refreshed, assets: [signedAsset], allowRegister: true });
    assert.equal(refreshedDecision.skipped, false);
    if (!refreshedDecision.skipped) {
        assert.equal(refreshedDecision.fact, "matched");
        assert.equal(refreshedDecision.assetId, "signed-a1");
    }
});

test("同任务多输出按显式 taskId + outputIndex 区分，不跨输出借用", () => {
    const out0 = imageAsset("out-0", "resource:same", { taskId: "task-1", outputIndex: 0 });
    const out1 = imageAsset("out-1", "resource:same", { taskId: "task-1", outputIndex: 1 });
    const node0 = imageNode("left-node", "resource:same", { taskId: "task-1", outputIndex: 0 });
    const node1 = imageNode("task-1-result-0", "resource:same", { taskId: "task-1", outputIndex: 1 });
    for (const [node, expected] of [[node0, "out-0"], [node1, "out-1"]] as const) {
        const decision = decideCanvasMediaBinding({ canvasId: "c", node, assets: [out0, out1], allowRegister: true });
        assert.equal(decision.skipped, false);
        if (!decision.skipped) {
            assert.equal(decision.fact, "matched");
            assert.equal(decision.assetId, expected);
        }
    }
    const onlySecond = decideCanvasMediaBinding({ canvasId: "c", node: node0, assets: [out1], allowRegister: true });
    assert.equal(onlySecond.skipped, false);
    if (!onlySecond.skipped) {
        assert.equal(onlySecond.fact, "pending_materialization");
        assert.equal(onlySecond.outputIndex, 0);
    }
});

test("墓碑素材不复活：候选、任务输出与资源键墓碑均阻断", () => {
    const reusable = decideCanvasMediaBinding({
        canvasId: "c",
        node: imageNode("n1", "resource:r1"),
        assets: [imageAsset("gone", "resource:r1")],
        tombstones: { gone: 1 },
        allowRegister: true,
    });
    assert.equal(reusable.skipped, false);
    if (!reusable.skipped) {
        assert.equal(reusable.fact, "deleted");
        assert.equal(reusable.action, "block");
    }

    const taskOutput = decideCanvasMediaBinding({
        canvasId: "c",
        node: imageNode("task-1-result-1", "resource:r1", { taskId: "task-1", outputIndex: 1 }),
        assets: [imageAsset("out-1", "resource:r1", { taskId: "task-1", outputIndex: 1 })],
        tombstones: { "out-1": 1 },
        allowRegister: true,
    });
    assert.equal(taskOutput.skipped, false);
    if (!taskOutput.skipped) {
        assert.equal(taskOutput.fact, "deleted");
        assert.equal(taskOutput.action, "block");
    }

    const resourceKey = decideCanvasMediaBinding({
        canvasId: "c",
        node: imageNode("n2", "resource:r2"),
        assets: [],
        tombstones: { "resource:r2": 1 },
        allowRegister: true,
    });
    assert.equal(resourceKey.skipped, false);
    if (!resourceKey.skipped) {
        assert.equal(resourceKey.fact, "deleted");
        assert.equal(resourceKey.action, "block");
    }
});

test("显式 assetId 未加载先核实，不因 allowRegister 跳过核实直接登记", () => {
    const unloaded = decideCanvasMediaBinding({
        canvasId: "c",
        node: imageNode("n1", "resource:r1", { assetId: "remote-asset" }),
        assets: [],
        allowRegister: true,
    });
    assert.equal(unloaded.skipped, false);
    if (!unloaded.skipped) {
        assert.equal(unloaded.fact, "unloaded");
        assert.equal(unloaded.assetId, "remote-asset");
    }
});

test("多输出绑定优先读取交付回执元数据且不依赖节点 ID 后缀", () => {
    const assets = [
        imageAsset("meta-out-0", "resource:same", { taskId: "task-meta", outputIndex: 0 }),
        imageAsset("meta-out-1", "resource:same", { taskId: "task-meta", outputIndex: 1 }),
    ];
    const node0 = imageNode("node-without-index-a", "resource:same", {
        taskId: "task-meta",
        deliveryReceipt: { sourceKind: "task", taskId: "task-meta", outputIndex: 0, targetNodeId: "node-without-index-a", intent: "replace" },
    });
    const node1 = imageNode("node-without-index-b", "resource:same", {
        taskId: "task-meta",
        deliveryReceipt: { sourceKind: "task", taskId: "task-meta", outputIndex: 1, targetNodeId: "node-without-index-b", intent: "replace" },
    });
    const first = decideCanvasMediaBinding({ canvasId: "c", node: node0, assets });
    const second = decideCanvasMediaBinding({ canvasId: "c", node: node1, assets });
    assert.equal(first.skipped, false);
    assert.equal(second.skipped, false);
    if (!first.skipped && first.fact === "matched") assert.equal(first.assetId, "meta-out-0");
    if (!second.skipped && second.fact === "matched") assert.equal(second.assetId, "meta-out-1");
    const draft = canvasNodeToAsset({ ...node1, metadata: { ...node1.metadata, assetId: undefined } }, { canvasId: "c", source: "canvas-generation", taskId: "task-meta" });
    assert.equal(draft?.metadata?.outputIndex, 1);
});

test("登记草稿记录 taskId + outputIndex 并拒绝临时预览", () => {
    const withMeta = imageNode("task-1-result-1", "resource:r1", { taskId: "task-1", outputIndex: 1 });
    const draft = canvasNodeToAsset(withMeta, { canvasId: "c", source: "canvas-generation", taskId: "task-1" });
    assert.equal(draft?.metadata?.taskId, "task-1");
    assert.equal(draft?.metadata?.outputIndex, 1);
    assert.equal(draft?.metadata?.resourceKey, "resource:r1");

    const onlyOptions = imageNode("task-2-result-2", "resource:r2", { outputIndex: 2 });
    const second = canvasNodeToAsset(onlyOptions, { canvasId: "c", source: "canvas-generation", taskId: "task-2" });
    assert.equal(second?.metadata?.taskId, "task-2");
    assert.equal(second?.metadata?.outputIndex, 2);

    const suffixOnly = imageNode("task-3-result-7", "resource:r3", { taskId: "task-3" });
    const suffixDraft = canvasNodeToAsset(suffixOnly, { canvasId: "c", source: "canvas-generation", taskId: "task-3" });
    assert.equal(suffixDraft?.metadata?.outputIndex, 0);

    const temp = { ...imageNode("temp", "resource:r1"), metadata: { content: "blob:https://cdn.example/temp" } } as CanvasNodeData;
    assert.equal(canvasNodeToAsset(temp, { canvasId: "c", source: "canvas-manual" }), null);
});

test("同任务同资源不同 nodeId 身份一致，不同显式输出不误合并", () => {
    const out0 = imageAsset("same-out-0", "resource:same", { taskId: "task-same", outputIndex: 0 });
    const out1 = imageAsset("same-out-1", "resource:same", { taskId: "task-same", outputIndex: 1 });
    const left = imageNode("company-result-0", "resource:same", { taskId: "task-same", outputIndex: 0 });
    const right = imageNode("another-brand-result-7", "resource:same", { taskId: "task-same" });
    const boundLeft = decideCanvasMediaBinding({ canvasId: "c", node: left, assets: [out0, out1], allowRegister: true });
    const boundRight = decideCanvasMediaBinding({ canvasId: "c", node: right, assets: [out0, out1], allowRegister: true });
    assert.equal(boundLeft.skipped, false);
    assert.equal(boundRight.skipped, false);
    if (!boundLeft.skipped && boundLeft.fact === "matched") assert.equal(boundLeft.assetId, "same-out-0");
    if (!boundRight.skipped && boundRight.fact === "matched") assert.equal(boundRight.assetId, "same-out-0");
    const secondOutput = decideCanvasMediaBinding({
        canvasId: "c",
        node: imageNode("company-result-0", "resource:same", { taskId: "task-same", outputIndex: 1 }),
        assets: [out0, out1],
        allowRegister: true,
    });
    assert.equal(secondOutput.skipped, false);
    if (!secondOutput.skipped && secondOutput.fact === "matched") assert.equal(secondOutput.assetId, "same-out-1");
});
