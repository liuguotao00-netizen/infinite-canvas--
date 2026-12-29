import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, test } from "vitest";

import { AGENT_RUN_EVENT_KINDS, parseAgentRunEvent, parseAgentRunSnapshot, type AgentRunEventKind } from "./agent-run";
import { parseAgentEphemeralDelta } from "./agent-run/schemas";
import { applyServerRunEvent, applyServerRunSnapshot, createServerRunMessageState } from "../../workspace/agent/core/server-events";

const contractFixtures = JSON.parse(
    readFileSync(resolve(process.cwd(), "../testdata/agent-context-usage/contract.json"), "utf8"),
) as Array<Record<string, unknown>>;

const backendEventGolden = JSON.parse(
    readFileSync(resolve(process.cwd(), "../testdata/agent-events/contract.golden.json"), "utf8"),
) as {
    events: Array<Record<string, unknown>>;
    ephemeralDeltas: Array<Record<string, unknown>>;
    snapshots: Array<Record<string, unknown>>;
};

type RawEvent = { runId: string; sequence: number; kind: string; payload: Record<string, unknown>; createdAt?: string };

function rawEvent(sequence: number, kind: string, payload: Record<string, unknown>): RawEvent {
    return { runId: "run-1", sequence, kind, payload };
}

const VALID_SNAPSHOT_HASH = "a".repeat(64);
const VALID_UNDO_RECEIPT = {
    runId: "run-1",
    canvasId: "p1",
    stepId: "c6",
    expectedSnapshotHash: VALID_SNAPSHOT_HASH,
};

const validToolEvents: Array<{ kind: AgentRunEventKind; payload: Record<string, unknown>; label: string }> = [
    {
        kind: "tool_started", label: "工具开始",
        payload: { callId: "c1", name: "generate_image", arguments: { prompt: "猫" }, groupId: "g1", summary: "正在创建图片节点", attempt: 1, maxAttempts: 3 },
    },
    {
        kind: "tool_pending", label: "等待审批",
        payload: { callId: "c1", name: "generate_image", code: "waiting_approval", summary: "待用户确认，尚未执行", waitingCallId: "w1", approvalId: "ap-1", intentId: "i1", formId: "ap-1", formVersion: 1, kind: "approval" },
    },
    {
        kind: "tool_pending", label: "等待表单输入",
        payload: { callId: "c2", name: "present_choices", code: "waiting_input", summary: "等待用户输入", waitingCallId: "w2", formId: "f2", formVersion: 2, kind: "form" },
    },
    {
        kind: "tool_pending", label: "待核对",
        payload: { callId: "c3", name: "generate_video", code: "needs_review", summary: "执行结果待核对", waitingCallId: "w3", approvalId: "ap-3" },
    },
    {
        kind: "tool_pending", label: "失租中断待核对",
        payload: { callId: "c4", name: "update_node", code: "interrupted", summary: "租约中断，结果待核对", groupId: "g4", attempt: 1, maxAttempts: 3 },
    },
    {
        kind: "tool_completed", label: "通用完成",
        payload: { callId: "c5", name: "get_canvas_summary", outcome: "completed", result: { ok: true, summary: "3 个节点" }, summary: "已读取", diagnosticId: "diag-1" },
    },
    {
        kind: "tool_completed", label: "画布写入已执行",
        payload: { callId: "c6", name: "update_node", outcome: "executed", result: { ok: true, revision: 4, nodeIds: ["n1"] }, nodeId: "n1", nodeIds: ["n1"], revision: 4, mutationId: "m1", waitingCallId: "w4", billing: { status: "settled" }, undo: VALID_UNDO_RECEIPT, undoStatus: "applied" },
    },
    {
        kind: "tool_completed", label: "仅创建草稿",
        payload: {
            callId: "c7", name: "generate_image", outcome: "draft_created",
            result: { ok: true, nodeId: "n2", submitted: false }, nodeId: "n2", revision: 5,
            delivery: { draft: { nodeId: "n2", revision: 5, submitted: false }, submission: { submitted: false, known: true } },
        },
    },
    {
        kind: "tool_completed", label: "真实任务已提交",
        payload: {
            callId: "c8", name: "generate_video", outcome: "submitted",
            result: { ok: true, taskId: "task-1", submitted: true }, taskId: "task-1",
            delivery: { submission: { submitted: true, taskId: "task-1" }, generation: { status: "running", taskId: "task-1" }, billing: { state: "reserved" } },
        },
    },
    {
        kind: "tool_completed", label: "生成结果部分物化",
        payload: {
            callId: "c9", name: "generate_image", outcome: "materialized",
            result: { ok: true, nodeId: "n3" }, nodeId: "n3",
            delivery: {
                generation: { status: "succeeded" },
                materialization: { expected: 2, materialized: 1, failedOutputIndexes: [1] },
                writeback: { state: "failed", nodeId: "n3" },
                billing: { state: "pending_review" },
            },
        },
    },
    {
        kind: "tool_completed", label: "表单答案已受理",
        payload: { callId: "c10", name: "present_choices", outcome: "answered", result: { ok: true, waitingInput: false } },
    },
    {
        kind: "tool_failed", label: "真实参数失败",
        payload: {
            callId: "c11", name: "apply_canvas_batch", code: "tool_validation_failed", errorClass: "invalid_arguments",
            errorClassLabel: "参数错误", retryable: true, requiredAction: "fix_arguments",
            message: "actions[1].arguments.nodeId 应为字符串", field: "actions[1].arguments.nodeId",
            issue: "类型不符", expected: "string", guidance: "修正字段类型或使用引用", exampleArguments: { nodeId: "n1" },
            groupId: "g2", attempt: 1, maxAttempts: 3, correctionStatus: "correcting", result: { ok: false, code: "tool_validation_failed" },
        },
    },
    {
        kind: "tool_deferred", label: "审批暂停未执行",
        payload: {
            callId: "c12", name: "generate_image", code: "approval_deferred",
            requiredAction: "resend", reason: "approval_pending", message: "前置审批暂停，同批调用未执行",
            waitingCallId: "w12", approvalId: "ap-12", intentId: "intent-12",
            completedActions: [{ callId: "c11", name: "create_text_node", outcome: "draft_created", summary: "已创建文本草稿" }],
            result: { ok: false, code: "approval_deferred", deferred: true, executed: false },
        },
    },
    {
        kind: "tool_deferred", label: "同节点手动提交接管",
        payload: { callId: "c13", name: "generate_image", code: "superseded_by_node", requiredAction: "resend", userTaskId: "task-user-1", reason: "用户手动提交同节点生成" },
    },
    {
        kind: "tool_deferred", label: "审批拒绝",
        payload: { callId: "c14", name: "generate_image", code: "approval_rejected", requiredAction: "review", reason: "用户拒绝" },
    },
    {
        kind: "tool_deferred", label: "审批过期",
        payload: { callId: "c15", name: "generate_image", code: "approval_expired" },
    },
    {
        kind: "tool_deferred", label: "审批失效",
        payload: { callId: "c16", name: "generate_image", code: "approval_invalidated", requiredAction: "review", reason: "权限变化" },
    },
    {
        kind: "tool_deferred", label: "确定未执行超时",
        payload: { callId: "c17", name: "get_node", code: "timeout", requiredAction: "report_to_user" },
    },
    {
        kind: "tool_deferred", label: "提交前取消",
        payload: { callId: "c18", name: "get_node", code: "cancelled", requiredAction: "report_to_user" },
    },
];

describe("Agent Run 终态事件协议样例", () => {
    test("全部契约事件类型都有可解析样例", () => {
        const covered = new Set<AgentRunEventKind>([
            ...validToolEvents.map((item) => item.kind),
            "run_status", "message_start", "message_delta", "message_end", "reasoning_delta", "task_facts", "context_usage",
            "thinking_adjusted", "model_retry", "route_changed", "canvas_changed", "canvas_undone", "compaction", "waiting_call",
            "media_batch_progress", "memory_updated", "run_completed", "run_failed", "run_cancelled",
        ]);
        expect([...covered].sort()).toEqual([...AGENT_RUN_EVENT_KINDS].sort());
    });

    test.each(validToolEvents)("合法工具事件 $kind · $label", (item) => {
        const parsed = parseAgentRunEvent(rawEvent(1, item.kind, item.payload));
        expect(parsed.ok).toBe(true);
        if (parsed.ok) {
            expect(parsed.event.kind).toBe(item.kind);
            expect(parsed.event.payload).toMatchObject({ callId: item.payload.callId, name: item.payload.name });
        }
    });

    test("合法非工具事件样例与等待独立状态", () => {
        const samples: Array<{ kind: string; payload: Record<string, unknown> }> = [
            { kind: "run_status", payload: { status: "waiting_approval", revision: 3 } },
            { kind: "message_start", payload: { messageId: "m1", role: "assistant" } },
            { kind: "message_delta", payload: { messageId: "m1", delta: "你好" } },
            { kind: "message_end", payload: { messageId: "m1", text: "你好", reasoning: "思考" } },
            { kind: "reasoning_delta", payload: { messageId: "m1", delta: "思考" } },
            { kind: "task_facts", payload: { taskId: "task-1", status: "running" } },
            {
                kind: "media_batch_progress",
                payload: {
                    batchId: "batch-1",
                    mode: "image",
                    phase: "running",
                    concurrency: 3,
                    total: 2,
                    delta: true,
                    items: [{ index: 0, nodeId: "n-1", title: "分镜1", status: "succeeded", attempts: 1 }],
                },
            },
            { kind: "context_usage", payload: contractFixtures[0] },
            { kind: "thinking_adjusted", payload: { from: "high", to: "off", reason: "timeout", attempt: 1 } },
            { kind: "model_retry", payload: { attempt: 1, step: 2, errorCode: "step_timeout", discardTextRunes: 3, discardReasoningRunes: 1 } },
            { kind: "route_changed", payload: { fromRouteId: "r1", toRouteId: "r2", step: 2 } },
            { kind: "canvas_changed", payload: { revision: 9, baseRevision: 8, mutationId: "m1", nodeIds: ["n1"], projectId: "p1", source: "agent", undo: VALID_UNDO_RECEIPT } },
            { kind: "canvas_undone", payload: { canvasId: "p1", stepId: "c6", snapshotHash: VALID_SNAPSHOT_HASH, revision: 10, reason: "用户撤销" } },
            { kind: "compaction", payload: { type: "compaction_end", compactionFailed: true, factsPreserved: true, checkpointHash: "h1", checkpointVersion: 2 } },
            { kind: "waiting_call", payload: { waitingCallId: "w1", runtime: "api", kind: "approval", callId: "c1", tool: "generate_image", formId: "ap-1", formVersion: 1, status: "waiting" } },
            { kind: "memory_updated", payload: { revisionId: "rev-1", status: "applied", summary: "偏好", changes: [{ kind: "add", id: "u1", section: "user", after: "冷色调" }], charCount: 10, capacity: 5000, revision: 2 } },
            { kind: "run_completed", payload: { text: "完成", state: "{}" } },
            { kind: "run_failed", payload: { code: "step_timeout", error: "超时" } },
            { kind: "run_cancelled", payload: { code: "cancelled", error: "用户取消" } },
        ];
        for (const sample of samples) {
            const parsed = parseAgentRunEvent(rawEvent(1, sample.kind, sample.payload));
            expect(parsed.ok, sample.kind).toBe(true);
        }
    });

    test("同一组双范围用量样本逐项作为单条事件严格解析", () => {
        expect(contractFixtures).toHaveLength(4);
        for (const payload of contractFixtures) {
            const parsed = parseAgentRunEvent(rawEvent(1, "context_usage", payload));
            expect(parsed.ok).toBe(true);
        }
    });

    test.each([
        ["未知事件类型", rawEvent(1, "approval_decided", { approvalId: "ap-1" }), "unknown_event"],
        ["旧 choices 事件", rawEvent(1, "choices", { questions: [{ question: "选哪个？", options: ["A", "B"] }] }), "unknown_event"],
        ["tool_completed 缺少 outcome", rawEvent(1, "tool_completed", { callId: "c1", name: "generate_image", result: { ok: false, code: "waiting_approval" } }), "invalid_event"],
        ["tool_completed 携带失败结果", rawEvent(1, "tool_completed", { callId: "c1", name: "get_node", outcome: "completed", result: { ok: false, code: "node_not_found" } }), "invalid_event"],
        ["tool_completed 未知字段", rawEvent(1, "tool_completed", { callId: "c1", name: "get_node", outcome: "completed", result: { ok: true }, tasks: [] }), "unknown_field"],
        ["submitted 缺 taskId", rawEvent(1, "tool_completed", { callId: "c1", name: "generate_image", outcome: "submitted", result: { ok: true, submitted: true } }), "invalid_event"],
        ["draft_created 缺 nodeId", rawEvent(1, "tool_completed", { callId: "c1", name: "generate_image", outcome: "draft_created", result: { ok: true } }), "invalid_event"],
        ["draft_created 伪造已提交", rawEvent(1, "tool_completed", { callId: "c1", name: "generate_image", outcome: "draft_created", result: { ok: true, nodeId: "n1" }, nodeId: "n1", delivery: { draft: { submitted: true } } }), "invalid_event"],
        ["未知 outcome", rawEvent(1, "tool_completed", { callId: "c1", name: "get_node", outcome: "success", result: { ok: true } }), "invalid_event"],
        ["delivery 未知字段", rawEvent(1, "tool_completed", { callId: "c1", name: "get_node", outcome: "completed", result: { ok: true }, delivery: { refund: true } }), "unknown_field"],
        ["tool_pending 未知 code", rawEvent(1, "tool_pending", { callId: "c1", name: "generate_image", code: "waiting" }), "invalid_event"],
        ["waiting_approval 缺关联标识", rawEvent(1, "tool_pending", { callId: "c1", name: "generate_image", code: "waiting_approval" }), "invalid_event"],
        ["tool_pending 未知字段", rawEvent(1, "tool_pending", { callId: "c1", name: "generate_image", code: "needs_review", unknown: 1 }), "unknown_field"],
        ["tool_failed 未知分类", rawEvent(1, "tool_failed", { callId: "c1", name: "get_node", code: "x", errorClass: "bad", errorClassLabel: "x", requiredAction: "retry", retryable: true }), "invalid_event"],
        ["tool_failed 缺 errorClassLabel", rawEvent(1, "tool_failed", { callId: "c1", name: "get_node", code: "x", errorClass: "unknown", requiredAction: "retry", retryable: true }), "invalid_event"],
        ["tool_pending 携带旧字段", rawEvent(1, "tool_pending", { callId: "c1", name: "generate_image", code: "waiting_approval", approvalId: "ap-1", waitKind: "approval" }), "unknown_field"],
        ["tool_completed 未知字段", rawEvent(1, "tool_completed", { callId: "c1", name: "get_node", outcome: "completed", result: { ok: true }, tasks: [] }), "unknown_field"],
        ["tool_failed 用 resend", rawEvent(1, "tool_failed", { callId: "c1", name: "get_node", code: "x", errorClass: "unknown", errorClassLabel: "未知错误", requiredAction: "resend", retryable: false }), "invalid_event"],
        ["tool_failed 表示未执行", rawEvent(1, "tool_failed", { callId: "c1", name: "generate_image", code: "approval_deferred", errorClass: "state_conflict", errorClassLabel: "状态冲突", requiredAction: "retry", retryable: false }), "invalid_event"],
        ["approval_deferred 缺 resend", rawEvent(1, "tool_deferred", { callId: "c1", name: "generate_image", code: "approval_deferred" }), "invalid_event"],
        ["superseded_by_node 缺 userTaskId", rawEvent(1, "tool_deferred", { callId: "c1", name: "generate_image", code: "superseded_by_node" }), "invalid_event"],
        ["tool_deferred 未知 code", rawEvent(1, "tool_deferred", { callId: "c1", name: "generate_image", code: "not_executed" }), "invalid_event"],
        ["tool_deferred completedActions 缺 callId", rawEvent(1, "tool_deferred", { callId: "c1", name: "generate_image", code: "approval_deferred", requiredAction: "resend", completedActions: [{ name: "get_node" }] }), "invalid_event"],
        ["tool_deferred completedActions 未知字段", rawEvent(1, "tool_deferred", { callId: "c1", name: "generate_image", code: "approval_deferred", requiredAction: "resend", completedActions: [{ callId: "c2", name: "get_node", extra: true }] }), "unknown_field"],
        ["waiting_call 未知状态", rawEvent(1, "waiting_call", { waitingCallId: "w1", runtime: "api", callId: "c1", formId: "f1", formVersion: 1, status: "paused" }), "invalid_event"],
        ["waiting_call 未知字段", rawEvent(1, "waiting_call", { waitingCallId: "w1", runtime: "api", callId: "c1", formId: "f1", formVersion: 1, status: "waiting", answer: "x" }), "unknown_field"],
        ["缺少 payload 对象", rawEvent(1, "tool_started", undefined as unknown as Record<string, unknown>), "invalid_event"],
        ["非法 sequence", { ...rawEvent(0, "run_status", { status: "running", revision: 1 }) }, "invalid_event"],
        ["旧 media_batch_progress 未知字段", rawEvent(1, "media_batch_progress", { batchId: "b1", mode: "image", phase: "running", concurrency: 2, total: 2, completed: 1, items: [] }), "unknown_field"],
        ["media_batch_progress 非法 phase", rawEvent(1, "media_batch_progress", { batchId: "b1", mode: "image", phase: "preparing", concurrency: 2, total: 2, items: [] }), "invalid_event"],
        ["media_batch_progress 非法 item status", rawEvent(1, "media_batch_progress", { batchId: "b1", mode: "video", phase: "running", concurrency: 2, total: 2, items: [{ index: 0, nodeId: "n1", status: "queued" }] }), "invalid_event"],
        ["旧 context_usage 结构", rawEvent(1, "context_usage", { tokens: 1200, contextWindow: 128000 }), "invalid_event"],
        ["context_usage 版本不支持", rawEvent(1, "context_usage", { ...contractFixtures[0], schemaVersion: 2 }), "invalid_event"],
        ["context_usage 未知字段", rawEvent(1, "context_usage", { ...contractFixtures[1], extra: true }), "unknown_field"],
        ["session 携带 step", rawEvent(1, "context_usage", { ...contractFixtures[1], step: 1 }), "unknown_field"],
        ["session 来源伪造", rawEvent(1, "context_usage", { ...contractFixtures[1], source: "provider_input" }), "invalid_event"],
        ["model 缺失 step", rawEvent(1, "context_usage", { schemaVersion: 1, scope: "model_input", state: "available", source: "gateway_estimate", attempt: 1, tokens: 10 }), "invalid_event"],
        ["model 小数 tokens", rawEvent(1, "context_usage", { ...contractFixtures[0], tokens: 10.5 }), "invalid_event"],
        ["model 负数 tokens", rawEvent(1, "context_usage", { ...contractFixtures[0], tokens: -1 }), "invalid_event"],
        ["model 非正窗口", rawEvent(1, "context_usage", { ...contractFixtures[0], contextWindow: 0 }), "invalid_event"],
        ["model 分类合计不等", rawEvent(1, "context_usage", { ...contractFixtures[0], breakdown: [{ key: "skills", tokens: 1 }] }), "invalid_event"],
        ["model 分类重复", rawEvent(1, "context_usage", { ...contractFixtures[0], tokens: 2, breakdown: [{ key: "skills", tokens: 1 }, { key: "skills", tokens: 1 }] }), "invalid_event"],
        ["model 八项分类", rawEvent(1, "context_usage", { ...contractFixtures[0], tokens: 8, breakdown: [{ key: "system_prompt", tokens: 1 }, { key: "skills", tokens: 1 }, { key: "tools", tokens: 1 }, { key: "conversation", tokens: 1 }, { key: "canvas_context", tokens: 1 }, { key: "memory", tokens: 1 }, { key: "other", tokens: 1 }, { key: "extra", tokens: 1 }] }), "invalid_event"],
        ["model 失效携带旧数字", rawEvent(1, "context_usage", { ...contractFixtures[2], tokens: 10 }), "unknown_field"],
        ["model 失效非法原因", rawEvent(1, "context_usage", { ...contractFixtures[2], reason: "cancelled_old" }), "invalid_event"],
        ["session 失效携带来源", rawEvent(1, "context_usage", { ...contractFixtures[3], source: "pi_estimate" }), "unknown_field"],
        ["tool_completed undo 哈希非法", rawEvent(1, "tool_completed", { callId: "c6", name: "update_node", outcome: "executed", result: { ok: true }, undo: { ...VALID_UNDO_RECEIPT, expectedSnapshotHash: "not-a-sha256" } }), "invalid_event"],
        ["tool_completed undo 未知字段", rawEvent(1, "tool_completed", { callId: "c6", name: "update_node", outcome: "executed", result: { ok: true }, undo: { ...VALID_UNDO_RECEIPT, extra: true } }), "unknown_field"],
        ["canvas_changed undo 哈希非法", rawEvent(1, "canvas_changed", { revision: 9, undo: { ...VALID_UNDO_RECEIPT, expectedSnapshotHash: "1234" } }), "invalid_event"],
        ["canvas_undone 哈希非法", rawEvent(1, "canvas_undone", { canvasId: "p1", stepId: "c6", snapshotHash: "bad" }), "invalid_event"],
        ["canvas_undone 未知字段", rawEvent(1, "canvas_undone", { canvasId: "p1", stepId: "c6", snapshotHash: VALID_SNAPSHOT_HASH, extra: 1 }), "unknown_field"],
    ])("拒绝不符合契约的输入：%s", (_label, raw, code) => {
        const parsed = parseAgentRunEvent(raw);
        expect(parsed.ok).toBe(false);
        if (!parsed.ok) expect(parsed.issue.code).toBe(code);
    });

    test("tool_failed 允许携带 reason 与 taskSubmitted 白名单字段", () => {
        const parsed = parseAgentRunEvent(rawEvent(3, "tool_failed", {
            callId: "c-fail",
            name: "generate_image",
            code: "upstream_failed",
            message: "上游失败",
            reason: "provider_timeout",
            taskSubmitted: true,
            errorClass: "upstream_failure",
            errorClassLabel: "上游失败",
            requiredAction: "retry",
            retryable: true,
        }));
        expect(parsed.ok).toBe(true);
        if (parsed.ok && parsed.event.kind === "tool_failed") {
            expect(parsed.event.payload.reason).toBe("provider_timeout");
            expect(parsed.event.payload.taskSubmitted).toBe(true);
        }
    });

    test("解析问题携带调用身份，供归约器进入待核对", () => {
        const parsed = parseAgentRunEvent(rawEvent(7, "tool_completed", { callId: "c9", name: "generate_image", result: { ok: false, code: "waiting_approval" } }));
        expect(parsed.ok).toBe(false);
        if (!parsed.ok) {
            expect(parsed.issue).toMatchObject({ code: "invalid_event", sequence: 7, kind: "tool_completed", toolCallId: "c9", toolName: "generate_image" });
        }
    });
});

describe("版本化快照协议样例", () => {
    const snapshot = {
        id: "run-1", projectId: "p1", conversationId: "c1", status: "running", revision: 3, latestEventSeq: 5,
        modelSelection: { textModel: "m" }, thinkingLevel: "high", createdAt: "2026-12-22T00:00:00Z",
        projection: {
            version: 2,
            eventWatermark: 5,
            tools: [
                { kind: "tool_pending", payload: { callId: "c1", name: "generate_image", code: "waiting_approval", approvalId: "ap-1", kind: "approval" } },
                { kind: "tool_completed", payload: { callId: "c2", name: "get_node", outcome: "completed", result: { ok: true }, undo: { ...VALID_UNDO_RECEIPT, stepId: "c2" }, undoStatus: "undone" } },
                { kind: "tool_deferred", payload: { callId: "c3", name: "generate_image", code: "approval_deferred", requiredAction: "resend" } },
            ],
            waitingCall: { waitingCallId: "w1", runtime: "api", kind: "approval", callId: "c1", tool: "generate_image", formId: "ap-1", formVersion: 1, status: "waiting" },
            mediaBatch: {
                batchId: "batch-snap-1",
                mode: "video",
                phase: "canary_done",
                concurrency: 2,
                total: 3,
                items: [
                    { index: 0, nodeId: "n1", title: "试跑分镜", status: "succeeded", attempts: 1 },
                    { index: 1, nodeId: "n2", status: "pending" },
                ],
            },
            contextUsage: [
                { sequence: 4, payload: contractFixtures[0] },
                { sequence: 5, payload: contractFixtures[1] },
            ],
        },
    };

    test("完成事件与顶层快照仅消费展示文字，异常建议不阻断正文", () => {
        const suggestions = ["分析人物关系", "分析人物关系", 42, { text: "隐藏操作" }];
        const payload = { text: "正文", suggestions };
        expect(parseAgentRunEvent(rawEvent(1, "run_completed", payload))).toMatchObject({ ok: true, event: { payload: { text: "正文", suggestions: ["分析人物关系"] } } });
        expect(parseAgentRunEvent(rawEvent(1, "run_completed", { ...payload, suggestions: {} }))).toMatchObject({ ok: true, event: { payload: { text: "正文", suggestions: undefined } } });
        expect(parseAgentRunEvent(rawEvent(1, "run_completed", { ...payload, command: "hidden" })).ok).toBe(false);
        expect(parseAgentRunSnapshot({ ...snapshot, status: "completed", finalText: "正文", suggestions })).toMatchObject({ ok: true, snapshot: { finalText: "正文", suggestions: ["分析人物关系"], projection: { version: 2 } } });
        expect(parseAgentRunSnapshot({ ...snapshot, finalText: 12 }).ok).toBe(false);
    });

    test("接受同版本投影和水位的快照", () => {
        const parsed = parseAgentRunSnapshot(snapshot);
        expect(parsed.ok).toBe(true);
        if (parsed.ok) {
            expect(parsed.snapshot.projection?.eventWatermark).toBe(5);
            expect(parsed.snapshot.projection?.tools).toHaveLength(3);
            expect(parsed.snapshot.projection?.waitingCall?.status).toBe("waiting");
            expect(parsed.snapshot.projection?.mediaBatch).toMatchObject({
                batchId: "batch-snap-1",
                mode: "video",
                phase: "canary_done",
                concurrency: 2,
                total: 3,
            });
            expect(parsed.snapshot.projection?.contextUsage).toHaveLength(2);
        }
    });

    test("兼容无投影快照但仅用于状态与水位提示", () => {
        const { projection: _projection, ...plain } = snapshot;
        const parsed = parseAgentRunSnapshot(plain);
        expect(parsed.ok).toBe(true);
        if (parsed.ok) expect(parsed.snapshot.projection).toBeUndefined();
    });

    test.each([
        ["快照未知字段", { ...snapshot, extra: true }, "unknown_field"],
        ["投影版本不支持（旧 v1）", { ...snapshot, projection: { ...snapshot.projection, version: 1 } }, "projection_version_mismatch"],
        ["投影水位不一致", { ...snapshot, projection: { ...snapshot.projection, eventWatermark: 4 } }, "projection_version_mismatch"],
        ["投影缺少 contextUsage", { ...snapshot, projection: { ...snapshot.projection, contextUsage: undefined } }, "invalid_event"],
        ["投影用量范围重复", { ...snapshot, projection: { ...snapshot.projection, contextUsage: [{ sequence: 4, payload: contractFixtures[0] }, { sequence: 5, payload: contractFixtures[0] }] } }, "invalid_event"],
        ["投影用量序号超出水位", { ...snapshot, projection: { ...snapshot.projection, contextUsage: [{ sequence: 6, payload: contractFixtures[0] }] } }, "invalid_event"],
        ["投影用量旧格式", { ...snapshot, projection: { ...snapshot.projection, contextUsage: [{ sequence: 4, payload: { tokens: 1, contextWindow: 128000 } }] } }, "invalid_event"],
        ["投影工具为旧事件", { ...snapshot, projection: { ...snapshot.projection, tools: [{ kind: "tool_completed", payload: { callId: "c1", name: "get_node", result: { ok: false, code: "waiting_approval" } } }] } }, "invalid_event"],
        ["投影等待状态无效", { ...snapshot, projection: { ...snapshot.projection, waitingCall: { waitingCallId: "w1", runtime: "api", callId: "c1", formId: "f1", formVersion: 1, status: "paused" } } }, "invalid_event"],
        ["缺少 latestEventSeq", { ...snapshot, latestEventSeq: undefined }, "invalid_snapshot"],
    ])("拒绝不合规快照：%s", (_label, raw, code) => {
        const parsed = parseAgentRunSnapshot(raw);
        expect(parsed.ok).toBe(false);
        if (!parsed.ok) expect(parsed.issue.code).toBe(code);
    });
});

describe("后端真实构造器黄金样例跨端交叉校验", () => {
    test("覆盖全部 24 类持久化事件、临时增量与快照投影，严格校验与归约零协议异常", () => {
        const coveredKinds = new Set<string>();
        let state = createServerRunMessageState({ runId: "run-golden-1" });

        for (const raw of backendEventGolden.events) {
            const parsed = parseAgentRunEvent(raw);
            expect(parsed.ok, `事件 #${String(raw.sequence)} (${String(raw.kind)}) 校验失败: ${parsed.ok ? "" : parsed.issue.message}`).toBe(true);
            if (!parsed.ok) continue;
            coveredKinds.add(parsed.event.kind);
            // 仅把非终态冲突的连续流喂给归约器（黄金样例末尾连放 run_completed/run_failed/run_cancelled 覆盖全部 24 类事件）。
            if (parsed.event.kind !== "run_failed" && parsed.event.kind !== "run_cancelled") {
                state = applyServerRunEvent(state, parsed.event);
            }
        }
        expect([...coveredKinds].sort()).toEqual([...AGENT_RUN_EVENT_KINDS].sort());
        expect(state.protocolIssues).toEqual([]);

        const recoveredCard = state.toolEvents.find((item) => item.id === "call-corr-2");
        expect(recoveredCard).toMatchObject({
            status: "completed",
            outcome: "completed",
            correctionStatus: "recovered",
            attempt: 1,
            maxAttempts: 3,
        });
        const exhaustedCard = state.toolEvents.find((item) => item.id === "call-exh-4");
        expect(exhaustedCard).toMatchObject({
            status: "failed",
            correctionStatus: "exhausted",
            attempt: 4,
            maxAttempts: 3,
        });

        for (const delta of backendEventGolden.ephemeralDeltas) {
            const parsed = parseAgentEphemeralDelta(delta);
            expect(parsed.ok).toBe(true);
        }

        for (const rawSnap of backendEventGolden.snapshots) {
            const parsedSnap = parseAgentRunSnapshot(rawSnap);
            expect(parsedSnap.ok, `快照校验失败: ${parsedSnap.ok ? "" : parsedSnap.issue.message}`).toBe(true);
            if (!parsedSnap.ok) continue;
            const projectedState = applyServerRunSnapshot(createServerRunMessageState({ runId: "run-golden-1" }), parsedSnap.snapshot);
            expect(projectedState.protocolIssues).toEqual([]);
            expect(projectedState.toolEvents.find((item) => item.id === "call-corr-2")).toMatchObject({
                status: "completed",
                correctionStatus: "recovered",
                attempt: 1,
                maxAttempts: 3,
            });
            expect(projectedState.toolEvents.find((item) => item.id === "call-exh-4")).toMatchObject({
                status: "failed",
                correctionStatus: "exhausted",
                attempt: 4,
                maxAttempts: 3,
            });
        }
    });

    test("严格守卫 correctionStatus 枚举与非 exhausted 时的 attempt 上界", () => {
        const badRecovered = parseAgentRunEvent(
            rawEvent(1, "tool_completed", {
                callId: "c-bad-1", name: "set_agent_state", outcome: "completed",
                result: { ok: true }, correctionStatus: "bogus_status",
            }),
        );
        expect(badRecovered.ok).toBe(false);

        const badBounds = parseAgentRunEvent(
            rawEvent(2, "tool_failed", {
                callId: "c-bad-2", name: "get_node", code: "tool_validation_failed",
                errorClass: "invalid_arguments", errorClassLabel: "参数错误", retryable: true,
                requiredAction: "fix_arguments", attempt: 4, maxAttempts: 3, correctionStatus: "correcting",
            }),
        );
        expect(badBounds.ok).toBe(false);

        const validExhausted = parseAgentRunEvent(
            rawEvent(3, "tool_failed", {
                callId: "c-ok-exh", name: "get_node", code: "tool_validation_failed",
                errorClass: "invalid_arguments", errorClassLabel: "参数错误", retryable: false,
                requiredAction: "report_to_user", attempt: 4, maxAttempts: 3, correctionStatus: "exhausted",
            }),
        );
        expect(validExhausted.ok).toBe(true);

        const validRetryBoost = parseAgentRunEvent(
            rawEvent(4, "model_retry", {
                attempt: 1, step: 2, errorCode: "max_tokens", boostOutputBudget: true,
                discardTextRunes: 10, discardReasoningRunes: 0,
            }),
        );
        expect(validRetryBoost.ok).toBe(true);
    });
});
