import assert from "node:assert/strict";
import { test } from "vitest";

import type { AgentRunSnapshot, AgentRunEvent, AgentRunEventKind, AgentRunEventPayloads } from "@/features/canvas/services/api/agent-run";
import { resolveCanvasInteraction } from "./canvas-approval-policy";
import { projectActivity } from "./canvas-activity";

test.each(["旧事件", "乱序快照", "刷新续放"])("中间快照 B 后%s不能让审批回退到 A", (mode) => {
    const scope = { account: "u", projectId: "p", conversationId: "c", runtime: "api" as const };
    const callId = "same-call", tool = "generate_video", runId = "run-1";
    const stage = (id: string, version: number) => {
        const pointer = { waitingCallId: `wait-${id}`, runtime: "api" as const, kind: "approval" as const, callId, tool, status: "waiting" as const, formId: id, formVersion: version };
        const pending = { callId, name: tool, code: "waiting_approval" as const, waitingCallId: pointer.waitingCallId, approvalId: id, formId: id, formVersion: version };
        const latestEventSeq = version === 1 ? 4 : 8;
        const snapshot: AgentRunSnapshot = { id: runId, projectId: "p", conversationId: "c", status: "waiting_approval", revision: version, latestEventSeq,
            projection: { version: 2, eventWatermark: latestEventSeq, waitingCall: pointer, contextUsage: [], tools: [{ kind: "tool_pending", payload: pending }] } };
        return { pointer, pending, snapshot };
    };
    const a = stage("A", 1), b = stage("B", 2);
    const events = [event(1, "reasoning_delta", { messageId: "m", delta: "前" }), event(2, "tool_started", { callId, name: tool }),
        event(3, "tool_pending", a.pending), event(4, "waiting_call", a.pointer), event(5, "message_delta", { messageId: "m", delta: "正文" }),
        event(6, "reasoning_delta", { messageId: "m", delta: "后" }), event(7, "tool_pending", b.pending), event(8, "waiting_call", b.pointer)];
    const base = createServerRunMessageState({ runId });
    let state = applyServerRunSnapshot(base, b.snapshot);
    assert.deepEqual(state.activityTimeline, []);
    const check = () => {
        const resolution = resolveCanvasInteraction({ scope, work: { version: 2, waiting: { ...b.pointer, id: b.pointer.waitingCallId, runId, canResume: false } },
            actions: [{ intent: { ...scope, runId, callId, tool, version: 2, digest: "B", stage: "canvas", command: '{"operations":[{"type":"create_node"}]}', revision: 2 },
                approval: { approvalId: "B", state: "pending", expiresAt: "2099-01-01T00:00:00Z" }, attempt: { state: "waiting" } }],
            run: { runId, waitingCall: state.waitingCall, toolEvents: state.toolEvents } });
        assert.deepEqual([state.toolEvents[0]?.approvalId, state.waitingCall?.formId, resolution.pending?.identity?.approvalId, resolution.pending?.canApprove], ["B", "B", "B", true], `游标 ${state.lastEventSeq}`);
    };
    check();
    for (const item of events) {
        if (item.sequence === 3 && mode === "乱序快照") state = applyServerRunSnapshot(state, a.snapshot);
        if (item.sequence === 3 && mode === "刷新续放") {
            const patch = serverRunStateToMessagePatch(state);
            state = createServerRunMessageState({ runId, lastEventSeq: 2, activityTimeline: patch.activityTimeline, toolEvents: patch.toolEvents, waitingCall: patch.waitingCall, streamProgress: patch.streamProgress });
            state = applyServerRunSnapshot(state, b.snapshot);
        }
        check();
        state = applyServerRunEvent(state, item);
        check();
        assert.equal(state.lastEventSeq, item.sequence);
        assert.deepEqual(state.activityTimeline, events.slice(0, item.sequence).reduce(applyServerRunEvent, base).activityTimeline);
    }
    assert.equal(state.text, "正文");
    assert.deepEqual(projectActivity(state), projectActivity(events.reduce(applyServerRunEvent, base)));
});
import { canvasAgentToolCardView } from "@/features/canvas/lib/canvas-agent-tool-presentation";

test("快照工具逆序、缺口补齐与刷新续放均和连续回放一致，重试跨工具裁剪", () => {
    const a = { callId: "a", groupId: "retry", name: "get_node", outcome: "completed" as const, result: { ok: true } };
    const b = { ...a, callId: "b" };
    const events = [
        event(1, "reasoning_delta", { messageId: "m", delta: "前𠮷" }),
        event(2, "tool_started", { callId: "a", groupId: "retry", name: "get_node" }),
        event(3, "tool_completed", a),
        event(4, "reasoning_delta", { messageId: "m", delta: "中" }),
        event(5, "tool_completed", b),
        event(6, "message_delta", { messageId: "m", delta: "正文" }),
        event(7, "reasoning_delta", { messageId: "m", delta: "后" }),
    ];
    const base = createServerRunMessageState({ runId: "run-1" });
    const direct = events.reduce(applyServerRunEvent, base);
    const projected = applyServerRunSnapshot(base, {
        id: "run-1", projectId: "p", conversationId: "c", status: "running", revision: 1, latestEventSeq: 7,
        projection: { version: 2, eventWatermark: 7, waitingCall: null, tools: [{ kind: "tool_completed", payload: b }, { kind: "tool_completed", payload: a }], contextUsage: [] },
    });
    assert.deepEqual(projectActivity(projected), []);
    const replay = [events[2]!, ...events, events[0]!].reduce(applyServerRunEvent, projected);
    assert.deepEqual(projectActivity(replay), projectActivity(direct));
    assert.deepEqual(projectActivity(replay).map((part) => part.kind === "tool" ? part.primary.id : part.streaming), [false, "a", false, "b", true]);
    const patch = serverRunStateToMessagePatch(replay);
    const restored = createServerRunMessageState({ text: patch.text, activityTimeline: patch.activityTimeline, streamProgress: patch.streamProgress, toolEvents: patch.toolEvents, lastEventSeq: 7 });
    const ended = applyServerRunEvent(restored, event(8, "message_end", { messageId: "m", text: "正文", reasoning: "前𠮷中后" }));
    assert.equal(ended.text, "正文");
    assert.deepEqual(ended.activityTimeline, direct.activityTimeline);
    const retry = applyServerRunEvent(ended, event(9, "model_retry", { attempt: 1, step: 1, discardReasoningRunes: 3 }));
    assert.deepEqual(retry.activityTimeline.map((part) => part.kind === "tool" ? part.callId : part.text), ["前", "a", "b"]);
});
import {
    applyServerRunEphemeralDelta,
    applyServerRunEvent,
    applyServerRunProtocolIssue,
    applyServerRunSnapshot,
    createServerRunMessageState,
    serverRunStateToMessagePatch,
} from "./server-events";

function event<K extends AgentRunEventKind>(sequence: number, kind: K, payload: AgentRunEventPayloads[K]): AgentRunEvent {
    return { runId: "run-1", sequence, kind, payload } as AgentRunEvent;
}

test("终态工具事件归约流式文本、等待、完成、真实失败与记忆", () => {
    let state = createServerRunMessageState({ runId: "run-1" });
    state = applyServerRunEvent(state, event(1, "run_status", { status: "running", revision: 1 }));
    state = applyServerRunEvent(state, event(2, "message_start", { messageId: "m1", role: "assistant" }));
    state = applyServerRunEvent(state, event(3, "reasoning_delta", { messageId: "m1", delta: "先看画布" }));
    state = applyServerRunEvent(state, event(4, "message_delta", { messageId: "m1", delta: "好的" }));
    state = applyServerRunEvent(state, event(5, "tool_started", { callId: "c1", name: "get_canvas_summary", summary: "正在读取画布" }));
    state = applyServerRunEvent(state, event(6, "tool_completed", { callId: "c1", name: "get_canvas_summary", outcome: "completed", result: { ok: true }, summary: "已读取", diagnosticId: "diag-1" }));
    state = applyServerRunEvent(state, event(7, "tool_pending", { callId: "c2", name: "generate_image", code: "waiting_approval", approvalId: "ap-1" }));
    assert.equal(state.toolEvents[1]?.status, "pending");
    assert.equal(state.toolEvents[1]?.pendingCode, "waiting_approval");
    assert.equal(state.status, "waiting");
    assert.notEqual(canvasAgentToolCardView(state.toolEvents[1]!).tone, "error");
    state = applyServerRunEvent(state, event(8, "tool_completed", { callId: "c2", name: "generate_image", outcome: "submitted", result: { ok: true, taskId: "task-1" }, taskId: "task-1", summary: "已提交" }));
    state = applyServerRunEvent(state, event(9, "tool_failed", { callId: "c3", name: "get_node", code: "node_not_found", errorClass: "state_conflict", errorClassLabel: "状态冲突", requiredAction: "reread_canvas", retryable: false, message: "找不到节点" }));
    state = applyServerRunEvent(state, event(10, "memory_updated", {
        status: "applied", revisionId: "rev-1", summary: "用户提出偏好",
        changes: [{ kind: "add", id: "u1", section: "user", after: "喜欢冷色调" }], charCount: 20, capacity: 5000, revision: 2,
    }));
    state = applyServerRunEvent(state, event(11, "run_completed", { text: "画布摘要完成" }));

    assert.equal(state.activityTimeline.map((part) => part.kind === "reasoning" ? part.text : "").join(""), "先看画布");
    assert.equal(state.text, "画布摘要完成");
    assert.equal(state.toolEvents[0]?.status, "completed");
    assert.equal(state.toolEvents[0]?.outcome, "completed");
    assert.equal(state.toolEvents[1]?.status, "completed");
    assert.equal(state.toolEvents[1]?.outcome, "submitted");
    assert.equal(state.toolEvents[1]?.taskId, "task-1");
    assert.equal(canvasAgentToolCardView(state.toolEvents[1]!).statusLabel, "已提交");
    assert.equal(state.toolEvents[2]?.status, "failed");
    assert.equal(state.toolEvents[2]?.errorClass, "state_conflict");
    assert.equal(state.toolEvents[2]?.requiredAction, "reread_canvas");
    assert.equal(canvasAgentToolCardView(state.toolEvents[2]!).tone, "error");
    assert.equal(state.diagnosticId, "diag-1");
    assert.equal(state.terminal, true);
    assert.equal(state.status, "success");
    assert.equal(state.runStatus, "completed");
    assert.equal(state.lastEventSeq, 11);
    assert.equal(serverRunStateToMessagePatch(state).toolEvents?.length, 3);
    assert.equal(state.memoryUpdates.length, 1);
    assert.equal(state.memoryUpdates[0]?.revisionId, "rev-1");
    assert.equal(state.memoryUpdates[0]?.status, "applied");
    assert.equal(state.protocolIssues.length, 0);
});

test("失败净化、快照终态与思考降级提示", () => {
    let state = createServerRunMessageState();
    state = applyServerRunEvent(state, event(1, "thinking_adjusted", { from: "high", to: "off" }));
    assert.match(state.activity || "", /降级/);
    state = applyServerRunEvent(state, event(2, "run_failed", { code: "step_timeout", error: "单步模型调用超时" }));
    assert.equal(state.status, "error");
    assert.equal(state.terminal, true);
    assert.match(state.error || "", /超时/);
    assert.match(String(serverRunStateToMessagePatch(state).text || ""), /超时/);
    const snapshot = applyServerRunSnapshot(createServerRunMessageState(), {
        id: "run-2", projectId: "p", conversationId: "c", status: "failed", revision: 3, latestEventSeq: 0,
        errorCode: "agent_budget_exceeded", error: "预算不足", thinkingLevel: "high",
    });
    assert.equal(snapshot.terminal, true);
    assert.equal(snapshot.thinkingLevel, "high");
    assert.match(snapshot.error || "", /积分预算/);
});

test("model_retry 只裁剪失败尝试已流出的文本与推理增量", () => {
    let state = createServerRunMessageState();
    state = applyServerRunEvent(state, event(1, "message_delta", { messageId: "m1", delta: "之前步骤" }));
    state = applyServerRunEvent(state, event(2, "reasoning_delta", { messageId: "m1", delta: "旧思考" }));
    state = applyServerRunEvent(state, event(3, "message_delta", { messageId: "m1", delta: "失败输出" }));
    state = applyServerRunEvent(state, event(4, "model_retry", {
        attempt: 1, step: 1, errorCode: "step_timeout", discardTextRunes: 4, discardReasoningRunes: 2,
    }));
    assert.equal(state.text, "之前步骤");
    assert.equal(state.activityTimeline.map((part) => part.kind === "reasoning" ? part.text : "").join(""), "旧");
    state = applyServerRunEvent(state, event(5, "message_delta", { messageId: "m1", delta: "新输出" }));
    assert.equal(state.text, "之前步骤新输出");
});

test("等待调用独立于工具终态：迟到等待不能覆盖工具终态或 Run 终态", () => {
    let state = createServerRunMessageState({ runId: "run-wait" });
    state = applyServerRunEvent(state, event(1, "run_status", { status: "waiting_input", revision: 3 }));
    state = applyServerRunEvent(state, event(2, "waiting_call", { status: "waiting", waitingCallId: "w1", runtime: "api", kind: "form", callId: "c1", formId: "f1", formVersion: 1 }));
    assert.equal(state.waitingCall?.status, "waiting");
    assert.equal(state.waitingKind, "form");
    assert.equal(state.status, "waiting");
    assert.match(state.activity || "", /等待表单回答/);

    state = applyServerRunEvent(state, event(3, "tool_pending", { callId: "c1", name: "present_choices", code: "waiting_input", waitingCallId: "w1", formId: "f1", formVersion: 1 }));
    assert.equal(state.toolEvents[0]?.status, "pending");
    assert.equal(state.toolEvents[0]?.pendingCode, "waiting_input");
    state = applyServerRunEvent(state, event(4, "waiting_call", { status: "resuming", waitingCallId: "w1", runtime: "api", kind: "form", callId: "c1", formId: "f1", formVersion: 1 }));
    assert.equal(state.status, "thinking");
    assert.match(state.activity || "", /继续原调用/);
    state = applyServerRunEvent(state, event(5, "tool_completed", { callId: "c1", name: "present_choices", outcome: "answered", result: { ok: true } }));
    assert.equal(state.toolEvents[0]?.status, "completed");
    assert.equal(state.status, "running");

    // 迟到的 resuming 等待不能把已经终态的工具卡拉回等待或覆盖消息状态。
    state = applyServerRunEvent(state, event(6, "waiting_call", { status: "resuming", waitingCallId: "w1", runtime: "api", kind: "form", callId: "c1", formId: "f1", formVersion: 1 }));
    assert.equal(state.toolEvents[0]?.status, "completed");
    assert.equal(state.status, "running");
    assert.equal(state.activity, undefined);

    state = applyServerRunEvent(state, event(7, "run_completed", { text: "已继续完成" }));
    assert.equal(state.terminal, true);
    assert.equal(state.runStatus, "completed");
    state = applyServerRunEvent(state, event(8, "waiting_call", { status: "waiting", waitingCallId: "w1", runtime: "api", kind: "form", callId: "c1", formId: "f1", formVersion: 1 }));
    assert.equal(state.terminal, true);
    assert.equal(state.runStatus, "completed");
    assert.equal(state.status, "success");
    assert.equal(state.waitingCall?.status, "resuming");

    // 刷新恢复快照时等待状态不是终态，且不能推进本地事件游标。
    const waiting = applyServerRunSnapshot(createServerRunMessageState(), {
        id: "run-wait", projectId: "p", conversationId: "c", status: "waiting_input", revision: 3, latestEventSeq: 2,
    });
    assert.equal(waiting.runStatus, "waiting_input");
    assert.equal(waiting.status, "waiting");
    assert.equal(waiting.terminal, false);
    assert.equal(waiting.lastEventSeq, 0);
    assert.equal(waiting.snapshotWatermark, 2);

    let codex = createServerRunMessageState();
    codex = applyServerRunEvent(codex, event(1, "compaction", { type: "compaction_end", compactionFailed: true, factsPreserved: true }));
    assert.match(codex.activity || "", /保留确定事实/);
    assert.equal(codex.terminal, false);
});

test("审批拒绝、过期、失权、接管、超时与取消均为未执行 deferred，不标红不计失败", () => {
    let state = createServerRunMessageState({ runId: "run-1" });
    const cases: Array<[string, AgentRunEventPayloads["tool_deferred"], string]> = [
        ["c1", { callId: "c1", name: "generate_image", code: "approval_deferred", requiredAction: "resend", message: "前置审批暂停，同批调用未执行", waitingCallId: "w12", approvalId: "ap-12" }, "未执行（等待审批）"],
        ["c2", { callId: "c2", name: "generate_image", code: "approval_rejected" }, "已拒绝，未执行"],
        ["c3", { callId: "c3", name: "generate_image", code: "approval_expired" }, "审批已过期，未执行"],
        ["c4", { callId: "c4", name: "generate_image", code: "approval_invalidated" }, "审批已失效，未执行"],
        ["c5", { callId: "c5", name: "generate_image", code: "superseded_by_node", userTaskId: "task-user" }, "已由手动任务接管"],
        ["c6", { callId: "c6", name: "generate_image", code: "timeout" }, "超时，未执行"],
        ["c7", { callId: "c7", name: "generate_image", code: "cancelled" }, "已取消，未执行"],
    ];
    let sequence = 0;
    for (const [callId, payload, label] of cases) {
        state = applyServerRunEvent(state, event(++sequence, "tool_deferred", payload));
        const card = state.toolEvents.find((item) => item.id === callId)!;
        assert.equal(card.status, "deferred");
        assert.equal(canvasAgentToolCardView(card).statusLabel, label);
        assert.notEqual(canvasAgentToolCardView(card).tone, "error");
        assert.notEqual(canvasAgentToolCardView(card).color, "#ef4444");
    }
    const deferred = state.toolEvents.find((item) => item.id === "c1")!;
    const view = canvasAgentToolCardView(deferred);
    assert.match(view.hint || "", /不进入失败/);
    assert.match(view.summary, /前置审批暂停/);
    assert.match(view.details.join(" "), /审批 ap-12/);
    assert.match(view.details.join(" "), /等待调用 w12/);
    assert.equal(state.status, "running");
    assert.notEqual(state.status, "error");
    assert.equal(state.protocolIssues.length, 0);
});

test("无效 tool_completed + waiting_approval 归入 invalid_event 待核对且不覆盖真实终态", () => {
    const invalid = {
        runId: "run-1", sequence: 1, kind: "tool_completed",
        payload: { callId: "c1", name: "generate_image", result: { ok: false, code: "waiting_approval" } },
    } as unknown as AgentRunEvent;
    let state = applyServerRunEvent(createServerRunMessageState({ runId: "run-1" }), invalid);
    assert.equal(state.toolEvents.length, 1);
    assert.equal(state.toolEvents[0]?.status, "pending");
    assert.equal(state.toolEvents[0]?.pendingCode, "needs_review");
    assert.equal(state.toolEvents[0]?.protocolIssue, "invalid_event");
    assert.equal(canvasAgentToolCardView(state.toolEvents[0]!).tone, "review");
    assert.equal(state.protocolIssues[0]?.code, "invalid_event");
    assert.notEqual(state.status, "error");

    // 真实终态已存在时，损坏事件只记录待核对，不覆盖终态、不改回等待。
    let terminal = createServerRunMessageState({ runId: "run-1" });
    terminal = applyServerRunEvent(terminal, event(1, "tool_completed", { callId: "c2", name: "generate_image", outcome: "executed", result: { ok: true } }));
    terminal = applyServerRunEvent(terminal, {
        runId: "run-1", sequence: 2, kind: "tool_completed",
        payload: { callId: "c2", name: "generate_image", outcome: "completed", result: { ok: false, code: "waiting_approval" } },
    } as unknown as AgentRunEvent);
    assert.equal(terminal.toolEvents.find((item) => item.id === "c2")?.status, "completed");
    assert.equal(terminal.toolEvents.find((item) => item.id === "c2")?.outcome, "executed");
    assert.ok(terminal.protocolIssues.some((item) => item.code === "invalid_event" && item.toolCallId === "c2"));
});

test("未知字段与损坏事件显式进入待核对", () => {
    let state = createServerRunMessageState({ runId: "run-1" });
    state = applyServerRunProtocolIssue(state, { code: "unknown_field", message: "tool_completed 载荷包含未知字段", sequence: 1, kind: "tool_completed", toolCallId: "c9", toolName: "generate_image" });
    assert.equal(state.toolEvents.length, 1);
    assert.equal(state.toolEvents[0]?.status, "pending");
    assert.equal(state.toolEvents[0]?.pendingCode, "needs_review");
    assert.equal(state.toolEvents[0]?.protocolIssue, "unknown_field");
    assert.notEqual(canvasAgentToolCardView(state.toolEvents[0]!).tone, "error");
    state = applyServerRunProtocolIssue(state, { code: "unknown_event", message: "收到未知事件类型：foo", sequence: 2, kind: "foo" });
    assert.equal(state.protocolIssues.length, 2);
    assert.equal(state.toolEvents.length, 1);
});

test("重复事件去重、序列缺口缓冲不推进游标，补齐后按序应用", () => {
    let state = createServerRunMessageState({ runId: "run-1" });
    state = applyServerRunEvent(state, event(1, "message_start", { messageId: "m1", role: "assistant" }));
    state = applyServerRunEvent(state, event(2, "message_delta", { messageId: "m1", delta: "a" }));
    assert.equal(state.text, "a");
    assert.equal(state.lastEventSeq, 2);

    // 重复序号不重复计、不覆盖文本。
    state = applyServerRunEvent(state, event(2, "message_delta", { messageId: "m1", delta: "x" }));
    assert.equal(state.text, "a");

    // 乱序：先到 4，缺口 3 未到，不应用也不推进游标。
    state = applyServerRunEvent(state, event(4, "message_delta", { messageId: "m1", delta: "d" }));
    assert.equal(state.lastEventSeq, 2);
    assert.equal(state.text, "a");
    assert.deepEqual(state.sequenceGap, { expected: 3, received: 4 });
    assert.equal(state.pendingEvents.length, 1);

    // 缺口补齐后连续应用 3、4 并清空缺口。
    state = applyServerRunEvent(state, event(3, "message_delta", { messageId: "m1", delta: "c" }));
    assert.equal(state.lastEventSeq, 4);
    assert.equal(state.text, "acd");
    assert.equal(state.sequenceGap, undefined);
    assert.equal(state.pendingEvents.length, 0);

    // 迟到重复事件被忽略。
    state = applyServerRunEvent(state, event(3, "message_delta", { messageId: "m1", delta: "z" }));
    assert.equal(state.text, "acd");
    assert.equal(state.lastEventSeq, 4);
});

test("同一调用重复终态去重、冲突终态保留首个真实回执并记录待核对", () => {
    let state = createServerRunMessageState({ runId: "run-1" });
    state = applyServerRunEvent(state, event(1, "tool_completed", { callId: "c1", name: "generate_image", outcome: "submitted", result: { ok: true, taskId: "t1" }, taskId: "t1" }));
    state = applyServerRunEvent(state, event(2, "tool_completed", { callId: "c1", name: "generate_image", outcome: "submitted", result: { ok: true, taskId: "t1" }, taskId: "t1" }));
    assert.equal(state.toolEvents.length, 1);
    assert.equal(state.protocolIssues.length, 0);
    state = applyServerRunEvent(state, event(3, "tool_failed", { callId: "c1", name: "generate_image", code: "generation_failed", errorClass: "upstream_failure", errorClassLabel: "上游失败", requiredAction: "retry", retryable: true }));
    assert.equal(state.toolEvents[0]?.status, "completed");
    assert.equal(state.toolEvents[0]?.outcome, "submitted");
    assert.equal(state.protocolIssues[0]?.code, "terminal_conflict");
    // 迟到 pending 不覆盖终态，也不产生新问题。
    state = applyServerRunEvent(state, event(4, "tool_pending", { callId: "c1", name: "generate_image", code: "waiting_approval", approvalId: "ap-1" }));
    assert.equal(state.toolEvents[0]?.status, "completed");
    assert.equal(state.protocolIssues.length, 1);
});

test("版本化快照投影与事件水位一致时重建工具卡，不一致时待核对且不推进游标", () => {
    const snapshot: AgentRunSnapshot = {
        id: "run-1", projectId: "p", conversationId: "c", status: "running", revision: 2, latestEventSeq: 2,
        projection: {
            version: 2,
            eventWatermark: 2,
            tools: [
                { kind: "tool_pending", payload: { callId: "c1", name: "generate_image", code: "waiting_approval", approvalId: "ap-1" } },
                { kind: "tool_completed", payload: { callId: "c2", name: "get_node", outcome: "completed", result: { ok: true, nodeId: "n1" } } },
            ],
            waitingCall: { waitingCallId: "w1", runtime: "api", kind: "approval", callId: "c1", tool: "generate_image", formId: "ap-1", formVersion: 1, status: "waiting" },
            contextUsage: [],
        },
    };
    const projected = applyServerRunSnapshot(createServerRunMessageState({ runId: "run-1" }), snapshot);
    assert.equal(projected.toolEvents.length, 2);
    assert.equal(projected.toolEvents[0]?.status, "pending");
    assert.equal(projected.toolEvents[0]?.pendingCode, "waiting_approval");
    assert.equal(projected.toolEvents[1]?.status, "completed");
    assert.equal(projected.toolEvents[1]?.nodeId, "n1");
    // 投影只覆盖字段，不抬高全局消费游标。
    assert.equal(projected.lastEventSeq, 0);
    assert.equal(projected.waitingCall?.waitingCallId, "w1");
    assert.equal(projected.protocolIssues.length, 0);

    // 投影水位之前的旧事件推进连续游标但不回退已投影工具卡。
    const after = applyServerRunEvent(projected, event(1, "tool_started", { callId: "c1", name: "generate_image" }));
    assert.equal(after.lastEventSeq, 1);
    assert.equal(after.toolEvents[0]?.status, "pending");
    const afterSecond = applyServerRunEvent(after, event(2, "message_delta", { messageId: "m1", delta: "ok" }));
    assert.equal(afterSecond.lastEventSeq, 2);
    assert.equal(afterSecond.text, "ok");

    // 水位或版本不一致：不采用投影、不推进游标，并记录待核对。
    const mismatched = applyServerRunSnapshot(createServerRunMessageState({ runId: "run-1" }), {
        ...snapshot, latestEventSeq: 3,
        projection: { ...snapshot.projection!, eventWatermark: 2 },
    });
    assert.equal(mismatched.toolEvents.length, 0);
    assert.equal(mismatched.lastEventSeq, 0);
    assert.equal(mismatched.protocolIssues[0]?.code, "projection_version_mismatch");

    const wrongVersion = applyServerRunSnapshot(createServerRunMessageState({ runId: "run-1" }), {
        ...snapshot,
        projection: { ...snapshot.projection!, version: 1 as unknown as 2 },
    });
    assert.equal(wrongVersion.toolEvents.length, 0);
    assert.equal(wrongVersion.lastEventSeq, 0);
    assert.equal(wrongVersion.protocolIssues[0]?.code, "projection_version_mismatch");

    const missingUsage = applyServerRunSnapshot(createServerRunMessageState({ runId: "run-1" }), {
        ...snapshot,
        projection: { ...snapshot.projection!, contextUsage: undefined as unknown as [] },
    });
    assert.equal(missingUsage.toolEvents.length, 0);
    assert.equal(missingUsage.protocolIssues[0]?.code, "projection_version_mismatch");

    // 旧快照水位落后于本地已应用事件：不覆盖本地工具卡，不回退游标。
    const stale = applyServerRunSnapshot(afterSecond, {
        ...snapshot,
        latestEventSeq: 1,
        projection: { ...snapshot.projection!, eventWatermark: 1, tools: [] },
    });
    assert.equal(stale.toolEvents.length, 2);
    assert.equal(stale.lastEventSeq, 2);
});

test("取消事件不会残留等待你处理状态", () => {
    let state = createServerRunMessageState({ runId: "run-1" });
    state = applyServerRunEvent(state, event(1, "run_status", { status: "running", revision: 1 }));
    state = applyServerRunEvent(state, event(2, "run_cancelled", { code: "cancelled" }));
    assert.equal(state.status, "success");
    assert.equal(state.activity, undefined);
    assert.equal(state.runStatus, "cancelled");

    let fromStatus = createServerRunMessageState({ runId: "run-1" });
    fromStatus = applyServerRunEvent(fromStatus, event(1, "run_status", { status: "cancelled", revision: 2 }));
    assert.equal(fromStatus.status, "success");
    assert.equal(fromStatus.activity, undefined);

    const fromSnapshot = applyServerRunSnapshot(createServerRunMessageState({ runId: "run-1" }), {
        id: "run-1",
        status: "cancelled",
        latestEventSeq: 0,
    } as AgentRunSnapshot);
    assert.equal(fromSnapshot.status, "success");
    assert.equal(fromSnapshot.activity, undefined);
});

test("游标 10 先收到水位 13 投影：续放正文思考一次、工具不重复、用量取 12", () => {
    const usagePayload = {
        schemaVersion: 1 as const, scope: "model_input" as const, state: "available" as const,
        source: "provider_input" as const, step: 2, attempt: 1, tokens: 1000,
        contextWindow: 128000, maxOutputTokens: 16384, inputBudget: 106496,
        breakdown: [{ key: "tools" as const, tokens: 400 }, { key: "conversation" as const, tokens: 600 }],
    };
    const snapshot: AgentRunSnapshot = {
        id: "run-1", projectId: "p", conversationId: "c", status: "completed", revision: 4, latestEventSeq: 13,
        projection: {
            version: 2, eventWatermark: 13, waitingCall: null,
            tools: [{ kind: "tool_completed", payload: { callId: "c13", name: "get_node", outcome: "completed", result: { ok: true, nodeId: "n1" } } }],
            contextUsage: [{ sequence: 12, payload: usagePayload }],
        },
    };
    let state = createServerRunMessageState({ runId: "run-1", lastEventSeq: 10, text: "前缀" });
    state = applyServerRunSnapshot(state, snapshot);
    // 终态快照先到不提前清空 runId 或收尾；投影不抬高全局游标。
    assert.equal(state.terminal, false);
    assert.equal(state.runId, "run-1");
    assert.equal(state.lastEventSeq, 10);
    assert.equal(state.contextUsage?.modelInput?.sequence, 12);
    const projectedModel = state.contextUsage?.modelInput?.payload;
    assert.equal(projectedModel?.scope, "model_input");
    assert.equal(projectedModel?.state, "available");
    assert.equal(projectedModel?.state === "available" ? projectedModel.tokens : 0, 1000);
    assert.equal(state.toolEvents.length, 1);

    state = applyServerRunEvent(state, event(11, "message_delta", { messageId: "m1", delta: "正文" }));
    state = applyServerRunEvent(state, event(12, "context_usage", usagePayload));
    state = applyServerRunEvent(state, event(12, "reasoning_delta", { messageId: "m1", delta: "思考" }));
    state = applyServerRunEvent(state, event(13, "tool_completed", { callId: "c13", name: "get_node", outcome: "completed", result: { ok: true, nodeId: "n1" } }));
    assert.equal(state.lastEventSeq, 13);
    assert.equal(state.text, "前缀正文");
    assert.equal(state.activityTimeline.map((part) => part.kind === "reasoning" ? part.text : "").join(""), "");
    assert.equal(state.toolEvents.length, 1);
    assert.equal(state.contextUsage?.modelInput?.sequence, 12);
    assert.equal(state.protocolIssues.length, 0);
    assert.equal(state.terminal, true);
    assert.equal(state.runStatus, "completed");
});

test("投影后压缩失效 14 与迟到汇总不会恢复旧快照", () => {
    const initialPayload = {
        schemaVersion: 1 as const, scope: "session" as const, state: "available" as const,
        source: "pi_estimate" as const, tokens: 320, contextWindow: 128000,
    };
    let state = createServerRunMessageState({
        runId: "run-1", lastEventSeq: 13,
        contextUsage: { session: { sequence: 13, payload: initialPayload } },
    });
    state = applyServerRunEvent(state, event(14, "context_usage", { schemaVersion: 1, scope: "session", state: "invalidated", reason: "compacted" }));
    assert.equal(state.contextUsage?.session?.payload.state, "invalidated");
    // 迟到的旧序号汇总不覆盖失效记录。
    const stale = applyServerRunEvent(state, event(12, "context_usage", initialPayload));
    assert.equal(stale.contextUsage?.session?.payload.state, "invalidated");
    // 新序号可以重建估算。
    state = applyServerRunEvent(state, event(15, "context_usage", { ...initialPayload, tokens: 640 }));
    assert.equal(state.contextUsage?.session?.sequence, 15);
    assert.equal(state.contextUsage?.session?.payload.state, "available");
});

test("可信坏事件推进连续游标并记录协议问题，不应用坏载荷", () => {
    let state = createServerRunMessageState({ runId: "run-1", lastEventSeq: 10 });
    state = applyServerRunEvent(state, event(12, "message_delta", { messageId: "m1", delta: "缓冲" }));
    assert.equal(state.pendingEvents.length, 1);
    state = applyServerRunProtocolIssue(state, { code: "invalid_event", message: "损坏载荷", sequence: 11, kind: "context_usage" }, true);
    assert.equal(state.lastEventSeq, 12);
    assert.equal(state.text, "缓冲");
    assert.equal(state.protocolIssues[0]?.code, "invalid_event");
    // 身份/序号不可信（非紧邻或缺失序号）时不跳号。
    const untrusted = applyServerRunProtocolIssue(createServerRunMessageState({ runId: "run-1", lastEventSeq: 10 }), { code: "invalid_event", message: "坏载荷", sequence: 12, kind: "context_usage" }, true);
    assert.equal(untrusted.lastEventSeq, 10);
});

test("思考与工具调用按事件时序记录活动时间线，重试裁剪只回退尾部思考", () => {
    let state = createServerRunMessageState({ runId: "run-1" });
    state = applyServerRunEvent(state, event(1, "message_start", { messageId: "m1", role: "assistant" }));
    state = applyServerRunEvent(state, event(2, "reasoning_delta", { messageId: "m1", delta: "先读取" }));
    state = applyServerRunEvent(state, event(3, "tool_started", { callId: "c1", name: "get_canvas_summary" }));
    state = applyServerRunEvent(state, event(4, "tool_completed", { callId: "c1", name: "get_canvas_summary", outcome: "completed", result: { ok: true } }));
    state = applyServerRunEvent(state, event(5, "reasoning_delta", { messageId: "m1", delta: "再判断" }));
    state = applyServerRunEvent(state, event(6, "tool_started", { callId: "c2", name: "get_node" }));
    assert.deepEqual(state.activityTimeline.map((segment) => segment.kind === "reasoning" ? `reasoning:${segment.text}` : `tool:${segment.callId}`), [
        "reasoning:先读取", "tool:c1", "reasoning:再判断", "tool:c2",
    ]);
    // 工具后续状态更新不改变它在时间线中的位置。
    state = applyServerRunEvent(state, event(7, "tool_completed", { callId: "c2", name: "get_node", outcome: "completed", result: { ok: true } }));
    state = applyServerRunEvent(state, event(8, "reasoning_delta", { messageId: "m1", delta: "结论" }));
    assert.deepEqual(state.activityTimeline.map((segment) => segment.kind === "reasoning" ? `reasoning:${segment.text}` : `tool:${segment.callId}`), [
        "reasoning:先读取", "tool:c1", "reasoning:再判断", "tool:c2", "reasoning:结论",
    ]);
    // 模型重试只裁剪尾部尚未提交的思考，前面的思考与工具位置保持不变。
    state = applyServerRunEvent(state, event(9, "model_retry", { attempt: 1, step: 2, discardReasoningRunes: 1 }));
    assert.equal(state.activityTimeline.map((part) => part.kind === "reasoning" ? part.text : "").join(""), "先读取再判断结");
    const last = state.activityTimeline.at(-1);
    assert.equal(last?.kind, "reasoning");
    assert.equal(last?.kind === "reasoning" ? last.text : "", "结");
    const patch = serverRunStateToMessagePatch(state);
    assert.deepEqual(patch.activityTimeline?.map((segment) => segment.kind), ["reasoning", "tool", "reasoning", "tool", "reasoning"]);
    // 恢复状态可继续续写，不会把新思考嫁接到最后一个工具之后丢失顺序。
    const restored = createServerRunMessageState({ runId: "run-1", activityTimeline: patch.activityTimeline });
    const next = applyServerRunEvent({ ...restored, lastEventSeq: 9 }, event(10, "reasoning_delta", { messageId: "m1", delta: "论" }));
    const nextLast = next.activityTimeline.at(-1);
    assert.equal(nextLast?.kind === "reasoning" ? nextLast.text : "", "结论");
});

test("工具完成事件只保存白名单回执，快照恢复一致且不保存原始结果", () => {
    const result = {
        ok: true,
        message: "读取完成 token=secret-token",
        project: { id: "project-secret", title: "演示项目" },
        nodes: [{ id: "node-secret", type: "image", title: "原始标题", metadata: { content: "data:image/png;base64,AAAA" } }],
        connections: [{ id: "conn-secret" }],
        selectedNodeIds: ["node-secret"],
        rawUpstream: { token: "secret-token", body: "secret-body" },
    };
    let state = createServerRunMessageState({ runId: "run-receipt" });
    state = applyServerRunEvent(state, event(1, "tool_started", { callId: "sum", name: "get_canvas_summary" }));
    state = applyServerRunEvent(state, event(2, "tool_completed", { callId: "sum", name: "get_canvas_summary", outcome: "completed", result }));
    const card = state.toolEvents[0]!;
    assert.equal("result" in card, false);
    assert.ok(card.receipt?.facts.some((fact) => fact === "画布「演示项目」：1 个节点、1 条连线、选中 1 个节点"));
    assert.ok(card.receipt?.facts.some((fact) => fact === "节点类型：图片 1"));
    const storedReceipt = JSON.stringify(card.receipt);
    assert.doesNotMatch(storedReceipt, /project-secret|node-secret|conn-secret|原始标题|secret-token|secret-body|data:image|rawUpstream/);

    const snapshot = applyServerRunSnapshot(createServerRunMessageState({ runId: "run-receipt" }), {
        id: "run-receipt", projectId: "p", conversationId: "c", status: "completed", revision: 1, latestEventSeq: 2,
        projection: { version: 2, eventWatermark: 2, waitingCall: null, contextUsage: [], tools: [{ kind: "tool_completed", payload: { callId: "sum", name: "get_canvas_summary", outcome: "completed", result } }] },
    });
    assert.deepEqual(snapshot.toolEvents[0]?.receipt, card.receipt);
});

test("终态不倒退：迟到状态与冲突终态保留首个真实终态并记录待核对", () => {
    let state = createServerRunMessageState({ runId: "run-terminal" });
    state = applyServerRunEvent(state, event(1, "run_completed", { text: "真实完成" }));
    state = applyServerRunEvent(state, event(2, "run_status", { status: "running", revision: 2 }));
    state = applyServerRunEvent(state, event(3, "run_cancelled", { code: "cancelled" }));
    state = applyServerRunEvent(state, event(4, "run_failed", { code: "late", error: "迟到失败" }));
    assert.equal(state.terminal, true);
    assert.equal(state.runStatus, "completed");
    assert.equal(state.status, "success");
    assert.equal(state.text, "真实完成");
    assert.ok(state.protocolIssues.some((item) => item.code === "terminal_conflict"));
    const staleSnapshot: AgentRunSnapshot = { id: "run-terminal", projectId: "p", conversationId: "c", status: "cancelled", revision: 2, latestEventSeq: 4 };
    state = applyServerRunSnapshot(state, staleSnapshot);
    assert.equal(state.runStatus, "completed");
    assert.equal(state.status, "success");
});

test("工具参数错误回执投影保留原 callId 与 reason/taskSubmitted，不变成笼统错误", () => {
    let state = createServerRunMessageState({ runId: "run-1" });
    state = applyServerRunEvent(state, event(1, "run_status", { status: "running", revision: 1 }));
    state = applyServerRunEvent(state, event(2, "tool_failed", {
        callId: "bad-json", name: "get_node", code: "invalid_arguments",
        errorClass: "invalid_arguments", errorClassLabel: "参数错误", retryable: false,
        requiredAction: "fix_arguments", reason: "invalid_tool_arguments", taskSubmitted: false,
        field: "arguments", issue: "invalid_json", expected: "合法 JSON 对象",
        guidance: "请修正后以新的调用 ID 重新提交", message: "arguments 不是合法的 JSON 对象",
        attempt: 1, maxAttempts: 3, correctionStatus: "correcting",
    }));
    assert.equal(state.toolEvents.length, 1);
    assert.equal(state.toolEvents[0]?.id, "bad-json");
    assert.equal(state.toolEvents[0]?.reason, "invalid_tool_arguments");
    assert.equal(state.toolEvents[0]?.taskSubmitted, false);
    assert.equal(state.toolEvents[0]?.field, "arguments");
    assert.equal(state.toolEvents[0]?.issue, "invalid_json");
    assert.equal(state.toolEvents[0]?.correctionStatus, "correcting");
});

test("agent_delta 按 messageId 隔离实时合并，message_end 原子替换绝不双拼错字，model_retry 清空临时缓冲", () => {
    let state = createServerRunMessageState({ runId: "run-delta" });
    state = applyServerRunEvent(state, event(1, "run_status", { status: "running", revision: 1 }));
    state = applyServerRunEvent(state, event(2, "message_start", { messageId: "m1", role: "assistant" }));

    // 临时流到达（模拟中间丢帧，只收到部分 token）：不推进 lastEventSeq
    state = applyServerRunEphemeralDelta(state, { runId: "run-delta", messageId: "m1", kind: "reasoning", delta: "先思" });
    state = applyServerRunEphemeralDelta(state, { runId: "run-delta", messageId: "m1", kind: "reasoning", delta: "考" });
    state = applyServerRunEphemeralDelta(state, { runId: "run-delta", messageId: "m1", kind: "text", delta: "第一" });
    state = applyServerRunEphemeralDelta(state, { runId: "run-delta", messageId: "m1", kind: "text", delta: "步" });
    assert.equal(state.lastEventSeq, 2);
    assert.equal(state.text, "第一步");
    assert.equal(state.activityTimeline.map((part) => (part.kind === "reasoning" ? part.text : "")).join(""), "先思考");

    // 权威 message_end 检查点到达：原子替换临时缓冲（即使前面丢了字也精确对齐，且绝不双拼）
    state = applyServerRunEvent(state, event(3, "message_end", {
        messageId: "m1",
        text: "第一步完整正文。",
        reasoning: "先思考完整推导",
    }));
    assert.equal(state.lastEventSeq, 3);
    assert.equal(state.text, "第一步完整正文。");
    assert.deepEqual(state.ephemeralText, {});
    assert.deepEqual(state.ephemeralReasoning, {});
    assert.equal(state.activityTimeline.map((part) => (part.kind === "reasoning" ? part.text : "")).join(""), "先思考完整推导");

    // 迟到的 m1 agent_delta 绝不再拼接到已完成的消息上
    state = applyServerRunEphemeralDelta(state, { runId: "run-delta", messageId: "m1", kind: "text", delta: "迟到幽灵字" });
    state = applyServerRunEphemeralDelta(state, { runId: "run-delta", messageId: "m1", kind: "reasoning", delta: "迟到思考" });
    assert.equal(state.text, "第一步完整正文。");
    assert.equal(state.activityTimeline.map((part) => (part.kind === "reasoning" ? part.text : "")).join(""), "先思考完整推导");

    // 第二条消息流式到一半触发 model_retry：直接清空 m2 临时缓冲，不影响已落盘的 m1
    state = applyServerRunEvent(state, event(4, "message_start", { messageId: "m2", role: "assistant" }));
    state = applyServerRunEphemeralDelta(state, { runId: "run-delta", messageId: "m2", kind: "reasoning", delta: "失败推导" });
    state = applyServerRunEphemeralDelta(state, { runId: "run-delta", messageId: "m2", kind: "text", delta: "错误半句" });
    assert.equal(state.text, "第一步完整正文。错误半句");

    state = applyServerRunEvent(state, event(5, "model_retry", {
        attempt: 1,
        step: 2,
        messageId: "m2",
        errorCode: "step_timeout",
    }));
    assert.equal(state.text, "第一步完整正文。");
    assert.deepEqual(state.ephemeralText, {});
    assert.deepEqual(state.ephemeralReasoning, {});
    assert.equal(state.activityTimeline.map((part) => (part.kind === "reasoning" ? part.text : "")).join(""), "先思考完整推导");

    // 重试后重新流式并由 message_end 原子收敛
    state = applyServerRunEphemeralDelta(state, { runId: "run-delta", messageId: "m2", kind: "text", delta: "正确" });
    state = applyServerRunEvent(state, event(6, "message_end", { messageId: "m2", text: "正确回答。" }));
    assert.equal(state.text, "第一步完整正文。正确回答。");
});

test("tool_completed / canvas_changed 提取 undo 回执，canvas_undone（含终态后到达）幂等置为 undone", () => {
    const hash1 = "1".repeat(64);
    const hash2 = "2".repeat(64);
    const hash3 = "3".repeat(64);
    const undo1 = { runId: "run-1", canvasId: "p1", stepId: "c1", expectedSnapshotHash: hash1 };
    const undo2 = { runId: "run-1", canvasId: "p1", stepId: "c2", expectedSnapshotHash: hash2 };

    let state = createServerRunMessageState({ runId: "run-1" });
    state = applyServerRunEvent(state, event(1, "tool_started", { callId: "c1", name: "update_node" }));
    // 场景 A：tool_completed 顶层直接携带 undo
    state = applyServerRunEvent(state, event(2, "tool_completed", {
        callId: "c1",
        name: "update_node",
        outcome: "executed",
        result: { ok: true, nodeId: "n1" },
        nodeId: "n1",
        undo: undo1,
    }));
    // 场景 B：先 tool_started，由 canvas_changed 回填 undo，再 tool_completed（同时测试 result.undo 兜底）
    state = applyServerRunEvent(state, event(3, "tool_started", { callId: "c2", name: "create_text_node" }));
    state = applyServerRunEvent(state, event(4, "canvas_changed", { revision: 5, projectId: "p1", undo: undo2 }));
    state = applyServerRunEvent(state, event(5, "tool_completed", {
        callId: "c2",
        name: "create_text_node",
        outcome: "executed",
        result: { ok: true, nodeId: "n2" },
        nodeId: "n2",
    }));
    // 场景 C：仅在 payload.result.undo 中携带回执
    const undo3 = { runId: "run-1", canvasId: "p1", stepId: "c3", expectedSnapshotHash: hash3 };
    state = applyServerRunEvent(state, event(6, "tool_completed", {
        callId: "c3",
        name: "update_node",
        outcome: "executed",
        result: { ok: true, nodeId: "n3", undo: undo3 },
        nodeId: "n3",
    }));

    assert.deepEqual(state.toolEvents.find((item) => item.id === "c1")?.undo, undo1);
    assert.equal(state.toolEvents.find((item) => item.id === "c1")?.undoStatus, "applied");
    assert.deepEqual(state.toolEvents.find((item) => item.id === "c2")?.undo, undo2);
    assert.equal(state.toolEvents.find((item) => item.id === "c2")?.undoStatus, "applied");
    assert.deepEqual(state.toolEvents.find((item) => item.id === "c3")?.undo, undo3);
    assert.equal(state.toolEvents.find((item) => item.id === "c3")?.undoStatus, "applied");

    // Run 终态后仍可消费 canvas_undone 事件并幂等标记对应步骤为 undone
    state = applyServerRunEvent(state, event(7, "run_completed", { text: "已完成" }));
    assert.equal(state.terminal, true);
    state = applyServerRunEvent(state, event(8, "canvas_undone", {
        canvasId: "p1",
        stepId: "c3",
        snapshotHash: hash2,
        revision: 6,
    }));
    assert.equal(state.toolEvents.find((item) => item.id === "c3")?.undoStatus, "undone");
    assert.equal(state.toolEvents.find((item) => item.id === "c2")?.undoStatus, "applied");

    // 刷新恢复时投影中的 undo 与 undoStatus 完整保留且不倒退
    const restored = applyServerRunSnapshot(createServerRunMessageState({ runId: "run-1" }), {
        id: "run-1",
        projectId: "p1",
        conversationId: "conv-1",
        status: "completed",
        revision: 6,
        latestEventSeq: 8,
        projection: {
            version: 2,
            eventWatermark: 8,
            waitingCall: null,
            contextUsage: [],
            tools: [
                {
                    kind: "tool_completed",
                    payload: {
                        callId: "c3",
                        name: "update_node",
                        outcome: "executed",
                        result: { ok: true, nodeId: "n3" },
                        nodeId: "n3",
                        undo: undo3,
                        undoStatus: "undone",
                    },
                },
            ],
        },
    });
    assert.deepEqual(restored.toolEvents[0]?.undo, undo3);
    assert.equal(restored.toolEvents[0]?.undoStatus, "undone");
});

test("人工审批晋升为 waiting_media 后，工具卡从 waiting_approval 切为 waiting_media 且不残留待确认态", () => {
    let state = createServerRunMessageState({ runId: "run-media-1" });
    state = applyServerRunEvent(state, event(1, "tool_started", { callId: "call-1", name: "edit_image" }));
    state = applyServerRunEvent(state, event(2, "tool_pending", {
        callId: "call-1",
        name: "edit_image",
        code: "waiting_approval",
        summary: "等待确认编辑图片",
        waitingCallId: "wc-1",
        approvalId: "ap-1",
        intentId: "intent-1",
        kind: "approval",
    }));
    state = applyServerRunEvent(state, event(3, "waiting_call", {
        waitingCallId: "wc-1",
        runtime: "api",
        kind: "approval",
        callId: "call-1",
        tool: "edit_image",
        formId: "ap-1",
        formVersion: 1,
        status: "waiting",
    }));
    assert.equal(state.toolEvents[0]?.pendingCode, "waiting_approval");
    assert.equal(state.waitingCall?.kind, "approval");

    // 审批通过后后端按序发出 tool_pending(waiting_media) -> waiting_call(media) -> run_status(waiting_media)
    state = applyServerRunEvent(state, event(4, "tool_pending", {
        callId: "call-1",
        name: "edit_image",
        code: "waiting_media",
        summary: "媒体任务已提交，正在等待生成完成",
        waitingCallId: "wc-1",
        approvalId: "ap-1",
        intentId: "intent-1",
        taskId: "task-999",
        kind: "media",
    }));
    state = applyServerRunEvent(state, event(5, "waiting_call", {
        waitingCallId: "wc-1",
        runtime: "api",
        kind: "media",
        callId: "call-1",
        tool: "edit_image",
        formId: "ap-1",
        formVersion: 1,
        taskId: "task-999",
        status: "waiting",
    }));
    state = applyServerRunEvent(state, event(6, "run_status", { status: "waiting_media", revision: 3 }));

    assert.equal(state.toolEvents[0]?.status, "pending");
    assert.equal(state.toolEvents[0]?.pendingCode, "waiting_media");
    assert.equal(state.toolEvents[0]?.taskId, "task-999");
    assert.equal(state.waitingCall?.kind, "media");
    assert.equal(state.waitingKind, "media");
    assert.equal(state.runStatus, "waiting_media");
    assert.equal(state.protocolIssues.length, 0);
});
