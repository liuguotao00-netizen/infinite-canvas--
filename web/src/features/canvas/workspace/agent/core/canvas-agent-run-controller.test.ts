import { beforeEach, describe, expect, test, vi } from "vitest";

const api = vi.hoisted(() => ({
    createCanvasAgentRun: vi.fn(),
    cancelCanvasAgentRun: vi.fn(),
    getCanvasAgentRun: vi.fn(),
    subscribeCanvasAgentRunEvents: vi.fn(),
}));

vi.mock("@/features/canvas/services/api/agent-run", () => api);

import { CanvasAgentRunController } from "./canvas-agent-run-controller";
import { createApiCanvasAgentSession } from "./canvas-agent-session";
import type { CanvasAssistantMessage } from "@/shared/types/canvas";

function snapshot(overrides: Record<string, unknown> = {}) {
    return {
        id: "run-1", projectId: "p1", conversationId: "c1", status: "running", revision: 1, latestEventSeq: 1,
        thinkingLevel: "high", ...overrides,
    };
}

describe("CanvasAgentRunController", () => {
    beforeEach(() => {
        api.createCanvasAgentRun.mockReset();
        api.cancelCanvasAgentRun.mockReset();
        api.getCanvasAgentRun.mockReset();
        api.subscribeCanvasAgentRunEvents.mockReset();
    });

    test("create run 订阅事件流并把终态写回会话与消息", async () => {
        api.createCanvasAgentRun.mockResolvedValue({ run: snapshot(), cursor: 0 });
        let release: (() => void) | undefined;
        api.subscribeCanvasAgentRunEvents.mockImplementation(async (input: { onEvent?: (event: unknown) => void }) => {
            input.onEvent?.({ runId: "run-1", sequence: 1, kind: "message_delta", payload: { messageId: "m1", delta: "你好" } });
            input.onEvent?.({ runId: "run-1", sequence: 2, kind: "context_usage", payload: { schemaVersion: 1, scope: "model_input", state: "available", source: "provider_input", step: 1, attempt: 1, tokens: 1200, contextWindow: 128000, maxOutputTokens: 16384, inputBudget: 106496, breakdown: [{ key: "tools", tokens: 1200 }] } });
            input.onEvent?.({ runId: "run-1", sequence: 3, kind: "canvas_changed", payload: { revision: 7, mutationId: "m", nodeIds: ["n1"] } });
            input.onEvent?.({ runId: "run-1", sequence: 4, kind: "run_completed", payload: { text: "你好完成" } });
            await new Promise<void>((resolve) => { release = resolve; });
        });
        const updates: Array<Record<string, unknown>> = [];
        const canvasChanges: Array<Record<string, unknown>> = [];
        const controller = new CanvasAgentRunController({
            onUpdate: (update) => updates.push(update as unknown as Record<string, unknown>),
            onCanvasChanged: (payload) => canvasChanges.push(payload as unknown as Record<string, unknown>),
        });
        await controller.startRun({
            sessionId: "c1", messageId: "m1",
            request: { conversationId: "c1", projectId: "p1", prompt: "你好", idempotencyKey: "idem-1" },
        });
        expect(api.createCanvasAgentRun).toHaveBeenCalledTimes(1);
        expect(api.subscribeCanvasAgentRunEvents).toHaveBeenCalledTimes(1);
        expect(api.subscribeCanvasAgentRunEvents.mock.calls[0]?.[0]?.after).toBe(0);
        const terminal = updates.find((item) => item.terminal === true);
        expect(terminal).toBeTruthy();
        expect((terminal?.patch as { status?: string }).status).toBe("success");
        expect((terminal?.patch as { text?: string }).text).toBe("你好完成");
        expect((terminal?.sessionPatch as { runId?: string }).runId).toBeUndefined();
        expect((terminal?.sessionPatch as { contextUsage?: { modelInput?: { payload?: { tokens?: number } } } }).contextUsage?.modelInput?.payload?.tokens).toBe(1200);
        expect(canvasChanges).toEqual([{ revision: 7, mutationId: "m", nodeIds: ["n1"] }]);
        release?.();
    });

    test("cancel 失败或服务端未确认终态时保持运行态与订阅待核对", async () => {
        api.createCanvasAgentRun.mockResolvedValue({ run: snapshot(), cursor: 0 });
        api.subscribeCanvasAgentRunEvents.mockImplementation(() => new Promise<void>(() => undefined));
        const updates: Array<{ terminal: boolean }> = [];
        const controller = new CanvasAgentRunController({ onUpdate: (update) => updates.push(update) });
        await controller.startRun({
            sessionId: "c1", messageId: "m1",
            request: { conversationId: "c1", projectId: "p1", prompt: "你好", idempotencyKey: "idem-cancel-fail" },
        });
        api.cancelCanvasAgentRun.mockRejectedValueOnce(new Error("网络失败"));
        await expect(controller.cancel("c1", "run-1")).rejects.toThrow("网络失败");
        expect(controller.isActive("c1")).toBe(true);
        expect(updates.some((item) => item.terminal)).toBe(false);
        expect(api.subscribeCanvasAgentRunEvents.mock.calls[0]?.[0]?.signal?.aborted).toBe(false);

        api.cancelCanvasAgentRun.mockResolvedValueOnce({ run: snapshot({ status: "running", latestEventSeq: 1 }) });
        await expect(controller.cancel("c1", "run-1")).resolves.toBe(false);
        expect(controller.isActive("c1")).toBe(true);
        expect(updates.some((item) => item.terminal)).toBe(false);
        controller.dispose();
    });

    test("cancel 调用后端取消并清理活跃会话", async () => {
        api.createCanvasAgentRun.mockResolvedValue({ run: snapshot(), cursor: 0 });
        api.subscribeCanvasAgentRunEvents.mockImplementation(() => new Promise<void>(() => undefined));
        api.cancelCanvasAgentRun.mockResolvedValue({ run: snapshot({ status: "cancelled" }) });
        const updates: Array<{ terminal: boolean }> = [];
        const controller = new CanvasAgentRunController({ onUpdate: (update) => updates.push(update) });
        await controller.startRun({
            sessionId: "c1", messageId: "m1",
            request: { conversationId: "c1", projectId: "p1", prompt: "你好", idempotencyKey: "idem-2" },
        });
        await controller.cancel("c1", "run-1");
        expect(api.cancelCanvasAgentRun).toHaveBeenCalledWith("run-1");
        expect(controller.isActive("c1")).toBe(false);
        expect(updates.at(-1)?.terminal).toBe(true);
    });

    test("stopLocal 只停止本地订阅不取消服务端 Run", async () => {
        api.createCanvasAgentRun.mockResolvedValue({ run: snapshot(), cursor: 0 });
        api.subscribeCanvasAgentRunEvents.mockImplementation(() => new Promise<void>(() => undefined));
        const controller = new CanvasAgentRunController({ onUpdate: () => undefined });
        await controller.startRun({
            sessionId: "c1", messageId: "m1",
            request: { conversationId: "c1", projectId: "p1", prompt: "你好", idempotencyKey: "idem-3" },
        });
        controller.stopLocal("c1");
        controller.dispose();
        expect(api.cancelCanvasAgentRun).not.toHaveBeenCalled();
        expect(api.subscribeCanvasAgentRunEvents.mock.calls[0]?.[0]?.signal?.aborted).toBe(true);
    });

    test("resumeSession 从 lastEventSeq 续放并恢复终态会话", async () => {
        const session = { ...createApiCanvasAgentSession("c1"), runId: "run-1", lastEventSeq: 5 };
        const message: CanvasAssistantMessage = { id: "m1", role: "assistant", text: "部分输出", status: "running" };
        api.getCanvasAgentRun.mockResolvedValueOnce(snapshot({ latestEventSeq: 8 }));
        api.subscribeCanvasAgentRunEvents.mockImplementation(() => new Promise<void>(() => undefined));
        const updates: Array<Record<string, unknown>> = [];
        const controller = new CanvasAgentRunController({ onUpdate: (update) => updates.push(update as unknown as Record<string, unknown>) });
        const resumed = await controller.resumeSession(session, message, "p1");
        expect(resumed).toBe(true);
        expect(api.subscribeCanvasAgentRunEvents.mock.calls[0]?.[0]?.after).toBe(5);
        controller.dispose();

        const nextController = new CanvasAgentRunController({ onUpdate: (update) => updates.push(update as unknown as Record<string, unknown>) });
        api.getCanvasAgentRun.mockResolvedValueOnce(snapshot({ status: "completed", latestEventSeq: 5, finalText: "部分输出已补全", suggestions: ["讨论下一步"] }));
        const completed = await nextController.resumeSession(session, message, "p1");
        expect(completed).toBe(true);
        const last = updates.at(-1);
        expect(last?.terminal).toBe(true);
        expect(last?.patch).toMatchObject({ status: "success", text: "部分输出已补全", suggestions: ["讨论下一步"] });
        nextController.dispose();
    });
});

test("resumeSession 对 waiting_input 保持订阅并在回答后继续同一 Run", async () => {
    const session = { ...createApiCanvasAgentSession("c1"), runId: "run-wait", lastEventSeq: 2 };
    const message: CanvasAssistantMessage = { id: "m1", role: "assistant", text: "等待填写", status: "waiting" };
    api.getCanvasAgentRun.mockResolvedValue(snapshot({ id: "run-wait", status: "waiting_input", latestEventSeq: 2 }));
    let release: (() => void) | undefined;
    api.subscribeCanvasAgentRunEvents.mockImplementation(async (input: { onSnapshot?: (snapshot: unknown) => void; onEvent?: (event: unknown) => void }) => {
        input.onSnapshot?.(snapshot({ status: "waiting_input", latestEventSeq: 2 }));
        input.onEvent?.({ runId: "run-wait", sequence: 3, kind: "run_status", payload: { status: "queued" } });
        input.onEvent?.({ runId: "run-wait", sequence: 4, kind: "run_status", payload: { status: "running" } });
        input.onEvent?.({ runId: "run-wait", sequence: 5, kind: "run_completed", payload: { text: "已继续完成", suggestions: ["讨论下一步"] } });
        await new Promise<void>((resolve) => { release = resolve; });
    });
    const updates: Array<{ terminal: boolean; patch: { status?: string; activity?: string; text?: string } }> = [];
    const controller = new CanvasAgentRunController({ onUpdate: (update) => updates.push(update as unknown as { terminal: boolean; patch: { status?: string; activity?: string; text?: string } }) });
    const resumed = await controller.resumeSession(session, message, "p1");
    expect(resumed).toBe(true);
    expect(api.subscribeCanvasAgentRunEvents.mock.calls[0]?.[0]?.after).toBe(2);
    expect(updates.some((item) => item.patch.status === "waiting")).toBe(true);
    expect(updates.some((item) => item.terminal && item.patch.status === "success" && item.patch.text === "已继续完成")).toBe(true);
    release?.();
    controller.dispose();
});

test("终态快照先到时继续归约剩余正文，补齐后只收尾一次", async () => {
    api.createCanvasAgentRun.mockResolvedValue({ run: snapshot({ status: "running", latestEventSeq: 0 }), cursor: 0 });
    let release: (() => void) | undefined;
    const updates: Array<{ terminal: boolean; patch: { text?: string; status?: string }; sessionPatch: Record<string, unknown> }> = [];
    api.subscribeCanvasAgentRunEvents.mockImplementation(async (input: {
        onSnapshot?: (snapshot: unknown) => void;
        onEvent?: (event: unknown) => void;
    }) => {
        input.onSnapshot?.(snapshot({ status: "completed", latestEventSeq: 2 }));
        input.onEvent?.({ runId: "run-1", sequence: 1, kind: "message_delta", payload: { messageId: "m1", delta: "正文" } });
        input.onEvent?.({ runId: "run-1", sequence: 2, kind: "run_completed", payload: { text: "正文" } });
        await new Promise<void>((resolve) => { release = resolve; });
    });
    const controller = new CanvasAgentRunController({ onUpdate: (update) => updates.push(update as unknown as { terminal: boolean; patch: { text?: string; status?: string }; sessionPatch: Record<string, unknown> }) });
    await controller.startRun({
        sessionId: "c1", messageId: "m1",
        request: { conversationId: "c1", projectId: "p1", prompt: "你好", idempotencyKey: "idem-terminal" },
    });
    const snapshotUpdate = updates.find((item) => item.sessionPatch.runId === "run-1" && item.patch.text === "");
    expect(snapshotUpdate?.terminal).toBe(false);
    expect(snapshotUpdate?.sessionPatch.runId).toBe("run-1");
    expect(updates.filter((item) => item.terminal)).toHaveLength(1);
    expect(updates.at(-1)?.patch.text).toBe("正文");
    expect(controller.isActive("c1")).toBe(false);
    release?.();
});

test("投影水位 13 只补字段，不跳过游标 10 后的正文与思考事件", async () => {
    api.createCanvasAgentRun.mockResolvedValue({ run: snapshot({ status: "running", latestEventSeq: 10, revision: 2 }), cursor: 10 });
    const updates: Array<{ terminal: boolean; patch: Partial<CanvasAssistantMessage> }> = [];
    api.subscribeCanvasAgentRunEvents.mockImplementation(async (input: {
        after?: number;
        onSnapshot?: (snapshot: unknown) => void;
        onEvent?: (event: unknown) => void;
    }) => {
        expect(input.after).toBe(0);
        for (let sequence = 1; sequence <= 10; sequence++) {
            input.onEvent?.({ runId: "run-1", sequence, kind: "run_status", payload: { status: "running" } });
        }
        input.onSnapshot?.({
            ...snapshot({ status: "completed", latestEventSeq: 13, revision: 3 }),
            projection: {
                version: 2, eventWatermark: 13, waitingCall: null,
                tools: [{ kind: "tool_completed", payload: { callId: "c13", name: "get_node", outcome: "completed", result: { ok: true, nodeId: "n1" } } }],
                contextUsage: [{ sequence: 12, payload: { schemaVersion: 1, scope: "model_input", state: "available", source: "provider_input", step: 1, attempt: 1, tokens: 900, breakdown: [{ key: "tools", tokens: 900 }] } }],
            },
        });
        input.onEvent?.({ runId: "run-1", sequence: 11, kind: "message_delta", payload: { messageId: "m1", delta: "正文" } });
        input.onEvent?.({ runId: "run-1", sequence: 12, kind: "reasoning_delta", payload: { messageId: "m1", delta: "思考" } });
        input.onEvent?.({ runId: "run-1", sequence: 13, kind: "tool_completed", payload: { callId: "c13", name: "get_node", outcome: "completed", result: { ok: true, nodeId: "n1" } } });
    });
    const controller = new CanvasAgentRunController({ onUpdate: (update) => updates.push(update) });
    await controller.startRun({
        sessionId: "c2", messageId: "m2",
        request: { conversationId: "c2", projectId: "p1", prompt: "你好", idempotencyKey: "idem-proj" },
    });
    const last = updates.at(-1);
    expect(last?.terminal).toBe(true);
    expect(last?.patch.text).toBe("正文");
    expect(last?.patch.activityTimeline).toMatchObject([{ kind: "reasoning", text: "思考" }, { kind: "tool", callId: "c13" }]);
    expect(last?.patch.toolEvents).toHaveLength(1);
    expect(last?.patch.toolEvents?.[0]?.status).toBe("completed");
});

test("resumeSession 拒绝跨项目、跨会话或跨 Run 的快照且不订阅", async () => {
    const session = { ...createApiCanvasAgentSession("c1"), runId: "run-1", lastEventSeq: 3 };
    const message: CanvasAssistantMessage = { id: "m1", role: "assistant", text: "", status: "waiting", runId: "run-1" };
    api.getCanvasAgentRun.mockResolvedValueOnce(snapshot({ projectId: "other-project", conversationId: "c1" }));
    const controller = new CanvasAgentRunController({ onUpdate: () => undefined });
    await expect(controller.resumeSession(session, message, "p1")).resolves.toBe(false);
    api.getCanvasAgentRun.mockResolvedValueOnce(snapshot({ projectId: "p1", conversationId: "other-conversation" }));
    await expect(controller.resumeSession(session, message, "p1")).resolves.toBe(false);
    api.getCanvasAgentRun.mockResolvedValueOnce(snapshot({ id: "run-other", projectId: "p1", conversationId: "c1" }));
    await expect(controller.resumeSession(session, message, "p1")).resolves.toBe(false);
    expect(api.subscribeCanvasAgentRunEvents).not.toHaveBeenCalled();
    controller.dispose();
});

test("交互变化通知携带原绑定会话与 Run 身份", async () => {
    api.createCanvasAgentRun.mockResolvedValue({ run: snapshot({ status: "waiting_approval", latestEventSeq: 0 }), cursor: 0 });
    api.subscribeCanvasAgentRunEvents.mockImplementation(async (input: { onEvent?: (event: unknown) => void }) => {
        input.onEvent?.({ runId: "run-1", sequence: 1, kind: "waiting_call", payload: { waitingCallId: "w1", runtime: "api", kind: "approval", callId: "call-1", tool: "generate_image", formId: "ap-1", formVersion: 1, status: "waiting" } });
        await new Promise<void>(() => undefined);
    });
    const bindings: Array<Record<string, unknown>> = [];
    const controller = new CanvasAgentRunController({
        onUpdate: () => undefined,
        onInteractionChanged: (binding) => bindings.push(binding as unknown as Record<string, unknown>),
    });
    await controller.startRun({ sessionId: "c-origin", messageId: "m-origin", request: { conversationId: "c-origin", projectId: "p1", prompt: "hi", idempotencyKey: "idem-binding" } });
    expect(bindings).toContainEqual({ conversationId: "c-origin", runId: "run-1", messageId: "m-origin" });
    controller.dispose();
});

test("waits for run_completed after run_status completed", async () => {
    api.createCanvasAgentRun.mockResolvedValue({ run: snapshot({ status: "running", latestEventSeq: 0 }), cursor: 0 });
    let capturedSignal: AbortSignal | undefined;
    let emitEvent: ((event: unknown) => void) | undefined;
    let finishStream: (() => void) | undefined;
    api.subscribeCanvasAgentRunEvents.mockImplementation(async (input: { signal?: AbortSignal; onEvent?: (event: unknown) => void }) => {
        capturedSignal = input.signal;
        emitEvent = input.onEvent;
        await new Promise<void>((resolve) => { finishStream = resolve; });
    });
    const updates: Array<{ terminal: boolean; patch: Partial<CanvasAssistantMessage> }> = [];
    const controller = new CanvasAgentRunController({ onUpdate: (update) => updates.push(update) });
    await controller.startRun({
        sessionId: "c-seq", messageId: "m-seq",
        request: { conversationId: "c-seq", projectId: "p1", prompt: "生成方案", idempotencyKey: "idem-wait-completed" },
    });

    emitEvent?.({ runId: "run-1", sequence: 1, kind: "run_status", payload: { status: "completed" } });
    // 收到 run_status(completed) 时不得提前中断 SSE，应继续等待紧随其后的 run_completed
    expect(capturedSignal?.aborted).toBe(false);
    expect(controller.isActive("c-seq")).toBe(true);

    emitEvent?.({ runId: "run-1", sequence: 2, kind: "run_completed", payload: { text: "最终答复", suggestions: ["继续优化"] } });
    expect(capturedSignal?.aborted).toBe(true);
    expect(controller.isActive("c-seq")).toBe(false);
    expect(updates.at(-1)?.patch).toMatchObject({
        status: "success",
        text: "最终答复",
        suggestions: ["继续优化"],
    });
    finishStream?.();
});

test("ignores callbacks after dispose", async () => {
    let resolveCreate: ((value: unknown) => void) | undefined;
    api.createCanvasAgentRun.mockImplementation(() => new Promise((resolve) => { resolveCreate = resolve; }));
    let resolveGet: ((value: unknown) => void) | undefined;
    api.getCanvasAgentRun.mockImplementation(() => new Promise((resolve) => { resolveGet = resolve; }));
    const onUpdate = vi.fn();
    const onCanvasChanged = vi.fn();
    const onInteractionChanged = vi.fn();
    const controller = new CanvasAgentRunController({ onUpdate, onCanvasChanged, onInteractionChanged });

    const startPromise = controller.startRun({
        sessionId: "c-dispose-1", messageId: "m-1",
        request: { conversationId: "c-dispose-1", projectId: "p1", prompt: "hi", idempotencyKey: "idem-dispose" },
    });
    const session = { ...createApiCanvasAgentSession("c-dispose-2"), runId: "run-2", lastEventSeq: 1 };
    const message: CanvasAssistantMessage = { id: "m-2", role: "assistant", text: "", status: "running" };
    const resumePromise = controller.resumeSession(session, message, "p1");

    controller.dispose();
    resolveCreate?.({ run: snapshot({ id: "run-1", conversationId: "c-dispose-1" }), cursor: 0 });
    resolveGet?.(snapshot({ id: "run-2", conversationId: "c-dispose-2", latestEventSeq: 2 }));
    await startPromise;
    await expect(resumePromise).resolves.toBe(false);

    expect(api.subscribeCanvasAgentRunEvents).not.toHaveBeenCalled();
    expect(onUpdate).not.toHaveBeenCalled();
    expect(onCanvasChanged).not.toHaveBeenCalled();
    expect(onInteractionChanged).not.toHaveBeenCalled();
    expect(controller.isActive("c-dispose-1")).toBe(false);
    expect(controller.isActive("c-dispose-2")).toBe(false);
});

test("订阅失败后校验当前绑定并清空脏 runId", async () => {
    api.createCanvasAgentRun.mockResolvedValue({ run: snapshot({ id: "run-err", status: "running", latestEventSeq: 0 }), cursor: 0 });
    api.subscribeCanvasAgentRunEvents.mockRejectedValueOnce(new Error("Run 不存在"));
    const updates: Array<{ terminal: boolean; sessionPatch: Record<string, unknown>; patch: Partial<CanvasAssistantMessage> }> = [];
    const controller = new CanvasAgentRunController({
        onUpdate: (update) => updates.push(update as unknown as { terminal: boolean; sessionPatch: Record<string, unknown>; patch: Partial<CanvasAssistantMessage> }),
    });
    await controller.startRun({
        sessionId: "c-err", messageId: "m-err",
        request: { conversationId: "c-err", projectId: "p1", prompt: "hi", idempotencyKey: "idem-err" },
    });
    await Promise.resolve();
    const last = updates.at(-1);
    expect(last?.terminal).toBe(true);
    expect(last?.patch.status).toBe("error");
    expect(last?.sessionPatch.runId).toBeUndefined();
    expect(controller.isActive("c-err")).toBe(false);
});

test("createCanvasAgentRun 与 getCanvasAgentRun 透传 AbortSignal 并在 dispose 时中止", async () => {
    let createSignal: AbortSignal | undefined;
    let getSignal: AbortSignal | undefined;
    api.createCanvasAgentRun.mockImplementation((_req: unknown, signal?: AbortSignal) => {
        createSignal = signal;
        return new Promise(() => undefined);
    });
    api.getCanvasAgentRun.mockImplementation((_runId: string, signal?: AbortSignal) => {
        getSignal = signal;
        return new Promise(() => undefined);
    });
    const controller = new CanvasAgentRunController({ onUpdate: () => undefined });
    const externalCreate = new AbortController();
    const externalGet = new AbortController();

    void controller.startRun(
        {
            sessionId: "c-sig-1",
            messageId: "m-sig-1",
            request: { conversationId: "c-sig-1", projectId: "p1", prompt: "hi", idempotencyKey: "idem-sig" },
        },
        externalCreate.signal,
    );
    const session = { ...createApiCanvasAgentSession("c-sig-2"), runId: "run-sig", lastEventSeq: 1 };
    const message: CanvasAssistantMessage = { id: "m-sig-2", role: "assistant", text: "", status: "running" };
    void controller.resumeSession(session, message, "p1", externalGet.signal);

    expect(createSignal).toBeInstanceOf(AbortSignal);
    expect(getSignal).toBeInstanceOf(AbortSignal);
    expect(createSignal?.aborted).toBe(false);
    expect(getSignal?.aborted).toBe(false);

    controller.dispose();
    expect(createSignal?.aborted).toBe(true);
    expect(getSignal?.aborted).toBe(true);
});

test("控制器处理 onDelta 实时流式推送并由 message_end 原子替换", async () => {
    api.createCanvasAgentRun.mockResolvedValue({ run: snapshot({ id: "run-stream", status: "running", latestEventSeq: 0 }), cursor: 0 });
    api.subscribeCanvasAgentRunEvents.mockImplementation(async (input: {
        onDelta?: (delta: { runId: string; messageId: string; kind: "text" | "reasoning"; delta: string }) => void;
        onEvent?: (event: unknown) => void;
    }) => {
        input.onEvent?.({ runId: "run-stream", sequence: 1, kind: "message_start", payload: { messageId: "m1", role: "assistant" } });
        input.onDelta?.({ runId: "run-stream", messageId: "m1", kind: "text", delta: "流式" });
        input.onEvent?.({ runId: "run-stream", sequence: 2, kind: "message_end", payload: { messageId: "m1", text: "流式完整正文" } });
        input.onEvent?.({ runId: "run-stream", sequence: 3, kind: "run_completed", payload: { text: "流式完整正文" } });
    });
    const updates: Array<{ terminal: boolean; patch: Partial<CanvasAssistantMessage>; sessionPatch: { lastEventSeq?: number } }> = [];
    const controller = new CanvasAgentRunController({
        onUpdate: (update) => updates.push(update as unknown as { terminal: boolean; patch: Partial<CanvasAssistantMessage>; sessionPatch: { lastEventSeq?: number } }),
    });
    await controller.startRun({
        sessionId: "c-stream",
        messageId: "m1",
        request: { conversationId: "c-stream", projectId: "p1", prompt: "hi", idempotencyKey: "idem-stream" },
    });
    const deltaUpdate = updates.find((item) => item.patch.text === "流式");
    expect(deltaUpdate?.sessionPatch.lastEventSeq).toBe(1);
    const finalUpdate = updates.at(-1);
    expect(finalUpdate?.terminal).toBe(true);
    expect(finalUpdate?.patch.text).toBe("流式完整正文");
});

test("收到 canvas_undone 事件时将对应工具步置为 undone 并触发画布远端刷新回调", async () => {
    const hashBefore = "e".repeat(64);
    const hashAfter = "f".repeat(64);
    api.createCanvasAgentRun.mockResolvedValue({ run: snapshot({ id: "run-undo", status: "running", latestEventSeq: 0 }), cursor: 0 });
    api.subscribeCanvasAgentRunEvents.mockImplementation(async (input: { onEvent?: (event: unknown) => void }) => {
        input.onEvent?.({
            runId: "run-undo",
            sequence: 1,
            kind: "tool_completed",
            payload: {
                callId: "step-1",
                name: "update_node",
                outcome: "executed",
                result: { ok: true, nodeId: "n1" },
                nodeId: "n1",
                undo: { runId: "run-undo", canvasId: "p1", stepId: "step-1", expectedSnapshotHash: hashAfter },
            },
        });
        input.onEvent?.({
            runId: "run-undo",
            sequence: 2,
            kind: "canvas_undone",
            payload: { canvasId: "p1", stepId: "step-1", snapshotHash: hashBefore, revision: 9 },
        });
        input.onEvent?.({ runId: "run-undo", sequence: 3, kind: "run_completed", payload: { text: "已处理" } });
    });
    const updates: Array<{ patch: Partial<CanvasAssistantMessage> }> = [];
    const undoneEvents: Array<Record<string, unknown>> = [];
    const controller = new CanvasAgentRunController({
        onUpdate: (update) => updates.push(update),
        onCanvasUndone: (payload) => undoneEvents.push(payload as unknown as Record<string, unknown>),
    });
    await controller.startRun({
        sessionId: "c-undo",
        messageId: "m-undo",
        request: { conversationId: "c-undo", projectId: "p1", prompt: "修改标题", idempotencyKey: "idem-undo" },
    });
    expect(undoneEvents).toEqual([{ canvasId: "p1", stepId: "step-1", snapshotHash: hashBefore, revision: 9 }]);
    const last = updates.at(-1);
    expect(last?.patch.toolEvents?.[0]?.undoStatus).toBe("undone");
    controller.dispose();
});

test("cancel detached 分支仅下发最小终态增量补丁，绝不以空字段覆盖已有正文/时间线/工具卡", async () => {
    api.cancelCanvasAgentRun.mockResolvedValue({
        run: snapshot({ id: "run-detached", status: "cancelled", latestEventSeq: 18 }),
        cursor: 18,
    });
    const updates: Array<{
        sessionId: string;
        messageId: string;
        runId: string;
        patch: Partial<CanvasAssistantMessage>;
        sessionPatch: Record<string, unknown>;
        terminal: boolean;
    }> = [];
    const controller = new CanvasAgentRunController({
        onUpdate: (update) => updates.push(update as unknown as (typeof updates)[number]),
    });

    const cancelled = await controller.cancel("c-detached", "run-detached", "m-existing");
    expect(cancelled).toBe(true);
    expect(updates).toHaveLength(1);
    const update = updates[0]!;
    expect(update.terminal).toBe(true);
    expect(update.messageId).toBe("m-existing");
    expect(update.patch.status).toBe("success");
    expect(update.patch.waitingCall).toBeUndefined();
    expect("text" in update.patch).toBe(false);
    expect("committedText" in update.patch).toBe(false);
    expect("committedSegments" in update.patch).toBe(false);
    expect("toolEvents" in update.patch).toBe(false);
    expect("activityTimeline" in update.patch).toBe(false);
    expect("memoryUpdates" in update.patch).toBe(false);
    expect(update.sessionPatch).toMatchObject({ runId: undefined, lastEventSeq: 18 });
});

test("高频 agent_delta 按帧窗口合并并标记 ephemeral，权威事件到达前自动取消滞后临时帧", async () => {
    vi.useFakeTimers();
    try {
        api.createCanvasAgentRun.mockResolvedValue({ run: snapshot({ id: "run-burst", latestEventSeq: 0 }), cursor: 0 });
        let emitDelta: ((delta: { runId: string; messageId: string; kind: "text" | "reasoning"; delta: string }) => void) | undefined;
        let emitEvent: ((event: unknown) => void) | undefined;
        api.subscribeCanvasAgentRunEvents.mockImplementation(
            (input: {
                onDelta?: (delta: { runId: string; messageId: string; kind: "text" | "reasoning"; delta: string }) => void;
                onEvent?: (event: unknown) => void;
            }) => {
                emitDelta = input.onDelta;
                emitEvent = input.onEvent;
                return new Promise<void>(() => undefined);
            },
        );
        const updates: Array<{ ephemeral?: boolean; terminal: boolean; patch: Partial<CanvasAssistantMessage> }> = [];
        const controller = new CanvasAgentRunController({
            onUpdate: (update) => updates.push({ ephemeral: update.ephemeral, terminal: update.terminal, patch: update.patch }),
        });
        await controller.startRun({
            sessionId: "c-burst",
            messageId: "m-burst",
            request: { conversationId: "c-burst", projectId: "p1", prompt: "测性能", idempotencyKey: "idem-burst" },
        });
        updates.length = 0;

        // 同一帧内突发 20 条 token 增量：首条立即输出保证首字低延迟，其余 19 条合并为 1 次定时帧更新。
        for (let i = 0; i < 20; i += 1) {
            emitDelta?.({ runId: "run-burst", messageId: "msg-1", kind: "text", delta: `字${i}` });
        }
        expect(updates).toHaveLength(1);
        expect(updates[0]?.ephemeral).toBe(true);
        expect(updates[0]?.patch.text).toBe("字0");

        vi.advanceTimersByTime(40);
        expect(updates).toHaveLength(2);
        expect(updates[1]?.ephemeral).toBe(true);
        expect(updates[1]?.patch.text).toBe(Array.from({ length: 20 }, (_, i) => `字${i}`).join(""));

        // 再次突发增量后立刻收到权威 message_end：取消待发临时帧并直接同步输出非 ephemeral 权威文本。
        emitDelta?.({ runId: "run-burst", messageId: "msg-1", kind: "text", delta: "尾" });
        emitEvent?.({
            runId: "run-burst",
            sequence: 1,
            kind: "message_end",
            payload: { messageId: "msg-1", text: "权威完整正文" },
        });
        const countAfterEnd = updates.length;
        expect(updates.at(-1)?.ephemeral).toBeUndefined();
        expect(updates.at(-1)?.patch.text).toBe("权威完整正文");

        vi.advanceTimersByTime(100);
        expect(updates).toHaveLength(countAfterEnd);
        controller.dispose();
    } finally {
        vi.useRealTimers();
    }
});
