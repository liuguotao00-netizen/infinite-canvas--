import assert from "node:assert/strict";
import { test } from "vitest";

import { parseBackendGenerationResult, sliceGenerationResultJson, stringifyGenerationResultJson } from "@/shared/api/generation-task/generation-task-media";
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
