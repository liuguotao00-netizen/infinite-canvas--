import { expect, test } from "vitest";

import type { CanvasNodeData } from "@/shared/types/canvas";
import { replaceMediaMetadata } from "./canvas-media-replace";

test("替换媒体清除旧任务身份、交付回执、派生缓存与资源绑定残留，再写入新媒体字段", () => {
    const previous: CanvasNodeData["metadata"] = {
        prompt: "保留提示词",
        composerContent: "保留组装提示词",
        content: "https://cdn.example/old.png",
        storageKey: "image:u1:old",
        status: "success",
        taskId: "task-old",
        clientTaskId: "client-old",
        taskBackend: "workflow",
        assetId: "asset-old",
        previewContent: "https://cdn.example/preview-old.png",
        errorDetails: "旧错误",
        generationFailure: { code: "content_filtered", retryable: false },
        generationEffectKeys: ["task-old:n1"],
        deliveryReceipt: { receiptKey: "old", sourceKind: "task", outputIndex: 0, targetNodeId: "n1", intent: "replace", createdAt: "2026-01-01T00:00:00Z" },
        inputSnapshot: { fingerprint: "old", entries: [], prompt: "old" },
        startedAt: 1,
        durationMs: 5000,
        waveform: [1, 2],
        waveformVersion: 2,
        subtitleEntries: [{ index: 1, startMs: 0, endMs: 1000, text: "字幕" }],
        videoDraft: true,
        videoDraftStage: "draft_ready",
        videoDraftSourceTaskId: "draft-old",
        videoDraftResolution: "1080p",
        videoDraftError: "上次升成片失败",
        videoDraftReferenceOnly: true,
        videoEnhance: { sourceNodeId: "src", model: "m", resolution: "1080p" },
        imageLayerGroup: { layers: [{ nodeId: "layer", visible: true }] },
        mediaRecipe: { version: 1, sourceNodeId: "n1", steps: [] } as never,
        mediaVersions: [{ id: "v1", number: 1, createdAt: "2026-01-01T00:00:00Z", source: "generate", media: {} }],
        currentMediaVersionId: "v1",
        imageRotation: { quarterTurns: 1, original: { content: "x", width: 10, height: 10 } },
        isBatchRoot: true,
        batchChildIds: ["a"],
        primaryImageId: "a",
        fileUpload: "uploading",
        panoramaSourcePrompt: "旧全景",
        panoramaProjection: "equirectangular",
        references: ["resource:ref-old"],
        mask: "resource:mask-old",
    };
    const next = replaceMediaMetadata(previous, {
        content: "https://cdn.example/new.png",
        storageKey: "image:u1:new",
        status: "success",
        bytes: 42,
        mimeType: "image/png",
        naturalWidth: 20,
        naturalHeight: 10,
    }, { clearGenerationConfig: true });
    for (const key of [
        "taskId", "clientTaskId", "taskBackend", "assetId", "previewContent", "errorDetails", "generationFailure",
        "generationEffectKeys", "deliveryReceipt", "inputSnapshot", "startedAt", "durationMs", "waveform",
        "waveformVersion", "subtitleEntries", "videoDraft", "videoDraftStage", "videoDraftSourceTaskId", "videoDraftResolution", "videoDraftError", "videoDraftReferenceOnly", "videoEnhance", "imageLayerGroup",
        "mediaRecipe", "imageRotation", "isBatchRoot", "batchChildIds", "primaryImageId", "fileUpload", "panoramaSourcePrompt",
        "panoramaProjection", "references", "mask",
    ] as const) {
        expect(next[key], key).toBeUndefined();
    }
    expect(next.content).toBe("https://cdn.example/new.png");
    expect(next.storageKey).toBe("image:u1:new");
    expect(next.bytes).toBe(42);
    expect(next.prompt).toBe("保留提示词");
    expect(next.composerContent).toBe("保留组装提示词");
    expect(next.mediaVersions).toHaveLength(1);
});

test("全景图替换保留全景尺寸与来源字段，但清理派生结果与任务残留", () => {
    const next = replaceMediaMetadata(
        { panoramaSourcePrompt: "全景提示词", size: "16:9", model: "img", taskId: "old", content: "old", storageKey: "resource:old" },
        { content: "new", storageKey: "resource:new", status: "success" },
        { keepPanorama: true, clearGenerationConfig: false },
    );
    expect(next).toMatchObject({ panoramaSourcePrompt: "全景提示词", size: "16:9", model: "img", content: "new", storageKey: "resource:new" });
    expect(next.taskId).toBeUndefined();
});
