import { expect, test } from "vitest";

import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata, type CanvasProject } from "@/shared/types/canvas";
import { applyCanvasHistoryPatch, createCanvasHistoryPatch } from "@/features/canvas/lib/canvas-history";
import { applyCanvasOperationsToProject, buildCanvasOperations } from "@/features/canvas/lib/canvas-operations";
import { commitCanvasGenerationResult } from "@/features/canvas/lib/canvas-generation-result";
import { parseCanvasStorageDocument, serializeCanvasStorageDocument } from "@/features/canvas/lib/canvas-storage-document";
import { synchronizeGenerationSpec } from "@/features/canvas/lib/generation-contract";
import { mergeRemoteCanvasSnapshot } from "@/features/canvas/services/sync/hydrate";
import { normalizeCanvasNodeMetadata, normalizeCanvasProject } from "@/features/canvas/lib/canvas-metadata";

const fullMetadata: CanvasNodeMetadata = {
    prompt: "提示词",
    previewContent: "  https://cdn.example/preview.png  ",
    waveformVersion: 2,
    waveform: Array(64).fill(0.5),
    imageSizeSource: "reference",
    subtitleEntries: [
        { index: 1, startMs: 0, endMs: 1200, text: "  字幕一  " },
        { index: 0, startMs: 2000, endMs: 1000, text: "无效时间" },
        { index: 3, startMs: 1500, endMs: 2600, text: "   " },
    ],
    subtitleStyle: {
        fontSize: 22,
        color: "#ffffff",
        position: "top",
        highlightEnabled: false,
        highlightBackgroundColor: "#111111",
        highlightTextColor: "#ffd54a",
        highlightPaddingX: 6,
        highlightPaddingY: 2,
        highlightRadius: 4,
        highlightAnimation: "wipe",
        maxCharsPerEntry: 80,
        autoResegment: false,
    },
    videoEnhance: { sourceNodeId: "src", model: "enhance", resolution: "1080p", fps: 30, bitrateLevel: "high", bitrate: 8_000_000 },
    videoDepth: { sourceNodeId: "src", model: "depth", extra: "ignored" } as CanvasNodeMetadata["videoDepth"],
    layerDecomposition: { sourceNodeId: "src", canvas: { width: 1024, height: 768 } },
    imageLayerWorkflow: { sourceNodeId: "src", startedAt: "2026-01-01T00:00:00Z", stage: "extract", total: 3, plannerModel: "planner", planningTaskId: "task-1" },
    experimentalLayerPlan: {
        sourceNodeId: "src",
        requests: [
            { nodeId: "layer-1", target: "主体", removeFromBackground: true, generation: { prompt: " 主体 ", background: "opaque" } },
            { nodeId: "layer-2", target: "背景", generation: { prompt: "背景", background: "transparent" } },
        ],
        composedSignature: "sig-1",
        progress: "2/2",
    },
    generationFailure: { code: "content_filtered", retryable: false, promptFingerprint: "4:abc" },
    inputSnapshot: {
        fingerprint: "snap-fp-1",
        prompt: "提示词",
        model: "model-a@ch-a",
        parameters: "[]",
        entries: [{ role: "reference", order: 0, kind: "image", nodeId: "up-1", resourceId: "resource:up-1", resolution: "latest" }],
    },
    deliveryReceipt: {
        receiptKey: "task|task-1|0|replace|n1|resource:up-1",
        sourceKind: "task",
        taskId: "task-1",
        outputIndex: 0,
        targetNodeId: "n1",
        intent: "replace",
        resourceKey: "resource:up-1",
        createdAt: "2026-01-01T00:00:00Z",
    },
};

function node(metadata: CanvasNodeMetadata | undefined = {}): CanvasNodeData {
    return { id: "n1", type: CanvasNodeType.Video, title: "节点", position: { x: 0, y: 0 }, width: 320, height: 180, metadata };
}

function project(metadata?: CanvasNodeMetadata): CanvasProject {
    return {
        id: "p1",
        title: "项目",
        revision: 1,
        createdAt: "2026-01-01T00:00:00Z",
        updatedAt: "2026-01-01T00:00:00Z",
        nodes: [node(metadata)],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "lines",
        showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: false, width: 390 },
    };
}

test("媒体元数据在领域层集中规范化并对非法输入幂等收敛", () => {
    const normalized = normalizeCanvasNodeMetadata(fullMetadata);
    expect(normalized.previewContent).toBe("https://cdn.example/preview.png");
    expect(normalized.waveformVersion).toBe(2);
    expect(normalized.waveform).toHaveLength(64);
    expect(normalized.subtitleEntries).toEqual([{ index: 1, startMs: 0, endMs: 1200, text: "字幕一" }]);
    expect(normalized.subtitleStyle).toMatchObject({ position: "top", highlightAnimation: "wipe", maxCharsPerEntry: 60, autoResegment: false });
    expect(normalized.videoEnhance).toEqual({ sourceNodeId: "src", model: "enhance", resolution: "1080p", fps: 30, bitrateLevel: "high", bitrate: 8_000_000 });
    expect(normalized.videoDepth).toEqual({ sourceNodeId: "src", model: "depth" });
    expect(normalized.layerDecomposition).toEqual({ sourceNodeId: "src", canvas: { width: 1024, height: 768 } });
    expect(normalized.imageLayerWorkflow).toMatchObject({ sourceNodeId: "src", stage: "extract", total: 3, planningTaskId: "task-1" });
    expect(normalized.experimentalLayerPlan?.requests).toHaveLength(2);
    expect(normalized.experimentalLayerPlan?.requests[0]?.generation).toEqual({ prompt: "主体", background: "opaque" });
    expect(normalized.generationFailure).toEqual({ code: "content_filtered", retryable: false, promptFingerprint: "4:abc" });
    expect(normalized.inputSnapshot).toEqual(fullMetadata.inputSnapshot);
    expect(normalized.deliveryReceipt).toEqual(fullMetadata.deliveryReceipt);
    expect(normalizeCanvasNodeMetadata(normalized)).toBe(normalized);

    const cleaned = normalizeCanvasNodeMetadata({
        previewContent: "   ",
        waveformVersion: -1,
        waveform: [0.5, 0.4] as unknown as number[],
        imageSizeSource: "legacy" as CanvasNodeMetadata["imageSizeSource"],
        subtitleEntries: "bad" as unknown as CanvasNodeMetadata["subtitleEntries"],
        subtitleStyle: { fontSize: -5, position: "left", highlightAnimation: "bounce", custom: "keep" } as unknown as CanvasNodeMetadata["subtitleStyle"],
        videoEnhance: { sourceNodeId: "", model: "m", resolution: "1080p" } as CanvasNodeMetadata["videoEnhance"],
        videoDepth: { sourceNodeId: "src" } as CanvasNodeMetadata["videoDepth"],
        layerDecomposition: { sourceNodeId: "" } as CanvasNodeMetadata["layerDecomposition"],
        imageLayerWorkflow: { sourceNodeId: "src", startedAt: "", stage: "planning", plannerModel: "m" } as CanvasNodeMetadata["imageLayerWorkflow"],
        experimentalLayerPlan: { sourceNodeId: "src", requests: [] },
        generationFailure: { retryable: "yes" } as unknown as CanvasNodeMetadata["generationFailure"],
        inputSnapshot: { fingerprint: "", entries: "bad", prompt: 1 } as unknown as CanvasNodeMetadata["inputSnapshot"],
        deliveryReceipt: { receiptKey: "", sourceKind: "legacy", intent: "bad" } as unknown as CanvasNodeMetadata["deliveryReceipt"],
        preserved: "unknown",
    } as CanvasNodeMetadata & { preserved: string });
    expect(cleaned.previewContent).toBeUndefined();
    expect(cleaned.waveformVersion).toBeUndefined();
    expect(cleaned.waveform).toBeUndefined();
    expect(cleaned.imageSizeSource).toBeUndefined();
    expect(cleaned.subtitleEntries).toBeUndefined();
    expect(cleaned.subtitleStyle).toMatchObject({ fontSize: 1, position: "bottom", highlightAnimation: "pop", maxCharsPerEntry: 35 });
    expect(cleaned.videoEnhance).toBeUndefined();
    expect(cleaned.videoDepth).toBeUndefined();
    expect(cleaned.layerDecomposition).toBeUndefined();
    expect(cleaned.imageLayerWorkflow).toBeUndefined();
    expect(cleaned.experimentalLayerPlan).toBeUndefined();
    expect(cleaned.generationFailure).toBeUndefined();
    expect(cleaned.inputSnapshot).toBeUndefined();
    expect(cleaned.deliveryReceipt).toBeUndefined();
    expect((cleaned as unknown as { preserved?: string }).preserved).toBe("unknown");
});

test("媒体元数据经本地持久化、远端补丁、合并回读、生成契约与结果提交保持往返", async () => {
    const base = project({ prompt: "旧", status: "idle" });
    const normalized = normalizeCanvasNodeMetadata(fullMetadata);
    const changed = { ...base, nodes: [{ ...base.nodes[0]!, metadata: { ...normalized, status: "success" as const } }] };
    const ops = buildCanvasOperations(base, changed);
    const remote = applyCanvasOperationsToProject(base, JSON.parse(JSON.stringify(ops)), 2);
    const read = mergeRemoteCanvasSnapshot([base], [remote]).merged[0]!;
    expect(read.nodes[0]?.metadata).toMatchObject({
        previewContent: "https://cdn.example/preview.png",
        waveformVersion: 2,
        subtitleEntries: [{ index: 1, startMs: 0, endMs: 1200, text: "字幕一" }],
        videoEnhance: normalized.videoEnhance,
        videoDepth: normalized.videoDepth,
        layerDecomposition: normalized.layerDecomposition,
        imageLayerWorkflow: normalized.imageLayerWorkflow,
        experimentalLayerPlan: normalized.experimentalLayerPlan,
        generationFailure: normalized.generationFailure,
        inputSnapshot: normalized.inputSnapshot,
        deliveryReceipt: normalized.deliveryReceipt,
        imageSizeSource: "reference",
    });

    const document = parseCanvasStorageDocument(serializeCanvasStorageDocument({
        state: { projects: [project({ ...fullMetadata, previewContent: "  preview  " })] },
        version: 1,
        storageRevision: 2,
        tombstones: { projects: {}, nodes: {}, connections: {}, sessions: {}, messages: {} },
    }));
    expect(document.state.projects[0]?.nodes[0]?.metadata?.previewContent).toBe("preview");

    const synced = synchronizeGenerationSpec(node(normalized), { composerContent: "新提示词" });
    expect(synced.metadata?.previewContent).toBe("https://cdn.example/preview.png");
    expect(synced.metadata?.experimentalLayerPlan?.requests).toHaveLength(2);
    expect(synced.metadata?.generationFailure?.promptFingerprint).toBe("4:abc");

    const before = { ...node({ previewContent: "old" }), metadata: { ...fullMetadata, previewContent: "old" } };
    const result: CanvasNodeData = {
        ...before,
        metadata: {
            ...before.metadata,
            content: "https://cdn.example/out.png",
            previewContent: "https://cdn.example/out-preview.png",
            status: "success",
            generationFailure: undefined,
            videoEnhance: { sourceNodeId: "src", model: "enhance", resolution: "4k" },
        },
    };
    const committed = commitCanvasGenerationResult([before], before, result, "task-1");
    expect(committed[0]?.metadata?.previewContent).toBe("https://cdn.example/out-preview.png");
    expect(committed[0]?.metadata?.videoEnhance?.resolution).toBe("4k");
    expect(committed[0]?.metadata?.layerDecomposition).toEqual(fullMetadata.layerDecomposition);
    expect(committed[0]?.metadata?.generationFailure).toBeUndefined();
});

test("新增媒体字段通过增量历史完整撤销与重做", () => {
    const normalized = normalizeCanvasNodeMetadata(fullMetadata);
    const base = project({ content: "a" });
    const changed = project({ ...normalized, content: "b" });
    const patch = createCanvasHistoryPatch(base, changed);
    const fields = patch.nodes[0]?.fields?.map((field) => field.path) || [];
    expect(fields).toEqual(expect.arrayContaining([
        "metadata.previewContent",
        "metadata.waveformVersion",
        "metadata.subtitleEntries",
        "metadata.subtitleStyle",
        "metadata.videoEnhance",
        "metadata.videoDepth",
        "metadata.layerDecomposition",
        "metadata.imageLayerWorkflow",
        "metadata.experimentalLayerPlan",
        "metadata.generationFailure",
        "metadata.imageSizeSource",
    ]));
    const undone = applyCanvasHistoryPatch(changed, patch, "undo");
    expect(undone.ok).toBe(true);
    if (!undone.ok) return;
    expect(undone.project.nodes[0]?.metadata?.previewContent).toBeUndefined();
    expect(undone.project.nodes[0]?.metadata?.experimentalLayerPlan).toBeUndefined();
    expect(undone.project.nodes[0]?.metadata?.generationFailure).toBeUndefined();
    const redone = applyCanvasHistoryPatch(undone.project, patch, "redo");
    expect(redone.ok).toBe(true);
    if (!redone.ok) return;
    expect(redone.project.nodes[0]?.metadata?.previewContent).toBe("https://cdn.example/preview.png");
    expect(redone.project.nodes[0]?.metadata?.subtitleEntries).toHaveLength(1);
    expect(redone.project.nodes[0]?.metadata?.videoDepth).toEqual({ sourceNodeId: "src", model: "depth" });
    expect(redone.project.nodes[0]?.metadata?.generationFailure).toEqual({ code: "content_filtered", retryable: false, promptFingerprint: "4:abc" });
});

test("项目规范化保持未变化项目引用并覆盖节点字段", () => {
    const base = project({ content: "a" });
    expect(normalizeCanvasProject(base)).toBe(base);
    const dirty = project({ previewContent: "  preview  ", imageSizeSource: "legacy" as CanvasNodeMetadata["imageSizeSource"] });
    const normalized = normalizeCanvasProject(dirty);
    expect(normalized).not.toBe(dirty);
    expect(normalized.nodes[0]?.metadata?.previewContent).toBe("preview");
    expect(normalized.nodes[0]?.metadata?.imageSizeSource).toBeUndefined();
});
