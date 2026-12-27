import { afterEach, beforeEach, test, vi } from "vitest";
import assert from "node:assert/strict";

import { createCanvasEditLeaseClient } from "./canvas-edit-leases";

beforeEach(() => {
    vi.useFakeTimers();
});

afterEach(() => {
    vi.useRealTimers();
});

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

test("公平交接：保存确认后主动让出已确认版本租约，新输入草稿在释放后重新申请", async () => {
    const actions: Array<{ action: string; token: string; version?: number }> = [];
    let resolveRelease: (() => void) | undefined;
    let tokenSeq = 0;
    const client = createCanvasEditLeaseClient({
        change: async (_canvasId, proof, action) => {
            actions.push({ action, token: proof.token });
            if (action === "acquire") {
                tokenSeq += 1;
                return {
                    serverTime: "2026-12-20T00:00:00.000Z",
                    lease: { nodeId: proof.nodeId, sessionId: proof.sessionId, expiresAt: "2099-01-01T00:00:00.000Z" },
                    token: `token-${tokenSeq}`,
                };
            }
            if (action === "release") {
                await new Promise<void>((resolve) => {
                    resolveRelease = resolve;
                });
                return { serverTime: "2026-12-20T00:00:00.000Z", released: true };
            }
            return { serverTime: "2026-12-20T00:00:00.000Z" };
        },
        now: () => Date.parse("2026-12-20T00:00:00.000Z"),
        scope: () => "u1",
        sessionId: () => "s1",
    });
    assert.equal(client.input("canvas", "node"), true);
    await vi.advanceTimersByTimeAsync(0);
    assert.equal(client.state("canvas", "node").typing, true);
    // 保存确认第 1 版后立即释放，即使此时已有第 2 版草稿。
    assert.equal(client.input("canvas", "node"), true);
    client.acknowledged("canvas", { node: 1 });
    await vi.advanceTimersByTimeAsync(0);
    assert.deepEqual(actions[1], { action: "release", token: "token-1" });
    assert.equal(client.pending("canvas", "node"), true);
    resolveRelease?.();
    await vi.advanceTimersByTimeAsync(0);
    await vi.advanceTimersByTimeAsync(0);
    assert.equal(actions[2]?.action, "acquire");
    const acquireAfterRelease = actions[2]!;
    assert.equal(acquireAfterRelease.token, "");
    assert.equal(client.pending("canvas", "node"), true);
    assert.equal(client.state("canvas", "node").error, undefined);
});

test("失效凭证重取与页面清理释放全部自有租约", async () => {    const actions: Array<{ action: string; token: string }> = [];
    let seq = 0;
    const client = createCanvasEditLeaseClient({
        change: async (_canvasId, proof, action) => {
            actions.push({ action, token: proof.token });
            if (action === "acquire") {
                seq += 1;
                return { serverTime: "2026-12-20T00:00:00.000Z", lease: { nodeId: proof.nodeId, sessionId: proof.sessionId, expiresAt: "2099-01-01T00:00:00.000Z" }, token: `t${seq}` };
            }
            return { serverTime: "2026-12-20T00:00:00.000Z", released: true };
        },
        now: () => Date.parse("2026-12-20T00:00:00.000Z"),
        scope: () => "u1",
        sessionId: () => "s1",
    });
    client.input("canvas", "node");
    await vi.advanceTimersByTimeAsync(0);
    client.invalidate("canvas", new Set(["node"]));
    await client.proofs("canvas", new Set(["node"]));
    assert.equal(actions.filter((item) => item.action === "acquire").length, 2);
    client.releaseAll("canvas");
    await vi.advanceTimersByTimeAsync(0);
    assert.equal(actions.at(-1)?.action, "release");
    assert.equal(actions.at(-1)?.token, "t2");
});

test("agentRejected 读取统一错误信封 data 中的活动摘要", () => {
    const client = createCanvasEditLeaseClient({
        change: async (_canvasId, proof) => ({
            serverTime: "2026-12-20T00:00:00.000Z",
            lease: { nodeId: proof.nodeId, sessionId: proof.sessionId, expiresAt: "2099-01-01T00:00:00.000Z" },
            token: "t1",
        }),
        now: () => Date.parse("2026-12-20T00:00:00.000Z"),
        scope: () => "u1",
        sessionId: () => "s1",
    });
    assert.equal(client.agentRejected("canvas", {
        reason: "canvas_agent_busy",
        data: { canvasId: "canvas", agent: { runId: "run-1", status: "running", cleanupPending: false } },
    }), true);
    assert.deepEqual(client.agent("canvas"), { runId: "run-1", status: "running", cleanupPending: false });
    assert.equal(client.agentRejected("canvas", {
        reason: "canvas_agent_busy",
        details: { canvasId: "canvas", agent: { runId: "run-1", status: "running", cleanupPending: false } },
    }), false);
});
