import assert from "node:assert/strict";
import { test, vi } from "vitest";

import { parseBackendGenerationResult, sliceGenerationResultJson, stringifyGenerationResultJson } from "@/shared/api/generation-task/generation-task-media";
import type { Asset } from "@/shared/types/asset";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { createCanvasMediaAssetService } from "../canvas-media-assets";
import { createGenerationTaskAssets } from "./generation-task-assets";
import { projectGenerationTaskResult } from "./generation-task-asset-helpers";

test("projectGenerationTaskResult maps resultJson.media[] into pointer outputs", () => {
    const task = projectGenerationTaskResult({
        id: "task-1",
        status: "succeeded",
        resultJson: JSON.stringify({
            media: [
                { mediaType: "image", storageKey: "resource:a", width: 1024, height: 768, mimeType: "image/png" },
                { mediaType: "image", storageKey: "resource:b", width: 512, height: 512, mimeType: "image/webp" },
            ],
        }),
    });
    assert.equal(task.outputs?.length, 2);
    assert.equal(task.outputs?.[0]?.mediaType, "image");
    assert.equal(task.outputs?.[0]?.providerArtifactRef, "resource:a");
    assert.equal(task.outputs?.[1]?.providerArtifactRef, "resource:b");
    assert.equal(task.outputs?.[0]?.materializedAssetId, undefined);
    assert.equal(task.resultState, "PENDING_MATERIALIZATION");
});

test("projectGenerationTaskResult maps a video media item", () => {
    const task = projectGenerationTaskResult({
        id: "task-v",
        status: "succeeded",
        resultJson: JSON.stringify({
            media: [{ mediaType: "video", storageKey: "resource:v", mimeType: "video/mp4", durationMs: 4000 }],
        }),
    });
    assert.equal(task.outputs?.length, 1);
    assert.equal(task.outputs?.[0]?.mediaType, "video");
    assert.equal(task.outputs?.[0]?.providerArtifactRef, "resource:v");
});

test("parseBackendGenerationResult ignores leftover images[] and only keeps media[]", () => {
    const parsed = parseBackendGenerationResult({
        resultJson: JSON.stringify({
            images: [{ dataUrl: "https://old.example/a.png" }],
            media: [{ mediaType: "image", storageKey: "resource:a" }],
        }),
    });
    assert.deepEqual(parsed.media, [{ mediaType: "image", storageKey: "resource:a" }]);
    assert.equal("images" in parsed, false);
});

test("sliceGenerationResultJson keeps a single media item as resultJson", () => {
    const resultJson = stringifyGenerationResultJson({
        mode: "image",
        media: [
            { mediaType: "image", storageKey: "resource:a", width: 1024 },
            { mediaType: "image", storageKey: "resource:b", width: 512 },
        ],
    });
    const sliced = sliceGenerationResultJson(resultJson, 1, "image");
    assert.equal(sliced, stringifyGenerationResultJson({
        mode: "image",
        media: [{ mediaType: "image", storageKey: "resource:b", width: 512 }],
    }));
    const parsed = parseBackendGenerationResult({ resultJson: sliced });
    assert.equal(parsed.media?.length, 1);
    assert.equal(parsed.media?.[0]?.storageKey, "resource:b");
});

test("ensureCanvasNodeAsset 命中已在云端基线且无字段变更的素材时，不空转全量 saveRemoteUserDataNow", async () => {
    const existingAsset = {
        id: "ua-synced-1",
        kind: "image",
        title: "已同步图片",
        coverUrl: "/api/v1/resources/r1/file",
        tags: ["生成"],
        category: "material",
        status: "confirmed",
        source: "Canvas",
        createdAt: "2026-12-29T10:00:00Z",
        updatedAt: "2026-12-29T10:00:00Z",
        metadata: { resourceKey: "resource:r1", taskId: "task-1", outputIndex: 0 },
        data: { dataUrl: "/api/v1/resources/r1/file", storageKey: "resource:r1", width: 100, height: 100, bytes: 10, mimeType: "image/png" },
    } as unknown as Asset;
    const assets: Asset[] = [existingAsset];
    const assetPort = {
        getAssets: () => assets,
        addAsset: vi.fn(),
        updateAsset: vi.fn(),
        getTombstones: () => ({}),
        readTombstones: async () => ({}),
        flushPersistence: async () => undefined,
    };
    const saveRemoteUserDataNow = vi.fn(async () => undefined);
    const userDataSync = {
        loadAssetsForUse: vi.fn(async () => undefined),
        hasRemoteUserDataSyncSession: () => true,
        localUnsyncedAssets: () => [],
        saveRemoteUserDataNow,
    };
    const mediaAssets = createCanvasMediaAssetService({ assets: assetPort as never, scope: () => "user:u1" });
    const runtime = createGenerationTaskAssets({ asset: assetPort, canvas: {} as never, plugin: {} as never } as never, userDataSync as never, mediaAssets);

    const node: CanvasNodeData = {
        id: "node-1",
        type: CanvasNodeType.Image,
        title: "已同步图片",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: {
            taskId: "task-1",
            assetId: "ua-synced-1",
            content: "/api/v1/resources/r1/file",
            storageKey: "resource:r1",
            status: "success",
        },
    };

    const result = await runtime.ensureCanvasNodeAsset({
        canvasId: "canvas-1",
        node,
        source: "canvas-generation",
        taskId: "task-1",
    });

    assert.deepEqual(result, { assetId: "ua-synced-1", created: false, syncPending: false });
    assert.equal(saveRemoteUserDataNow.mock.calls.length, 0);
});
