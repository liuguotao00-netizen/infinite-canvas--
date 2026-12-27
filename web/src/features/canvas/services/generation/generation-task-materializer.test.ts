import assert from "node:assert/strict";
import { test } from "vitest";

import { attachMessageEffectKey, attachNodeEffectKey, materializeEffectKey } from "@/shared/lib/generation-effect-keys";
import { createGenerationTaskMaterializer, createIdempotentMaterializeOutput, createMemoryGenerationTaskEffectStore } from "./generation-task-materializer";

test("effect keys stay unique across materialize, node, and message", () => {
    assert.equal(materializeEffectKey("task-1", 0, "user-a"), "materialize:user-a:task-1:0");
    assert.notEqual(materializeEffectKey("task-1", 0, "user-a"), materializeEffectKey("task-1", 1, "user-a"));
    assert.notEqual(materializeEffectKey("task-1", 0, "user-a"), materializeEffectKey("task-2", 0, "user-a"));
    assert.notEqual(materializeEffectKey("task-1", 0, "user-a"), materializeEffectKey("task-1", 0, "user-b"));
    assert.notEqual(attachNodeEffectKey("task-1", "node-a", 0, "user-a"), attachNodeEffectKey("task-1", "node-b", 0, "user-a"));
    assert.notEqual(attachNodeEffectKey("task-1", "node-a", 0, "user-a"), materializeEffectKey("task-1", 0, "user-a"));
    assert.equal(attachMessageEffectKey("task-1", "message-1", 1, "user-a"), "attach-message:user-a:task-1:message-1:1");
});

test("claim complete is idempotent and completed materialize reuses the claim without inserting", async () => {
    const effects = createMemoryGenerationTaskEffectStore({ now: () => 1_000, leaseMs: 30_000 });
    const effectKey = materializeEffectKey("task-1", 0);
    const first = await effects.claim(effectKey, "task-1");
    assert.equal(first.status, "claimed");
    if (first.status !== "claimed") return;
    const busy = await effects.claim(effectKey, "task-1");
    assert.equal(busy.status, "busy");
    await effects.complete(effectKey, "task-1", { materializedAssetId: "asset-1" }, first.binding);
    await effects.complete(effectKey, "task-1", { materializedAssetId: "asset-1" }, first.binding);
    const again = await effects.claim(effectKey, "task-1");
    assert.deepEqual(again, { status: "completed", result: { materializedAssetId: "asset-1" } });

    let inserts = 0;
    const materializer = createGenerationTaskMaterializer({
        effects,
        leaseHeartbeatMs: 60_000,
        materializeOutput: createIdempotentMaterializeOutput({
            async insertOrReturnAsset() {
                inserts += 1;
                return "asset-1";
            },
        }),
    });
    const task = { id: "task-1", status: "succeeded", outputs: [{ outputIndex: 0, mediaType: "image", providerArtifactRef: "resource:a" }] };
    const materialized = await materializer.materialize(task);
    assert.equal(inserts, 0);
    assert.equal(materialized.outputs?.[0]?.materializedAssetId, "asset-1");
    assert.equal(materialized.resultState, "READY");
});

test("already stamped materializedAssetId skips insert", async () => {
    const effects = createMemoryGenerationTaskEffectStore({ now: () => 2_000, leaseMs: 30_000 });
    let inserts = 0;
    const materializer = createGenerationTaskMaterializer({
        effects,
        leaseHeartbeatMs: 60_000,
        materializeOutput: createIdempotentMaterializeOutput({
            async insertOrReturnAsset(input) {
                inserts += 1;
                return input.output.materializedAssetId || "generation_missing";
            },
        }),
    });
    const task = {
        id: "task-be",
        status: "succeeded",
        outputs: [{ outputIndex: 0, mediaType: "image", providerArtifactRef: "resource:a", materializedAssetId: "generation_abc" }],
    };
    const materialized = await materializer.materialize(task);
    assert.equal(inserts, 0);
    assert.equal(materialized.outputs?.[0]?.materializedAssetId, "generation_abc");
    assert.equal(materialized.resultState, "READY");
});

test("a fresh effect inserts once and the next materialize reuses the claim", async () => {
    const effects = createMemoryGenerationTaskEffectStore({ now: () => 5_000, leaseMs: 30_000 });
    let inserts = 0;
    const materializer = createGenerationTaskMaterializer({
        effects,
        leaseHeartbeatMs: 60_000,
        materializeOutput: createIdempotentMaterializeOutput({
            async insertOrReturnAsset() {
                inserts += 1;
                return "asset-2";
            },
        }),
    });
    const task = {
        id: "task-2",
        status: "completed",
        outputs: [
            { outputIndex: 0, mediaType: "image", providerArtifactRef: "resource:a" },
            { outputIndex: 1, mediaType: "image", providerArtifactRef: "resource:b" },
        ],
    };
    const first = await materializer.materialize(task);
    assert.equal(inserts, 2);
    const second = await materializer.materialize(first);
    assert.equal(inserts, 2);
    assert.equal(second.outputs?.[0]?.materializedAssetId, "asset-2");
    assert.equal(second.outputs?.[1]?.materializedAssetId, "asset-2");
    const third = await materializer.materialize(task);
    assert.equal(inserts, 2);
    assert.equal(third.outputs?.[0]?.materializedAssetId, "asset-2");
});

test("materializer completes outputs idempotently", async () => {
    const effects = createMemoryGenerationTaskEffectStore({ now: () => 8_000, leaseMs: 30_000 });
    const materializer = createGenerationTaskMaterializer({
        effects,
        leaseHeartbeatMs: 60_000,
        materializeOutput: createIdempotentMaterializeOutput({
            async insertOrReturnAsset() {
                return "asset-3";
            },
        }),
    });
    const task = { id: "task-3", status: "succeeded", outputs: [{ outputIndex: 0, mediaType: "image", materializedAssetId: "asset-3" }] };
    const result = await materializer.materialize(task);
    assert.equal(result.outputs?.[0]?.materializedAssetId, "asset-3");
});
