import assert from "node:assert/strict";
import test from "node:test";

import { attachMessageEffectKey, attachNodeEffectKey, createGenerationTaskMaterializer, createIdempotentMaterializeOutput, createMemoryGenerationTaskEffectStore, materializeEffectKey } from "./generation-task-materializer";

test("effect keys stay unique across materialize, node, and message", () => {
    assert.equal(materializeEffectKey("task-1", 0), "materialize:task-1:0");
    assert.notEqual(materializeEffectKey("task-1", 0), materializeEffectKey("task-1", 1));
    assert.notEqual(materializeEffectKey("task-1", 0), materializeEffectKey("task-2", 0));
    assert.notEqual(attachNodeEffectKey("task-1", "node-a", 0), attachNodeEffectKey("task-1", "node-b", 0));
    assert.notEqual(attachNodeEffectKey("task-1", "node-a", 0), materializeEffectKey("task-1", 0));
    assert.equal(attachMessageEffectKey("task-1", "message-1", 1), "attach-message:task-1:message-1:1");
});

test("claim complete is idempotent and a second materialize does not insert again", async () => {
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
    const task = { id: "task-1", status: "succeeded", outputs: [{ outputIndex: 0, mediaType: "image", url: "https://cdn.example/a.png" }] };
    const materialized = await materializer.materialize(task);
    assert.equal(inserts, 0);
    assert.equal(materialized.outputs?.[0]?.materializedAssetId, "asset-1");
    assert.equal(materialized.resultState, "READY");
});

test("a fresh effect inserts once and the next materialize reuses it", async () => {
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
            { outputIndex: 0, mediaType: "image", url: "https://cdn.example/a.png" },
            { outputIndex: 1, mediaType: "image", url: "https://cdn.example/b.png" },
        ],
    };
    const first = await materializer.materialize(task);
    const second = await materializer.materialize(first);
    assert.equal(inserts, 2);
    assert.equal(second.outputs?.[0]?.materializedAssetId, "asset-2");
    assert.equal(second.outputs?.[1]?.materializedAssetId, "asset-2");
    const third = await materializer.materialize(task);
    assert.equal(inserts, 2);
    assert.equal(third.outputs?.[0]?.materializedAssetId, "asset-2");
});
