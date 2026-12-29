import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { adoptMediaVersion, adoptMediaVersionCandidate, applyRegisteredMediaVersions, collectPendingMediaVersions, createNodeFromMediaVersion, createNodeFromMediaVersionCandidate, ensureCurrentMediaVersion, hasMediaVersionHistory, mediaVersionCandidates, mediaVersionFieldsBeforeReplace, mediaVersionHasGenerationConfig, mediaVersionWithCandidate, mergeMediaVersions, recordCommittedMediaVersion, resetGenerationTaskMetadata, restoreGenerationConfigFromVersion } from "./canvas-media-versions";

function imageNode(metadata: CanvasNodeData["metadata"]): CanvasNodeData {
    return { id: "img", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata };
}

test("in-place regenerate keeps the previous image as version history", () => {
    const first = recordCommittedMediaVersion(imageNode({ content: "/v1", storageKey: "resource:v1", status: "success", generationType: "generation", taskId: "t1" }));
    assert.equal(first.metadata?.mediaVersions?.length, 1);
    assert.equal(hasMediaVersionHistory(first), false);
    const before = mediaVersionFieldsBeforeReplace(first);
    const second = recordCommittedMediaVersion({
        ...first,
        metadata: { ...first.metadata, ...before, content: "/v2", storageKey: "resource:v2", status: "success", generationType: "edit", taskId: "t2" },
    });
    assert.equal(second.metadata?.mediaVersions?.length, 2);
    assert.equal(hasMediaVersionHistory(second), true);
    const restored = adoptMediaVersion(second, first.metadata!.currentMediaVersionId!);
    assert.equal(restored?.metadata?.storageKey, "resource:v1");
    assert.equal(ensureCurrentMediaVersion(second).metadata?.mediaVersions?.length, 2);
});

test("版本快照保存完整生成配置与父版本，参数恢复只改配置不动当前媒体", () => {
    const spec = {
        version: 1,
        mode: "image",
        prompt: "第一版提示词",
        modelSelection: { kind: "channel", channelId: "ch", modelKey: "m1" },
        options: { size: "1:1" },
        referenceBindings: [
            { id: "b1", nodeId: "ref-image", mediaType: "image", role: "reference", order: 0, resolution: "snapshot" },
            { id: "b2", mediaType: "image", role: "mask", order: 1, resolution: "latest", transientId: "tmp" },
        ],
        textInputMode: "append-sources",
    };
    const base = recordCommittedMediaVersion(
        imageNode({
            content: "/v1",
            storageKey: "resource:v1",
            status: "success",
            prompt: "第一版提示词",
            composerContent: "第一版提示词",
            model: "m1",
            channelId: "ch",
            size: "1:1",
            quality: "high",
            imageResolution: "2k",
            count: 2,
            generationSpec: spec,
            taskId: "t1",
        }),
    );
    const first = base.metadata!.mediaVersions![0];
    assert.equal(first.parentVersionId, undefined);
    assert.equal(first.generation?.model, "m1");
    assert.equal(first.generation?.imageResolution, "2k");
    assert.deepEqual(first.generation?.generationSpec, spec);
    assert.equal(mediaVersionHasGenerationConfig(first), true);

    const before = mediaVersionFieldsBeforeReplace(base);
    const second = recordCommittedMediaVersion({
        ...base,
        metadata: { ...base.metadata, ...before, content: "/v2", storageKey: "resource:v2", prompt: "第二版提示词", composerContent: "第二版提示词", model: "m2", size: "16:9", quality: "low", negativePrompt: "多余文字" },
    });
    assert.equal(second.metadata!.mediaVersions!.length, 2);
    assert.equal(second.metadata!.mediaVersions![1].parentVersionId, first.id);

    const restoredResult = restoreGenerationConfigFromVersion(second, first.id, new Set(["ref-image"]));
    assert.deepEqual(restoredResult.blockedReasons, []);
    assert.equal(restoredResult.node.metadata?.model, "m1");
    assert.equal(restoredResult.node.metadata?.size, "1:1");
    assert.equal(restoredResult.node.metadata?.quality, "high");
    assert.equal(restoredResult.node.metadata?.prompt, "第一版提示词");
    assert.equal(restoredResult.node.metadata?.composerContent, "第一版提示词");
    assert.deepEqual(restoredResult.node.metadata?.generationSpec, spec);
    assert.equal("negativePrompt" in (restoredResult.node.metadata || {}), false);
    assert.equal(restoredResult.node.metadata?.content, "/v2");
    assert.equal(restoredResult.node.metadata?.storageKey, "resource:v2");
    assert.equal(restoredResult.node.metadata?.status, "success");
    assert.equal("generationSpec" in restoredResult.node.metadata!, true);
    assert.notEqual(restoredResult.node.metadata?.generationSpec, spec);
});

test("恢复引用已缺失版本或上传版本时整次拒绝，不留下半套配置", () => {
    const spec = {
        version: 1,
        mode: "image",
        prompt: "需引用源图",
        options: {},
        referenceBindings: [{ id: "b1", nodeId: "ref-image", mediaType: "image", role: "reference", order: 0, resolution: "snapshot" }],
        textInputMode: "prompt-only",
    };
    const generated = recordCommittedMediaVersion(
        imageNode({ content: "/v1", storageKey: "resource:v1", status: "success", prompt: "需引用源图", model: "m1", generationSpec: spec, taskId: "t1" }),
    );
    const upload = ensureCurrentMediaVersion(
        { ...generated, metadata: { ...generated.metadata, content: "/upload", storageKey: "resource:up", model: "changed" } },
        { source: "upload" },
    );
    const versionId = generated.metadata!.mediaVersions![0].id;
    const blocked = restoreGenerationConfigFromVersion(upload, versionId, new Set(["other-node"]));
    assert.equal(blocked.node, upload);
    assert.equal(blocked.restoredKeys.length, 0);
    assert.match(blocked.blockedReasons[0], /已不存在.*ref-image/);

    const uploaded = ensureCurrentMediaVersion(imageNode({ content: "/upload", storageKey: "resource:up", status: "success" }), { source: "upload" });
    const uploadVersion = uploaded.metadata!.mediaVersions![0];
    const noConfig = restoreGenerationConfigFromVersion(uploaded, uploadVersion.id);
    assert.equal(noConfig.node, uploaded);
    assert.match(noConfig.blockedReasons[0], /没有保存/);

    const extracted = createNodeFromMediaVersion(generated, versionId);
    assert.equal(extracted?.metadata?.content, "/v1");
    assert.equal(extracted?.metadata?.model, "m1");
});

test("版本候选提升：指定旧候选为当前不丢其他版本，独立分支不继承历史与任务", () => {
    const base = recordCommittedMediaVersion(imageNode({ content: "/v1", storageKey: "resource:v1", status: "success", taskId: "t1" }));
    const before = mediaVersionFieldsBeforeReplace(base);
    const second = recordCommittedMediaVersion({ ...base, metadata: { ...base.metadata, ...before, content: "/v2", storageKey: "resource:v2", taskId: "t2" } });
    const firstId = base.metadata!.mediaVersions![0].id;
    const promoted = adoptMediaVersion(second, firstId);
    assert.equal(promoted?.metadata?.content, "/v1");
    assert.equal(promoted?.metadata?.currentMediaVersionId, firstId);
    assert.equal(promoted?.metadata?.mediaVersions?.length, 2);
    const branch = createNodeFromMediaVersion(second, firstId, "branch-v1");
    assert.equal(branch?.id, "branch-v1");
    assert.equal(branch?.metadata?.content, "/v1");
    assert.equal(branch?.metadata?.mediaVersions, undefined);
    assert.equal(branch?.metadata?.taskId, undefined);
    assert.equal(branch?.metadata?.copiedFromNodeId, "img");
});

test("服务端分页历史合并后可切换、恢复参数与取出为节点，固定旧版不因本地30条上限丢失", () => {
    const base = recordCommittedMediaVersion(imageNode({ content: "/v1", storageKey: "resource:v1", status: "success", skill: undefined } as CanvasNodeData["metadata"]));
    const local = base.metadata!.mediaVersions!;
    const remote = {
        id: "remote-v45",
        number: 45,
        createdAt: "2026-01-01T00:00:00Z",
        source: "generate" as const,
        media: { content: "/old.png", storageKey: "resource:old", naturalWidth: 512, naturalHeight: 512 },
        generation: { prompt: "旧版提示词", model: "old-model", size: "1:1", quality: "high" },
        parentVersionId: local[0]?.id,
    };
    const merged = mergeMediaVersions(local, [remote, local[0]!]);
    assert.deepEqual(merged.map((version) => version.number), [1, 45]);
    const adopted = adoptMediaVersion(base, remote.id, [remote]);
    assert.equal(adopted?.metadata?.content, "/old.png");
    assert.equal(adopted?.metadata?.storageKey, "resource:old");
    assert.equal(adopted?.metadata?.currentMediaVersionId, remote.id);
    assert.equal(adopted?.metadata?.mediaVersions?.some((version) => version.id === remote.id), true);

    const restored = restoreGenerationConfigFromVersion(base, remote.id, undefined, [remote]);
    assert.deepEqual(restored.blockedReasons, []);
    assert.equal(restored.node.metadata?.model, "old-model");
    assert.equal(restored.node.metadata?.prompt, "旧版提示词");
    assert.equal(restored.node.metadata?.content, "/v1");

    const branch = createNodeFromMediaVersion(base, remote.id, "branch-node", [remote]);
    assert.equal(branch?.id, "branch-node");
    assert.equal(branch?.metadata?.content, "/old.png");
    assert.equal(branch?.metadata?.copiedFromNodeId, base.id);
    assert.equal(branch?.metadata?.mediaVersions, undefined);
});

test("版本候选数组可指定候选为当前或创建独立分支，不丢失候选与其余版本", () => {
    const base = recordCommittedMediaVersion(imageNode({ content: "/v1", storageKey: "resource:v1", status: "success", taskId: "t1" }));
    const version = base.metadata!.mediaVersions![0];
    const withCandidates: CanvasNodeData = {
        ...base,
        metadata: {
            ...base.metadata,
            mediaVersions: [
                {
                    ...version,
                    candidates: [
                        { outputIndex: 0, label: "候选1", media: { content: "/v1", storageKey: "resource:v1" } },
                        { outputIndex: 1, label: "候选2", media: { content: "/v2", storageKey: "resource:v2", naturalWidth: 800, naturalHeight: 600 } },
                    ],
                },
            ],
        },
    };
    const candidates = mediaVersionCandidates(withCandidates.metadata!.mediaVersions![0]);
    assert.equal(candidates.length, 2);
    assert.equal(mediaVersionWithCandidate(withCandidates.metadata!.mediaVersions![0], 1).media.storageKey, "resource:v2");
    const promoted = adoptMediaVersionCandidate(withCandidates, version.id, 1);
    assert.equal(promoted?.metadata?.content, "/v2");
    assert.equal(promoted?.metadata?.storageKey, "resource:v2");
    assert.equal(promoted?.metadata?.currentMediaVersionId, version.id);
    assert.equal(promoted?.metadata?.currentMediaCandidateIndex, 1);
    assert.equal(promoted?.metadata?.mediaVersions?.[0].candidates?.length, 2);
    const branch = createNodeFromMediaVersionCandidate(withCandidates, version.id, 1, "candidate-branch");
    assert.equal(branch?.id, "candidate-branch");
    assert.equal(branch?.metadata?.content, "/v2");
    assert.equal(branch?.metadata?.mediaVersions, undefined);
    assert.equal(branch?.metadata?.currentMediaCandidateIndex, undefined);
    assert.equal(branch?.metadata?.copiedFromNodeId, base.id);
});

test("本地超过 30 条时裁剪最早版本进入暂存区，登记后由服务端记录回写并清理暂存", () => {
    let node = imageNode({ content: "/v1", storageKey: "resource:v1", status: "success", taskId: "t0" });
    node = recordCommittedMediaVersion(node);
    for (let index = 2; index <= 35; index += 1) {
        const before = mediaVersionFieldsBeforeReplace(node);
        node = recordCommittedMediaVersion({
            ...node,
            metadata: { ...node.metadata, ...before, content: `/v${index}`, storageKey: `resource:v${index}`, status: "success", taskId: `t${index}` },
        });
    }
    assert.equal(node.metadata?.mediaVersions?.length, 30);
    assert.equal(node.metadata?.mediaVersionArchive?.length, 5);
    assert.deepEqual(node.metadata?.mediaVersionArchive?.map((version) => version.media.storageKey), ["resource:v1", "resource:v2", "resource:v3", "resource:v4", "resource:v5"]);
    assert.equal(node.metadata?.mediaVersionArchive?.[node.metadata.mediaVersionArchive.length - 1].id, node.metadata?.mediaVersions?.[0].parentVersionId);
    // 当前版本保留，暂存区与本地投影合起来覆盖完整 35 条链。
    assert.equal(node.metadata?.mediaVersions?.some((version) => version.id === node.metadata?.currentMediaVersionId), true);
    const pending = collectPendingMediaVersions(node);
    assert.equal(pending.length, 35);
    assert.deepEqual(pending.slice(0, 5).map((version) => version.media.storageKey), ["resource:v1", "resource:v2", "resource:v3", "resource:v4", "resource:v5"]);
    assert.deepEqual(pending.map((version) => version.number), Array.from({ length: 35 }, (_, index) => index + 1));
    // 服务端权威编号/时间回写到本地版本并移除已登记暂存项。
    const archiveId = pending[0].id;
    const localId = node.metadata!.mediaVersions![0].id;
    const serverRecords = [
        { ...pending[0], number: 101, createdAt: "2026-02-01T00:00:00Z" },
        { ...node.metadata!.mediaVersions![0], number: 31, createdAt: "2026-02-02T00:00:00Z" },
    ];
    const updated = applyRegisteredMediaVersions(node, serverRecords, [archiveId, localId]);
    assert.equal(updated.metadata?.mediaVersionArchive?.some((version) => version.id === archiveId), false);
    assert.equal(updated.metadata?.mediaVersions?.[0].number, 31);
    assert.equal(updated.metadata?.mediaVersions?.[0].createdAt, "2026-02-02T00:00:00Z");
    // 未变化的登记回写保持节点引用不变，避免弹窗重复触发同步。
    assert.equal(applyRegisteredMediaVersions(updated, [updated.metadata!.mediaVersions![0]], [localId]), updated);
});

test("跨端合并以服务端版本为准，采用远端旧版时裁剪项进入暂存而不丢历史", () => {
    let node = recordCommittedMediaVersion(imageNode({ content: "/v1", storageKey: "resource:v1", status: "success", taskId: "t1" }));
    const local = node.metadata!.mediaVersions!;
    const remoteCanonical = { ...local[0], number: 45, createdAt: "2026-01-02T00:00:00Z" };
    const merged = mergeMediaVersions(local, [remoteCanonical]);
    assert.equal(merged[0].number, 45);
    assert.equal(merged[0].createdAt, "2026-01-02T00:00:00Z");
    for (let index = 2; index <= 30; index += 1) {
        const before = mediaVersionFieldsBeforeReplace(node);
        node = recordCommittedMediaVersion({ ...node, metadata: { ...node.metadata, ...before, content: `/v${index}`, storageKey: `resource:v${index}`, taskId: `t${index}` } });
    }
    const remoteOld = {
        id: "remote-old",
        number: 0,
        createdAt: "2025-12-01T00:00:00Z",
        source: "generate" as const,
        media: { content: "/old", storageKey: "resource:old" },
    };
    const adopted = adoptMediaVersion(node, remoteOld.id, [remoteOld]);
    assert.equal(adopted?.metadata?.content, "/old");
    assert.equal(adopted?.metadata?.mediaVersions?.length, 30);
    assert.equal(adopted?.metadata?.mediaVersions?.some((version) => version.id === remoteOld.id), true);
    assert.equal(adopted?.metadata?.mediaVersionArchive?.length, 1);
    assert.equal(collectPendingMediaVersions(adopted).length, 31);
    // 候选提升与参数恢复不丢其他版本/候选。
    const withCandidate = adoptMediaVersionCandidate(
        {
            ...adopted!,
            metadata: {
                ...adopted!.metadata,
                mediaVersions: adopted!.metadata!.mediaVersions!.map((version, index) =>
                    index === 0 ? { ...version, candidates: [{ outputIndex: 0, media: version.media }, { outputIndex: 1, media: { content: "/cand", storageKey: "resource:cand" } }] } : version,
                ),
            },
        },
        adopted!.metadata!.mediaVersions![0].id,
        1,
    );
    assert.equal(withCandidate?.metadata?.storageKey, "resource:cand");
    assert.equal(withCandidate?.metadata?.currentMediaCandidateIndex, 1);
});

test("resetGenerationTaskMetadata 彻底清除全部 videoDraft* 运行态字段", () => {
    const reset = resetGenerationTaskMetadata(
        {
            status: "success",
            taskId: "t-draft-1",
            clientTaskId: "c-draft-1",
            videoDraft: true,
            videoDraftStage: "draft_ready",
            videoDraftSourceTaskId: "t-draft-1",
            videoDraftResolution: "1080p",
            videoDraftError: "超时",
            videoDraftReferenceOnly: true,
            prompt: "保留提示词",
        },
        "idle",
    );
    assert.equal(reset.status, "idle");
    assert.equal(reset.prompt, "保留提示词");
    assert.equal(reset.videoDraft, undefined);
    assert.equal(reset.videoDraftStage, undefined);
    assert.equal(reset.videoDraftSourceTaskId, undefined);
    assert.equal(reset.videoDraftResolution, undefined);
    assert.equal(reset.videoDraftError, undefined);
    assert.equal(reset.videoDraftReferenceOnly, undefined);
});

test("版本快照保存并恢复 mask 与 references，从无蒙版版本恢复参数时清除残留 mask 与 references", () => {
    const plain = recordCommittedMediaVersion(
        imageNode({
            content: "/v1",
            storageKey: "resource:v1",
            status: "success",
            prompt: "无蒙版生图",
            model: "m-plain",
            taskId: "t-plain",
        }),
    );
    const plainVersionId = plain.metadata!.mediaVersions![0]!.id;
    assert.equal(plain.metadata!.mediaVersions![0]!.generation?.mask, undefined);
    assert.equal(plain.metadata!.mediaVersions![0]!.generation?.references, undefined);

    const beforeEdit = mediaVersionFieldsBeforeReplace(plain);
    const masked = recordCommittedMediaVersion({
        ...plain,
        metadata: {
            ...plain.metadata,
            ...beforeEdit,
            content: "/v2",
            storageKey: "resource:v2",
            status: "success",
            prompt: "局部蒙版重绘",
            model: "m-edit",
            mask: "resource:region-mask-v2",
            references: ["resource:source-ref-v2"],
            taskId: "t-edit",
        },
    });
    const maskedVersion = masked.metadata!.mediaVersions![1]!;
    assert.equal(maskedVersion.generation?.mask, "resource:region-mask-v2");
    assert.deepEqual(maskedVersion.generation?.references, ["resource:source-ref-v2"]);

    // 从无蒙版 V1 恢复参数：必须清除当前节点残留的 mask 与 references，且保持当前媒体 V2 不变
    const restoredPlain = restoreGenerationConfigFromVersion(masked, plainVersionId);
    assert.deepEqual(restoredPlain.blockedReasons, []);
    assert.equal("mask" in (restoredPlain.node.metadata || {}), false);
    assert.equal("references" in (restoredPlain.node.metadata || {}), false);
    assert.equal(restoredPlain.node.metadata?.storageKey, "resource:v2");

    // 再从含蒙版 V2 恢复参数：准确还原 mask 与 references（且为独立深拷贝）
    const restoredMasked = restoreGenerationConfigFromVersion(restoredPlain.node, maskedVersion.id);
    assert.deepEqual(restoredMasked.blockedReasons, []);
    assert.equal(restoredMasked.node.metadata?.mask, "resource:region-mask-v2");
    assert.deepEqual(restoredMasked.node.metadata?.references, ["resource:source-ref-v2"]);
    assert.notEqual(restoredMasked.node.metadata?.references, maskedVersion.generation?.references);
});
