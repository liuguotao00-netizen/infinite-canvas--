import assert from "node:assert/strict";
import { test } from "vitest";

import { canvasAgentAllowsArrangement, canvasAgentSystemPrompt, createCanvasAgentState, executeActions } from "./canvas-agent-action-runtime";

test("Codex 动作运行时执行工具并回传终态事件/状态", async () => {
    const events: Array<{ tool?: { name?: string; status?: string; outcome?: string } }> = [];
    const state = createCanvasAgentState();
    const result = await executeActions(
        [{ id: "c1", name: "set_agent_state", arguments: { phase: "script", brief: "测试" } }],
        state,
        async () => ({ ok: true }),
        undefined,
        (event) => events.push(event),
    );
    assert.equal(result.items.length, 1);
    assert.equal(result.items[0]?.result.ok, true);
    assert.equal(result.state.phase, "script");
    assert.equal(events[0]?.tool?.status, "running");
    assert.equal(events[1]?.tool?.status, "completed");
    assert.equal(events[1]?.tool?.outcome, "completed");
});

test("Codex set_agent_state 以服务端返回的受校验状态为准而不是本地参数覆盖", async () => {
    const state = createCanvasAgentState();
    const result = await executeActions(
        [{ id: "c-state", name: "set_agent_state", arguments: { phase: "script", brief: "本地", workVersion: 2 } }],
        state,
        async () => ({ ok: true, workVersion: 3, state: { phase: "video", brief: "服务端", targetDurationSeconds: 15, approvedNodeIds: ["n1"], referenceNodeIds: [] } }),
    );
    assert.equal(result.state.phase, "video");
    assert.equal(result.state.brief, "服务端");
    assert.equal(result.state.targetDurationSeconds, 15);
    assert.deepEqual(result.state.approvedNodeIds, ["n1"]);
});

test("Codex 等待审批与 approval_deferred 不是失败卡", async () => {
    const waitingEvents: Array<{ tool?: { status?: string; pendingCode?: string; errorClass?: string } }> = [];
    await executeActions(
        [{ id: "c2", name: "generate_image", arguments: {} }],
        createCanvasAgentState(),
        async () => ({ ok: false, code: "waiting_approval", message: "等待审批" }),
        undefined,
        (event) => waitingEvents.push(event),
    );
    assert.equal(waitingEvents.at(-1)?.tool?.status, "pending");
    assert.equal(waitingEvents.at(-1)?.tool?.pendingCode, "waiting_approval");
    assert.equal(waitingEvents.at(-1)?.tool?.errorClass, undefined);

    const deferredEvents: Array<{ tool?: { status?: string; deferredCode?: string; requiredAction?: string } }> = [];
    await executeActions(
        [{ id: "c3", name: "generate_image", arguments: {} }],
        createCanvasAgentState(),
        async () => ({ ok: false, code: "approval_deferred" }),
        undefined,
        (event) => deferredEvents.push(event),
    );
    assert.equal(deferredEvents.at(-1)?.tool?.status, "deferred");
    assert.equal(deferredEvents.at(-1)?.tool?.deferredCode, "approval_deferred");
    assert.equal(deferredEvents.at(-1)?.tool?.requiredAction, "resend");

    const reviewEvents: Array<{ label?: string; tool?: { status?: string; pendingCode?: string; errorClass?: string } }> = [];
    await executeActions(
        [{ id: "c4", name: "generate_video", arguments: {} }],
        createCanvasAgentState(),
        async () => ({ ok: false, code: "needs_review", pending: true, pendingCode: "needs_review", message: "执行结果待核对" }),
        undefined,
        (event) => reviewEvents.push(event),
    );
    assert.equal(reviewEvents.at(-1)?.tool?.status, "pending");
    assert.equal(reviewEvents.at(-1)?.tool?.pendingCode, "needs_review");
    assert.equal(reviewEvents.at(-1)?.tool?.errorClass, undefined);
    assert.match(reviewEvents.at(-1)?.label || "", /结果核对/);
});

test("Codex 查询工具事件保留安全请求参数与白名单回执，不写入原始回包", async () => {
    const events: Array<{ tool?: { arguments?: Record<string, unknown>; receipt?: { facts: string[] } } }> = [];
    await executeActions(
        [{ id: "c5", name: "get_canvas_summary", arguments: {} }],
        createCanvasAgentState(),
        async () => ({
            ok: true,
            project: { id: "project-secret", title: "Codex 画布" },
            nodes: [{ id: "node-secret", type: "text", title: "原始标题" }, { id: "node-2", type: "image", title: "主图" }],
            connections: [{ id: "conn-secret" }],
            selectedNodeIds: [],
            rawPayload: { token: "secret-token" },
        }),
        undefined,
        (event) => events.push(event),
    );
    const tool = events.at(-1)?.tool;
    assert.deepEqual(tool?.arguments, {});
    assert.ok(tool?.receipt?.facts.some((fact) => fact.includes("画布「Codex 画布」：2 个节点、1 条连线、选中 0 个节点")));
    assert.ok(tool?.receipt?.facts.some((fact) => fact.includes("节点类型：图片 1、文本 1")));
    assert.doesNotMatch(JSON.stringify(tool?.receipt), /project-secret|node-secret|conn-secret|原始标题|secret-token|rawPayload/);
});

test("Codex 整理画布判定与系统提示词保持独立", () => {
    assert.equal(canvasAgentAllowsArrangement("帮我整理画布"), true);
    assert.equal(canvasAgentAllowsArrangement("不要整理画布"), false);
    assert.equal(canvasAgentSystemPrompt({ systemPrompts: { text: "系统" } }, "用户"), "系统\n\n用户");
});
