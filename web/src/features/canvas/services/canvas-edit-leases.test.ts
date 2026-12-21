import { test } from "vitest";
import assert from "node:assert/strict";

import { createCanvasEditLeaseClient } from "./canvas-edit-leases";

test("per-node lease subscription only notifies the edited node", async () => {
    const client = createCanvasEditLeaseClient({
        change: async (_canvasId, proof) => ({
            serverTime: new Date().toISOString(),
            lease: { nodeId: proof.nodeId, sessionId: proof.sessionId, expiresAt: new Date(Date.now() + 60_000).toISOString() },
            token: "lease-token",
        }),
        now: () => Date.now(),
        scope: () => "u1",
        sessionId: () => "s1",
    });
    let nodeA = 0;
    let nodeB = 0;
    const unsubscribeA = client.subscribeTarget("canvas", "a", () => { nodeA += 1; });
    client.subscribeTarget("canvas", "b", () => { nodeB += 1; });
    assert.equal(client.input("canvas", "a"), true);
    await Promise.resolve();
    await Promise.resolve();
    assert.ok(nodeA > 0);
    assert.equal(nodeB, 0);
    unsubscribeA();
    const before = nodeA;
    assert.equal(client.input("canvas", "a"), true);
    assert.equal(nodeA, before);
});
